#!/usr/bin/env bash
# ci-need.sh 的回歸測試：只有 success 算通過；略過、失敗、取消、空值都要擋（略過的必要檢查 GitHub 當成通過）。
source "$(dirname "$0")/lib/script-test.sh" || exit 1
expect_out 0 "依賴的工作通過" "gate：通過" "$here/ci-need.sh" gate success
for r in failure skipped cancelled; do
  expect_out 1 "依賴的工作是 $r" "gate 沒有通過（結果：$r）" "$here/ci-need.sh" gate "$r"
done
expect_out 1 "結果是空的（運算式寫錯）" "結果：空的" "$here/ci-need.sh" gate ""
expect 1 "沒給工作名" "$here/ci-need.sh"
finish ci-need
