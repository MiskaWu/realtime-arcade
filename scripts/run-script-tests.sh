#!/usr/bin/env bash
# 跑全部腳本測試（scripts/*.test.sh，新增的測試檔自動納入）。用法：run-script-tests.sh
# 每支測試都在一個誘餌 repo 裡跑：工作目錄是誘餌，GIT_DIR、GIT_WORK_TREE 也指向誘餌，模擬 git hook 裡的環境
# （lefthook 的 pre-push 會跑 verify-l0）。測試不論沿用 GIT_DIR、還是忘了 -C 直接寫目前目錄的 repo，
# 寫到的都是誘餌；跑完誘餌的分支、HEAD、reflog、設定檔與工作樹必須不變（lessons L-020）。一支失敗不中斷，全部跑完才判定。
# 範圍：只看得到誘餌；測試用絕對路徑寫回 repo 根目錄，這裡看不到。
# 執行器自己的測試是 scripts/run-script-tests.test.sh。執行器把失敗吞掉時，經由它跑的結果也會被吞，
# 所以 make test-scripts 先在執行器外直接跑那支，再跑這支。
set -uo pipefail
shopt -s nullglob
while read -r v; do unset "$v"; done < <(git rev-parse --local-env-vars)
export GIT_CONFIG_GLOBAL=/dev/null GIT_CONFIG_NOSYSTEM=1 # 使用者與系統的 git 設定不能影響結果
unset GAME # Makefile 會 export GAME；外層的 GAME 不能滲進任何一支測試（lessons L-033），要測 GAME 的案例自己明確帶
unset MAKEFLAGS MAKELEVEL MFLAGS # 命令列寫法（make … GAME=slots）的變數經 MAKEFLAGS 傳進測試裡的 make，只清 GAME 擋不住（#258）
root=$(cd "$(dirname "$0")/.." && pwd) || exit 1
work=$(mktemp -d) || exit 1
trap 'rm -rf "$work"' EXIT

state() { # $1 = 誘餌 repo；分支、HEAD、reflog、設定檔、暫存區與工作樹任何一項變了都算改到
  git -C "$1" for-each-ref --format='%(refname) %(objectname)'
  git -C "$1" symbolic-ref -q HEAD || echo "HEAD 分離"
  git -C "$1" rev-parse HEAD
  git -C "$1" reflog --all --format='%H %gs'
  git -C "$1" config --local --list
  git -C "$1" status --porcelain --untracked-files=all
}

tests=("$root"/scripts/*.test.sh)
((${#tests[@]})) || { echo "失敗：$root/scripts 底下沒有找到任何 *.test.sh"; exit 1; }
failed=() i=0
for t in "${tests[@]}"; do
  i=$((i + 1))
  name=${t#"$root"/}
  decoy="$work/$i"
  { git init -q -b main "$decoy" &&
    git -C "$decoy" -c user.name=test -c user.email=test -c commit.gpgsign=false commit -q --allow-empty -m 'chore: 誘餌'; } ||
    { echo "失敗：建不了誘餌 repo $decoy"; exit 1; }
  before=$(state "$decoy")
  echo "== $name"
  (cd "$decoy" && GIT_DIR="$decoy/.git" GIT_WORK_TREE="$decoy" "$t")
  rc=$?
  if [[ $(state "$decoy") != "$before" ]]; then
    echo "失敗：$name 不封閉，改到了所在目錄或 GIT_DIR 指向的 repo（在 git hook 裡跑時，那就是真的 repo；lessons L-020）"
    failed+=("$name")
  elif ((rc != 0)); then
    echo "失敗：$name（結束碼 $rc）"
    failed+=("$name")
  fi
done
if ((${#failed[@]})); then
  echo "腳本測試：${#tests[@]} 支中 ${#failed[@]} 支失敗：${failed[*]}"
  exit 1
fi
echo "腳本測試：${#tests[@]} 支通過，都沒有動到所在目錄或 GIT_DIR 指向的 repo"
