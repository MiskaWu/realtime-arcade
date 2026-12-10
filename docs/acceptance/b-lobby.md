# B 線：預備環境的大廳

來源：協調線 2026-12-09 給 B 線的工作說明與同日的補充（擁有者同日「差不多要開始先串起來」，隔天要做作品頁；補充：大廳也串營運後台、GM 後台）；交接 05 第 7 項的條件「加大廳時遊戲的網址不用改」，以及「大廳只列 release/manifest.json 裡的遊戲，預備環境列全部並標示未上架」；標示的用字擁有者同日定為「預覽版」。
版面照平台風格與大廳狀態稿（`platform/web/ui-kit/design/screens-and-states.md` §7）；先求有，不加登入、不加統計。

| 編號 | 條件 | 檢查方式 |
|---|---|---|
| LB1 | 網站根目錄（GET、HEAD）回大廳頁，是 UTF-8 的 HTML | `deploy/bundle/site.test.sh`（實際跑 Caddy）；L6 的「大廳：GET /」 |
| LB2 | 每款遊戲的網址照舊（`/<遊戲>/`、`/<遊戲>` 308 補斜線、前綴剝掉），大廳的「開始」連到它 | `site.test.sh`；`web-lobby/render.test.sh`；L6 的「大廳：「開始」… 連得到」 |
| LB3 | 根目錄其他路徑與其他方法照舊 404，不落到任何一款（沒部署的後台 `/backoffice/`、`/gm/` 也是 404，見 LB10） | `site.test.sh`；`deploy/bundle/check.sh`（`@lobby` 只比對 `/` 的 GET、HEAD） |
| LB4 | 預備環境列出放了的每一款，沒在上架清單的標「預覽版」，說明寫「還沒正式推出，可以先玩」；正式環境只列上架的，不出現「預覽版」；沒放的遊戲不列 | `render.test.sh`；`check.sh`；`site.test.sh`（只放搶記憶體的站台）；L6 的「大廳：列出／沒列」 |
| LB5 | 每張卡有名稱、一句話介紹、進入按鈕；新遊戲沒有卡就產生不出部署包 | `render.test.sh`；`check.sh` |
| LB6 | L6 冒煙多一組「大廳列出每款並連得到」，預備與正式環境的部署後都跑 | `deploy/smoke/l6.test.sh`；`image.yml`、`release.yml` 的 `L6_LOBBY` |
| LB7 | 手機橫向（844×390、915×412）與桌機（1280×720、1920×1080）都能用：卡片不被截掉、主要動作在卡片右下且整張卡都點得到、觸控目標至少 44、文字不小於 12 px、「說明」展開後的完整句在畫面內且不推擠頁尾 | 截圖附在 PR；`ux-reviewer` 審查 |
| LB8 | 頁面有「純積分，無儲值、無兌換」（驗收 B13） | `render.test.sh`；`check.sh` |
| LB9 | 頁面不用腳本、不載入外部資源（CSP `default-src 'none'`），內容不會被 Caddy 當成佔位換掉 | `site.test.sh`（標頭與逐字比對）；`render.test.sh`；`check.sh` |
| LB10 | 遊戲後面列後台（營運後台 `/backoffice/`、GM 後台 `/gm/`），只列這個環境部署了的（`deploy/services.json` 的 `envs` 與 `server`）：那一格是「開啟」連到 `/<後台>/`；沒部署的不列、網址是一般的 404，一格都沒有時後台區不出現；後台不和遊戲同名 | `render.test.sh`；`check.sh`（`check.test.sh`：大廳列了沒部署的後台、連結指到沒部署的後台）；`site.test.sh` |
