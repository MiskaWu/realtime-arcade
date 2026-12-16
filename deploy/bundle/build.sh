#!/usr/bin/env bash
# 產生部署包：deploy/bundle/build.sh <專案> <映像> <網域> <輸出目錄> <服務…>
#   <專案>   arcade（正式）或 arcade-next（預備），也是 quadlet/ 底下每個檔名的開頭（平台約定）；是哪個環境問 deploy/ci/services.sh env-of
#   <映像>   含不可覆寫的標籤或摘要，例如 <倉庫>/arcade-next:<git sha>；不收 latest
#   <網域>   站台設定的網域
#   <服務…>  這個環境放哪些服務（deploy/ci/services.sh <環境> list）：遊戲一定要有 memory-rush；
#            平台服務（deploy/services.json，例如 GM 後台）只收 envs 列了這個環境的；大廳與站台的區塊照這個順序
# 參數每個一條錨定的正向白名單（不收換行、%、空白）；只從參數與這個 commit 的 repo 產生，不讀任何部署包。
# 放哪些檔照選法表（ADR-0006 決策 4）：files.tsv 列了清單上每個服務在這個環境放哪些檔、用哪份範本（讀表是 files.sh），
# 依環境多的行在 secrets.tsv、vars.tsv（讀表是 per-env.sh）。每個檔的路徑與內容把 __PROJECT__、__IMAGE__、__DOMAIN__ 換成實際值，
#   另有 __STAGE__（這個專案的環境，next 或 prod）、__BUILD__（映像的標籤，服務回報的部署版本 MR_BUILD_VERSION）、
#   __GAME__（那一列的服務）；單元範本裡單獨一行的 __PER_ENV__ 換成那個服務在這個環境的依環境設定（沒有就整行拿掉）。
# site.caddy 的 __GAME_BLOCKS__ 是清單上每個服務一段（game/site.caddy），__LOBBY_HTML__ 是大廳頁（web-lobby/render.sh）。
# 產生之前先驗選法表與範本（files.sh、per-env.sh、lint.sh），產生之後檢查站台設定（site-check.sh），任何一道不過就不打包。
# 寫到 <輸出目錄>/<專案>/，再用 repo 裡的封裝工具（deploy/bundle/pack，可重現）打成 <輸出目錄>/bundle.tar.gz；
# 上傳前由 check.sh 用同一組參數重新產生、逐位元組比對。
set -uo pipefail
here=$(cd "$(dirname "$0")" && pwd)
root=$(cd "$here/../.." && pwd)
die() { echo "build.sh：$*" >&2; exit 1; }
svc() { "$root/deploy/ci/services.sh" "$@"; }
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
# 部署版本取自映像的標籤（預備環境是 sha-<7>）：遊戲回報的版本與營運後台允許的版本是同一個值（裁決 D-2026-12-11-D-01）
ref=${last%%@*}
[[ "$ref" == *:* ]] || die "映像要帶標籤：部署版本（MR_BUILD_VERSION）取自標籤：$image"
build=${ref##*:}
[[ "$build" =~ ^[A-Za-z0-9._-]{1,64}$ ]] || die "標籤要合部署版本的格式（英數與 ._-，最多 64 字，統計規格 §3）：$build"
# 範本的佔位符都是 __名字__，標籤會原樣填進單元：含兩個連續底線就不收
[[ "$build" != *__* ]] || die "標籤不能有兩個連續底線（範本的佔位符是 __名字__，標籤會原樣填進單元）：$build"
# 預備環境的營運後台把部署版本當成唯一允許的版本，格式不合就不啟動（D-01）：打包時就擋，不等部署上去才發現
[[ "$env" != next || "$build" =~ ^sha-[0-9a-f]{7}$ ]] || die "預備環境的部署版本（映像的標籤）要是 sha- 加 7 位十六進位：$build"

seen=" " services=()
for s in "$@"; do
  [[ "$s" =~ ^[a-z][a-z0-9-]*$ ]] || die "服務名稱只能是小寫英數與連字號：$s"
  [[ "$seen" != *" $s "* ]] || die "服務給了兩次：$s"
  seen+="$s "
  kind=$(svc kind "$s") || die "不認得的服務 $s"
  case $kind in
    game) ;;
    platform)
      envs=$(svc envs "$s") || die "讀不到 $s 的 envs"
      [[ " $envs " == *" $env "* ]] ||
        die "$s 不放進 $env 環境（deploy/services.json 的 envs 是「$envs」）：平台服務只給 envs 列了的環境"
      ;;
    *) die "$s 的種類「$kind」不認得" ;;
  esac
  services+=("$s")
done
[[ "$seen" == *" memory-rush "* ]] || die "服務清單一定要有 memory-rush：資料庫、遷移、備份是它的"

