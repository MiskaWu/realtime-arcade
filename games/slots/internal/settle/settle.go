package settle

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"sync/atomic"
	"time"

	"github.com/MiskaWu/realtime-arcade/games/slots/internal/mech/meter"
	"github.com/MiskaWu/realtime-arcade/games/slots/internal/sim"
)

// 限制值（game-rules §16；nonce 上限在 §4）。
const (
	OpeningGrant       = 5000 // 開戶發放；platform/ledger 交付前由老虎機自己發（待遷移）
	ActivationsPerMin  = 5
	MaxHistory         = 50
	nonceLimit         = uint64(1) << 48
	activationInterval = time.Minute
)

var (
	roundIDPattern    = regexp.MustCompile(`^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$`)
	clientSeedPattern = regexp.MustCompile(`^[0-9A-Za-z_-]{1,64}$`)
)

// Fair 是可驗算的亂數（game-rules §4），由 internal/fair 實作。
type Fair interface {
	// NewSeed 以密碼學亂數產生 server_seed。
	NewSeed() [32]byte
	Commit(seed, versionHash [32]byte, rulesVersion uint32) [32]byte
	// Source 是一局的亂數來源。
	Source(seed [32]byte, clientSeed string, nonce uint64) (sim.Source, error)
}

// Config 是結算一款老虎機需要的東西。
type Config struct {
	Versions  []Version // 每個 RTP 版本；Machines 的同一個索引是它的開獎機
	Machines  []*sim.Machine
	Effective string // 生效中的版本 id
	LineBets  []int64
	Fair      Fair
	Store     Store
	Now       func() time.Time
	// Stamp 給一局的時刻，並占住它直到回傳的函式被呼叫（這一局寫完或被拒之後）：
	// 統計的完整界線停在占住的最早時刻之前（platform/opsmetrics/SPEC.md §4；opsstats.Journal.Stamp）。
	Stamp func() (time.Time, func())
}

// Service 結算一款老虎機。
type Service struct {
	cfg       Config
	effective Version
	units     int64         // 生效版本的總押注是線注的幾倍
	meters    []*meter.Rule // 每個版本的收集條規則，和 Machines 同索引；沒有收集條是 nil
	closed    atomic.Bool   // 維護或換版排空中
}

// ErrConfig 代表組裝時給的資料不完整。
var ErrConfig = errors.New("結算的設定不完整")

// New 建立結算服務。
func New(c Config) (*Service, error) {
	if len(c.Machines) == 0 || len(c.Machines) != len(c.Versions) || len(c.LineBets) == 0 || c.Fair == nil || c.Store == nil || c.Now == nil || c.Stamp == nil {
		return nil, ErrConfig
	}
	i := slices.IndexFunc(c.Versions, func(v Version) bool { return v.ID == c.Effective })
	if i < 0 {
		return nil, fmt.Errorf("生效版本 %q 不在清單裡: %w", c.Effective, ErrConfig)
	}
	meters := make([]*meter.Rule, len(c.Machines))
	for j, m := range c.Machines {
		for _, step := range m.Steps() {
			r, ok := step.(interface{ Rule() meter.Rule })
			if !ok {
				continue
			}
			if meters[j] != nil {
				return nil, fmt.Errorf("版本 %q 有兩條收集條，每（玩家、款式）只有一條: %w", c.Versions[j].ID, ErrConfig)
			}
			rule := r.Rule()
			meters[j] = &rule
		}
	}
	return &Service{cfg: c, effective: c.Versions[i], units: c.Machines[i].Units(), meters: meters}, nil
}

// Info 是這一款對外公開的資料。
type Info struct {
	Title     string
	LineBets  []int64
	Units     int64 // 總押注是線注的幾倍
	Effective Version
	Meter     bool // 生效版本有跨局收集條（Welcome 要帶目前的收集條，game-rules §9.4）
}

// Info 回傳這一款對外公開的資料。
func (s *Service) Info() Info {
	i := slices.IndexFunc(s.cfg.Versions, func(v Version) bool { return v.ID == s.effective.ID })
	return Info{Title: s.Title(), LineBets: s.cfg.LineBets, Units: s.units, Effective: s.effective, Meter: s.meters[i] != nil}
}

// Title 是款式 id。
func (s *Service) Title() string { return s.cfg.Machines[0].Title().ID }

