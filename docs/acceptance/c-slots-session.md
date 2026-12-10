# C 老虎機改用 platform/session：驗收條件

來源：[ADR-0003](../adr/0003-platform-modules.md) 與 `scripts/platform-modules.tsv` 的 session 列（擋下日 2026-12-11，台北 12-12 起老虎機還留著 `internal/token` 會讓所有 PR 的 L0 conformance 失敗）。寫於 2026-12-11 05:54（台北），做法照百家樂（[h-session.md](h-session.md)、PR #171）。

| # | 條件 | 檢查方式 |
|---|---|---|
| S1 | 訪客登入簽出的 token 由 `platform/session` 驗得過：用途 `access`、簽發者 `slots`、`sub` 是回應的玩家 id；回應的 `expires_at` 等於 token 的 `exp`，效期是 `session.AccessTTL`；別款遊戲的簽發器用同一把密鑰也驗不過 | L3 `TestGuestLoginSignsPlatformSession`（改之前紅：「token 用途不符」） |
| S2 | WebSocket 握手只收用途 `access`、簽發者 `slots` 的 token：同一把密鑰簽的其他用途、沒寫用途的舊格式、別款遊戲簽的 token，一律以 4001 關線；同樣的簽法寫對用途與簽發者就進得去（對照組） | L3 `TestHelloIsRequiredAndVerified`（改之前「用途不是登入的憑證」「沒寫用途的舊格式憑證」兩格紅：沒有關線） |
| S3 | 演練登入（bot）也經同一個簽發器簽 access token | L3 既有的演練測試（`games/slots/internal/app`、`games/slots/internal/botclient` 的整合測試）照常通過 |
| S4 | `games/slots/internal/token` 刪除，老虎機沒有自己的 token 實作；以 2026-12-12 的日期跑 conformance，老虎機不再報 session 的錯 | `CONFORMANCE_TODAY=2026-12-12 bash scripts/check-game-conformance.sh` |
| S5 | 改用之前簽出的舊 token 在握手時得到 4001：前端還沒有種子期就自動換新訪客，有種子期就停在「測試版更新了，積分已經重設」；帳本在記憶體裡，重新部署積分本來就歸零 | `games/slots/web/src/net/connection.test.ts`（4001 → unauthenticated）、`games/slots/web/src/state/game.test.ts`（憑證失效從重設的出口停下） |
