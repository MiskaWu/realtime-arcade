#!/usr/bin/env bash
# run-script-tests.sh 自己的測試（lessons L-020）。
# 要釘住的性質：測試不論沿用 GIT_DIR、還是忘了 -C 直接寫所在目錄的 repo，執行器都要抓到，
# 改到的不論是分支、設定檔還是工作樹；一支失敗不能遮住其他支的結果；目錄裡沒有測試時要失敗。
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

mk exitcode a-exit.test.sh 'exit 3'
mk exitcode b-after.test.sh 'echo 後面那支有跑到'
expect fail exitcode "一支失敗，後面照跑" "a-exit.test.sh（結束碼 3）" "後面那支有跑到" "2 支中 1 支失敗"

expect fail empty "目錄裡沒有任何測試" "沒有找到任何 *.test.sh"

((fail)) && exit 1
echo "run-script-tests 測試：$n 個情況通過"
