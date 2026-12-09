#!/usr/bin/env bash
# make bot-py：自己起一台伺服器（記憶體儲存、測試模式），讓兩個 Python bot 打完一局並驗種子承諾，
# 其餘兩席由伺服器 bot 補位。證明只拿 .proto 的第二種語言也能完整打一局（跨語言冒煙）。
# 每一步自己檢查結束碼；成功時最後一行印「bot-py：完成」。
set -uo pipefail
cd "$(dirname "$0")/.." || exit 1
source scripts/lib/games.sh
G=$(one_game) || exit 1
ADDR=${MR_SMOKE_ADDR:-$(local_addr 27080)} || exit 1
ADMIN=${MR_SMOKE_ADMIN:-$(local_addr 27090)} || exit 1

go build -o bin/server ./games/$G/cmd/server || exit 1
mkdir -p bin/logs || exit 1

MR_ADDR=$ADDR MR_ADMIN_ADDR=$ADMIN MR_TEST_MODE=1 MR_DATABASE_URL= bin/server >"bin/logs/bot-py-server.log" 2>&1 &
server=$!
trap 'kill -TERM $server 2>/dev/null; wait $server 2>/dev/null' EXIT

# 等公開埠可連（不用 curl：bash 的 /dev/tcp）。
host=${ADDR%:*} port=${ADDR##*:}
for _ in $(seq 1 50); do
  if (exec 3<>"/dev/tcp/$host/$port") 2>/dev/null; then ready=1; break; fi
  sleep 0.2
done
[[ ${ready:-0} == 1 ]] || { echo "伺服器 10 秒內沒有起來"; tail -n 20 bin/logs/bot-py-server.log; exit 1; }

if ! (cd games/$G/bots/python && uv run python -m ${PY_BOT_MODULE:-memoryrush_bot} --base "http://$ADDR" --count 2 --assert-commit); then
  echo "Python bot 沒有正常打完一局"; tail -n 20 bin/logs/bot-py-server.log; exit 1
fi
kill -TERM $server && wait $server
status=$?
trap - EXIT
[[ $status == 0 ]] || { echo "伺服器關機結束碼 $status"; tail -n 20 bin/logs/bot-py-server.log; exit 1; }
echo "bot-py：完成"
