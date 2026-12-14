#!/usr/bin/env bash
# 依環境的單元設定：只在某個環境、只給某個服務的秘密（deploy/bundle/secrets.tsv）與環境變數（deploy/bundle/vars.tsv），
# 欄位的意思寫在各表的開頭。每次先驗兩張表，任何一列不合就失敗，不猜。
# 用法：per-env.sh lines <next|prod> <服務> <專案>   這個服務在這個環境的單元要多的幾行，一行一個（build.sh 換掉範本的 __PER_ENV__，check.sh 核對）：
#                                                    先是秘密 Secret=<專案>_<秘密名稱>,type=<掛法>,target=<目標>，mount 有路徑變數時再一行
#                                                    Environment=<路徑變數>=/run/secrets/<目標>；再是變數 Environment=<變數>=<值>
#                                                    （值裡的 __PROJECT__ 換成專案名稱）；沒有就什麼都不印
#       per-env.sh keys <服務>                      表上這個服務的每一列給了什麼（不分環境），一行一個、欄位以 tab 分隔：
#                                                    環境、secret 與秘密名稱，或環境、var 與變數名（路徑變數與 vars.tsv 的變數）
#       per-env.sh check                            只驗表
# 表可用 SECRETS_TABLE、VARS_TABLE 換成別的檔（測試用）。服務認不認得問 deploy/ci/services.sh kind。
# 表本身的規則（每一條都在這裡擋，build.sh 不產生）：
#   - 正式環境的列一律不收，兩張表都一樣（ADR-0006 決策 5：平台修好前正式站沒有到遊戲的連線；要給正式站任何依環境的秘密或變數，先另開決策）。
#     不用名稱判斷（svc_ 開頭、_PORT 結尾）：改名、掛到同一個檔或給別的變數（MR_STAGE、MR_EDGE_NET、MR_SLOT）就繞過去
#   - 內部連線憑據每個服務只掛自己那一份（svc_<服務>，連字號換成底線），掛成檔案（ADR-0006 決策 10）
#   - 有 _PORT 變數（自己開內部監聽，或連別人的監聽）的服務，在同一個環境要掛自己的內部連線憑據
#   - GM 連一款遊戲的埠（gm 的 MR_GM_<遊戲>_PORT）和那款的 GM 監聽（<遊戲> 的 MR_GM_PORT）在同一個環境成對、值相同
set -uo pipefail
here=$(cd "$(dirname "$0")" && pwd)
root=$(cd "$here/../.." && pwd)
die() { echo "per-env.sh：$*" >&2; exit 1; }
usage="用法：per-env.sh lines <next|prod> <服務> <專案>、per-env.sh keys <服務>、per-env.sh check"
stable=${SECRETS_TABLE:-$here/secrets.tsv}
vtable=${VARS_TABLE:-$here/vars.tsv}
word_re='^[a-z0-9]+(_[a-z0-9]+)*$' # 秘密名稱與檔名：小寫英數，以單一底線分隔（沒有 __，不會變成範本的佔位符）
var_re='^[A-Z][A-Z0-9_]*$'
mr_re='^MR_[A-Z0-9_]+$'
val_re='^([A-Za-z0-9./-]|%i|__PROJECT__)+$' # 變數的值：不加引號、沒有空白與 $、% 只收 %i（位子），__PROJECT__ 是唯一的佔位
prod_refused='正式環境不收依環境的設定（ADR-0006 決策 5：平台修好前正式站沒有到遊戲的連線；要給正式站任何秘密或變數，先另開決策）'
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
  [[ "$env" != prod ]] || die "$at：$prod_refused"
  known "$at" "$svc"
  [[ "$name" =~ $word_re ]] || die "$at：秘密名稱只收小寫英數、以單一底線分隔（平台建的 podman secret 是 <專案>_<名稱>）：$name"
  case $mode in
    env) [[ "$target" =~ $var_re ]] || die "$at：env 的目標是變數名（大寫英數與底線）：$target"
      [[ "$var" == - ]] || die "$at：路徑變數只給 mount（env 的值直接放進目標那個變數），這一列寫「-」" ;;
    mount) [[ "$target" =~ $word_re ]] || die "$at：mount 的目標是 /run/secrets/ 底下的檔名（小寫英數、以單一底線分隔），不是路徑：$target"
      [[ "$var" == - || "$var" =~ $mr_re ]] || die "$at：路徑變數要是 MR_ 開頭的變數名，不用就寫「-」：$var" ;;
    *) die "$at：掛法只能是 env 或 mount，現在是「$mode」" ;;
  esac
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
  [[ "$env" != prod ]] || die "$at：$prod_refused"
  known "$at" "$svc"
  [[ "$var" =~ $mr_re ]] || die "$at：變數名要是 MR_ 開頭、大寫英數與底線：$var"
  [[ "$value" =~ $val_re ]] || die "$at：值只收英數、. / -、%i（位子）與 __PROJECT__（專案名稱），不加引號、沒有空白與網址：$value"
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

case "${1-}:$#" in
  lines:4)
    [[ "$2" == next || "$2" == prod ]] || die "環境只能是 next 或 prod，現在是「$2」"
    [[ "$4" =~ ^[a-z][a-z0-9-]*$ ]] || die "專案名稱只能是小寫英數與連字號：$4"
    for r in "${srows[@]}"; do
      IFS=$'\t' read -r env svc name mode target var <<<"$r"
      [[ "$env" == "$2" && "$svc" == "$3" ]] || continue
      echo "Secret=$4_$name,type=$mode,target=$target"
      if [[ "$var" != - ]]; then echo "Environment=$var=/run/secrets/$target"; fi
    done
    for r in "${vrows[@]}"; do
      IFS=$'\t' read -r env svc var value <<<"$r"
      [[ "$env" == "$2" && "$svc" == "$3" ]] || continue
      echo "Environment=$var=${value//__PROJECT__/"$4"}"
    done
    ;;
  keys:2)
    for r in "${srows[@]}"; do
      IFS=$'\t' read -r env svc name _ _ var <<<"$r"
      [[ "$svc" == "$2" ]] || continue
      printf '%s\tsecret\t%s\n' "$env" "$name"
      if [[ "$var" != - ]]; then printf '%s\tvar\t%s\n' "$env" "$var"; fi
    done
    for r in "${vrows[@]}"; do
      IFS=$'\t' read -r env svc var _ <<<"$r"
      if [[ "$svc" == "$2" ]]; then printf '%s\tvar\t%s\n' "$env" "$var"; fi
    done
    ;;
  check:1) ;;
  *) die "$usage" ;;
esac
