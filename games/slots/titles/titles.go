// Package titles 把每一款老虎機的資料檔包進執行檔。一款一個目錄，格式見 games/slots/docs/spec/engine.md §3；
// 新增一款只加目錄，不改這個檔。
package titles

import "embed"

// Default 是沒指定款式時用的那一款：演練計畫與 bot 指令沒寫款式時、前端網址沒帶款式時（games/slots/web/src/shared/title.ts 的 pickTitle）。
// 款式照 id 排序，新增的款式可能排在它前面（例如 neon-geode），所以寫明是哪一款，不取排第一的。
const Default = "neon-orchard"

// FS 是全部款式的資料；第一層目錄名就是款式 id。
//
//go:embed */*.yaml */reels/*.yaml
var FS embed.FS

// Reports 是每一款已提交的數學報告；營運統計從裡面讀每個版本的變異數（games/slots/internal/opsstats）。
// 報告與資料一致由 games/slots/internal/mathreport 的 TestReportsUpToDate 保證。
//
//go:embed */math-report.md
var Reports embed.FS
