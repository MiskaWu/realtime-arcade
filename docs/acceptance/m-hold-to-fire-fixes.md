# M 按住連射後續修正：驗收條件

來源：#68 審查留下、不擋合併的項目（追蹤單 #69）。規格是 [art-direction.md](../../games/memory-rush/docs/art-direction.md) §6、§8 與 [netcode.md](../../games/memory-rush/docs/spec/netcode.md) §6、§9。介面四項不在這次。

| # | 條件 | 檢查方式 |
|---|---|---|
| F1 | 滑鼠按住左鍵、再按右鍵、先放左鍵：放開左鍵就停火；左鍵按著時點一下右鍵不影響連射 | L4（`hold-fire.spec.ts`） |
| F2 | 重連的連線接上、但快照還沒到之前，舊的開火逾時不會再用掉一次重連額度；接上後一直收不到 Frame，看門狗照樣重連 | Vitest（`connection.test.ts`） |
| F3 | 開火被伺服器以「太快」退回時，押注鈕不抖；其他原因照舊 | L4（`reject-rollback.spec.ts`：太快被退不抖；押注不合法被退照樣抖） |
| F4 | macOS 按著空白鍵、再按 Option、放開空白鍵：停火，結算面板也能開放 | 先確認是真的（這台的鍵盤配置，Option 加空白鍵是 U+00A0）；L4（`hold-fire.spec.ts`、`verify-seed.spec.ts`） |
| F5 | `verify-seed.spec.ts` 的空白鍵不必在一小段時間內按下，成敗和機器快慢無關 | 讀程式；`make verify-l4` |
| F6 | `netcode.md` §12 列出 `aimAngle()`；[m-hold-to-fire.md](m-hold-to-fire.md) 的 M8 寫「按鈕順序一致」 | 讀文件 |
