#!/usr/bin/env bash
# make gameday：多款遊戲同時照劇本跑演練，結束時每個 bot 自己記的總帳和各伺服器的帳逐筆對帳。格式與欄位見 README.md。
#
# TARGET=local（目前唯一的目標）：劇本裡每款遊戲起一個測試模式的伺服器（埠號照 PORT_OFFSET 錯開），bot 從本機連。
# 搶記憶體連 make 起的 PostgreSQL（MR_DATABASE_URL）並和 match_players 逐列對；百家樂的帳在伺服器記憶體裡，
# 對帳靠協定的每一筆回報與它的 JSON 日誌（arcadeops 的統計介面合併後改讀它）。
# 輸出 bin/gameday/<時間>/：劇本、計畫檔、伺服器與 bot 的日誌、每款遊戲的結果、合併的 result.json。
# 本機的數字只用來對帳，不進 README 的指標表（憲法第 8 條；env.instance_type 是空的，check-metrics-table 會擋）。
#
# 每一步自己檢查結束碼。對帳通過時最後一行印「gameday：對帳通過（…）」並回 0；沒過印「gameday：對帳沒過（…）」並回 1。
set -uo pipefail
cd "$(dirname "$0")/../.." || exit 1
source scripts/lib/games.sh || exit 1
source scripts/lib/yq-json.sh || exit 1

TARGET=${TARGET:-local}
SCENARIO=${SCENARIO:-tools/gameday/scenarios/default.yaml}
[[ $TARGET == local ]] || { echo "TARGET=$TARGET：這個指令只跑本機；雲端演練走 gameday.yml workflow"; exit 2; }
[[ -f $SCENARIO ]] || { echo "找不到劇本 $SCENARIO"; exit 1; }
[[ -n ${MR_DATABASE_URL:-} ]] || { echo "沒有 MR_DATABASE_URL：請用 make gameday（會先起資料庫並遷移）"; exit 1; }

