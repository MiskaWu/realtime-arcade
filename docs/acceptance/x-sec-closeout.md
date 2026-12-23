# X 資安清單收尾（#114 P-10、P-17、P-20、P-21、P-22 與 #206、#44、#258、#122、#189）：驗收條件

來源：協調線 2026-12-24 交辦（擁有者 12/24 決定收尾，把資安清單 #114 與相關單遺漏的做完）。分兩張 PR：
第一張不動 `.github/`（本檔 XC1–XC9）；第二張動 CI（XC10 起，在那張 PR 補上），由擁有者親手合併。

| # | 條件 | 檢查方式 |
|---|---|---|
| XC1 | edge 收到管理路徑（`/metrics`、`/debug`、`/internal/`）的變形寫法（#114 P-10 單上列的編碼與分隔符），不會以管理路徑轉給任何上游：不是 edge 直接回請求有錯，就是上游看到的路徑不是管理路徑；遊戲前綴底下的變形也一樣 | `DOCKER=podman deploy/bundle/site.test.sh`（真的 Caddy、假的上游） |
| XC2 | 站台設定裡用萬用字元刪除轉給上游的標頭、會蓋到 `X-Real-IP` 的寫法，設定檢查擋下；不會蓋到的萬用字元照常放行 | `deploy/bundle/site-check.test.sh` |
| XC3 | workflow 的秘密檢查用 YAML 解析後的值判斷，#114 P-20 單上列的寫法都擋下；真的 YAML 註解、具名的 `secrets.X` 與 `vars.X` 照常放行；解析不了的檔不放行 | `scripts/check-workflow-secrets.test.sh`（改之前的腳本上會紅） |
| XC4 | 審查計畫：改 `Makefile`、任何 `*.mk`（含 `game.mk` 與範本）派資安重點；遊戲 `internal/` 與 `platform/` 的套件預設派資安，只有列在排除清單、經手不到種子與連線的套件不派；老虎機與搶記憶體前端的驗牌、種子檔派資安 | `scripts/review-plan.test.sh` |
| XC5 | 部署包裡每個掛成檔案的秘密都帶 `uid=65532,gid=65532,mode=0400`（映像的服務使用者），平台的檢查收得下這個寫法；部署包檢查與測試跟著改 | `deploy/bundle/check.test.sh`、`deploy/bundle/lint.test.sh`；podman 實測其他使用者讀不到 |
| XC6 | L6 對 `/debug` 與 `/debug/` 也要回 404，回 200 就不通過 | `deploy/smoke/l6.test.sh` |
| XC7 | `make test-scripts GAME=<id>` 這類命令列帶變數的寫法，不會經 `MAKEFLAGS` 傳進腳本測試裡的 make | `scripts/run-script-tests.test.sh`（拿掉 `unset MAKEFLAGS` 的突變會紅） |
| XC8 | 介面檢查不收 `inert` 或 `aria-hidden="true"` 子樹裡的元件（對話框背後）；對話框自己的元件照常檢查；拿掉這兩個屬性時背後的元件照樣算被蓋住 | `pnpm -C tools/uicheck exec playwright test` |
| XC9 | 同一台機器上兩個 golangci-lint 同時跑時，後到的排隊等、不失敗；骨架測試的自檢要求 lint 本身成功，範本沒拿掉 glob 時會紅 | `scripts/scaffold.test.sh`（含 `.golangci.yml` 的設定檢查）；突變實測，見 lessons L-1700 |
