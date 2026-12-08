#!/usr/bin/env bash
# make bench-report：量典型負載下 sim.Step 的耗時與配置、首次載入 JS 的 gzip 大小，
# 寫 games/memory-rush/perf/results/bench-<時間>-<commit>.json（schema "bench-1"）。
# make perf-report 由此填 README 指標表的「sim.Step 耗時」「每次配置數」「首次載入 JS gzip 大小」三列。
# 每一步自己檢查結束碼；成功時最後一行印「bench-report：完成」。
set -uo pipefail
cd "$(dirname "$0")/.." || exit 1
GO=${GO:-go}
PNPM=${PNPM:-corepack pnpm}
COUNT=${COUNT:-10}

commit=$(scripts/commit-id.sh) || exit 1
mkdir -p games/memory-rush/perf/results || exit 1
out="games/memory-rush/perf/results/bench-$(date +%Y-%m-%dT%H%M)-$commit.json"
raw=$(mktemp) || exit 1
trap 'rm -f "$raw"' EXIT

cmd="go test -run='^\$' -bench='^BenchmarkStep\$' -benchmem -count=$COUNT ./games/memory-rush/internal/sim/"
if ! $GO test -run='^$' -bench='^BenchmarkStep$' -benchmem -count="$COUNT" ./games/memory-rush/internal/sim/ >"$raw" 2>&1; then
  cat "$raw"; echo "benchmark 失敗"; exit 1
fi
mapfile -t ns < <(awk '$1 ~ /^BenchmarkStep/ { for (i = 1; i <= NF; i++) if ($i == "ns/op") print $(i-1) }' "$raw" | sort -n)
mapfile -t allocs < <(awk '$1 ~ /^BenchmarkStep/ { for (i = 1; i <= NF; i++) if ($i == "allocs/op") print $(i-1) }' "$raw" | sort -n)
((${#ns[@]} == COUNT)) || { cat "$raw"; echo "應有 $COUNT 次結果，只讀到 ${#ns[@]} 次"; exit 1; }
median=${ns[$((COUNT / 2))]}
cpu=$(awk -F': ' '/^cpu:/ { print $2; exit }' "$raw")

if ! $PNPM -C games/memory-rush/web build >/dev/null 2>&1; then echo "前端建置失敗"; exit 1; fi
bundle=$($PNPM -C games/memory-rush/web exec node ../../../scripts/check-bundle-size.mjs dist --json) || { echo "量首次載入大小失敗"; exit 1; }

# 憲法第 8 條：README 的數字只採用專案租用的雲端機器。機型由呼叫者給（PERF_INSTANCE_TYPE，例如 c7g.large）；
# 沒給就照樣寫檔，但 check-metrics-table.sh 會擋下這份結果檔進 repo。
[[ -n "${PERF_INSTANCE_TYPE:-}" ]] || echo "提醒：沒設 PERF_INSTANCE_TYPE，這份結果不能用於 README（憲法第 8 條）" >&2
jq -n --arg it "${PERF_INSTANCE_TYPE:-}" --arg commit "$commit" --arg cpu "$cpu" --argjson cores "$(nproc)" --arg os "$(uname -sr)" \
  --arg go "$($GO env GOVERSION)" --arg cmd "$cmd" --arg at "$(date -Iseconds)" \
  --argjson ns "$(printf '%s\n' "${ns[@]}" | jq -s 'map(tonumber)')" \
  --argjson median "$median" --argjson allocs "${allocs[-1]}" --argjson bundle "$bundle" '{
    schema: "bench-1",
    env: { instance_type: $it, cpu: $cpu, cores: $cores, os: $os, go: $go, commit: $commit, command: $cmd, at: $at },
    sim_step: { ns_per_op_median: ($median | floor), ns_per_op_runs: $ns, allocs_per_op_max: $allocs,
                load: "四席每 tick 各 25% 機率開火、一次 1–2 發（BenchmarkStep）" },
    web: $bundle
  }' >"$out" || { echo "寫入 $out 失敗"; exit 1; }

echo "結果：$out"
jq -r '"sim.Step 中位數 \(.sim_step.ns_per_op_median) ns、最多配置 \(.sim_step.allocs_per_op_max) 次；首次載入 JS gzip \(.web.initial_js_gzip_bytes) B"' "$out"
echo "bench-report：完成"
