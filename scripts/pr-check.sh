#!/usr/bin/env bash
# CI 經 PR_BASE 指定基準、只需要 git 的檢查（ci.yml 憲法閘門 gate 的 check-sim-tests、check-commit-msgs），本機 make verify-l0 與
# verify-fast 也經這裡跑同一支（lessons L-028）。用法：pr-check.sh [--needs-commits] <檢查腳本>，檢查腳本收一個參數 <基準>。
# 基準：PR_BASE 有值就照用、不略過（CI 在 PR 傳 origin/<基準分支>，推上 main 時傳推送前的那顆 commit）；沒有就是 HEAD 與 origin/main 的分岔點。
# CI=true 而 PR_BASE 是空的就失敗：ci.yml 的步驟漏了 env 時，不能落到本機的略過規則安靜放行
# （Makefile 的 proto-check 同一種寫法；ci.yml 漏了 PR_BASE 由 ci-parity.test.sh 在靜態檢查先擋）。
# 本機略過的情況印一行「略過 <檢查>：<原因>」、結束碼 0，不安靜略過：沒有 origin/main、目前在 main 上、
# 帶 --needs-commits 而分支上還沒有自己的 commit（提交訊息檢查沒有東西可查；動到 sim 的檢查照樣看工作樹）。
set -uo pipefail
needs_commits=0
if [[ ${1:-} == --needs-commits ]]; then
  needs_commits=1
  shift
fi
check=${1:?用法：pr-check.sh [--needs-commits] <檢查腳本>}
name=$(basename "$check" .sh)
if [[ -n ${PR_BASE:-} ]]; then exec "$check" "$PR_BASE"; fi
if [[ ${CI:-} == true ]]; then
  echo "$name：CI 裡沒有 PR_BASE，無從決定基準（ci.yml 跑這一步要傳 PR_BASE: origin/\${{ github.base_ref }}；本機帶了 CI=true 就一起給 PR_BASE=origin/main）" >&2
  exit 1
fi

skip() {
  echo "略過 $name：$1"
  exit 0
}
git rev-parse --verify -q refs/remotes/origin/main >/dev/null || skip "沒有 origin/main，無從比對分支（先 git fetch origin）"
[[ $(git symbolic-ref -q --short HEAD) == main ]] && skip "目前在 main 上，沒有分支可比（CI 推上 main 時另給 PR_BASE）"
base=$(git merge-base refs/remotes/origin/main HEAD) || {
  echo "$name：找不到 HEAD 與 origin/main 的分岔點（淺層 clone 要先 git fetch --unshallow）" >&2
  exit 1
}
if ((needs_commits)) && [[ $base == "$(git rev-parse HEAD)" ]]; then skip "分支上還沒有自己的 commit"; fi
exec "$check" "$base"
