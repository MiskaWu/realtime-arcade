#!/usr/bin/env bash
# 雲端演練（tools/gameday/cloud/、merge.sh、.github/workflows/gameday.yml）的回歸測試。aws、systemctl、podman、curl 都是替身：
# 不連雲端、不開機器，確認流程的判斷與保險：
#   - guard.sh：自關計時器不在、沒在跑、超過上限小時、開機已超過自關時間，都擋下
#   - drill.sh：開機器、每台先過自關保險才演練、劇本對帳與容量階梯、收結果合併；不印儲存桶、執行個體 ID、私有位址
#   - teardown.sh：兩個群組都設回 0（一個失敗也處理另一個），等到沒有機器；等不到就失敗
#   - tenants.sh：只印序號不印網址，任何一個不健康就失敗
#   - server.sh、ladder.sh：機型從機器自己查、資料庫密碼檔只有擁有者讀得到、結果上傳到 results/<run>/
#   - merge.sh：本機結果不收機型（環境變數也帶不進去）、執行段沒跑完就失敗
#   - gameday.yml：保險寫死（4 小時、timeout、cleanup always()、只有手動觸發、不掛 environment），PG 映像和 Makefile 一致
# 由 make test-scripts 在誘餌 repo 裡執行。用法：gameday-cloud.test.sh
source "$(dirname "$0")/lib/script-test.sh" || exit 1
root=$(cd "$here/.." && pwd) || exit 1
cloud=$root/tools/gameday/cloud
fake=$work/fake
mkdir -p "$fake/bin" "$fake/s3" || exit 1
export FAKE=$fake GAMEDAY_SNAP_BIN=$fake/bin
PATH=$fake/bin:$PATH

# ---------- 替身 ----------
# aws：狀態放 $FAKE；每次呼叫記一行到 calls.log。
cat >"$fake/bin/aws" <<'EOF'
#!/usr/bin/env bash
echo "$*" >>"$FAKE/calls.log"
arg() { local k=$1; shift; while (($#)); do [[ $1 == "$k" ]] && { echo "$2"; return; }; shift; done; }
case "$1 $2" in
  "s3 cp")
    if [[ $* == *--recursive* ]]; then
      src=${@: -2:1} dst=${@: -1}
      if [[ $src == s3://* ]]; then key=${src#s3://*/}; mkdir -p "$dst" && cp -R "$FAKE/s3/$key/." "$dst/" 2>/dev/null; exit 0; fi
      key=${dst#s3://*/}; mkdir -p "$FAKE/s3/$key" && cp -R "$src/." "$FAKE/s3/$key/"; exit
    fi
    exit 0 ;;
  "autoscaling set-desired-capacity")
    g=$(arg --auto-scaling-group-name "$@")
    [[ -n ${FAKE_SCALE_FAIL:-} && $g == "$FAKE_SCALE_FAIL" ]] && { echo "AccessDenied" >&2; exit 254; }
    echo "$(arg --desired-capacity "$@")" >"$FAKE/desired-$g"; exit 0 ;;
  "autoscaling describe-auto-scaling-groups")
    if [[ $* == *AutoScalingGroupName,LifecycleState* ]]; then # teardown：前 FAKE_LEFT_POLLS 次還有機器
      c=$(($(cat "$FAKE/left-polls" 2>/dev/null || echo 0) + 1)); echo "$c" >"$FAKE/left-polls"
      ((c <= ${FAKE_LEFT_POLLS:-0})) && printf 'g1\tTerminating\n'
      exit 0
    fi
    g=$(arg --auto-scaling-group-names "$@")
    n=$(cat "$FAKE/desired-$g" 2>/dev/null || echo 0)
    for ((i = 1; i <= n; i++)); do printf 'i-%s%s\t' "${g##*-}" "$i"; done | sed 's/\t$//'; echo
    exit 0 ;;
  "ssm describe-instance-information") t=0; for f in "$FAKE"/desired-*; do t=$((t + $(<"$f"))); done; echo "${FAKE_ONLINE:-$t}"; exit 0 ;;
  "ssm send-command")
    c=$(($(cat "$FAKE/cmds" 2>/dev/null || echo 0) + 1)); echo "$c" >"$FAKE/cmds"
    arg --cli-input-json "$@" >"$FAKE/cmd-$c.json"; echo "cmd-$c"; exit 0 ;;
  "ssm get-command-invocation")
    id=$(arg --command-id "$@"); q=$(arg --query "$@")
    if [[ $q == Status ]]; then
      [[ -f $FAKE/$id.seen ]] || { touch "$FAKE/$id.seen"; echo "An error occurred (InvocationDoesNotExist)" >&2; exit 254; }
      if [[ -n ${FAKE_FAIL_MATCH:-} ]] && grep -q -- "$FAKE_FAIL_MATCH" "$FAKE/$id.json"; then echo Failed; else echo Success; fi
      exit 0
    fi
    # 機器端的輸出故意帶儲存桶、執行個體 ID、私有位址：drill.sh 交出去之前要換掉
    echo "開機 3 小時後自關（上限 4 小時），還剩 170 分鐘 s3://secret-bucket/x i-server1 10.0.1.23"; exit 0 ;;
  "ec2 describe-instances") # 每台：ID 與私有位址；伺服器機是 10.0.1.23
    for id in $(arg --instance-ids "$@") ${@: 4}; do [[ $id == i-* ]] && printf '%s\t10.0.1.%s\n' "$id" "$([[ $id == i-server* ]] && echo 23 || echo 24)"; done | sort -u; exit 0 ;;
