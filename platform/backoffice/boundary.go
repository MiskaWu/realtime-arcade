package backoffice

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"sync"
	"syscall"

	opsv1 "github.com/MiskaWu/realtime-arcade/gen/go/arcadeops/v1"
	"github.com/MiskaWu/realtime-arcade/platform/backoffice/statsapi"
)

// Tracker 照 SPEC §4「取用端遇到倒退」記住每款遊戲收到過的最大非 0 界線 M，
// 並在界線倒退時標記那款，直到人工清除。狀態寫進檔案，重啟後仍在。
//
// 先後只用請求區間判斷：送出時記下當下的 M（Begin），回應的非 0 界線早於那個值才算倒退（Observe）；
// 重疊的請求各自記下自己送出時的 M，所以互不比較。
//
// 記憶體儲存的遊戲（SPEC §4，裁決 D-2026-12-11-D-02）另外記住回應者的開機編號：換了就把 M 從零重記，
// 請求送出後才換的，回應不和送出時的 M 比較；「界線倒退」的標記不因換了開機編號而清掉。
//
// 檔案是唯一的真相（BR12）：部署時狀態檔放在卷裡，換版時兩個位子同時開著同一個檔，人工清除指令也是另一個行程。
// 所以每次判斷都重讀檔案，每次修改都在檔案鎖裡「讀、改、寫」，一個行程寫進去的標記，另一個看得到、也不會蓋掉。
type Tracker struct {
	mu   sync.Mutex
	path string
	// last 是最後一次讀到的檔案內容：只在讀檔失敗時給 Regressed／Begin 用，修改一律重讀。
	last map[string]*trackState
}

type trackState struct {
	MaxCompleteUntil int64  `json:"max_complete_until_unix_ms"`
	Regressed        bool   `json:"regressed"`
	Detail           string `json:"detail,omitempty"`
	// Boot 是記憶體儲存的遊戲上一次回應者的開機編號：M 只在這次啟動之內有意義。
	Boot string `json:"boot,omitempty"`
	// BootSeq 數 Boot 換過幾次：送出與收到之間換了，那個回應就不和送出時的 M 比較。寫進檔案，兩個位子看到同一個數。
	BootSeq int64 `json:"boot_seq,omitempty"`
}

// ErrStateFile 是狀態檔讀寫失敗；寫不進去時那款這次不公開（寧可少顯示）。
var ErrStateFile = errors.New("狀態檔讀寫失敗")

// OpenTracker 開狀態檔：讀得到就先讀一次（格式壞了當場失敗），並建好檔案鎖（資料夾寫不進去當場失敗）。
func OpenTracker(path string) (*Tracker, error) {
	t := &Tracker{path: filepath.Clean(path)}
	g, err := t.load()
	if err != nil {
		return nil, err
	}
	t.last = g
	if err := t.removeStaleTemp(); err != nil {
		return nil, err
	}
	return t, nil
}

// removeStaleTemp 建檔案鎖（建不了就是卷寫不進去，開檔就失敗），並在鎖裡清掉寫到一半當掉留下的暫存檔（save 的 .state-*.json）。
// 暫存檔只在別人拿著鎖寫檔時存在，所以拿到鎖時還在的都是殘檔（#240 資安快審建議二）。
func (t *Tracker) removeStaleTemp() error {
	lf, err := t.lockFile()
	if err != nil {
		return err
	}
	defer func() { _ = lf.Close() }()
	if ferr := syscall.Flock(int(lf.Fd()), syscall.LOCK_EX); ferr != nil {
		return fmt.Errorf("%w: 檔案鎖: %w", ErrStateFile, ferr)
	}
	stale, err := filepath.Glob(filepath.Join(filepath.Dir(t.path), tempPattern))
	if err != nil {
		return fmt.Errorf("%w: %w", ErrStateFile, err)
	}
	for _, f := range stale {
		if rerr := os.Remove(f); rerr != nil && !errors.Is(rerr, fs.ErrNotExist) {
			return fmt.Errorf("%w: 清殘檔: %w", ErrStateFile, rerr)
		}
	}
	return nil
}

// tempPattern 是 save 寫暫存檔的檔名樣式（os.CreateTemp 把 * 換成亂數）。
const tempPattern = ".state-*.json"

