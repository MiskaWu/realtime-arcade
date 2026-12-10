// Package sim 是老虎機一局的計算（docs/spec/engine.md §6）：抽停點、組盤面、依序套用機制、彙總贏分。
// 憲法第 2 條：純函式，輸出只由款式模型、亂數來源與線注決定；亂數由呼叫端以 Source 注入。
package sim

// RulesVersion 見 game-rules §13：§4 的亂數、§5 的判獎、§6 的結算語意。會改變「同輸入同結果」的修改都要加一。
const RulesVersion uint32 = 1

// 數值上限。倍數 × 線數 × 線注在上限內不會溢位 int64：10^9 × 5^6 × 10^3 < 2^63。
const (
	MaxLineBet = 1000          // engine.md §4 V5
	MaxPay     = 1_000_000_000 // 單一組合的線注倍數
	// MaxUnits 是總押注的單位數上限（engine.md §5.4 V8）：5^6，和 lines 的線數上限（盤面最大 6 輪 5 列、線兩兩不同）相同，
	// 所以總押注 = 單位數 × 線注最多 5^6 × 10^3。
	MaxUnits = 15_625
)

// Symbol 是符號在款式符號表裡的序號。
type Symbol uint8

// NoSymbol 代表沒有這個符號（例如款式沒有 wild）。
const NoSymbol Symbol = 0xff

// SymbolKind 是符號的種類。
type SymbolKind uint8

// 符號的種類（engine.md §3.2）。
const (
	Normal SymbolKind = iota + 1
	Wild
	Scatter
)

// SymbolDef 是一個符號的定義。Code 用在輪帶字串，ID 用在資料檔、協定與紀錄。
type SymbolDef struct {
	Code string
	ID   string
	Name string
	Kind SymbolKind
}

// Title 是一款老虎機各版本共用的規則：盤面、符號、賠付表。建立後不得修改。
type Title struct {
	ID      string
	Name    string
	Reels   int
	Rows    int
	Symbols []SymbolDef
	// Pays[符號][連線數] 是線注倍數，每列長度 Reels+1；沒有賠付的格子是 0。
	Pays [][]int64
}

// Wild 回傳 wild 符號；沒有時是 NoSymbol。
func (t *Title) Wild() Symbol {
	for i := range t.Symbols {
		if t.Symbols[i].Kind == Wild {
			return Symbol(i)
		}
	}
	return NoSymbol
}
