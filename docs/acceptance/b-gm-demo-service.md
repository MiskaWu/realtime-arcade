# B GM 的示範那一份部署成自己的服務 gm-demo（ADR-0007 B5）

來源：[ADR-0007](../adr/0007-gm-prod.md) 第 4 題定案乙、B5；協調線 2026-12-19 分派：示範版自己的進入點與單元、大廳連結改指示範版、預設切過去。
前一步是 [g-gm-split-modes](g-gm-split-modes.md)（B4，GM 這一側的兩種模式）。

部署工具要求每個平台服務有自己的進入點目錄（`platform/<id>/cmd/server`），映像裡的執行檔與單元的 `Entrypoint` 都照服務名稱。
示範那一份用的是 GM 的程式，所以 GM 的伺服器搬進可以被引用的 `platform/gm/server`，兩個進入點各自只有幾行：
`platform/gm/cmd/server`（服務 `gm`，網址 `/gm/`）與 `platform/gm-demo/cmd/server`（服務 `gm-demo`，網址 `/gm-demo/`）。
兩種並存的做法（`MR_GM_MODE=both`）還留著給本機與 L4，B5 上線之後連同為了混在一起寫的規則一起拆掉。

| # | 條件 | 檢查方式 |
|---|---|---|
| DS1 | GM 的進入點沒設 `MR_GM_MODE` 時是只正式；`both` 是兩種並存；`official`、`demo` 照舊；其他值起不來 | `internal/app` 的設定測試 |
| DS2 | 示範的進入點只跑示範：`MR_GM_MODE` 沒設或 `demo` 才起得來，其他值起不來；給了正式帳號、稽核紀錄的資料夾、憑據或任何遊戲的 GM 監聽埠也起不來；起來之後帳號＋金鑰登入回 404 | `server` 的測試 |
| DS3 | 網址前綴跟著模式：示範的頁面、樣式表、腳本與 API 都在 `/gm-demo/` 底下，直接連服務時 `/gm-demo` 轉到 `/gm-demo/`、`/gm/` 是 404；只正式與兩種並存在 `/gm/`。只正式頁的「用示範身分進入」連到示範的前綴 | `server` 的頁面與路由測試；L4 `modes.spec.ts` |
| DS4 | 部署宣告多一個平台服務 `gm-demo`，兩個環境都放；映像多一個 `/app/gm-demo/server` | `deploy/ci/services.sh` 的宣告檢查；`services.sh dirs server` |
| DS5 | `gm-demo` 的單元：範本單元（a/b 位子）、`Entrypoint=/app/gm-demo/server`、只掛 edge；環境變數恰好是 `MR_ADDR`、關機期限、信任的 edge 位址、`MR_STAGE`、記憶體上限五個；沒有秘密、沒有卷、沒有依環境的設定 | `deploy/bundle/check.test.sh` |
| DS6 | 兩張依環境的設定表（`secrets.tsv`、`vars.tsv`）給 `gm-demo` 任何一列，或它的範本留了 `__PER_ENV__`、帶秘密、掛卷、設狀態資料夾、寫 `MR_GM_…` 變數、換了進入點或少了環境，範本檢查就擋下（`lint.sh` 的 `no_per_env`、`plat_env`） | `deploy/bundle/lint.test.sh` |
| DS7 | GM 的單元不加模式的變數（沒設就是只正式），照舊掛自己的卷與依環境的設定 | `deploy/bundle/check.test.sh` |
| DS8 | 站台：`/gm-demo/` 照遊戲一樣轉送、前綴剝掉、補斜線、管理路徑 404、覆寫 `X-Real-IP` | `deploy/bundle/site.test.sh`；`site-check.sh` |
| DS9 | 大廳：「GM 後台」那一格（免登入）連到 `/gm-demo/`，排在正式那一格前面；正式那一格寫要帳號、連到 `/gm/`。部署了的服務每一個都在大廳上（L6 照每一格打 `healthz`） | `web-lobby/render.test.sh`；`deploy/bundle/check.test.sh`、`site.test.sh` |
| DS10 | 示範的登入頁截圖在 `/gm-demo/` 照舊三種尺寸 | `make gm-shots`：`gm-mode-demo-*` |
