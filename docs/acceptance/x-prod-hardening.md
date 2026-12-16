# X 上正式前資安必修（#114 P-15、P-19、P-06）與上線後補強：驗收條件

來源：協調線 2026-12-10 交辦（擁有者 12/10 拍板：#114 裡這幾條要在上正式環境前修完）。出處：P-15 是 #63「測試與檢查補強」（#62 審查），
P-19 是 #41 已知限制與交接 `docs/handoff/02-aws-infra-pr-spec.md`「realtime-arcade 這邊要配合的 workflow 改動」，P-06 是 #80 已知限制。
第一個 PR 做 P-15、P-19；P-06（內容安全政策）在第二個 PR 補上它的條件，第三個 PR 改成強制並補上資安審查（#146）指出的缺口。

| # | 條件 | 檢查方式 |
|---|---|---|
| XS1 | 部署腳本印進執行紀錄的主機端標準輸出、錯誤輸出、aws CLI 的錯誤，與寫給部署後檢查讀的輸出檔，都不含連線字串的帳號密碼（`postgres://`、`postgresql://` 與一般 `scheme://user:pass@`）：出現在一行中間、被引號包住、在多行或 CRLF 輸出的任一行、密碼含 `@` `/` `'` `"` `<` `>` 都要遮，沒寫 scheme 的 `帳號:密碼@主機` 也遮；`password=`、`DB_PASS=` 類鍵值（值帶跳脫的引號、沒引號的值含分號、逗號或跳脫的空白都整段遮）、Authorization 與 Bearer 的值、已知的權杖樣式、私鑰區塊、ARN 的帳號編號也遮 | `deploy/ci/ci.test.sh`「遮蔽」「TenantDeploy：… 有遮蔽」 |
| XS2 | 沒有秘密的輸出原樣保留（部署後檢查讀得到 `MemAvailable`）；單行 JSON 日誌只遮秘密所在的那一欄，主機名、映像摘要與後面的欄位留著；映像的「名稱:標籤@摘要」與 Go 測試輸出的 `--- PASS: Test…` 不當成秘密（只認這個形狀，`--- ` 後面的其他鍵值照樣遮）；遮不了（沒有 jq、規則壞掉）就不印原文，輸出檔留空、部署後檢查判未通過 | `deploy/ci/ci.test.sh`「原樣保留」「沒有 jq」「遮蔽失敗」 |
| XS3 | 任何 workflow 出現 `pull_request_target` 或 `workflow_run` 觸發就失敗；唯一的例外是審查 workflow（`review.yml`）的 `pull_request_target`，而它只能有這一個觸發、不得換雲端身分、不得掛 `environment`、不得呼叫可重用 workflow（job 層的 `uses:`）、不得用本地 action（步驟層的 `uses: ./`）、不得引用正式環境角色或整包秘密 | `scripts/check-workflow-triggers.sh`、`.test.sh` |
| XS4 | 能拿 OIDC 權杖的 workflow 只能由 `push`、`pull_request` 觸發（`schedule`、`workflow_dispatch`、`workflow_call` 這類在 main 情境或可被別處呼叫的觸發一律擋）。「能拿」看有沒有在用：宣告 `id-token: write` 或 `write-all`、有換身分或拿權杖的步驟、觸發含 `workflow_call`（沒寫 permissions 時繼承呼叫端的權杖）都算 | 同上 |
| XS5 | 引用正式環境角色（`ARCADE_PUSH_ROLE`、`ARCADE_DEPLOY_ROLE`）、用拿得到全部秘密的寫法（`toJSON(secrets)`、`secrets[運算式]`、`secrets: inherit`），或換到不認得的角色的 job 一定要掛 `environment: prod`；workflow 層的 `env` 不得引用正式環境角色；不得在 workflow 裡自己拿權杖或換身分（CLI、`AWS_ROLE_ARN`／`AWS_WEB_IDENTITY_TOKEN_FILE`、`ACTIONS_ID_TOKEN_REQUEST_*`、`getIDToken`，寫在鍵名也算） | 同上 |
| XS6 | 觸發與環境用 YAML 解析後的值判斷：字串、清單、字典（行內與區塊）、引號、跳脫字元、錨點都認得；有重複鍵、找不到觸發條件、解析不了都不放行 | 同上 |
| XS7 | 審查 workflow 的 review-passed 用基準分支的這支腳本掃 PR 的 workflow，PR 改不掉這道檢查 | `scripts/check-review-check.sh` 呼叫它；`check-workflow-triggers.test.sh` 驗證 |
| XS8 | `prod` 環境的保護規則由擁有者設定：必要審核者只有擁有者、管理員不能略過、只有 `main` 能部署 | 人工：共用筆記 `x-prod-env-protection.md` 的步驟；第一次上架照交接 02 驗收第 5 項對照 OIDC claim |

