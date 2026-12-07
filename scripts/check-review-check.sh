#!/usr/bin/env bash
# 憲法第 10 條：review-passed 只能由審查 workflow（.github/workflows/review.yml，pull_request_target）產生。
# main 規則集的必要檢查只比對名稱與來源 App，分不出是哪個 workflow 產生的，所以要擋下其他 workflow 偽造同名檢查的途徑：
#   1. review.yml 以外的 workflow 不得出現 review-passed 字樣（job id、name、或交給 API 的參數）。
#   2. review.yml 以外的 workflow 不得要求 checks: write、statuses: write、write-all（可用 API 建立任意名稱的檢查）。
#   3. job 層級的 name 不得用運算式組名稱（${{ … }} 能拼出 review-passed 而不出現字面）。
#   4. review.yml 只能由 pull_request_target 觸發（PR 若加上 pull_request，跑的就是 PR 自己那份）。
# 兩處執行：l0-static 掃自己的檔案樹；審查 workflow 的 review-passed 以基準分支的這支腳本掃 PR 的檔案（pr-head/，只讀不執行），
# 後者是真正的防線，因為 PR 可以改掉自己樹裡的這支腳本。這仍是靜態掃描，不是技術隔離：限制登記在 docs/references.md §5。
# 用法：check-review-check.sh [repo 根目錄]（預設本 repo；CHECK_ROOT 亦可）。
set -uo pipefail
root=${1:-${CHECK_ROOT:-$(cd "$(dirname "$0")/.." && pwd)}}
cd "$root" || exit 1
shopt -s nullglob
bad=0
strip() { sed -E 's/(^|[[:space:]])#.*$//' "$1"; } # 去掉註解再判斷，註解裡提到不算
n=0
for f in .github/workflows/*.yml .github/workflows/*.yaml; do
  n=$((n + 1))
  body=$(strip "$f")
  if [[ $(basename "$f") == review.yml ]]; then
    trig=$(awk '/^on:/{on=1; sub(/^on:[[:space:]]*/, ""); if ($0 != "") print "inline:" $0; next} on && /^[^[:space:]]/{on=0} on && /^  [A-Za-z_]+:/{k=$1; sub(/:.*/, "", k); print k}' <<<"$body" | sort -u)
    if [[ $trig != pull_request_target ]]; then
      echo "$f 的觸發條件只能是 pull_request_target（目前：$(tr '\n' ' ' <<<"$trig")）"; bad=1
    fi
    continue
  fi
  if hits=$(grep -niE 'review-passed' <<<"$body"); then
    echo "$f 出現 review-passed（只有 review.yml 能產生這個檢查）："; sed 's/^/  /' <<<"$hits"; bad=1
  fi
  if hits=$(grep -nE '(checks|statuses)[[:space:]]*:[[:space:]]*write|write-all' <<<"$body"); then
    echo "$f 要求可建立檢查結果的權限："; sed 's/^/  /' <<<"$hits"; bad=1
  fi
  if hits=$(awk '/^jobs:/{on=1; next} on && /^    name:.*\$\{\{/{print NR": "$0}' <<<"$body"); [[ -n $hits ]]; then
    echo "$f 的 job 名稱用了運算式："; sed 's/^/  /' <<<"$hits"; bad=1
  fi
done
((bad)) && exit 1
echo "review-passed：$n 個 workflow 檔，只有 review.yml 能產生，且它只由 pull_request_target 觸發"
