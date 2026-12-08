# 03 權限設定與模型政策

**授權紀錄：** 擁有者於 2026-12-07 明確授權代理執行這一批修改（`10` 的憲法全文、本檔的權限設定與 Fable 政策）。憲法規定 AI 不得自行修憲，所以這是「擁有者核准、代理代筆」：PR 說明與 commit 訊息要寫明「依擁有者 2026-12-07 的授權，範圍為 handoff 10 與 03」，並在憲法的修憲程序加一句可以這樣授權。授權只涵蓋這一批；之後若要再改憲法，由裁決代理起草成草稿 PR 排隊，擁有者核准後才合併。
編輯這兩個檔案時仍會跳詢問：今晚擁有者在場時按允許；若擁有者不在，由擁有者本機的 Code 執行這個 PR。

## A. 憲法

憲法全文、單款規章範本、`AGENTS.md` 與 `CLAUDE.md` 的修改，以 `10-rules-consolidation.md` 為準。本檔不再重複。
同一個 commit 要一起改的強制手段：

| 條文 | 一起改的東西 |
|---|---|
| 分層、第 14 條 | `scripts/check-game-conformance.sh`（今晚可先放會失敗的骨架，由地基線補齊）；`games/memory-rush/RULES.md` |
| 第 2、3、5、8 條 | 相關腳本改成走訪 `games/*`；`make golden-init` |
| 第 4 條 | `Makefile` 的 `proto-check` 在 CI 以 `origin/main` 為基準（目前找不到本地 `main` 就略過） |
| 第 6、10 條 | 審查 workflow 與 `review-passed` 檢查；`prod` 環境的部署審核；`main` 規則集；`.claude/hooks/stop-verify.sh` 改成涵蓋已 commit 的變更；`.github/pull_request_template.md` |
| 第 12 條 | `scripts/check-no-cashout.sh`；L4 的聲明檢查 |
| 第 15 條 | CI 的全歷史金鑰掃描與樣式掃描；workflow 長效金鑰檢查 |

## B. `.claude/settings.json` 權限通用化

目標：新遊戲的指令不再跳詢問；危險動作仍然擋。樣式語法以 Claude Code 官方文件為準，治理線先查證並登記到 `docs/references.md`【推論：`*` 可出現在樣式中間】。

**allow 新增或改寫**

```text
Bash(pnpm -C games/*/web typecheck)
Bash(pnpm -C games/*/web lint*)
Bash(pnpm -C games/*/web depcheck)
Bash(pnpm -C games/*/web exec vitest *)
Bash(pnpm -C games/*/web exec playwright test*)
Bash(pnpm -C platform/* *)
Bash(go run ./games/*/cmd/replay verify *)
Bash(make golden-init*)
Bash(make new-game*)
Bash(make check-*)
Bash(make gameday TARGET=local*)
Bash(git fetch*)
Bash(git switch *)
Bash(git checkout -b *)
Bash(git worktree *)
Bash(git rebase origin/main*)
Bash(git push -u origin *)
Bash(git push origin *)
Bash(gh pr create*)
Bash(gh pr view*)
Bash(gh pr checks*)
Bash(gh pr comment*)
Bash(gh pr merge * --auto*)
Bash(gh issue comment*)
Bash(gh issue create*)
Bash(gh issue view*)
Bash(gh run view*)
Bash(gh run list*)
Bash(gh run watch*)
Edit(/games/*/docs/**)
Edit(/games/*/RULES.md)
Edit(/.github/**)
Edit(/release/**)
Edit(/docs/decisions/**)
```

**ask 保留或新增**

```text
Bash(make golden-update*)
Bash(make gen-tables*)
Bash(go run ./games/*/cmd/replay record*)
Bash(go generate *)
Edit(/CONSTITUTION.md)
Edit(/.claude/settings.json)
```

（原本 `git push*` 在 ask；改為放行非 `main` 的推送，擁有者已核准。）

**deny 新增**

