#!/usr/bin/env bash
# 作品集主張 C3：有幾個 PR 被門檻擋下。只讀 GitHub（gh pr list、gh run list），不留言、不改任何東西，結果寫 docs/results/gate-stats.json。
# 「被門檻擋下」的 PR 指符合任一項：
#   1. CI 紅過：該 PR 分支上有 workflow「ci」在 pull_request 事件下結論為 failure 的執行（不算 main 上的 push）；
#   2. 審查不通過：PR 留言有標題以「## 第○輪審查」開頭、且標題含「不通過」的審查結論（輪數另外加總）；
#      或審查 workflow（review）有結論為 failure 的執行；
#   3. 關掉沒合併（closed_unmerged）；其中留言提到重開／重切／取代／併進的，另記為 recut。
# startup_failure（workflow 沒能啟動）是基礎設施問題，另外記數，不算被擋下。
# 限制：輪數以單一 PR 的留言為準，重切成新 PR 後輪次由新 PR 接著算，所以跨 PR 的同一批內容會各算各的。
# 用法：gate-stats.sh [--out 檔案]。需要 gh（已登入）與 jq。
# 腳本測試用：GATE_STATS_PRS、GATE_STATS_RUNS 帶入 JSON 檔（這時完全不呼叫 gh）、GATE_STATS_NOW 固定抓取時間、CHECK_ROOT 指定 repo 根。
set -uo pipefail
root=${CHECK_ROOT:-$(cd "$(dirname "$0")/.." && pwd)}
cd "$root" || exit 1
out=docs/results/gate-stats.json
while (($#)); do
  case $1 in
    --out) out=${2:?--out 要接檔案}; shift ;;
    *) echo "不認得的參數：$1" >&2; exit 2 ;;
  esac
  shift
done
command -v jq >/dev/null || { echo "需要 jq" >&2; exit 1; }
limit=1000
tmp=$(mktemp -d) || exit 1
trap 'rm -rf "$tmp"' EXIT

if [[ -n ${GATE_STATS_PRS:-} ]]; then
  cp "$GATE_STATS_PRS" "$tmp/prs.json" && cp "${GATE_STATS_RUNS:?GATE_STATS_RUNS 也要給}" "$tmp/runs.json" || exit 1
else
  command -v gh >/dev/null || { echo "需要 gh" >&2; exit 1; }
  gh pr list --state all --limit "$limit" --json number,title,state,mergedAt,headRefName,comments >"$tmp/prs.json" || { echo "gh pr list 失敗" >&2; exit 1; }
  gh run list --limit "$limit" --json headBranch,headSha,event,workflowName,conclusion >"$tmp/runs.json" || { echo "gh run list 失敗" >&2; exit 1; }
fi
for f in prs runs; do
  jq -e 'type == "array"' "$tmp/$f.json" >/dev/null 2>&1 || { echo "$f 資料不是 JSON 陣列" >&2; exit 1; }
done
for f in prs runs; do
  n=$(jq length "$tmp/$f.json")
  ((n < limit)) || { echo "警告：$f 筆數達上限 $limit，可能被截斷，結果不完整" >&2; exit 1; }
done
now=${GATE_STATS_NOW:-$(date -u +%Y-%m-%dT%H:%M:%SZ)}

result=$(jq -n --slurpfile prs "$tmp/prs.json" --slurpfile runs "$tmp/runs.json" --arg now "$now" '
  ($runs[0]) as $runs
  | ($prs[0] | map(
      . as $p
      | ([.comments[]?.body | split("\n")[0] | select(test("^## 第.{1,3}輪審查"))
          | {heading: ., verdict: (if test("不通過") then "fail" elif test("通過") then "pass" else "unknown" end)}]) as $rounds
      | ([$runs[] | select(.headBranch == $p.headRefName and (.event == "pull_request" or .event == "pull_request_target"))]) as $r
      | (.state == "CLOSED" and .mergedAt == null) as $closed
      | {number, title, state, merged: (.mergedAt != null), head: .headRefName,
         review_rounds: ($rounds | length),
         review_fail_rounds: ([$rounds[] | select(.verdict == "fail")] | length),
         ci_failed_runs: ([$r[] | select(.workflowName == "ci" and .conclusion == "failure")] | length),
         review_workflow_failed_runs: ([$r[] | select(.workflowName == "review" and .conclusion == "failure")] | length),
         startup_failure_runs: ([$r[] | select(.conclusion == "startup_failure")] | length),
         closed_unmerged: $closed,
         recut: ($closed and ([.comments[]?.body | select(test("重開|重切|取代|併進|併到"))] | length) > 0)}
      | .blocked = (.ci_failed_runs > 0 or .review_fail_rounds > 0 or .review_workflow_failed_runs > 0 or .closed_unmerged)
    )) as $list
  | {schema: 1,
     what: "被門檻擋下的 PR 統計（作品集主張 C3）；只讀 GitHub，判斷規則見 scripts/gate-stats.sh 開頭",
     fetched_at: $now,
     totals: {
       prs: ($list | length),
       merged_prs: ([$list[] | select(.merged)] | length),
       blocked_prs: ([$list[] | select(.blocked)] | length),
       blocked_by_ci_or_review_prs: ([$list[] | select(.ci_failed_runs > 0 or .review_fail_rounds > 0 or .review_workflow_failed_runs > 0)] | length),
       ci_red_prs: ([$list[] | select(.ci_failed_runs > 0)] | length),
       review_fail_prs: ([$list[] | select(.review_fail_rounds > 0 or .review_workflow_failed_runs > 0)] | length),
       review_rounds: ([$list[].review_rounds] | add // 0),
       review_fail_rounds: ([$list[].review_fail_rounds] | add // 0),
       closed_unmerged_prs: ([$list[] | select(.closed_unmerged)] | length),
       closed_unmerged_recut: ([$list[] | select(.recut)] | length),
       startup_failure_runs: ([$list[].startup_failure_runs] | add // 0)
     },
     prs: $list}') || { echo "統計失敗" >&2; exit 1; }

mkdir -p "$(dirname "$out")" && jq . <<<"$result" >"$out" || exit 1
jq -r '.totals | to_entries[] | "\(.key)\t\(.value)"' "$out"
