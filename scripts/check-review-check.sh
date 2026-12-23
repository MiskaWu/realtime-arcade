#!/usr/bin/env bash
# 憲法第 10 條：review-passed 只能由審查 workflow（.github/workflows/review.yml，pull_request_target）產生。
# main 規則集的必要檢查只比對名稱與來源 App，分不出是哪個 workflow 產生的，所以要擋下其他 workflow 偽造同名檢查的途徑：
#   1. review.yml 以外的 workflow 不得出現 review-passed 字樣（job id、name、或交給 API 的參數）。
#   2. review.yml 以外的 workflow 不得要求 checks: write、statuses: write、write-all（可用 API 建立任意名稱的檢查）。
#   3. job 層級的 name 不得用運算式組名稱（${{ … }} 能拼出 review-passed 而不出現字面）。
#   4. review.yml 只能由 pull_request_target 觸發（PR 若加上 pull_request，跑的就是 PR 自己那份）。
#   5. 另外呼叫 check-workflow-triggers.sh（在 main 情境執行的觸發、正式環境身分要掛 prod）：見檔尾。
# 判斷看 YAML 解析後的值，不看原始文字：`"review-p\x61ssed"` 這類跳脫、任何縮排、錨點都先由解析器還原，
# 再比對（lessons L-022）。原始文字的字面比對留著當第二層。解析器是釘版的 yq（tools/yq，docs/references.md §4），
# 一律用這支腳本所在 repo 的那份：審查 workflow 掃的是 PR 的檔，PR 改不到基準分支的解析器。
# 兩處執行：CI 的憲法閘門（gate）掃自己的檔案樹；審查 workflow 的 review-passed 以基準分支的這支腳本掃 PR 的檔案（pr-head/，只讀不執行），
# 後者是真正的防線，因為 PR 可以改掉自己樹裡的這支腳本。這仍是靜態掃描，不是技術隔離：限制登記在 docs/references.md §5。
# 用法：check-review-check.sh [repo 根目錄]（預設本 repo；CHECK_ROOT 亦可）。
set -uo pipefail
here="$(cd "$(dirname "$0")" && pwd)"
root=${1:-${CHECK_ROOT:-$here/..}}
cd "$root" || exit 1
shopt -s nullglob nocaseglob # 副檔名不分大小寫：.YML、.Yaml 也要掃
bad=0
# shellcheck source=scripts/lib/yq-json.sh
source "$here/lib/yq-json.sh" || exit 1 # yq_json：解析成 JSON，stderr 不混進輸出（lessons L-024）
strip() { sed -E 's/(^|[[:space:]])#.*$//' "$1"; } # 去掉註解再做字面比對，註解裡提到不算
report() { echo "$1"; sed 's/^/  /' <<<"$2"; bad=1; }
n=0
for f in .github/workflows/*.yml .github/workflows/*.yaml; do
  n=$((n + 1))
  if ! yq_json "$f"; then report "$f 無法解析成單一份 YAML 文件：" "$json_err"; continue; fi
  if [[ $(basename "$f") == review.yml ]]; then
    trig=$(jq -r '.on | if type == "string" then . elif type == "array" then .[] elif type == "object" then keys[] else "（沒寫）" end' <<<"$json" | sort -u)
    if [[ $trig != pull_request_target ]]; then
      echo "$f 的觸發條件只能是 pull_request_target（目前：$(tr '\n' ' ' <<<"$trig")）"; bad=1
    fi
    continue
  fi
  # 1. 解析後的 JSON 文字裡，所有鍵與值都已解碼；重複的鍵 jq 只留一個，所以比對文字而不是 jq 的結果
  if hits=$(grep -oiE '.{0,40}review-passed.{0,40}' <<<"$json"); then report "$f 出現 review-passed（只有 review.yml 能產生這個檢查）：" "$hits"; fi
  if hits=$(grep -niE 'review-passed' <<<"$(strip "$f")"); then report "$f 的原始文字出現 review-passed：" "$hits"; fi
  # 2. 權限：解析後的值比對；原始文字再比一次
  if hits=$(grep -oE '"(checks|statuses)":"write"|"write-all"' <<<"$json"); then report "$f 要求可建立檢查結果的權限：" "$hits"; fi
  if hits=$(grep -nE '(checks|statuses)[[:space:]]*:[[:space:]]*write|write-all' <<<"$(strip "$f")"); then report "$f 的原始文字要求可建立檢查結果的權限：" "$hits"; fi
  # 3. job 名稱：不管縮排幾格、用哪種寫法，解析後是運算式就擋
  if hits=$(jq -r '(.jobs // {}) | to_entries[] | select((.value.name? // "") | tostring | contains("${{")) | "\(.key): \(.value.name)"' <<<"$json") && [[ -n $hits ]]; then
    report "$f 的 job 名稱用了運算式：" "$hits"
  fi
done
# 順便以同一份（基準分支的）腳本檢查觸發與雲端身分（#114 P-19）：審查 workflow 在 review-passed 呼叫這支掃 PR 的檔，
# 接在這裡 PR 就改不掉那道檢查，也不必改 workflow。結果各自印出，任一支紅就紅。
"$here/check-workflow-triggers.sh" "$PWD" || bad=1
((bad)) && exit 1
echo "review-passed：$n 個 workflow 檔，只有 review.yml 能產生，且它只由 pull_request_target 觸發"
