#!/usr/bin/env bash
# 這個環境放哪些服務。服務有兩種：遊戲（games/<id>，能力宣告在 games/<id>/game.mk）與平台服務（platform/<id>，例如 GM 後台，
# 宣告在 deploy/services.json）。映像收哪些、部署包放哪些、L6 打哪些網址都問這一支，各處不會分岔：
# 新的服務是加一筆宣告，不是在各腳本加特例。
# 用法：services.sh <next|prod> list             要放的服務（遊戲在前、平台服務在後），以空白分隔；部署包收這些
#       services.sh <next|prod> games            只要遊戲；services.sh <next|prod> platform 只要平台服務（不讀上架清單與能力宣告）
#       services.sh <next|prod> urls <網域>      要放的遊戲寫成 L6 要的「<遊戲>=https://<網域>/<遊戲>/」（平台服務沒有 bot，不跑 L6）
#       services.sh <next|prod> skipped          宣告了 server、這個環境卻不放的遊戲（L6 的 L6_SKIP），沒有就印空行
#       services.sh released                     上架清單列了的遊戲（大廳用它決定標不標「預覽版」），沒有上架清單就印空行
#       services.sh trial                        上架清單裡 stage 是 trial 的遊戲（以試營運上架，大廳標「試營運」），沒有就印空行
#       services.sh dirs <能力…>                 同時宣告了這些能力（server、web）的服務的原始碼目錄，映像建置用（Dockerfile 的 SERVER_DIRS、WEB_DIRS）
#       services.sh kind <id>                    game 或 platform（部署包依它選單元）
#       services.sh envs <id>                    平台服務放哪些環境（宣告的 envs）；遊戲放哪個環境看上面的清單
#       services.sh ids                          宣告了的平台服務（不分環境與能力），以空白分隔；範本檢查（deploy/bundle/lint.sh）用它找不該出現的權杖
#       services.sh env-of <專案>                這個專案是哪個環境（arcade-next 是 next、arcade 是 prod），部署包靠它決定收不收平台服務
#       services.sh check                        只檢查宣告（其他用法每次也都先檢查）
# 哪個環境放哪些：
#   遊戲      next：宣告了 server 的扣掉 deploy/next-skip-games.txt 暫時不放的；prod：release/manifest.json 列了的（上架才進正式環境）
#   平台服務  宣告了 server、而且 envs 列了這個環境的（平台服務不上架，放哪個環境寫在宣告裡，改它要經過審查）
# 上架清單的每一項是遊戲名稱，或 {"id": <遊戲>[, "stage": "trial"]}：stage 只認 trial（試營運，修憲 2026-12-10：第 14 條待補清單上的遊戲
# 只能以試營運上架），沒寫就是正式上架；試營運也是上架，released 與正式環境照樣列。
# 清單裡一定要有 memory-rush：資料庫、遷移、備份是它的。任何一項對不上就失敗，不猜。
# 宣告檔可用 DEPLOY_SERVICES 換成別的檔（測試用），預設 deploy/services.json；上架清單可用 RELEASE_MANIFEST 換（測試用），預設 release/manifest.json。
set -uo pipefail
root=$(cd "$(dirname "$0")/../.." && pwd)
die() { echo "services.sh：$*" >&2; exit 1; }
usage="用法：services.sh <next|prod> <list|games|platform|urls <網域>|skipped>、services.sh <released|trial>、services.sh dirs <能力…>、services.sh <kind|envs> <id>、services.sh ids、services.sh env-of <專案>、services.sh check"
manifest_file=${RELEASE_MANIFEST:-$root/release/manifest.json}
manifest=${manifest_file#"$root/"} # 訊息裡寫的名字
decl=${DEPLOY_SERVICES:-$root/deploy/services.json}
name_re='^[a-z][a-z0-9-]*$'
has() { local x=$1 y; shift; for y in "$@"; do [[ "$x" == "$y" ]] && return 0; done; return 1; }
in_words() { [[ " $2 " == *" $1 "* ]]; } # in_words <字> <以空白分隔的清單>

# ---- 平台服務的宣告：每一筆恰好 id、kind、caps、envs 四個欄位 ----
# 能力和遊戲同一組名稱，各有標誌檔，兩個方向都擋（同根 Makefile 的能力宣告守門）：
#   server  platform/<id>/cmd/server/main.go（進映像、可以部署）
#   web     platform/<id>/web/package.json（前端由該服務的伺服器提供，所以要先有 server）
# 平台服務不呼叫遊戲：部署包沒有私有網路與權杖（D-2026-12-10-B-01 丙），宣告裡多了別的欄位就擋。
[[ -f "$decl" ]] || die "找不到 ${decl#"$root/"}（平台服務的宣告）"
rows=$(jq -r '
  if (.services | type) != "array" then error("services 要是陣列") else .services[] end
  | . as $e
  | if type != "object" then error("每一筆要是物件：\($e | tojson)") else . end
  | if ((.id | type) != "string" or (.kind | type) != "string") then error("每一筆都要有 id、kind（字串）：\($e | tojson)") else . end
  | if (keys - ["caps", "envs", "id", "kind"]) != [] then error("只收 id、kind、caps、envs 四個欄位，多了 \(keys - ["caps", "envs", "id", "kind"] | join("、"))：\($e | tojson)") else . end
  | if ([.caps, .envs] | map(type == "array" and all(.[]; type == "string")) | all) | not
    then error("caps、envs 要是字串陣列（沒有就寫 []）：\($e | tojson)") else . end
  | [.id, .kind, (.caps | join(" ")), (.envs | join(" "))]
  | if any(.[]; test("[\t\n\r\u001f]")) then error("欄位不能有 tab 或換行：\($e | tojson)") else . end
  | join("\u001f") # 以 US 分隔：tab 是空白類的 IFS，空的欄位（caps: []）會被併掉
' "$decl" 2>&1) || die "讀不懂 ${decl#"$root/"}：$rows"
p_ids=()
declare -A p_caps=() p_envs=()
while IFS=$'\x1f' read -r id kind caps envs; do
  [[ -n "$id" ]] || continue
  where="${decl#"$root/"} 的 $id"
  [[ "$id" =~ $name_re ]] || die "${decl#"$root/"}：服務名稱只能是小寫英數與連字號（它就是網址 /<id>/）：$id"
  ! has "$id" "${p_ids[@]}" || die "${decl#"$root/"}：$id 出現兩次"
  [[ ! -e "$root/games/$id" ]] || die "$where：和 games/$id 同名，兩邊都要 /$id/ 這個網址"
  [[ "$kind" == platform ]] || die "$where：kind 只能是 platform（遊戲的能力宣告在 games/<id>/game.mk，不寫在這裡），目前是「$kind」"
  for c in $caps; do has "$c" server web || die "$where：不認得的能力「$c」（可用：server web）"; done
  if in_words web "$caps" && ! in_words server "$caps"; then die "$where：宣告了 web 就要有 server（前端由該服務的伺服器提供）"; fi
  for c in server web; do
    case $c in server) mark=cmd/server/main.go ;; web) mark=web/package.json ;; esac
    if in_words "$c" "$caps" && [[ ! -f "$root/platform/$id/$mark" ]]; then
      die "$where：宣告了 $c，但找不到 platform/$id/$mark"
    elif ! in_words "$c" "$caps" && [[ -f "$root/platform/$id/$mark" ]]; then
      die "$where：有 platform/$id/$mark，但 caps 沒宣告 $c（不宣告就不會進映像與部署包；在 caps 補上 $c）"
    fi
  done
  for e in $envs; do has "$e" next prod || die "$where：envs 只能是 next、prod，目前有「$e」"; done
  p_ids+=("$id")
  p_caps[$id]=$caps p_envs[$id]=$envs
