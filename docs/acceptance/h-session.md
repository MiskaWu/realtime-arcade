# H 百家樂改用 platform/session：驗收條件

來源：[ADR-0003](../adr/0003-platform-modules.md) 與 `scripts/platform-modules.tsv` 的 session 列（擋下日 2026-12-11，台北 12-12 起百家樂還留著 `internal/token` 會讓所有 PR 的 L0 conformance 失敗）。協定是 [protocol.md](../../games/baccarat/docs/spec/protocol.md) §2 的訪客登入與 §6.2 的關線碼。

| # | 條件 | 檢查方式 |
|---|---|---|
| S1 | 訪客登入簽出的 token 由 `platform/session` 驗得過：用途 `access`、簽發者 `baccarat`、`sub` 是回應的玩家 id、`name` 是整理過的名字；回應的 `expires_at` 等於 token 的 `exp` | `TestGuestLogin` |
| S2 | 取名規則改用 `session.DisplayName`：去控制與格式字元與前後空白、截到 16 字、清完是空的給 `Guest-NNNN` | `TestGuestLogin` |
| S3 | 牌桌握手只收用途 `access`、簽發者 `baccarat` 的 token：同一把密鑰簽的其他用途、或別款遊戲簽的 token，一律以 4001 關線（用戶端換新訪客）。改之前用途不對的 token 會被放進牌桌（這條測試在舊程式上紅過） | `TestConnectionRules` |
| S4 | `games/baccarat/internal/token` 刪除，百家樂沒有自己的 token 實作；以 2026-12-12 的日期跑 conformance，百家樂不再報 session 的錯 | `CONFORMANCE_TODAY=2026-12-12 bash scripts/check-game-conformance.sh` |
| S5 | 改用之前簽出的舊 token 在握手時得到 4001，前端照協定清掉憑證、自動換新訪客；帳本在記憶體裡，重新部署積分本來就歸零，玩家看不到差別 | `games/baccarat/web/src/net/session.test.ts`「關線碼的動作和 protocol.md §6.2 一致」 |
