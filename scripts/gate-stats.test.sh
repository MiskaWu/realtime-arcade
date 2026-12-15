#!/usr/bin/env bash
# gate-stats.sh 的回歸測試（作品集主張 C3：有幾個 PR 被門檻擋下）。
# 由 make test-scripts 在誘餌 repo 裡執行；不連 GitHub：用環境變數帶入假的 PR 與 workflow 執行紀錄，
# 另放一支假 gh 證明腳本在給了假資料時完全不呼叫 gh（只讀、不碰網路）。用法：gate-stats.test.sh
source "$(dirname "$0")/lib/script-test.sh" || exit 1

mkdir -p "$work/bin"
printf '#!/usr/bin/env bash\necho "gh 被呼叫了：$*" >&2\nexit 99\n' >"$work/bin/gh"
chmod +x "$work/bin/gh"

# PR 1：CI 紅一次後合併（sha a 紅、sha b 綠）；PR 2：第一輪不通過、第二輪通過後合併；
# PR 3：關掉重切；PR 4：一路綠；PR 5：還開著、第一輪不通過；PR 6：只有 startup_failure（不算被擋）
cat >"$work/prs.json" <<'EOF'
[
 {"number":1,"title":"t1","state":"MERGED","mergedAt":"2026-12-09T01:00:00Z","headRefName":"x/one","comments":[]},
 {"number":2,"title":"t2","state":"MERGED","mergedAt":"2026-12-09T02:00:00Z","headRefName":"x/two","comments":[
   {"body":"## 第一輪審查彙整（協調線）：不通過，必須修 2 項\n內文"},
   {"body":"一般留言，不是審查"},
   {"body":"## 第二輪審查彙整（協調線）：通過"}]},
 {"number":3,"title":"t3","state":"CLOSED","mergedAt":null,"headRefName":"x/three","comments":[
   {"body":"## 第一輪審查：不通過，必須修 1 項"},
   {"body":"和 main 衝突，從新的 main 重開成 #4"}]},
 {"number":4,"title":"t4","state":"MERGED","mergedAt":"2026-12-09T03:00:00Z","headRefName":"x/four","comments":[{"body":"## 第一輪審查（資安）：通過"}]},
 {"number":5,"title":"t5","state":"OPEN","mergedAt":null,"headRefName":"x/five","comments":[{"body":"## 第一輪審查結果：不通過（必須修 1 項）"}]},
 {"number":6,"title":"t6","state":"OPEN","mergedAt":null,"headRefName":"x/six","comments":[]},
 {"number":7,"title":"t7","state":"CLOSED","mergedAt":null,"headRefName":"x/seven","comments":[]}
]
EOF
cat >"$work/runs.json" <<'EOF'
[
 {"headBranch":"x/one","headSha":"a","event":"pull_request","workflowName":"ci","conclusion":"failure","createdAt":"2026-12-09T05:00:00Z"},
 {"headBranch":"x/one","headSha":"b","event":"pull_request","workflowName":"ci","conclusion":"success"},
 {"headBranch":"x/four","headSha":"c","event":"pull_request","workflowName":"ci","conclusion":"success"},
 {"headBranch":"main","headSha":"m","event":"push","workflowName":"ci","conclusion":"failure","createdAt":"2026-12-09T05:00:00Z"},
 {"headBranch":"x/six","headSha":"d","event":"pull_request_target","workflowName":"review","conclusion":"startup_failure"},
 {"headBranch":"x/five","headSha":"e","event":"pull_request","workflowName":"ci","conclusion":"failure","createdAt":"2026-12-09T09:00:00Z"}
]
EOF
run() { env PATH="$work/bin:$PATH" CHECK_ROOT="$1" GATE_STATS_PRS="$work/prs.json" GATE_STATS_RUNS="$work/runs.json" GATE_STATS_NOW=2026-12-09T12:00:00Z "$here/gate-stats.sh" "${@:2}"; }
q() { jq -r "$1" "$d/docs/results/gate-stats.json"; }

