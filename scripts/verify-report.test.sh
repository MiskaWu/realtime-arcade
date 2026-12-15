#!/usr/bin/env bash
# verify-report.sh 的回歸測試（驗收 z-verify-report-full）：失敗的層存完整輸出、報告列出從完整輸出摘出的失敗行。
# make 換成假的（照抄準備好的輸出、回指定的結束碼），秒過。完整輸出一律寫進暫存目錄（VERIFY_LOG_DIR），不寫進真的 repo；
# 測預設位置時，把腳本複製到暫存目錄底下的假 repo 跑。
source "$(dirname "$0")/lib/script-test.sh" || exit 1

vr="$here/verify-report.sh"

# fake <名稱> <結束碼>：假的 make 照抄 $work/<名稱>.txt 到標準輸出，回指定的結束碼
fake() {
  mkdir -p "$work/bin-$1" || exit 1
  printf '#!/usr/bin/env bash\ncat %q\nexit %s\n' "$work/$1.txt" "$2" >"$work/bin-$1/make" || exit 1
  chmod +x "$work/bin-$1/make" || exit 1
}
# run <名稱> [層]：用假的 make 跑報告，完整輸出寫進 $logs（每個情況各用一個目錄）
run() { PATH="$work/bin-$1:$PATH" VERIFY_LOG_DIR=$logs "$vr" "${2:-L3}"; }
nfiles() { find "$logs" -type f 2>/dev/null | wc -l | tr -d ' '; }

printf 'ok\tgithub.com/x/a\t0.1s\n' >"$work/ok.txt"
fake ok 0

# go：100 行。失敗細節在第 5～7 行，最後 30 行裡只有 ok 與最後的 FAIL（偶發紅時 go test 的樣子）
{
  printf '第一行\n'
  for i in 2 3 4; do printf 'ok\tgithub.com/x/p%s\t0.1s\n' "$i"; done
  printf -- '--- FAIL: TestEarly (0.00s)\n    early_test.go:12: 早早就紅了\nFAIL\tgithub.com/x/early\t0.10s\n'
  for i in $(seq 8 99); do printf 'ok\tgithub.com/x/p%s\t0.1s\n' "$i"; done
  printf 'FAIL\n'
} >"$work/go.txt"
fake go 2

# mixed：各種工具的失敗列放在最前面，後面 40 行雜訊，都不在最後 30 行裡
{
  printf '  1) [chromium] › specs/a.spec.ts:3:1 › 開房\n'
  printf ' FAIL  src/state/a.test.ts > 名稱\n'
  printf '失敗  某個案例\n'
  printf 'make: *** [Makefile:333: verify-l3] Error 1\n'
  printf 'panic: boom\n'
  printf '  ✘  3 [webkit] › specs/b.spec.ts:9:1 › 換人 (2.1s)\n'
  for i in $(seq 1 40); do printf '雜訊 %s\n' "$i"; done
} >"$work/mixed.txt"
fake mixed 1

for i in $(seq 1 60); do printf -- '--- FAIL: TestF%s (0.00s)\n' "$i"; done >"$work/many.txt"
fake many 1

printf '出事了，但不是認得的格式\n' >"$work/none.txt"
fake none 1

logs=$work/logs-ok
expect_out 0 "通過的層：全部通過" "### 驗證結果：全部通過" run ok L0
expect 0 "通過的層不存檔" test "$(nfiles)" = 0

logs=$work/logs-go
expect_out 1 "失敗的層存完整輸出：報告寫出檔名與行數" "（100 行）" run go
whole() { # 存下來的檔恰好一個、100 行、第一行和最後一行都在
  local f
  [[ $(nfiles) == 1 ]] || { echo "存了 $(nfiles) 個檔"; return 1; }
  f=$(find "$logs" -type f)
  [[ $(wc -l <"$f" | tr -d ' ') == 100 && $(head -1 "$f") == 第一行 && $(tail -1 "$f") == FAIL ]] || { echo "檔的內容不完整：$f"; return 1; }
  [[ $(basename "$f") == L3-*.log ]] || { echo "檔名沒帶層：$f"; return 1; }
}
expect 0 "失敗的層存完整輸出：一行不少" whole