yq_json "$SCENARIO" || { echo "劇本 $SCENARIO 解析失敗：$json_err"; exit 1; }
scenario=$json
sha=$(shasum -a 256 "$SCENARIO") || exit 1
sha=${sha%% *}
games=()
while read -r g; do games+=("$g"); done < <(jq -r '.games | keys_unsorted[]' <<<"$scenario")
((${#games[@]})) || { echo "劇本沒有列任何遊戲"; exit 1; }
for g in "${games[@]}"; do
  [[ -d games/$g/internal/gameday ]] || { echo "$g 還沒有演練驅動（games/$g/internal/gameday）"; exit 1; }
done

stamp=$(date -u +%Y%m%dT%H%M%SZ) || exit 1
out=bin/gameday/$stamp
mkdir -p "$out" bin/gameday/bin || exit 1
cp "$SCENARIO" "$out/scenario.yaml" || exit 1
commit=$(scripts/commit-id.sh) || exit 1

# 建置、展開計畫檔、讓驅動先檢查一次參數：任何一款不行就不起伺服器。
for i in "${!games[@]}"; do
  g=${games[$i]}
  go build -o "bin/gameday/bin/$g-server" "./games/$g/cmd/server" || { echo "$g 伺服器建置失敗"; exit 1; }
  go build -o "bin/gameday/bin/$g-bot" "./games/$g/cmd/bot" || { echo "$g bot 建置失敗"; exit 1; }
  jq --arg game "$g" --arg sha "$sha" --argjson gi "$i" -f tools/gameday/plan.jq <<<"$scenario" >"$out/$g-plan.json" ||
    { echo "$g 的計畫檔展開失敗"; exit 1; }
  "bin/gameday/bin/$g-bot" gameday --check --plan "$out/$g-plan.json" 2>"$out/$g-check.log" ||
    { echo "$g 的計畫檔沒過驅動的檢查："; cat "$out/$g-check.log"; exit 1; }
done

servers=() bots=()
cleanup() {
  local p
  for p in "${bots[@]}" "${servers[@]}"; do kill -TERM "$p" 2>/dev/null; done
  for p in "${bots[@]}" "${servers[@]}"; do wait "$p" 2>/dev/null; done
}
trap cleanup EXIT

started=$(date -u +%Y-%m-%dT%H:%M:%SZ) || exit 1
addrs=()
for i in "${!games[@]}"; do
  g=${games[$i]}
  addr=127.0.0.1:$(port $((40080 + i * 1000))) admin=127.0.0.1:$(port $((40090 + i * 1000)))
  for a in "$addr" "$admin"; do
    if (exec 3<>"/dev/tcp/${a%:*}/${a##*:}") 2>/dev/null; then echo "$a 已被占用：換一個 PORT_OFFSET，或等上一輪的伺服器關完"; exit 1; fi
  done
  # 每 IP 的訪客登入上限、每來源的連線上限與百家樂同一來源的座位上限調高：所有 bot 都從本機連，是同一個來源（platform/sourcelimit）。關機等待調短（演練結束時手上的局都已打完），
  # 但要大於搶記憶體留給落庫排空的 10 秒：等於或小於時，等房間的期限一開始就過了，0 間房也回逾時、結束碼 1。
  MR_ADDR=$addr MR_ADMIN_ADDR=$admin MR_TEST_MODE=1 MR_GUEST_PER_MIN=100000 MR_MAX_ROOMS=1000 MR_SHUTDOWN_TIMEOUT_MS=30000 \
    MR_CONN_PER_SOURCE=16384 MR_CONN_PENDING=16384 MR_CONN_MAX_SOURCES=16384 MR_CONN_BLOCK_PENDING=16384 MR_CONN_BLOCK_SOURCES=16384 MR_SEATS_PER_SOURCE=100 \
    "bin/gameday/bin/$g-server" >"$out/$g-server.log" 2>&1 &
  servers+=($!)
  addrs+=("$addr")
done
for i in "${!games[@]}"; do
  g=${games[$i]} addr=${addrs[$i]} ready=0
  for _ in $(seq 1 50); do
    if (exec 3<>"/dev/tcp/${addr%:*}/${addr##*:}") 2>/dev/null; then ready=1; break; fi
    sleep 0.2
  done
  if ((!ready)) || ! kill -0 "${servers[$i]}" 2>/dev/null; then
    echo "$g 伺服器 10 秒內沒有起來："; tail -n 20 "$out/$g-server.log"; exit 1
  fi
done

echo "gameday：$(jq -r '.name' <<<"$scenario") 劇本，${#games[@]} 款遊戲同時跑（${games[*]}），結果在 $out"
for i in "${!games[@]}"; do
  g=${games[$i]}
  "bin/gameday/bin/$g-bot" gameday --plan "$out/$g-plan.json" --base "http://${addrs[$i]}" \
    --server-log "$out/$g-server.log" --out "$out/$g-result.json" >"$out/$g-bot.log" 2>&1 &
  bots+=($!)
done
codes=()
for i in "${!games[@]}"; do
  wait "${bots[$i]}"
  codes+=($?)
done
bots=()
ended=$(date -u +%Y-%m-%dT%H:%M:%SZ) || exit 1

# 先關伺服器，日誌寫完整；關機失敗也記進結果（未必是帳錯，但要看得到）。
shutdown=()
for i in "${!games[@]}"; do
  kill -TERM "${servers[$i]}" 2>/dev/null
  wait "${servers[$i]}"
  shutdown+=($?)
done
servers=()
trap - EXIT

# 合併：每款遊戲的結果檔；沒有結果檔（驅動中途失敗）就補一筆不通過的。
results=()
for i in "${!games[@]}"; do
  g=${games[$i]} f=$out/$g-result.json
  if [[ -s $f ]] && jq -e . "$f" >/dev/null 2>&1; then
    r=$(jq -c --argjson rc "${codes[$i]}" --argjson sd "${shutdown[$i]}" '. + {driver_exit: $rc, server_exit: $sd}' "$f") || exit 1
  else
    r=$(jq -nc --arg g "$g" --argjson rc "${codes[$i]}" --argjson sd "${shutdown[$i]}" --arg log "$out/$g-bot.log" \
      '{game: $g, ok: false, driver_exit: $rc, server_exit: $sd, verdict: "\($g)：沒有結果檔（驅動結束碼 \($rc)），見 \($log)"}') || exit 1
  fi
  results+=("$r")
done
os=$(uname -s) arch=$(uname -m) cores=$(getconf _NPROCESSORS_ONLN 2>/dev/null || echo 0)
if [[ $os == Darwin ]]; then cpu=$(sysctl -n machdep.cpu.brand_string 2>/dev/null); else cpu=$(awk -F': ' '/model name/{print $2; exit}' /proc/cpuinfo 2>/dev/null); fi
printf '%s\n' "${results[@]}" | jq -s \
  --arg target "$TARGET" --arg name "$(jq -r .name <<<"$scenario")" --arg path "$SCENARIO" --arg sha "$sha" \
  --arg commit "$commit" --arg os "$os" --arg arch "$arch" --arg cpu "${cpu:-unknown}" --argjson cores "${cores:-0}" \
  --arg go "$(go env GOVERSION)" --arg started "$started" --arg ended "$ended" --arg cmd "make gameday TARGET=$TARGET SCENARIO=$SCENARIO" '
  def sum(k): map(.[k] // 0) | add;
  {
    schema: 1, kind: "gameday", target: $target,
    scenario: {name: $name, path: $path, sha256: $sha},
    env: {instance_type: "", target: $target, os: $os, arch: $arch, cpu: $cpu, cores: $cores, go: $go, commit: $commit, command: $cmd,
          started_at: $started, ended_at: $ended},
    games: (map({(.game): .}) | add),
    totals: {rows: sum("rows"), mismatched_rows: sum("mismatched_rows"), diff_points: sum("diff_points"),
             duplicate_settlements: sum("duplicate_settlements"), missing_on_server: sum("missing_on_server"),
             missing_on_bot: sum("missing_on_bot"), unverified_rows: sum("unverified_rows"), unconserved_rows: sum("unconserved_rows"),
             snapshot_rebases: sum("snapshot_rebases"), lost_replies: sum("lost_replies"),
             malicious_accepted: map(.malicious.accepted // 0) | add, errors: map(.errors // {} | add // 0) | add,
             bad_exits: map(select((.driver_exit // 0) != 0 or (.server_exit // 0) != 0)) | length},
    ok: all(.[]; .ok == true and .driver_exit == 0 and .server_exit == 0)
  }' >"$out/result.json" || { echo "合併結果失敗"; exit 1; }

jq -r '.games[] |
  "  \(.verdict)" +
  (if .bots then "\n    bot \(.bots)、局 \(.rounds)、押 \(.wagered) 回 \(.returned)（RTP \(.rtp)）、重連 \(.reconnects)、補帳 \(.gap_rebases)" +
    (if has("snapshot_rebases") then "（定期快照對不上 \(.snapshot_rebases)／比了 \(.snapshot_checks) 則）" else "" end) +
    "、回覆 p50 \(.ack_ms.p50) p99 \(.ack_ms.p99) 毫秒" +
    "\n    惡意輸入 送 \(.malicious.sent)：拒 \(.malicious.rejected)、關線 \(.malicious.closed)、沒回 \(.malicious.unanswered)、被接受 \(.malicious.accepted)" else "" end) +
  (if .server_exit != 0 then "\n    伺服器關機結束碼 \(.server_exit)" else "" end) +
  ([.examples[]? | "\n    例：\(.bot) \(.key) \(.what)（bot \(.bot_value)，伺服器 \(.server_value)）"] | .[:5] | join(""))' "$out/result.json"
read -r ok rows diff dups < <(jq -r '[.ok, .totals.rows, .totals.diff_points, .totals.duplicate_settlements] | @tsv' "$out/result.json")
if [[ $ok == true ]]; then
  echo "gameday：對帳通過（${#games[@]} 款遊戲 $rows 列，差額 $diff、重複結算 $dups）結果檔 $out/result.json"
  exit 0
fi
problems=$(jq -r '.totals | [["對不上的列", .mismatched_rows], ["差額", .diff_points], ["重複結算", .duplicate_settlements],
  ["伺服器少記", .missing_on_server], ["bot 少記", .missing_on_bot], ["沒對到", .unverified_rows], ["不守恆", .unconserved_rows],
  ["快照對不上", .snapshot_rebases], ["回覆遺失", .lost_replies], ["被接受的惡意輸入", .malicious_accepted],
  ["錯誤（bot 與伺服器日誌）", .errors], ["結束碼不是 0 的款", .bad_exits]] | map("\(.[0]) \(.[1] // 0)") | join("、")' "$out/result.json") || problems="合併結果讀不到"
echo "gameday：對帳沒過（$problems），見 $out/result.json"
exit 1
