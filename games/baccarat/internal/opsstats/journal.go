// Package opsstats 是百家樂的營運統計端點（platform/opsmetrics/SPEC.md、RULES.md「營運統計」）：
// 統計紀錄（Journal）收下兩份獨立的紀錄，統計查詢只從它算；Describe 與 QueryStats 掛在獨立的統計監聽埠，要營運金鑰。
//
//   - 遊戲那一側：牌桌寫的收注、結算與作廢紀錄（table.Stats）。
//   - 帳本那一側：記憶體帳本在每筆交易生效的同一個操作內寫的分錄（ledger.Journal）。
//
// 百家樂沒有資料庫：帳本與局紀錄都在記憶體，重啟就清空。統計紀錄只增不改、有上界，重啟一樣清空，
// 所以完整界線只對這次開機成立、重啟從零重算（SPEC §4 記憶體儲存的過渡規則，boundary.go）。待遷移：落庫的帳本與局紀錄接上之後，查詢改對落庫資料下。
package opsstats

import (
	"crypto/sha256"
	"encoding/binary"
	"sync"
	"time"

	"github.com/MiskaWu/realtime-arcade/games/baccarat/internal/drill"
	"github.com/MiskaWu/realtime-arcade/games/baccarat/internal/ledger"
	"github.com/MiskaWu/realtime-arcade/games/baccarat/internal/sim"
	"github.com/MiskaWu/realtime-arcade/games/baccarat/internal/sim/rules"
	"github.com/MiskaWu/realtime-arcade/games/baccarat/internal/table"
)

// kind 是一筆紀錄的種類。
type kind uint8

const (
	kindAccepted kind = iota + 1 // 牌桌：收下一注（押注紀錄，未決）
	kindSettled                  // 牌桌：一注的結算紀錄（一手的每一注各一筆，時刻都是發完牌）
	kindVoided                   // 牌桌：一局作廢（不存注）
	kindEntry                    // 帳本：一筆分錄，種類在 entry
)

// rec 是統計紀錄的一筆，64 位元組（TestJournalBounded）。字串都換成雜湊或表的索引；
// 紀錄裡沒有任何「每位玩家一份」的結構，丟掉最舊的一塊就真的還回記憶體。
type rec struct {
	at     int64  // Unix 毫秒：結算紀錄是發完牌、收下與作廢是當下、分錄是它生效的時刻
	bet    uint64 // bet_id 的雜湊；作廢紀錄是 0
	player uint64 // 玩家編號的雜湊：只用來分辨玩家，紀錄裡不留編號本身
	round  uint64 // 局號的雜湊
	amount int64  // 結算紀錄：本金；分錄：金額（ledger.Entry.Amount）
	ret    int64  // 結算紀錄：拿回的積分（含本金）
	tag    uint32 // tags 的索引：玩家種類、演練、族群；作廢紀錄沒有玩家，這欄是零值、不能拿去查（L-807）
	build  uint16 // builds 的索引：寫下這筆紀錄的行程的部署版本
	kind   kind
	entry  sim.Kind   // 結算紀錄：輸、和局退注、派彩；分錄：押注、輸、和局退注、派彩、純退款
	area   rules.Area // 下注種類
}

// chunkSize 是每一塊的筆數：整塊配置、整塊丟，長大時不用搬動舊的紀錄。
const chunkSize = 4096

// DefaultLimit 是統計紀錄的上限筆數：48 塊、12 MiB。一注約 3 筆（收下、押注分錄、結算紀錄、結果分錄各 1，
// 收下與押注同時發生），約可存 4.9 萬注。
const DefaultLimit = 48 * chunkSize

// PlayerDims 是玩家的三個維度（SPEC §3）。
type PlayerDims struct {
	Bot           bool
	Drill, Cohort string
}

// Players 取玩家維度。介面定義在使用端：正式實作是 FromPlayerID。
type Players interface {
	Dims(p ledger.PlayerID) PlayerDims
}

// FromPlayerID 從玩家編號讀玩家維度（internal/drill）：演練登入簽出的編號帶演練與族群，訪客的編號一律是真人（SPEC §3）。
type FromPlayerID struct{}

// Dims 實作 Players。
func (FromPlayerID) Dims(p ledger.PlayerID) PlayerDims {
	t := drill.Of(string(p))
	return PlayerDims{Bot: t.Bot, Drill: t.Drill, Cohort: t.Cohort}
}

// Journal 是只增不改的統計紀錄。超過上限時整塊丟掉最舊的紀錄（Describe 的來源說明寫明），重啟清空。
// 帳本在持有自己的鎖時呼叫 Posted，牌桌在自己的 goroutine 呼叫另外三個；Journal 不回呼任何一方。
type Journal struct {
	mu       sync.Mutex
	now      func() time.Time // 分錄的時刻
	players  Players
	limit    int // 上限筆數（整塊計）
	build    uint16
	chunks   [][]rec
	dropped  int64 // 因為上限丟掉的筆數
	tags     []PlayerDims
	tagIndex map[PlayerDims]uint32
	builds   strTable
}

// strTable 把字串換成索引；只增不刪，索引一旦發出就不變。
type strTable struct {
	list  []string
	index map[string]uint16
}

