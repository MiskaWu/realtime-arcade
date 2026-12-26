<!--
標題用 Conventional Commits（feat(scope): …）：squash 後它就是 main 上那顆 commit 的第一行。fix 的 PR 在說明裡寫一行「Lesson: L-xxx」，合併時抄進 squash 訊息。
下面六段都要留著；沒有內容的段寫「無」。
CI 的 pr-text（scripts/check-pr-evidence.sh、scripts/check-pr-title.sh；改說明或標題也會重跑）會擋：缺段、只剩這些註解、驗收條件沒連到 docs/acceptance/、證據沒有 verify-report 的表、裁決連到不存在的紀錄、標題格式不對、fix 沒有 Lesson 行。
-->

## 做了什麼

<!-- 一到三句：改了什麼、為什麼。 -->

## 驗收條件

<!-- 開工前就訂好。連到 docs/acceptance/ 的項目（每項一檔，檔名是項目編號），逐項標結果，例如：
- [x] [A1 必要檢查全綠](docs/acceptance/A1.md)：CI 連結
- [ ] [C3 …](docs/acceptance/C3.md)：未達成，原因 -->

## 證據

<!-- 原樣貼上 scripts/verify-report.sh 產生的表（表頭「| 層 | 指令 | 結果 | 結束碼 | 耗時 |」），不要改寫。
有畫面：附各視窗尺寸與各狀態的截圖、60–90 秒錄影、三行以內的試玩步驟。 -->

## 本次裁決

<!-- 照自主決策流程做的裁決，連到 docs/decisions/<日期>-<線>-<序號>.md，每筆一行；沒有就寫「無」。 -->

## 請協調線處理

<!-- 共用檔要改的、references 要登記的、要排進每晚摘要的。沒有就寫「無」。 -->

## 已知限制

<!-- 沒做到的、還不確定的、刻意留下的。沒有就寫「無」。 -->
