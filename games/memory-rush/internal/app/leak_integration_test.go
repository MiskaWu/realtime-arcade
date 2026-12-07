//go:build integration

package app

import (
	"bytes"
	"fmt"
	"os"
	"runtime/pprof"
	"testing"
)

// TestMain 在所有整合測試之後跑一次 goroutineleak profile（Go 1.27）：寫出 profile 會先觸發帶洩漏偵測的 GC，
// 之後 Count() 就是被判定為永遠阻塞的 goroutine 數。synctest bubble 本身也會在離開前等所有 goroutine 結束，
// 這一關抓的是 bubble 外（例如 PostgreSQL 連線池）的洩漏。verification.md §L3「goroutine 洩漏」。
func TestMain(m *testing.M) {
	code := m.Run()
	if code == 0 {
		p := pprof.Lookup("goroutineleak")
		if p == nil {
			fmt.Fprintln(os.Stderr, "goroutineleak profile 不存在（需要 Go 1.27+）") //nolint:forbidigo // TestMain 只能這樣回報
			os.Exit(1)                                                        //nolint:forbidigo // TestMain 的結束碼
		}
		var buf bytes.Buffer
		if err := p.WriteTo(&buf, 1); err != nil {
			fmt.Fprintln(os.Stderr, "寫 goroutineleak profile 失敗：", err) //nolint:forbidigo // 同上
			os.Exit(1)                                                  //nolint:forbidigo // 同上
		}
		if n := p.Count(); n > 0 {
			fmt.Fprintf(os.Stderr, "偵測到 %d 個洩漏的 goroutine：\n%s", n, buf.String()) //nolint:forbidigo // 同上
			code = 1
		}
	}
	os.Exit(code) //nolint:forbidigo // TestMain 的結束碼
}
