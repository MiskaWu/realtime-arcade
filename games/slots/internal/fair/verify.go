package fair

import (
	"errors"
	"fmt"
	"strconv"
	"strings"

	"github.com/MiskaWu/realtime-arcade/games/slots/internal/sim"
)

// ErrVerify 是驗算失敗；errors.As 到 *VerifyError 可以取得不一致的欄位。
var ErrVerify = errors.New("驗算失敗")

// Mismatch 是一個不一致的欄位：紀錄上寫的，與重算出來的。
type Mismatch struct {
	Field    string // 例如 commit、stops[2]、wins[0].amount
	Recorded string
	Computed string
}

// VerifyError 列出全部不一致的欄位。
type VerifyError struct {
	Mismatches []Mismatch
}

// Error 指出每一個不一致的欄位。
func (e *VerifyError) Error() string {
	parts := make([]string, len(e.Mismatches))
	for i, m := range e.Mismatches {
		parts[i] = fmt.Sprintf("%s：紀錄 %s、重算 %s", m.Field, m.Recorded, m.Computed)
	}
	return ErrVerify.Error() + "：" + strings.Join(parts, "；")
}

// Unwrap 讓 errors.Is(err, ErrVerify) 成立。
func (e *VerifyError) Unwrap() error { return ErrVerify }

// Verify 以揭露的伺服器種子驗算一局（game-rules §9 的第 1–4 步）；find 依版本雜湊取回款式資料（engine.Catalog.Machine）。
// 不一致時回傳 *VerifyError。序號連續、同一期版本相同（第 5 步與第 1 步的後半）要整個種子期的局，不在這裡。
//
// 線注是每局的輸入、不在承諾裡：這裡核對總押注、每條線的贏分與總贏分都由它算出，改其中任何一個都會被抓到；
// 但是把線注和所有跟著它走的欄位一起照比例改，光看這一局看不出來，要靠帳本的分錄。
func Verify(server Seed, r Round, find func(hash [32]byte) (*sim.Machine, bool)) error {
	var d diff
	if check(&d, "rules_version", r.RulesVersion, sim.RulesVersion); d.err() != nil {
		return d.err() // 不認得的規則版本，往下算沒有意義
	}
	m, ok := find(r.VersionHash)
	if !ok {
		d.add("version_hash", fmt.Sprintf("%x", r.VersionHash), "找不到這一版的款式資料")
		return d.err()
	}
	want, err := Play(m, server, r.Input)
	for _, bad := range []struct {
		err             error
		field, recorded string
	}{
		{ErrClientSeed, "client_seed", strconv.Quote(r.ClientSeed)},
		{ErrNonce, "nonce", strconv.FormatUint(r.Nonce, 10)},
		{sim.ErrLineBet, "line_bet", strconv.FormatInt(r.LineBet, 10)},
	} {
		if errors.Is(err, bad.err) {
			d.add(bad.field, bad.recorded, err.Error())
			return d.err()
		}
	}
	if err != nil {
		return fmt.Errorf("重算這一局: %w", err)
	}

	check(&d, "commit", fmt.Sprintf("%x", r.Commit), fmt.Sprintf("%x", want.Commit))
	check(&d, "version_hash", fmt.Sprintf("%x", r.VersionHash), fmt.Sprintf("%x", want.VersionHash))
	check(&d, "title_id", r.TitleID, want.TitleID)
	check(&d, "version_id", r.VersionID, want.VersionID)
	check(&d, "total_bet", r.TotalBet, want.TotalBet)
	checkEach(&d, "stops", r.Stops, want.Stops)
	checkEach(&d, "window", r.Window, want.Window)
	checkWins(&d, "wins", r.Wins, want.Wins)
	checkEach(&d, "values", r.Values, want.Values)
	// 子局的數目由基本局的盤面決定；每一轉的停點或面額接著同一個亂數序列算（game-rules §9.1、§9.2）。
	if check(&d, "subs", fmt.Sprintf("%d 轉", len(r.Subs)), fmt.Sprintf("%d 轉", len(want.Subs))) {
		for i, s := range want.Subs {
			at := fmt.Sprintf("subs[%d].", i)
			check(&d, at+"index", r.Subs[i].Index, s.Index)
			checkEach(&d, at+"stops", r.Subs[i].Stops, s.Stops)
			checkEach(&d, at+"window", r.Subs[i].Window, s.Window)
			checkWins(&d, at+"wins", r.Subs[i].Wins, s.Wins)
			checkEach(&d, at+"values", r.Subs[i].Values, s.Values)
		}
	}
	check(&d, "total_win", r.TotalWin, want.TotalWin)
	return d.err()
}

func checkWins(d *diff, field string, recorded, computed []Win) {
	if !check(d, field, fmt.Sprintf("%d 筆", len(recorded)), fmt.Sprintf("%d 筆", len(computed))) {
		return
	}
	for i, w := range computed {
		at := fmt.Sprintf("%s[%d].", field, i)
		check(d, at+"line", recorded[i].Line, w.Line)
		check(d, at+"symbol", recorded[i].Symbol, w.Symbol)
		check(d, at+"count", recorded[i].Count, w.Count)
		check(d, at+"multiplier", recorded[i].Multiplier, w.Multiplier)
		check(d, at+"amount", recorded[i].Amount, w.Amount)
	}
}

// diff 收集不一致的欄位。
type diff struct {
	list []Mismatch
}

func (d *diff) add(field, recorded, computed string) {
	d.list = append(d.list, Mismatch{Field: field, Recorded: recorded, Computed: computed})
}

func (d *diff) err() error {
	if len(d.list) == 0 {
		return nil
	}
	return &VerifyError{Mismatches: d.list}
}

func check[T comparable](d *diff, field string, recorded, computed T) bool {
	if recorded != computed {
		d.add(field, fmt.Sprintf("%#v", recorded), fmt.Sprintf("%#v", computed))
		return false
	}
	return true
}

func checkEach[T comparable](d *diff, field string, recorded, computed []T) {
	if !check(d, field, fmt.Sprintf("%d 項", len(recorded)), fmt.Sprintf("%d 項", len(computed))) {
		return
	}
	for i := range computed {
		check(d, fmt.Sprintf("%s[%d]", field, i), recorded[i], computed[i])
	}
}
