# platform/

多款遊戲共用的程式放這裡。**目前還沒有程式**：只有這份說明與 `web/ui-kit/design/` 的設計稿。要先做成模組的項目由 P 線的 ADR-0003 決定（[docs/handoff/04](../docs/handoff/04-lanes.md) 第 1 波），寫成之後取代下一節。

## 為什麼現在是空的

只有一款遊戲時，抽出來的介面一定會照著那一款的形狀長，第二款一來就得改。
所以等第二款遊戲實作時、真的需要第一款已有的能力，才照 [ADR-0001](../docs/adr/0001-monorepo-platform.md) 的抽取規則搬過來。

## 依賴方向（憲法第 13 條）

- `platform/` 不得 import `games/` 底下的任何東西，也不得 import 遊戲協定的產生碼（例如 `gen/go/memoryrush`）。由 depguard `platform-no-games` 與逐款的 `platform-no-protocol-<id>` 強制。
- 遊戲可以 import `platform/`；遊戲之間互不依賴（Go 的 `internal/` 規則，加上 depguard 逐款的 `games-isolation-<id>`）。逐款的規則由 `scripts/gen-golangci.sh` 依 `games/*` 產生，見 [static-analysis.md](../docs/static-analysis.md) §2.2。

## 日後的放法

- Go 共用套件：`platform/<pkg>/`；只給平台自己用的放 `platform/internal/`。
- 前端共用套件：`platform/web/<pkg>/`，以 pnpm workspace 成員的方式給各遊戲的 `games/<id>/web/` 使用。
- 不放空套件、預留介面或 `go.work`。
