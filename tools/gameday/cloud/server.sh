#!/usr/bin/env bash
# 雲端演練：伺服器群組那台臨時機器上的劇本對帳（gameday.yml 經 SSM 以 root 執行；演練包已解開，這支在包的 cloud/ 底下）。
# 1. 起本機的 PostgreSQL（podman，映像同 Makefile 的 PG_IMAGE；只綁 127.0.0.1），跑包裡各遊戲的遷移；
#    連線字串存 <state>/db.env（只有 root 讀得到），容量階梯沿用同一個資料庫
# 2. execute.sh：劇本裡的遊戲同時跑，bot 與伺服器在同一台、只走 127.0.0.1，結束時逐筆對帳
# 3. host.env 補上機型與區域（IMDSv2），結果與日誌上傳到 results/<run>/drill/
# 合併與判定在 CI 做（merge.sh；機器上沒有 jq）。結束碼：execute.sh 的；資料庫或上傳失敗回 1。
# 用法：server.sh <run id>
set -uo pipefail
# shellcheck source=lib.sh
source "$(dirname "$0")/lib.sh" || exit 1
run=${1:?run id}
valid_run "$run"
PG_IMAGE=docker.io/library/postgres:18.7 # 同 Makefile 的 PG_IMAGE（scripts/gameday-cloud.test.sh 釘住兩邊一致）
out=$state/$run/drill
mkdir -p "$out" || exit 1

pgpass=$(head -c 24 /dev/urandom | od -An -tx1 | tr -d ' \n') || exit 1
podman rm -f gameday-pg >/dev/null 2>&1
podman run -d --name gameday-pg -p 127.0.0.1:5432:5432 \
  -e POSTGRES_USER=gameday -e POSTGRES_PASSWORD="$pgpass" -e POSTGRES_DB=gameday "$PG_IMAGE" >"$out/postgres.log" 2>&1 ||
  { echo "PostgreSQL 起不來："; cat "$out/postgres.log"; exit 1; }
ready=0
for _ in $(seq 1 60); do
  if podman exec gameday-pg pg_isready -U gameday -d gameday -q; then ready=1; break; fi
  sleep 1
done
((ready)) || { echo "PostgreSQL 60 秒內沒有就緒"; exit 1; }
export MR_DATABASE_URL="postgres://gameday:$pgpass@127.0.0.1:5432/gameday?sslmode=disable"
(umask 077 && printf 'MR_DATABASE_URL=%q\n' "$MR_DATABASE_URL" >"$state/db.env") || exit 1
for m in "$bundle"/migrations-*; do
  [[ -d $m ]] || continue
  g=${m##*/migrations-}
  "$bundle/bin/goose" -dir "$m" postgres "$MR_DATABASE_URL" up >"$out/migrate-$g.log" 2>&1 ||
    { echo "$g 的遷移失敗："; cat "$out/migrate-$g.log"; exit 1; }
done

"$bundle/execute.sh" "$bundle" "$out"
rc=$?
machine_env >>"$out/host.env" || exit 1
upload "$out" "$run" drill || exit 1
echo "劇本對帳跑完（execute.sh 結束碼 $rc），結果已上傳"
exit "$rc"
