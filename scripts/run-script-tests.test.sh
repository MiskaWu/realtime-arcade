#!/usr/bin/env bash
# run-script-tests.sh 自己的測試（lessons L-020）。
# 要釘住的性質：測試不論沿用 GIT_DIR、還是忘了 -C 直接寫所在目錄的 repo，執行器都要抓到，
# 改到的不論是分支、HEAD、reflog、設定檔還是工作樹；一支失敗不能遮住其他支的結果；目錄裡沒有測試時要失敗；
# 在 git hook 的環境裡跑時，執行器自己建誘餌、提交誘餌的操作也不能落到 GIT_DIR 指向的 repo；使用者的全域 git 設定不影響結果。
# 執行器把失敗吞掉時，這支經由執行器跑的結果也會一起被吞掉，所以 make test-scripts 會先在執行器外直接跑這支。
# 每個情況把執行器複製到暫存目錄的 scripts/ 底下、旁邊只放那個情況的假測試再跑，
# 所以執行器再怎麼壞，也跑不到真的 scripts/*.test.sh（包括這支），不會遞迴。
# 用法：run-script-tests.test.sh
set -uo pipefail
# git hook 會匯出 GIT_DIR 等變數，優先於 git -C；不清掉，暫存 repo 的操作會做到真的 repo 上（lessons L-020）。
while read -r v; do unset "$v"; done < <(git rev-parse --local-env-vars)
export GIT_CONFIG_GLOBAL=/dev/null GIT_CONFIG_NOSYSTEM=1
runner="$(cd "$(dirname "$0")" && pwd)/run-script-tests.sh"
tmp=$(mktemp -d) || exit 1
trap 'rm -rf "$tmp"' EXIT
if git -C "$tmp" rev-parse --git-dir >/dev/null 2>&1; then
  echo "失敗：暫存目錄 $tmp 落在某個 repo 底下，執行器走偏時會寫進那個 repo，停止"; exit 1
fi
fail=0 n=0

mk() { # $1 = 情況，$2 = 檔名，$3 = 腳本內容；放在 $tmp/<情況>/scripts/ 底下
  mkdir -p "$tmp/$1/scripts" || exit 1
  printf '#!/usr/bin/env bash\n%s\n' "$3" >"$tmp/$1/scripts/$2" || exit 1
  chmod +x "$tmp/$1/scripts/$2" || exit 1
}
expect() { # $1 = pass|fail，$2 = 情況，$3 = 情況說明，其餘 = 輸出必須包含的字串
  n=$((n + 1))
  local want=$1 case=$2 what=$3 out rc s
  shift 3
  mkdir -p "$tmp/$case/scripts" && cp "$runner" "$tmp/$case/scripts/" || exit 1
  out=$(cd "$tmp/$case" && ./scripts/run-script-tests.sh 2>&1) # 執行器忘了切到誘餌時，寫到的也只是暫存目錄
  rc=$?
  if [[ $want == pass ]] && ((rc != 0)); then echo "失敗：$what 應該通過，卻失敗：$out"; fail=1; return; fi
  if [[ $want == fail ]] && ((rc == 0)); then echo "失敗：$what 應該失敗，卻通過：$out"; fail=1; return; fi
  for s in "$@"; do
    [[ $out == *"$s"* ]] || { echo "失敗：$what 的輸出沒有「$s」：$out"; fail=1; }
  done
}

unset_line='while read -r v; do unset "$v"; done < <(git rev-parse --local-env-vars)'

mk clean ok.test.sh 'echo 乾淨的測試'
expect pass clean "只有乾淨的測試" "1 支通過"

mk cwd a-cwd.test.sh "$unset_line"$'\n''git update-ref refs/heads/leak HEAD'
mk cwd b-after.test.sh 'echo 後面那支有跑到'
expect fail cwd "清了變數但忘了 -C，直接寫所在目錄的 repo" "a-cwd.test.sh 不封閉" "後面那支有跑到"

# L-020 原本的形狀：沒清變數，用 git -C 操作自己的暫存 repo。git 讓 GIT_DIR 優先於 -C，
# 所以只有執行器把 GIT_DIR 指向誘餌時，這支才會寫進誘餌、被抓到；執行器沒設 GIT_DIR 時它會照常通過。
mk gitdir a-gitdir.test.sh 'own="$(cd "$(dirname "$0")/.." && pwd)/own-repo"
mkdir -p "$own" && git -C "$own" init -q &&
  git -C "$own" -c user.name=t -c user.email=t -c commit.gpgsign=false commit -q --allow-empty -m 外洩'