// Close 讓之後的新局都收到 TITLE_UNAVAILABLE；已結算的局照樣可以重送取回。
func (s *Service) Close() { s.closed.Store(true) }

// State 是 Welcome 需要的狀態。
type State struct {
	Account Account
	Unacked *Round
}

// Open 取得玩家的狀態；第一次進來時開戶、發放積分、產生待啟用的種子。
func (s *Service) Open(ctx context.Context, player string) (State, error) {
	var out State
	err := s.cfg.Store.Update(ctx, player, "", func(snap Snapshot) (Change, error) {
		if snap.Account == nil {
			acc := Account{Balance: OpeningGrant, Pending: s.newPending()}
			out = State{Account: acc}
			return Change{Account: &acc, Entries: []Entry{{From: platformAccount, To: playerAccount(player), Amount: OpeningGrant, At: s.cfg.Now()}}}, nil
		}
		acc, changed := s.refresh(*snap.Account)
		out = State{Account: acc, Unacked: snap.Unacked}
		return keep(acc, changed), nil
	})
	if err != nil {
		return State{}, fmt.Errorf("開戶: %w", err)
	}
	return out, nil
}

// SpinRequest 是一次下注。
type SpinRequest struct {
	RoundID string
	Title   string
	LineBet int64
	Commit  [32]byte // 玩家畫面上的種子期承諾
}

// Spin 結算一局（game-rules §6）。被拒時回 *Rejection；同一局號重送拿回原本的紀錄。
func (s *Service) Spin(ctx context.Context, player string, req SpinRequest) (Round, error) {
	if !roundIDPattern.MatchString(req.RoundID) || req.Title != s.Title() || !slices.Contains(s.cfg.LineBets, req.LineBet) {
		return Round{}, &Rejection{Code: InvalidRequest}
	}
	at, release := s.cfg.Stamp()
	defer release()
	var out Round
	err := s.update(ctx, player, req.RoundID, func(snap Snapshot) (Change, *Rejection, error) {
		// 1. 已結算的局號：參數相同就回原結果，維護、承諾、版本、餘額都不影響。
		if r := snap.Round; r != nil {
			if r.Title != req.Title || r.LineBet != req.LineBet {
				return Change{}, &Rejection{Code: RoundIDConflict, Account: snap.Account}, nil
			}
			out = *r
			return Change{}, nil, nil
		}
		// 結算過、紀錄已修剪的局號：拿不回原結果，參數同不同都拒絕，不能再結算一次（定理 3）。
		if snap.Forgotten {
			return Change{}, &Rejection{Code: RoundIDConflict, Account: snap.Account}, nil
		}
		// 2. 換掉過期的待啟用種子；之後被拒也保留。
		acc, changed := s.refresh(*snap.Account)
		// 3–8. 依固定順序檢查。
		if code := s.check(acc, req, snap.Full); code != 0 {
			return keep(acc, changed), &Rejection{Code: code, Account: &acc, Round: ifUnseen(code, snap.Unacked)}, nil
		}
		// 9. 開獎並寫入。
		round, err := s.play(acc, req, at)
		if err != nil {
			return Change{}, nil, err
		}
		out = round
		epoch := *acc.Active
		epoch.NextNonce++
		acc.Active, acc.Balance, acc.Unacked = &epoch, round.BalanceAfter, round.ID
		if round.MeterAfter != nil { // 收集條和扣注派彩在同一個寫入裡（game-rules §6 第 8 步）
			acc.Meter = *round.MeterAfter
		}
		return Change{Account: &acc, Round: &round, Entries: entries(player, round)}, nil, nil
	})
	if err != nil {
		return Round{}, err
	}
	return out, nil
}

// check 是 game-rules §6 第 3–8 步；0 代表通過。full 是儲存回報這位玩家不能再開新局（第 3 步）。
func (s *Service) check(acc Account, req SpinRequest, full bool) Code {
	switch {
	case s.closed.Load() || full:
		return TitleUnavailable
	case acc.Active == nil || acc.Active.Commit != req.Commit:
		return SeedCommitMismatch
	case acc.Active.NextNonce >= nonceLimit:
		return SeedExhausted
	case acc.Active.Version.Combo != s.effective.Combo:
		return VersionChanged
	case acc.Unacked != "":
		return UnseenResults
	case acc.Balance < req.LineBet*s.units: // 上一條已確認種子期是生效版本
		return InsufficientCredits
	}
	return 0
}

