#!/usr/bin/env bash
# check-metrics-table.sh 的回歸測試：指標表的數字要來自租用雲端機器的結果檔（憲法第 8 條）
# 由 make test-scripts（scripts/run-script-tests.sh）在誘餌 repo 裡執行；每支至少一組「一定過」與一組「一定不過」的資料，
# 證明檢查真的會擋（lessons L-014）。資料在暫存目錄現做，不放進 repo。用法：check-metrics-table.test.sh
source "$(dirname "$0")/lib/script-test.sh" || exit 1

metrics_fixture() { # $1 目錄 $2 README 的實測欄 $3 環境欄 $4 結果檔的 instance_type $5 結果檔的 commit（空 = HEAD）
  local d=$1 commit=${5:-$(git -C "$1" rev-parse --short=12 HEAD)}
  mkdir -p "$d/games/demo/perf/results"
  jq -n --arg it "$4" --arg c "$commit" \
    '{schema: 1, env: {instance_type: $it, cpu: "x", os: "linux", go: "go1.27.4", commit: $c, command: "bot loadtest", started_at: "2026-12-09T10:00:00+08:00"}, rooms: 4321}' \
    >"$d/games/demo/perf/results/r.json"
  printf '<!-- metrics:demo:begin -->\n| 指標 | 目標 | 實測 | 環境 |\n|---|---|---|---|\n| 房間數 | TBD | %s | %s |\n<!-- metrics:demo:end -->\n' "$2" "$3" >"$d/README.md"
}
d=$(newrepo m1) || exit 1; metrics_fixture "$d" TBD TBD c7g.large
expect 0 "指標表：全部 TBD" env CHECK_ROOT="$d" "$here/check-metrics-table.sh"
d=$(newrepo m2) || exit 1; metrics_fixture "$d" "4321 房" "c7g.large，commit x" c7g.large
expect 0 "指標表：數字來自租用機器的結果檔" env CHECK_ROOT="$d" "$here/check-metrics-table.sh"
d=$(newrepo m3) || exit 1; metrics_fixture "$d" "4321 房" "c7g.large" ""
expect 1 "指標表：結果檔沒有雲端機型" env CHECK_ROOT="$d" "$here/check-metrics-table.sh"
d=$(newrepo m4) || exit 1; metrics_fixture "$d" "4321 房" "16 核開發機" c7g.large
expect 1 "指標表：環境欄不是結果檔的機型" env CHECK_ROOT="$d" "$here/check-metrics-table.sh"
d=$(newrepo m5) || exit 1; metrics_fixture "$d" "9999 房" "c7g.large" c7g.large
expect 1 "指標表：數字不在結果檔裡" env CHECK_ROOT="$d" "$here/check-metrics-table.sh"
d=$(newrepo m6) || exit 1; metrics_fixture "$d" TBD TBD c7g.large "0123456789ab-dirty"
expect 1 "指標表：結果檔量的是未 commit 的程式" env CHECK_ROOT="$d" "$here/check-metrics-table.sh"
d=$(newrepo m7) || exit 1; metrics_fixture "$d" TBD TBD c7g.large "0123456789ab"
expect 1 "指標表：結果檔的 commit 不在歷史裡" env CHECK_ROOT="$d" "$here/check-metrics-table.sh"

finish check-metrics-table
