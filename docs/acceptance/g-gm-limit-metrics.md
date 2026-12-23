# G GM 的限流擋下次數輸出到 /metrics

來源：協調線 2026-12-24 分派的收尾工作：GM 被限流時只回 429、沒有計數，管理埠的 `/metrics` 看不到；`platform/sourcelimit/README.md` 的使用者表與百家樂待辦過時。

GM 有五種限流（`platform/gm/internal/api/limit.go`）：以來源為鍵的讀取、登入、寫入三種（`platform/sourcelimit` 的 `Rate`），以全體為鍵的寫入、以帳號為鍵的查局紀錄兩種（GM 自己的權杖桶）。
命名照三款遊戲接 `Rate.Stats()` 的慣例（`<服務>_<哪一種>_sources`、`_limited_total`、`_dropped_total`），前綴 `gm_`。

| # | 條件 | 檢查方式 |
|---|---|---|
| LM1 | 五種限流各擋下一次，API 的統計就在那一種多 1、其他四種不動 | `platform/gm/internal/api` 的 `TestRateLimitsAreCounted` |
| LM2 | 管理埠的 `/metrics` 有 `gm_read_*`、`gm_login_*`、`gm_write_*` 三組（來源數、擋下次數、表滿擠掉次數）與 `gm_write_global_limited_total`、`gm_lookup_limited_total`；登入被擋一次，`gm_login_limited_total` 是 1；Go 與程序的基本指標照舊在；公開埠照舊沒有 `/metrics` | `platform/gm/internal/app` 的 `TestMetricsCountRateLimits`、`TestServeDrains` |
| LM3 | `platform/sourcelimit/README.md` 的使用者表照現在各服務實際怎麼用寫；已經做完、不再成立的待辦與接法對照表刪掉 | 人工對照 `grep` 各服務的 `sourcelimit` 用法 |