func (t *strTable) id(s string) uint16 {
	if i, ok := t.index[s]; ok {
		return i
	}
	if t.index == nil {
		t.index = map[string]uint16{}
	}
	if len(t.list) > 0xffff {
		return 0 // 表滿了（不會發生：部署版本是部署時決定的）
	}
	i := uint16(len(t.list))
	t.list = append(t.list, s)
	t.index[s] = i
	return i
}

// NewJournal 建立空的統計紀錄；build 是這個行程的部署版本，limit 是上限筆數（0 用 DefaultLimit），now 給分錄的時刻。
func NewJournal(build string, limit int, now func() time.Time, players Players) *Journal {
	if limit <= 0 {
		limit = DefaultLimit
	}
	j := &Journal{now: now, players: players, limit: max(limit, chunkSize), tagIndex: map[PlayerDims]uint32{}}
	j.build = j.builds.id(build)
	return j
}

// Posted 實作 ledger.Journal：一筆生效的交易。
func (j *Journal) Posted(e ledger.Entry) {
	j.mu.Lock()
	defer j.mu.Unlock()
	j.add(rec{
		at: j.now().UnixMilli(), bet: hash(string(e.Ref.Bet)), player: hash(string(e.Ref.Player)), round: hash(string(e.Round)),
		amount: e.Amount, tag: j.tag(e.Ref.Player), build: j.build, kind: kindEntry, entry: e.Kind, area: e.Area,
	})
}

// Accepted 實作 table.Stats。
func (j *Journal) Accepted(round string, p ledger.PlayerID, bet ledger.BetID, at time.Time) {
	j.mu.Lock()
	defer j.mu.Unlock()
	j.add(rec{
		at: at.UnixMilli(), bet: hash(string(bet)), player: hash(string(p)), round: hash(round),
		tag: j.tag(p), build: j.build, kind: kindAccepted,
	})
}

// Settled 實作 table.Stats：一手的每一注各一筆結算紀錄，時刻都是 at（發完牌）。
func (j *Journal) Settled(round string, at time.Time, bets []table.SettledBet) {
	j.mu.Lock()
	defer j.mu.Unlock()
	r := hash(round)
	for _, b := range bets {
		j.add(rec{
			at: at.UnixMilli(), bet: hash(string(b.Bet)), player: hash(string(b.Player)), round: r, amount: b.Stake, ret: b.Return,
			tag: j.tag(b.Player), build: j.build, kind: kindSettled, entry: b.Kind, area: b.Area,
		})
	}
}

// Voided 實作 table.Stats。
func (j *Journal) Voided(round string, at time.Time) {
	j.mu.Lock()
	defer j.mu.Unlock()
	j.add(rec{at: at.UnixMilli(), round: hash(round), build: j.build, kind: kindVoided})
}

// hash 是 SHA-256 的前 8 位元組。玩家、注、局各自比對：一百萬個值裡有兩個撞在一起的機率約 3×10⁻⁸，
// 撞了也只讓不同玩家數少 1，或讓兩個結算鍵合成一個（多算一次重複，告警會叫人來看）。
func hash(s string) uint64 {
	sum := sha256.Sum256([]byte(s))
	return binary.BigEndian.Uint64(sum[:8])
}

// tag 回傳玩家種類、演練、族群這一組的索引；組合由演練憑證的持有者決定，數量有限。
func (j *Journal) tag(p ledger.PlayerID) uint32 {
	d := j.players.Dims(p)
	i, ok := j.tagIndex[d]
	if !ok {
		i = uint32(len(j.tags))
		j.tags = append(j.tags, d)
		j.tagIndex[d] = i
	}
	return i
}

func (j *Journal) add(r rec) {
	n := len(j.chunks)
	if n == 0 || len(j.chunks[n-1]) == chunkSize {
		j.chunks = append(j.chunks, make([]rec, 0, chunkSize))
		n++
		for len(j.chunks)*chunkSize > j.limit {
			j.dropped += int64(len(j.chunks[0]))
			j.chunks[0] = nil
			j.chunks = j.chunks[1:]
			n--
		}
	}
	j.chunks[n-1] = append(j.chunks[n-1], r)
}

// view 是某一刻的一致快照：之後的寫入不影響它（只增不改；最後一塊只看當時的長度）。
type view struct {
	recs    [][]rec
	tags    []PlayerDims
	builds  []string
	now     int64 // 讀取點的時刻（Unix 毫秒）：和快照在同一把鎖裡取
	dropped int64 // 讀取點之前因為上限丟掉的筆數
}

func (j *Journal) snapshot() view {
	j.mu.Lock()
	defer j.mu.Unlock()
	v := view{recs: make([][]rec, len(j.chunks)), tags: j.tags, builds: j.builds.list, now: j.now().UnixMilli(), dropped: j.dropped}
	for i, c := range j.chunks {
		v.recs[i] = c[:len(c):len(c)]
	}
	return v
}

// each 依寫入順序走過每一筆；seq 是寫入順序（同一個時刻的紀錄依它排）。
func (v *view) each(fn func(seq int, r *rec)) {
	seq := 0
	for _, c := range v.recs {
		for i := range c {
			fn(seq, &c[i])
			seq++
		}
	}
}

// Dropped 回報因為上限丟掉了幾筆（Describe 的來源說明用）。
func (j *Journal) Dropped() int64 {
	j.mu.Lock()
	defer j.mu.Unlock()
	return j.dropped
}
