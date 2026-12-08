#!/usr/bin/env bash
# CI：檢查 PR 內每一個 commit。用法：check-commit-msgs.sh <base>
#   1. 訊息符合 Conventional Commits，fix 帶 Lesson 行（check-commit-msg.sh；憲法第 11 條）。
#   2. 作者與提交者信箱只能是 GitHub 的 noreply（<id>+<帳號>@users.noreply.github.com，機器人帳號的 <id>+<名稱>[bot]@…，或網頁操作的 noreply@github.com）：
#      repo 是公開的，commit 不得帶個人聯絡資訊（憲法第 15 條）。本機 commit 寫成
#      git -c user.name=<帳號> -c user.email=<id>+<帳號>@users.noreply.github.com commit …
# 略過合併節點（--no-merges）只略過節點本身：CI 跑在 GitHub 合成的合併節點上，PR 中途按「Update branch」也會留下合併節點，
# 這些都不是作者寫的訊息；PR 的每一顆非合併 commit（包括經由合併節點帶進來的側枝）照樣檢查（lessons L-018）。
set -uo pipefail
base=${1:?用法：check-commit-msgs.sh <base>}
shas=$(git rev-list --no-merges "$base..HEAD") || { echo "找不到要檢查的 commit：基準 $base 讀不到" >&2; exit 1; }
[[ -n $shas ]] || { echo "找不到要檢查的 commit：$base..HEAD 沒有任何非合併的 commit，基準可能不對" >&2; exit 1; }
tmp=$(mktemp) || exit 1
trap 'rm -f "$tmp"' EXIT
noreply='^([0-9]+\+)?[A-Za-z0-9-]+(\[bot\])?@users\.noreply\.github\.com$|^noreply@github\.com$'
bad=0 n=0
while read -r sha; do
  n=$((n + 1))
  git log -1 --format=%B "$sha" >"$tmp" || exit 1
  if ! "$(dirname "$0")/check-commit-msg.sh" "$tmp"; then echo "  ↑ $sha"; bad=1; fi
  for who in author committer; do
    fmt=%ae
    [[ $who == committer ]] && fmt=%ce
    email=$(git log -1 --format="$fmt" "$sha") || exit 1
    if [[ ! $email =~ $noreply ]]; then
      echo "$sha 的 $who 信箱不是 GitHub noreply（公開 repo 不得帶個人聯絡資訊，憲法第 15 條）；改用 git -c user.email=<id>+<帳號>@users.noreply.github.com"
      bad=1
    fi
  done
done <<<"$shas"
((bad)) && exit 1
echo "提交訊息與作者信箱：$n 個 commit 通過"
