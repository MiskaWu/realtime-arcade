// Package roundwin 是局紀錄（pb.Round）的贏分怎麼加：基本局的每一筆、追加流程（免費遊戲、鎖定重轉、連消的掉落）
// 每一轉的每一筆，再加收集條滿格的付出（game-rules §9.1–§9.4；伺服器的 settle.Round.TotalWin 就是這樣組成的）。
// 自己對帳的用戶端（bot、演練日）一律用 Sum 和總贏分比，不各自手寫加總：各自寫的版本漏了收集條，滿格那一局就誤報（L-1608）。
package roundwin

import pb "github.com/MiskaWu/realtime-arcade/gen/go/slots/v1"

// Sum 是 r 的贏分明細加總；伺服器照規格結算的局，它等於 r.TotalWin。
func Sum(r *pb.Round) int64 {
	var sum int64
	for _, w := range r.GetWins() {
		sum += w.GetAmount()
	}
	for _, f := range r.GetFreeSpins() {
		for _, w := range f.GetWins() {
			sum += w.GetAmount()
		}
	}
	return sum + r.GetMeterPaid()
}