// load 讀檔；沒有檔是空的狀態。
func (t *Tracker) load() (map[string]*trackState, error) {
	g := map[string]*trackState{}
	raw, err := os.ReadFile(t.path)
	switch {
	case errors.Is(err, fs.ErrNotExist):
		return g, nil
	case err != nil:
		return nil, fmt.Errorf("%w: %w", ErrStateFile, err)
	}
	if err := json.Unmarshal(raw, &g); err != nil {
		return nil, fmt.Errorf("%w: 解析 %s: %w", ErrStateFile, t.path, err)
	}
	for k, v := range g {
		if v == nil {
			delete(g, k)
		}
	}
	return g, nil
}

func (t *Tracker) lockFile() (*os.File, error) {
	f, err := os.OpenFile(t.path+".lock", os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return nil, fmt.Errorf("%w: %w", ErrStateFile, err)
	}
	return f, nil
}

// view 照檔案的現況讀一款的狀態（沒有就是零值）。換檔用改名，所以不用鎖也讀不到寫一半的檔；讀不到時用上次讀到的。
func (t *Tracker) view(game string) trackState {
	t.mu.Lock()
	defer t.mu.Unlock()
	if g, err := t.load(); err == nil {
		t.last = g
	}
	if s := t.last[game]; s != nil {
		return *s
	}
	return trackState{}
}

// update 在檔案鎖裡讀檔、交給 fn 改那款的狀態，fn 回 true 才寫回。
func (t *Tracker) update(game string, fn func(s *trackState) bool) error {
	t.mu.Lock()
	defer t.mu.Unlock()
	lf, err := t.lockFile()
	if err != nil {
		return err
	}
	// 關檔就放開鎖
	defer func() { _ = lf.Close() }()
	if ferr := syscall.Flock(int(lf.Fd()), syscall.LOCK_EX); ferr != nil {
		return fmt.Errorf("%w: 檔案鎖: %w", ErrStateFile, ferr)
	}
	g, err := t.load()
	if err != nil {
		return err
	}
	t.last = g
	s := g[game]
	if s == nil {
		s = &trackState{}
		g[game] = s
	}
	if !fn(s) {
		return nil
	}
	return t.save(g)
}

func (t *Tracker) save(g map[string]*trackState) error {
	raw, err := json.MarshalIndent(g, "", "  ")
	if err != nil {
		return fmt.Errorf("%w: %w", ErrStateFile, err)
	}
	tmp, err := os.CreateTemp(filepath.Dir(t.path), tempPattern)
	if err != nil {
		return fmt.Errorf("%w: %w", ErrStateFile, err)
	}
	name := tmp.Name()
	_, werr := tmp.Write(raw)
	cerr := tmp.Close()
	if werr != nil || cerr != nil {
		_ = os.Remove(name)
		return fmt.Errorf("%w: %w", ErrStateFile, errors.Join(werr, cerr))
	}
	if err := os.Rename(name, t.path); err != nil {
		_ = os.Remove(name)
		return fmt.Errorf("%w: %w", ErrStateFile, err)
	}
	return nil
}

// Begin 在送出一個統計請求前呼叫，回傳送出當下的 M。
func (t *Tracker) Begin(game string) int64 {
	m, _ := t.begin(game)
	return m
}

func (t *Tracker) begin(game string) (m, epoch int64) {
	s := t.view(game)
	return s.MaxCompleteUntil, s.BootSeq
}

// Epoch 回傳那款的開機編號換過幾次。一次刷新前後不同，代表這次的回應來自不同的啟動。
func (t *Tracker) Epoch(game string) int64 {
	return t.view(game).BootSeq
}

// observeBoot 記下記憶體儲存的遊戲這次回應者的開機編號：和上次不同（含第一次看到）就把 M 從零重記。
// 空字串是回應沒帶開機編號，分不出是不是重啟，不動。
func (t *Tracker) observeBoot(game, boot string) error {
	if boot == "" {
		return nil
	}
	return t.update(game, func(s *trackState) bool {
		if s.Boot == boot {
			return false
		}
		s.Boot, s.MaxCompleteUntil = boot, 0
		s.BootSeq++
		return true
	})
}

// Observe 在收到回應時呼叫：snapshot 是 Begin 的回傳值，cu 是回應的界線。
// 回 0 是「不提供界線」，不算倒退也不更新 M。
func (t *Tracker) Observe(game string, snapshot, cu int64) error {
	return t.observe(game, snapshot, -1, cu)
}

