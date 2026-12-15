# C 老虎機公開埠的保留路段一律 404：驗收條件

來源：issue #44 的老虎機那一半（搶記憶體在 #175 修過，L-906 的缺口列了老虎機）。實測：老虎機公開埠的 `/debug`、`/debug/`、`/metrics/x` 回首頁、狀態 200；`/debug/pprof/` 這類子路徑與 `/metrics` 本身才是 404。

| # | 條件 | 檢查方式 |
|---|---|---|
| D1 | 保留路段（`/debug`、`/metrics`、`/arcadeops`）本身、尾端斜線與底下任何路徑都是 404，不退回首頁 | `TestRoutes`（`/debug`、`/debug/`、`/metrics/`、`/metrics/x`、`/arcadeops`、`/arcadeops/` 得 404；改之前 `/debug`、`/debug/`、`/metrics/x` 是 200） |
| D2 | 開頭剛好相同的前端路由照常回首頁 | `TestRoutes`（`/debugger`、`/metricsx`、`/arcadeopsx` 得 200） |
| D3 | 保留路段收斂成一張表、判斷只有一處，新增保留路段是加一筆 | 程式審查（`noFallbackSegments`、`isNoFallback`） |
| D4 | `/arcadeops` 不管什麼方法都 404 的既有行為不變 | `TestArcadeopsPathsAreNotOnThePublicPort` |
