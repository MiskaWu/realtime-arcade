#!/usr/bin/env bash
# 產生部署包：deploy/bundle/build.sh <專案> <映像> <網域> <輸出目錄> <遊戲…>
#   <專案>   arcade（正式）或 arcade-next（預備），也是 quadlet/ 底下每個檔名的開頭（平台約定）
#   <映像>   含不可覆寫的標籤或摘要，例如 <倉庫>/arcade-next:<git sha>；不收 latest
#   <網域>   站台設定的網域
#   <遊戲…>  這個環境放哪幾款（deploy/ci/games.sh <環境> list），一定要有 memory-rush
# templates/ 的目錄結構就是部署包的版面（aws-infra 的 infra/host/platform/tenant-deploy、docs/host-platform.md「專案的約定」）：
#   quadlet/<專案>-*.container|.volume、quadlet/<專案>.network、site.caddy、backup.sh。
# 每個檔的路徑與內容把 __PROJECT__、__IMAGE__、__DOMAIN__ 換成實際值，寫到 <輸出目錄>/<專案>/，
# game/ 是每款遊戲各產生一份的範本（__GAME__ 換成遊戲名稱）：
#   game/site.caddy   每款一段轉送，接進站台設定的 __GAME_BLOCKS__
#   game/quadlet/     伺服器的單元；templates/quadlet/ 已有自己的單元的遊戲（搶記憶體，要接資料庫）不用它
# backoffice/site.caddy 是每個建置中的後台一段（__TOOL__ 換成後台的 id），接進 __TOOL_BLOCKS__：預留 /<後台>/ 回 503「建置中」。
# 站台設定的 __LOBBY_HTML__ 換成大廳頁（web-lobby/render.sh：列這幾款，沒在 release/manifest.json 的標「未上架」）。
# 檢查（check.sh）通過後打包成 <輸出目錄>/bundle.tar.gz（上傳到部署包儲存桶的 <專案>/bundle.tar.gz）。
# 打包設 COPYFILE_DISABLE=1、不存延伸屬性：macOS 的 tar 會把延伸屬性存成 ._<檔名>，平台的 tenant-deploy 看到 quadlet/ 裡的隱藏檔就整包拒收。
set -uo pipefail
here=$(cd "$(dirname "$0")" && pwd)
root=$(cd "$here/../.." && pwd)
die() { echo "build.sh：$*" >&2; exit 1; }

