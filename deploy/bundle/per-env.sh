#!/usr/bin/env bash
# 依環境的單元設定：只在某個環境、只給某個服務的秘密（deploy/bundle/secrets.tsv）與環境變數（deploy/bundle/vars.tsv），
# 欄位的意思寫在各表的開頭。每次先驗兩張表，任何一列不合就失敗，不猜。
# 用法：per-env.sh lines <next|prod> <服務> <專案>   這個服務在這個環境的單元要多的幾行，一行一個（build.sh 換掉範本的 __PER_ENV__）：
#                                                    先是秘密 Secret=<專案>_<秘密名稱>,type=<掛法>,target=<目標>（mount 在 target 前多 uid、gid、mode，見 mount_opts），mount 有路徑變數時再一行
#                                                    Environment=<路徑變數>=/run/secrets/<目標>；再是變數 Environment=<變數>=<值>
#                                                    （值裡的 __PROJECT__ 換成專案名稱）；沒有就什麼都不印
#       per-env.sh all <專案>                       每個環境、每個服務要多的行，一行一個「<環境>\t<服務>\t<行>」（範本檢查 lint.sh 用）
#       per-env.sh check                            只驗表
# 表可用 SECRETS_TABLE、VARS_TABLE 換成別的檔（測試用）。服務認不認得問 deploy/ci/services.sh kind。
# 表本身的規則（每一條都在這裡擋，build.sh 不產生）：
#   - 正式環境的列只收 prod_rows 寫的那幾種（營運後台的統計連線與演練憑證，ADR-0006 決策 5、裁決 D-2026-12-18-D-01），除了遊戲代號逐字相同才收；
#     其他一律擋，包括 GM 的每一列與 MR_STAGE，要給正式站別的先另開決策、在 prod_rows 加一種。
#     不用名稱判斷（svc_ 開頭、_PORT 結尾）：改名、掛到同一個檔或給別的變數（MR_STAGE、MR_EDGE_NET、MR_SLOT）就繞過去
#   - 內部連線憑據每個服務只掛自己那一份（svc_<服務>，連字號換成底線），掛成檔案（ADR-0006 決策 10）
#   - 有 _PORT 變數（自己開內部監聽，或連別人的監聽）的服務，在同一個環境要掛自己的內部連線憑據
#   - GM 連一款遊戲的埠（gm 的 MR_GM_<遊戲>_PORT）和那款的 GM 監聽（<遊戲> 的 MR_GM_PORT）在同一個環境成對、值相同
#   - 營運後台的統計連線：營運金鑰 ops_key_<遊戲> 放進環境變數；自己的放 MR_OPS_KEY，別款的只給 backoffice、放 MR_OPS_KEY_<遊戲>，
#     那款要開統計監聽、backoffice 要掛自己的內部連線憑據；MR_OPS_KEY 開頭的變數只來自 ops_key_ 秘密、不寫進 vars.tsv；
#     MR_STATS_PORT 只給遊戲，開了就要掛自己的營運金鑰、backoffice 也要掛它的
#   - 範本本來就有的秘密（tmpl_names，和範本檢查 lint.sh 的 tmpl_secrets 同一組名稱，lint.test.sh 綁住）不進表：
#     表上再給一次會變成兩個來源，範本的綁法（哪個單元、哪個變數）就被繞過
#   - 演練憑證：drill_key_<遊戲> 只給那款遊戲自己、放進環境變數 MR_DRILL_KEY；MR_DRILL_KEY 開頭的變數只來自 drill_key_ 秘密、不寫進 vars.tsv
set -uo pipefail
here=$(cd "$(dirname "$0")" && pwd)
root=$(cd "$here/../.." && pwd)
die() { echo "per-env.sh：$*" >&2; exit 1; }
usage="用法：per-env.sh lines <next|prod> <服務> <專案>、per-env.sh all <專案>、per-env.sh check"
stable=${SECRETS_TABLE:-$here/secrets.tsv}
vtable=${VARS_TABLE:-$here/vars.tsv}
word_re='^[a-z0-9]+(_[a-z0-9]+)*$' # 秘密名稱與檔名：小寫英數，以單一底線分隔（沒有 __，不會變成範本的佔位符）
var_re='^[A-Z][A-Z0-9_]*$'
mr_re='^MR_[A-Z0-9_]+$'
val_re='^([A-Za-z0-9./-]|%i|__PROJECT__)+$' # 變數的值：不加引號、沒有空白與 $、% 只收 %i（位子），__PROJECT__ 是唯一的佔位
# 正式環境收的列，一種一行：誰、後面照表的欄位（秘密：秘密名稱、掛法、目標、路徑變數；變數：變數、值），以 | 分隔。
# 誰是 game（任何一款遊戲）或平台服務的代號；{g}、{G} 是遊戲代號（連字號換底線）的小寫、大寫，營運後台的取自 ops_key_<遊戲>
prod_rows=(
  'game|svc_{g}|mount|svc|-'
  'game|ops_key_{g}|env|MR_OPS_KEY|-'
  'game|drill_key_{g}|env|MR_DRILL_KEY|-'
  'game|MR_STATS_PORT|9100'
  'game|MR_PROJECT|__PROJECT__'
  'game|MR_EDGE_NET|172.30.0.0/24'
  'game|MR_SLOT|%i'
  'backoffice|svc_backoffice|mount|svc|-'
  'backoffice|ops_key_{g}|env|MR_OPS_KEY_{G}|-'
)
for t in "$stable" "$vtable"; do [[ -f "$t" ]] || die "找不到 ${t#"$root/"}"; done

