#!/usr/bin/env bash
# check-decisions.sh 的回歸測試：自主決策紀錄的格式
# 由 make test-scripts（scripts/run-script-tests.sh）在誘餌 repo 裡執行；每支至少一組「一定過」與一組「一定不過」的資料，
# 證明檢查真的會擋（lessons L-014）。資料在暫存目錄現做，不放進 repo。用法：check-decisions.test.sh
source "$(dirname "$0")/lib/script-test.sh" || exit 1

decision() { # $1 檔名主幹 $2 可否復原的值
  cat <<EOF
# D-$1 先用替身

- 時間：2026-12-08 14:20（台北）　提出：C 線　裁決模型：Opus 5.5／high
- 問題：模組還沒好
- 選項：
  1. 用替身（利：不擋／弊：之後要換）
  2. 先不做、繞過（利：省事／弊：擋住驗收）
- 決定：用替身
- 理由：主張 3
- 可否復原：$2
- 復原方法與成本：換掉替身，半小時
- 影響的檔案或 PR：games/x
- 請擁有者回看的重點：無
- 擁有者的回應：
EOF
}
d=$work/dec && mkdir -p "$d/docs/decisions"
decision 2026-12-08-C-01 可 >"$d/docs/decisions/2026-12-08-C-01.md"
expect 0 "裁決紀錄：格式齊全" env CHECK_ROOT="$d" "$here/check-decisions.sh"
decision 2026-12-08-C-02 也許 >"$d/docs/decisions/2026-12-08-C-02.md"
expect 1 "裁決紀錄：可否復原不是 可／部分／否" env CHECK_ROOT="$d" "$here/check-decisions.sh"
rm "$d/docs/decisions/2026-12-08-C-02.md"
decision 2026-12-08-C-03 可 | grep -v '理由' >"$d/docs/decisions/2026-12-08-C-03.md"
expect 1 "裁決紀錄：缺欄位" env CHECK_ROOT="$d" "$here/check-decisions.sh"
rm "$d/docs/decisions/2026-12-08-C-03.md"
decision 2026-12-08-C-04 可 | grep -v '  2\.' >"$d/docs/decisions/2026-12-08-C-04.md"
expect 1 "裁決紀錄：選項少於兩個" env CHECK_ROOT="$d" "$here/check-decisions.sh"
rm "$d/docs/decisions/2026-12-08-C-04.md"
decision 2026-12-08-C-01 可 >"$d/docs/decisions/c-1.md"
expect 1 "裁決紀錄：檔名不是 <日期>-<線>-<序號>" env CHECK_ROOT="$d" "$here/check-decisions.sh"
rm "$d/docs/decisions/c-1.md"
decision 2026-12-08-C-09 可 >"$d/docs/decisions/2026-12-08-C-05.md"
expect 1 "裁決紀錄：標題編號與檔名不一致" env CHECK_ROOT="$d" "$here/check-decisions.sh"

finish check-decisions
