#!/usr/bin/env bash
# make verify-l5：起一個連 PostgreSQL 的伺服器，跑 bot loadtest，同時抓 30 秒 CPU profile 與 heap，最後優雅關機。
# 所有 bot 都從本機連線，所以把每 IP 的訪客登入上限調高（預設每分鐘 10 次，會讓九成 bot 登入失敗）。
# 結果：games/<id>/perf/results/<時間>-<commit>.json、games/<id>/perf/profiles/<commit>-{cpu,heap}.pb.gz。
# 每一步自己檢查結束碼；成功時最後一行印「verify-l5：完成」。
set -uo pipefail
cd "$(dirname "$0")/.." || exit 1
source scripts/lib/games.sh
G=$(one_game) || exit 1
ADDR=${MR_L5_ADDR:-$(local_addr 28080)} || exit 1
ADMIN=${MR_L5_ADMIN:-$(local_addr 29090)} || exit 1
DURATION=${DURATION:-5m}
STEP_ROOMS=${STEP_ROOMS:-25}
STEP_EVERY=${STEP_EVERY:-100s}

commit=$(scripts/commit-id.sh) || exit 1

# 埠已被占用（例如上一輪的伺服器還在優雅關機、等房間打完）就停：否則下面的就緒檢查會連到舊伺服器。
for a in "$ADDR" "$ADMIN"; do
  if (exec 3<>"/dev/tcp/${a%:*}/${a##*:}") 2>/dev/null; then echo "$a 已被占用（上一輪的伺服器可能還在關機）"; exit 1; fi
done

go build -o bin/server ./games/$G/cmd/server || exit 1
go build -o bin/bot ./games/$G/cmd/bot || exit 1
mkdir -p games/$G/perf/results games/$G/perf/profiles bin/logs || exit 1

MR_ADDR=$ADDR MR_ADMIN_ADDR=$ADMIN MR_TEST_MODE=1 MR_MAX_ROOMS=5000 MR_GUEST_PER_MIN=100000 \
  MR_CONN_PER_SOURCE=100000 MR_CONN_PENDING=100000 MR_CONN_MAX_SOURCES=100000 MR_CONN_BLOCK_PENDING=100000 MR_CONN_BLOCK_SOURCES=100000 bin/server >"bin/logs/l5-server.log" 2>&1 &
server=$!
trap 'kill -TERM $server 2>/dev/null; wait $server 2>/dev/null' EXIT

# 等公開埠可連（不用 curl：bash 的 /dev/tcp）。
host=${ADDR%:*} port=${ADDR##*:}
for _ in $(seq 1 50); do
  if (exec 3<>"/dev/tcp/$host/$port") 2>/dev/null; then ready=1; break; fi
  sleep 0.2
done
[[ ${ready:-0} == 1 ]] && kill -0 "$server" 2>/dev/null || { echo "伺服器 10 秒內沒有起來"; tail -n 20 bin/logs/l5-server.log; exit 1; }

# 第二階中段抓 profile（背景），不影響主流程。
(
  sleep $(( ${STEP_EVERY%s} + 40 ))
  go tool pprof -proto -output "games/$G/perf/profiles/$commit-cpu.pb.gz" "http://$ADMIN/debug/pprof/profile?seconds=30" >/dev/null 2>&1
  go tool pprof -proto -output "games/$G/perf/profiles/$commit-heap.pb.gz" "http://$ADMIN/debug/pprof/heap" >/dev/null 2>&1
) &
prof=$!

if ! bin/bot loadtest --base "http://$ADDR" --admin "http://$ADMIN" --commit "$commit" \
  --duration "$DURATION" --step-rooms "$STEP_ROOMS" --step-every "$STEP_EVERY" --out games/$G/perf/results; then
  echo "loadtest 失敗"; exit 1
fi
wait $prof 2>/dev/null
kill -TERM $server && wait $server
status=$?
trap - EXIT
[[ $status == 0 ]] || { echo "伺服器關機結束碼 $status"; tail -n 20 bin/logs/l5-server.log; exit 1; }
ls -1 games/$G/perf/profiles/"$commit"-* 2>&1
echo "verify-l5：完成"
