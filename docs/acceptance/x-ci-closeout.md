# X 資安清單收尾的 CI 那一半（#114 P-21 與 CI 的三道縫）：驗收條件

來源：協調線 2026-12-24 交辦（擁有者 12/24 決定收尾）。接續 [x-sec-closeout.md](x-sec-closeout.md) 的 XC1–XC9（不動 `.github/` 的那一張）；
這一張動 `.github/`，由擁有者親手合併。CI 的三道縫原本列在 `docs/handoff.md` 的待辦。

| # | 條件 | 檢查方式 |
|---|---|---|
| XC10 | 憲法閘門（動到 sim 要附測試、提交訊息與信箱、無金流、治理、公開樣式、全歷史金鑰掃描）在任何 PR 的程式執行之前跑：`ci.yml` 的 `gate` 工作不依賴別的工作、只用 checkout 與 setup-go、不還原快取、只跑 `make setup-gate` 與 `make check-*`；其他每個工作都經 `needs` 等它 | `scripts/ci-parity.test.sh`（每條各一個突變） |
| XC11 | 閘門沒過時合併擋得住：`l0-static`（必要檢查）不論閘門過不過都跑，最後一步讀閘門的結果，閘門不是 success 就紅 | `scripts/ci-parity.test.sh`、`scripts/ci-need.test.sh` |
| XC12 | 推上 `main` 的 commit 也跑提交訊息與信箱檢查，基準是推送前的那顆 | `scripts/ci-parity.test.sh` |
| XC13 | 改 PR 說明或標題時，證據檢查與標題檢查重跑（`pr-text.yml` 在 `edited` 也觸發）；`ci.yml` 不在 `edited` 觸發 | `make lint-ci`、`scripts/check-workflow-triggers.sh`；人工：在一張 PR 上改說明，看 `pr-text` 重跑 |
| XC14 | PR 標題符合 Conventional Commits，`fix` 的 PR 說明有 `Lesson:` 行；規則和提交訊息檢查同一份 | `scripts/check-pr-title.test.sh` |
| XC15 | `ci.yml` 開頭的說明和實際一致：本機與 CI 不是同一條指令，寫出實際的關係與例外 | 人工 |
| XC16 | 新增與改動的 workflow：action 釘完整 SHA、權限最小、每個 run 用帶 pipefail 的 bash | `make lint-ci`、`make check-versions`、`scripts/check-workflow-shell.sh` |
