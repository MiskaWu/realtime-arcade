# @ID@ 規章

位階低於 [/CONSTITUTION.md](../../CONSTITUTION.md)；只能增加或收緊。每一條都要指向存在的測試或腳本，由 `scripts/check-game-conformance.sh` 檢查（CI `l0-static`）。
類型：@KIND_ZH@。由 `make new-game ID=@ID@ KIND=@KIND@` 產生。

**佔位寫法**：下面表格的「測試」欄先指向 `make verify-l1`（一定存在，讓新遊戲的 `make verify-l0` 能通過）。規格 PR 要把每個 `…` 填完，並把 `make verify-l1` 換成實際的測試名或腳本；沒換掉就是還沒做，不得上架。

## 基本資料

- 類型：@KIND_ZH@
- 規格：[game-rules.md](docs/spec/game-rules.md)　企劃書：[design-brief.md](docs/design-brief.md)　設計產物：[design/](docs/design/)
- 使用的 platform 模組：…

## 憲法條文對應

| 條文 | 本遊戲怎麼滿足 | 測試或腳本 |
|---|---|---|
| 第 1 條 | …（伺服器權威：非法輸入被拒、被拒的輸入不留公開痕跡） | `make verify-l1` |
| 第 2 條 | `internal/sim` 只允許純計算的標準庫套件（depguard `sim-pure-@ID@`）；同種子同輸入同雜湊 | `.golangci.yml`、`scripts/check-sim-purity.sh` |
| 第 3 條 | …（帳本守恆、理論 RTP、每局只結算一次；沒有押注的遊戲寫「不適用」並指向證明的測試） | `make verify-l1` |

## 數值（唯一來源指向規格）

| 項目 | 值 | 規格章節 | 測試 |
|---|---|---|---|
| 理論 RTP（各版本） | … | … | `make verify-l1` |
| 帳本不變量 | … | … | `make verify-l1` |

## 本遊戲額外的不變量

| 規則 | 為什麼 | 測試或腳本 |
|---|---|---|
| … | … | `make verify-l1` |

## 弱網路門檻

尚未強制：四種網路條件的共用套件（`tools/netsim`）由 F0 線交付；本遊戲的門檻數字在規格 PR 填入。見 `scripts/conformance-pending.tsv`。

## 斷線時的行為

| 時機 | 伺服器行為 | 玩家回來看到什麼 | 測試 |
|---|---|---|---|
| … | … | … | `make verify-l1` |

## UI 門檻

尚未強制：UI 檢查套件（`tools/uicheck`）由 F0 線交付，版面與狀態稿由 UX 線交付。見 `scripts/conformance-pending.tsv`。

## 數學複核紀錄

- 複核者（模型）、日期、結論檔：docs/math-review/…