logs=$work/logs-early
expect_out 1 "失敗行在最後 30 行之外也列出（Go 的 --- FAIL，帶行號）" "5:--- FAIL: TestEarly" run go
expect_out 1 "失敗行在最後 30 行之外也列出（測試檔的錯誤行）" "6:    early_test.go:12: 早早就紅了" run go
expect_out 1 "失敗行在最後 30 行之外也列出（FAIL 套件）" "7:FAIL	github.com/x/early" run go
expect 0 "同一顆重跑不蓋掉（跑三次，三個檔）" test "$(nfiles)" = 3

logs=$work/logs-mixed
mixed() {
  local o s
  o=$(run mixed)
  for s in "1:  1) [chromium]" "2: FAIL  src/state/a.test.ts" "3:失敗  某個案例" "4:make: *** [Makefile:333" "5:panic: boom" "6:  ✘  3 [webkit]"; do
    [[ $o == *"$s"* ]] || { echo "少了「$s」"; echo "$o"; return 1; }
  done
}
expect 0 "失敗行：Playwright、vitest、腳本測試、make、panic 都認得" mixed

logs=$work/logs-many
many() {
  local o
  o=$(run many)
  [[ $(grep -c -E '^[0-9]+:--- FAIL' <<<"$o") == 40 ]] || { echo "列了 $(grep -c -E '^[0-9]+:--- FAIL' <<<"$o") 行"; return 1; }
  [[ $o == *"共 60 行，只列前 40 行"* ]] || { echo "沒寫出總數"; return 1; }
}
expect 0 "失敗行最多 40 行，多的寫出總數" many

logs=$work/logs-none
expect_out 1 "沒有認得的失敗行時寫明" "沒找到認得的失敗行" run none

format() { # 原本的格式照舊
  local o
  o=$(run go)
  [[ $(head -1 <<<"$o") == "### 驗證結果：1 項失敗" ]] || { echo "第一行不對：$(head -1 <<<"$o")"; return 1; }
  grep -q '^| 層 | 指令 | 結果 | 結束碼 | 耗時 |$' <<<"$o" || { echo "沒有證據表"; return 1; }
  grep -q '^| L3 | `make verify-l3` | 失敗 | 2 | ' <<<"$o" || { echo "證據表的列不對"; return 1; }
  [[ $o == *"最後 30 行"* ]] || { echo "沒有最後 30 行"; return 1; }
  [[ $(tail -1 <<<"$o") == commit：* ]] || { echo "最後一行不是 commit"; return 1; }
}
logs=$work/logs-format
expect 0 "原本的格式照舊：標題、證據表、最後 30 行、commit" format

: >"$work/afile"
logs=$work/afile/logs # 上一層是檔案，建不了目錄
expect_out 1 "存不成時寫明" "完整輸出沒存成" run go
expect_out 1 "存不成時照樣有最後 30 行" "最後 30 行" run go

# 預設位置：腳本複製到假 repo（不是 git repo，commit 記成「無」），不帶 VERIFY_LOG_DIR
mkdir -p "$work/repo/scripts" && cp "$vr" "$here/commit-id.sh" "$work/repo/scripts/" || exit 1
default_run() { env -u VERIFY_LOG_DIR PATH="$work/bin-go:$PATH" "$work/repo/scripts/verify-report.sh" L3; }
expect_out 1 "預設存在 repo 根目錄的 verify-logs/，報告寫相對路徑" '完整輸出：`verify-logs/L3-' default_run
expect 0 "預設位置真的有檔" test -n "$(find "$work/repo/verify-logs" -name 'L3-*.log' -type f 2>/dev/null)"

finish verify-report
