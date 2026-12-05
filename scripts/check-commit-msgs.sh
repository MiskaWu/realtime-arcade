#!/usr/bin/env bash
# CI：檢查 PR 內每一個 commit 的訊息。用法：check-commit-msgs.sh <base>
set -uo pipefail
base=${1:?用法：check-commit-msgs.sh <base>}
tmp=$(mktemp) || exit 1
trap 'rm -f "$tmp"' EXIT
bad=0 n=0
while read -r sha; do
  n=$((n + 1))
  git log -1 --format=%B "$sha" >"$tmp" || exit 1
  if ! "$(dirname "$0")/check-commit-msg.sh" "$tmp"; then echo "  ↑ $sha"; bad=1; fi
done < <(git rev-list "$base..HEAD")
((bad)) && exit 1
echo "提交訊息：$n 個 commit 通過"
