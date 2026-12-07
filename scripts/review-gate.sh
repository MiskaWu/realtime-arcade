#!/usr/bin/env bash
# 審查 workflow 的最後一步（review-passed）：每個審查者都要有結論，且「必須修」全部為 0 才成功（憲法第 6、10 條）。
# 用法：review-gate.sh <結論目錄> "<審查者…>" [PR 編號]
#   結論目錄底下是 <審查者>/result.json：{"verdict": "通過|不通過", "must_fix": <整數>, "body": "<完整審查>"}。
#   給 PR 編號時，把每份結論貼成 PR 留言（需要 GH_TOKEN 與 pull-requests: write）；不給就只判定（selftest 用）。
set -uo pipefail
dir=${1:?用法：review-gate.sh <結論目錄> "<審查者…>" [PR]} reviewers=${2:?} pr=${3:-}
bad=0 summary=()
for r in $reviewers; do
  f=$dir/$r/result.json
  if [[ ! -f "$f" ]]; then
    summary+=("| $r | 沒有產出結論 | — |"); bad=1
    body="審查者 \`$r\` 沒有產出結論（逾時、用量用完或輸出不合格式），視為不通過。看這次 workflow 的紀錄。"
  elif ! jq -e '(.verdict | type == "string") and (.must_fix | type == "number" and . >= 0 and floor == .) and (.body | type == "string")' "$f" >/dev/null 2>&1; then
    summary+=("| $r | 結論格式不對 | — |"); bad=1
    body="審查者 \`$r\` 的結論不是預期的格式，視為不通過。"
  else
    verdict=$(jq -r .verdict "$f") must=$(jq -r .must_fix "$f") body=$(jq -r .body "$f")
    summary+=("| $r | $verdict | $must |")
    if [[ "$verdict" != 通過 || "$must" != 0 ]]; then bad=1; fi
  fi
  if [[ -n "$pr" ]]; then
    printf '%s\n\n<sub>審查 workflow（GitHub Actions 全新環境，基準分支的提示與代理定義）・審查者 %s</sub>\n' "$body" "$r" |
      gh pr comment "$pr" --body-file - >/dev/null || { echo "貼留言失敗：$r"; bad=1; }
  fi
done
printf '| 審查者 | 結論 | 必須修 |\n|---|---|---|\n'
printf '%s\n' "${summary[@]}"
((bad)) && { echo "review-passed：不通過（每份結論都要「通過」且必須修為 0）"; exit 1; }
echo "review-passed：通過"
