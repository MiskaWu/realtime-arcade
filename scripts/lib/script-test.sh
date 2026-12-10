# scripts/*.test.sh 共用的輔助函式。用法：在測試開頭 source "$(dirname "$0")/lib/script-test.sh" || exit 1
# 不放在 scripts/ 底下一層，免得被 run-script-tests.sh 當成一支測試。
#
# 封閉性（lessons L-020）：git hook 會匯出 GIT_DIR 等變數，優先於 git -C；不清掉，暫存 repo 的操作會做到真的 repo 上。
# 使用者與系統的 git 設定（預設分支名、簽章、hooksPath）也不能影響結果。暫存 repo 建立前後各確認一次位置。
#
# 提供：here（scripts/ 的絕對路徑）、work（暫存目錄，結束時刪掉）、
#   expect <0|1> <名稱> <指令…>：0 = 要通過，1 = 要失敗；
#   expect_out <0|1> <名稱> <輸出必須包含的字串> <指令…>：同上，另外比對輸出（擋下的原因要對）；
#   newrepo <名稱>：在 work 底下建一個有一顆空 commit 的 repo，印出路徑；
#   commit_all <目錄> [訊息]；finish <測試名>：有失敗就結束碼 1，否則印出案數。
set -uo pipefail
while read -r v; do unset "$v"; done < <(git rev-parse --local-env-vars)
export GIT_CONFIG_GLOBAL=/dev/null GIT_CONFIG_NOSYSTEM=1
here=$(cd "$(dirname "$0")" && pwd) || exit 1
work=$(mktemp -d) || exit 1
trap 'rm -rf "$work"' EXIT
# 工作目錄移到暫存目錄，而且它不能落在任何 repo 裡：建暫存 repo 失敗、路徑變數變成空字串時，`git -C ""`、`cd ""`
# 都會留在目前目錄。直接跑單支測試（不經 run-script-tests.sh 的誘餌）時，那就是工作中的 repo（lessons L-020 第二個症狀：
# 實作前先紅的那一輪，誤做一顆 commit、刪掉共用的 origin/main）。移過來之後，那些指令只會因為不是 repo 而失敗。
cd "$work" || exit 1
if git rev-parse --git-dir >/dev/null 2>&1; then
  echo "停止：暫存目錄 $work 落在某個 repo 裡，以免改到那個 repo" >&2
  exit 1
fi
fail=0 n=0

expect() {
  local want=$1 name=$2
  shift 2
  n=$((n + 1))
  local out code
  out=$("$@" 2>&1)
  code=$?
  if { [[ $want == 0 && $code == 0 ]] || [[ $want == 1 && $code != 0 ]]; }; then
    echo "通過  $name"
  else
    echo "失敗  $name（預期$([[ $want == 0 ]] && echo 通過 || echo 擋下)，結束碼 $code）"
    sed 's/^/      /' <<<"$out" | tail -n 15
    fail=1
  fi
}

expect_out() {
  local want=$1 name=$2 msg=$3
  shift 3
  n=$((n + 1))
  local out code
  out=$("$@" 2>&1)
  code=$?
  if { [[ $want == 0 && $code == 0 ]] || [[ $want == 1 && $code != 0 ]]; } && [[ $out == *"$msg"* ]]; then
    echo "通過  $name"
  else
    echo "失敗  $name（預期$([[ $want == 0 ]] && echo 通過 || echo 擋下)且輸出含「$msg」，結束碼 $code）"
    sed 's/^/      /' <<<"$out" | tail -n 15
    fail=1
  fi
}

tgit() { git -c user.name=t -c user.email=1+t@users.noreply.github.com -c commit.gpgsign=false "$@"; }

newrepo() {
  local d=$work/$1
  rm -rf "$d" && mkdir -p "$d" || exit 1
  if git -C "$d" rev-parse --git-dir >/dev/null 2>&1; then
    echo "停止：$d 已經落在某個 repo 裡（GIT_DIR 沒清掉，或暫存目錄在 repo 底下），以免改到別的 repo" >&2
    exit 1
  fi
  git -C "$d" init -q -b main || exit 1
  [[ $(cd "$(git -C "$d" rev-parse --absolute-git-dir)" && pwd -P) == "$(cd "$d" && pwd -P)/.git" ]] ||
    { echo "停止：暫存 repo 沒有建在 $d，以免改到別的 repo" >&2; exit 1; }
  tgit -C "$d" commit -q --allow-empty -m init || exit 1
  echo "$d"
}

commit_all() { git -C "$1" add -A && tgit -C "$1" commit -q -m "${2:-x}"; }

finish() {
  if ((fail)); then
    echo "$1 測試：有失敗（共 $n 案）"
    exit 1
  fi
  echo "$1 測試：$n 個情況通過"
}
