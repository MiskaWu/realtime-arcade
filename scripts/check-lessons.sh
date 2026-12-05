#!/usr/bin/env bash
# lessons.md 中狀態為「已強制」的條目，「強制手段」所指的檔案必須存在（docs/lessons.md「狀態」）。
# 用法：check-lessons.sh [lessons 路徑]
set -uo pipefail
cd "$(dirname "$0")/.." || exit 1
file=${1:-docs/lessons.md}
bad=0 n=0
while IFS=$'\t' read -r id means; do
  n=$((n + 1))
  mapfile -t refs < <(grep -oE '`[^`]+`' <<<"$means" | tr -d '`' | grep -E '/|\.' | sed -E 's/[:（ ].*$//')
  if ((${#refs[@]} == 0)); then echo "$id：已強制但強制手段沒有指向檔案"; bad=1; continue; fi
  for r in "${refs[@]}"; do
    [[ -e "$r" ]] || { echo "$id：強制手段指向不存在的 $r"; bad=1; }
  done
done < <(awk '
  /^```/ { fence = !fence; next }
  fence { next }
  /^### L-[0-9]+/ { id = $2; means = ""; next }
  /^- 強制手段：/ { means = $0; next }
  /^- 狀態：已強制/ { if (id != "") printf "%s\t%s\n", id, means }
' "$file")
((bad)) && exit 1
echo "lessons：$n 個「已強制」條目的強制手段都存在"
