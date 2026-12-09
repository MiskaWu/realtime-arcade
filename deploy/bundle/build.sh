#!/usr/bin/env bash
# 產生部署包：deploy/bundle/build.sh <專案> <映像> <網域> <輸出目錄> <服務…>
#   <專案>   arcade（正式）或 arcade-next（預備），也是 quadlet/ 底下每個檔名的開頭（平台約定）；是哪個環境問 deploy/ci/services.sh env-of
#   <映像>   含不可覆寫的標籤或摘要，例如 <倉庫>/arcade-next:<git sha>；不收 latest
#   <網域>   站台設定的網域
#   <服務…>  這個環境放哪些服務（deploy/ci/services.sh <環境> list）：遊戲一定要有 memory-rush；
#            平台服務（deploy/services.json，例如 GM 後台）只收 envs 列了這個環境的
# templates/ 的目錄結構就是部署包的版面（aws-infra 的 infra/host/platform/tenant-deploy、docs/host-platform.md「專案的約定」）：
#   quadlet/<專案>-*.container|.volume、quadlet/<專案>.network、site.caddy、backup.sh。
# 每個檔的路徑與內容把 __PROJECT__、__IMAGE__、__DOMAIN__、__STAGE__ 換成實際值，寫到 <輸出目錄>/<專案>/，
# game/ 是每個對外服務各產生一份的範本（__GAME__ 換成服務名稱）：
#   game/site.caddy   每個服務一段轉送（遊戲與平台服務都掛在 /<id>/ 底下），接進站台設定的 __GAME_BLOCKS__
#   game/quadlet/     遊戲伺服器的單元；templates/quadlet/ 已有自己的單元的遊戲（搶記憶體，要接資料庫）不用它
# services/<id>/ 是平台服務自己的檔案（單元範本），照它的目錄結構放進部署包。
# peer/ 是平台服務要呼叫遊戲的內部端點時的私有網路（deploy/services.json 的 calls；deploy/README.md「平台服務」）：
#   每個呼叫方一條 quadlet/<專案>-<呼叫方>-net.network（Internal=true、固定網段），呼叫方與這次也放了的被呼叫方各一份 drop-in
#   （quadlet/<單元檔>.d/<專案>-<呼叫方>.conf）：加入那條網路、拿共用的權杖（Parameter Store /<專案>/<呼叫方>_token）、
#   呼叫方拿每款的網址，被呼叫方把內部端點只綁在自己位子在那條網路上的名稱。
#   兩邊都拿網段（MR_<呼叫方>_PEER_NET）：呼叫方只撥這個網段裡的位址，被呼叫方只綁這個網段裡的位址（DNS 合併每條網路的結果，同名的別名不能信）。
#   被呼叫的一款都沒放時，呼叫方不開網路、不拿網址與權杖。
# 站台設定的 __LOBBY_HTML__ 換成大廳頁（web-lobby/render.sh：列這幾款，沒在 release/manifest.json 的標「預覽版」；放了的後台是連結）。
# 檢查（check.sh）通過後打包成 <輸出目錄>/bundle.tar.gz（上傳到部署包儲存桶的 <專案>/bundle.tar.gz）。
# 打包設 COPYFILE_DISABLE=1、不存延伸屬性：macOS 的 tar 會把延伸屬性存成 ._<檔名>，平台的 tenant-deploy 看到 quadlet/ 裡的隱藏檔就整包拒收。
set -uo pipefail
here=$(cd "$(dirname "$0")" && pwd)
root=$(cd "$here/../.." && pwd)
die() { echo "build.sh：$*" >&2; exit 1; }
svc() { "$root/deploy/ci/services.sh" "$@"; }
# 被呼叫的遊戲把內部端點開在這個埠（deploy/README.md「平台服務」：百家樂的 MR_GM_ADDR）
PEER_PORT=9091

