#!/usr/bin/env bash
# 憲法第 7 條：PR 本文的「證據」段落不得為空，且要含 verify-report 的表格。讀環境變數 PR_BODY。
set -uo pipefail
body=${PR_BODY:-}
# 證據段落到下一個二級標題為止；程式碼區塊裡的 `## ` 是貼上的輸出，不是標題（lessons L-019）。
section=$(awk '/^```/{fence=!fence} !fence && /^## 證據/{on=1; next} !fence && /^## /{on=0} on' <<<"$body")
if ! grep -q '^| 層 |' <<<"$section"; then
  echo "PR 本文缺少「## 證據」段落或其中沒有 scripts/verify-report.sh 產生的表格（憲法第 7 條）"
  exit 1
fi
echo "PR 證據欄已填"
