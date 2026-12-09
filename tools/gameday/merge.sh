#!/usr/bin/env bash
# 演練的合併段：把 execute.sh 的每款結果合成一份 result.json（格式見 README.md），印每款的判定與例子，最後一行是總判定。
# 本機由 run.sh 呼叫；雲端由 cloud/drill.sh 在 CI 呼叫（臨時機器上沒有 jq）。
# 用法：merge.sh <包目錄> <執行輸出目錄>；環境：TARGET（local／cloud，預設 local）、COMMAND（記進結果的指令）
# 機型與區域只從 <執行輸出目錄>/host.env 讀：那兩行由雲端機器自己查（cloud/server.sh），本機沒有，
#   所以本機的 result.json 的 env.instance_type 一定是空的，README 的指標表不收（scripts/check-metrics-table.sh）。
# 輸出 <執行輸出目錄>/result.json。結束碼：通過 0、沒過 1、合併本身失敗 2。
set -uo pipefail
bundle=${1:?包目錄} run=${2:?執行輸出目錄}
for f in "$bundle/games.txt" "$bundle/scenario.env" "$run/host.env" "$run/times.env" "$run/exits.txt"; do
  [[ -f $f ]] || { echo "缺 $f"; exit 2; }
done
INSTANCE_TYPE='' REGION='' ENDED_AT=''
# shellcheck source=/dev/null
{ source "$bundle/scenario.env" && source "$run/host.env" && source "$run/times.env"; } || exit 2
TARGET=${TARGET:-local}
[[ $TARGET == local || $TARGET == cloud ]] || { echo "TARGET 只能是 local 或 cloud：$TARGET"; exit 2; }
[[ $TARGET == cloud || -z $INSTANCE_TYPE ]] || { echo "本機的結果不該有機型（host.env 寫了 $INSTANCE_TYPE）"; exit 2; }

results=() n=0
while read -r g rc sd; do
  [[ -n $g ]] || continue
  n=$((n + 1))
  f=$run/$g-result.json
  if [[ -s $f ]] && jq -e . "$f" >/dev/null 2>&1; then
    r=$(jq -c --argjson rc "$rc" --argjson sd "$sd" '. + {driver_exit: $rc, server_exit: $sd}' "$f") || exit 2
  else
    r=$(jq -nc --arg g "$g" --argjson rc "$rc" --argjson sd "$sd" \
      '{game: $g, ok: false, driver_exit: $rc, server_exit: $sd, verdict: "\($g)：沒有結果檔（驅動結束碼 \($rc)），見 \($g)-bot.log"}') || exit 2
  fi
  results+=("$r")
done <"$run/exits.txt"
expected=$(grep -c . "$bundle/games.txt")
((n == expected)) || { echo "exits.txt 只有 $n 款，包裡有 $expected 款：執行段沒跑完"; exit 2; }

printf '%s\n' "${results[@]}" | jq -s \
  --arg target "$TARGET" --arg it "$INSTANCE_TYPE" --arg region "$REGION" \
  --arg name "$SCENARIO_NAME" --arg path "$SCENARIO_PATH" --arg sha "$SCENARIO_SHA256" --arg commit "$COMMIT" --arg go "$GO" \
  --arg os "$OS" --arg arch "$ARCH" --arg cpu "$CPU" --argjson cores "${CORES:-0}" \
  --arg started "$STARTED_AT" --arg ended "$ENDED_AT" --arg cmd "${COMMAND:-make gameday TARGET=$TARGET SCENARIO=$SCENARIO_PATH}" '
  def sum(k): map(.[k] // 0) | add;
  {
    schema: 1, kind: "gameday", target: $target,
    scenario: {name: $name, path: $path, sha256: $sha},
    env: {instance_type: $it, region: $region, target: $target, os: $os, arch: $arch, cpu: $cpu, cores: $cores, go: $go,
          commit: $commit, command: $cmd, started_at: $started, ended_at: $ended},
    games: (map({(.game): .}) | add),
    totals: {rows: sum("rows"), mismatched_rows: sum("mismatched_rows"), diff_points: sum("diff_points"),
             duplicate_settlements: sum("duplicate_settlements"), missing_on_server: sum("missing_on_server"),
             missing_on_bot: sum("missing_on_bot"), unverified_rows: sum("unverified_rows")},
    ok: all(.[]; .ok == true and .driver_exit == 0 and .server_exit == 0)
  }' >"$run/result.json" || { echo "合併結果失敗"; exit 2; }

jq -r '.games[] |
  "  \(.verdict)" +
  (if .bots then "\n    bot \(.bots)、局 \(.rounds)、押 \(.wagered) 回 \(.returned)（RTP \(.rtp)）、重連 \(.reconnects)、補帳 \(.gap_rebases)、回覆 p50 \(.ack_ms.p50) p99 \(.ack_ms.p99) 毫秒" +
    "\n    惡意輸入 送 \(.malicious.sent)：拒 \(.malicious.rejected)、關線 \(.malicious.closed)、沒回 \(.malicious.unanswered)、被接受 \(.malicious.accepted)" else "" end) +
  (if .server_exit != 0 then "\n    伺服器關機結束碼 \(.server_exit)" else "" end) +
  ([.examples[]? | "\n    例：\(.bot) \(.key) \(.what)（bot \(.bot_value)，伺服器 \(.server_value)）"] | .[:5] | join(""))' "$run/result.json" ||
  exit 2
read -r ok rows diff dups < <(jq -r '[.ok, .totals.rows, .totals.diff_points, .totals.duplicate_settlements] | @tsv' "$run/result.json")
if [[ $ok == true ]]; then
  echo "gameday：對帳通過（$n 款遊戲 $rows 列，差額 $diff、重複結算 $dups）結果檔 $run/result.json"
  exit 0
fi
echo "gameday：對帳沒過（差額 $diff、重複結算 $dups），見 $run/result.json"
exit 1
