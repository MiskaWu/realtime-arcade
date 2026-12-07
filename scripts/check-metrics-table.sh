#!/usr/bin/env bash
# 憲法第 8 條：README 內每個 <!-- metrics:<遊戲id>:begin/end --> 區塊的指標表，「實測」欄只能是 TBD，
# 或出現在 games/<id>/perf/results/*.json 裡的數字（由 make perf-report 產生）。沒有標記區塊的遊戲略過。
# 用法：check-metrics-table.sh [README 路徑]
set -uo pipefail
cd "$(dirname "$0")/.." || exit 1
source scripts/lib/games.sh
readme=${1:-README.md}
ids_out=$(list_games) || exit 1
mapfile -t ids <<<"$ids_out"
bad=0 total=0 seen=0
for id in "${ids[@]}"; do
  grep -qxF "<!-- metrics:$id:begin -->" "$readme" || continue
  seen=$((seen + 1))
  table=$(awk -v id="$id" '$0 == "<!-- metrics:" id ":end -->"{exit} on && /^\|/{print} $0 == "<!-- metrics:" id ":begin -->"{on=1}' "$readme")
  [[ -n "$table" ]] || { echo "$readme 的 $id 區塊找不到指標表" >&2; bad=1; continue; }
  results=$(cat "games/$id/perf/results/"*.json 2>/dev/null || true)
  while IFS='|' read -r _ name _target measured env _; do
    name=$(xargs <<<"$name"); measured=$(xargs <<<"$measured"); env=$(xargs <<<"$env")
    total=$((total + 1))
    [[ "$measured" == "TBD" ]] && continue
    num=$(grep -oE '[0-9]+(\.[0-9]+)?' <<<"$measured" | head -n1)
    if [[ -z "$num" || -z "$results" ]] || ! grep -qF "$num" <<<"$results"; then
      echo "$id 指標「$name」的實測值 $measured 不在 games/$id/perf/results 的結果檔裡"; bad=1
    fi
    if [[ -z "$env" || "$env" == "TBD" ]]; then echo "$id 指標「$name」有數字但沒寫量測環境"; bad=1; fi
  done < <(tail -n +3 <<<"$table")
done
((seen)) || { echo "$readme 找不到任何指標表" >&2; exit 1; }
((bad)) && exit 1
echo "README 指標表：$seen 款、$total 列，數字都有結果檔與環境"
