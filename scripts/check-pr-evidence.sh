#!/usr/bin/env bash
# 憲法第 7 條與自主決策：PR 說明的欄位要齊，且不能只剩範本。讀環境變數 PR_BODY；欄位定義在 .github/pull_request_template.md。
# - 六段都要在：做了什麼、驗收條件、證據、本次裁決、請協調線處理、已知限制。
# - 驗收條件：至少一個連到 docs/acceptance/ 底下存在的檔。
# - 證據：含 scripts/verify-report.sh 產生的表（表頭「| 層 |」）。
# - 本次裁決：寫「無」，或連到 docs/decisions/ 底下存在的紀錄。
# HTML 註解（範本裡的說明）先去掉再判斷，只留註解等於空白。CHECK_ROOT 可指定 repo 根目錄（測試用）。
set -uo pipefail
root=${CHECK_ROOT:-$(cd "$(dirname "$0")/.." && pwd)}
body=$(perl -0pe 's/<!--.*?-->//gs' <<<"${PR_BODY:-}")
bad=0

# 段落到下一個二級標題為止；程式碼區塊裡的 `## ` 是貼上的輸出，不是標題（lessons L-019）。
heads() { awk '/^```/ {fence = !fence; next} !fence && /^## /' <<<"$body"; }
section() { awk -v h="## $1" '/^```/ {fence = !fence} !fence && $0 == h {on = 1; next} !fence && /^## / {on = 0} on' <<<"$body" | sed '/^[[:space:]]*$/d'; }
links_to() { grep -oE "\(($1/[^)[:space:]]+\.md)\)" <<<"$2" | tr -d '()' | sort -u; }

for h in 做了什麼 驗收條件 證據 本次裁決 請協調線處理 已知限制; do
  grep -qx "## $h" <<<"$(heads)" || { echo "PR 說明缺少「## $h」段（照 .github/pull_request_template.md）"; bad=1; }
  [[ -z "$(section "$h")" ]] && grep -qx "## $h" <<<"$(heads)" && { echo "「## $h」段是空的；沒有內容就寫「無」"; bad=1; }
done

accept=$(section 驗收條件)
mapfile -t acc < <(links_to docs/acceptance "$accept")
if ((${#acc[@]} == 0)); then
  echo "「## 驗收條件」要連到 docs/acceptance/ 的項目（開工前先訂驗收條件）"; bad=1
fi
for f in "${acc[@]}"; do [[ -f "$root/$f" ]] || { echo "驗收條件連到的 $f 不存在"; bad=1; }; done

grep -q '^| 層 |' <<<"$(section 證據)" || { echo "「## 證據」裡沒有 scripts/verify-report.sh 產生的表（憲法第 7 條）"; bad=1; }

decisions=$(section 本次裁決)
mapfile -t dec < <(links_to docs/decisions "$decisions")
if ((${#dec[@]} == 0)) && [[ "$(xargs <<<"$decisions")" != 無 ]]; then
  echo "「## 本次裁決」寫「無」，或連到 docs/decisions/ 的紀錄"; bad=1
fi
for f in "${dec[@]}"; do [[ -f "$root/$f" ]] || { echo "本次裁決連到的 $f 不存在"; bad=1; }; done

((bad)) && exit 1
echo "PR 說明：六段齊全；驗收條件 ${#acc[@]} 項、裁決 ${#dec[@]} 筆都連到存在的檔；證據表已附"