P-06（內容安全政策，PR 二；#80 已知限制）：

| # | 條件 | 檢查方式 |
|---|---|---|
| XS9 | 每款遊戲（以及同一個區塊範本的平台服務）在 `/<id>/` 底下的每個回應（頁面、前端檔、API、WebSocket）恰好帶一個內容安全政策：`default-src 'self'`、`connect-src` 放行 `'self'` 與自己網域的 `wss:`、`object-src`、`base-uri`、`frame-ancestors`、`form-action` 都是 `'none'`；大廳只帶自己的那一個 | `deploy/bundle/site.test.sh`「帶內容安全政策」「大廳只帶自己的內容安全政策」 |
| XS10 | 政策只用例外表（`deploy/bundle/site-check.sh` 的 `csp_allow`，每列寫理由）列的指令與來源：不放行 eval、內嵌腳本與樣式、外部字型網站、任何其他網域；每個服務那段恰好一行、放在 `handle_path` 第一層、不用附加或延後的寫法、指令不重複、必要的指令都在 | `deploy/bundle/check.test.sh`「內容安全政策…」「WebSocket 放行別的網域」等 12 案 |
| XS11 | 走 edge 的 L6（給了 `L6_LOBBY`）查每款頁面的標頭，並收 Playwright 那局的違規（強制與只回報都算），0 則才通過；本機一款一個埠的冒煙不查 | `deploy/smoke/l6.test.sh`「走 edge：…」8 案與「沒給 L6_LOBBY 時不查內容安全政策」 |
| XS12 | 三款在強制的政策下照樣打完一局、沒有違規：先在預備環境用只回報跑過一輪 L6，瀏覽器回報 0 則才改成強制；搶記憶體的 PixiJS 預設要 eval，改載入官方的 `pixi.js/unsafe-eval` | 預備環境 L6 的報告（PR 三的說明附執行紀錄） |

P-06 補強（PR 三；#146 資安審查）：

| # | 條件 | 檢查方式 |
|---|---|---|
| XS13 | 正式環境（`arcade`）的部署包只收強制的 `Content-Security-Policy`，只回報在建置時就失敗（沒有 `report-uri`，只回報在正式等於沒有政策）；預備環境可以改回只回報試新的政策 | `deploy/bundle/check.test.sh`「正式包的內容安全政策只回報」與「預備環境的內容安全政策改回只回報照樣通過」 |
| XS14 | 那一行以外動到這個標頭的寫法一律擋：內層 handle 的區塊寫法、帶比對器的標頭行、`reverse_proxy` 的 `header_down`、名稱帶萬用字元或變數的標頭操作、站台最外層、不是服務的 `handle_path`、大廳多一行；站台設定不用 `import` | `deploy/bundle/check.test.sh`「內層 handle 用區塊寫法刪掉政策」等 9 案 |

上線後補強（PR 四；#114 對帳，P-26 的緩解補到遷移那一步）：

| # | 條件 | 檢查方式 |
|---|---|---|
| XS15 | 拿資料庫連線字串（`<專案>_database_url`）的容器都設 `PGREQUIREAUTH=scram-sha-256`，照秘密判斷、不照容器種類（遷移容器、搶記憶體伺服器，之後新加的也算）：資料庫的名稱被冒用時，對方要求明文或 MD5 密碼、或不驗證直接放行，連線都在送出密碼與 SQL 之前中止；沒設或放寬的部署包在建置時就失敗 | `deploy/bundle/check.test.sh`「遷移容器沒限制資料庫的驗證方式」「伺服器的資料庫驗證方式放寬到明文密碼」；遷移工具對假資料庫的實測見 `docs/references.md`「pgx v5.13.0 限制資料庫驗證方式」 |
| XS16 | 映像裡的遷移工具（goose，用 `tools/go.mod` 建）的 pgx 和主模組同版，都等於 `docs/references.md` 登記的版本 | `scripts/check-versions.sh`「tools/go.mod 的 pgx（遷移工具 goose 的驅動）」 |
