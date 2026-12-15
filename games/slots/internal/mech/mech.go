// Package mech 定義老虎機機制的介面（docs/spec/engine.md §5）。每種機制一個子套件；新增機制是加一個實作並在 main 註冊，
// 引擎其他部分不動。一局的計算介面是 sim.Step；這裡多的是載入時要的部分（參數檢查、理論期望值）。
// 純度同 sim（憲法第 2 條），另允許 math/big 算精確有理數；不做 I/O，參數檔的內容由載入器經 Params 交進來。
package mech

import (
	"math/big"

	"github.com/MiskaWu/realtime-arcade/games/slots/internal/sim"
)

// Kind 是機制在一局裡的角色。
type Kind uint8

// 機制的角色（engine.md §4 V7：第一個必須是判獎，其後只能是追加流程）。
const (
	Evaluator Kind = iota + 1 // 判獎：依盤面算基本局的贏分
	Feature                   // 追加流程：例如免費遊戲
)

// Mechanic 是一種可替換的規則，註冊表依 ID 取用。
type Mechanic interface {
	ID() string
	Kind() Kind
	// Compile 檢查參數與款式資料（engine.md §4 V8），回傳綁定這一款的實例。不得依款式 id 分支。
	Compile(t *sim.Title, p Params) (Compiled, error)
}

// Params 是資料檔裡寫給這個機制的參數。
type Params interface {
	// Decode 把 mechanics[].params 解進 v；多出來的欄位是錯誤。
	Decode(v any) error
	// DecodeFile 把款式目錄裡的另一個檔解進 v（例如線的定義）。
	DecodeFile(name string, v any) error
}

// Compiled 是綁定某一款的機制。
type Compiled interface {
	sim.Step
	Info() Info
	// ExpectedReturn 是這個機制對一組輪帶的理論 RTP 貢獻（每單位總押注的期望贏分），精確有理數。
	ExpectedReturn(strips [][]sim.Symbol) (*big.Rat, error)
}

// Binder 是要用款式判獎機制的追加流程（例如免費遊戲要判子局的盤面、要算免費輪帶的期望值）。
// 載入器編譯完全部機制後，把判獎機制交給它；之後才開獎、才算期望值（engine.md §10 第 1 項）。
type Binder interface {
	Bind(evaluator Compiled) error
}

// Judge 是能對任意盤面判獎、並指出哪些格子中獎的判獎機制（engine.md §5.7：連消要對掉落後的盤面再判一次）。
type Judge interface {
	// Judge 對 window（索引同 sim.Spin.Window）判獎，照 Apply 的順序把每一筆贏分接在 wins 後面回傳。
	// hit 不是 nil 時與 window 等長，把參與任何一筆贏分的格子設成 true，其餘不動（呼叫端先清）。不保存狀態，呼叫端可以重複使用緩衝。
	Judge(window []sim.Symbol, hit []bool, wins []sim.Win) []sim.Win
	// Anchor 是 m：任何盤面有沒有中獎、前 m 輪哪些格子中獎，只由前 m 輪決定，與後面幾輪無關（1 ≤ m ≤ 輪數）。
	// 連消的窮舉靠它剪枝（engine.md §5.7）；說不出更小的 m 時回傳輪數，窮舉就不剪枝。
	Anchor() int
}

// Info 是機制在載入時宣告的性質。
type Info struct {
	Canonical   string // 標準參數字串，進版本雜湊（engine.md §3.6）
	MaxDraws    int    // 停點之外每局最多再抽幾次（名目值，不含拒絕重抽）；V13 檢查
	Units       int64  // 總押注是線注的幾倍；判獎機制必填
	Judge       string // 判獎機制的種類（就是它的 ID：lines、ways）；追加流程留空，用來檢查自己接得上哪些判獎（engine.md §5.6 V8）
	UsesScatter bool   // 是否使用 scatter 符號；V4 檢查
}

// Combo 是賠付組合表的一格：付錢的符號、連線數、倍數，以及單一條線上的組合數。
type Combo struct {
	Symbol sim.Symbol
	Count  int
	Pay    int64
	Ways   uint64
}
