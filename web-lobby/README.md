# 大廳（web-lobby）

網站根目錄的大廳頁：列出這個環境放的每一款，每款有名稱、一句話介紹與「開始」（連到 `/<遊戲>/`）；沒上架的標「預覽版」（還沒正式推出、可以先玩）。
遊戲後面列後台（營運後台、GM 後台），還沒上線的標「建置中」、不連過去。
部署時整頁寫進站台設定，由 edge-caddy 直接回（不多一個容器），怎麼接、標頭與限制見 [deploy/README.md](../deploy/README.md)「大廳」。
驗收條件：[docs/acceptance/b-lobby.md](../docs/acceptance/b-lobby.md)。

## 檔案

| 檔案 | 內容 |
|---|---|
| `catalog.json` | 目錄：`games` 一張遊戲卡一筆、`backoffice` 一格後台一筆，大廳照這裡的順序排 |
| `lobby.html` | 整頁的範本：樣式、縮圖（內嵌 SVG）、頂列與頁尾；`__LOBBY_CARDS__`、`__LOBBY_NOTE__`、`__LOBBY_BAR_NOTE__`、`__LOBBY_TOOLS__` 由 `render.sh` 換掉（留下沒換的就失敗） |
| `render.sh` | `render.sh <上架的遊戲> <遊戲…>` 印出整頁；`deploy/bundle/build.sh` 呼叫它 |
| `render.test.sh` | `render.sh` 的回歸測試（CI 在 `image.yml` 的 bundle job 跑） |

本機看頁面：`web-lobby/render.sh "" baccarat memory-rush slots > /tmp/lobby.html`，用瀏覽器開那個檔。

## 加一張遊戲卡

在 `catalog.json` 的 `games` 加一筆：

| 欄位 | 必填 | 說明 |
|---|---|---|
| `id` | 是 | 這張卡的名字（小寫英數與連字號），用在 `data-testid="lobby-card-<id>"`、`lobby-start-<id>`，不能重複 |
| `game` | 否 | 這張卡屬於哪個伺服器（`games/<遊戲>`），沒寫就是 `id`。只有這個環境放了這款，卡才出現；「預覽版」也看它在不在 `release/manifest.json` |
| `path` | 否 | 「開始」連到哪裡，要在 `/<game>/` 底下；沒寫就是 `/<game>/` |
| `name`、`kind`、`blurb` | 是 | 名稱、類型標籤、一句話介紹 |
| `art` | 是 | 占位縮圖：`lobby.html` 裡 `id="art-<art>"` 的那張（目前有 `circuit`、`cards`、`reels`） |

老虎機第二款（霓虹礦坑）的前端合併後加一筆 `"id": "neon-quarry", "game": "slots", "path": "/slots/<那一款的網址>"`。
同一款可以有好幾張卡；反過來，這個環境放了的每一款至少要有一張，少了就產生不出部署包。

## 後台

`backoffice` 每筆一格：`id`（就是網址前綴 `/<id>/`，不能和任何遊戲同名）、`name`、`kind`、`blurb`。不分環境都列。

目前都還沒上線：大廳一律標「建置中」、不連過去，站台設定預留 `/<id>/` 回 503「建置中」；兩邊從同一筆來，`deploy/bundle/check.sh` 核對一致。
接上時改成連結並換成轉送，步驟在 [deploy/README.md](../deploy/README.md)「大廳」的後台那條。

## 文字的限制

文字欄位不能有換行、tab、反斜線（`render.sh` 會擋）；大括號會跳脫成 `&#123;` `&#125;`，照字面顯示。範本自己不能寫「`{` 後面緊接非空白」（Caddy 會當佔位：`{path}` 換成請求的值、`{file./路徑}` 讀主機上的檔、`{$VAR}` 讀環境變數），CSS 規則寫成「`{` 加空白」或把 `{` 放行尾；連 CSS 註解都會送出去：
正式環境的頁面不能出現「預覽版」這三個字（`render.test.sh` 會抓），註解裡別寫。

## 設計

照平台風格（`art/styles/platform/tokens.json`，擁有者 2026-12-08 核准）與大廳狀態稿（`platform/web/ui-kit/design/screens-and-states.md` §7、`screens/lobby-normal-*.png`）的「一般」狀態：
桌機一排三張卡、置中，頂列與頁尾的左右緣跟內容對齊；手機橫向（高 ≤ 480）頂列縮成「RA」、右側放「預覽版」的短說明，標題收進讀屏、卡片橫向捲動並延伸到視窗邊緣；
大螢幕（寬 ≥ 1600 且高 ≥ 1000）字級與按鈕放大、整塊上下置中。
「開始」是每張卡右下的主要按鈕，整張卡都點得到，按下有按下色；卡片外框用可點元件的 borderStrong；觸控目標至少 44；「預覽版」是中性色外框的標籤，後台的「建置中」是靠右的一行字（不像按鈕），意思都靠文字。
頁尾是 `inline` 聲明，固定在視窗底部（內容比視窗高時也看得到）：「說明」展開的完整句浮在頁尾上方，不推擠頁尾、不掉出視窗；焦點框畫在內側。

這一版先求有：沒有登入、連線膠囊、線上人數、載入與錯誤狀態（頁面是靜態的，沒有要取的資料）；縮圖是程式畫的占位，素材進來再換。

目錄用 JSON 不用 YAML：部署 job 只有 `jq`（和 `release/manifest.json` 同一套讀法），讀 YAML 要多裝 Go 與 yq。
