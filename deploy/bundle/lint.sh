#!/usr/bin/env bash
# 範本測試（ADR-0006 決策 4；驗收 b-bundle-whole-tree BW2、BW6、BW7）：deploy/bundle/lint.sh
# 對選法表（files.tsv）的每一列檢查它的範本，和範本與依環境的表（secrets.tsv、vars.tsv）合起來的規則。build.sh 產生之前跑這支，不過就不產生；
# 會紅的案例在 lint.test.sh。逐條檢查、全部列出才結束；任何一條不合就結束碼 1。表與範本可用 FILES_TABLE、SECRETS_TABLE、VARS_TABLE 換（測試用）。
# 範本裡的 __GAME__ 先換成那一列的服務；其餘佔位（__PROJECT__、__IMAGE__、__BUILD__、__STAGE__）照原樣比對，代入的值由 build.sh 的參數白名單擋。
#
# 逐行白名單：單元範本每一行只收一種寫法，這支檢查和 quadlet、systemd 就讀出同一個東西（類 C）。
#   空行、行首 # 的註解、整行的 [段]（一個檔裡一段只寫一次）、行首就是鍵的「鍵=值」（鍵只有英文字母、等號兩旁沒有空白、
#   值不含引號、反斜線、控制字元），以及服務單元 [Container] 裡單獨一行的 __PER_ENV__；不收續行、CRLF、段外的行、; 註解。
#   每一段只收 key_re 列的鍵，值照固定格式；multi_keys 以外的鍵只寫一次，同一個環境變數只寫一次。
# 檔名與服務：單元檔名只收範本產生的那幾種，而且是那一列的服務的（unit_stem）；容器名稱、別名照檔名。
# 範本的不變量（要放寬就改這裡的表，PR 說明為什麼安全）：
#   - 每個容器有 MemoryMax、CPUQuota；資料庫以外有 ReadOnly=true、NoNewPrivileges=true、DropCapability=ALL；鍵白名單裡沒有 PublishPort
#   - 秘密：每個單元恰好是它的角色本來就有的那幾個（tmpl_secrets，L-1301），平台服務的範本一個都沒有（只從依環境的設定拿）
#   - 網路只有 edge.network 與專案自己的網路（只給搶記憶體的單元）；Requires=、After=、Volume= 只指到同一個服務在同一個環境放的檔
#   - 掛 edge 的是範本單元（a/b 位子）：別名 __PROJECT__-<服務>-%i、Image=__IMAGE__、Entrypoint=/app/<服務>/server、HealthCmd=CMD /app/…、Notify=healthy、MR_TRUSTED_PROXIES 是 edge-caddy 的固定位址、
#     StopTimeout 大於關機總期限（MR_SHUTDOWN_TIMEOUT_MS，沒寫是 120 秒）、TimeoutStopSec 大於 StopTimeout
#   - 管理埠 MR_ADMIN_ADDR 只綁 127.0.0.1；範本不寫 _PORT 結尾的變數（內部監聽的埠只來自 vars.tsv，正式環境收哪幾列由 per-env.sh 決定）與 MR_ADDR、MR_ADMIN_ADDR 以外的 MR_<X>_ADDR；
#     內部連線的設定（link_vars）也只來自 vars.tsv；營運金鑰與演練憑證不寫成 Environment=（只經 secrets.tsv 掛）；
#     不開測試模式、不帶固定種子；拿資料庫連線字串的單元設 PGREQUIREAUTH=scram-sha-256
#   - 平台服務不呼叫遊戲（D-2026-12-10-B-01 丙）：任何範本都沒有平台服務的權杖與 MR_<平台服務>_… 變數；平台服務的單元只加入 edge、
#     不收 Exec=、Requires=、After=，Environment 只收 plat_env 的鍵、值不帶網址，卷只有 plat_volume 列的自己的那個（MR_STATE_DIR 指到它）
#   - 部署版本與環境：遊戲與 build_units 的單元帶 MR_BUILD_VERSION=__BUILD__，stage_units 的單元帶 MR_STAGE=__STAGE__；其他單元的範本都不帶
#   - 平常的範本裡沒有 internal 監聽（決策 3）：變數名稱不含 INTERNAL、秘密名稱不含 internal
#   - backup.sh 的範本可執行，其他範本不可執行；範本只用認得的佔位
# 範本與依環境的表合起來（BW2）：表上有列的服務，在那個環境恰好一份範本有 __PER_ENV__；表給的變數與秘密的目標不和那份範本已經寫的重複；
#   表也不給測試模式、_ADDR 結尾與名稱含 INTERNAL 的變數、名稱含 internal 的秘密。
set -uo pipefail
here=$(cd "$(dirname "$0")" && pwd)
root=$(cd "$here/../.." && pwd)
bad=0
err() { echo "$1：$2"; bad=1; }
svc() { "$root/deploy/ci/services.sh" "$@"; }
rows=$("$here/files.sh" rows) || exit 1
tdir=$("$here/files.sh" dir) || exit 1
# 依環境的表：先驗兩張表（不合就失敗），再印出每個環境、每個服務要多的行（專案名稱用 p，只看名稱與目標）
per_env=$("$here/per-env.sh" all p) || exit 1
tmp=$(mktemp -d) || exit 1
trap 'rm -rf "$tmp"' EXIT

