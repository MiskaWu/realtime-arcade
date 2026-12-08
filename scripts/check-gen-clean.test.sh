#!/usr/bin/env bash
# check-gen-clean.sh 的自測：在暫存的 git repo 裡驗證
#   1. 乾淨時通過；
#   2. 產生碼被改動（已追蹤檔）時失敗；
#   3. 產生了新檔但沒 git add（未追蹤）時失敗——舊的 `git diff --exit-code` 看不到這一種；
#   4. 其他遊戲、其他語言的產生碼目錄也都看得到。
set -uo pipefail
cd "$(dirname "$0")/.." || exit 1
src=$PWD
tmp=$(mktemp -d) || exit 1
trap 'rm -rf "$tmp"' EXIT

fail() { echo "check-gen-clean.test：失敗：$1" >&2; exit 1; }

mkdir -p "$tmp/scripts" || exit 1
cp "$src/scripts/check-gen-clean.sh" "$tmp/scripts/" || exit 1
cd "$tmp" || exit 1
git init -q . || exit 1
for d in gen/go/x games/aaa/internal/gen games/aaa/web/src/gen games/aaa/bots/python/gen; do
  mkdir -p "$d" && echo old >"$d/a.txt" || exit 1
done
git add -A && git -c user.name=t -c user.email=t@example.invalid commit -q -m init || exit 1

scripts/check-gen-clean.sh >/dev/null || fail "乾淨時應通過"

echo changed >gen/go/x/a.txt
scripts/check-gen-clean.sh >/dev/null && fail "已追蹤的產生檔被改動時應失敗"
git checkout -q -- gen/go/x/a.txt

for d in gen/go/x games/aaa/internal/gen games/aaa/web/src/gen games/aaa/bots/python/gen; do
  echo new >"$d/new.txt"
  # 舊做法：git diff 看不到未追蹤檔（這一行證明測試真的在測那個縫）
  git diff --exit-code >/dev/null || fail "前提不成立：git diff 不該看到未追蹤檔（$d）"
  scripts/check-gen-clean.sh >/dev/null && fail "未追蹤的新產生檔應失敗：$d"
  rm "$d/new.txt"
done

scripts/check-gen-clean.sh >/dev/null || fail "清掉後應再次通過"
echo "check-gen-clean.test：通過"
