#!/usr/bin/env bash
# 審查 workflow 的最後一步（review-passed）：名單上的審查（每張 PR 一份）要有結論，且「必須修」為 0 才成功（憲法第 6、10 條）。
# 名單不能是空的：只有空白時迴圈一圈都不跑，不能因此印「通過」。
# 必須修只限三類（不能玩、積分或機率、資安；docs/handoff/04「審查流程」第 4 點、D-2026-12-11-Z-01）：
#   每條必須修都要在 must_fix_kinds 標三類之一，條數等於 must_fix；標不出來或標了別的，就是結論格式不對，視為不通過。
# 用法：review-gate.sh <結論目錄> "<審查者…>" [PR 編號]
#   結論目錄底下是 <審查者>/result.json：{"verdict": "通過|不通過", "must_fix": <整數>, "must_fix_kinds": [<類別>…], "body": "<完整審查>"}。
#   給 PR 編號時，把每份結論貼成 PR 留言（需要 GH_TOKEN 與 pull-requests: write）；不給就只判定（腳本測試用）。
set -uo pipefail
dir=${1:?用法：review-gate.sh <結論目錄> "<審查者…>" [PR]} reviewers=${2:?} pr=${3:-}
[[ "$reviewers" =~ [^[:space:]] ]] || { echo "審查者名單是空的：沒有任何結論可以判定，視為不通過"; exit 1; }
bad=0 summary=()
for r in $reviewers; do
  f=$dir/$r/result.json
  if [[ ! -f "$f" ]]; then
    summary+=("| $r | 沒有產出結論 | — | — |"); bad=1
    body="審查者 \`$r\` 沒有產出結論（逾時、用量用完或輸出不合格式），視為不通過。看這次 workflow 的紀錄。"
  elif ! jq -e '.must_fix as $n | (.verdict | type == "string") and ($n | type == "number" and . >= 0 and floor == .) and (.body | type == "string")
      and (.must_fix_kinds | type == "array" and length == $n and all(.[]; IN("不能玩", "積分或機率", "資安")))' "$f" >/dev/null 2>&1; then
    summary+=("| $r | 結論格式不對 | — | — |"); bad=1
    body="審查者 \`$r\` 的結論不是預期的格式，視為不通過：必須修的類別只能是「不能玩」「積分或機率」「資安」，條數要等於必須修。"
  else
    verdict=$(jq -r .verdict "$f") must=$(jq -r .must_fix "$f") body=$(jq -r .body "$f")
    kinds=$(jq -r '.must_fix_kinds | if length == 0 then "—" else join("、") end' "$f")
    summary+=("| $r | $verdict | $must | $kinds |")
    if [[ "$verdict" != 通過 || "$must" != 0 ]]; then bad=1; fi
  fi
  if [[ -n "$pr" ]]; then
    printf '%s\n\n<sub>審查 workflow（GitHub Actions 全新環境，基準分支的提示與代理定義）・審查者 %s</sub>\n' "$body" "$r" |
      gh pr comment "$pr" --body-file - >/dev/null || { echo "貼留言失敗：$r"; bad=1; }
  fi
done
printf '| 審查者 | 結論 | 必須修 | 類別 |\n|---|---|---|---|\n'
printf '%s\n' "${summary[@]}"
((bad)) && { echo "review-passed：不通過（結論要「通過」且必須修為 0）"; exit 1; }
echo "review-passed：通過"
