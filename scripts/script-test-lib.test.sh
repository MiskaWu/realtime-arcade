#!/usr/bin/env bash
# scripts/lib/script-test.sh 自己的性質（lessons L-020 第二個症狀）：source 之後工作目錄是暫存目錄、不在任何 repo 裡，
# 路徑變數變成空字串時，`git -C ""` 與 commit_all "" 只會失敗，不會落到執行測試時所在的 repo。
# 直接跑單支測試（不經 run-script-tests.sh 的誘餌）時才有差：經執行器時，工作目錄本來就是誘餌。
source "$(dirname "$0")/lib/script-test.sh" || exit 1

expect 0 "工作目錄是暫存目錄" test "$(pwd -P)" = "$(cd "$work" && pwd -P)"
expect 1 "空路徑的 git 指令失敗（目前目錄不是 repo）" git -C "" rev-parse --git-dir
expect 1 "空路徑的 commit_all 失敗，不 commit 到別的 repo" commit_all "" "chore: 不該出現"
d=$(newrepo r1)
echo x >"$d/a.txt"
expect 0 "暫存 repo 照常可用" commit_all "$d" "chore: 暫存 repo 的 commit"

finish script-test-lib.test
