# G GM 後台：停用帳號留下的半途調整由別人接手：驗收條件

來源：ADR-0005 決策 10；協調線 2026-12-18 指派（GM 正式站決策的 B2）。[g-gm-audit-file](g-gm-audit-file.md) 之後，停用的帳號留下的意圖不會再被重新部署清掉。

範圍：`platform/gm` 的權限表、服務、HTTP API 與「待決申請」頁。
不在這一項：遊戲換了位子或重開過、重送與接手都完成不了的意圖怎麼結案（查帳結案，[g-gm-closeout](g-gm-closeout.md)）；接手還能用的帳號。

| # | 條件 | 檢查方式 |
|---|---|---|
| TO1 | 停用帳號直接下的調整，核准人接手後生效：帳只記一次，編號、動作、內容與交易鍵照原本的，結果紀錄寫接手的人 | `takeover_test.go` 的 `TestTakeOverCompletesAdjust` |
| TO2 | 停用的核准人留下「套用中」的申請，另一位核准人接手後變成已核准；過了有效期限也接得了；核准的人仍是原本那位，另外標出誰接手 | `TestTakeOverCompletesApproval` |
| TO3 | 接手不重新判斷額度、權限與申請狀態；遊戲確定的拒絕（例如餘額不足）照樣寫成結果，不再懸著 | `TestTakeOverWritesRefusal` |
| TO4 | 只有核准能接手；自己的、示範與正式之間、沒有懸著的、編號不對的都拒絕，不寫任何紀錄、意圖留著 | `TestTakeOverIsRefused`、`perm_test.go` |
| TO5 | 原帳號還能用時不給接手（409 `account_active`）；停用或從設定拿掉才給；示範身分不會停用，不給 | `internal/api` 的 `TestDisabledAccountIsTakenOver`、`TestWhoIsGone` |
| TO6 | 再按一次、原帳號恢復後重送，都回同一個結果，不再記帳；再按一次不碰帳本，遊戲這時連不上也回同一個結果 | `TestTakeOverCompletesAdjust`、`TestDisabledAccountIsTakenOver` |
| TO7 | 寫入關閉時不能接手，意圖留著，打開之後接得了 | `TestTakeOverHeldWhenWritesDisabled` |
| TO8 | 核准人在「待決申請」最上面看到「卡住的調整」：誰停用了、給誰多少、為什麼；按「接手完成」要再確認一次；完成後從清單消失，導覽的筆數跟著少。其他角色看不到這一塊 | `takeover.spec.ts` |
| TO9 | 三種尺寸不用左右捲，卡片與按鈕不超出 | `takeover.spec.ts`、`make gm-shots` 的截圖 |
| TO10 | 接手被擋在角色（403）或原帳號還能用（409）時不寫稽核紀錄，記一行日誌，帶帳號、指令編號與原因 | `TestDisabledAccountIsTakenOver` |
| TO11 | 懸著的意圖自帶完成時會記的帳：直接調整是它自己的內容，核准是它核准的那筆申請提出時的內容與提出的人，和重送、接手時套用的是同一筆（同一個申請編號正式與示範各一筆時各照自己那一份）。卡片只讀這一份：申請清單少了那一筆，照樣寫給誰多少、誰提出，接手照樣完成 | `TestDanglingCarriesWhatItApplies`、`TestDanglingShowsWhatItApplies`、`takeover.spec.ts` |
