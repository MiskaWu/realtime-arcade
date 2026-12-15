#!/usr/bin/env bash
# GM 的遊戲清單（platform/gm/internal/app/games.yaml）上老虎機的每一款要和 games/slots/titles/ 一一對上（驗收 g-gm-slots-link S2）：
# 每個款式目錄的 title.yaml 有 id（和目錄名相同）與 name；GM 表上 link.game 是 slots 的列，款式一一對應、編號 slots-<款式>、
# 名稱「老虎機・<款式名>」。多一款、少一款、名稱或編號不對都擋。平台不讀遊戲的目錄（憲法第 13 條），所以對照放在 repo 層。
# CHECK_ROOT 可指定 repo 根目錄（腳本測試用）。
set -uo pipefail
here=$(cd "$(dirname "$0")" && pwd) || exit 1
# shellcheck source=scripts/lib/yq-json.sh
source "$here/lib/yq-json.sh" || exit 1
root=${CHECK_ROOT:-$(cd "$here/.." && pwd)}
cd "$root" || exit 1

table=platform/gm/internal/app/games.yaml
bad=0
report() { echo "$1"; bad=1; }

declare -A want=() # 款式 → 款式名
for dir in games/slots/titles/*/; do
  [[ -d $dir ]] || continue
  t=$(basename "$dir") f=${dir}title.yaml
  if [[ ! -f $f ]]; then report "$f 不存在"; continue; fi
  if ! yq_json "$f"; then report "$f 無法解析：$json_err"; continue; fi
  id=$(jq -r '.id // "" | strings' <<<"$json") name=$(jq -r '.name // "" | strings' <<<"$json")
  if [[ $id != "$t" ]]; then report "$f 的 id 是「$id」，要和目錄 $t 一樣"; continue; fi
  if [[ -z $name ]]; then report "$f 沒有 name"; continue; fi
  want[$t]=$name
done
if ((${#want[@]} == 0)) && ((bad == 0)); then
  report "games/slots/titles/ 底下老虎機一款都沒有"
fi

if ! yq_json "$table"; then
  echo "$table 無法解析：$json_err"
  exit 1
fi
declare -A seen=()
# 欄位用 0x1f 分隔，不用 tab：tab 是 IFS 的空白類字元，連續兩個會併成一個，空的欄位會讓後面的欄位往前挪（lessons L-1313）
while IFS=$'\x1f' read -r id name t; do
  # 沒寫款式先白話擋下：bash 的關聯陣列不收空字串當下標，拿去查款式表會報錯（lessons L-1313）
  if [[ -z $t ]]; then
    report "$table 的 $id 沒寫款式（link.title），老虎機的列要指到 games/slots/titles/ 底下的一款"
    continue
  fi
  if [[ -z ${want[$t]+x} ]]; then
    report "$table 有老虎機的款式 $t（$id），$t 不在 games/slots/titles/"
    continue
  fi
  seen[$t]=1
  [[ $id == "slots-$t" ]] || report "$table 的款式 $t 編號是「$id」，要是 slots-$t"
  [[ $name == "老虎機・${want[$t]}" ]] || report "$table 的款式 $t 名稱是「$name」，要是「老虎機・${want[$t]}」"
done < <(jq -r '.games[]? | select(.link.game? == "slots") | [.id, .name, .link.title] | map(. // "" | tostring) | join("\u001f")' <<<"$json")
for t in "${!want[@]}"; do
  [[ -n ${seen[$t]+x} ]] || report "$table 少了老虎機的款式 $t（${want[$t]}）"
done

if ((bad)); then
  echo "GM 的遊戲清單要和老虎機的款式一一對上：改 $table（驗收 g-gm-slots-link S2）。"
  exit 1
fi
echo "GM 的遊戲清單對上老虎機的 ${#want[@]} 款"