d=$(newrepo g1) || exit 1
expect 0 "假資料：不呼叫 gh 就算得出來" run "$d"
expect 0 "PR 總數 7" test "$(q .totals.prs)" = 7
expect 0 "被門檻擋下的 PR（CI 紅過或審查不通過）：1、2、3、5 共 4 個；7 只是被關掉、不算" test "$(q .totals.blocked_prs)" = 4
expect 0 "CI 紅過的 PR 有 2 個（1 和 5）" test "$(q .totals.ci_red_prs)" = 2
expect 0 "#1 的紅和 main 同一小時內也紅：記為和 main 同時紅" test "$(q .totals.ci_red_prs_with_main_red)" = 1
expect 0 "#5 的紅離 main 的紅超過一小時：記為只有 PR 自己紅" test "$(q .totals.ci_red_prs_pr_only)" = 1
expect 0 "結果檔的 note 寫明 CI 紅可能含環境造成的失敗" test "$(q '.note | contains("環境造成")')" = true
expect 0 "CI 紅的只算 pull_request 事件，main 上的 push 不算" test "$(q '.prs[]|select(.number==4)|.ci_failed_runs')" = 0
expect 0 "審查不通過的輪數：#2 一輪、#3 一輪、#5 一輪，共 3" test "$(q .totals.review_fail_rounds)" = 3
expect 0 "一般留言不算審查輪" test "$(q '.prs[]|select(.number==2)|.review_rounds')" = 2
expect 0 "關掉沒合併的 PR 有 2 個（3 和 7）" test "$(q .totals.closed_unmerged_prs)" = 2
expect 0 "關掉的那個有『重開』字樣，記為重切" test "$(q .totals.closed_unmerged_recut)" = 1
expect 0 "startup_failure 另外記數，不算 CI 紅" test "$(q .totals.startup_failure_runs)" = 1
expect 0 "結果檔記下抓取時間" test "$(q .fetched_at)" = 2026-12-09T12:00:00Z

d=$(newrepo g2) || exit 1
echo '[]' >"$work/prs.json"
echo '[]' >"$work/runs.json"
expect 0 "沒有任何 PR：全部為 0，不當成錯誤" run "$d"
expect 0 "沒有 PR 時被擋下 0 個" test "$(q .totals.blocked_prs)" = 0

d=$(newrepo g3) || exit 1
echo 'not json' >"$work/prs.json"
expect 1 "PR 資料不是合法 JSON 就擋" run "$d"

# 上限可調（GATE_STATS_LIMIT）：筆數到上限照樣擋，免得被截斷的資料照算；調高就算得出來。
d=$(newrepo g4) || exit 1
echo '[]' >"$work/prs.json"
echo '[{"headBranch":"x/a","headSha":"a","event":"push","workflowName":"ci","conclusion":"success"},{"headBranch":"x/b","headSha":"b","event":"push","workflowName":"ci","conclusion":"success"}]' >"$work/runs.json"
expect 1 "筆數到上限就擋" env GATE_STATS_LIMIT=2 PATH="$work/bin:$PATH" CHECK_ROOT="$d" GATE_STATS_PRS="$work/prs.json" GATE_STATS_RUNS="$work/runs.json" "$here/gate-stats.sh"
expect 0 "上限調高就算得出來" env GATE_STATS_LIMIT=3 PATH="$work/bin:$PATH" CHECK_ROOT="$d" GATE_STATS_PRS="$work/prs.json" GATE_STATS_RUNS="$work/runs.json" "$here/gate-stats.sh"
expect 1 "上限是 0 就拒絕（不能變成什麼都擋或什麼都放）" env GATE_STATS_LIMIT=0 PATH="$work/bin:$PATH" CHECK_ROOT="$d" GATE_STATS_PRS="$work/prs.json" GATE_STATS_RUNS="$work/runs.json" "$here/gate-stats.sh"
expect 1 "上限不是數字就拒絕" env GATE_STATS_LIMIT=abc PATH="$work/bin:$PATH" CHECK_ROOT="$d" GATE_STATS_PRS="$work/prs.json" GATE_STATS_RUNS="$work/runs.json" "$here/gate-stats.sh"

finish gate-stats
