# G0 治理：驗收條件

來源：[docs/handoff/05-session-prompts.md](../handoff/05-session-prompts.md)「G0 治理」的交付項與門檻，加上 [07](../handoff/07-acceptance-criteria.md) A 節的共通條件。

| # | 條件 | 檢查方式 |
|---|---|---|
| G1 | `CONSTITUTION.md` 是 handoff 10 第 2 節的全文（加上裁決 D-2026-12-08-G0-01 的過渡條款），強制手段在同一個 PR、且不晚於條文 | 審查者比對全文與 commit 順序 |
| G2 | `games/memory-rush/RULES.md` 照 10 第 3 節範本，原本在憲法的搶記憶體數值都搬過來，每條指向存在的測試 | `scripts/check-game-conformance.sh` |
| G3 | `AGENTS.md`、`CLAUDE.md` 照 10 第 4、5 節修改；`AGENTS.md` 有「自主決策」一節 | 審查者比對 |
| G4 | `.claude/settings.json` 照 03 B 節，樣式語法依官方文件並登記 references | 審查者比對；JSON 可解析 |
| G5 | 新增 math-reviewer、architecture-reviewer、design-reviewer、judge；所有代理的 model 與 effort 照 11；`docs/ai-workflow.md`、`docs/fable-queue.md` 依 11 改寫 | 審查者比對 |
| G6 | `docs/decisions/` 有格式檢查；PR 範本有「本次裁決」欄 | `scripts/check-decisions.sh`、`scripts/check-pr-evidence.sh` |
| G7 | 審查 workflow：只對本 repo 以 main 為目標的 PR、開啟與更新時觸發；用基準分支的提示與代理定義、不執行 PR 分支的程式；工具不含 Edit 與 Write；依路徑組合審查者與模型；結論貼留言並存產物；「必須修」為 0 才讓 `review-passed` 成功；官方 action 釘 commit SHA | `make lint-ci`；審查者比對；合併後第一個 PR 實跑 |
| G8 | 上架 workflow 骨架：manifest 變更合併後觸發，正式部署綁 `prod` 環境；擁有者核准、部署成功後才打 `v*` tag（tag 只是紀錄，不觸發部署） | `make lint-ci`；審查者比對 |
| G9 | PR 範本與 `scripts/check-pr-evidence.sh` 一致 | `make test-scripts`（`scripts/check-pr-evidence.test.sh`） |
| G10 | `proto-check` 在 CI 以 `origin/main` 為基準，找不到基準時失敗而不是略過 | 本機以暫改欄位編號重現會擋 |
| G11 | `l0-static` 加全歷史金鑰掃描、樣式掃描、workflow 長效金鑰檢查 | `make check-secrets-history check-public`；陽性對照 |
| G12 | 收工檢查涵蓋相對 `origin/main` 的全部變更（含已 commit） | 本機以已 commit 的程式變更重現 |
| G13 | README 與 ADR-0001 的求職與目標公司用語改中性 | `git grep` 無殘留 |
| G14 | 檔案樹不再有 12/5 的效能結果檔與硬體描述；指標表全 TBD；`check-metrics-table.sh` 檢查環境欄位 | `make check-docs`、`make test-scripts` |
| A | 07 A 節：必要檢查全綠、獨立審查「必須修」為 0、證據表由腳本產生、沒有秘密與識別資訊 | CI；流程審查（審查 workflow 要在這個 PR 合併後才在基準分支上） |
