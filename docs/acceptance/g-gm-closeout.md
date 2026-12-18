# G GM 後台：遊戲換了位子之後懸著的調整由核准人查帳結案：驗收條件

來源：ADR-0005 決策 12；協調線 2026-12-18 核可 GM 線寫的做法。擋的是正式環境開放積分調整那一步，不擋先開的查局紀錄。

範圍：`platform/gm` 的權限表、服務、HTTP API 與「待決申請」頁。
不在這一項：GM 自己去遊戲那邊查帳（遊戲沒有依交易鍵查結果的端點，ADR-0005 選項表）；結錯了之後的補正（另提一筆調整）。

| # | 條件 | 檢查方式 |
|---|---|---|
| CO1 | 遊戲換了位子或重開過，重送與核准都回專用的「目標變了」：API 是 409 `target_changed`、不提示用同一個編號重送；不寫結果，意圖留著 | `closeout_test.go` 的 `TestCloseOutApplied`、`TestCloseOutNotApplied`；`internal/api` 的 `TestCloseOutOverAPI` |
| CO2 | 懸著的意圖標出遊戲換了位子（`moved`：遊戲現在的位子標記和意圖帶的不同；讀不到標記當成沒換），並帶到遊戲那邊查的交易鍵 | `TestCloseOutNotApplied`、`TestCloseOutResendsFirst`、`TestCloseOutOverAPI` |
| CO3 | 查帳結案先照原意圖重送一次：連不上這類再送就可能完成的錯照原樣回、不結、意圖留著；送成了就照常寫結果，不收人查到的 | `TestCloseOutResendsFirst`、`closeout.spec.ts` |
| CO4 | 重送還是目標變了，照查到的寫結果、不碰帳本：有寫成生效（核准的申請變成已核准），沒有寫成被拒 `not_applied`（申請變成套用失敗）；結果紀錄的編號、動作、內容與交易鍵是原本的，帳號是結案的人，備註照樣接進雜湊鏈；GM 調整帳戶等於生效合計 | `TestCloseOutApplied`、`TestCloseOutNotApplied`、`record_test.go` 的 `TestDigestCoversEveryField`、`lookup_test.go` 的 `TestOldRecordHashesUnchanged` |
| CO5 | 只有核准能結案、而且不能是寫下意圖的人；查到的結果只有兩種、備註必填；原帳號還能用、遊戲也沒換位子的不給結（409 `account_active`）。被擋的不寫稽核紀錄、記一行日誌；結過的再結回同一個結果 | `TestCloseOutIsChecked`、`TestCloseOutNotApplied`、`TestCloseOutOverAPI`、`perm_test.go` |
| CO6 | 「卡住的調整」列出遊戲換了位子的：按鈕換成「查帳結案」，表單寫到哪款遊戲的帳上查哪個交易鍵；要選查到的結果、寫備註才送；清單重讀時開著的表單與填到一半的內容照樣留著；接手時才拿到目標變了的卡片當場換過去；自己寫下的只說明要另一位核准人結 | `closeout.spec.ts` |
| CO7 | 調整抽屜送出拿到目標變了：不鎖欄位、不叫人用同一個編號重送，說要核准人查帳結案；稽核紀錄的原因欄帶出結案的備註 | `closeout.spec.ts` |
| CO8 | 三種尺寸不用左右捲，表單與按鈕不超出 | `make gm-shots` 的截圖 `gm-closeout-*` |