srows=() vrows=()
declare -A seen=() kinds=() vals=()
# known <在哪> <服務>：服務認得（遊戲或平台服務），不認得就失敗
known() {
  [[ "$2" =~ ^[a-z][a-z0-9-]*$ ]] || die "$1：服務名稱只能是小寫英數與連字號：$2"
  if [[ -z "${kinds[$2]-}" ]]; then
    kinds[$2]=$("$root/deploy/ci/services.sh" kind "$2" 2>&1) || die "$1：${kinds[$2]}"
  fi
}
# prod_ok <在哪> <服務> <其餘各欄，以 | 分隔>：正式環境的這一列是 prod_rows 的一種才往下走
prod_ok() {
  local who=$2 g=${2//-/_} r
  [[ "${kinds[$2]}" != game ]] || who=game
  if [[ "$who" == backoffice && "$3" =~ ^ops_key_([a-z0-9_]+)\| ]]; then g=${BASH_REMATCH[1]}; fi
  for r in "${prod_rows[@]}"; do
    r=${r//'{g}'/$g}
    [[ "$who|$3" != "${r//'{G}'/${g^^}}" ]] || return 0
  done
  die "$1：正式環境不收這一列（$2 ${3//|/ }）：只收營運後台的統計連線與演練憑證，寫法逐字照 prod_rows（ADR-0006 決策 5）；GM 與其他依環境的設定要先另開決策"
}
# own_var <在哪> <環境> <服務> <變數>：同一個服務在同一個環境，一個變數只有一個來源（秘密的目標、路徑變數、vars.tsv 的一列）
own_var() {
  [[ -z "${seen[$2/$3/var/$4]-}" ]] || die "$1：$3 在 $2 的變數 $4 有兩個來源（${seen[$2/$3/var/$4]}）"
  seen[$2/$3/var/$4]=$1
}

where=${stable#"$root/"}
n=0
while IFS= read -r line || [[ -n "$line" ]]; do
  n=$((n + 1))
  [[ -z "$line" || "$line" == \#* ]] && continue
  at="$where 第 $n 行"
  tabs=${line//[^$'\t']/}
  ((${#tabs} == 5)) || die "$at：要恰好 6 欄、以 tab 分隔（環境、服務、秘密名稱、掛法、目標、路徑變數），現在 $((${#tabs} + 1)) 欄"
  IFS=$'\t' read -r env svc name mode target var <<<"$line"
  [[ "$env" == next || "$env" == prod ]] || die "$at：環境只能是 next 或 prod，現在是「$env」"
  known "$at" "$svc"
  [[ "$name" =~ $word_re ]] || die "$at：秘密名稱只收小寫英數、以單一底線分隔（平台建的 podman secret 是 <專案>_<名稱>）：$name"
  case $mode in
    env) [[ "$target" =~ $var_re ]] || die "$at：env 的目標是變數名（大寫英數與底線）：$target"
      [[ "$var" == - ]] || die "$at：路徑變數只給 mount（env 的值直接放進目標那個變數），這一列寫「-」" ;;
    mount) [[ "$target" =~ $word_re ]] || die "$at：mount 的目標是 /run/secrets/ 底下的檔名（小寫英數、以單一底線分隔），不是路徑：$target"
      [[ "$var" == - || "$var" =~ $mr_re ]] || die "$at：路徑變數要是 MR_ 開頭的變數名，不用就寫「-」：$var" ;;
    *) die "$at：掛法只能是 env 或 mount，現在是「$mode」" ;;
  esac
  [[ "$env" != prod ]] || prod_ok "$at" "$svc" "$name|$mode|$target|$var"
  if [[ "$name" == svc_* ]]; then
    [[ "$name" == "svc_${svc//-/_}" ]] || die "$at：內部連線憑據每個服務只掛自己那一份（$svc 的是 svc_${svc//-/_}，ADR-0006 決策 10）：$name"
    [[ "$mode" == mount ]] || die "$at：內部連線憑據掛成檔案（mount，ADR-0006 決策 10），不放進環境變數"
  fi
  [[ -z "${seen[$env/$svc/name/$name]-}" ]] || die "$at：$svc 在 $env 的秘密 $name 寫了兩次（${seen[$env/$svc/name/$name]}）"
  seen[$env/$svc/name/$name]=$at
  if [[ "$mode" == mount ]]; then
    [[ -z "${seen[$env/$svc/file/$target]-}" ]] || die "$at：$svc 在 $env 有兩個秘密掛到同一個檔（目標 $target，${seen[$env/$svc/file/$target]}）"
    seen[$env/$svc/file/$target]=$at
  fi
  if [[ "$mode" == env ]]; then own_var "$at" "$env" "$svc" "$target"; fi
  if [[ "$var" != - ]]; then own_var "$at" "$env" "$svc" "$var"; fi
  srows+=("$env"$'\t'"$svc"$'\t'"$name"$'\t'"$mode"$'\t'"$target"$'\t'"$var")
done <"$stable"

where=${vtable#"$root/"}
n=0
while IFS= read -r line || [[ -n "$line" ]]; do
  n=$((n + 1))
  [[ -z "$line" || "$line" == \#* ]] && continue
  at="$where 第 $n 行"
  tabs=${line//[^$'\t']/}
  ((${#tabs} == 3)) || die "$at：要恰好 4 欄、以 tab 分隔（環境、服務、變數、值），現在 $((${#tabs} + 1)) 欄"
  IFS=$'\t' read -r env svc var value <<<"$line"
  [[ "$env" == next || "$env" == prod ]] || die "$at：環境只能是 next 或 prod，現在是「$env」"
  known "$at" "$svc"
  [[ "$var" =~ $mr_re ]] || die "$at：變數名要是 MR_ 開頭、大寫英數與底線：$var"
  [[ "$value" =~ $val_re ]] || die "$at：值只收英數、. / -、%i（位子）與 __PROJECT__（專案名稱），不加引號、沒有空白與網址：$value"
  [[ "$env" != prod ]] || prod_ok "$at" "$svc" "$var|$value"
  own_var "$at" "$env" "$svc" "$var"
  vals[$env/$svc/$var]=$value
  vrows+=("$env"$'\t'"$svc"$'\t'"$var"$'\t'"$value")
done <"$vtable"

# 跨列的規則：有 _PORT 變數就要有自己的內部連線憑據；GM 連遊戲的埠和那款的 GM 監聽成對
for r in "${vrows[@]}"; do
  IFS=$'\t' read -r env svc var value <<<"$r"
  [[ "$var" == *_PORT ]] || continue
  s="svc_${svc//-/_}"
  [[ -n "${seen[$env/$svc/name/$s]-}" ]] ||
    die "$where：$svc 在 $env 有 $var（內部監聽或連別人的監聽），要在 ${stable#"$root/"} 掛它自己的內部連線憑據 $s"
  if [[ "$svc" == gm && "$var" =~ ^MR_GM_([A-Z0-9_]+)_PORT$ ]]; then
    g=${BASH_REMATCH[1],,}
    g=${g//_/-}
    [[ "${vals[$env/$g/MR_GM_PORT]-}" == "$value" ]] ||
      die "$where：GM 在 $env 連 $g 的埠（$var=$value）要等於 $g 的 GM 監聽（MR_GM_PORT=${vals[$env/$g/MR_GM_PORT]-（沒列）}）"
  elif [[ "$var" == MR_GM_PORT ]]; then
    gv="MR_GM_${svc^^}_PORT"
    gv=${gv//-/_}
    [[ "${vals[$env/gm/$gv]-}" == "$value" ]] ||
      die "$where：$svc 在 $env 開了 GM 監聽（MR_GM_PORT=$value），GM 要用同一個埠連它（gm 的 $gv=${vals[$env/gm/$gv]-（沒列）}）"
  fi
done

# 營運後台的統計連線（ADR-0006；裁決 D-2026-12-15-D-01）：營運金鑰 ops_key_<遊戲> 與統計監聽 MR_STATS_PORT 成對。
# 名稱與目標逐字綁定：改名、掛成檔案、換一個變數名或把金鑰寫進 vars.tsv 都擋（範本檢查 lint.sh 再擋範本裡的秘密：只有角色本來就有的）
stats_client=backoffice # 統計的用戶端：唯一掛別款營運金鑰的服務
for r in "${srows[@]}"; do
  IFS=$'\t' read -r env svc name mode target _ <<<"$r"
  if [[ "$target" =~ ^MR_OPS_KEY($|_) && ! "$name" =~ ^ops_key_ ]]; then
    die "${stable#"$root/"}：$svc 在 $env 的 $target 是營運金鑰的變數，只收 ops_key_<遊戲> 這個秘密（現在是 $name）"
  fi
  [[ "$name" =~ ^ops_key_(.+)$ ]] || continue
  g=${BASH_REMATCH[1]}
  [[ "$mode" == env ]] || die "${stable#"$root/"}：營運金鑰 $name 放進環境變數（env），不掛成檔案（$svc 在 $env）"
  if [[ "$g" == "${svc//-/_}" ]]; then
    [[ "$target" == MR_OPS_KEY ]] || die "${stable#"$root/"}：$svc 自己的營運金鑰放進 MR_OPS_KEY（現在是 $target，$env）"
    continue
  fi
  [[ "$svc" == "$stats_client" ]] ||
    die "${stable#"$root/"}：$svc 掛了 $name：別款的營運金鑰只給統計的用戶端 $stats_client（$env）"
  [[ "$target" == "MR_OPS_KEY_${g^^}" ]] ||
    die "${stable#"$root/"}：$stats_client 的 $name 放進 MR_OPS_KEY_${g^^}（變數名和遊戲對得上；現在是 $target，$env）"
  gid=${g//_/-}
  [[ -n "${vals[$env/$gid/MR_STATS_PORT]-}" ]] ||
    die "${stable#"$root/"}：$stats_client 在 $env 掛了 $gid 的營運金鑰，$gid 卻沒有開統計監聽（vars.tsv 的 MR_STATS_PORT）"
  [[ -n "${seen[$env/$stats_client/name/svc_${stats_client//-/_}]-}" ]] ||
    die "${stable#"$root/"}：$stats_client 在 $env 掛了營運金鑰，要掛自己的內部連線憑據 svc_${stats_client//-/_}"
done
for r in "${vrows[@]}"; do
  IFS=$'\t' read -r env svc var _ <<<"$r"
  [[ ! "$var" =~ ^MR_OPS_KEY($|_) ]] || die "$where：$var 是營運金鑰，只從 ${stable#"$root/"} 掛（秘密），不寫成變數"
  [[ "$var" == MR_STATS_PORT ]] || continue
  [[ "${kinds[$svc]}" == game ]] || die "$where：統計監聽 MR_STATS_PORT 只給遊戲（$svc 不是遊戲）"
  g=${svc//-/_}
  [[ -n "${seen[$env/$svc/name/ops_key_$g]-}" ]] ||
    die "$where：$svc 在 $env 開了統計監聽，要在 ${stable#"$root/"} 掛自己的營運金鑰 ops_key_$g（MR_OPS_KEY）"
  [[ -n "${seen[$env/$stats_client/name/ops_key_$g]-}" ]] ||
    die "$where：$svc 在 $env 開了統計監聽，$stats_client 要掛它的營運金鑰 ops_key_$g（MR_OPS_KEY_${g^^}）"
done

# 範本本來就有的秘密不進表（名稱和 lint.sh 的 tmpl_secrets 一致，lint.test.sh 比對兩邊）
tmpl_names="jwt_secret database_url db_password"
for r in "${srows[@]}"; do
  IFS=$'\t' read -r env svc name _ <<<"$r"
  [[ " $tmpl_names " != *" $name "* ]] || die "${stable#"$root/"}：$name 是範本本來就有的秘密（lint.sh 的 tmpl_secrets），不進依環境的設定（$svc 在 $env）"
done

# 演練憑證（驗收 d-backoffice-real BR14）：遊戲開演練登入用的 MR_DRILL_KEY，名稱與目標逐字綁定，只給那款遊戲自己
for r in "${srows[@]}"; do
  IFS=$'\t' read -r env svc name mode target _ <<<"$r"
  if [[ "$target" =~ ^MR_DRILL_KEY($|_) && ! "$name" =~ ^drill_key_ ]]; then
    die "${stable#"$root/"}：$svc 在 $env 的 $target 是演練憑證的變數，只收 drill_key_<遊戲> 這個秘密（現在是 $name）"
  fi
  [[ "$name" =~ ^drill_key_(.+)$ ]] || continue
  [[ "${kinds[$svc]}" == game ]] || die "${stable#"$root/"}：演練憑證 $name 只給遊戲（$svc 不是遊戲，$env）"
  [[ "${BASH_REMATCH[1]}" == "${svc//-/_}" ]] || die "${stable#"$root/"}：$svc 掛了 $name：演練憑證只給那款遊戲自己（$env）"
  [[ "$mode" == env ]] || die "${stable#"$root/"}：演練憑證 $name 放進環境變數（env），不掛成檔案（$svc 在 $env）"
  [[ "$target" == MR_DRILL_KEY ]] || die "${stable#"$root/"}：$svc 的演練憑證放進 MR_DRILL_KEY（現在是 $target，$env）"
done
for r in "${vrows[@]}"; do
  IFS=$'\t' read -r env svc var _ <<<"$r"
  [[ ! "$var" =~ ^MR_DRILL_KEY($|_) ]] || die "$where：$var 是演練憑證，只從 ${stable#"$root/"} 掛（秘密），不寫成變數"
done

# 掛成檔案的秘密只給容器裡跑服務的使用者讀（#206）：podman 預設 0444，容器裡任何程序都讀得到。
# uid、gid 是映像的 USER（Dockerfile，check.test.sh 核對兩邊相同）；平台的單元檢查收 uid=、gid=、mode=（aws-infra tenant-unit-check）
mount_opts=uid=65532,gid=65532,mode=0400

# emit <環境> <服務> <專案>：這個服務在這個環境的單元要多的幾行（秘密在前、變數在後）
emit() {
  local r env svc name mode target var value opts
  for r in "${srows[@]}"; do
    IFS=$'\t' read -r env svc name mode target var <<<"$r"
    [[ "$env" == "$1" && "$svc" == "$2" ]] || continue
    opts=''
    [[ "$mode" != mount ]] || opts=,$mount_opts
    echo "Secret=$3_$name,type=$mode$opts,target=$target"
    if [[ "$var" != - ]]; then echo "Environment=$var=/run/secrets/$target"; fi
  done
  for r in "${vrows[@]}"; do
    IFS=$'\t' read -r env svc var value <<<"$r"
    [[ "$env" == "$1" && "$svc" == "$2" ]] || continue
    echo "Environment=$var=${value//__PROJECT__/"$3"}"
  done
}

case "${1-}:$#" in
  lines:4)
    [[ "$2" == next || "$2" == prod ]] || die "環境只能是 next 或 prod，現在是「$2」"
    [[ "$4" =~ ^[a-z][a-z0-9-]*$ ]] || die "專案名稱只能是小寫英數與連字號：$4"
    emit "$2" "$3" "$4"
    ;;
  all:2)
    [[ "$2" =~ ^[a-z][a-z0-9-]*$ ]] || die "專案名稱只能是小寫英數與連字號：$2"
    for e in next prod; do
      for s in "${!kinds[@]}"; do emit "$e" "$s" "$2" | sed "s/^/$e\t$s\t/"; done
    done
    ;;
  check:1) ;;
  *) die "$usage" ;;
esac
