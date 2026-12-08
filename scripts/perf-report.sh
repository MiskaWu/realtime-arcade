#!/usr/bin/env bash
# make perf-report：用最新一份 L5 結果檔（games/<id>/perf/results/<時間>-<commit>.json，schema 1）與
# 最新一份 benchmark 結果檔（games/<id>/perf/results/bench-*.json，schema "bench-1"）更新 README 指標表的「實測」與「環境」欄。
# 只填結果檔裡有的指標，其他列不動（維持 TBD 或原值）；寫進表格的數字照結果檔原樣，
# check-metrics-table.sh 才對得回來源（憲法第 8 條）。
# 用法：perf-report.sh [L5 結果檔] [benchmark 結果檔]；README 路徑可用 MR_README 覆寫（測試用）。
set -uo pipefail
cd "$(dirname "$0")/.." || exit 1
source scripts/lib/games.sh
G=$(one_game) || exit 1
readme=${MR_README:-README.md}
l5=${1:-$(ls -1 games/$G/perf/results/[0-9]*.json 2>/dev/null | sort | tail -n1)}
bench=${2:-$(ls -1 games/$G/perf/results/bench-*.json 2>/dev/null | sort | tail -n1)}
[[ -n "$l5" || -n "$bench" ]] || { echo "找不到結果檔（先跑 make verify-l5 或 make bench-report）" >&2; exit 1; }

parts=()
if [[ -n "$l5" ]]; then
  [[ -f "$l5" && "$(jq -r '.schema' "$l5")" == 1 ]] || { echo "$l5 不是 schema 1 的 L5 結果檔" >&2; exit 1; }
  # 取「最多房且全部達標」的那一階；沒有任何達標的階就不寫數字。
  r=$(jq -r '
    def num: if . == null or . < 0 then "" else tostring end;
    (.env | "\(.instance_type // "未記雲端機型")，\(.cpu)，\(.cores) 核，\(.os)，\(.go)，commit \(.commit)") as $env
    | .max_rooms_ok as $max
    # 只有因 tick p99 超標而停，才算量到上限；時間到或其他原因停下時，房數與連線數只是下限。
    | (if .stop_reason == "tick_p99" then ""
       elif .stop_reason == "duration" then "以上（壓測時間到，未碰到上限）"
       else "以上（下一階因 \(.stop_reason) 停止）" end) as $bound
    | ([.steps[] | select(.session_errors == 0 and .rooms_active == $max and $max > 0)] | last) as $s
    # 靠登入重試才合格的階要看得出來（lessons L-015）：列出到這一階為止的登入重試次數。
    # 以「合格那一階的目標房數」為界：實際房數可以只到目標的 80%，拿 max_rooms_ok 比會漏掉合格那一階自己。
    | (if $s == null then 0 else [.steps[] | select(.target_rooms <= $s.target_rooms) | (.login_retries // 0)] | add // 0 end) as $retries
    | if $s == null then empty else
        ["單機同時房間數（tick p99 < 10 ms）", ($max | num), "房\($bound)；至此登入重試 \($retries) 次"],
        ["單機同時 WebSocket 連線數", (.max_connections_ok | num), "條\($bound)"],
        ["tick 抖動 p99", ($s.tick_lateness_p99_ms | num), "ms"],
        ["每用戶端下行頻寬", ($s.downstream_bytes_per_client_per_sec | num), "B/s"],
        ["每房記憶體", (.mem_per_room_bytes | num), "B（RSS 差 ÷ 房數差）"],
        ["落庫延遲 p99", ($s.persist_p99_ms | num), "ms"]
        | select(.[1] != "") | [.[0], "\(.[1]) \(.[2])", $env] | @tsv
      end' "$l5") || { echo "解析 $l5 失敗" >&2; exit 1; }
  if [[ -n "$r" ]]; then parts+=("$r"); else echo "$l5 沒有任何達標的階，壓測那幾列不變"; fi
fi
if [[ -n "$bench" ]]; then
  [[ -f "$bench" && "$(jq -r '.schema' "$bench")" == "bench-1" ]] || { echo "$bench 不是 schema bench-1 的結果檔" >&2; exit 1; }
  r=$(jq -r '
    (.env | "\(.instance_type // "未記雲端機型")，\(.cpu)，\(.cores) 核，\(.os)，\(.go)，commit \(.commit)") as $env
    | ["`sim.Step` 耗時（典型負載）", "\(.sim_step.ns_per_op_median) ns（\(.sim_step.ns_per_op_runs | length) 次的中位數）", $env],
      ["`sim.Step` 每次配置數", "\(.sim_step.allocs_per_op_max) 次", $env],
      ["首次載入 JS gzip 大小", "\(.web.initial_js_gzip_bytes) B", "\(.env.instance_type // "未記雲端機型")，gzip -9，index.html 直接載入與 modulepreload 的分塊；commit \(.env.commit)"]
    | @tsv' "$bench") || { echo "解析 $bench 失敗" >&2; exit 1; }
  parts+=("$r")
fi
((${#parts[@]} > 0)) || exit 0
rows=$(printf '%s\n' "${parts[@]}")
tmp=$(mktemp) || exit 1
trap 'rm -f "$tmp"' EXIT
# awk 的單字元 FS 是字面比對，不會被當成正規式的「或」（lessons L-002）。
awk -F'|' -v rows="$rows" -v g="$G" '
  BEGIN { n = split(rows, lines, "\n"); for (i = 1; i <= n; i++) { split(lines[i], f, "\t"); m[f[1]] = f[2]; e[f[1]] = f[3] } }
  $0 == "<!-- metrics:" g ":begin -->" { on = 1 }
  $0 == "<!-- metrics:" g ":end -->" { on = 0 }
  on && /^\| / {
    name = $2; gsub(/^ +| +$/, "", name)
    if (name in m) { print "| " name " |" $3 "| " m[name] " | " e[name] " |"; done[name] = 1; next }
  }
  { print }
  END { for (k in m) if (!(k in done)) { print "README 指標表找不到列：" k > "/dev/stderr"; bad = 1 } exit bad }
' "$readme" >"$tmp" || exit 1
cp "$tmp" "$readme" || exit 1
echo "已用 ${l5:-（無 L5 結果）}、${bench:-（無 benchmark 結果）} 更新 $readme 的指標表（$(wc -l <<<"$rows") 列）"
