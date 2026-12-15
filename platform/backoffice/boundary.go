package backoffice

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sync"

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
type Tracker struct {
	mu    sync.Mutex
	path  string
	games map[string]*trackState
}

type trackState struct {
	MaxCompleteUntil int64  `json:"max_complete_until_unix_ms"`
	Regressed        bool   `json:"regressed"`
	Detail           string `json:"detail,omitempty"`
	// Boot 是記憶體儲存的遊戲上一次回應者的開機編號：M 只在這次啟動之內有意義。
	Boot string `json:"boot,omitempty"`
	// epoch 數這個行程裡 Boot 換過幾次（不寫進檔案）：送出與收到之間換了，那個回應就不和送出時的 M 比較。
	epoch int64
}

// ErrStateFile 是狀態檔讀寫失敗；寫不進去時那款這次不公開（寧可少顯示）。
var ErrStateFile = errors.New("狀態檔讀寫失敗")

// OpenTracker 讀取（或建立）狀態檔。
func OpenTracker(path string) (*Tracker, error) {
	t := &Tracker{path: path, games: map[string]*trackState{}}
	raw, err := os.ReadFile(filepath.Clean(path))
	switch {
	case errors.Is(err, fs.ErrNotExist):
		return t, nil
	case err != nil:
		return nil, fmt.Errorf("%w: %w", ErrStateFile, err)
	}
	if err := json.Unmarshal(raw, &t.games); err != nil {
		return nil, fmt.Errorf("%w: 解析 %s: %w", ErrStateFile, path, err)
	}
	for k, v := range t.games {
		if v == nil {
			delete(t.games, k)
		}
	}
	return t, nil
}

func (t *Tracker) state(game string) *trackState {
	s := t.games[game]
	if s == nil {
		s = &trackState{}
		t.games[game] = s
	}
	return s
}

// save 以「寫暫存檔再改名」寫入，避免寫到一半的檔案。呼叫端持有鎖。
func (t *Tracker) save() error {
	raw, err := json.MarshalIndent(t.games, "", "  ")
	if err != nil {
		return fmt.Errorf("%w: %w", ErrStateFile, err)
	}
	tmp, err := os.CreateTemp(filepath.Dir(t.path), ".state-*.json")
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
	t.mu.Lock()
	defer t.mu.Unlock()
	s := t.state(game)
	return s.MaxCompleteUntil, s.epoch
}

// Epoch 回傳那款的開機編號在這個行程裡換過幾次。一次刷新前後不同，代表這次的回應來自不同的啟動。
func (t *Tracker) Epoch(game string) int64 {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.state(game).epoch
}

// observeBoot 記下記憶體儲存的遊戲這次回應者的開機編號：和上次不同（含第一次看到）就把 M 從零重記。
// 空字串是回應沒帶開機編號，分不出是不是重啟，不動。
func (t *Tracker) observeBoot(game, boot string) error {
	if boot == "" {
		return nil
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	s := t.state(game)
	if s.Boot == boot {
		return nil
	}
	s.Boot, s.MaxCompleteUntil = boot, 0
	s.epoch++
	return t.save()
}

// Observe 在收到回應時呼叫：snapshot 是 Begin 的回傳值，cu 是回應的界線。
// 回 0 是「不提供界線」，不算倒退也不更新 M。
func (t *Tracker) Observe(game string, snapshot, cu int64) error {
	return t.observe(game, snapshot, -1, cu)
}

// observe 同 Observe；epoch 是送出時的 epoch（負數表示不看），和現在不同就不和 snapshot 比較。
func (t *Tracker) observe(game string, snapshot, epoch, cu int64) error {
	if cu == 0 {
		return nil
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	s := t.state(game)
	changed := false
	if cu < snapshot && !s.Regressed && (epoch < 0 || epoch == s.epoch) {
		s.Regressed = true
		s.Detail = fmt.Sprintf("回報的界線 %d 早於請求送出前已收到的 %d", cu, snapshot)
		changed = true
	}
	if cu > s.MaxCompleteUntil {
		s.MaxCompleteUntil = cu
		changed = true
	}
	if !changed {
		return nil
	}
	return t.save()
}

// Regressed 回報那款是否標著「界線倒退」。
func (t *Tracker) Regressed(game string) bool {
	t.mu.Lock()
	defer t.mu.Unlock()
	s := t.games[game]
	return s != nil && s.Regressed
}

// Clear 是人工確認後清除「界線倒退」標記。M 保留。部署的進入點還沒有接清除指令：狀態目前放在暫存資料夾，重啟就清掉；放進卷時一起接。
func (t *Tracker) Clear(game string) error {
	t.mu.Lock()
	defer t.mu.Unlock()
	s := t.state(game)
	s.Regressed, s.Detail = false, ""
	return t.save()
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
