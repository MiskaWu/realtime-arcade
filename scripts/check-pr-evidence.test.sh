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
report() { PATH="$tmp/$1:$PATH" VERIFY_LOG_DIR="$tmp/logs" "$dir/verify-report.sh" L0; } # 失敗層的完整輸出寫進暫存目錄，不寫進真的 repo
pr_body() { # 交接文件 05 規定的六個段落，「## 證據」段落放 $1
  printf '## 做了什麼\n\n改了一些東西。\n\n## 驗收條件\n\n- [x] [A1 必要檢查全綠](docs/acceptance/A1.md)：通過\n\n## 證據\n\n%s\n\n## 本次裁決\n\n無\n\n## 請協調線處理\n\n無\n\n## 已知限制\n\n無\n' "$1"
}
expect() { # $1 = pass|fail，$2 = 情況說明，$3 = PR 本文，$4 = fail 時輸出必須包含的字串
  n=$((n + 1))
  local out rc
  out=$(CHECK_ROOT="$tmp/root" PR_BODY="$3" "$dir/check-pr-evidence.sh" 2>&1)
  rc=$?
  if [[ $1 == pass ]] && ((rc != 0)); then echo "失敗：$2 應該通過，卻被擋下：$out"; fail=1; fi
  if [[ $1 == fail ]] && ((rc == 0)); then echo "失敗：$2 應該被擋下，卻通過：$out"; fail=1; fi
  # 擋下的案例要是因為這則訊息：只看結束碼的話，資料缺了別的段也會擋，碰不到要測的那條規則（審查 M2）
  if [[ $1 == fail ]] && ((rc != 0)) && [[ $out != *"$4"* ]]; then echo "失敗：$2 被擋下了，但原因不是「$4」：$out"; fail=1; fi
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
expect fail "表格放在別的段落，證據段落是空的" "$(printf '## 做了什麼\n\n%s\n\n## 證據\n\n之後補\n' "$ok")" "「## 證據」裡沒有"
expect fail "「## 證據」只出現在程式碼區塊裡，表格在它後面" "$(printf '## 做了什麼\n\n```text\n## 證據\n```\n\n%s\n' "$ok")" "缺少「## 證據」段"
expect fail "沒有證據段落" "$(printf '## 做了什麼\n\n改了一些東西。\n')" "缺少「## 證據」段"

# 六段齊全，驗收條件與本次裁決要連到存在的檔（憲法第 7 條與自主決策）
mkdir -p "$tmp/root/docs/decisions" && touch "$tmp/root/docs/decisions/2026-12-08-G0-01.md" || exit 1
body6() { # $1 驗收條件 $2 本次裁決 $3 證據段落（省略時用全部通過的報表）
  printf '## 做了什麼\n\n改了東西\n\n## 驗收條件\n\n%s\n\n## 證據\n\n%s\n\n## 本次裁決\n\n%s\n\n## 請協調線處理\n\n無\n\n## 已知限制\n\n無\n' "$1" "${3-$ok}" "$2"
}
acc='- [x] [A1 必要檢查全綠](docs/acceptance/A1.md)：全部成立'
expect pass "本次裁決連到存在的紀錄" "$(body6 "$acc" '- [D-2026-12-08-G0-01](docs/decisions/2026-12-08-G0-01.md)')"
expect fail "驗收條件只剩範本註解" "$(body6 '<!-- 連到 docs/acceptance/ -->' 無)" "「## 驗收條件」要連到"
expect fail "驗收條件沒連到 docs/acceptance/" "$(body6 '- 都做完了' 無)" "「## 驗收條件」要連到"
expect fail "驗收條件連到不存在的檔" "$(body6 '- [x](docs/acceptance/nope.md)' 無)" "docs/acceptance/nope.md 不存在"
expect fail "本次裁決留空" "$(body6 "$acc" '')" "「## 本次裁決」段是空的"
expect fail "本次裁決連到不存在的紀錄" "$(body6 "$acc" '- [x](docs/decisions/2026-12-08-G0-99.md)')" "docs/decisions/2026-12-08-G0-99.md 不存在"
expect fail "缺「已知限制」段" "$(body6 "$acc" 無 | sed '/^## 已知限制/,$d')" "缺少「## 已知限制」段"
expect fail "「已知限制」只出現在程式碼區塊裡" "$(body6 "$acc" 無 | sed '/^## 已知限制/,$d'; printf '```text\n## 已知限制\n無\n```\n')" "缺少「## 已知限制」段"
# 六段都在、只有證據不合格：只有「證據段要有表」那條擋得下（審查 M2）
expect fail "六段齊全，證據段只有文字沒有表" "$(body6 "$acc" 無 '本機跑過了，全綠。')" "「## 證據」裡沒有"
expect fail "其他五段齊全，「## 證據」只出現在程式碼區塊裡、表格緊跟在後" "$(b=$(body6 "$acc" 無) && printf '%s' "${b/$'\n## 證據\n'/$'\n```text\n## 證據\n```\n'}")" "缺少「## 證據」段"

((fail)) && exit 1
echo "check-pr-evidence 測試：$n 個情況通過"