func ifUnseen(code Code, r *Round) *Round {
	if code == UnseenResults {
		return r
	}
	return nil
}

// play 以已啟用種子期的下一個序號開獎，產生局紀錄；at 是 Stamp 給的局的時刻。
func (s *Service) play(acc Account, req SpinRequest, at time.Time) (Round, error) {
	e := acc.Active
	m, rule, err := s.machine(e.Version)
	if err != nil {
		return Round{}, err
	}
	src, err := s.cfg.Fair.Source(e.Seed, e.ClientSeed, e.NextNonce)
	if err != nil {
		return Round{}, fmt.Errorf("亂數: %w", err)
	}
	res, err := m.Spin(src, req.LineBet)
	if err != nil {
		return Round{}, fmt.Errorf("開獎: %w", err)
	}
	r := Round{
		ID: req.RoundID, Title: req.Title, Version: e.Version, LineBet: res.LineBet, TotalBet: res.TotalBet,
		EpochID: e.ID, Commit: e.Commit, ClientSeed: e.ClientSeed, Nonce: e.NextNonce,
		Stops: res.Stops, Values: res.Values, TotalWin: res.TotalWin,
		BalanceBefore: acc.Balance, BalanceAfter: acc.Balance - res.TotalBet + res.TotalWin, At: at,
	}
	syms := m.Title().Symbols
	r.Window, r.Wins = symbolIDs(syms, res.Window), wins(syms, res.Wins)
	for i, s := range res.Subs {
		r.Subs = append(r.Subs, Sub{Index: i + 1, Stops: s.Stops, Window: symbolIDs(syms, s.Window), Wins: wins(syms, s.Wins), Values: s.Values})
	}
	if rule != nil {
		meterRound(&r, *rule, acc.Meter, res.Collected)
	}
	return r, nil
}

// meterRound 照 engine.md §5.8 從局前的收集條、花蜜數與線注算出局後與付出，記進局紀錄；付出算進總贏分與餘額（game-rules §9.4）。
// 收集條的狀態不進亂數：開獎已經在呼叫前完成。
func meterRound(r *Round, rule meter.Rule, before Meter, drops int) {
	st, paid := rule.Next(meter.State{Cells: before.Cells, Banked: before.Banked}, drops, r.LineBet)
	after := Meter{Cells: st.Cells, Banked: st.Banked, Last: r.ID}
	r.MeterBefore, r.MeterAfter, r.MeterDrops, r.MeterPaid = &before, &after, drops, paid
	r.TotalWin += paid
	r.BalanceAfter += paid
}

func symbolIDs(syms []sim.SymbolDef, window []sim.Symbol) []string {
	out := make([]string, len(window))
	for i, s := range window {
		out[i] = syms[s].ID
	}
	return out
}

func wins(syms []sim.SymbolDef, ws []sim.Win) []Win {
	out := make([]Win, len(ws))
	for i, w := range ws {
		out[i] = Win{Line: w.Line, Symbol: syms[w.Symbol].ID, Count: w.Count, Multiplier: w.Multiplier, Amount: w.Amount}
	}
	return out
}

func entries(player string, r Round) []Entry {
	out := []Entry{{From: playerAccount(player), To: houseAccount(r.Title), Amount: r.TotalBet, Round: r.ID, At: r.At}}
	if r.TotalWin > 0 {
		out = append(out, Entry{From: houseAccount(r.Title), To: playerAccount(player), Amount: r.TotalWin, Round: r.ID, At: r.At})
	}
	return out
}

// Ack 記下玩家已經看到這一局。不是未確認的那一局就忽略，回傳 false。
func (s *Service) Ack(ctx context.Context, player, roundID string) (bool, error) {
	if !roundIDPattern.MatchString(roundID) {
		return false, nil
	}
	done := false
	err := s.update(ctx, player, roundID, func(snap Snapshot) (Change, *Rejection, error) {
		if snap.Account.Unacked != roundID {
			return Change{}, nil, nil
		}
		done = true
		acc := *snap.Account
		acc.Unacked = ""
		return Change{Account: &acc, Ack: roundID}, nil, nil
	})
	return done, err
}

