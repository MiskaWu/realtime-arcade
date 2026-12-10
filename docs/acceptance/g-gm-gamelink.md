# G GM 後台：經 svclink 呼叫遊戲的帳本（百家樂的轉接器）：驗收條件

來源：#131（GM 呼叫百家樂的內部端點）、[ADR-0006](../adr/0006-platform-to-game-link.md) 決策 2、6、7 與實作步驟第 6 步（GM 那條）、[ADR-0005](../adr/0005-gm-backoffice.md) 決策 3（寫入遊戲時帶預期的位子與開機編號）與決策 4（轉接器經 `platform/svclink`）；擁有者 2026-12-11「缺的功能都要趕快補上」（協調線轉述）。

範圍：`platform/gm` 的核心（意圖帶位子標記、遊戲的確定拒絕）與新的轉接器 `platform/gm/gamelink`，以及 GM 與遊戲共用的格式樣例 `platform/gm/testdata/gamelink_examples.json`。
不在這一版：GM 伺服器接上轉接器（讀設定、憑據包）、部署單元與百家樂的範本（ADR-0006 實作步驟第 1、7 步）、百家樂的 GM 監聽（百家樂線，格式照本檔的樣例）、人工補寫結果不明的意圖（ADR-0005 決策 3 的「對帳時列成待查」）。

| # | 條件 | 檢查方式 |
|---|---|---|
| GL1 | 寫入分位子的帳本（帳本實作 `gm.Pinner`）：寫意圖之前先取得位子標記，標記寫進意圖的稽核紀錄並算進雜湊；交給帳本的交易帶同一個標記。直接生效的調整與核准的申請都一樣；不分位子的帳本標記是空的 | `platform/gm/pin_test.go` 的 `TestIntentCarriesPin`、`TestApprovalIntentCarriesPin`、`TestUnpinnedLedgerHasNoPin`；`TestDigestCoversEveryField` |
| GL2 | 重送懸著的意圖帶意圖裡的那一組標記，不重新取得：遊戲那邊後來換了位子，也照樣帶第一次的 | `TestRetryKeepsFirstPin` |
| GL3 | 取不到標記（連不上遊戲）時不寫任何紀錄、不用掉指令編號，回 `ErrGameUnreachable`；同一個編號之後照常送 | `TestPinFailureWritesNothing` |
| GL4 | 遊戲回「換了位子或重開過」：回 `ErrTargetChanged`、不寫結果、帳本不動、意圖留著（結果不明，交給人）；同一個編號重送回同一個錯，不改送別的位子 | `TestTargetChangedHoldsIntent` |
| GL5 | 遊戲的確定拒絕寫成被拒的結果，同一個編號重送回同一個錯：遊戲不認得玩家（`no_player`）、超過遊戲自己的調整上限（`game_cap`，ADR-0006 決策 6） | `TestGameRefusalsAreFinal` |
| GL6 | 轉接器的格式照共用樣例：每一筆依序送進假遊戲、比對回應；確定結果對到帳本的哨兵錯誤，其他（不在表上的狀態碼與代碼組合、看不懂的本文、多的欄位、回應太大）一律是結果不明 | `platform/gm/gamelink` 的 `TestExamples`、`TestUnknownRepliesAreUnknown` |
| GL7 | 只經 svclink：出示 GM 的用戶端憑據、核對遊戲的固定身分；冒名的遊戲（別的 CA、同 CA 的別的身分）握手失敗，請求沒送出去 | `TestImpostorGameGetsNothing` |
| GL8 | 寫入不跨位子：可能已送到（逾時）時回結果不明，重送用同一個冪等鍵打回同一個位子；GM 重開（轉接器沒有快取）後重查位子，位子與開機編號都相同才送，不同回換了位子、請求沒送出去 | `TestMaybeDeliveredRetriesSameSlot`、`TestRestartedGMChecksTarget`、`TestRestartedGameIsTargetChanged` |
| GL9 | 冪等鍵是交易鍵去掉 `gm/` 的指令或申請編號（合 `gm.ValidID`，不超過 128 字）；不是「GM 調整帳戶對一位玩家」的兩筆分錄、或沒有標記的交易，回錯誤、不送出 | `TestOnlyAdjustTransactionsAreSent` |
| GL10 | 查餘額是讀取：回玩家錢包的餘額，遊戲沒見過的玩家是 0；只查得到玩家帳戶 | `TestExamples`、`TestBalanceOnlyForPlayers` |
| A | 07 A 節：A1、A2、A6、A7 | CI；流程審查 |