# 選法表與範本：先驗表（files.tsv、secrets.tsv、vars.tsv）與範本，任何一道不過就不產生
"$here/files.sh" check || die "選法表（deploy/bundle/files.tsv）不合規定"
"$here/per-env.sh" check || die "依環境的設定（deploy/bundle/secrets.tsv、vars.tsv）不合規定"
"$here/lint.sh" || die "範本沒過範本檢查（deploy/bundle/lint.sh）"
tdir=$("$here/files.sh" dir) || die "找不到範本的目錄"

# 大廳頁：上架清單決定哪幾款標「預覽版」（正式環境只放上架的，所以不會出現）；放了的後台是連結
released=$(svc released) || die "讀不到上架清單（deploy/ci/services.sh released）"
trial=$(svc trial) || die "讀不到試營運的遊戲（deploy/ci/services.sh trial）"
lobby=$("$root/web-lobby/render.sh" "$released" "$trial" "${services[@]}") || die "產生不出大廳頁（web-lobby/render.sh）"
# 站台設定把整頁放在 respond <<LOBBY_HTML … LOBBY_HTML 200 裡：頁面自己有一行以標記開頭，heredoc 就會提早結束
! grep -qE '^[[:space:]]*LOBBY_HTML' <<<"$lobby" || die "大廳頁有一行以 LOBBY_HTML 開頭，會提早結束站台設定裡的 heredoc"

# 不清除既有目錄：給一個新的輸出目錄，避免舊檔混進部署包，也不會誤刪別的東西。
# 每個服務在這個環境放哪些檔（選法表）：建輸出目錄之前先讀，缺列就不產生、不留下輸出目錄
declare -A rows_of=()
for s in "${services[@]}"; do
  rows_of[$s]=$("$here/files.sh" list "$env" "$s") || die "讀不到 $s 在 $env 的選法表"
  [[ -n "${rows_of[$s]}" ]] || die "選法表（deploy/bundle/files.tsv）沒有 $s 在 $env 的列"
done

[[ ! -e "$out/$project" && ! -e "$out/bundle.tar.gz" ]] || die "$out/$project 或 $out/bundle.tar.gz 已存在，請給新的輸出目錄"
mkdir -p "$out/$project" || die "建不了 $out/$project"
out=$(cd "$out" && pwd) || die "讀不到 $out"
dest=$out/$project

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
  filled=${filled//__STAGE__/"$env"}
  filled=${filled//__BUILD__/"$build"}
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
# place <範本檔> <部署包裡的路徑（含佔位）> <服務>：照一列選法表放一個檔；範本裡單獨一行的 __PER_ENV__ 換成那個服務在這個環境的依環境設定
place() {
  local src=$1 rel extra
  fill "$2" "$3"
  rel=$filled
  fill "$(<"$src")" "$3"
  if [[ "$filled" == *__PER_ENV__* ]]; then
    extra=$("$here/per-env.sh" lines "$env" "$3" "$project") || die "讀不到 $3 在 $env 的依環境設定（deploy/bundle/per-env.sh）"
    if [[ -n "$extra" ]]; then
      filled=${filled//$'\n'__PER_ENV__$'\n'/$'\n'"$extra"$'\n'}
    else
      filled=${filled//$'\n'__PER_ENV__$'\n'/$'\n'}
    fi
    [[ "$filled" != *__PER_ENV__* ]] || die "${src#"$tdir/"} 的 __PER_ENV__ 要單獨一行（前後都換行）"
  fi
  write "$filled" "$rel" "$([[ -x "$src" ]] && echo x)"
}

block=$(<"$tdir/game/site.caddy") || die "讀不到 game/site.caddy"
for s in "${services[@]}"; do
  fill "$block" "$s"
  blocks+="${blocks:+$'\n\n'}$filled"
  prefixes+="${prefixes:+|}$s/+"
done
for s in "${services[@]}"; do
  while IFS=$'\t' read -r path tmpl; do place "$tdir/$tmpl" "$path" "$s"; done <<<"${rows_of[$s]}"
done
for f in site.caddy backup.sh; do [[ -f "$dest/$f" ]] || die "部署包沒有 $f（選法表要有一列放它）"; done

"$here/site-check.sh" "$dest/site.caddy" "$project" "${services[@]}" || die "站台設定沒過產出端的檢查（deploy/bundle/site-check.sh），不打包"
go -C "$root" run ./deploy/bundle/pack write "$dest" "$out/bundle.tar.gz" || die "打包失敗（deploy/bundle/pack）"
echo "部署包：$out/bundle.tar.gz（$n 個檔，服務 ${services[*]}，映像 $image）"
