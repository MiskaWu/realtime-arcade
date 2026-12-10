# @ID@ 規章

位階低於 [/CONSTITUTION.md](../../CONSTITUTION.md)；只能增加或收緊。每一條都要指向存在的測試或腳本，由 `scripts/check-game-conformance.sh` 檢查（CI `l0-static`）。
類型：@KIND_ZH@。由 `make new-game ID=@ID@ KIND=@KIND@` 產生。

**佔位**：下面表格的「測試」欄寫反引號的 `待建`，表示這一格還沒有測試。它不是參照：`scripts/check-game-conformance.sh` 不把它當成「已指向測試」，而且有佔位的遊戲一定要在 `scripts/conformance-pending.tsv` 有一列 `@ID@／placeholder`（`make new-game` 已寫入）；待補清單上有項目的遊戲只能以試營運上架（憲法第 14 條）。規格 PR 把每個 `…` 填完、把 `待建` 換成實際的測試名或腳本，最後刪掉那一列。列還在而佔位沒了、或佔位還在而列不見了，檢查都會失敗。

## 基本資料

- 類型：@KIND_ZH@
- 規格：[game-rules.md](docs/spec/game-rules.md)　企劃書：[design-brief.md](docs/design-brief.md)　設計產物：[design/](docs/design/)
- 使用的 platform 模組：…

## 憲法條文對應

| 條文 | 本遊戲怎麼滿足 | 測試或腳本 |
|---|---|---|
| 第 1 條 | …（伺服器權威：非法輸入被拒、被拒的輸入不留公開痕跡） | `待建` |
| 第 2 條 | `internal/sim` 只允許純計算的標準庫套件（depguard `sim-pure-@ID@`）；同種子同輸入同雜湊（決定性測試以 `-count=20 -race` 跑） | `.golangci.yml`、`scripts/check-sim-purity.sh`、`待建` |
| 第 3 條 | 帳本不變量：結算點守恆、餘額不為負（性質測試；沒有押注的遊戲寫「不適用」並指向證明的測試） | `待建` |
| 第 3 條 | 理論 RTP 等於宣告值（窮舉或解析測試） | `待建` |
| 第 3 條 | 蒙地卡羅收斂（容許誤差由變異數推導，不寫死） | `待建` |
| 第 3 條 | 單次結算：重複、亂序、重送下每局只結算一次（冪等鍵） | `待建` |

## 數值（唯一來源指向規格）

| 項目 | 值 | 規格章節 | 測試 |
|---|---|---|---|
| 理論 RTP（各版本） | … | … | `待建` |
| 帳本不變量 | … | … | `待建` |

## 本遊戲額外的不變量

| 規則 | 為什麼 | 測試或腳本 |
|---|---|---|
| … | … | `待建` |

## 弱網路門檻

尚未強制：四種網路條件的共用套件（`tools/netsim`）由 F0 線交付；本遊戲的門檻數字在規格 PR 填入。見 `scripts/conformance-pending.tsv`。

## 斷線時的行為

| 時機 | 伺服器行為 | 玩家回來看到什麼 | 測試 |
|---|---|---|---|
| … | … | … | `待建` |

## UI 門檻

尚未強制：UI 檢查套件（`tools/uicheck`）由 F0 線交付，版面與狀態稿由 UX 線交付。見 `scripts/conformance-pending.tsv`。

## 數學複核紀錄

- 複核者（模型）、日期、結論檔：docs/math-review/…
