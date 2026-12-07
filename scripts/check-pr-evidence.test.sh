#!/usr/bin/env bash
# check-pr-evidence.sh 的回歸測試（lessons L-019）。
# 交接文件要求把 verify-report.sh 的輸出「原樣貼上」PR 本文的「## 證據」段落，
# 所以這裡用真的 verify-report.sh 產生報表（make 換成假的，秒過），照原樣貼進 PR 範本，再跑檢查。
# 用法：check-pr-evidence.test.sh
set -uo pipefail
# git hook 會匯出 GIT_DIR 等變數，優先於 git -C；不清掉，暫存 repo 的操作會做到真的 repo 上（lessons L-020）。
while read -r v; do unset "$v"; done < <(git rev-parse --local-env-vars)
export GIT_CONFIG_GLOBAL=/dev/null GIT_CONFIG_NOSYSTEM=1
dir="$(cd "$(dirname "$0")" && pwd)"
tmp=$(mktemp -d) || exit 1
trap 'rm -rf "$tmp"' EXIT
fail=0 n=0

fake_make() { # $1 = 目錄名，$2 = 結束碼；假的 make 會印一行看起來像二級標題的輸出
  mkdir -p "$tmp/$1" || exit 1
  printf '#!/usr/bin/env bash\necho "## 假 make 印出的二級標題"\nexit %s\n' "$2" >"$tmp/$1/make" || exit 1
  chmod +x "$tmp/$1/make" || exit 1
}
report() { PATH="$tmp/$1:$PATH" "$dir/verify-report.sh" L0; }
pr_body() { # 交接文件 05 規定的六個段落，「## 證據」段落放 $1
  printf '## 做了什麼\n\n改了一些東西。\n\n## 驗收條件\n\n- [x] [A1 必要檢查全綠](docs/acceptance/A1.md)：通過\n\n## 證據\n\n%s\n\n## 本次裁決\n\n無\n\n## 請協調線處理\n\n無\n\n## 已知限制\n\n無\n' "$1"
}
expect() { # $1 = pass|fail，$2 = 情況說明，$3 = PR 本文
  n=$((n + 1))
  local out rc
  out=$(CHECK_ROOT="$tmp/root" PR_BODY="$3" "$dir/check-pr-evidence.sh" 2>&1)
  rc=$?
  if [[ $1 == pass ]] && ((rc != 0)); then echo "失敗：$2 應該通過，卻被擋下：$out"; fail=1; fi
  if [[ $1 == fail ]] && ((rc == 0)); then echo "失敗：$2 應該被擋下，卻通過：$out"; fail=1; fi
}

mkdir -p "$tmp/root/docs/acceptance" && touch "$tmp/root/docs/acceptance/A1.md" || exit 1 # 驗收條件連到的檔要存在
fake_make ok 0
fake_make bad 1
ok=$(report ok)
bad=$(report bad)

expect pass "全部通過的報表原樣貼上" "$(pr_body "$ok")"
expect pass "有失敗層的報表原樣貼上（失敗輸出裡有二級標題）" "$(pr_body "$bad")"
expect pass "報表包在程式碼區塊裡貼上" "$(pr_body $'```text\n'"$ok"$'\n```')"
expect pass "證據段落的程式碼區塊裡先出現二級標題，表格在後" "$(pr_body $'```text\n## 終端機印出的二級標題\n```\n\n'"$ok")"
expect fail "表格放在別的段落，證據段落是空的" "$(printf '## 做了什麼\n\n%s\n\n## 證據\n\n之後補\n' "$ok")"
expect fail "「## 證據」只出現在程式碼區塊裡，表格在它後面" "$(printf '## 做了什麼\n\n```text\n## 證據\n```\n\n%s\n' "$ok")"
expect fail "沒有證據段落" "$(printf '## 做了什麼\n\n改了一些東西。\n')"

((fail)) && exit 1
echo "check-pr-evidence 測試：$n 個情況通過"