EDGE_CADDY_IP=172.30.0.2 # 平台的 edge 單元把 edge-caddy 固定在這個位址，平台約定也只信任它
P=__PROJECT__
name_re="$P-[a-z0-9]+(-[a-z0-9]+)*"
tok_re='[A-Za-z0-9_./-]+' # 指令的一個參數：不加引號、不含 %、$、反斜線
declare -A unit_secs=([container]="Unit Container Service Install" [network]="Network" [volume]="Volume")
declare -A key_re=(
  [container:Unit:Description]='^[^%\\]*(%i[^%\\]*)*$'
  [container:Unit:Requires]="^$name_re\.service$"
  [container:Unit:After]="^$name_re\.service$"
  [container:Container:ContainerName]="^$name_re(-%i)?$"
  [container:Container:DropCapability]='^ALL$'
  [container:Container:Entrypoint]='^/app/[a-z0-9]+(-[a-z0-9]+)*/[a-z0-9]+(-[a-z0-9]+)*$'
  [container:Container:Environment]='^[A-Z][A-Z0-9_]*=([^[:space:]%$]|%i)*$'
  [container:Container:Exec]="^$tok_re( $tok_re)*$"
  [container:Container:HealthCmd]="^$tok_re( $tok_re)*$"
  [container:Container:HealthInterval]='^[0-9]+s$'
  [container:Container:HealthRetries]='^[0-9]+$'
  [container:Container:HealthStartPeriod]='^[0-9]+s$'
  [container:Container:HealthTimeout]='^[0-9]+s$'
  [container:Container:Image]='^(__IMAGE__|docker\.io/library/[a-z0-9]+(-[a-z0-9]+)*:[0-9][A-Za-z0-9._-]*)$'
  [container:Container:Network]="^(edge\.network(:alias=$name_re-%i)?|$P\.network)$"
  [container:Container:NetworkAlias]="^$name_re$"
  [container:Container:NoNewPrivileges]='^true$'
  [container:Container:Notify]='^healthy$'
  [container:Container:ReadOnly]='^true$'
  [container:Container:Secret]="^${P}_[a-z0-9]+(_[a-z0-9]+)*,type=(env,target=[A-Z][A-Z0-9_]*|mount,target=[a-z0-9]+(_[a-z0-9]+)*)$"
  [container:Container:ShmSize]='^[0-9]+[kmg]$'
  [container:Container:StopTimeout]='^[0-9]+$'
  [container:Container:Volume]="^$name_re\.volume:/[a-z0-9_]+(/[a-z0-9_]+)*$"
  [container:Service:CPUQuota]='^[0-9]+%$'
  [container:Service:MemoryMax]='^[0-9]+[KMG]$'
  [container:Service:RemainAfterExit]='^yes$'
  [container:Service:Restart]='^on-failure$'
  [container:Service:TimeoutStartSec]='^[0-9]+$'
  [container:Service:TimeoutStopSec]='^[0-9]+$'
  [container:Service:Type]='^oneshot$'
  [container:Install:WantedBy]='^default\.target$'
  [network:Network:Internal]='^true$'
  [network:Network:NetworkName]="^$P(-[a-z0-9]+)*$"
  [volume:Volume:VolumeName]="^$P(-[a-z0-9]+)*$"
)
multi_keys=" Environment Network Secret " # 可以寫好幾行的鍵（podman 累加）；其他鍵只能寫一次
# 範本本來就有的秘密（L-1301）：角色照單元檔名（db、migrate、memory-rush；game 是 x-<遊戲>@ 的遊戲單元）；平台服務與其他單元沒有。
# 名稱和 per-env.sh 的 tmpl_names 一致（lint.test.sh 比對兩邊）
declare -A tmpl_secrets=(
  [db]="${P}_db_password,type=env,target=POSTGRES_PASSWORD"
  [migrate]="${P}_database_url,type=env,target=GOOSE_DBSTRING"
  [memory-rush]="${P}_database_url,type=env,target=MR_DATABASE_URL
${P}_jwt_secret,type=env,target=MR_JWT_SECRET"
  [game]="${P}_jwt_secret,type=env,target=MR_JWT_SECRET"
)
# 平台服務的單元收的環境變數（範本就是這樣）；有自己的卷的平台服務（驗收 d-backoffice-real BR12、b-gm-audit-volume AV1）：服務 → 容器內的掛載點
declare -A plat_env=(
  [gm]="MR_ADDR MR_SHUTDOWN_TIMEOUT_MS MR_TRUSTED_PROXIES GOMEMLIMIT MR_STAGE MR_STATE_DIR"
  [gm-demo]="MR_ADDR MR_SHUTDOWN_TIMEOUT_MS MR_TRUSTED_PROXIES GOMEMLIMIT MR_STAGE"
  [backoffice]="MR_ADDR MR_SHUTDOWN_TIMEOUT_MS MR_TRUSTED_PROXIES GOMEMLIMIT MR_STAGE MR_BUILD_VERSION MR_STATE_DIR"
)
declare -A plat_volume=([backoffice]=/var/lib/backoffice [gm]=/var/lib/gm)
# 環境與部署版本（裁決 D-2026-12-11-D-01）：營運後台靠 MR_STAGE 選模式、拿 MR_BUILD_VERSION 當允許的版本；GM 後台靠 MR_STAGE 決定收不收真的東西
build_units=" backoffice " stage_units=" backoffice gm gm-demo "
# 手上不放任何鑰匙的服務（GM 的示範那一份，ADR-0007 第 4 題乙、驗收 b-gm-demo-service DS6）：依環境的設定不給它任何一列、範本不留 __PER_ENV__，
# 秘密、正式帳號與接遊戲的設定要給它，得先改這一行（會有人審）
no_per_env=" gm-demo "
# 內部連線的設定只來自依環境的表（正式環境收哪幾列由 per-env.sh 決定，ADR-0006 決策 5）：範本寫了就繞過那張表，每個環境都帶上
link_vars=" MR_EDGE_NET MR_SLOT MR_PROJECT "
if ! pids=$(svc ids 2>&1); then
  err "deploy/services.json" "讀不到平台服務清單：$pids"
  pids=''
