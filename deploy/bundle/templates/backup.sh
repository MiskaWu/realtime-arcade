#!/usr/bin/env bash
# __PROJECT__ 的資料庫備份：pg_dump 自訂格式（pg_restore 可還原）。由 deploy/bundle/build.sh 產生。
# 用法：backup.sh [輸出檔]   沒給或給「-」就寫到標準輸出。平台每天以 root 執行 /srv/__PROJECT__/backup.sh、不帶參數，把標準輸出上傳成備份。
# 寫到檔案時先寫暫存檔、完成才改名，不會留下半份備份。
set -euo pipefail
out=${1:--}
dump() { podman exec -i __PROJECT__-db pg_dump -U arcade -d arcade --format=custom; }
if [[ "$out" == - ]]; then
  dump
  exit 0
fi
tmp="$out.partial"
trap 'rm -f "$tmp"' EXIT
dump >"$tmp"
mv "$tmp" "$out"
trap - EXIT
echo "備份完成：$out（$(wc -c <"$out") 位元組）" >&2
