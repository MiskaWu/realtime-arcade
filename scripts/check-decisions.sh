#!/usr/bin/env bash
# 自主決策的紀錄格式（AGENTS.md「自主決策」；docs/handoff/12「紀錄格式」）。內容好壞由審查與擁有者回看把關，這裡只查形狀：
# - 檔名 docs/decisions/<YYYY-MM-DD>-<線>-<序號>.md，標題「# D-<同一個主幹> <一句話的決定>」；
# - 欄位都在：時間、問題、選項、決定、理由、可否復原、復原方法與成本、影響的檔案或 PR、請擁有者回看的重點、擁有者的回應；
# - 選項至少兩個（編號清單）；可否復原只能是 可、部分、否。
# CHECK_ROOT 可指定 repo 根目錄（selftest 用）。
set -uo pipefail
root=${CHECK_ROOT:-$(cd "$(dirname "$0")/.." && pwd)}
dir=$root/docs/decisions
bad=0 n=0
fields=(時間 問題 選項 決定 理由 可否復原 復原方法與成本 影響的檔案或\ PR 請擁有者回看的重點 擁有者的回應)

shopt -s nullglob
for f in "$dir"/*.md; do
  base=$(basename "$f" .md)
  [[ "$base" == README ]] && continue
  n=$((n + 1))
  rel=docs/decisions/$base.md
  if ! [[ "$base" =~ ^[0-9]{4}-[0-9]{2}-[0-9]{2}-[A-Z][A-Z0-9]*-[0-9]{2,}$ ]]; then
    echo "$rel：檔名要是 <YYYY-MM-DD>-<線代號>-<兩位數序號>.md"; bad=1; continue
  fi
  head -n1 "$f" | grep -qE "^# D-$base [^ ]" || { echo "$rel：第一行要是「# D-$base <一句話的決定>」"; bad=1; }
  for k in "${fields[@]}"; do
    grep -qE "^- $k：" "$f" || { echo "$rel：缺欄位「$k」"; bad=1; }
  done
  opts=$(awk '/^- 選項：/ {on = 1; next} /^- / {on = 0} on && /^[[:space:]]+[0-9]+\./' "$f" | wc -l)
  ((opts >= 2)) || { echo "$rel：選項至少兩個（含「先不做、繞過」），目前 $((opts)) 個"; bad=1; }
  rev=$(grep -oE '^- 可否復原：[^ ]+' "$f" | head -n1 | sed 's/^- 可否復原：//')
  [[ "$rev" == 可 || "$rev" == 部分 || "$rev" == 否 ]] || { echo "$rel：可否復原要寫 可、部分 或 否，目前是「$rev」"; bad=1; }
done

((bad)) && exit 1
echo "裁決紀錄：$n 筆格式齊全"
