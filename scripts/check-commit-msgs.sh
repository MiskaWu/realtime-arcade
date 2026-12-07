#!/usr/bin/env bash
# CI：檢查 PR 內每一個 commit 的訊息。用法：check-commit-msgs.sh <base>
# 略過合併節點（--no-merges）只略過節點本身：CI 跑在 GitHub 合成的合併節點上，PR 中途按「Update branch」也會留下合併節點，
# 這些都不是作者寫的訊息；PR 的每一顆非合併 commit（包括經由合併節點帶進來的側枝）照樣檢查（lessons L-018）。
set -uo pipefail
base=${1:?用法：check-commit-msgs.sh <base>}
shas=$(git rev-list --no-merges "$base..HEAD") || { echo "找不到要檢查的 commit：基準 $base 讀不到" >&2; exit 1; }
[[ -n $shas ]] || { echo "找不到要檢查的 commit：$base..HEAD 沒有任何非合併的 commit，基準可能不對" >&2; exit 1; }
tmp=$(mktemp) || exit 1
trap 'rm -f "$tmp"' EXIT
bad=0 n=0
while read -r sha; do
  n=$((n + 1))
  git log -1 --format=%B "$sha" >"$tmp" || exit 1
  if ! "$(dirname "$0")/check-commit-msg.sh" "$tmp"; then echo "  ↑ $sha"; bad=1; fi
done <<<"$shas"
((bad)) && exit 1
echo "提交訊息：$n 個 commit 通過"
