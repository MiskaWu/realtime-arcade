#!/usr/bin/env bash
# 驗收 I1–I4：README 首屏（第一行到「## 目錄」之前）的檢查。
#   I1 首屏沒有 TBD／待量／待擁有者；<!-- numbers:begin --> 與 <!-- numbers:end --> 之間的表，
#      第二欄含數字的列，必須連到存在的 .json 結果檔，且每個數字都出現在那份檔案裡。
#   I2 首屏的相對連結（略過網址與頁內錨點）指向的檔案都存在；連結帶 #錨點時只看檔案。
#   I3 首屏沒有 scripts/readme-banned-terms.txt 列出的詞（自我評級、求職用語、目標公司名稱；一行一詞，# 開頭是註解）。
#      清單檔不存在就失敗，免得檢查被刪成空的而沒人發現；公司名稱由擁有者填進清單，不寫在這支腳本裡。
#   I4 首屏有「已知限制」一節，底下至少兩條條列。
# 用法：check-readme-front.sh [README 路徑]；CHECK_ROOT 可指定 repo 根目錄（腳本測試用）。
set -uo pipefail
root=${CHECK_ROOT:-$(cd "$(dirname "$0")/.." && pwd)}
cd "$root" || exit 1
readme=${1:-README.md}
bad=0
fail() { echo "$1"; bad=1; }

[[ -f $readme ]] || { echo "找不到 $readme"; exit 1; }
end=$(grep -n '^## 目錄' "$readme" | head -n 1 | cut -d: -f1)
[[ -n $end ]] || { echo "$readme 找不到「## 目錄」，無法決定首屏的範圍"; exit 1; }
front=$(head -n $((end - 1)) "$readme")

# I1：標記詞
if hits=$(grep -nE 'TBD|待量|待擁有者|待補|TODO' <<<"$front"); then
  fail "I1 首屏有未填的標記："
  sed 's/^/    /' <<<"$hits"
fi
# I1：數字表
numbers=$(awk '/<!-- numbers:begin -->/{on=1;next} /<!-- numbers:end -->/{on=0} on' <<<"$front")
while IFS= read -r row; do
  [[ $row == \|* && $row != \|---* && $row != "| 項目"* ]] || continue
  value=$(awk -F'|' '{print $3}' <<<"$row")
  tokens=$(grep -oE '[0-9]+(\.[0-9]+)?' <<<"$value" || true)
  [[ -n $tokens ]] || continue
  json=$(grep -oE '\]\([^)]*\.json\)' <<<"$row" | head -n 1 | sed -E 's/^\]\(//; s/\)$//')
  if [[ -z $json ]]; then fail "I1 有數字的列沒有連到 .json 結果檔：$row"; continue; fi
  if [[ ! -f $json ]]; then fail "I1 連到不存在的結果檔 $json：$row"; continue; fi
  for t in $tokens; do
    grep -qE "(^|[^0-9.])${t//./\\.}([^0-9]|\$)" "$json" || fail "I1 數字 $t 不在結果檔 $json 裡：$row"
  done
done <<<"$numbers"

# I2：連結
while IFS= read -r target; do
  [[ -z $target || $target == http* || $target == \#* || $target == mailto:* ]] && continue
  path=${target%%#*}
  path=${path%%\?*}
  [[ -z $path ]] && continue
  [[ -e $(dirname "$readme")/$path ]] || fail "I2 首屏連結指向不存在的檔案：$target"
done < <(grep -oE '\]\([^)]+\)' <<<"$front" | sed -E 's/^\]\(//; s/\)$//')

# I3：禁用詞
banned=scripts/readme-banned-terms.txt
if [[ ! -f $banned ]]; then
  fail "I3 找不到禁用詞清單 $banned"
else
  while IFS= read -r term; do
    [[ -z $term || $term == \#* ]] && continue
    if hit=$(grep -nF -- "$term" <<<"$front"); then fail "I3 首屏出現禁用詞「$term」："; sed 's/^/    /' <<<"$hit"; fi
  done <"$banned"
fi

# I4：已知限制
section=$(awk '/^#{2,3} 已知限制/{on=1;next} /^#{1,3} /{on=0} on' <<<"$front")
if [[ -z $section ]] && ! grep -qE '^#{2,3} 已知限制' <<<"$front"; then
  fail "I4 首屏沒有「已知限制」一節"
elif (($(grep -cE '^[-*] ' <<<"$section") < 2)); then
  fail "I4 「已知限制」底下少於兩條條列"
fi

((bad)) && exit 1
echo "README 首屏（I1–I4）通過"
