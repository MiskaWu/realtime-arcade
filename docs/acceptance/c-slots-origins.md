# C 老虎機的允許來源清單：驗收條件

來源：[#114](https://github.com/MiskaWu/realtime-arcade/issues/114) 的 P-08（低：允許來源清單 `MR_ALLOWED_ORIGINS` 沒擋 `*`，啟動時也不印出清單）。這裡只做老虎機（一次只動一款遊戲）。
寫於 2026-12-24（台北），在實作之前；`TestLoadAllowedOrigins` 先寫、改之前紅過（11 個錯）。

| # | 條件 | 檢查方式 |
|---|---|---|
| AO1 | 清單裡任何一項會比對到任意網站（`*`、`*.*`、`*:*`、`https://*`，混在正常的網域裡也算）就拒絕啟動，錯誤包 `ErrInvalid`；判斷照 coder/websocket v1.8.15 的比法（樣式含「://」比「協定://主機」，否則比主機與埠，轉小寫後 `path.Match`） | `TestLoadAllowedOrigins` |
| AO2 | 寫錯的樣式（`path.Match` 報錯，例如 `arcade[.example.com`）在啟動時就拒絕，不等第一條帶 Origin 的連線 | `TestLoadAllowedOrigins` |
| AO3 | 正常的寫法照收：沒設（只允許同源）、網域、網域加埠、子網域的萬用字元、帶協定 | `TestLoadAllowedOrigins` |
| AO4 | 啟動日誌的設定欄位印出生效的允許來源清單（`allowed_origins`） | `TestLoadAllowedOrigins` |
| AO5 | 部署設定目前沒有設這個變數，上線照舊只允許同源、不會因為這次改動起不來 | `git grep -n ALLOWED_ORIGINS -- ':!*.go'` 沒有結果 |
