#!/usr/bin/env bash
# 補 depguard 抓不到的 sim 純度規則（docs/static-analysis.md §2.2、憲法第 2 條）：
# 非測試檔不得出現浮點型別、go 敘述、select、map（不允許 map 就不可能走訪 map）。
# 走訪 games/*/internal/sim（GAME=<id> 縮小）；沒有 sim 的遊戲略過。
# platform/fairness 被每一款的 sim import（隨機只來自它），純度要一樣：不論 GAME 都一起走訪（docs/acceptance/p-fairness.md FA6）。
set -uo pipefail
cd "$(dirname "$0")/.." || exit 1
source scripts/lib/games.sh
ids_out=$(list_games) || exit 1
mapfile -t ids <<<"$ids_out"
files=()
for id in "${ids[@]}"; do
  [[ -d "games/$id/internal/sim" ]] || continue
  while IFS= read -r f; do files+=("$f"); done < <(find "games/$id/internal/sim" -name '*.go' ! -name '*_test.go' | sort)
done
if [[ -d platform/fairness ]]; then
  while IFS= read -r f; do files+=("$f"); done < <(find platform/fairness -name '*.go' ! -name '*_test.go' | sort)
fi
((${#files[@]})) || { echo "找不到任何 games/*/internal/sim 的原始碼" >&2; exit 1; }
bad=0
check() {
  local desc=$1 pattern=$2 hits
  # 去掉行尾註解與字串後再比對，避免註解裡的字誤判。
  hits=$(grep -nE "$pattern" "${files[@]}" | grep -vE ':[0-9]+:\s*//' || true)
  if [[ -n "$hits" ]]; then echo "sim 純度違規：$desc"; echo "$hits"; bad=1; fi
}
check "浮點型別" '\bfloat(32|64)\b'
check "go 敘述" '(^|[;{]|\s)go\s+(func\b|[A-Za-z_][A-Za-z0-9_.]*\()'
check "select" '(^|\s)select\s*\{'
check "map 型別（禁止 map，也就不會走訪 map）" '\bmap\['
((bad)) && exit 1
echo "sim 純度：${#files[@]} 個檔案通過"
