package store_test

// 連資料庫只走 SCRAM：共用主機上任何容器都能登記同名的網路別名，伺服器查「<專案>-db」時可能連到冒名的一方。
// 冒名的資料庫要求明文密碼或 MD5，或乾脆跳過驗證時，OpenPostgres 必須在送出任何密碼之前就中止連線。
// 這裡用只會講到「要求驗證」那一步的假 PostgreSQL 驗證；真的 PostgreSQL 照常用 SCRAM 連得上，
// 由 postgres_auth_integration_test.go（L3）驗證。

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgproto3"

	"github.com/MiskaWu/realtime-arcade/games/memory-rush/internal/store"
)

// canary 是連線字串裡的密碼；假伺服器收到的任何位元組裡都不得出現它。
const canary = "canary-pw-7f3a9c"

type authAsk int

const (
	askCleartext authAsk = iota // AuthenticationCleartextPassword：照辦就是把密碼原文送出去
	askMD5                      // AuthenticationMD5Password：送出的雜湊可以離線暴力破解
	skipAuth                    // 不要求驗證直接放行：拿不到密碼，但查詢與參數全進了冒名的一方
)

// fakePG 是只會講到「要求驗證」那一步的假 PostgreSQL。SSL 請求一律回「不支援」；收到啟動訊息後送出 ask 指定的
// 驗證要求，之後用戶端送來的每一個位元組都記下來（密碼若被送出，就在這裡）。skipAuth 時直接放行並回應 ping，
// 讓沒有限制驗證方式的用戶端可以順利「連上」。回傳連線字串，以及關掉監聽、等每條連線處理完後讀回紀錄的函式。
func fakePG(t *testing.T, ask authAsk, params string) (url string, received func() []byte) {
	t.Helper()
	var lc net.ListenConfig
	ln, err := lc.Listen(t.Context(), "tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	var (
		mu  sync.Mutex
		got []byte
		wg  sync.WaitGroup
	)
	record := func(b []byte) {
		mu.Lock()
		defer mu.Unlock()
		got = append(got, b...)
	}
	go func() {
		for {
			c, aerr := ln.Accept()
			if aerr != nil {
				return
			}
			wg.Add(1)
			go func() {
				defer wg.Done()
				serveFake(c, ask, record)
			}()
		}
	}()
	var once sync.Once
	stop := func() { once.Do(func() { _ = ln.Close(); wg.Wait() }) }
	t.Cleanup(stop)
	url = fmt.Sprintf("postgres://memoryrush:%s@%s/memoryrush?connect_timeout=3%s", canary, ln.Addr().String(), params)
	return url, func() []byte {
		stop()
		mu.Lock()
		defer mu.Unlock()
		return bytes.Clone(got)
	}
}

func serveFake(c net.Conn, ask authAsk, record func([]byte)) {
	defer func() { _ = c.Close() }()
	_ = c.SetDeadline(time.Now().Add(5 * time.Second))
	be := pgproto3.NewBackend(c, c)
	if !readStartup(c, be) {
		return
	}
	switch ask {
	case askCleartext:
		be.Send(&pgproto3.AuthenticationCleartextPassword{})
	case askMD5:
		be.Send(&pgproto3.AuthenticationMD5Password{Salt: [4]byte{1, 2, 3, 4}})
	case skipAuth:
		be.Send(&pgproto3.AuthenticationOk{})
		be.Send(&pgproto3.ReadyForQuery{TxStatus: 'I'})
	}
	if be.Flush() != nil {
		return
	}
	if ask == skipAuth {
		answerQueries(be)
		return
	}
	// 用戶端照辦就會送出密碼訊息，然後等回應；這裡不回應，讀到它關線（或期限到）為止。
	b, _ := io.ReadAll(c)
	record(b)
}

// readStartup 讀到真正的啟動訊息為止；SSL 與 GSS 加密請求回「不支援」。
func readStartup(c net.Conn, be *pgproto3.Backend) bool {
	for {
		m, err := be.ReceiveStartupMessage()
		if err != nil {
			return false
		}
		switch m.(type) {
		case *pgproto3.StartupMessage:
			return true
		case *pgproto3.SSLRequest, *pgproto3.GSSEncRequest:
			if _, werr := c.Write([]byte{'N'}); werr != nil {
				return false
			}
		default:
			return false
		}
	}
}

// answerQueries 對每個簡單查詢回「空查詢」，足以讓 ping 成功。
func answerQueries(be *pgproto3.Backend) {
	for {
		m, err := be.Receive()
		if err != nil {
			return
		}
		switch m.(type) {
		case *pgproto3.Query:
			be.Send(&pgproto3.EmptyQueryResponse{})
			be.Send(&pgproto3.ReadyForQuery{TxStatus: 'I'})
			if be.Flush() != nil {
				return
			}
		case *pgproto3.Terminate:
			return
		}
	}
}

func TestOpenPostgresRefusesWeakAuth(t *testing.T) {
	cases := []struct {
		name   string
		ask    authAsk
		params string // 附加在連線字串後面的參數
		env    string // PGREQUIREAUTH
	}{
		{name: "要求明文密碼", ask: askCleartext, params: "&sslmode=disable"},
		{name: "要求 MD5", ask: askMD5, params: "&sslmode=disable"},
		{name: "不要求驗證就放行", ask: skipAuth, params: "&sslmode=disable"},
		{name: "sslmode=prefer 而伺服器不支援 TLS", ask: askCleartext, params: "&sslmode=prefer"},
		{name: "連線字串想放寬成接受明文", ask: askCleartext, params: "&sslmode=disable&require_auth=password"},
		{name: "環境變數想放寬成接受明文", ask: askCleartext, params: "&sslmode=disable", env: "password"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if tc.env != "" {
				t.Setenv("PGREQUIREAUTH", tc.env)
			}
			url, received := fakePG(t, tc.ask, tc.params)
			ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
			defer cancel()
			p, err := store.OpenPostgres(ctx, url)
			if err == nil {
				p.Close()
				t.Fatal("冒名的資料庫沒有用 SCRAM 驗證，OpenPostgres 卻連上了")
			}
			got := received()
			if bytes.Contains(got, []byte(canary)) {
				t.Fatalf("密碼原文送到了冒名的資料庫：%q", got)
			}
			if len(got) != 0 {
				t.Fatalf("收到驗證要求之後，用戶端不該再送任何東西（例如 MD5 雜湊），收到 %q", got)
			}
			if errors.Is(err, context.DeadlineExceeded) {
				t.Fatalf("應該在收到驗證要求時就中止，卻等到期限：%v", err)
			}
		})
	}
}