esac
echo "替身 aws 不認得：$*" >&2; exit 1
EOF
cat >"$fake/bin/systemctl" <<'EOF'
#!/usr/bin/env bash
echo "systemctl $*" >>"$FAKE/calls.log"
case $1 in
  is-active) [[ -z ${FAKE_TIMER_DOWN:-} ]] ;;
  is-failed) [[ -n ${FAKE_UNIT_FAILED:-} ]] ;;
  show) echo 3 ;;
  *) exit 0 ;;
esac
EOF
cat >"$fake/bin/podman" <<'EOF'
#!/usr/bin/env bash
echo "podman $*" >>"$FAKE/calls.log"
[[ $1 == run && -n ${FAKE_PG_FAIL:-} ]] && { echo "pull 失敗"; exit 125; }
exit 0
EOF
cat >"$fake/bin/curl" <<'EOF'
#!/usr/bin/env bash
for a in "$@"; do [[ $a == http* ]] && last=$a; done # 網址不一定是最後一個參數（-H 在後面）
case $last in
  */api/token) echo tok ;;
  */instance-type) echo c7g.large ;;
  */local-ipv4) echo 127.0.0.1 ;;
  https://bad.example/*) printf 503 ;;
  https://*) printf 200 ;;
  *) exit 7 ;;
esac
EOF
chmod +x "$fake/bin/"*
reset_fake() { rm -rf "$fake/s3" "$fake"/desired-* "$fake"/cmd-* "$fake/cmds" "$fake/calls.log" "$fake/left-polls"; mkdir -p "$fake/s3"; }

# ---------- guard.sh ----------
timer() { printf '[Timer]\nOnBootSec=%s\nOnUnitActiveSec=10min\n' "$1" >"$work/timer"; }
up() { echo "$1.25 100.00" >"$work/uptime"; }
export GAMEDAY_TIMER_UNIT=$work/timer GAMEDAY_UPTIME=$work/uptime
timer 3h; up 600
expect_out 0 "自關保險：3 小時、開機 10 分鐘" "開機 3 小時後自關（上限 4 小時），還剩 170 分鐘" "$cloud/guard.sh" 4
timer 5h
expect_out 1 "自關保險：5 小時超過上限 4 小時" "不是 1～4 小時" "$cloud/guard.sh" 4
timer 90min
expect_out 1 "自關保險：不是整數小時的寫法也擋" "不是 1～4 小時" "$cloud/guard.sh" 4
timer 3h; up 10900
expect_out 1 "自關保險：開機已超過自關時間" "超過自關時間" "$cloud/guard.sh" 4
up 600
expect_out 1 "自關保險：計時器沒在跑" "沒在跑" env FAKE_TIMER_DOWN=1 "$cloud/guard.sh" 4
expect_out 1 "自關保險：沒有計時器單元檔" "沒有自關計時器" env GAMEDAY_TIMER_UNIT="$work/nope" "$cloud/guard.sh" 4
expect_out 1 "自關保險：上限不是正整數" "正整數" "$cloud/guard.sh" 0

