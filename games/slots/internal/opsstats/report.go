package opsstats

import (
	"bufio"
	"bytes"
	"encoding/hex"
	"io/fs"
	"math/big"
	"strings"
)

// 數學報告摘要表的兩列（games/slots/internal/mathreport 的 markdown.go 產生）。
const (
	varianceRow = "變異數（總押注²）"
	hashRow     = "版本雜湊"
)

// Variances 從已提交的數學報告讀出每個版本的整轉變異數（每單位總押注的派彩變異數，SPEC §6.1）。
// 欄位用「版本雜湊」那一列對到 hashes（版本 id → 載入時算出的雜湊），所以款式資料改了而報告沒重新產生時，
// 那個版本讀不到、不帶 σ²（後台不畫容許帶）；報告與資料一致由 CI 的 TestReportsUpToDate 保證。
// 伺服器啟動時不重算：第一款的全窮舉要走 2,430 萬種停輪。
func Variances(reports fs.FS, title string, hashes map[string][32]byte) map[string]*big.Rat {
	b, err := fs.ReadFile(reports, title+"/math-report.md")
	if err != nil {
		return nil
	}
	rows := map[string][]string{}
	sc := bufio.NewScanner(bytes.NewReader(b))
	for sc.Scan() {
		cells := splitRow(sc.Text())
		if len(cells) > 1 && (cells[0] == varianceRow || cells[0] == hashRow) {
			rows[cells[0]] = cells[1:]
		}
	}
	vars, hs := rows[varianceRow], rows[hashRow]
	out := map[string]*big.Rat{}
	for id, want := range hashes {
		for i, cell := range hs {
			got, err := hex.DecodeString(strings.Trim(cell, "` "))
			if err != nil || !bytes.Equal(got, want[:]) || i >= len(vars) {
				continue
			}
			frac, _, _ := strings.Cut(vars[i], "≈")
			if r, ok := new(big.Rat).SetString(strings.TrimSpace(frac)); ok && r.Sign() > 0 {
				out[id] = r
			}
		}
	}
	return out
}

// splitRow 把 markdown 表格的一列切成格；不是表格列回 nil。
func splitRow(line string) []string {
	line = strings.TrimSpace(line)
	if !strings.HasPrefix(line, "|") || !strings.HasSuffix(line, "|") {
		return nil
	}
	parts := strings.Split(strings.Trim(line, "|"), "|")
	for i := range parts {
		parts[i] = strings.TrimSpace(parts[i])
	}
	return parts
}