(($# >= 5)) || die "用法：build.sh <專案> <映像> <網域> <輸出目錄> <服務…>"
project=$1 image=$2 domain=$3 out=$4
shift 4
[[ "$project" =~ ^[a-z][a-z0-9-]*$ ]] || die "專案名稱只能是小寫英數與連字號：$project"
[[ "$domain" =~ ^[a-z0-9]([a-z0-9-]*[a-z0-9])?(\.[a-z0-9]([a-z0-9-]*[a-z0-9])?)+$ ]] || die "網域不合法：$domain"
# 映像：倉庫路徑後面一定要有 :標籤 或 @sha256:摘要；不允許會被覆寫的 latest
[[ "$image" =~ ^[a-z0-9.:/_-]+(:[A-Za-z0-9_.-]+)?(@sha256:[0-9a-f]{64})?$ ]] || die "映像名稱不合法：$image"
last=${image##*/}
[[ "$last" == *:* || "$image" == *@sha256:* ]] || die "映像要帶標籤或摘要：$image"
[[ "$last" != *:latest && "$last" != *:latest@* ]] || die "不收 latest（標籤不可覆寫）：$image"
env=$(svc env-of "$project") || die "不知道專案 $project 是哪個環境（平台服務只收 envs 列了的環境）"
case $env in next) stage=staging ;; prod) stage=prod ;; esac

seen=" " services=() games=() platform=()
for s in "$@"; do
  [[ "$s" =~ ^[a-z][a-z0-9-]*$ ]] || die "遊戲名稱只能是小寫英數與連字號：$s"
  [[ "$seen" != *" $s "* ]] || die "服務給了兩次：$s"
  seen+="$s "
  kind=$(svc kind "$s") || die "不認得的服務 $s"
  case $kind in
    game) games+=("$s") ;;
    platform)
      envs=$(svc envs "$s") || die "讀不到 $s 的 envs"
      [[ " $envs " == *" $env "* ]] ||
        die "$s 不放進 $env 環境（deploy/services.json 的 envs 是「$envs」）：平台服務與它的權杖只給 envs 列了的環境"
      [[ -d "$here/services/$s/quadlet" ]] || die "沒有 deploy/bundle/services/$s/quadlet/（平台服務自己的單元範本）"
      platform+=("$s")
      ;;
    *) die "$s 的種類「$kind」不認得" ;;
  esac
  services+=("$s")
done
[[ "$seen" == *" memory-rush "* ]] || die "遊戲清單一定要有 memory-rush：資料庫、遷移、備份是它的"

# 大廳頁：上架清單決定哪幾款標「預覽版」（正式環境只放上架的，所以不會出現）；放了的後台是連結
released=$(svc released) || die "讀不到上架清單（deploy/ci/services.sh released）"
lobby=$("$root/web-lobby/render.sh" "$released" "${services[@]}") || die "產生不出大廳頁（web-lobby/render.sh）"
# 站台設定把整頁放在 respond <<LOBBY_HTML … LOBBY_HTML 200 裡：頁面自己有一行以標記開頭，heredoc 就會提早結束
! grep -qE '^[[:space:]]*LOBBY_HTML' <<<"$lobby" || die "大廳頁有一行以 LOBBY_HTML 開頭，會提早結束站台設定裡的 heredoc"

dest="$out/$project"
# 不清除既有目錄：給一個新的輸出目錄，避免舊檔混進部署包，也不會誤刪別的東西。
[[ ! -e "$dest" && ! -e "$out/bundle.tar.gz" ]] || die "$dest 或 $out/bundle.tar.gz 已存在，請給新的輸出目錄"
mkdir -p "$dest" || die "建不了 $dest"

