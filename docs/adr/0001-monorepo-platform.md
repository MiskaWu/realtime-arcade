# ADR-0001　遊戲平台 monorepo：遊戲放 games/，platform/ 等第二款再抽

- 狀態：已採用；「platform/ 等第二款再抽」與「抽取規則」兩節由 [ADR-0003](0003-platform-modules.md) 取代（2026-12-09）
- 日期：2026-12-07

## 背景

海外 H5 魚機、老虎機與棋牌這一類產品，常常每個月推出多款新遊戲。作品集只做一款遊戲，證明的是「做得出來」；
要證明「能穩定量產」，得放進第二、第三款，並讓人看得出後續遊戲變快了。

原本的 repo 叫 memory-rush，只裝一款遊戲：模組路徑、目錄、文件都假設全世界只有《搶記憶體》。
repo 改用中性的名稱 realtime-arcade，之後的遊戲直接放進來、沿用同一套方法。

## 決策

1. **單一 repo**，目錄如下（完整說明見 [AGENTS.md](../../AGENTS.md) 的目錄地圖）：
   - `games/<id>/`：一款遊戲的全部東西（docs、cmd、internal、web、shared、bots、db、testdata、perf）。
   - `proto/<協定套件>/v1/`（例如 `proto/memoryrush/v1/`）與 `gen/go/`：留在根目錄。
   - `platform/`：多款遊戲共用的程式，模組清單見 [ADR-0003](0003-platform-modules.md)。
   - `docs/`、`scripts/`、`.claude/`、CI：全 repo 共用的方法。
2. **單一 Go module**（`github.com/MiskaWu/realtime-arcade`）、**單一 pnpm workspace**（根目錄，成員 `games/*/web`）、**單一 buf module**（`proto/`）。
3. **不提前抽象**：`platform/` 不放空套件、預留介面或 `go.work`；哪些能力做成模組改由 [ADR-0003](0003-platform-modules.md) 決定（有兩個以上確定使用者才做）。
4. **依賴方向與命名**（憲法第 13 條）：
   - `platform/` 不依賴任何遊戲與遊戲協定產生碼（depguard `platform-no-games`，加上逐款的 `platform-no-protocol-<id>`）。
   - 遊戲之間互不依賴：遊戲的 Go 程式放在 `games/<id>/internal/`，跨遊戲 import 會被 Go 編譯器拒絕；前端每款遊戲是獨立的 pnpm 套件，相對路徑跨出套件由 dependency-cruiser `no-escape-package` 擋下。
   - `internal/` 擋不到的兩處由 depguard 逐款的 `games-isolation-<id>` 擋：`games/<id>/` 底下 `internal/` 以外的套件（例如 `games/memory-rush/shared/`，Go 端以 `go:embed` 讀路徑檔，Go 與前端共用，不放進 `internal/`）與根目錄的協定產生碼 `gen/go/<協定套件>`，只准本遊戲 import。規則由 `scripts/gen-golangci.sh` 依 `games/*` 產生，新增遊戲時重新產生，不手寫（2026-12-08 F0 PR 1 起；規則表見 [static-analysis.md](../static-analysis.md) §2.2）。
   - 目錄用 kebab-case（`memory-rush`）；識別字不加分隔，維持原樣（proto 套件 `memoryrush`、Python 套件 `memoryrush_bot`、環境變數 `MR_`、指標 `mr_`）。
5. **`memoryrush.v1` 保留，不拆**：
   - 內容多數是遊戲專屬：`TargetKind`、含 BOSS 的 `RoomPhase`、`Fire`、`Frame.prices`。
   - 看似通用的部分（`Error`、`ErrorCode`、`GuestLogin`、`JoinMatch`、`Hello`、`Welcome`、`Ping`、`Pong`、`ReplayHeader`）只有一個用例。Crash（千人房、沒有座位）和棋牌（回合制、隱藏資訊）很可能推翻它們的形狀。
   - 改名要動所有產生碼與規格，卻沒有好處。
   - 之後的做法：第二款遊戲時新增平台協定套件（名稱屆時再定）給新遊戲用。`memoryrush.v1` 保留自己的副本，不把型別搬出去，因為搬出去會違反 `buf breaking`（`FILE`）與憲法第 4 條；真的要統一就開 `memoryrush.v2`。

## 考慮過的選項

| 選項 | 結論 | 理由 |
|---|---|---|
| 每款遊戲一個 repo | 拒 | 方法、CI、憲法都要複製；跨 repo 抽共用要做版本管理；也看不出後續遊戲變快 |
| monorepo 並立即抽 platform | 拒 | 只有一個用例，抽象一定會猜錯 |
| 以語言分頂層（`web/` 放所有遊戲的前端） | 拒 | 一款遊戲會散在兩棵目錄樹，CI 路徑過濾與代理的作業範圍不好界定 |
| `go.work` 多 module | 拒 | 單一 module 就夠，隔離靠 `internal/` |
| 單一 repo、遊戲各一資料夾、platform 先留空 | **採用** | 方法共用、天數可比、抽象等到有兩個用例 |

## 後果

正面：

- 憲法、驗證金字塔、AI 流程、靜態檢查、CI 只維護一份，第二款遊戲第一天就有。
- 各遊戲的開發天數放在同一張表上（README「遊戲一覽」），可以檢驗流程是否真的讓後續遊戲變快。
- 遊戲之間的隔離由編譯器與 lint 強制，代理一次只需要讀一款遊戲。

負面：

- 路徑變長（`games/memory-rush/internal/...`），文件與指令都要寫完整路徑。
- proto 會有重複的型別（`memoryrush.v1` 與日後的平台協定各有一份 `Error`、登入、配對訊息）。
- buf 目前把 TS 與 Python 產生碼寫死輸出到 memory-rush 的目錄。

## 後續待決

- 單一伺服器行程承載多款遊戲，還是每款一個執行檔。
- `MR_`、`mr_`、`__MR_TEST__` 在平台層的命名。
- 平台協定套件的名稱。
- buf 是否改成依遊戲分開產生（`buf.gen.yaml` 目前把 TS 與 Python 輸出寫死到 memory-rush）。
