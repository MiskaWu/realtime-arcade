#!/usr/bin/env bash
# 組出審查代理的提示：.github/review/prompt.md（docs/handoff/05「審查代理」的範本）＋該角色的代理定義（.claude/agents/<角色>.md，去掉 frontmatter；
#   綜合審查 general-reviewer 接上 code-reviewer 與 architecture-reviewer 兩份）。
# 用法：review-prompt.sh <workflow|fallback> <角色> <PR 編號> [repo]
#   workflow：審查 workflow 用（工作目錄根是基準分支，PR 的檔案在 pr-head/，結論走結構化輸出）。
#   fallback：審查 workflow 不能用時，由全新情境的本機子代理執行（docs/handoff/11「退路」），結論第一行標「流程審查，非 workflow」。
# 範本與代理定義一律讀執行這支腳本的那份 checkout；審查 workflow 裡那是基準分支。
set -uo pipefail
cd "$(dirname "$0")/.." || exit 1
mode=${1:?用法：review-prompt.sh <workflow|fallback> <角色> <PR> [repo]} role=${2:?} pr=${3:?} repo=${4:-MiskaWu/realtime-arcade}
# general-reviewer（綜合審查）不是獨立的代理定義：同一份審查做程式與架構兩份清單（docs/handoff/04「審查流程」）。
[[ "$role" =~ ^[a-z-]+$ ]] || { echo "沒有這個審查角色：$role" >&2; exit 1; }
if [[ $role == general-reviewer ]]; then parts=(code-reviewer architecture-reviewer); else parts=("$role"); fi
for p in "${parts[@]}"; do [[ -f .claude/agents/$p.md ]] || { echo "沒有這個審查角色：$role" >&2; exit 1; }; done
[[ "$pr" =~ ^[0-9]+$ ]] || { echo "PR 編號要是數字：$pr" >&2; exit 1; }
case "$mode" in
  workflow)
    mode_note='你在 GitHub Actions 的審查 workflow 裡。工作目錄根是基準分支（main）的檔案：規格、憲法、代理定義都以這裡為準。PR 分支的檔案在 pr-head/，只能讀，不得執行（不跑測試、不跑 make、不跑任何 PR 裡的腳本）；CI 的結果用 `gh pr checks` 看。可用的 Bash 只有 `gh pr view`、`gh pr diff`、`gh pr checks`、`git diff`、`git log`、`git show`。'
    output_note='最後的結構化輸出：verdict 填「通過」或「不通過」；must_fix 填「必須修」的項數；body 填上面固定格式的完整審查（Markdown）。'
    ;;
  fallback)
    mode_note='你不是由審查 workflow 啟動（退路）：在結論第一行寫「流程審查，非 workflow」。用 `gh pr diff`、`gh pr view`、`gh pr checks` 與讀檔取得材料；可以在不改檔的前提下跑唯讀的檢查指令。'
    output_note='只輸出上面固定格式的完整審查。'
    ;;
  *) echo "模式要是 workflow 或 fallback：$mode" >&2; exit 1 ;;
esac
agent=$( ((${#parts[@]} > 1)) && printf '%s\n' "這是綜合審查：下面 ${#parts[@]} 份清單都要做，但只交一份審查。格式照上面的固定格式（審查結論、必須修、建議、疑問、我檢查了什麼）；各份清單自己的「輸出」段只當作要涵蓋的內容，不另外照它的格式再交一份。"
for p in "${parts[@]}"; do
  ((${#parts[@]} > 1)) && printf '\n### 綜合審查的這一份清單：%s\n\n' "$p"
  awk 'n >= 2 {print} /^---$/ {n++}' ".claude/agents/$p.md"
done)
MODE_NOTE=$mode_note OUTPUT_NOTE=$output_note REVIEWER=$role AGENT=$agent PR=$pr REPO=$repo \
  perl -pe 's/\{\{(MODE_NOTE|OUTPUT_NOTE|REVIEWER|AGENT|PR|REPO)\}\}/$ENV{$1}/g' .github/review/prompt.md