// observe 同 Observe；epoch 是送出時的 BootSeq（負數表示不看），和現在不同就不和 snapshot 比較。
func (t *Tracker) observe(game string, snapshot, epoch, cu int64) error {
	if cu == 0 {
		return nil
	}
	return t.update(game, func(s *trackState) bool {
		changed := false
		if cu < snapshot && !s.Regressed && (epoch < 0 || epoch == s.BootSeq) {
			s.Regressed = true
			s.Detail = fmt.Sprintf("回報的界線 %d 早於請求送出前已收到的 %d", cu, snapshot)
			changed = true
		}
		if cu > s.MaxCompleteUntil {
			s.MaxCompleteUntil = cu
			changed = true
		}
		return changed
	})
}

// Regressed 回報那款是否標著「界線倒退」。
func (t *Tracker) Regressed(game string) bool {
	return t.view(game).Regressed
}

// Detail 回報狀態檔裡有沒有那款，以及它的倒退標記與原因（給人工清除指令先核對、再印出來）。
func (t *Tracker) Detail(game string) (known, regressed bool, detail string) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if g, err := t.load(); err == nil {
		t.last = g
	}
	s := t.last[game]
	if s == nil {
		return false, false, ""
	}
	return true, s.Regressed, s.Detail
}

// Games 是狀態檔裡有的遊戲代號（排序過）；清除指令打錯代號時列給人看。
func (t *Tracker) Games() []string {
	t.mu.Lock()
	defer t.mu.Unlock()
	if g, err := t.load(); err == nil {
		t.last = g
	}
	return slices.Sorted(maps.Keys(t.last))
}

// Clear 是人工確認後清除「界線倒退」標記。M 保留。部署時由進入點的 clear-regressed 指令呼叫（另一個行程開同一個檔）。
func (t *Tracker) Clear(game string) error {
	return t.update(game, func(s *trackState) bool {
		if !s.Regressed {
			return false
		}
		s.Regressed, s.Detail = false, ""
		return true
	})
}

// Track 包一層：每個 QueryStats 送出前記下當下的 M，收到回應時判斷倒退、再更新 M。
// memoryStore 是 GameConfig.MemoryStore：每個回應（Describe 也算）先記下回應者的開機編號。
func (t *Tracker) Track(game string, memoryStore bool, c statsapi.Client) statsapi.Client {
	return &trackedClient{inner: c, t: t, game: game, memory: memoryStore}
}

type trackedClient struct {
	inner  statsapi.Client
	t      *Tracker
	game   string
	memory bool
}

// origin 讓記憶體儲存的遊戲的下一個呼叫回報回應者；其他遊戲不看。
func (c *trackedClient) origin(ctx context.Context) (context.Context, *statsapi.Origin) {
	if !c.memory {
		return ctx, nil
	}
	return statsapi.WithOrigin(ctx)
}

func (c *trackedClient) observeBoot(o *statsapi.Origin) error {
	if o == nil {
		return nil
	}
	return c.t.observeBoot(c.game, o.Boot)
}

func (c *trackedClient) Describe(ctx context.Context, req *opsv1.DescribeRequest) (*opsv1.DescribeResponse, error) {
	ctx, o := c.origin(ctx)
	resp, err := c.inner.Describe(ctx, req)
	if berr := c.observeBoot(o); berr != nil {
		return nil, berr
	}
	if err != nil {
		return nil, fmt.Errorf("%s Describe: %w", c.game, err)
	}
	return resp, nil
}

func (c *trackedClient) QueryStats(ctx context.Context, req *opsv1.QueryStatsRequest) (*opsv1.QueryStatsResponse, error) {
	snap, epoch := c.t.begin(c.game)
	ctx, o := c.origin(ctx)
	resp, err := c.inner.QueryStats(ctx, req)
	if berr := c.observeBoot(o); berr != nil {
		return nil, berr
	}
	if err != nil {
		return nil, fmt.Errorf("%s QueryStats: %w", c.game, err)
	}
	if err := c.t.observe(c.game, snap, epoch, resp.GetCompleteUntilUnixMs()); err != nil {
		return nil, err
	}
	return resp, nil
}
