// Package shared 讓 Go 端以 go:embed 讀取與前端共用的資料檔（路徑檔），兩邊吃同一份位元組。
package shared

import _ "embed"

// PathsJSON 是 shared/paths.json 的內容（game-rules §5）。
//
//go:embed paths.json
var PathsJSON []byte
