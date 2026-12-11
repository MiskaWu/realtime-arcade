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
type Tracker struct {
	mu    sync.Mutex
	path  string
	games map[string]*trackState
}

type trackState struct {
	MaxCompleteUntil int64  `json:"max_complete_until_unix_ms"`
	Regressed        bool   `json:"regressed"`
	Detail           string `json:"detail,omitempty"`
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
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.state(game).MaxCompleteUntil
}

// Observe 在收到回應時呼叫：snapshot 是 Begin 的回傳值，cu 是回應的界線。
// 回 0 是「不提供界線」，不算倒退也不更新 M。
func (t *Tracker) Observe(game string, snapshot, cu int64) error {
	if cu == 0 {
		return nil
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	s := t.state(game)
	changed := false
	if cu < snapshot && !s.Regressed {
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
func (t *Tracker) Track(game string, c statsapi.Client) statsapi.Client {
	return &trackedClient{inner: c, t: t, game: game}
}

type trackedClient struct {
	inner statsapi.Client
	t     *Tracker
	game  string
}

func (c *trackedClient) Describe(ctx context.Context, req *opsv1.DescribeRequest) (*opsv1.DescribeResponse, error) {
	resp, err := c.inner.Describe(ctx, req)
	if err != nil {
		return nil, fmt.Errorf("%s Describe: %w", c.game, err)
	}
	return resp, nil
}

func (c *trackedClient) QueryStats(ctx context.Context, req *opsv1.QueryStatsRequest) (*opsv1.QueryStatsResponse, error) {
	snap := c.t.Begin(c.game)
	resp, err := c.inner.QueryStats(ctx, req)
	if err != nil {
		return nil, fmt.Errorf("%s QueryStats: %w", c.game, err)
	}
	if err := c.t.Observe(c.game, snap, resp.GetCompleteUntilUnixMs()); err != nil {
		return nil, err
	}
	return resp, nil
}
