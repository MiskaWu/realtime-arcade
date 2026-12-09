#!/usr/bin/env bash
# 教訓一條一檔：docs/lessons/<編號>.md（D-2026-12-09-Z-09）。檢查四件事：
#   1. 狀態為「已強制」的條目，「強制手段」所指的檔案必須存在（教訓入口頁的「狀態」表）。
#   2. 檔名就是檔內標題的編號：L-001.md 的標題是「### L-001　…」，後面不緊接數字。
#   3. 一個檔只有一條「### L-」標題。
#   4. 入口頁在程式碼區塊以外沒有「### L-<數字>」標題：條目寫回舊的單一檔時由這裡擋下，不靠人記。
# 目錄裡一個條目檔都沒有時失敗：路徑錯了也會數到 0，不能當成通過（lessons L-014）。
# CHECK_ROOT 可指定 repo 根目錄（腳本測試用）；強制手段的路徑相對於 repo 根目錄。用法：check-lessons.sh
set -uo pipefail
root=${CHECK_ROOT:-$(cd "$(dirname "$0")/.." && pwd)}
cd "$root" || exit 1
index=docs/lessons.md
shopt -s nullglob
entries=(docs/lessons/*.md)
((${#entries[@]})) || { echo "docs/lessons/ 底下沒有任何條目檔（*.md），檢查本身可能壞了"; exit 1; }
bad=0 n=0

for f in "${entries[@]}"; do
  name=$(basename "$f" .md)
  mapfile -t heads < <(grep -E '^### L-' "$f")
  if ((${#heads[@]} != 1)); then
    echo "$f：一個檔只能有一條「### L-」標題，目前 ${#heads[@]} 條"; bad=1; continue
  fi
  if ! [[ ${heads[0]} =~ ^###\ (L-[0-9]+)([^0-9]|$) ]] || [[ ${BASH_REMATCH[1]} != "$name" ]]; then
    echo "$f：檔名的編號是 $name，標題卻是「${heads[0]}」；檔名要和標題的編號相同"; bad=1
  fi
done

if [[ ! -f $index ]]; then
  echo "找不到教訓的入口頁 $index"; bad=1
else
  while IFS= read -r line; do
    echo "$index 有條目標題「$line」：條目要放在 docs/lessons/<編號>.md，不能寫回入口頁"; bad=1
  done < <(awk '/^```/ { fence = !fence; next } !fence && /^### L-[0-9]/' "$index")
fi

while IFS=$'\t' read -r id means; do
  n=$((n + 1))
  mapfile -t refs < <(grep -oE '`[^`]+`' <<<"$means" | tr -d '`' | grep -E '/|\.' | sed -E 's/[:（ ].*$//')
  if ((${#refs[@]} == 0)); then echo "$id：已強制但強制手段沒有指向檔案"; bad=1; continue; fi
  for r in "${refs[@]}"; do
    [[ -e "$r" ]] || { echo "$id：強制手段指向不存在的 $r"; bad=1; }
  done
done < <(awk '
  FNR == 1 { id = ""; means = ""; fence = 0 }
  /^```/ { fence = !fence; next }
  fence { next }
  /^### L-[0-9]+/ { id = FILENAME; means = ""; next }
  /^- 強制手段：/ { means = $0; next }
  /^- 狀態：已強制/ { if (id != "") printf "%s\t%s\n", id, means }
' "${entries[@]}")
((bad)) && exit 1
echo "lessons：${#entries[@]} 條教訓的檔名與標題相符，入口頁沒有回流的條目；$n 個「已強制」條目的強制手段都存在"