# ---------- merge.sh ----------
mkbundle() { # $1 = 目錄；一款遊戲 demo
  mkdir -p "$1/cloud" && touch "$1/cloud/server.sh" && echo demo >"$1/games.txt" &&
    printf 'SCENARIO_NAME=t\nSCENARIO_PATH=x.yaml\nSCENARIO_SHA256=ab\nCOMMIT=abc123\nGO=go1.27.4\n' >"$1/scenario.env"
}
mkrun() { # $1 = 目錄、$2 = demo 的 ok；機型另外加
  mkdir -p "$1" && printf "OS=Linux\nARCH=aarch64\nCORES=2\nCPU=''\n" >"$1/host.env" &&
    printf 'STARTED_AT=a\nENDED_AT=b\n' >"$1/times.env" && echo "demo 0 0" >"$1/exits.txt" &&
    jq -n --argjson ok "$2" '{game: "demo", ok: $ok, rows: 3, diff_points: 0, duplicate_settlements: 0, verdict: "demo：對了 3 列"}' >"$1/demo-result.json"
}
mkbundle "$work/b"
mkrun "$work/r1" true
expect_out 0 "合併：本機通過" "gameday：對帳通過（1 款遊戲 3 列" env INSTANCE_TYPE=c7g.large "$root/tools/gameday/merge.sh" "$work/b" "$work/r1"
expect 0 "合併：本機的機型是空的（環境變數帶不進去）" jq -e '.env.instance_type == "" and .target == "local" and .env.commit == "abc123"' "$work/r1/result.json"
mkrun "$work/r2" true
echo "INSTANCE_TYPE=c7g.large" >>"$work/r2/host.env"
expect_out 1 "合併：本機結果寫了機型就擋" "本機的結果不該有機型" "$root/tools/gameday/merge.sh" "$work/b" "$work/r2"
expect 0 "合併：雲端收機器自己查的機型" env TARGET=cloud "$root/tools/gameday/merge.sh" "$work/b" "$work/r2"
expect 0 "合併：雲端結果帶機型與區域欄" jq -e '.env.instance_type == "c7g.large" and .target == "cloud" and (.env | has("region"))' "$work/r2/result.json"
mkrun "$work/r3" false
expect_out 1 "合併：一款沒過就沒過" "gameday：對帳沒過" "$root/tools/gameday/merge.sh" "$work/b" "$work/r3"
mkrun "$work/r4" true
: >"$work/r4/exits.txt"
expect_out 1 "合併：執行段沒跑完" "執行段沒跑完" "$root/tools/gameday/merge.sh" "$work/b" "$work/r4"
mkrun "$work/r5" true
rm "$work/r5/demo-result.json"
expect_out 1 "合併：沒有結果檔算沒過" "沒有結果檔" "$root/tools/gameday/merge.sh" "$work/b" "$work/r5"