fi
declare -A kinds=()
for s in $(cut -f2 <<<"$rows" | sort -u); do kinds[$s]=$(svc kind "$s" 2>&1) || kinds[$s]=unknown; done

# 每個環境裡，每個服務放的檔（同一列的服務才能互相指到）
declare -A paths_of=()
while IFS=$'\t' read -r env s path tmpl; do
  [[ -n "$s" ]] || continue
  for e in next prod; do [[ "$env" == '*' || "$env" == "$e" ]] && paths_of[$e/$s]+="$path "; done
done <<<"$rows"

# unit_stem <部署包裡的檔> <服務>：範本產生的單元檔名、而且是這個服務的，印出主幹（容器名稱與別名照它取；專案自己的網路印空字串）
unit_stem() {
  local p=${1#quadlet/} s=$2 id
  case "$p" in
    "$P.network") [[ "$s" == memory-rush ]] && echo "" ;;
    "$P-db.volume" | "$P-db.container") [[ "$s" == memory-rush ]] && echo db ;;
    "$P-migrate.container") [[ "$s" == memory-rush ]] && echo migrate ;;
    "$P-memory-rush@.container") [[ "$s" == memory-rush ]] && echo memory-rush ;;
    "$P"-x-*@.container) id=${p#"$P"-x-} id=${id%@.container}
      [[ "$id" == "$s" && "$s" != memory-rush ]] && echo "$s" ;;
    "$P"-x-*.volume) id=${p#"$P"-x-} id=${id%.volume}
      [[ "$id" == "$s" && -n "${plat_volume[$s]-}" ]] && echo "x-$s" ;;
    *) return 1 ;;
  esac
}
# 一個單元裡，這一段這個鍵的每個值（一行一個）記在 R["段:鍵"]，環境變數的值記在 E[變數]；比對都在 bash 裡做（範本檢查每案都跑，要快）
# has_line <多行字串> <整行>、has_prefix <多行字串> <行首>
has_line() { [[ $'\n'"$1"$'\n' == *$'\n'"$2"$'\n'* ]]; }
has_prefix() { [[ $'\n'"$1" == *$'\n'"$2"* ]]; }
# same_set <多行字串> <多行字串>：兩邊的行一樣（不管順序、不重複）
same_set() {
  local a b
  while IFS= read -r a; do [[ -z "$a" ]] || has_line "$2" "$a" || return 1; done <<<"$1"
  while IFS= read -r b; do [[ -z "$b" ]] || has_line "$1" "$b" || return 1; done <<<"$2"
}

