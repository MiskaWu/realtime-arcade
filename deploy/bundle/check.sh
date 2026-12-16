#!/usr/bin/env bash
# 部署包檢查（ADR-0006 決策 4，驗收 b-bundle-whole-tree BW5）：deploy/bundle/check.sh <封裝檔> <專案> <映像> <網域> <服務…>
# 用同一組參數從這個 commit 的範本與選法表重新產生整棵部署包、用同一支工具打包，和要上傳的那個封裝檔逐位元組比：
# 多一個檔、少一個檔、任何一個位元組、權限、檔案種類（符號連結、硬連結）、重複的成員、.. 路徑不同都擋。
# 參數由呼叫端給（CI 用產生時的同一組），不從部署包讀；參數的格式、選法表、範本與站台設定的規則由重新產生的那一次照樣檢查（build.sh）。
# 測試用來換表與宣告的環境變數（FILES_TABLE、SECRETS_TABLE、VARS_TABLE、DEPLOY_SERVICES、RELEASE_MANIFEST、LOBBY_*）一律不用：
# 比的是 repo 裡審過的那一份。
set -uo pipefail
here=$(cd "$(dirname "$0")" && pwd)
root=$(cd "$here/../.." && pwd)
die() { echo "check.sh：$*" >&2; exit 1; }
(($# >= 5)) || die "用法：check.sh <封裝檔> <專案> <映像> <網域> <服務…>"
archive=$1
shift
[[ -f "$archive" && ! -L "$archive" ]] || die "$archive 不是一般檔"
archive=$(cd "$(dirname "$archive")" && pwd)/${archive##*/} || die "讀不到 $archive"
tmp=$(mktemp -d) || die "建不了暫存目錄"
trap 'rm -rf "$tmp"' EXIT

if ! env -u FILES_TABLE -u SECRETS_TABLE -u VARS_TABLE -u DEPLOY_SERVICES -u RELEASE_MANIFEST \
  -u LOBBY_CATALOG -u LOBBY_TEMPLATE -u LOBBY_IMAGES \
  "$here/build.sh" "$1" "$2" "$3" "$tmp/out" "${@:4}" >"$tmp/build.log" 2>&1; then
  cat "$tmp/build.log" >&2
  die "用這組參數產生不出部署包，無從比對"
fi
go -C "$root" run ./deploy/bundle/pack check "$archive" "$tmp/out/$1" || die "部署包和用這組參數從範本產生的不一樣，不上傳"
echo "部署包檢查：${archive##*/} 和用這組參數（$1、$2、$3、服務 ${*:4}）從範本產生的逐位元組相同"