# ---------- drill.sh ----------
mkbundle "$work/pkg"
tar -czf "$work/pkg.tgz" -C "$work/pkg" . || exit 1
seed_results() { # 機器上傳的結果（替身 S3 裡）：劇本對帳 1 款、階梯 1 份
  local r=$fake/s3/arcade/gameday/results/42-1
  mkrun "$r/drill" true
  printf 'INSTANCE_TYPE=c7g.large\nREGION=ap-northeast-1\n' >>"$r/drill/host.env"
  echo '{"level":"INFO","msg":"listening","addr":"10.0.1.23:8080","bucket":"secret-bucket"}' >"$r/drill/demo-server.log"
  mkdir -p "$r/ladder"
  printf 'INSTANCE_TYPE=c7g.large\nREGION=ap-northeast-1\nCORES=2\n' >"$r/ladder/server.env"
  jq -n '{schema: 1, env: {os: "linux/arm64", commit: "abc123", command: "bot loadtest", note: "同一台"},
          max_rooms_ok: 300, max_connections_ok: 1200, stop_reason: "tick p99 超過上限"}' >"$r/ladder/2026-12-09T1200-abc123.json"
}
drill() {
  env BUCKET=secret-bucket RUN_ID=42-1 PROJECT=arcade SERVER_GROUP=arcade-gameday-server LOAD_GROUP=arcade-gameday-load \
    MAX_MACHINE_HOURS=4 GAMEDAY_POLL_SECONDS=0 GAMEDAY_BOOT_WAIT_SECONDS=3 "$@" "$cloud/drill.sh" "$work/pkg.tgz" "$work/out"
}
reset_fake; seed_results; rm -rf "$work/out"
expect_out 0 "演練：全部通過" "| 劇本對帳判定 | 通過 |" drill LADDER=true
expect 0 "演練：開了伺服器 1 台、負載 1 台" grep -qx 1 "$fake/desired-arcade-gameday-server" "$fake/desired-arcade-gameday-load"
expect 0 "演練：每台先跑自關保險（上限 4）再跑對帳與階梯" bash -c '
  for i in 1 2; do jq -e ".Parameters.commands[-1] | endswith(\"cloud/guard.sh\\\" 4\")" "$1/cmd-$i.json" >/dev/null || exit 1; done
  jq -e ".Parameters.commands[-1] | endswith(\"cloud/server.sh\\\" 42-1\")" "$1/cmd-3.json" >/dev/null &&
  jq -e ".Parameters.commands[-1] | endswith(\"ladder.sh\\\" load 42-1 10.0.1.23 30m\")" "$1/cmd-5.json" >/dev/null' _ "$fake"
expect 0 "演練：階梯結果補上伺服器機的機型" jq -e '.env.instance_type == "c7g.large" and .env.region == "ap-northeast-1" and (.env.note | contains("各在一台"))' \
  "$work/out/ladder/2026-12-09T1200-abc123.json"
expect 0 "演練：劇本對帳合併成雲端結果" jq -e '.target == "cloud" and .env.instance_type == "c7g.large" and .ok' "$work/out/drill/result.json"
leaks() { ! grep -rqE 'secret-bucket|i-server1|i-load1|10\.0\.1\.2[34]' "$work/out"; }
expect 0 "演練：結果產物裡沒有儲存桶、執行個體 ID、私有位址" leaks
summary() { drill LADDER=true 2>/dev/null | grep -E 'secret-bucket|i-server1|i-load1|10\.0\.1\.2[34]'; }
reset_fake; seed_results; rm -rf "$work/out"
expect 1 "演練：摘要裡也沒有（grep 找不到才算過）" summary

reset_fake; seed_results; rm -rf "$work/out"
expect_out 0 "演練：不跑階梯時不開負載機" "| 劇本對帳判定 | 通過 |" drill LADDER=false
expect 0 "演練：不跑階梯時負載群組沒動" test ! -e "$fake/desired-arcade-gameday-load"

reset_fake; seed_results; rm -rf "$work/out"
expect_out 1 "演練：自關保險不合格就不演練" "| 自關保險 | 未通過 |" drill LADDER=true FAKE_FAIL_MATCH=guard.sh
expect 1 "演練：保險不合格時沒送劇本對帳" grep -lq 'server.sh' "$fake"/cmd-*.json
expect 0 "演練：保險不合格時產物也遮蔽過" leaks

reset_fake; seed_results; rm -rf "$work/out"
expect_out 1 "演練：機器等不到就停" "還沒全部起來" drill LADDER=true FAKE_ONLINE=0
reset_fake; seed_results; rm -rf "$work/out"
expect_out 1 "演練：劇本對帳失敗照樣收結果、整體不通過" "| 劇本對帳 | 未通過 |" drill LADDER=false FAKE_FAIL_MATCH=server.sh
expect_out 1 "演練：上限小時超過 4 直接拒絕" "MAX_MACHINE_HOURS 要是 1～4" drill MAX_MACHINE_HOURS=5
expect_out 1 "演練：RUN_ID 不能是路徑" "RUN_ID" env RUN_ID=.. bash -c 'BUCKET=b PROJECT=arcade SERVER_GROUP=s LOAD_GROUP=l MAX_MACHINE_HOURS=4 "$1" x y' _ "$cloud/drill.sh"

