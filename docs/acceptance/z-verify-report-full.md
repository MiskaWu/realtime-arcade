# Z 驗證報告保留失敗層的完整輸出：驗收條件

來源：協調線 2026-12-16 分派。#305 的 L3 在同一顆 commit 上偶發紅一次，`scripts/verify-report.sh` 只把失敗輸出的最後 30 行寫進報告；`go test` 的 `--- FAIL` 在前面，重跑一過就查不到是哪個測試。

範圍：`scripts/verify-report.sh`、它的腳本測試、呼叫它的 `scripts/check-pr-evidence.test.sh`、`.gitignore`、[verification.md](../verification.md)「證據表」一節。不改各層跑的指令。

| # | 條件 | 檢查方式 |
|---|---|---|
| R1 | 任一層失敗時，那一層的完整輸出（標準輸出與錯誤輸出，一行不少）存成一個檔；報告寫出檔名與行數。預設放在 repo 根目錄的 `verify-logs/`（git 忽略），報告裡的路徑相對 repo 根目錄、不寫本機的絕對路徑；`VERIFY_LOG_DIR` 可以改位置 | `scripts/verify-report.test.sh`「失敗的層存完整輸出」「預設存在 repo 根目錄的 verify-logs/」 |
| R2 | 檔名帶層、commit 與時間；同一顆 commit 重跑不蓋掉前一次紅的紀錄；通過的層不存檔 | `scripts/verify-report.test.sh`「同一顆重跑不蓋掉」「通過的層不存檔」 |
| R3 | 報告另列從完整輸出摘出的失敗行，帶完整輸出裡的行號，最多 40 行（多的寫出總數）：Go 的 `--- FAIL`、`FAIL <套件>`、`panic:` 與測試檔的錯誤行，Playwright 與 vitest 的失敗列，腳本測試的「失敗」，make 的 `***`。失敗細節在最後 30 行之外也看得到 | `scripts/verify-report.test.sh`「失敗行在最後 30 行之外也列出」「失敗行最多 40 行」「沒有認得的失敗行」 |
| R4 | 原本的格式照舊：第一行三級標題、證據表、最後 30 行、最後一行 commit；`check-pr-evidence.sh` 照樣認得。檔存不成時報告寫明，結束碼照各層的結果 | `scripts/verify-report.test.sh`「存不成時寫明」、`scripts/check-pr-evidence.test.sh` |
| R5 | 腳本測試不寫進真的 repo：呼叫 `verify-report.sh` 的測試都把 `VERIFY_LOG_DIR` 指到暫存目錄；測預設位置時用複製到暫存目錄的腳本 | `scripts/verify-report.test.sh`、`scripts/check-pr-evidence.test.sh` |
