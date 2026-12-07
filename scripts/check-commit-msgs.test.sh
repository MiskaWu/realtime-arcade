#!/usr/bin/env bash
# check-commit-msgs.sh 的回歸測試（lessons L-018）。
# PR 的 CI 跑在 GitHub 合成的合併節點上（HEAD = 「Merge <PR 頭> into <基準>」），這個節點不是 PR 的 commit。
# 要釘住的性質：略過合併節點只略過節點本身，PR 的每一顆非合併 commit 都照樣檢查，
# 包括 PR 中途按「Update branch」留下的合併節點之前的 commit，以及合併進來的側枝。
# 另外釘住憲法第 15 條：作者與提交者信箱只能是 GitHub noreply，兩者分開檢查。
# 用法：check-commit-msgs.test.sh
set -uo pipefail
# git hook 會匯出 GIT_DIR 等變數，優先於 git -C；不清掉，暫存 repo 的操作會做到真的 repo 上（lessons L-020）。
while read -r v; do unset "$v"; done < <(git rev-parse --local-env-vars)
export GIT_CONFIG_GLOBAL=/dev/null GIT_CONFIG_NOSYSTEM=1 # 使用者的設定（預設分支名、簽章、hooksPath）不能影響結果
script="$(cd "$(dirname "$0")" && pwd)/check-commit-msgs.sh"
root=$(mktemp -d) || exit 1
trap 'rm -rf "$root"' EXIT
fail=0 n=0 repo=""

fresh() { # 每個情況用一個新的暫存 repo，main 上有一顆基準 commit
  repo="$root/$1"
  mkdir -p "$repo" || exit 1
  if git -C "$repo" rev-parse --git-dir >/dev/null 2>&1; then
    echo "失敗：$repo 已經落在某個 repo 裡（GIT_DIR 沒清掉，或暫存目錄在 repo 底下），停止以免改到別的 repo"; exit 1
  fi
  g init -q -b main
  [[ $(cd "$(git -C "$repo" rev-parse --absolute-git-dir)" && pwd -P) == "$(cd "$repo" && pwd -P)/.git" ]] ||
    { echo "失敗：暫存 repo 沒有建在 $repo，停止以免改到別的 repo"; exit 1; }
  g commit -q --allow-empty -m 'chore: 基準'
}
g() { git -C "$repo" -c user.name=test -c user.email=1+test@users.noreply.github.com -c commit.gpgsign=false "$@" >/dev/null || exit 1; }
c() { g commit -q --allow-empty -m "$1"; }
merge_ref() { # 模擬 GitHub 的 refs/pull/N/merge：在基準上用 --no-ff 合入 PR 頭
  g switch -q --detach main
  g merge -q --no-ff pr -m "Merge $(git -C "$repo" rev-parse pr) into $(git -C "$repo" rev-parse main)"
}
expect() { # $1 = pass|fail，$2 = 輸出必須包含的字串，$3 = 情況說明，$4 = 基準
  n=$((n + 1))
  local out rc
  out=$(cd "$repo" && "$script" "$4" 2>&1)
  rc=$?
  if [[ $1 == pass ]] && ((rc != 0)); then echo "失敗：$3 應該通過，卻被擋下：$out"; fail=1; return; fi
  if [[ $1 == fail ]] && ((rc == 0)); then echo "失敗：$3 應該被擋下，卻通過：$out"; fail=1; return; fi
  [[ $out == *"$2"* ]] || { echo "失敗：$3 的輸出沒有「$2」：$out"; fail=1; }
}

fresh simple
g switch -q -c pr
c 'docs: PR 的 commit'
merge_ref
expect pass "提交訊息與作者信箱：1 個 commit 通過" "合成的合併節點不算 PR 的 commit" main

fresh update-ok
g switch -q -c pr
c 'docs: 第一顆'
g switch -q main
c 'chore: main 往前走'
g switch -q pr
g merge -q --no-ff main -m "Merge branch 'main' into pr"
c 'docs: 第二顆'
merge_ref
expect pass "提交訊息與作者信箱：2 個 commit 通過" "PR 中途按了 Update branch，全部合格" main

fresh update-bad
g switch -q -c pr
c '不合格的第一顆'
g switch -q main
c 'chore: main 往前走'
g switch -q pr
g merge -q --no-ff main -m "Merge branch 'main' into pr"
c 'docs: 合格的最新一顆'
merge_ref
expect fail "不合格的第一顆" "Update branch 之前有不合格的 commit" main

fresh side-bad
g switch -q -c pr
c 'docs: PR 的 commit'
g switch -q -c side
c '側枝上不合格的 commit'
g switch -q pr
g merge -q --no-ff side -m "Merge branch 'side' into pr"
merge_ref
expect fail "側枝上不合格的 commit" "合併進 PR 的側枝上有不合格的 commit" main

fresh no-base
g switch -q -c pr
c 'docs: PR 的 commit'
merge_ref
expect fail "讀不到" "基準參照不存在" origin/no-such-branch

fresh fix-no-lesson
g switch -q -c pr
c 'fix(x): 修了東西但沒有教訓行'
merge_ref
expect fail "fix 提交必須有一行" "fix 沒有 Lesson 行" main

fresh author-not-noreply
g switch -q -c pr
git -C "$repo" -c user.name=test -c user.email=someone@example.com -c commit.gpgsign=false commit -q --allow-empty -m 'docs: 用了個人信箱' >/dev/null || exit 1
merge_ref
expect fail "的 author 信箱不是 GitHub noreply" "作者信箱不是 noreply" main

fresh committer-not-noreply
g switch -q -c pr
GIT_COMMITTER_EMAIL=someone@example.com git -C "$repo" -c user.name=test -c user.email=1+test@users.noreply.github.com -c commit.gpgsign=false commit -q --allow-empty -m 'docs: 提交者用了個人信箱' >/dev/null || exit 1
merge_ref
expect fail "的 committer 信箱不是 GitHub noreply" "只有提交者信箱不是 noreply" main

fresh bot-noreply
g switch -q -c pr
git -C "$repo" -c 'user.name=github-actions[bot]' -c 'user.email=41898282+github-actions[bot]@users.noreply.github.com' -c commit.gpgsign=false commit -q --allow-empty -m 'chore: 機器人帳號提交' >/dev/null || exit 1
merge_ref
expect pass "提交訊息與作者信箱：1 個 commit 通過" "機器人帳號的 noreply（帳號帶 [bot]）" main

fresh empty
expect fail "沒有任何非合併的 commit" "基準就是 HEAD，範圍裡一顆 commit 都沒有" HEAD

((fail)) && exit 1
echo "check-commit-msgs 測試：$n 個情況通過"
