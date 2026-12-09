#!/usr/bin/env bash
# 演練的執行段：照 prepare.sh 做好的包，在這台機器上起各遊戲的伺服器、同時跑各遊戲的驅動、收結果。
# 本機由 run.sh 呼叫；雲端的臨時機器由 cloud/server.sh 呼叫。只用 bash 與 coreutils：臨時機器上沒有 jq、沒有 Go。
# 用法：execute.sh <包目錄> <輸出目錄>
#   環境：MR_DATABASE_URL（有遷移的遊戲要；遷移由呼叫端先做）、PORT_OFFSET（本機同時跑多份時錯開埠號）
#   伺服器一律只綁 127.0.0.1：bot 和伺服器在同一台。
# 輸出：<遊戲>-server.log、<遊戲>-bot.log、<遊戲>-result.json、
#       exits.txt（一行一款：遊戲 驅動結束碼 伺服器關機結束碼）、host.env（這台機器）、times.env（開始與結束時間）
# 起不來就回 1；跑完回 0（對帳過沒過由 merge.sh 判定）。
set -uo pipefail
bundle=${1:?包目錄} out=${2:?輸出目錄}
[[ -f $bundle/games.txt && -f $bundle/scenario.env ]] || { echo "$bundle 不是演練包（沒有 games.txt 或 scenario.env）"; exit 1; }
mkdir -p "$out" || exit 1
port() { echo $(($1 + ${PORT_OFFSET:-0})); }
listening() { (exec 3<>"/dev/tcp/${1%:*}/${1##*:}") 2>/dev/null; }
games=()
while read -r g; do [[ -n $g ]] && games+=("$g"); done <"$bundle/games.txt"
((${#games[@]})) || { echo "$bundle/games.txt 是空的"; exit 1; }
# shellcheck source=/dev/null
source "$bundle/scenario.env" || exit 1

os=$(uname -s) cpu=''
if [[ $os == Darwin ]]; then cpu=$(sysctl -n machdep.cpu.brand_string 2>/dev/null)
else cpu=$(awk -F': ' '/^model name/{print $2; exit}' /proc/cpuinfo 2>/dev/null); fi
# ARM（雲端的 c7g）的 /proc/cpuinfo 沒有型號：改問 lscpu，型號是「-」時只留廠商
if [[ -z $cpu ]] && command -v lscpu >/dev/null; then
  cpu=$(LC_ALL=C lscpu | awk -F': *' '/^Vendor ID/{v=$2} /^Model name/{m=$2} END{print (m != "" && m != "-") ? v " " m : v}')
fi
printf 'OS=%q\nARCH=%q\nCORES=%q\nCPU=%q\n' "$os" "$(uname -m)" "$(getconf _NPROCESSORS_ONLN 2>/dev/null || echo 0)" "${cpu:-unknown}" \
  >"$out/host.env" || exit 1

servers=() bots=()
cleanup() {
  local p
  for p in "${bots[@]}" "${servers[@]}"; do kill -TERM "$p" 2>/dev/null; done
  for p in "${bots[@]}" "${servers[@]}"; do wait "$p" 2>/dev/null; done
}
trap cleanup EXIT

printf 'STARTED_AT=%s\n' "$(date -u +%Y-%m-%dT%H:%M:%SZ)" >"$out/times.env" || exit 1
addrs=()
for i in "${!games[@]}"; do
  g=${games[$i]}
  addr=127.0.0.1:$(port $((40080 + i * 1000))) admin=127.0.0.1:$(port $((40090 + i * 1000)))
  for a in "$addr" "$admin"; do
    if listening "$a"; then echo "$a 已被占用：換一個 PORT_OFFSET，或等上一輪的伺服器關完"; exit 1; fi
  done
  # 每 IP 的訪客登入上限調高：所有 bot 都從本機連。關機等待調短（演練結束時手上的局都已打完），
  # 但要大於搶記憶體留給落庫排空的 10 秒：等於或小於時，等房間的期限一開始就過了，0 間房也回逾時、結束碼 1。
  MR_ADDR=$addr MR_ADMIN_ADDR=$admin MR_TEST_MODE=1 MR_GUEST_PER_MIN=100000 MR_MAX_ROOMS=1000 MR_SHUTDOWN_TIMEOUT_MS=30000 \
    "$bundle/bin/$g-server" >"$out/$g-server.log" 2>&1 &
  servers+=($!)
  addrs+=("$addr")
done
for i in "${!games[@]}"; do
  g=${games[$i]} ready=0
  for _ in $(seq 1 50); do
    if listening "${addrs[$i]}"; then ready=1; break; fi
    sleep 0.2
  done
  if ((!ready)) || ! kill -0 "${servers[$i]}" 2>/dev/null; then
    echo "$g 伺服器 10 秒內沒有起來："; tail -n 20 "$out/$g-server.log"; exit 1
  fi
done

echo "gameday：$SCENARIO_NAME 劇本，${#games[@]} 款遊戲同時跑（${games[*]}），輸出在 $out"
for i in "${!games[@]}"; do
  g=${games[$i]}
  "$bundle/bin/$g-bot" gameday --plan "$bundle/plans/$g.json" --base "http://${addrs[$i]}" \
    --server-log "$out/$g-server.log" --out "$out/$g-result.json" >"$out/$g-bot.log" 2>&1 &
  bots+=($!)
done
codes=()
for i in "${!games[@]}"; do
  wait "${bots[$i]}"
  codes+=($?)
done
bots=()
printf 'ENDED_AT=%s\n' "$(date -u +%Y-%m-%dT%H:%M:%SZ)" >>"$out/times.env" || exit 1

# 先關伺服器，日誌寫完整；關機失敗也記下來（未必是帳錯，但要看得到）。
: >"$out/exits.txt" || exit 1
for i in "${!games[@]}"; do
  kill -TERM "${servers[$i]}" 2>/dev/null
  wait "${servers[$i]}"
  echo "${games[$i]} ${codes[$i]} $?" >>"$out/exits.txt"
done
servers=()
trap - EXIT