blocks='' prefixes=''
# fill <字串> [服務]：換掉佔位，結果放在 $filled
fill() {
  filled=$1
  if [[ -n "${2-}" ]]; then
    filled=${filled//__GAME__/"$2"}
    filled=${filled//__GAME_COOKIE__/"${2//-/_}_slot"}
  fi
  filled=${filled//__GAME_BLOCKS__/"$blocks"}
  filled=${filled//__GAME_PREFIXES__/"$prefixes"}
  filled=${filled//__PROJECT__/"$project"}
  filled=${filled//__IMAGE__/"$image"}
  filled=${filled//__DOMAIN__/"$domain"}
  filled=${filled//__STAGE__/"$stage"}
  filled=${filled//__LOBBY_HTML__/"$lobby"} # 最後換：大廳頁的內容不再經過其他佔位的取代
}
n=0
# write <內容> <部署包裡的路徑> [可執行]：寫一個檔（內容與路徑都已換好佔位）
write() {
  mkdir -p "$dest/$(dirname "$2")" || die "建不了 $dest/$(dirname "$2")"
  [[ ! -e "$dest/$2" ]] || die "$2 產生了兩次"
  printf '%s\n' "$1" >"$dest/$2" || die "寫不了 $dest/$2"
  if [[ -n "${3-}" ]]; then chmod +x "$dest/$2"; fi
  n=$((n + 1))
}
# place <範本檔> <部署包裡的路徑，可含佔位> [服務]
place() {
  local src=$1 rel
  fill "$2" "${3-}"
  rel=$filled
  fill "$(<"$src")" "${3-}"
  write "$filled" "$rel" "$([[ -x "$src" ]] && echo x)"
}

block=$(<"$here/game/site.caddy") || die "讀不到 game/site.caddy"
for s in "${services[@]}"; do
  fill "$block" "$s"
  blocks+="${blocks:+$'\n\n'}$filled"
  prefixes+="${prefixes:+|}$s/+"
done
while IFS= read -r -d '' src; do place "$src" "${src#"$here/templates/"}"; done < <(find "$here/templates" -type f ! -name '.*' -print0)
for g in "${games[@]}"; do
  [[ -e "$here/templates/quadlet/__PROJECT__-$g@.container" || -e "$here/templates/quadlet/__PROJECT__-x-$g@.container" ]] && continue
  while IFS= read -r -d '' src; do place "$src" "${src#"$here/game/"}" "$g"; done < <(find "$here/game/quadlet" -type f ! -name '.*' -print0)
done
for s in "${platform[@]}"; do
  while IFS= read -r -d '' src; do place "$src" "${src#"$here/services/$s/"}"; done < <(find "$here/services/$s" -type f ! -name '.*' -print0)
done

# unit_of <服務>：它在部署包裡的範本單元（<專案>-<id>@.container 或 <專案>-x-<id>@.container），結果放在 $unit
unit_of() {
  unit=''
  for u in "$project-$1@.container" "$project-x-$1@.container"; do [[ -f "$dest/quadlet/$u" ]] && unit=$u; done
  [[ -n "$unit" ]] || die "部署包裡找不到 $1 的範本單元（$project-$1@.container 或 $project-x-$1@.container）"
}
# 平台服務呼叫遊戲的內部端點：每個呼叫方一條固定網段的私有網路，兩邊各一份 drop-in（名稱與權杖從服務名稱推得，網段照 deploy/services.json 的 peer_subnets）。
# 只接這次也放了的遊戲：一款都沒放（例如百家樂在預備環境暫停）就不開網路、不給網址與權杖，呼叫方顯示它沒部署。
for c in "${platform[@]}"; do
  calls=$(svc calls "$c") || die "讀不到 $c 的 calls"
  callees=()
  for g in $calls; do
    if [[ " ${games[*]} " == *" $g "* ]]; then
      callees+=("$g")
    else
      echo "build.sh：$c 要呼叫 $g，但這次沒放 $g：不給 $c 它的網址（$c 顯示它沒部署）" >&2
    fi
  done
  ((${#callees[@]})) || continue
  subnet=$(svc peer-subnet "$c" "$env") || die "讀不到 $c 在 $env 環境的私有網路網段（deploy/services.json 的 peer_subnets）"
  up=${c^^}
  up=${up//-/_}
  peer() { # peer <範本> [被呼叫方]：換掉私有網路的佔位，結果放在 $text
    text=$(<"$here/peer/$1") || die "讀不到 peer/$1"
    text=${text//__CALLER__/"$c"}
    text=${text//__TOKEN_SECRET__/"${project}_${c//-/_}_token"}
    text=${text//__TOKEN_ENV__/"MR_${up}_TOKEN"}
    text=${text//__ADDR_ENV__/"MR_${up}_ADDR"}
    text=${text//__PEER_PORT__/"$PEER_PORT"}
    text=${text//__PEER_SUBNET__/"$subnet"}
    text=${text//__PEER_NET_ENV__/"MR_${up}_PEER_NET"}
    if [[ -n "${2-}" ]]; then
      text=${text//__CALLEE__/"$2"}
      text=${text//__SHARED_ALIAS__/"$project-$2-$c"}
    fi
  }
  peer "__PROJECT__-__CALLER__-net.network"
  fill "$text"
  write "$filled" "quadlet/$project-$c-net.network"
  urls=''
  for g in "${callees[@]}"; do
    g_up=${g^^}
    urls+="${urls:+$'\n'}Environment=MR_${up}_${g_up//-/_}_URL=http://$project-$g-$c:$PEER_PORT"
    unit_of "$g"
    peer callee.conf "$g"
    fill "$text"
    write "$filled" "quadlet/$unit.d/$project-$c.conf"
  done
  unit_of "$c"
  peer caller.conf
  text=${text//__CALLER_URLS__/"$urls"}
  fill "$text"
  write "$filled" "quadlet/$unit.d/$project-$c.conf"
done

"$here/check.sh" "$dest" "$project" || die "部署包沒通過檢查，不打包"
# 只收平台認得的幾項，依字面列出：輸出目錄裡多出來的東西不會被帶進去。
entries=()
for e in quadlet site.caddy backup.sh hourly.sh; do [[ -e "$dest/$e" ]] && entries+=("$e"); done
COPYFILE_DISABLE=1 tar --no-xattrs -C "$dest" -czf "$out/bundle.tar.gz" "${entries[@]}" || die "打包失敗"
echo "部署包：$out/bundle.tar.gz（$n 個檔，服務 ${services[*]}，映像 $image）"