expect fail gitdir "沒清變數，用 -C 寫自己的暫存 repo（GIT_DIR 優先，寫進了 GIT_DIR 指向的 repo）" "a-gitdir.test.sh 不封閉"

mk config a-config.test.sh "$unset_line"$'\n''git config --local leak.flag 1'
expect fail config "只改了所在 repo 的設定檔" "a-config.test.sh 不封閉"

mk worktree a-file.test.sh 'echo 外洩 >leak.txt'
expect fail worktree "在所在目錄留下檔案" "a-file.test.sh 不封閉"

# 下面兩種外洩各只改到一項：同值的 update-ref 只多一筆 reflog，切成分離 HEAD 只動 HEAD 與 reflog。
mk reflog a-reflog.test.sh 'git update-ref -m 外洩 refs/heads/main HEAD'
expect fail reflog "只多寫一筆 reflog（分支指向不變）" "a-reflog.test.sh 不封閉"

mk detach a-detach.test.sh 'git checkout -q --detach'
expect fail detach "只把 HEAD 切成分離" "a-detach.test.sh 不封閉"

mk exitcode a-exit.test.sh 'exit 3'
mk exitcode b-after.test.sh 'echo 後面那支有跑到'
expect fail exitcode "一支失敗，後面照跑" "a-exit.test.sh（結束碼 3）" "後面那支有跑到" "2 支中 1 支失敗"

expect fail empty "目錄裡沒有任何測試" "沒有找到任何 *.test.sh"

# 使用者的全域 git 設定不能影響結果：全域設定把 hook 目錄指到一支一定失敗的 pre-commit，
# 執行器提交誘餌時不能用到它（執行器沒蓋掉 GIT_CONFIG_GLOBAL 時，建誘餌就會失敗）。
n=$((n + 1))
mk globalcfg ok.test.sh 'echo 乾淨的測試'
cp "$runner" "$tmp/globalcfg/scripts/" || exit 1
mkdir -p "$tmp/user-hooks" && printf '#!/bin/sh\nexit 1\n' >"$tmp/user-hooks/pre-commit" &&
  chmod +x "$tmp/user-hooks/pre-commit" && printf '[core]\n\thooksPath = %s\n' "$tmp/user-hooks" >"$tmp/user-gitconfig" || exit 1
if ! out=$(cd "$tmp/globalcfg" && GIT_CONFIG_GLOBAL="$tmp/user-gitconfig" ./scripts/run-script-tests.sh 2>&1); then
  echo "失敗：使用者的全域 git 設定影響了執行器（全域設定指向一定失敗的 hook）：$out"; fail=1
fi

# 在 git hook 裡跑的是執行器本身（pre-push 跑 verify-l0），它自己也會 git init、git commit 誘餌。
# 執行器沒先清掉 hook 匯出的 GIT_DIR 時，這些操作會落到 GIT_DIR 指向的 repo，也就是真的 repo（lessons L-020）。
# 這裡用一個哨兵 repo 扮演真的 repo：工作目錄、GIT_DIR、GIT_WORK_TREE 都指向它，跑完它必須不變。
n=$((n + 1))
mk hook ok.test.sh 'echo 乾淨的測試'
cp "$runner" "$tmp/hook/scripts/" || exit 1
sentinel="$tmp/hook-sentinel"
{ git init -q -b main "$sentinel" &&
  git -C "$sentinel" -c user.name=t -c user.email=t -c commit.gpgsign=false commit -q --allow-empty -m 哨兵; } || exit 1
snapshot() {
  git -C "$1" for-each-ref --format='%(refname) %(objectname)'
  git -C "$1" symbolic-ref -q HEAD || echo "HEAD 分離"
  git -C "$1" reflog --all --format='%H %gs'
}
before=$(snapshot "$sentinel")
out=$(cd "$sentinel" && GIT_DIR="$sentinel/.git" GIT_WORK_TREE="$sentinel" "$tmp/hook/scripts/run-script-tests.sh" 2>&1)
rc=$?
if [[ $(snapshot "$sentinel") != "$before" ]]; then
  echo "失敗：在 git hook 的環境裡跑，執行器自己改到了 GIT_DIR 指向的 repo：$out"; fail=1
