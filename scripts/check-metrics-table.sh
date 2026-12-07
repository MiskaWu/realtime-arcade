#!/usr/bin/env bash
# 憲法第 8 條：README 搶記憶體章節的指標表（<!-- metrics:memory-rush:begin/end --> 之間）「實測」欄只能是 TBD，或出現在 games/memory-rush/perf/results/*.json 裡的數字（由 make perf-report 產生）。
# 用法：check-metrics-table.sh [README 路徑]
set -uo pipefail
cd "$(dirname "$0")/.." || exit 1
readme=${1:-README.md}
table=$(awk '/^<!-- metrics:memory-rush:end -->$/{exit} on && /^\|/{print} /^<!-- metrics:memory-rush:begin -->$/{on=1}' "$readme")
[[ -n "$table" ]] || { echo "$readme 找不到指標表" >&2; exit 1; }
results=$(cat games/memory-rush/perf/results/*.json 2>/dev/null || true)
bad=0
while IFS='|' read -r _ name _target measured env _; do
  name=$(xargs <<<"$name"); measured=$(xargs <<<"$measured"); env=$(xargs <<<"$env")
  [[ "$measured" == "TBD" ]] && continue
  num=$(grep -oE '[0-9]+(\.[0-9]+)?' <<<"$measured" | head -n1)
  if [[ -z "$num" || -z "$results" ]] || ! grep -qF "$num" <<<"$results"; then
    echo "指標「$name」的實測值 $measured 不在 games/memory-rush/perf/results 的結果檔裡"; bad=1
  fi
  if [[ -z "$env" || "$env" == "TBD" ]]; then echo "指標「$name」有數字但沒寫量測環境"; bad=1; fi
done < <(tail -n +3 <<<"$table")
((bad)) && exit 1
echo "README 指標表：$(tail -n +3 <<<"$table" | wc -l) 列，數字都有結果檔與環境"