done <<<"$rows"
# 反過來：platform/ 底下有伺服器的都要宣告，否則它不進映像也不部署，卻沒有人知道
shopt -s nullglob
for m in "$root"/platform/*/cmd/server/main.go; do
  id=${m#"$root/platform/"}
  id=${id%%/*}
  has "$id" "${p_ids[@]}" || die "有 platform/$id/cmd/server/main.go，但 ${decl#"$root/"} 沒有宣告 $id（加一筆 kind platform、caps 含 server）"
done
shopt -u nullglob

# manifest_ids [trial]：上架清單的遊戲，一行一個（項目可以是字串或帶 id 的物件）；給 trial 就只印 stage 是 trial 的。
# stage 寫了 trial 以外的值（含 null）一律失敗：上架清單決定正式環境放什麼，寫錯了不猜
manifest_ids() {
  local ids g
  ids=$(jq -r --arg only "${1-}" '.games[]
    | if type == "object" and has("stage") and .stage != "trial"
      then error("stage 只能是 \"trial\"（試營運），沒寫就是正式上架：\(tojson)") else . end
    | select($only == "" or (type == "object" and .stage == "trial"))
    | if type == "object" then .id else . end' "$manifest_file" 2>&1) || die "讀不懂 $manifest：$ids"
  while IFS= read -r g; do
    [[ -z "$g" || "$g" =~ $name_re ]] || die "$manifest 的遊戲名稱只能是小寫英數與連字號：$g"
  done <<<"$ids"
  sed '/^$/d' <<<"$ids"
}
# print_games <能力…>：同時宣告了這些能力的遊戲。從 make 呼叫時不讓 GAME 與命令列變數把宣告縮小（同 l6.sh）
print_games() { env -u GAME -u MAKEFLAGS make -s --no-print-directory -C "$root" print-games CAPS="$*"; }

case "${1-}:$#" in
  check:1)
    echo "平台服務的宣告：${#p_ids[@]} 個都和目錄樹一致（${p_ids[*]}）"
    exit 0
    ;;
  kind:2)
    [[ "$2" =~ $name_re ]] || die "服務名稱不合法：$2"
    if has "$2" "${p_ids[@]}"; then echo platform
    elif [[ -d "$root/games/$2" ]]; then echo game
    else die "$2 既不是 games/ 底下的遊戲，也沒在 ${decl#"$root/"} 宣告"; fi
    exit 0
    ;;
  envs:2)
    has "$2" "${p_ids[@]}" || die "$2 不是平台服務：遊戲放哪個環境看 services.sh <next|prod> list"
    echo "${p_envs[$2]}"
    exit 0
    ;;
  ids:1)
    echo "${p_ids[*]}"
    exit 0
    ;;
  env-of:2)
    # 專案名稱就是 image.yml 的 NEXT_PROJECT 與 release.yml 的 PROD_PROJECT（deploy/ci/ci.test.sh 核對兩邊一致）
    case $2 in
      arcade-next) echo next ;;
      arcade) echo prod ;;
      *) die "不認得的專案 $2：預備環境是 arcade-next、正式環境是 arcade（image.yml、release.yml）" ;;
    esac
    exit 0
    ;;
  dirs:*)
    shift
    (($#)) || die "$usage"
    for c in "$@"; do has "$c" server web || die "不認得的能力「$c」（可用：server web）"; done
    line=$(print_games "$@") || die "讀不到能力宣告（make print-games CAPS=\"$*\" 失敗）"
    out=()
    for g in $line; do out+=("games/$g"); done
    for id in "${p_ids[@]}"; do
      ok=1
      for c in "$@"; do in_words "$c" "${p_caps[$id]}" || ok=0; done
      ((ok)) && out+=("platform/$id")
    done
    echo "${out[*]}"
    exit 0
    ;;
  released:1 | trial:1)
    if [[ -f "$manifest_file" ]]; then
      if [[ "$1" == trial ]]; then ids=$(manifest_ids trial) || exit 1; else ids=$(manifest_ids) || exit 1; fi
      mapfile -t rel <<<"$ids"
      echo "${rel[*]}"
    else
      echo
    fi
    exit 0
    ;;
esac
where=${1-} what=${2-}
case "$where:$what:$#" in
  next:list:2 | prod:list:2 | next:games:2 | prod:games:2 | next:platform:2 | prod:platform:2) ;;
  next:skipped:2 | prod:skipped:2 | next:urls:3 | prod:urls:3) ;;
  *) die "$usage" ;;
esac
platform=()
for id in "${p_ids[@]}"; do
  in_words server "${p_caps[$id]}" && in_words "$where" "${p_envs[$id]}" && platform+=("$id")
done
if [[ "$what" == platform ]]; then
  echo "${platform[*]}"
  exit 0
fi

line=$(print_games server) || die "讀不到能力宣告（make print-games CAPS=server 失敗）"
read -r -a declared <<<"$line"
((${#declared[@]})) || die "能力宣告是空的：沒有任何遊戲宣告 server"

picked=() listed=()
case $where in
  next)
    file=deploy/next-skip-games.txt
    [[ -f "$root/$file" ]] || die "找不到 $file"
    mapfile -t listed < <(sed 's/#.*//' "$root/$file" | tr -s '[:space:]' '\n' | sed '/^$/d')
    for g in "${listed[@]}"; do has "$g" "${declared[@]}" || die "$file 寫了「$g」，它不是宣告了 server 的遊戲（宣告了的：${declared[*]}）"; done
    for g in "${declared[@]}"; do has "$g" "${listed[@]}" || picked+=("$g"); done
    ;;
  prod)
    file=$manifest
    [[ -f "$manifest_file" ]] || die "找不到 $file（上架清單）"
    ids=$(manifest_ids) || exit 1
    mapfile -t listed < <(sed '/^$/d' <<<"$ids")
    for g in "${listed[@]}"; do has "$g" "${declared[@]}" || die "$file 列了「$g」，它沒有宣告 server（宣告了的：${declared[*]}）"; done
    for g in "${declared[@]}"; do has "$g" "${listed[@]}" && picked+=("$g"); done
    ;;
esac
has memory-rush "${picked[@]}" || die "$where 的遊戲清單一定要有 memory-rush（資料庫、遷移、備份是它的），照 $file 算出來是「${picked[*]}」"
out=()
case $what in
  list) out=("${picked[@]}" "${platform[@]}") ;;
  games) out=("${picked[@]}") ;;
  skipped) for g in "${declared[@]}"; do has "$g" "${picked[@]}" || out+=("$g"); done ;;
  urls)
    [[ "$3" =~ ^[a-z0-9]([a-z0-9-]*[a-z0-9])?(\.[a-z0-9]([a-z0-9-]*[a-z0-9])?)+$ ]] || die "網域不合法：$3"
    for g in "${picked[@]}"; do out+=("$g=https://$3/$g/"); done
    ;;
esac
echo "${out[*]}"