# ---------- teardown.sh ----------
td() { env SERVER_GROUP=arcade-gameday-server LOAD_GROUP=arcade-gameday-load TEARDOWN_POLL_SECONDS=0 "$@" "$cloud/teardown.sh"; }
reset_fake
expect_out 0 "收尾：兩個群組設 0、等到沒有機器" "兩個群組都是 0 台" td FAKE_LEFT_POLLS=2
expect 0 "收尾：兩個群組都設回 0" grep -qx 0 "$fake/desired-arcade-gameday-server" "$fake/desired-arcade-gameday-load"
reset_fake
expect_out 1 "收尾：一個群組設不了 0 也處理另一個，整體失敗" "設回 0 失敗" td FAKE_SCALE_FAIL=arcade-gameday-server
expect 0 "收尾：另一個群組照樣設回 0" grep -qx 0 "$fake/desired-arcade-gameday-load"
reset_fake
expect_out 1 "收尾：等到上限還有機器就失敗" "還有 1 台" td FAKE_LEFT_POLLS=99 TEARDOWN_WAIT_SECONDS=2

# ---------- tenants.sh ----------
expect_out 0 "租戶：全部健康" "| 租戶 2 | 通過 | 200 |" "$cloud/tenants.sh" "https://a.example/ https://b.example/" 演練前
expect_out 1 "租戶：一個不健康就失敗" "| 租戶 2 | 未通過 | 503 |" "$cloud/tenants.sh" "https://a.example/ https://bad.example/x" 演練後
noleak() { ! "$cloud/tenants.sh" "https://a.example/ https://bad.example/x" 演練後 | grep -q example; }
expect 0 "租戶：不印網址" noleak
expect_out 1 "租戶：沒有網址就失敗" "沒有網址可查" "$cloud/tenants.sh" "" 演練前

