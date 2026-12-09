#!/usr/bin/env bash
# CI：檢查 PR 內每一個 commit。用法：check-commit-msgs.sh <base>
#   1. 訊息符合 Conventional Commits，fix 帶 Lesson 行（check-commit-msg.sh；憲法第 11 條）；Lesson 行的編號真的有那一條教訓檔（第 3 點）。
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
# 3. 「Lesson: 」行裡的每一個編號，HEAD 都要有 docs/lessons/<編號>.md，而且檔內行首的標題就是「### <編號>」、後面不緊接數字
#    （教訓一條一檔，D-2026-12-09-Z-09）：只查格式時，改號漏改的 L-060 照樣通過（#21）。L-000 是範本，不算。
#    CI 的 HEAD 是合併後的樹，所以 PR 新增的教訓與基準上既有的都算。不分 commit 類型，帶了 Lesson 行就查。
#    兩個 PR 撞號時都會新增同一個 docs/lessons/<編號>.md，後合的那個在這個檔衝突，合併前就看得到。
lesson_problem() { # $1 = 編號；找得到就不印，找不到就印原因
  local path="docs/lessons/$1.md" body
  if [[ $(git cat-file -t "HEAD:$path" 2>/dev/null) != blob ]]; then
    echo "HEAD 沒有 $path"
    return
  fi
  body=$(git show "HEAD:$path") || { echo "讀不到 HEAD 的 $path"; return; }
  grep -qE "^### $1([^0-9]|\$)" <<<"$body" || echo "HEAD 的 $path 沒有「### $1」這個標題"
}
bad=0 n=0
while read -r sha; do
  n=$((n + 1))
  git log -1 --format=%B "$sha" >"$tmp" || exit 1
  if ! "$(dirname "$0")/check-commit-msg.sh" "$tmp"; then echo "  ↑ $sha"; bad=1; fi
  # 所有「Lesson: 」開頭的行裡的每一個編號都核對（main 上已有「Lesson: L-018、L-019、L-020」的寫法）。
  ids=$(awk '/^Lesson: / { s = $0; while (match(s, /L-[0-9][0-9][0-9]+/)) { print substr(s, RSTART, RLENGTH); s = substr(s, RSTART + RLENGTH) } }' "$tmp") || exit 1
  for id in $ids; do
    why=""
    if [[ $id == L-000 ]]; then why="L-000 是範本，不算"; else why=$(lesson_problem "$id"); fi
    if [[ -n $why ]]; then
      echo "$sha 的 Lesson 行指向 $id：$why；改指向實際存在的教訓，或在同一個 PR 補上 docs/lessons/$id.md（憲法第 11 條）"
      bad=1
    fi
  done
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
