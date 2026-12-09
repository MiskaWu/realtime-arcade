package gameday

import "testing"

// 判定清單的每一條都要擋：只有那一項不是 0，其他全對，判定也要不通過（拿掉清單任何一條，這裡就紅）。
func TestFinishFailsOnEachProblem(t *testing.T) {
	ok := &Result{Game: GameID, Rows: 1}
	ok.finish()
	if !ok.OK {
		t.Fatalf("沒有任何問題應通過：%s", ok.Verdict)
	}
	for name, mod := range map[string]func(r *Result){
		"一列都沒對到":   func(r *Result) { r.Rows = 0 },
		"對不上的列":    func(r *Result) { r.Mismatched = 1 },
		"差額":       func(r *Result) { r.DiffPoints = 1 },
		"快照對不上":    func(r *Result) { r.SnapshotRebases = 1 },
		"不守恆的列":    func(r *Result) { r.Unconserved = 1 },
		"重複結算":     func(r *Result) { r.Duplicates = 1 },
		"伺服器少記":    func(r *Result) { r.MissingOnServer = 1 },
		"bot 少記":   func(r *Result) { r.MissingOnBot = 1 },
		"沒打完、沒對到":  func(r *Result) { r.Unverified = 1 },
		"被接受的惡意輸入": func(r *Result) { r.Malicious.Accepted = 1 },
		"bot 錯誤":   func(r *Result) { r.Errors = map[string]int{"join: HTTP 503": 1} },
	} {
		t.Run(name, func(t *testing.T) {
			r := &Result{Game: GameID, Rows: 1}
			mod(r)
			r.finish()
			if r.OK {
				t.Fatalf("應不通過：%s", r.Verdict)
			}
		})
	}
}
