#!/usr/bin/env bash
# 雲端容量階梯（搶記憶體；驗收 H1）。兩台臨時機器分工，gameday.yml 經 SSM 以 root 執行：
#   ladder.sh server-start <run>               伺服器機：起搶記憶體伺服器（systemd-run，綁私有位址；資料庫沿用 server.sh 起的）
#   ladder.sh server-stop <run>                伺服器機：優雅關機，伺服器日誌與這台的機型上傳到 results/<run>/ladder/
#   ladder.sh load <run> <伺服器私有位址> <總長>  負載機：bot loadtest 打伺服器機，結果檔上傳到 results/<run>/ladder/
# 公開埠 8080、管理埠 9090 只綁私有位址：安全群組只允許同一個專案的演練機器之間互通（aws-infra），不對外。
# 階梯參數照 make verify-l5 的預設（每階加 25 房、每階 100 秒、tick p99 超過 10 毫秒就停），總長由呼叫端給。
# 量到的是伺服器機：bot 在另一台，結果檔的機型取伺服器機的（drill.sh 合併時補上）。
set -uo pipefail
# shellcheck source=lib.sh
source "$(dirname "$0")/lib.sh" || exit 1
cmd=${1:-} run=${2:-}
[[ -n $run ]] || { echo "用法：ladder.sh server-start <run> | server-stop <run> | load <run> <位址> <總長>"; exit 2; }
valid_run "$run"
o=$state/$run/ladder
mkdir -p "$o" || exit 1
unit=gameday-ladder

case $cmd in
  server-start)
    [[ -f $state/db.env ]] || { echo "沒有資料庫（server.sh 要先跑過）"; exit 1; }
    # shellcheck source=/dev/null
    . "$state/db.env" || exit 1
    ip=$(imds local-ipv4) || { echo "查不到這台的私有位址"; exit 1; }
    systemctl stop "$unit" >/dev/null 2>&1
    systemctl reset-failed "$unit" >/dev/null 2>&1
    systemd-run --unit "$unit" \
      -E MR_ADDR="$ip:8080" -E MR_ADMIN_ADDR="$ip:9090" -E MR_TEST_MODE=1 -E MR_MAX_ROOMS=5000 -E MR_GUEST_PER_MIN=100000 \
      -E MR_DATABASE_URL="$MR_DATABASE_URL" -E MR_SHUTDOWN_TIMEOUT_MS=30000 \
      -p StandardOutput="file:$o/server.log" -p StandardError=inherit -p TimeoutStopSec=60 \
      "$bundle/bin/memory-rush-server" >/dev/null || { echo "systemd-run 失敗"; exit 1; }
    for _ in $(seq 1 50); do
      if (exec 3<>"/dev/tcp/$ip/8080") 2>/dev/null; then
        { machine_env && printf 'CORES=%q\n' "$(getconf _NPROCESSORS_ONLN)"; } >"$o/server.env" || exit 1
        echo "階梯伺服器已起來"
        exit 0
      fi
      sleep 0.2
    done
    echo "階梯伺服器 10 秒內沒有起來："
    tail -n 20 "$o/server.log"
    exit 1
    ;;
  server-stop)
    systemctl stop "$unit"
    # 暫時單元正常結束後就卸載了；結束碼不是 0 時會留在 failed 狀態
    if systemctl is-failed --quiet "$unit"; then
      rc=$(systemctl show "$unit" -p ExecMainStatus --value)
      echo "階梯伺服器關機結束碼 ${rc:-不明}" | tee "$o/server-exit.txt"
      upload "$o" "$run" ladder
      exit 1
    fi
    echo "階梯伺服器已正常關機" | tee "$o/server-exit.txt"
    upload "$o" "$run" ladder || exit 1
    ;;
  load)
    ip=${3:-} total=${4:-}
    [[ $ip =~ ^[0-9]+\.[0-9]+\.[0-9]+\.[0-9]+$ ]] || { echo "伺服器位址不合格"; exit 2; }
    [[ $total =~ ^[1-9][0-9]*[mh]$ ]] || { echo "總長要像 30m 或 1h：$total"; exit 2; }
    commit=$(sed -n 's/^COMMIT=//p' "$bundle/scenario.env")
    [[ -n $commit ]] || { echo "包裡的 scenario.env 沒有 COMMIT"; exit 1; }
    "$bundle/bin/memory-rush-bot" loadtest --base "http://$ip:8080" --admin "http://$ip:9090" --commit "$commit" \
      --duration "$total" --out "$o" >"$o/bot.log" 2>&1
    rc=$?
    upload "$o" "$run" ladder || exit 1
    echo "bot loadtest 結束碼 $rc"
    exit "$rc"
    ;;
  *)
    echo "用法：ladder.sh server-start <run> | server-stop <run> | load <run> <位址> <總長>"
    exit 2
    ;;
esac
