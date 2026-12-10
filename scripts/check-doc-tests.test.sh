#!/usr/bin/env bash
# check-doc-tests.sh 的回歸測試：文件提到的測試名要真的存在，遊戲與 platform/ 的測試都算。
# 檢查腳本會 cd 到自己的上一層，所以在暫存目錄裡照 repo 的版面複製一份來跑，不讀真的 repo。用法：check-doc-tests.test.sh
source "$(dirname "$0")/lib/script-test.sh" || exit 1

fake=$work/repo
mkdir -p "$fake/scripts" "$fake/docs" "$fake/games/demo/internal/sim" "$fake/games/demo/cmd/server" \
  "$fake/games/demo/docs" "$fake/platform/widget" || exit 1
cp "$here/check-doc-tests.sh" "$fake/scripts/" || exit 1
touch "$fake/AGENTS.md" "$fake/CONSTITUTION.md" "$fake/README.md" || exit 1
printf 'package sim\n\nfunc TestGameRule(t *testing.T) {}\n' >"$fake/games/demo/internal/sim/rule_test.go"
printf 'package server\n\nfunc TestServe(t *testing.T) {}\n' >"$fake/games/demo/cmd/server/main_test.go"
printf 'package widget\n\n// TestOnlyInComment 只出現在註解裡，不算\nfunc TestPlatformThing(t *testing.T) {}\n' >"$fake/platform/widget/widget_test.go"

# doc <檔名> <內容>：寫一份文件，印出路徑
doc() { printf '%s\n' "$2" >"$fake/docs/$1" && echo "$fake/docs/$1"; }

expect 0 "遊戲 internal 與 cmd 的測試名存在" "$fake/scripts/check-doc-tests.sh" "$(doc game.md '見 `TestGameRule`、`TestServe`')"
expect 0 "platform/ 的測試名存在（模組的驗收條件會引用）" "$fake/scripts/check-doc-tests.sh" "$(doc platform.md '見 `TestPlatformThing`')"
expect_out 1 "沒有這支測試就擋" "TestMissing" "$fake/scripts/check-doc-tests.sh" "$(doc missing.md '見 `TestMissing`')"
expect_out 1 "只出現在註解裡不算" "TestOnlyInComment" "$fake/scripts/check-doc-tests.sh" "$(doc comment.md '見 `TestOnlyInComment`')"
rm "$fake"/docs/*.md
doc all.md '見 `TestGameRule`、`TestPlatformThing`' >/dev/null
expect 0 "不帶參數時掃 docs、games/*/docs、platform 底下的文件" "$fake/scripts/check-doc-tests.sh"
printf '見 `TestNope`\n' >"$fake/platform/widget/README.md"
expect_out 1 "不帶參數時 platform 底下的 README 也會掃到" "TestNope" "$fake/scripts/check-doc-tests.sh"

finish check-doc-tests
