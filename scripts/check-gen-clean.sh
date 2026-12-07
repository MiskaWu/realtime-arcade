#!/usr/bin/env bash
# make gen-check 的比對：重新產生之後，產生碼目錄與提交的內容不能有任何差異。
# 用 git status 而不是 git diff：忘了 git add 的新產生檔（未追蹤）也要抓到。
set -uo pipefail
cd "$(dirname "$0")/.." || exit 1
out=$(git status --porcelain -- gen/ 'games/*/internal/gen/' 'games/*/web/src/gen/' 'games/*/bots/python/gen/') || exit 1
if [[ -n $out ]]; then
  echo "產生碼與提交的內容不同（含還沒加入的新檔）："
  echo "$out"
  exit 1
fi
echo "產生碼與提交的內容一致"
