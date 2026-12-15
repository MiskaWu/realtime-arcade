# G GM 後台：頁面上的「帳號＋金鑰」登入：驗收條件

來源：協調線分派（2026-12-11）：「GM 頁面的『帳號＋金鑰』登入表單由你做……這個表單直接照現有登入區塊的樣式做即可」；整體目標是擁有者的「預備站上 GM 後台能真的登入、查玩家、對百家樂做積分調整」，這一項只做登入與登出。帳號與 API 見 [gm-web-api.md](gm-web-api.md) W19–W23、[ADR-0005](../adr/0005-gm-backoffice.md) 決策 6。

範圍：`platform/gm/cmd/server` 的頁面在本機與預備環境多一個登入區塊與主控台腳本 `static/console.js`；`internal/app` 讓直接連服務時頁面打得到 API。
不在這一項：登入後的玩家查詢、積分調整、申請的核准與駁回（見 [g-gm-console-ops.md](g-gm-console-ops.md)）；四種網路條件（腳本只有登入與登出兩個請求，失敗時照實顯示，沒有重連狀態）；腳本的瀏覽器自動化測試在後來的 [g-gm-console-e2e.md](g-gm-console-e2e.md) 補上，下表的檢查方式已改指向它的測試檔。

| # | 條件 | 檢查方式 |
|---|---|---|
| C1 | 頁面有帳號＋金鑰的登入區塊（2026-12-16 起收在示範身分入口下面，只在有正式帳號的環境出現，[g-gm-demo-entry](g-gm-demo-entry.md) D1）：帳號、金鑰兩欄（金鑰是密碼欄，兩欄都標了瀏覽器的自動填入用途），主要按鈕「登入」在卡片右下 | `platform/gm/cmd/server/console_test.go`：頁面的登入表單、預備環境的頁面；`server_test.go`：安全標頭 |
| C2 | 表單本身送不出去，只由腳本送：沒有 `action`、`method="post"`，CSP 的 `form-action 'none'` 擋下預設送出，金鑰不會退回 GET 進到網址與日誌 | `console_test.go`：頁面的登入表單、主控台的 CSP |
| C3 | 頁面的 CSP 只准同源的腳本檔、連線、樣式表與圖，其他全關；頁面沒有內嵌腳本、內嵌樣式與事件屬性 | `console_test.go`：主控台的 CSP、主控台腳本、頁面的登入表單 |
| C4 | 腳本只用 `textContent` 寫畫面、不用 `eval`、不碰 `localStorage`、不把金鑰放進網址；權杖只放這個分頁的 `sessionStorage` | `console_test.go`：腳本的安全規則；`platform/gm/e2e/specs/signin.spec.ts`：登出後 `sessionStorage` 是空的、金鑰欄是空的 |
| C5 | 角色與動作的名稱由伺服器的對照表給（和權限表同一份），腳本裡不另抄 | `console_test.go`：名稱由伺服器給 |
| C6 | 直接連服務（本機）時頁面在 `/gm/`，腳本打的 `/gm/v1/` 到得了 API；經 edge 時前綴已剝掉，打 `/v1/`（每個環境都一樣） | `console_test.go`：頁面到得了 API |
| C7 | 格式不對的帳號或金鑰不送出：問題標在欄位下方、焦點移到第一個錯的欄位；登入失敗不分帳號不存在、金鑰錯、帳號停用，一律「帳號或金鑰不對」並清掉金鑰欄；太多次、服務沒設帳號、連不上各有一句；登入成功進到工作台（[g-gm-console-ops.md](g-gm-console-ops.md)）：頂列是名稱、角色與到期時間（台北），導覽只列這個帳號能用的功能；重新整理後仍登入，到期或登出回到表單 | `platform/gm/e2e/specs/signin.spec.ts`；服務端的回應由 `platform/gm/internal/api/accounts_test.go` 守 |
| C8 | 畫面：手機直拿 390×844、手機橫放 844×390、桌面 1280×800 各一張登入表單（含格式錯誤的標示）；登入後的畫面見 [g-gm-console-ops.md](g-gm-console-ops.md) O10 | `platform/gm/screens/gm-console-signin-*.png`（`make gm-shots` 產生） |