```text
Bash(git push origin main*)
Bash(git push * main)
Bash(git push * HEAD:main*)
Bash(git push * +*)
Bash(git push --force*)
Bash(git push -f*)
Bash(git push * --force*)
Bash(git push * --delete *)
Bash(git tag *)
Bash(git push * --tags*)
Bash(gh pr merge * --admin*)
Bash(gh pr review * --approve*)
Bash(gh api * statuses*)
Bash(gh api * check-runs*)
Bash(gh api * labels*)
Bash(gh ruleset *)
Bash(gh secret *)
Bash(gh variable *)
Bash(gh workflow run *)
Bash(aws *)
Bash(tofu *)
Edit(/games/*/testdata/golden/**)
```

說明：

- 樣式比對擋不住所有寫法。真正的防線是 `main` 的規則集與兩個必要檢查；這裡是第二層。
- `gh pr merge --auto`：代理只「排入自動合併」，由 GitHub 在必要檢查全綠時完成。
- `gh api … statuses`、`check-runs` 被拒：`review-passed` 只能由審查 workflow 產生（它以 `CLAUDE_CODE_OAUTH_TOKEN` 使用訂閱用量，不設 API 金鑰）。規則集中把這個必要檢查的來源指定為 GitHub Actions【推論：規則集支援指定檢查來源，建立時核對】。
- `git tag` 被拒：`v*` tag 是正式部署成功的紀錄，只能由上架 workflow 在部署成功後打（tag 不觸發部署，見 docs/handoff/02）。
- `.github/**` 改為可編輯：workflow 這幾天要頻繁新增，卡在擁有者身上會停工。補償措施：動到它的 PR 一律加 `security-reviewer`，審查 workflow 本身使用基準分支的版本（PR 改不到正在審它的那一份），並列入當晚摘要。
- `CONSTITUTION.md` 與 `.claude/settings.json` 維持詢問：今晚這一批之後應該很少動；真的要動就排進每晚摘要。
- 代理不得核准 `prod` 環境的部署（拒絕 `gh api … pending_deployments`、`gh run … approve` 之類的呼叫，樣式由治理線查證後補上）。
- 今晚的一次性設定需要 `gh variable`、`gh secret`、`gh ruleset`：由擁有者本機的 Code 在這份設定生效前執行，或由擁有者逐次核准。

## C. 模型與 Fable 政策（`CLAUDE.md` 與 `docs/ai-workflow.md`）

現行 `CLAUDE.md` 寫「開發途中不用 Fable」，理由是當時用量不足（2026-12-05 決定）。這條作廢。
新的對照表在 `11-models-and-effort.md`：Fable 用於數學規格複核、核心路徑的獨立審查、高風險裁決；各工作線的模型與等級逐項列出；用量見底時有退路。
治理線要改：`docs/ai-workflow.md` 全面改寫成與 `11` 一致；`CLAUDE.md` 改指向它；各代理定義檔的 `model`、`effort` 照表設定；`docs/fable-queue.md` 改為「Fable 見底時的降級複核待辦」。

## D. 新增的代理定義

| 代理 | 用途 | 工具 | 依據 |
|---|---|---|---|
| `math-reviewer` | 數學規格複核 | Read, Grep, Glob, Bash | 本檔 C 節 |
| `architecture-reviewer` | 設計評分表 | Read, Grep, Glob, Bash | `08-code-quality.md` §4 |
| `design-reviewer` | UI 檢查清單 | Read, Glob, Bash | `09-ui-design.md` §6 |
| `judge` | 自主決策的裁決 | Read, Grep, Glob | `12-autonomy-protocol.md` |

既有的 `code-reviewer`、`security-reviewer`、`asset-reviewer`、`perf-analyst`、`test-verifier` 保留。

## E. 核准方式

1. 治理線開 PR，內容為 `10` 的憲法全文與修改、本檔 B、C、D。
2. 依 2026-12-07 的授權由代理完成並合併；編輯提示由在場的擁有者或其本機 Code 放行。PR 說明寫明授權日期與範圍。隔天的每晚摘要附上這個 PR 的連結供擁有者回看。
3. 合併後才建立規則集（擁有者的設定清單，不在 repo），因為這個 PR 本身在建立那些檢查。