(($# >= 5)) || die "用法：build.sh <專案> <映像> <網域> <輸出目錄> <遊戲…>"
project=$1 image=$2 domain=$3 out=$4
shift 4
games=("$@")
[[ "$project" =~ ^[a-z][a-z0-9-]*$ ]] || die "專案名稱只能是小寫英數與連字號：$project"
[[ "$domain" =~ ^[a-z0-9]([a-z0-9-]*[a-z0-9])?(\.[a-z0-9]([a-z0-9-]*[a-z0-9])?)+$ ]] || die "網域不合法：$domain"
# 映像：倉庫路徑後面一定要有 :標籤 或 @sha256:摘要；不允許會被覆寫的 latest
[[ "$image" =~ ^[a-z0-9.:/_-]+(:[A-Za-z0-9_.-]+)?(@sha256:[0-9a-f]{64})?$ ]] || die "映像名稱不合法：$image"
last=${image##*/}
[[ "$last" == *:* || "$image" == *@sha256:* ]] || die "映像要帶標籤或摘要：$image"
[[ "$last" != *:latest && "$last" != *:latest@* ]] || die "不收 latest（標籤不可覆寫）：$image"
seen=" "
for g in "${games[@]}"; do
  [[ "$g" =~ ^[a-z][a-z0-9-]*$ ]] || die "遊戲名稱只能是小寫英數與連字號：$g"
  [[ "$seen" != *" $g "* ]] || die "遊戲給了兩次：$g"
  seen+="$g "
done
[[ "$seen" == *" memory-rush "* ]] || die "遊戲清單一定要有 memory-rush：資料庫、遷移、備份是它的"

# 大廳頁：上架清單決定哪幾款標「未上架」（正式環境只放上架的，所以不會出現）
released=$("$root/deploy/ci/games.sh" released) || die "讀不到上架清單（deploy/ci/games.sh released）"
lobby=$("$root/web-lobby/render.sh" "$released" "${games[@]}") || die "產生不出大廳頁（web-lobby/render.sh）"
# 站台設定把整頁放在 respond <<LOBBY_HTML … LOBBY_HTML 200 裡：頁面自己有一行以標記開頭，heredoc 就會提早結束
! grep -qE '^[[:space:]]*LOBBY_HTML' <<<"$lobby" || die "大廳頁有一行以 LOBBY_HTML 開頭，會提早結束站台設定裡的 heredoc"
# 後台：大廳頁上標「建置中」的每一格，站台設定各接一段 backoffice/site.caddy，預留 /<後台>/ 回 503（兩邊同一個來源）
tools=$(sed -nE 's/.*data-testid="lobby-building-([a-z][a-z0-9-]*)".*/\1/p' <<<"$lobby")

dest="$out/$project"
# 不清除既有目錄：給一個新的輸出目錄，避免舊檔混進部署包，也不會誤刪別的東西。
[[ ! -e "$dest" && ! -e "$out/bundle.tar.gz" ]] || die "$dest 或 $out/bundle.tar.gz 已存在，請給新的輸出目錄"
mkdir -p "$dest" || die "建不了 $dest"

blocks='' prefixes='' tool_blocks=''
# fill <字串> [遊戲]：換掉佔位，結果放在 $filled
fill() {
  filled=$1
  if [[ -n "${2-}" ]]; then
    filled=${filled//__GAME__/"$2"}
    filled=${filled//__GAME_COOKIE__/"${2//-/_}_slot"}
  fi
  filled=${filled//__GAME_BLOCKS__/"$blocks"}
  filled=${filled//__TOOL_BLOCKS__/"$tool_blocks"}
  filled=${filled//__GAME_PREFIXES__/"$prefixes"}
  filled=${filled//__PROJECT__/"$project"}
  filled=${filled//__IMAGE__/"$image"}
  filled=${filled//__DOMAIN__/"$domain"}
  filled=${filled//__LOBBY_HTML__/"$lobby"} # 最後換：大廳頁的內容不再經過其他佔位的取代
}
n=0
# place <範本檔> <部署包裡的路徑，可含佔位> [遊戲]
place() {
  local src=$1 rel
  fill "$2" "${3-}"
  rel=$filled
  mkdir -p "$dest/$(dirname "$rel")" || die "建不了 $dest/$(dirname "$rel")"
  fill "$(<"$src")" "${3-}"
  printf '%s\n' "$filled" >"$dest/$rel" || die "寫不了 $dest/$rel"
  if [[ -x "$src" ]]; then chmod +x "$dest/$rel"; fi
  n=$((n + 1))
}

block=$(<"$here/game/site.caddy") || die "讀不到 game/site.caddy"
for g in "${games[@]}"; do
  fill "$block" "$g"
  blocks+="${blocks:+$'\n\n'}$filled"
  prefixes+="${prefixes:+|}$g/+"
done
tool_block=$(<"$here/backoffice/site.caddy") || die "讀不到 backoffice/site.caddy"
for t in $tools; do tool_blocks+="${tool_blocks:+$'\n\n'}${tool_block//__TOOL__/"$t"}"; done
while IFS= read -r -d '' src; do place "$src" "${src#"$here/templates/"}"; done < <(find "$here/templates" -type f ! -name '.*' -print0)
for g in "${games[@]}"; do
  [[ -e "$here/templates/quadlet/__PROJECT__-$g@.container" || -e "$here/templates/quadlet/__PROJECT__-x-$g@.container" ]] && continue
  while IFS= read -r -d '' src; do place "$src" "${src#"$here/game/"}" "$g"; done < <(find "$here/game/quadlet" -type f ! -name '.*' -print0)
done

"$here/check.sh" "$dest" "$project" || die "部署包沒通過檢查，不打包"
# 只收平台認得的幾項，依字面列出：輸出目錄裡多出來的東西不會被帶進去。
entries=()
for e in quadlet site.caddy backup.sh hourly.sh; do [[ -e "$dest/$e" ]] && entries+=("$e"); done
COPYFILE_DISABLE=1 tar --no-xattrs -C "$dest" -czf "$out/bundle.tar.gz" "${entries[@]}" || die "打包失敗"
echo "部署包：$out/bundle.tar.gz（$n 個檔，遊戲 ${games[*]}，映像 $image）"
