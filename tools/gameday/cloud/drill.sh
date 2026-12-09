#!/usr/bin/env bash
# 雲端演練的主流程（gameday.yml 的 drill job；前提：已扮演演練角色，aws CLI 有短效身分）。
# 用法：drill.sh <演練包 tgz> <結果目錄>
# 環境：BUCKET（部署包儲存桶）、RUN_ID、PROJECT、SERVER_GROUP、LOAD_GROUP、MAX_MACHINE_HOURS（寫死在 gameday.yml）、
#       LADDER（true／false）、LOAD_MACHINES（預設 1）、LADDER_DURATION（預設 30m）
#       GAMEDAY_POLL_SECONDS、GAMEDAY_BOOT_WAIT_SECONDS 只給測試縮短等待。
# 步驟（每步自己檢查結束碼；開機器之後任何一步失敗都停，關機器交給 gameday.yml 的 cleanup job）：
#   1. 演練包上傳到 <專案>/gameday/<run>/bundle.tgz
#   2. 開機器：伺服器群組 1 台；跑階梯時負載群組 LOAD_MACHINES 台；等到在服務中、SSM 連得上
#   3. 每台拿演練包，跑 guard.sh 確認自關保險（計時器在跑、≤ MAX_MACHINE_HOURS 小時）；不合格就不跑演練
#   4. 伺服器機跑 server.sh（劇本對帳，驗收 H2）
#   5. 跑階梯時：伺服器機起搶記憶體伺服器（綁私有位址），負載機跑 bot loadtest 打它（驗收 H1）
#   6. 從 results/<run>/ 下載，劇本對帳合併成 drill/result.json（merge.sh），階梯結果補上伺服器機的機型與區域
# stdout 是 Markdown（gameday.yml 接到 workflow 摘要），每步一列。公開 repo 的執行紀錄與產物是公開的：
#   不印儲存桶、執行個體 ID、私有位址；結果目錄裡的檔案在交出去之前把它們換成 ***。
#   開機器之後的步驟失敗時，照樣收已經上傳的結果；結束時（含中途停下）一律先換掉上面三種值再離開。
set -uo pipefail
cd "$(dirname "$0")/../../.." || exit 1
(($# == 2)) || { echo "用法：drill.sh <演練包 tgz> <結果目錄>" >&2; exit 2; }
tgz=$1 out=$2
: "${BUCKET:?}" "${RUN_ID:?}" "${PROJECT:?}" "${SERVER_GROUP:?}" "${LOAD_GROUP:?}" "${MAX_MACHINE_HOURS:?}"
[[ $RUN_ID =~ ^[0-9A-Za-z][0-9A-Za-z._-]*$ ]] || { echo "RUN_ID 只能用英數與 ._-，第一個字是英數" >&2; exit 2; }
[[ $PROJECT =~ ^[a-z][a-z0-9-]*$ ]] || { echo "PROJECT 不合格" >&2; exit 2; }
[[ $MAX_MACHINE_HOURS =~ ^[1-4]$ ]] || { echo "MAX_MACHINE_HOURS 要是 1～4（交接 05：最晚 4 小時）" >&2; exit 2; }
ladder=${LADDER:-true} loads=${LOAD_MACHINES:-1} total=${LADDER_DURATION:-30m}
[[ $ladder == true || $ladder == false ]] || { echo "LADDER 只能是 true 或 false" >&2; exit 2; }
[[ $loads =~ ^[1-2]$ ]] || { echo "LOAD_MACHINES 要是 1～2（負載群組上限 2 台）" >&2; exit 2; }
if [[ ! $total =~ ^[1-9][0-9]*m$ ]] || ((${total%m} > 90)); then echo "LADDER_DURATION 要是 1m～90m" >&2; exit 2; fi
[[ $ladder == true ]] || loads=0
poll=${GAMEDAY_POLL_SECONDS:-15} boot_wait=${GAMEDAY_BOOT_WAIT_SECONDS:-900}
prefix=$PROJECT/gameday
mkdir -p "$out" && work=$(mktemp -d) || exit 1 # 解開的演練包放結果目錄外面：不跟著產物上傳

# 公開出去之前要換成 *** 的值：儲存桶，開機後加上執行個體 ID 與私有位址
secret=("$BUCKET")
scrub() { local t=$1 s; for s in "${secret[@]}"; do t=${t//"$s"/***}; done; printf '%s' "$t"; }
row() { printf '%s\n' "$(scrub "| $1 | $2 | $3 |")"; }
die() { row "$1" 未通過 "$2"; echo "drill.sh：$1：$2" >&2; exit 1; }
# shellcheck disable=SC2329 # 由上面的 trap 呼叫
scrub_files() {
  local f c
  while IFS= read -r -d '' f; do
    c=$(<"$f") && printf '%s\n' "$(scrub "$c")" >"$f"
  done < <(find "$out" -type f \( -name '*.txt' -o -name '*.log' -o -name '*.json' -o -name '*.env' \) -print0)
}
trap scrub_files EXIT
echo "| 步驟 | 結果 | 說明 |"
echo "|---|---|---|"

# 1. 上傳演練包
tar -xzf "$tgz" -C "$work" || die 演練包 "解不開"
[[ -f $work/games.txt && -f $work/cloud/server.sh ]] || die 演練包 "缺 games.txt 或 cloud/（prepare.sh 產的包才行）"
aws s3 cp --only-show-errors "$tgz" "s3://$BUCKET/$prefix/$RUN_ID/bundle.tgz" >&2 || die 上傳演練包 "上傳失敗（角色或儲存桶的權限，見 job 紀錄）"
row 上傳演練包 通過 "$(du -h "$tgz" | cut -f1)，$(grep -c . "$work/games.txt") 款遊戲（$(paste -sd ' ' "$work/games.txt")）"

# 2. 開機器
aws autoscaling set-desired-capacity --auto-scaling-group-name "$SERVER_GROUP" --desired-capacity 1 >&2 || die 開機器 "伺服器群組設不了 1 台"
if ((loads > 0)); then
  aws autoscaling set-desired-capacity --auto-scaling-group-name "$LOAD_GROUP" --desired-capacity "$loads" >&2 ||
    die 開機器 "負載群組設不了 $loads 台"
fi
in_service() { # <群組> → 在服務中的執行個體 ID，一行一個
  aws autoscaling describe-auto-scaling-groups --auto-scaling-group-names "$1" \
    --query "AutoScalingGroups[0].Instances[?LifecycleState=='InService'].InstanceId" --output text | tr '\t' '\n' | sed '/^None$/d;/^$/d'
}
online() { # <ID…> → SSM 在線的台數
  local ids
  ids=$(IFS=,; echo "$*")
  aws ssm describe-instance-information --filters "Key=InstanceIds,Values=$ids" \
    --query "length(InstanceInformationList[?PingStatus=='Online'])" --output text
}
waited=0 server='' load=()
while :; do
  mapfile -t s < <(in_service "$SERVER_GROUP")
  load=()
  if ((loads > 0)); then mapfile -t load < <(in_service "$LOAD_GROUP"); fi
  if ((${#s[@]} == 1 && ${#load[@]} == loads)); then
    server=${s[0]}
    [[ $(online "$server" "${load[@]}") == $((1 + loads)) ]] && break
  fi
  ((waited >= boot_wait)) && die 開機器 "等了 $waited 秒還沒全部起來（伺服器 ${#s[@]}/1 台、負載 ${#load[@]}/$loads 台）"
  sleep "$poll"
  waited=$((waited + (poll > 0 ? poll : 1)))
done
# 執行個體 ID 與私有位址一拿到就列進遮蔽：之後每台機器回傳的輸出都可能帶著它們
mapfile -t ips < <(aws ec2 describe-instances --instance-ids "$server" "${load[@]}" \
  --query 'Reservations[].Instances[].[InstanceId,PrivateIpAddress]' --output text)
ip=
for line in "${ips[@]}"; do
  read -r iid addr <<<"$line"
  [[ $addr =~ ^[0-9]+\.[0-9]+\.[0-9]+\.[0-9]+$ ]] || continue
  [[ $iid == "$server" ]] && ip=$addr
  echo "::add-mask::$addr" >&2
  secret+=("$addr")
done
for id in "$server" "${load[@]}"; do
  echo "::add-mask::$id" >&2
  secret+=("$id")
done
[[ -n $ip ]] || die 開機器 "查不到伺服器機的私有位址"
row 開機器 通過 "伺服器 1 台、負載 $loads 台，等了 $waited 秒"

# 在一台機器上跑一段 shell（AWS-RunShellScript，以 sh 執行），等到結束；機器端的輸出存到檔案。成功回 0。
ssm() { # <ID> <執行上限秒> <輸出檔> <指令…>
  local id=$1 max=$2 file=$3 req cmd status w=0 err
  shift 3
  req=$(jq -n --arg id "$id" --argjson t "$max" '{InstanceIds: [$id], DocumentName: "AWS-RunShellScript",
    Comment: "realtime-arcade gameday", TimeoutSeconds: 600,
    Parameters: {commands: $ARGS.positional, executionTimeout: [($t | tostring)]}}' --args "$@") || return 1
  cmd=$(aws ssm send-command --cli-input-json "$req" --query Command.CommandId --output text) || return 1
  err=$(mktemp) || return 1
  while :; do
    # 剛送出的指令可能還查不到（InvocationDoesNotExist）；其他錯誤（例如權限）直接失敗，不空等
    if ! status=$(aws ssm get-command-invocation --command-id "$cmd" --instance-id "$id" --query Status --output text 2>"$err"); then
      grep -q InvocationDoesNotExist "$err" || { cat "$err" >&2; rm -f "$err"; return 1; }
      status=尚未登記
    fi
    case $status in Pending | InProgress | Delayed | Cancelling | 尚未登記) ;; *) break ;; esac
    ((w >= max + 120)) && break
    sleep "$poll"
    w=$((w + (poll > 0 ? poll : 1)))
  done
  rm -f "$err"
  aws ssm get-command-invocation --command-id "$cmd" --instance-id "$id" \
    --query '[StandardOutputContent,StandardErrorContent]' --output text >"$file" 2>&1
  [[ $status == Success ]]
}
# 機器端每段指令的開頭：載入演練環境，第一次就從 S3 拿演練包解開（機器角色只能讀 <專案>/gameday/）
fetch=(
  'set -eu'
  'export PATH=/snap/bin:$PATH HOME=${HOME:-/root}'
  '. /etc/gameday.env'
  "d=/var/lib/gameday/$RUN_ID"
  'if [ ! -f "$d/bundle/games.txt" ]; then'
  '  mkdir -p "$d/bundle"'
  "  aws s3 cp --only-show-errors \"s3://\$DEPLOY_BUCKET/\${GAMEDAY_PREFIX}$RUN_ID/bundle.tgz\" \"\$d/bundle.tgz\""
  '  tar -xzf "$d/bundle.tgz" -C "$d/bundle"'
  'fi'
)
on() { # <ID> <執行上限秒> <輸出檔> <包裡 cloud/ 的腳本> <參數…>
  local id=$1 max=$2 file=$3 script=$4
  shift 4
  ssm "$id" "$max" "$file" "${fetch[@]}" "/bin/bash \"\$d/bundle/cloud/$script\" $*"
}

# 3. 自關保險：任何一台不合格就不演練
n=0
for id in "$server" "${load[@]}"; do
  n=$((n + 1))
  on "$id" 300 "$out/guard-$n.txt" guard.sh "$MAX_MACHINE_HOURS" ||
    die 自關保險 "第 $n 台不合格，不跑演練：$(tr '\n\t' '  ' <"$out/guard-$n.txt" | cut -c1-200)"
done
row 自關保險 通過 "$n 台；第 1 台：$(head -n1 "$out/guard-1.txt")"

# 4. 劇本對帳
fail=0
if on "$server" 3600 "$out/drill.txt" server.sh "$RUN_ID"; then
  row 劇本對帳 跑完 "判定見「劇本對帳判定」"
else
  row 劇本對帳 未通過 "伺服器機回報失敗（機器端輸出在結果產物的 drill.txt）"
  fail=1
fi

# 5. 容量階梯
if [[ $ladder == true ]]; then
  if ! on "$server" 300 "$out/ladder-start.txt" ladder.sh server-start "$RUN_ID"; then
    row 容量階梯 未通過 "伺服器起不來（ladder-start.txt）"
    fail=1
  else
    if on "${load[0]}" $((${total%m} * 60 + 600)) "$out/ladder-load.txt" ladder.sh load "$RUN_ID" "$ip" "$total"; then
      row 容量階梯 跑完 "總長上限 $total，判定見「階梯結果」"
    else
      row 容量階梯 未通過 "負載機回報失敗（ladder-load.txt）"
      fail=1
    fi
    on "$server" 300 "$out/ladder-stop.txt" ladder.sh server-stop "$RUN_ID" ||
      { row 階梯伺服器關機 未通過 "ladder-stop.txt"; fail=1; }
  fi
fi

# 6. 收結果、合併
aws s3 cp --only-show-errors --recursive "s3://$BUCKET/$prefix/results/$RUN_ID/" "$out/" >&2 || die 收結果 "下載失敗"
verdict=
if [[ -f $out/drill/exits.txt ]]; then
  TARGET=cloud COMMAND="gameday.yml（run $RUN_ID）" tools/gameday/merge.sh "$work" "$out/drill" >"$out/drill-verdict.txt"
  rc=$?
  ((rc == 0)) || fail=1
  verdict=$(<"$out/drill-verdict.txt")
  row 劇本對帳判定 "$( ((rc == 0)) && echo 通過 || echo 未通過)" "$(tail -n1 <<<"$verdict" | sed 's/）結果檔 .*/）/')"
else
  row 劇本對帳判定 未通過 "沒有執行結果（drill/exits.txt）"
  fail=1
fi
if [[ $ladder == true ]]; then
  shopt -s nullglob
  ladders=("$out"/ladder/*.json)
  it='' region=''
  if [[ -f $out/ladder/server.env ]]; then
    # shellcheck source=/dev/null
    it=$(INSTANCE_TYPE= && . "$out/ladder/server.env" && echo "$INSTANCE_TYPE")
    # shellcheck source=/dev/null
    region=$(REGION= && . "$out/ladder/server.env" && echo "$REGION")
  fi
  if ((${#ladders[@]} != 1)); then
    row 階梯結果 未通過 "結果檔應該 1 份，實際 ${#ladders[@]} 份（ladder/）"
    fail=1
  elif [[ -z $it ]]; then
    row 階梯結果 未通過 "伺服器機查不到機型（ladder/server.env）：結果檔不能進指標表"
    fail=1
  else
    f=${ladders[0]}
    jq --arg it "$it" --arg r "$region" --arg run "$RUN_ID" \
      '.env.instance_type = $it | .env.region = $r |
       .env.note = "伺服器與 bot 各在一台 \($it)（同一個 VPC；cpu、cores、os 是 bot 那台的）；gameday.yml run \($run)"' "$f" >"$f.tmp" &&
      mv "$f.tmp" "$f" || die 階梯結果 "補機型失敗"
    row 階梯結果 跑完 "$(jq -r '"\(.env.instance_type)：撐住 \(.max_rooms_ok) 房、\(.max_connections_ok) 條連線；停在：\(.stop_reason)"' "$f")"
  fi
fi
if [[ -n $verdict ]]; then
  printf '\n劇本對帳的每款判定：\n\n```text\n%s\n```\n' "$(scrub "$verdict")"
fi
exit "$fail"
