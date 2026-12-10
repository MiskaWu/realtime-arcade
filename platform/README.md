# platform/

多款遊戲共用的程式放這裡。哪些能力做成模組、各自的使用者、哪些留在遊戲裡，見 [ADR-0003](../docs/adr/0003-platform-modules.md)：有兩個以上確定使用者的能力現在就做成模組。

## 模組

| 模組 | 做什麼 | 使用者 |
|---|---|---|
| [session](session/README.md) | 訪客 token 的簽發與驗證、訪客顯示名稱 | 搶記憶體（百家樂、老虎機待改用） |
| [svclink](svclink/README.md) | 平台服務呼叫遊戲的內部監聽與呼叫端：專案自己的雙向憑證認人、每個監聽綁一個資料範圍、寫入的前置條件（ADR-0006） | 三款遊戲的統計監聽、百家樂的 GM 監聽、營運後台與 GM（各線接上中） |
| [opsmetrics](opsmetrics/README.md) | 統計端點的 HTTP 外殼：營運金鑰、格式、本文上限、資料範圍、同時查詢名額（[SPEC](opsmetrics/SPEC.md) §2） | 三款遊戲（各線改用中，期限見 `scripts/platform-modules.tsv`） |
| [fairness](fairness/README.md) | 計數器式 PRF、均勻抽樣與開局承諾；輸出和搶記憶體原本的 `internal/sim/prf` 逐位元相同 | 搶記憶體、百家樂（待改用，期限見 `scripts/platform-modules.tsv`）；老虎機選用 |

其餘模組（ledger、wsconn、web/net、runtime）照 ADR-0003 的順序交付，交付時加進上表。`web/ui-kit/design/` 目前只有設計稿。
每個模組的 README 寫介面、使用者、不做什麼；對外介面不超過五個方法（ADR-0003「模組的規矩」）。

## 依賴方向（憲法第 13 條）

- `platform/` 不得 import `games/` 底下的任何東西，也不得 import 遊戲協定的產生碼（例如 `gen/go/memoryrush`）。由 depguard `platform-no-games` 與逐款的 `platform-no-protocol-<id>` 強制。
- 遊戲可以 import `platform/`；遊戲之間互不依賴（Go 的 `internal/` 規則，加上 depguard 逐款的 `games-isolation-<id>`）。逐款的規則由 `scripts/gen-golangci.sh` 依 `games/*` 產生，見 [static-analysis.md](../docs/static-analysis.md) §2.2。

## 日後的放法

- Go 共用套件：`platform/<pkg>/`；只給平台自己用的放 `platform/internal/`。
- 前端共用套件：`platform/web/<pkg>/`，以 pnpm workspace 成員的方式給各遊戲的 `games/<id>/web/` 使用。
- 不放空套件、預留介面或 `go.work`。
