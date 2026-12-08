#!/usr/bin/env bash
# 產生部署包：deploy/bundle/build.sh <專案> <映像> <網域> <輸出目錄>
#   <專案>   arcade（正式）或 arcade-next（預備），也是 quadlet/ 底下每個檔名的開頭（平台約定）
#   <映像>   含不可覆寫的標籤或摘要，例如 <倉庫>/arcade-next:<git sha>；不收 latest
#   <網域>   站台設定的網域
# templates/ 的目錄結構就是部署包的版面（aws-infra 的 infra/host/platform/tenant-deploy、docs/host-platform.md「專案的約定」）：
#   quadlet/<專案>-*.container|.volume、quadlet/<專案>.network、site.caddy、backup.sh。
# 每個檔的路徑與內容把 __PROJECT__、__IMAGE__、__DOMAIN__ 換成實際值，寫到 <輸出目錄>/<專案>/，
# 檢查（check.sh）通過後打包成 <輸出目錄>/bundle.tar.gz（上傳到部署包儲存桶的 <專案>/bundle.tar.gz）。
# 打包設 COPYFILE_DISABLE=1、不存延伸屬性：macOS 的 tar 會把延伸屬性存成 ._<檔名>，平台的 tenant-deploy 看到 quadlet/ 裡的隱藏檔就整包拒收。
set -uo pipefail
here=$(cd "$(dirname "$0")" && pwd)
die() { echo "build.sh：$*" >&2; exit 1; }

(($# == 4)) || die "用法：build.sh <專案> <映像> <網域> <輸出目錄>"
project=$1 image=$2 domain=$3 out=$4
[[ "$project" =~ ^[a-z][a-z0-9-]*$ ]] || die "專案名稱只能是小寫英數與連字號：$project"
[[ "$domain" =~ ^[a-z0-9]([a-z0-9-]*[a-z0-9])?(\.[a-z0-9]([a-z0-9-]*[a-z0-9])?)+$ ]] || die "網域不合法：$domain"
# 映像：倉庫路徑後面一定要有 :標籤 或 @sha256:摘要；不允許會被覆寫的 latest
[[ "$image" =~ ^[a-z0-9.:/_-]+(:[A-Za-z0-9_.-]+)?(@sha256:[0-9a-f]{64})?$ ]] || die "映像名稱不合法：$image"
last=${image##*/}
[[ "$last" == *:* || "$image" == *@sha256:* ]] || die "映像要帶標籤或摘要：$image"
[[ "$last" != *:latest && "$last" != *:latest@* ]] || die "不收 latest（標籤不可覆寫）：$image"

dest="$out/$project"
# 不清除既有目錄：給一個新的輸出目錄，避免舊檔混進部署包，也不會誤刪別的東西。
[[ ! -e "$dest" && ! -e "$out/bundle.tar.gz" ]] || die "$dest 或 $out/bundle.tar.gz 已存在，請給新的輸出目錄"
mkdir -p "$dest" || die "建不了 $dest"
n=0
while IFS= read -r -d '' src; do
  rel=${src#"$here/templates/"}
  rel=${rel//__PROJECT__/$project}
  mkdir -p "$dest/$(dirname "$rel")" || die "建不了 $dest/$(dirname "$rel")"
  body=$(<"$src")
  body=${body//__PROJECT__/$project}
  body=${body//__IMAGE__/$image}
  body=${body//__DOMAIN__/$domain}
  printf '%s\n' "$body" >"$dest/$rel" || die "寫不了 $dest/$rel"
  [[ -x "$src" ]] && chmod +x "$dest/$rel"
  n=$((n + 1))
done < <(find "$here/templates" -type f ! -name '.*' -print0)

"$here/check.sh" "$dest" "$project" || die "部署包沒通過檢查，不打包"
# 只收平台認得的幾項，依字面列出：輸出目錄裡多出來的東西不會被帶進去。
entries=()
for e in quadlet site.caddy backup.sh hourly.sh; do [[ -e "$dest/$e" ]] && entries+=("$e"); done
COPYFILE_DISABLE=1 tar --no-xattrs -C "$dest" -czf "$out/bundle.tar.gz" "${entries[@]}" || die "打包失敗"
echo "部署包：$out/bundle.tar.gz（$n 個檔，映像 $image）"
