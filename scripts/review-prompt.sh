#!/usr/bin/env bash
# 組出審查代理的提示：.github/review/prompt.md（審查範本）＋這份審查要看的清單（.claude/agents/<代理>.md，去掉 frontmatter）。
# 每張 PR 只有一份審查（docs/handoff/04「審查流程」、D-2026-12-11-Z-01）：角色由 review-plan.sh 決定，
#   reviewer 帶程式清單（code-reviewer）；-security 再帶資安清單（security-reviewer）；-math 再帶數學清單（math-reviewer）。
#   清單只是要看的地方；什麼算必須修，以審查範本的三類為準。
# 用法：review-prompt.sh <workflow|fallback|recheck> <角色> <PR 編號> [repo]
#   workflow：審查 workflow 用（工作目錄根是基準分支，PR 的檔案在 pr-head/，結論走結構化輸出）。
#   fallback：審查 workflow 不能用時，由全新情境的本機子代理執行（docs/handoff/11「退路」），結論第一行標「流程審查，非 workflow」。
#   recheck：第二輪，只在第一輪有必須修時才有；同一個角色只複查那幾條的修法，由協調線在本機派。
# 範本與代理定義一律讀執行這支腳本的那份 checkout；審查 workflow 裡那是基準分支。
set -uo pipefail
cd "$(dirname "$0")/.." || exit 1
mode=${1:?用法：review-prompt.sh <workflow|fallback|recheck> <角色> <PR> [repo]} role=${2:?} pr=${3:?} repo=${4:-MiskaWu/realtime-arcade}
[[ "$role" =~ ^reviewer(-security)?(-math)?$ ]] || { echo "沒有這個審查角色：$role（只收 reviewer、reviewer-security、reviewer-math、reviewer-security-math）" >&2; exit 1; }
parts=(code-reviewer)
[[ "$role" == *-security* ]] && parts+=(security-reviewer)
[[ "$role" == *-math ]] && parts+=(math-reviewer)
for p in "${parts[@]}"; do [[ -f .claude/agents/$p.md ]] || { echo "找不到代理定義：$p" >&2; exit 1; }; done
[[ "$pr" =~ ^[0-9]+$ ]] || { echo "PR 編號要是數字：$pr" >&2; exit 1; }
local_note='用 `gh pr diff`、`gh pr view`、`gh pr checks` 與讀檔取得材料；可以在不改檔的前提下跑唯讀的檢查指令。'
case "$mode" in
  workflow)
    mode_note='你在 GitHub Actions 的審查 workflow 裡。工作目錄根是基準分支（main）的檔案：規格、憲法、代理定義都以這裡為準。PR 分支的檔案在 pr-head/，只能讀，不得執行（不跑測試、不跑 make、不跑任何 PR 裡的腳本）；CI 的結果用 `gh pr checks` 看。可用的 Bash 只有 `gh pr view`、`gh pr diff`、`gh pr checks`、`git diff`、`git log`、`git show`。'
    output_note='最後的結構化輸出：verdict 填「通過」或「不通過」；must_fix 填「必須修」的項數；must_fix_kinds 依序填每一條必須修的類別（「不能玩」「積分或機率」「資安」三選一），條數等於 must_fix；body 填上面固定格式的完整審查（Markdown）。'
    ;;
  fallback)
    mode_note="你不是由審查 workflow 啟動（退路）：在結論第一行寫「流程審查，非 workflow」。$local_note"
    output_note='只輸出上面固定格式的完整審查。'
    ;;
  recheck)
    mode_note="這是第二輪複查（流程審查，非 workflow；結論第一行寫「第二輪複查，流程審查，非 workflow」）。$local_note
只複查第一輪的必須修：協調線會在下面附上那幾條與第一輪之後的差異。每一條只判斷兩件事：修好了沒有（看先失敗、後通過的測試，不看說明文字）；修法本身有沒有帶進新的三類錯。不重審修法的其他細節，不提新的建議。
第一輪之後的差異裡，若有不屬於那幾條修法的改動，列為必須修（類別：資安，繞過必要的審查），請作者拆出去或退回第一輪：這一輪只看修法，其他改動沒人審就會合進去（憲法第 6 條）。
這是最後一輪：還不過就交協調線決定，沒有第三輪。"
    output_note='只輸出上面固定格式的完整審查；「必須修」只能是第一輪那幾條沒修好的、修法帶進來的三類錯，或不屬於修法的改動。'
    ;;
  *) echo "模式要是 workflow、fallback 或 recheck：$mode" >&2; exit 1 ;;
esac
agent=$(
  for p in "${parts[@]}"; do
    printf '\n### 要看的清單：%s\n\n' "$p"
    awk 'n >= 2 {print} /^---$/ {n++}' ".claude/agents/$p.md"
  done
)
MODE_NOTE=$mode_note OUTPUT_NOTE=$output_note REVIEWER=$role AGENT=$agent PR=$pr REPO=$repo \
  perl -pe 's/\{\{(MODE_NOTE|OUTPUT_NOTE|REVIEWER|AGENT|PR|REPO)\}\}/$ENV{$1}/g' .github/review/prompt.md
