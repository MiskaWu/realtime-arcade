#!/usr/bin/env bash
# 這個環境放哪些遊戲。部署包收哪幾款、L6 打哪些網址都問這一支，兩邊不會分岔。
# 用法：games.sh <next|prod> list             要放的遊戲，以空白分隔
#       games.sh <next|prod> urls <網域>      同上，寫成 L6 要的「<遊戲>=https://<網域>/<遊戲>/」
#       games.sh <next|prod> skipped          宣告了 server、這個環境卻不放的遊戲（L6 的 L6_SKIP），沒有就印空行
#       games.sh released                     上架清單列了的遊戲（大廳用它決定標不標「預覽版」），沒有上架清單就印空行
# 兩個環境都只從宣告了 server 的遊戲裡挑（make print-games CAPS=server，和映像同一個來源）：
#   next  扣掉 deploy/next-skip-games.txt 裡暫時不放的
#   prod  只要 release/manifest.json 列了的：沒上架的遊戲不會出現在正式環境
# 清單裡一定要有 memory-rush：資料庫、遷移、備份是它的。任何一項對不上就失敗，不猜。
set -uo pipefail
root=$(cd "$(dirname "$0")/../.." && pwd)
die() { echo "games.sh：$*" >&2; exit 1; }
usage="用法：games.sh <next|prod> <list|urls <網域>|skipped> 或 games.sh released"
manifest=release/manifest.json
# manifest_ids：上架清單的遊戲，一行一個（項目可以是字串或帶 id 的物件）
manifest_ids() {
  local ids g
  ids=$(jq -r '.games[] | if type == "object" then .id else . end' "$root/$manifest") || die "讀不懂 $manifest"
  while IFS= read -r g; do
    [[ -z "$g" || "$g" =~ ^[a-z][a-z0-9-]*$ ]] || die "$manifest 的遊戲名稱只能是小寫英數與連字號：$g"
  done <<<"$ids"
  sed '/^$/d' <<<"$ids"
}
if [[ "${1-}" == released ]]; then
  (($# == 1)) || die "$usage"
  if [[ -f "$root/$manifest" ]]; then
    ids=$(manifest_ids) || exit 1
    mapfile -t rel <<<"$ids"
    echo "${rel[*]}"
  else
    echo
  fi
  exit 0
fi
where=${1-} what=${2-}
case "$where:$what:$#" in next:list:2 | prod:list:2 | next:skipped:2 | prod:skipped:2 | next:urls:3 | prod:urls:3) ;; *) die "$usage" ;; esac

# 從 make 呼叫時不讓 GAME 與命令列變數把宣告縮小（同 l6.sh）
line=$(env -u GAME -u MAKEFLAGS make -s --no-print-directory -C "$root" print-games CAPS=server) || die "讀不到能力宣告（make print-games CAPS=server 失敗）"
read -r -a declared <<<"$line"
((${#declared[@]})) || die "能力宣告是空的：沒有任何遊戲宣告 server"
has() { local x=$1 y; shift; for y in "$@"; do [[ "$x" == "$y" ]] && return 0; done; return 1; }

picked=() listed=()
case $where in
  next)
    file=deploy/next-skip-games.txt
    [[ -f "$root/$file" ]] || die "找不到 $file"
    mapfile -t listed < <(sed 's/#.*//' "$root/$file" | tr -s '[:space:]' '\n' | sed '/^$/d')
    for g in "${listed[@]}"; do has "$g" "${declared[@]}" || die "$file 寫了「$g」，它沒有宣告 server（宣告了的：${declared[*]}）"; done
    for g in "${declared[@]}"; do has "$g" "${listed[@]}" || picked+=("$g"); done
    ;;
  prod)
    file=$manifest
    [[ -f "$root/$file" ]] || die "找不到 $file（上架清單）"
    ids=$(manifest_ids) || exit 1
    mapfile -t listed < <(sed '/^$/d' <<<"$ids")
    for g in "${listed[@]}"; do has "$g" "${declared[@]}" || die "$file 列了「$g」，它沒有宣告 server（宣告了的：${declared[*]}）"; done
    for g in "${declared[@]}"; do has "$g" "${listed[@]}" && picked+=("$g"); done
    ;;
esac
has memory-rush "${picked[@]}" || die "$where 的遊戲清單一定要有 memory-rush（資料庫、遷移、備份是它的），照 $file 算出來是「${picked[*]}」"

out=()
case $what in
  list) out=("${picked[@]}") ;;
  skipped) for g in "${declared[@]}"; do has "$g" "${picked[@]}" || out+=("$g"); done ;;
  urls)
    [[ "$3" =~ ^[a-z0-9]([a-z0-9-]*[a-z0-9])?(\.[a-z0-9]([a-z0-9-]*[a-z0-9])?)+$ ]] || die "網域不合法：$3"
    for g in "${picked[@]}"; do out+=("$g=https://$3/$g/"); done
    ;;
esac
echo "${out[*]}"