elif ((rc != 0)); then
  echo "失敗：在 git hook 的環境裡跑乾淨的測試應該通過，卻失敗：$out"; fail=1
fi

# 外層的 GAME（Makefile 會 export；AGENTS.md 預設就是 GAME=memory-rush）不能滲進任何一支測試（lessons L-033）：
# 清 GAME 集中在執行器做，各支測試不必每個呼叫點自己 env -u GAME。
mk game a-game.test.sh '[[ -z ${GAME+x} ]] || { echo "外層 GAME 滲進測試：$GAME"; exit 1; }'
GAME=memory-rush expect pass game "外層設了 GAME，測試裡看不到它"
# 突變：拿掉執行器清 GAME 的那一行，同一支測試就會失敗（證明上面的斷言咬得到）。
n=$((n + 1))
mk gamemut a-game.test.sh '[[ -z ${GAME+x} ]] || { echo "外層 GAME 滲進測試：$GAME"; exit 1; }'
grep -v '^unset GAME' "$runner" >"$tmp/gamemut/scripts/run-script-tests.sh" && chmod +x "$tmp/gamemut/scripts/run-script-tests.sh" || exit 1
cmp -s "$runner" "$tmp/gamemut/scripts/run-script-tests.sh" && { echo "失敗：突變前提：執行器裡沒有 unset GAME 那一行"; fail=1; }
if out=$(cd "$tmp/gamemut" && GAME=memory-rush ./scripts/run-script-tests.sh 2>&1); then
  echo "失敗：突變：拿掉 unset GAME 後，外層 GAME 滲進測試卻沒被抓到：$out"; fail=1
fi

# 命令列給的變數（make … GAME=slots）經 MAKEFLAGS 傳進測試裡的 make，只清 GAME 擋不住（#258，L-033 的另一條路）：
# 用命令列寫法經 make 跑執行器，測試裡的 make 看不到 GAME。make 的設定檔放在誘餌外面（放進誘餌會被當成改到所在目錄）
printf 'show:\n\t@echo "GAME=[$(GAME)]"\n' >"$tmp/inner.mk" || exit 1
printf 't:\n\t@./scripts/run-script-tests.sh\n' >"$tmp/outer.mk" || exit 1
probe='got=$(make -s --no-print-directory -f "$INNER_MK" show) || exit 1
[[ $got == "GAME=[]" ]] || { echo "命令列的 GAME 經 MAKEFLAGS 滲進測試裡的 make：$got"; exit 1; }'
via_make() { # $1 = 情況：用命令列寫法 make t GAME=slots 跑那個情況的執行器
  (cd "$tmp/$1" && INNER_MK=$tmp/inner.mk make -s --no-print-directory -f "$tmp/outer.mk" t GAME=slots 2>&1)
}
n=$((n + 1))
mk makeflags a-make.test.sh "$probe"
cp "$runner" "$tmp/makeflags/scripts/" || exit 1
out=$(via_make makeflags) || { echo "失敗：命令列寫法 make … GAME=slots 跑腳本測試，測試裡的 make 看到了 GAME：$out"; fail=1; }
# 突變：拿掉執行器清 MAKEFLAGS 的那一行，同一支測試就會失敗
n=$((n + 1))
mk makeflagsmut a-make.test.sh "$probe"
grep -v '^unset MAKEFLAGS' "$runner" >"$tmp/makeflagsmut/scripts/run-script-tests.sh" && chmod +x "$tmp/makeflagsmut/scripts/run-script-tests.sh" || exit 1
cmp -s "$runner" "$tmp/makeflagsmut/scripts/run-script-tests.sh" && { echo "失敗：突變前提：執行器裡沒有 unset MAKEFLAGS 那一行"; fail=1; }
if out=$(via_make makeflagsmut); then
  echo "失敗：突變：拿掉 unset MAKEFLAGS 後，命令列的 GAME 滲進測試裡的 make 卻沒被抓到：$out"; fail=1
fi

((fail)) && exit 1
echo "run-script-tests 測試：$n 個情況通過"
