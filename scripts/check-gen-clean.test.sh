#!/usr/bin/env bash
# check-gen-clean.sh 的自測：在暫存的 git repo 裡驗證
#   1. 乾淨時通過；
#   2. 產生碼被改動（已追蹤檔）時失敗；
#   3. 產生了新檔但沒 git add（未追蹤）時失敗——舊的 `git diff --exit-code` 看不到這一種；
#   4. 其他遊戲、其他語言的產生碼目錄也都看得到。
set -uo pipefail
# 在 git hook 裡跑時 GIT_DIR 等變數指向真的 repo，不清掉的話暫存 repo 的操作會做到真的 repo 上（lessons L-020）。
while read -r v; do unset "$v"; done < <(git rev-parse --local-env-vars)
export GIT_CONFIG_GLOBAL=/dev/null GIT_CONFIG_NOSYSTEM=1
fail() { echo "check-gen-clean.test：失敗：$1" >&2; exit 1; }
src=$(cd "$(dirname "$0")/.." && pwd) || exit 1
tmp=$(mktemp -d) || exit 1
trap 'rm -rf "$tmp"' EXIT
# 暫存目錄不能落在任何 repo 裡，否則 git 指令會找到上層的 repo。
git -C "$tmp" rev-parse --git-dir >/dev/null 2>&1 && fail "暫存目錄 $tmp 在某個 git repo 裡"

mkdir -p "$tmp/scripts" || exit 1
cp "$src/scripts/check-gen-clean.sh" "$tmp/scripts/" || exit 1
git -C "$tmp" init -q . || exit 1
for d in gen/go/x games/aaa/internal/gen games/aaa/web/src/gen games/aaa/bots/python/gen; do
  mkdir -p "$tmp/$d" && echo old >"$tmp/$d/a.txt" || exit 1
done
git -C "$tmp" add -A && git -C "$tmp" -c user.name=t -c user.email=t@example.invalid -c commit.gpgsign=false commit -q -m init || exit 1
cd "$tmp" || exit 1

scripts/check-gen-clean.sh >/dev/null || fail "乾淨時應通過"

echo changed >gen/go/x/a.txt
scripts/check-gen-clean.sh >/dev/null && fail "已追蹤的產生檔被改動時應失敗"
git -C "$tmp" checkout -q -- gen/go/x/a.txt

for d in gen/go/x games/aaa/internal/gen games/aaa/web/src/gen games/aaa/bots/python/gen; do
  echo new >"$d/new.txt"
  # 舊做法：git diff 看不到未追蹤檔（這一行證明測試真的在測那個縫）
  git -C "$tmp" diff --exit-code >/dev/null || fail "前提不成立：git diff 不該看到未追蹤檔（$d）"
  scripts/check-gen-clean.sh >/dev/null && fail "未追蹤的新產生檔應失敗：$d"
  rm "$d/new.txt"
done

scripts/check-gen-clean.sh >/dev/null || fail "清掉後應再次通過"

# 使用者把 status.showUntrackedFiles 設成 no 時，未追蹤的新檔也要抓到（腳本明寫 --untracked-files=all）。
git -C "$tmp" config status.showUntrackedFiles no
echo new >gen/go/x/new.txt
scripts/check-gen-clean.sh >/dev/null && fail "showUntrackedFiles=no 時未追蹤的新檔應失敗"
rm gen/go/x/new.txt
echo "check-gen-clean.test：通過"
