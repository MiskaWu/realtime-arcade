#!/usr/bin/env bash
# 選法表的檔案部分（deploy/bundle/files.tsv，ADR-0006 決策 4）：哪個服務在哪個環境放哪些檔、每個檔用哪一份範本。欄位的意思寫在表的開頭。
# 每次先驗整張表，任何一列不合就失敗，不猜。
# 用法：files.sh list <next|prod> <服務>   這個服務在這個環境放的檔，一行一個「<部署包裡的檔>\t<範本>」（照表的順序；範本是表所在目錄底下的路徑）
#       files.sh rows                       整張表，一行一列「<環境>\t<服務>\t<部署包裡的檔>\t<範本>」（環境照寫，* 不展開）
#       files.sh dir                        範本所在的目錄（表所在的目錄）
#       files.sh check                      只驗表
# 表可用 FILES_TABLE 換成別的檔（測試用）；範本照表所在的目錄找。服務認不認得問 deploy/ci/services.sh kind。
# 表本身的規則：
#   - 恰好 4 欄；環境是 next、prod 或 *；服務是認得的遊戲或平台服務
#   - 部署包裡的檔合平台的版面：quadlet/__PROJECT__.network、quadlet/__PROJECT__-<小寫英數與連字號>[@].container|.volume、
#     site.caddy、backup.sh（範本產生的就這幾種；名稱與服務怎麼對應是範本測試 lint.sh 的事）
#   - 範本是表所在目錄底下的一般檔：路徑每段不以 . 開頭、沒有 ..，整條路徑沒有符號連結
#   - 同一個環境裡一個檔只對到一列：* 算兩個環境都有，和指定環境的列重疊也擋
set -uo pipefail
here=$(cd "$(dirname "$0")" && pwd)
root=$(cd "$here/../.." && pwd)
die() { echo "files.sh：$*" >&2; exit 1; }
usage="用法：files.sh list <next|prod> <服務>、files.sh rows、files.sh dir、files.sh check"
table=${FILES_TABLE:-$here/files.tsv}
[[ -f "$table" ]] || die "找不到 ${table#"$root/"}"
tdir=$(cd -P "$(dirname "$table")" && pwd) || die "讀不到 ${table#"$root/"} 所在的目錄"
where=${table#"$root/"}
path_re='^(quadlet/__PROJECT__(\.network|-[a-z0-9]+(-[a-z0-9]+)*@?\.(container|volume))|site\.caddy|backup\.sh)$'
tmpl_re='^[a-z0-9_-]+(/[A-Za-z0-9_@-][A-Za-z0-9_@.-]*)+$'

rows=()
declare -A owner=() kinds=()
n=0
while IFS= read -r line || [[ -n "$line" ]]; do
  n=$((n + 1))
  [[ -z "$line" || "$line" == \#* ]] && continue
  at="$where 第 $n 行"
  tabs=${line//[^$'\t']/}
  ((${#tabs} == 3)) || die "$at：要恰好 4 欄、以 tab 分隔（環境、服務、部署包裡的檔、範本），現在 $((${#tabs} + 1)) 欄"
  IFS=$'\t' read -r env svc path tmpl <<<"$line"
  [[ "$env" == next || "$env" == prod || "$env" == '*' ]] || die "$at：環境只能是 next、prod 或 *，現在是「$env」"
  [[ "$svc" =~ ^[a-z][a-z0-9-]*$ ]] || die "$at：服務名稱只能是小寫英數與連字號：$svc"
  if [[ -z "${kinds[$svc]-}" ]]; then
    kinds[$svc]=$("$root/deploy/ci/services.sh" kind "$svc" 2>&1) || die "$at：${kinds[$svc]}"
  fi
  [[ "$path" =~ $path_re ]] ||
    die "$at：部署包裡的檔只收平台的版面（quadlet/__PROJECT__.network、quadlet/__PROJECT__-<名稱>[@].container|.volume、site.caddy、backup.sh）：$path"
  [[ "$tmpl" =~ $tmpl_re && "/$tmpl/" != */../* ]] || die "$at：範本要是表所在目錄底下的相對路徑（每段不以 . 開頭）：$tmpl"
  f="$tdir/$tmpl"
  [[ -f "$f" && ! -L "$f" ]] || die "$at：範本 $tmpl 不存在或不是一般檔"
  real=$(cd -P "$(dirname "$f")" && pwd) || die "$at：讀不到範本 $tmpl 所在的目錄"
  [[ "$real/${f##*/}" == "$tdir/$tmpl" ]] || die "$at：範本 $tmpl 的路徑經過符號連結（範本只收表所在目錄底下的一般檔）"
  envs=("$env")
  [[ "$env" == '*' ]] && envs=(next prod)
  for e in "${envs[@]}"; do
    [[ -z "${owner[$e/$path]-}" ]] || die "$at：$e 環境的 $path 已經由 ${owner[$e/$path]} 決定（同一個環境裡一個檔只對到一列）"
    owner[$e/$path]=$at
  done
  rows+=("$env"$'\t'"$svc"$'\t'"$path"$'\t'"$tmpl")
done <"$table"

case "${1-}:$#" in
  list:3)
    [[ "$2" == next || "$2" == prod ]] || die "環境只能是 next 或 prod，現在是「$2」"
    for r in "${rows[@]}"; do
      IFS=$'\t' read -r env svc path tmpl <<<"$r"
      [[ ("$env" == "$2" || "$env" == '*') && "$svc" == "$3" ]] && printf '%s\t%s\n' "$path" "$tmpl"
    done
    exit 0
    ;;
  rows:1) printf '%s\n' "${rows[@]}" ;;
  dir:1) echo "$tdir" ;;
  check:1) ;;
  *) die "$usage" ;;
esac
