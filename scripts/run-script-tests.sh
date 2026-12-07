#!/usr/bin/env bash
# 跑全部腳本測試（scripts/*.test.sh，新增的測試檔自動納入）。用法：run-script-tests.sh
# 每支測試都在「GIT_DIR 指向誘餌 repo」的環境下跑，模擬 git hook 裡的環境（lefthook 的 pre-push 會跑 verify-l0）；
# 跑完誘餌的 HEAD、分支與 reflog 必須不變：測試只能動自己的暫存 repo（lessons L-020）。
set -uo pipefail
while read -r v; do unset "$v"; done < <(git rev-parse --local-env-vars)
cd "$(dirname "$0")/.." || exit 1
decoy=$(mktemp -d) || exit 1
trap 'rm -rf "$decoy"' EXIT
git -C "$decoy" init -q -b main || exit 1
git -C "$decoy" -c user.name=test -c user.email=test -c commit.gpgsign=false commit -q --allow-empty -m 'chore: 誘餌' || exit 1

state() {
  git -C "$decoy" for-each-ref --format='%(refname) %(objectname)'
  git -C "$decoy" symbolic-ref -q HEAD || echo "HEAD 分離"
  git -C "$decoy" rev-parse HEAD
  git -C "$decoy" reflog --all --format='%H %gs'
}

before=$(state)
n=0
for t in scripts/*.test.sh; do
  n=$((n + 1))
  echo "== $t"
  GIT_DIR="$decoy/.git" GIT_WORK_TREE="$decoy" "$t"
  rc=$?
  if [[ $(state) != "$before" ]]; then
    echo "失敗：$t 不封閉，改到了 GIT_DIR 指向的 repo（在 git hook 裡跑時，那就是真的 repo；lessons L-020）"
    exit 1
  fi
  ((rc == 0)) || { echo "失敗：$t（結束碼 $rc）"; exit 1; }
done
((n > 0)) || { echo "失敗：scripts/ 底下沒有找到任何 *.test.sh"; exit 1; }
echo "腳本測試：$n 支通過，都沒有動到 GIT_DIR 指向的 repo"