// Activate 以玩家種子啟用待啟用的種子（game-rules §8）。回傳啟用後的狀態。
func (s *Service) Activate(ctx context.Context, player, clientSeed string, commit [32]byte) (Account, error) {
	if !clientSeedPattern.MatchString(clientSeed) {
		return Account{}, &Rejection{Code: InvalidRequest}
	}
	var out Account
	err := s.update(ctx, player, "", func(snap Snapshot) (Change, *Rejection, error) {
		acc := *snap.Account
		// 1. 速率上限：每個請求都計入。
		now := s.cfg.Now()
		acc.Activations = slices.DeleteFunc(slices.Clone(acc.Activations), func(t time.Time) bool { return now.Sub(t) >= activationInterval })
		if len(acc.Activations) >= ActivationsPerMin {
			return Change{}, &Rejection{Code: RateLimited, Account: &acc, RetryAfter: activationInterval - now.Sub(acc.Activations[0])}, nil
		}
		acc.Activations = append(acc.Activations, now)
		// 2. 換掉過期的待啟用種子。
		acc, _ = s.refresh(acc)
		switch {
		case acc.Active != nil && acc.Active.Commit == commit && acc.Active.ClientSeed == clientSeed:
			// 3. 重送：不再換一次。
			out = acc
			return Change{Account: &acc}, nil, nil
		case acc.Pending.Commit != commit:
			// 4.
			return Change{Account: &acc}, &Rejection{Code: SeedCommitMismatch, Account: &acc}, nil
		}
		// 5. 舊的種子期結束並揭露；待啟用的種子成為新的種子期。
		ended := acc.Active
		next := &Epoch{ID: 1, Seed: acc.Pending.Seed, Commit: acc.Pending.Commit, ClientSeed: clientSeed, Version: acc.Pending.Version}
		acc.Revealed = nil
		if ended != nil {
			next.ID = ended.ID + 1
			seed := ended.Seed
			acc.Revealed = &seed
		}
		acc.Active, acc.Pending = next, s.newPending()
		out = acc
		return Change{Account: &acc, Ended: ended}, nil, nil
	})
	if err != nil {
		return Account{}, err
	}
	return out, nil
}

// History 由新到舊回傳玩家最近的局。
func (s *Service) History(ctx context.Context, player string, limit int) ([]HistoryRow, error) {
	if limit < 1 || limit > MaxHistory {
		return nil, &Rejection{Code: InvalidRequest}
	}
	rows, err := s.cfg.Store.History(ctx, player, limit)
	if err != nil {
		return nil, fmt.Errorf("讀紀錄: %w", err)
	}
	return rows, nil
}

// update 包住 Store.Update：沒開戶是錯誤；決定要拒絕時，Change 照樣寫入，再把 *Rejection 當錯誤回傳。
func (s *Service) update(ctx context.Context, player, roundID string, fn func(Snapshot) (Change, *Rejection, error)) error {
	var rej *Rejection
	err := s.cfg.Store.Update(ctx, player, roundID, func(snap Snapshot) (Change, error) {
		if snap.Account == nil {
			return Change{}, ErrNoAccount
		}
		c, r, err := fn(snap)
		rej = r
		return c, err
	})
	if err != nil {
		return fmt.Errorf("結算: %w", err)
	}
	if rej != nil {
		return rej
	}
	return nil
}

// refresh 在待啟用種子的版本組合與生效中的不同時換掉它（game-rules §8「換掉待啟用的種子」）。
func (s *Service) refresh(acc Account) (Account, bool) {
	if acc.Pending.Version.Combo == s.effective.Combo {
		return acc, false
	}
	acc.Pending = s.newPending()
	return acc, true
}

func (s *Service) newPending() Pending {
	seed := s.cfg.Fair.NewSeed()
	v := s.effective
	return Pending{Seed: seed, Commit: s.cfg.Fair.Commit(seed, v.Combo.Hash, v.Combo.Rules), Version: v}
}

func keep(acc Account, changed bool) Change {
	if !changed {
		return Change{}
	}
	return Change{Account: &acc}
}

// machine 是版本組合對應的開獎機與收集條規則（沒有收集條是 nil）。
func (s *Service) machine(v Version) (*sim.Machine, *meter.Rule, error) {
	i := slices.IndexFunc(s.cfg.Versions, func(x Version) bool { return x.Combo == v.Combo })
	if i < 0 {
		return nil, nil, fmt.Errorf("版本 %q: %w", v.ID, ErrUnknownVersion)
	}
	return s.cfg.Machines[i], s.meters[i], nil
}
