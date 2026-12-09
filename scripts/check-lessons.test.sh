#!/usr/bin/env bash
# check-lessons.sh 的回歸測試：教訓一條一檔（docs/lessons/<編號>.md，D-2026-12-09-Z-09）
# 由 make test-scripts（scripts/run-script-tests.sh）在誘餌 repo 裡執行；每支至少一組「一定過」與一組「一定不過」的資料，
# 證明檢查真的會擋（lessons L-014）。資料在暫存目錄現做，不放進 repo。用法：check-lessons.test.sh
source "$(dirname "$0")/lib/script-test.sh" || exit 1

d=""
setup() { # 在 work 底下建一個最小的 repo 根目錄：入口頁（範本在程式碼區塊裡）、兩條教訓、強制手段指到的檔
  d=$work/$1
  rm -rf "$d" && mkdir -p "$d/docs/lessons" "$d/scripts" || exit 1
  printf '%s\n' '# 教訓' '' '## 範本' '' '```markdown' '### L-000　<一句話描述這一類錯誤>' '```' '' '## 條目' '' '條目一條一檔放在 docs/lessons/。' \
    >"$d/docs/lessons.md" || exit 1
  : >"$d/scripts/check-x.sh" || exit 1
  entry L-001 L-001 已強制 '`scripts/check-x.sh`'
  entry L-002 L-002 僅慣例 '無'
}
entry() { # $1 檔名的編號 $2 標題的編號 $3 狀態 $4 強制手段
  printf '### %s　某一類錯誤\n\n- 強制手段：%s\n- 狀態：%s\n' "$2" "$4" "$3" >"$d/docs/lessons/$1.md" || exit 1
}
check() { env CHECK_ROOT="$d" "$here/check-lessons.sh"; }

setup ok
# 比對整句：只比「1 個「已強制」」的話，「31 個「已強制」」也含這幾個字，數錯也會過。
expect_out 0 "兩條教訓、範本只在入口頁的程式碼區塊裡：通過，數到 2 條、1 條已強制" "：2 條教訓的檔名與標題相符，入口頁沒有回流的條目；1 個「已強制」" check

setup name-mismatch
entry L-003 L-0030 僅慣例 '無'
expect_out 1 "檔名 L-003.md、標題 L-0030：擋下" "L-003" check

setup two-headings
printf '\n### L-005　同一個檔裡的第二條\n' >>"$d/docs/lessons/L-001.md" || exit 1
expect_out 1 "一個檔有兩條「### L-」：擋下" "L-001" check

setup reflow
printf '\n### L-006　寫回入口頁的條目\n' >>"$d/docs/lessons.md" || exit 1
expect_out 1 "入口頁的程式碼區塊以外出現「### L-<數字>」標題（條目回流）：擋下" "L-006" check

setup missing-means
entry L-001 L-001 已強制 '`scripts/no-such.sh`'
expect_out 1 "已強制卻指向不存在的檔：擋下" "scripts/no-such.sh" check

setup empty-dir
rm -f "$d"/docs/lessons/*.md || exit 1
expect_out 1 "教訓目錄是空的（路徑錯了也會這樣）：擋下，不當成 0 條通過" "docs/lessons/" check

finish check-lessons