# ---------- server.sh、ladder.sh（機器端） ----------
machine=$work/machine
mkdir -p "$machine/state" && mkbundle "$machine/bundle" || exit 1
cp "$cloud"/*.sh "$machine/bundle/cloud/" && mkdir -p "$machine/bundle/bin" "$machine/bundle/migrations-demo" || exit 1
printf 'REGION=ap-northeast-1\nDEPLOY_BUCKET=secret-bucket\nGAMEDAY_PREFIX=arcade/gameday/\nRESULTS_PREFIX=arcade/gameday/results/\n' >"$machine/gameday.env"
cat >"$machine/bundle/execute.sh" <<'EOF'
#!/usr/bin/env bash
mkdir -p "$2" && printf 'OS=Linux\n' >"$2/host.env" && echo "demo 0 0" >"$2/exits.txt"
[[ -n ${MR_DATABASE_URL:-} ]] || { echo "沒有 MR_DATABASE_URL"; exit 9; }
exit "${FAKE_EXEC_RC:-0}"
EOF
printf '#!/usr/bin/env bash\necho "goose $*" >>"$FAKE/calls.log"\n' >"$machine/bundle/bin/goose"
cat >"$machine/bundle/bin/memory-rush-bot" <<'EOF'
#!/usr/bin/env bash
echo "bot $*" >>"$FAKE/calls.log"
while (($#)); do [[ $1 == --out ]] && { echo '{"schema":1}' >"$2/2026-12-09T1200-abc123.json"; }; shift; done
EOF
chmod +x "$machine/bundle/execute.sh" "$machine/bundle/bin/"* "$machine/bundle/cloud/"*.sh
export GAMEDAY_ENV=$machine/gameday.env GAMEDAY_STATE=$machine/state
reset_fake
expect_out 0 "機器：劇本對帳跑完並上傳" "結果已上傳" "$machine/bundle/cloud/server.sh" 7-1
expect 0 "機器：host.env 補上機器自己查的機型" grep -qx 'INSTANCE_TYPE=c7g.large' "$fake/s3/arcade/gameday/results/7-1/drill/host.env"
expect 0 "機器：遷移照包裡的目錄跑" grep -q 'goose -dir .*/migrations-demo postgres' "$fake/calls.log"
dbperm() { [[ $(ls -l "$machine/state/db.env") == -rw-------* ]]; }
expect 0 "機器：資料庫連線檔只有擁有者讀得到" dbperm
expect 1 "機器：執行段的結束碼傳回去" env FAKE_EXEC_RC=1 "$machine/bundle/cloud/server.sh" 7-2
expect_out 1 "機器：PostgreSQL 起不來就停" "PostgreSQL 起不來" env FAKE_PG_FAIL=1 "$machine/bundle/cloud/server.sh" 7-3
expect_out 1 "機器：run id 不能是路徑" "run id" "$machine/bundle/cloud/server.sh" ..
expect_out 1 "階梯：位址不合格" "位址不合格" "$machine/bundle/cloud/ladder.sh" load 7-1 'x;rm' 30m
expect_out 1 "階梯：總長不合格" "總長" "$machine/bundle/cloud/ladder.sh" load 7-1 10.0.1.23 30
reset_fake
expect_out 0 "階梯：負載機跑完上傳" "bot loadtest 結束碼 0" "$machine/bundle/cloud/ladder.sh" load 7-1 10.0.1.23 30m
expect 0 "階梯：結果檔上傳到 results/<run>/ladder/" test -f "$fake/s3/arcade/gameday/results/7-1/ladder/2026-12-09T1200-abc123.json"
expect 0 "階梯：bot 帶包裡的 commit" grep -q -- '--commit abc123' "$fake/calls.log"
expect_out 0 "階梯：伺服器正常關機" "正常關機" "$machine/bundle/cloud/ladder.sh" server-stop 7-1
expect_out 1 "階梯：伺服器關機失敗要看得到" "結束碼 3" env FAKE_UNIT_FAILED=1 "$machine/bundle/cloud/ladder.sh" server-stop 7-1
rm -f "$machine/state/db.env"
expect_out 1 "階梯：沒有資料庫就不起伺服器" "沒有資料庫" "$machine/bundle/cloud/ladder.sh" server-start 7-1
unset GAMEDAY_ENV GAMEDAY_STATE

# ---------- gameday.yml 與 Makefile ----------
# shellcheck source=scripts/lib/yq-json.sh
source "$here/lib/yq-json.sh" || exit 1
yq_json "$root/.github/workflows/gameday.yml" || { echo "gameday.yml 解析失敗：$json_err"; exit 1; }
wf=$json
pin() { jq -e "$1" <<<"$wf" >/dev/null; }
expect 0 "workflow：機器自關上限寫死 4 小時" pin '.env.MAX_MACHINE_HOURS == "4"'
expect 0 "workflow：每個 job 都有等待上限，加起來不超過 4 小時" pin '[.jobs[] | .["timeout-minutes"]] | all(. != null) and add <= 240'
expect 0 "workflow：收尾不論成敗都跑" pin '.jobs.cleanup.if | contains("always()")'
expect 0 "workflow：收尾等 prepare 與 drill" pin '.jobs.cleanup.needs == ["prepare", "drill"]'
expect 0 "workflow：只能手動觸發" pin '(.on | keys) == ["workflow_dispatch"]'
expect 0 "workflow：頂層不給權限、沒有 job 掛 environment" pin '.permissions == {} and all(.jobs[]; has("environment") | not)'
expect 0 "workflow：只有扮演角色的 job 拿 id-token" pin '[.jobs | to_entries[] | select(.value.permissions["id-token"] == "write") | .key] == ["drill", "cleanup"]'
pg() { [[ $(sed -n 's/^PG_IMAGE=\([^ ]*\).*/\1/p' "$cloud/server.sh") == "$(sed -n 's/^PG_IMAGE *[:?]*= *//p' "$root/Makefile")" ]]; }
expect 0 "雲端的 PostgreSQL 映像和 Makefile 的 PG_IMAGE 一致" pg

finish gameday-cloud
