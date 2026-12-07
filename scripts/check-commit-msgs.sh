#!/usr/bin/env bash
# CI：檢查 PR 內每一個 commit。用法：check-commit-msgs.sh <base>
#   1. 訊息符合 Conventional Commits，fix 帶 Lesson 行（check-commit-msg.sh；憲法第 11 條）。
#   2. 作者與提交者信箱只能是 GitHub 的 noreply（<id>+<帳號>@users.noreply.github.com，或網頁操作的 noreply@github.com）：
#      repo 是公開的，commit 不得帶個人聯絡資訊（憲法第 15 條）。本機 commit 寫成
#      git -c user.name=<帳號> -c user.email=<id>+<帳號>@users.noreply.github.com commit …
set -uo pipefail
base=${1:?用法：check-commit-msgs.sh <base>}
tmp=$(mktemp) || exit 1
trap 'rm -f "$tmp"' EXIT
noreply='^([0-9]+\+)?[A-Za-z0-9-]+@users\.noreply\.github\.com$|^noreply@github\.com$'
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
done < <(git rev-list "$base..HEAD")
((bad)) && exit 1
echo "提交訊息與作者信箱：$n 個 commit 通過"
