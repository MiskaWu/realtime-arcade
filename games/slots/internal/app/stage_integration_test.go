//go:build integration

package app

import (
	"cmp"
	"io/fs"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/MiskaWu/realtime-arcade/games/slots/internal/engine"
	"github.com/MiskaWu/realtime-arcade/games/slots/internal/mechset"
	"github.com/MiskaWu/realtime-arcade/games/slots/internal/wsconn"
	"github.com/MiskaWu/realtime-arcade/games/slots/titles"
	pb "github.com/MiskaWu/realtime-arcade/gen/go/slots/v1"
)

// staged 是只開預備環境的測試款式：第一款資料的副本，換 id、拿掉 stages 那一行（engine.md §3.2：沒寫就只開預備環境）。
const staged = "neon-staged"

// withTitles 換掉內建的款式資料。
func withTitles(fsys fs.FS) Option { return func(a *App) { a.titles = fsys } }

func stagedTitles(t *testing.T) fs.FS {
	t.Helper()
	out := fstest.MapFS{}
	err := fs.WalkDir(titles.FS, ".", func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		b, err := fs.ReadFile(titles.FS, path)
		out[path] = &fstest.MapFile{Data: b}
		if dir, rest, _ := strings.Cut(path, "/"); err == nil && dir == title {
			data := string(b)
			if rest == "title.yaml" {
				data = strings.Replace(data, "id: "+title, "id: "+staged, 1)
				data = strings.Replace(data, "stages: [next, prod]\n", "", 1)
			}
			out[staged+"/"+rest] = &fstest.MapFile{Data: []byte(data)}
		}
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(out[title+"/title.yaml"].Data), "stages: [next, prod]") || strings.Contains(string(out[staged+"/title.yaml"].Data), "stages:") {
		t.Fatal("測試款式沒有改成只開預備環境：第一款的資料檔格式變了")
	}
	return out
}

// 伺服器只載入在自己環境開放的款式（engine.md §3.2、game-rules 協定表 Hello 列）：正式環境送只開預備環境的款式 id 會被拒（款式不存在），
// 也不替它開結算與統計；預備環境照常進場。沒設環境（直接組設定的測試）當正式環境。開放全部環境的款式兩邊都進得去（對照組）。
func TestTitlesOpenOnlyInTheirStages(t *testing.T) {
	fsys := stagedTitles(t)
	for _, stage := range []string{"prod", "next", ""} {
		cfg := l3Config()
		cfg.Stage = stage
		s := startWith(t, cfg, nil, withTitles(fsys))
		tok := s.login(t)
		open := stage == "next"
		c := s.dial(t)
		c.send(&pb.ClientMessage{Payload: &pb.ClientMessage_Hello{Hello: &pb.Hello{ProtocolVersion: 1, AccessToken: tok, TitleId: staged}}})
		if open {
			if c.recv().GetWelcome() == nil {
				t.Errorf("環境 %q：只開預備環境的款式進不去", stage)
			}
		} else if got := c.closed(); got != wsconn.CloseTitle {
			t.Errorf("環境 %q：只開預備環境的款式，關線碼 %d，要 %d（款式不存在）", stage, got, wsconn.CloseTitle)
		}
		if s.enter(t, tok, "").welcome == nil {
			t.Errorf("環境 %q：全部環境都開的第一款進不去", stage)
		}
		// 結算與統計的款式清單都從同一份過濾後的款式來：數量要等於在這個環境開放的款式數。
		reg, err := engine.NewRegistry(mechset.All()...)
		if err != nil {
			t.Fatal(err)
		}
		all, err := engine.LoadAll(fsys, reg)
		if err != nil {
			t.Fatal(err)
		}
		want := 0
		for _, tl := range all.Titles() {
			if tl.OpenIn(cmp.Or(stage, engine.StageProd)) {
				want++
			}
		}
		if len(s.app.services) != want {
			t.Errorf("環境 %q：開了 %d 款的結算，應為 %d 款", stage, len(s.app.services), want)
		}
	}
}

// 第三、四、五款只開預備環境（裁決 D-2026-12-15-S2-01 決定 4、5，D-2026-12-16-S2-01；第五款見驗收 c-neon-hive H18；
// 資料檔不寫 stages）：用內建的款式資料，正式環境與沒設環境時送它們的 id 被拒，預備環境進得去；前兩款兩邊都進得去。
func TestStagingOnlyTitles(t *testing.T) {
	stagingOnly := map[string]bool{"neon-geode": true, "neon-glacier": true, "neon-hive": true}
	for _, stage := range []string{"prod", "", "next"} {
		cfg := l3Config()
		cfg.Stage = stage
		s := startWith(t, cfg, nil)
		tok := s.login(t)
		for _, id := range []string{"neon-geode", "neon-glacier", "neon-hive", "neon-orchard", "neon-quarry"} {
			c := s.dial(t)
			c.send(&pb.ClientMessage{Payload: &pb.ClientMessage_Hello{Hello: &pb.Hello{ProtocolVersion: 1, AccessToken: tok, TitleId: id}}})
			if stagingOnly[id] && stage != "next" {
				if got := c.closed(); got != wsconn.CloseTitle {
					t.Errorf("環境 %q：%s 的關線碼 %d，要 %d（款式不存在）", stage, id, got, wsconn.CloseTitle)
				}
				continue
			}
			if c.recv().GetWelcome() == nil {
				t.Errorf("環境 %q：%s 進不去", stage, id)
			}
		}
	}
}
