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

# 教訓一條一檔（D-2026-12-09-Z-09）：每條是 docs/lessons/<編號>.md，檔內標題是「### <編號>　…」。
lessons() { # 在目前的分支上提交教訓檔；參數成對：<檔名的編號> <檔案內容> …
  mkdir -p "$repo/docs/lessons" || exit 1
  while (($#)); do
    printf '%s\n' "$2" >"$repo/docs/lessons/$1.md" || exit 1
    shift 2
  done
  g add docs/lessons
  g commit -q -m 'docs: 教訓'
}

fresh lesson-missing
g switch -q -c pr
lessons L-001 $'### L-001　存在的教訓'
c $'fix(x): 修了東西，教訓編號寫錯\n\nLesson: L-999 不存在的教訓'
merge_ref
expect fail "L-999" "Lesson 行指向沒有教訓檔的編號（#21 的 L-060 只查格式而漏掉）" main

fresh lesson-no-dir
g switch -q -c pr
c $'fix(x): 修了東西，repo 裡還沒有教訓目錄\n\nLesson: L-001 某條教訓'
merge_ref
expect fail "L-001" "HEAD 沒有 docs/lessons/ 時，Lesson 編號一律找不到" main

fresh lesson-text-only
g switch -q -c pr
lessons L-001 $'### L-001　存在的教訓\n- 相關：L-002'
c $'fix(x): 編號只在內文被提到\n\nLesson: L-002 只在內文出現'
merge_ref
expect fail "L-002" "編號只出現在別條的內文、自己沒有檔，不算存在" main

fresh lesson-prefix
g switch -q -c pr
lessons L-0010 $'### L-0010　四位數的編號'
c $'fix(x): 編號是別條的前綴\n\nLesson: L-001 前綴'
merge_ref
expect fail "L-001" "L-001 不能因為 L-0010.md 而算存在" main

fresh lesson-present
g switch -q -c pr
lessons L-001 $'### L-001　存在的教訓'
c $'fix(x): 修了東西\n\nLesson: L-001 存在的教訓'
merge_ref
expect pass "提交訊息與作者信箱：2 個 commit 通過" "Lesson 行指向有教訓檔、標題相符的編號" main

fresh lesson-in-base
g switch -q -c pr
g switch -q main
lessons L-001 $'### L-001　基準上就有的教訓'
g switch -q pr
c $'fix(x): 教訓在基準上\n\nLesson: L-001 基準上就有'
merge_ref
expect pass "提交訊息與作者信箱：1 個 commit 通過" "教訓寫在基準上、PR 只引用它（CI 看的是合併後的樹）" main

fresh lesson-multi-same-line
g switch -q -c pr
lessons L-001 $'### L-001　存在的教訓'
c $'fix(x): 同一行寫多個編號，後面那個不存在\n\nLesson: L-001、L-999'
merge_ref
expect fail "L-999" "同一行多個編號（main 上已有 Lesson: L-018、L-019、L-020 的寫法），每一個都要核對" main

fresh lesson-two-lines
g switch -q -c pr
lessons L-001 $'### L-001　存在的教訓'
c $'fix(x): 兩行 Lesson，第二行的編號不存在\n\nLesson: L-001 一\nLesson: L-999 二'
merge_ref
expect fail "L-999" "兩行 Lesson 時第二行也要核對" main

fresh lesson-heading-mid-line
g switch -q -c pr
lessons L-002 $'# 教訓\n內文寫到 ### L-002 不是標題'
c $'fix(x): 「### L-002」只出現在行中間\n\nLesson: L-002 行中間'
merge_ref
expect fail "L-002" "檔名對，但標題要在行首，行中間的「### L-002」不算" main

fresh lesson-template
g switch -q -c pr
lessons L-000 $'### L-000　<一句話描述這一類錯誤>'
c $'fix(x): 引用範本的編號\n\nLesson: L-000 範本'
merge_ref
expect fail "L-000" "L-000 是範本，就算有人建了 L-000.md 也不算真的教訓" main

fresh lesson-multi-ok
g switch -q -c pr
lessons L-001 $'### L-001　一' L-002 $'### L-002　二'
c $'fix(x): 多個編號都存在\n\nLesson: L-001、L-002'
merge_ref
expect pass "提交訊息與作者信箱：2 個 commit 通過" "同一行多個編號都存在" main

fresh lesson-heading-mismatch
g switch -q -c pr
lessons L-001 $'### L-0010　標題的編號和檔名不同'
c $'fix(x): 檔名對，標題的編號不對\n\nLesson: L-001 檔名對、標題不對'
merge_ref
expect fail "L-001" "檔名是 L-001.md、標題卻是 L-0010（以 L-001 開頭也不算），要擋" main

fresh lesson-old-location
g switch -q -c pr
mkdir -p "$repo/docs" || exit 1
printf '%s\n' '# 教訓' '' '### L-001　只寫在舊的單一檔' >"$repo/docs/lessons.md" || exit 1
g add docs
g commit -q -m 'docs: 教訓寫在舊位置'
c $'fix(x): 教訓只寫在舊的單一檔\n\nLesson: L-001 舊位置'
merge_ref
expect fail "L-001" "條目只寫在舊的 docs/lessons.md、沒有 docs/lessons/L-001.md，要擋" main

fresh lesson-none
g switch -q -c pr
c $'fix(x): 沒有新教訓\n\nLesson: none（打錯字，不成一類）'
merge_ref
expect pass "提交訊息與作者信箱：1 個 commit 通過" "Lesson: none 不查教訓清單" main

fresh empty
expect fail "沒有任何非合併的 commit" "基準就是 HEAD，範圍裡一顆 commit 都沒有" HEAD

((fail)) && exit 1
echo "check-commit-msgs 測試：$n 個情況通過"