# lint_unit <標籤> <範本實例> <部署包裡的檔> <服務> <環境…>
lint_unit() {
  local at=$1 f=$2 path=$3 s=$4 envs=$5 t=${3##*.} stem role kind sec k val c n
  local -A once=() R=() E=()
  kind=${kinds[$s]-unknown}
  if ! stem=$(unit_stem "$path" "$s"); then
    err "$at" "單元檔名只收範本產生的那幾種，而且是這一列的服務的（$P.network、$P-db.volume、$P-db.container、$P-migrate.container、$P-memory-rush@.container 是 memory-rush 的；$P-x-<服務>@.container、$P-x-<服務>.volume（有自己的卷的平台服務）是那個服務的）"
    return
  fi
  # 逐行白名單；合格的「鍵=值」印成「段\t鍵\t值」，不合的印成「!\t行號\t原因」
  while IFS=$'\t' read -r sec k val; do
    if [[ "$sec" == '!' ]]; then err "$at" "第 $k 行$val"; continue; fi
    if [[ "$k" == __PER_ENV__ ]]; then
      c=${once[__PER_ENV__]:-0} once[__PER_ENV__]=$((c + 1))
      ((c == 0)) || err "$at" "__PER_ENV__ 只寫一行"
      continue
    fi
    if [[ -z "${key_re[$t:$sec:$k]+x}" ]]; then
      err "$at" "$k= 不在 .$t 的 [$sec] 白名單（範本沒用到；真的要用就加進 lint.sh 的 key_re，PR 說明為什麼安全）"
      continue
    fi
    [[ "$val" =~ ${key_re[$t:$sec:$k]} ]] || err "$at" "$k=$val：不是範本收的值（格式見 lint.sh 的 key_re）"
    R[$sec:$k]+="${R[$sec:$k]+$'\n'}$val"
    if [[ "$multi_keys" != *" $k "* ]]; then
      c=${once[$sec:$k]:-0} once[$sec:$k]=$((c + 1))
      ((c == 0)) || err "$at" "$k= 只能寫一次"
    elif [[ "$k" == Environment ]]; then
      [[ -z "${E[${val%%=*}]+x}" ]] || err "$at" "Environment=${val%%=*} 寫了兩次：一個變數只寫一次"
      E[${val%%=*}]=${val#*=}
    fi
  done < <(LC_ALL=C awk -v t="$t" -v secs=" ${unit_secs[$t]} " '
    /^$/ || /^#/ { next }
    /^\[[A-Za-z-]+\]$/ { sec = substr($0, 2, length($0) - 2)
      if (index(secs, " " sec " ") == 0) { print "!\t" FNR "\t：[" sec "] 這一段 ." t " 不收（只收" secs "）"; sec = "-"; next }
      if (seen[sec]++) print "!\t" FNR "\t：[" sec "] 重複了，一個段在一個檔裡只寫一次"; next }
    $0 == "__PER_ENV__" { if (t != "container" || sec != "Container") print "!\t" FNR "\t：__PER_ENV__ 只放在單元範本的 [Container] 裡"; else print "Container\t__PER_ENV__\t"; next }
    /^[A-Za-z]+=/ { i = index($0, "="); k = substr($0, 1, i - 1); v = substr($0, i + 1)
      if (sec == "") { print "!\t" FNR "\t：段外的設定（第一個 [段] 之前的 " k "）不收"; next }
      if (v ~ /^[ \t]/ || v ~ /[ \t]$/) { print "!\t" FNR "\t：" k "= 的值前後不加空白（只收一種寫法）"; next }
      if (v ~ /["'\''\\]/) { print "!\t" FNR "\t：" k "= 的值不用引號與反斜線（只收一種寫法；行尾反斜線是續行）"; next }
      if (sec != "-") print sec "\t" k "\t" v; next }
    { print "!\t" FNR "\t：不是範本收的寫法（空行、行首 # 註解、整行的 [段]、行首就是鍵的「鍵=值」，等號兩旁不加空白）" }
  ' "$f")
  case $t in
    network)
      [[ "${R[Network:Internal]-}" == true ]] || err "$at" "專案自己的網路要 Internal=true（資料庫只在內部網路）"
      [[ "${R[Network:NetworkName]-}" == "$P" ]] || err "$at" "NetworkName 要等於檔名 $P"
      return ;;
    volume)
      n=${path#quadlet/} n=${n%.volume}
      [[ "${R[Volume:VolumeName]-}" == "$n" ]] || err "$at" "VolumeName 要等於檔名 $n"
      return ;;
  esac

  # 容器
  local tmplunit='' edge='' nets=${R[Container:Network]-} secrets=${R[Container:Secret]-} vols=${R[Container:Volume]-} envs_text=''
  local img=${R[Container:Image]-} hc=${R[Container:HealthCmd]-} entry=${R[Container:Entrypoint]-} ent e pid pcu shutdown ms st ts
  local -A seen_net=() seen_target=()
  for k in "${!E[@]}"; do envs_text+="$k=${E[$k]}"$'\n'; done
  [[ "$path" == *@.container ]] && tmplunit=1
  role=none
  case "$stem" in db | migrate | memory-rush) role=$stem ;; *) [[ "$kind" == game ]] && role=game ;; esac
  for k in MemoryMax CPUQuota; do [[ -n "${R[Service:$k]-}" ]] || err "$at" "[Service] 要有 $k（每個容器有記憶體與 CPU 上限，驗收 E2）"; done
  if [[ "$stem" != db ]]; then
    for k in ReadOnly=true NoNewPrivileges=true DropCapability=ALL; do
      [[ "${R[Container:${k%%=*}]-}" == "${k#*=}" ]] || err "$at" "[Container] 要有 $k（資料庫以外的容器都有）"
    done
  fi
  # 名稱照檔名
  [[ "${R[Container:ContainerName]-}" == "$P-$stem${tmplunit:+-%i}" ]] || err "$at" "ContainerName 要是 $P-$stem${tmplunit:+-%i}（照單元檔名）"
  ent=${R[Container:NetworkAlias]-}
  [[ -z "$ent" || (-z "$tmplunit" && "$ent" == "$P-$stem") ]] || err "$at" "NetworkAlias=$ent：只有非範本單元能寫，而且要是 $P-$stem"
  # 網路
  while IFS= read -r ent; do
    [[ -n "$ent" ]] || continue
    [[ -z "${seen_net[${ent%%:*}]-}" ]] || err "$at" "同一條網路只加入一次（${ent%%:*}）"
    seen_net[${ent%%:*}]=1
    case "$ent" in
      edge.network*) edge=1
        [[ "$ent" == "edge.network:alias=$P-$stem-%i" ]] || err "$at" "Network=$ent：edge 上的別名要寫在 Network= 上、照單元檔名是 $P-$stem-%i" ;;
      "$P.network") [[ "$s" == memory-rush ]] || err "$at" "Network=$ent：專案自己的網路（資料庫在上面）只給搶記憶體的單元" ;;
    esac
  done <<<"$nets"
  # 指到的單元與卷：同一個服務在同一個環境放的檔
  for e in $envs; do
    for k in Requires After; do
      while IFS= read -r ent; do
        [[ -z "$ent" || " ${paths_of[$e/$s]-} " == *" quadlet/${ent%.service}.container "* ]] || err "$at" "$k=$ent：只收 $s 在 $e 放的單元"
      done <<<"${R[Unit:$k]-}"
    done
    while IFS= read -r ent; do
      [[ -z "$ent" || " ${paths_of[$e/$s]-} " == *" quadlet/${ent%%:*} "* ]] || err "$at" "Volume=$ent：只掛 $s 在 $e 放的卷"
    done <<<"$vols"
  done
  # 秘密：恰好是角色本來就有的
  same_set "$secrets" "${tmpl_secrets[$role]-}" ||
    err "$at" "秘密要恰好是 $role 本來就有的（lint.sh 的 tmpl_secrets：${tmpl_secrets[$role]:-沒有}）；其他秘密只從依環境的設定 secrets.tsv 給，現在是：${secrets:-沒有}"
  while IFS= read -r ent; do
    [[ -n "$ent" ]] || continue
    [[ -z "${seen_target[${ent##*,target=}]-}" ]] || err "$at" "Secret= 的 target 重複（${ent##*,target=}）"
    seen_target[${ent##*,target=}]=1
    [[ "$ent" != *internal* ]] || err "$at" "Secret=$ent：平常的範本沒有 internal 的秘密（ADR-0006 決策 3）"
  done <<<"$secrets"
  # 環境變數
  for k in "${!E[@]}"; do
    val=${E[$k]}
    [[ "$k" != MR_ADMIN_ADDR || "$val" == 127.0.0.1:* ]] || err "$at" "管理埠 MR_ADMIN_ADDR 只綁 127.0.0.1（/metrics、/debug/pprof 只給容器內），現在是 $val"
    [[ ! "$k" =~ _ADDR$ || "$k" == MR_ADDR || "$k" == MR_ADMIN_ADDR ]] || err "$at" "$k：不開內部端點（範本只有 MR_ADDR 與 MR_ADMIN_ADDR）"
    [[ ! "$k" =~ _PORT$ ]] || err "$at" "$k：範本不寫 _PORT 結尾的變數（內部監聽的埠只來自 vars.tsv，ADR-0006 決策 5）"
    [[ "$link_vars" != *" $k "* ]] || err "$at" "$k：內部連線的設定只來自 vars.tsv（ADR-0006 決策 5），範本不寫"
    [[ ! "$k" =~ ^MR_(OPS|DRILL)_KEY ]] || err "$at" "$k：營運金鑰與演練憑證只經 Secret= 從 secrets.tsv 掛，不寫成 Environment="
    [[ ! "$k" =~ ^MR_TEST_ ]] || err "$at" "$k：不開測試模式、不帶固定種子（只給本機的 L4）"
    [[ "$k" != *INTERNAL* ]] || err "$at" "$k：平常的範本沒有 internal 監聽（ADR-0006 決策 3）"
  done
  if has_prefix "$secrets" "${P}_database_url,"; then
    [[ "${E[PGREQUIREAUTH]-}" == scram-sha-256 ]] || err "$at" "拿資料庫連線字串的單元要設 Environment=PGREQUIREAUTH=scram-sha-256"
  fi
  for pid in $pids; do
    pcu=${pid^^} pcu=${pcu//-/_}
    ! has_prefix "${secrets,,}" "${P,,}_${pid//-/_}_token," || err "$at" "不給平台服務 $pid 的權杖（平台服務不呼叫遊戲）"
    ! has_prefix "$envs_text" "MR_${pcu}_" || err "$at" "不寫 MR_${pcu}_… 變數（平台服務不呼叫遊戲；要給的經依環境的設定）"
    [[ "$secrets" != *",target=MR_${pcu}_"* ]] || err "$at" "秘密不放進 MR_${pcu}_… 變數（平台服務不呼叫遊戲）"
  done
  # 映像與健康檢查：本專案映像沒有 shell，HealthCmd 只收 podman 直接執行的「CMD /app/…」
  [[ -n "$img" ]] || err "$at" "沒有 Image"
  if [[ "$entry" == /app/* ]]; then
    [[ "$img" == __IMAGE__ ]] || err "$at" "Entrypoint 在 /app/ 底下的單元用專案的映像 Image=__IMAGE__"
    [[ -z "$hc" || "$hc" == "CMD /app/"* ]] || err "$at" "HealthCmd 要寫成「CMD /app/…」（podman 只有這個寫法直接執行，映像沒有 shell）"
  fi
  # 部署版本與環境
  if [[ "$kind" == game || ("$kind" == platform && "$build_units" == *" $s "*) ]] && [[ -n "$tmplunit" ]]; then
    [[ "${E[MR_BUILD_VERSION]-}" == __BUILD__ ]] || err "$at" "要有 Environment=MR_BUILD_VERSION=__BUILD__（服務回報的部署版本，裁決 D-2026-12-11-D-01）"
  else
    [[ -z "${E[MR_BUILD_VERSION]+x}" ]] || err "$at" "MR_BUILD_VERSION 只給遊戲與${build_units}的範本單元"
  fi
  if [[ "$kind" == platform && "$stage_units" == *" $s "* ]]; then
    [[ "${E[MR_STAGE]-}" == __STAGE__ ]] || err "$at" "要有 Environment=MR_STAGE=__STAGE__（後台靠它選跑法）"
  else
    [[ -z "${E[MR_STAGE]+x}" ]] || err "$at" "範本的 MR_STAGE 只給${stage_units}的單元（別的服務只從 vars.tsv 拿）"
  fi
  # 掛 edge 的對外服務
  if [[ -n "$edge" ]]; then
    [[ -n "$tmplunit" ]] || err "$at" "掛 edge.network 的對外服務要用範本單元（<名稱>@.container，a/b 位子）"
    [[ -n "$hc" ]] || err "$at" "對外服務要有 HealthCmd"
    [[ "$img" == __IMAGE__ ]] || err "$at" "對外服務用專案的映像 Image=__IMAGE__（現在是 $img）"
    [[ "$entry" == "/app/$s/server" ]] || err "$at" "對外服務的 Entrypoint 要是 /app/$s/server（照服務名稱；現在是 ${entry:-沒設}）"
    [[ "${R[Container:Notify]-}" == healthy ]] || err "$at" "對外服務要設 Notify=healthy（健康了才算啟動完成，平台才停舊位子）"
    [[ "${E[MR_TRUSTED_PROXIES]-}" == "$EDGE_CADDY_IP" ]] || err "$at" "MR_TRUSTED_PROXIES 要是 edge-caddy 的固定位址 $EDGE_CADDY_IP（驗收 E4）"
    shutdown=120 ms=${E[MR_SHUTDOWN_TIMEOUT_MS]-}
    [[ "$ms" =~ ^[0-9]{1,9}$ ]] && shutdown=$(((10#$ms + 999) / 1000))
    st=${R[Container:StopTimeout]-} ts=${R[Service:TimeoutStopSec]-}
    if ! [[ "$st" =~ ^[0-9]{1,9}$ ]] || ((10#$st <= shutdown)); then
      err "$at" "StopTimeout（${st:-沒設}）要大於伺服器的關機總期限 $shutdown 秒，進行中的局才打得完"
    elif ! [[ "$ts" =~ ^[0-9]{1,9}$ ]] || ((10#$ts <= 10#$st)); then
      err "$at" "[Service] TimeoutStopSec（${ts:-沒設}）要大於 StopTimeout（$st），systemd 才不會先把容器砍掉"
    fi
  fi
  # 平台服務自己的單元
  if [[ "$kind" == platform && -n "$tmplunit" ]]; then
    while IFS= read -r ent; do [[ -z "$ent" || "$ent" == edge.network* ]] || err "$at" "Network=$ent：平台服務的單元只加入 edge.network"; done <<<"$nets"
    for k in Container:Exec Unit:Requires Unit:After; do
      [[ -z "${R[$k]-}" ]] || err "$at" "平台服務的單元不收 ${k#*:}="
    done
    for k in "${!E[@]}"; do
      [[ " ${plat_env[$s]-} " == *" $k "* ]] || err "$at" "Environment=$k：平台服務的單元只收範本的變數（lint.sh 的 plat_env：${plat_env[$s]:-沒有}）"
      [[ "${E[$k]}" != *://* ]] || err "$at" "Environment=$k=${E[$k]}：平台服務的單元不帶網址"
    done
    local want_vol=''
    [[ -n "${plat_volume[$s]-}" ]] && want_vol="$P-x-$s.volume:${plat_volume[$s]}"
    [[ "$vols" == "$want_vol" ]] || err "$at" "Volume=：平台服務的單元只掛自己的卷（${want_vol:-不掛，lint.sh 的 plat_volume 沒列}）"
    [[ -z "$want_vol" || "${E[MR_STATE_DIR]-}" == "${plat_volume[$s]}" ]] || err "$at" "要有 Environment=MR_STATE_DIR=${plat_volume[$s]}（指到卷的掛載點）"
  fi
  # 別的服務的卷（平台服務自己的卷只給它自己掛）
  for pid in "${!plat_volume[@]}"; do
    [[ "$pid" == "$s" ]] || ! has_prefix "$vols" "$P-x-$pid.volume:" || err "$at" "平台服務 $pid 的卷只給它自己的單元掛"
  done
}

# 範本只用認得的佔位（換不掉的會原樣留在部署包裡）
placeholders() { # placeholders <標籤> <範本實例> <認得的佔位…>
  local at=$1 f=$2 left
  shift 2
  left=$(sed -e 's/__PROJECT___/X_/g' "$f")
  for p in "$@"; do left=${left//"$p"/}; done
  if grep -qE '__[A-Z]' <<<"$left"; then err "$at" "有不認得的佔位：$(grep -oE '__[A-Z][A-Z_]*__' <<<"$left" | sort -u | tr '\n' ' ')"; fi
}

i=0
while IFS=$'\t' read -r env s path tmpl; do
  [[ -n "$s" ]] || continue
  i=$((i + 1))
  at="$tmpl（$env $s $path）"
  src="$tdir/$tmpl"
  f="$tmp/$i"
  # 服務名稱已由 files.sh 驗過（小寫英數與連字號），可以直接放進 sed
  LC_ALL=C sed "s/__GAME__/$s/g" "$src" >"$f" || { err "$at" "讀不到範本"; continue; }
  [[ -z "$(tail -c 1 "$src")" ]] || err "$at" "最後一行要以換行結尾"
  if [[ "$path" == quadlet/* ]] && ! LC_ALL=C perl -ne 'exit 1 if /[\x00-\x09\x0b-\x1f\x7f]/' "$src"; then
    err "$at" "含控制字元（換行以外，tab、CR、NUL 也算）：單元範本不用"
  fi
  if [[ "$path" == backup.sh ]]; then
    [[ -x "$src" ]] || err "$at" "backup.sh 的範本要可執行（平台以 root 直接執行它）"
  else
    [[ ! -x "$src" ]] || err "$at" "只有 backup.sh 的範本可執行"
  fi
  ! awk '!/^[[:space:]]*#/ && /MR_TEST_|PublishPort/ { f = 1 } END { exit !f }' "$f" || err "$at" "不開測試模式、不帶固定種子、不寫 PublishPort（對外只經 edge-caddy）"
  envs=$env
  [[ "$env" == '*' ]] && envs="next prod"
  case "$path" in
    quadlet/*)
      placeholders "$at" "$f" __PROJECT__ __IMAGE__ __BUILD__ __STAGE__ __PER_ENV__
      lint_unit "$at" "$f" "$path" "$s" "$envs" ;;
    site.caddy) placeholders "$at" "$f" __PROJECT__ __DOMAIN__ __GAME_BLOCKS__ __GAME_PREFIXES__ __LOBBY_HTML__ ;;
    *) placeholders "$at" "$f" __PROJECT__ ;;
  esac
done <<<"$rows"
f="$tmp/site-block"
cp "$tdir/game/site.caddy" "$f" && placeholders "game/site.caddy" "$f" __GAME__ __GAME_COOKIE__ __PROJECT__ __DOMAIN__

# 範本與依環境的表合起來（BW2）：表上有列的服務在那個環境恰好一份範本有 __PER_ENV__；表給的不和那份範本已經寫的重複、不給不該有的變數與秘密
for e in next prod; do
  for s in $(cut -f2 <<<"$rows" | sort -u); do
    [[ -n "$s" ]] || continue
    lines=$(awk -F'\t' -v e="$e" -v s="$s" '$1 == e && $2 == s { print $3 }' <<<"$per_env")
    holders=()
    while IFS=$'\t' read -r path tmpl; do
      grep -qx '__PER_ENV__' "$tdir/$tmpl" && holders+=("$tmpl")
    done < <(awk -F'\t' -v e="$e" -v s="$s" '($1 == e || $1 == "*") && $2 == s { print $3 "\t" $4 }' <<<"$rows")
    ((${#holders[@]} <= 1)) || err "$s（$e）" "只能有一份範本有 __PER_ENV__（現在是 ${holders[*]}），表上的行才不會放兩次"
    if [[ "$no_per_env" == *" $s "* ]]; then
      ((${#holders[@]} == 0)) || err "$s（$e）" "$s 手上不放鑰匙：範本不留 __PER_ENV__（現在是 ${holders[*]}；lint.sh 的 no_per_env）"
      [[ -z "$lines" ]] || err "$s（$e）" "依環境的設定（secrets.tsv、vars.tsv）不給 $s 任何一列（手上不放鑰匙，lint.sh 的 no_per_env）"
      continue
    fi
    [[ -n "$lines" ]] || continue
    if ((${#holders[@]} != 1)); then
      err "$s（$e）" "依環境的設定（secrets.tsv、vars.tsv）有 $s 在 $e 的列，它的單元範本卻沒有單獨一行的 __PER_ENV__（表上的行會放不進去）"
      continue
    fi
    have=$(sed -e "s/__GAME__/$s/g" "$tdir/${holders[0]}" | sed -nE 's/^Environment=([A-Z][A-Z0-9_]*)=.*/var \1/p; s/^Secret=.*,type=env,target=(.*)$/var \1/p; s/^Secret=.*,type=mount,target=(.*)$/file \1/p')
    while IFS= read -r l; do
      case "$l" in
        Environment=*) k=${l#Environment=} k=${k%%=*} kk="var $k" ;;
        Secret=*,type=env,target=*) k=${l##*target=} kk="var $k" ;;
        Secret=*,type=mount,uid=65532,gid=65532,mode=0400,target=*) k=${l##*target=} kk="file $k" ;;
        *) err "$s（$e）" "依環境的設定產生了認不得的行：$l"; continue ;;
      esac
      ! grep -qxF "$kk" <<<"$have" || err "$s（$e）" "依環境的設定給的 $k 和範本 ${holders[0]} 已經寫的重複（一個變數、一個檔只有一個來源）"
      if [[ "$kk" == var* ]]; then
        [[ ! "$k" =~ ^MR_TEST_ ]] || err "$s（$e）" "依環境的設定不給 $k（不開測試模式、不帶固定種子）"
        [[ ! "$k" =~ _ADDR$ ]] || err "$s（$e）" "依環境的設定不給 $k（_ADDR 結尾的位址只寫在範本，管理埠只綁 127.0.0.1）"
        [[ "$k" != *INTERNAL* ]] || err "$s（$e）" "依環境的設定不給 $k（平常沒有 internal 監聽，ADR-0006 決策 3）"
      fi
      if [[ "$l" == Secret=* ]]; then
        n=${l#Secret=p_} n=${n%%,*}
        [[ "$n" != *internal* ]] || err "$s（$e）" "依環境的設定不給秘密 $n（平常沒有 internal 的秘密，ADR-0006 決策 3）"
      fi
    done <<<"$lines"
  done
done

if ((bad)); then
  echo "範本檢查：有不合的項目"
  exit 1
fi
echo "範本檢查：選法表的 $i 列範本與依環境的設定都合規則"
