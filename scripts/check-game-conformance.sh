#!/usr/bin/env bash
# 憲法第 14 條：每款遊戲必備的門檻（CI l0-static，必要檢查）。
# 這是骨架（裁決 docs/decisions/2026-12-08-G0-01.md）：今晚查得到的項目真的會擋；查不到的項目列在
# scripts/conformance-pending.tsv（待補清單），逐項印出 ::warning::，不擋合併，但有待補項目的遊戲不得上架。
#
# 會擋的項目：
#   1. 每款 games/<id>/ 都有 RULES.md。
#   2. RULES.md 每一張表，凡有「測試」或「腳本」欄的，每一列都要在該欄用反引號指向存在的東西：
#      Go 測試名（TestX、FuzzX、BenchmarkX，在 games/<id> 的 *_test.go 裡有 func）、repo 內的路徑、或 `make <目標>`。
#   3. RULES.md 的「## 憲法條文對應」有第 1、2、3 條三列（第 3 條沒有押注的遊戲寫「不適用」並指向證明的測試）。
#   4. 待補清單每一列六欄齊全（game、item、reason、lane、due、decision），遊戲與裁決紀錄都存在，期限是日期。
#   5. 既有遊戲的待補清單只能變短：相對 origin/main 新增的列，要附這個 PR 新增的裁決紀錄。
#   6. release/manifest.json 存在時，裡面的遊戲不得有待補項目。
#   7. 同上，也不得有 docs/fable-queue.md「待處理」表裡的降級複核項目（docs/ai-workflow.md §5）。
#   8. 規格階段（裁決 docs/decisions/2026-12-08-G0-02.md）：待補清單有一列 `<id>	spec-stage` 的遊戲，
#      只要 games/<id>/ 底下只有 RULES.md 與 docs/**、而且沒有 proto/<id 去掉連字號>/，就只查 RULES.md 存在，
#      不查第 2、3 項，並逐項警告第 14 條還缺什麼；目錄樹一出現其他檔就失敗（離開規格階段要刪掉這一列）。
#      spec-stage 不得與同一款遊戲的其他待補列並存。沒登記的遊戲不論有沒有程式碼，一律照完整規則。
#   9. 佔位（裁決 docs/decisions/2026-12-08-F0-01.md）：`make new-game` 產生的規章，測試欄寫反引號的 `待建`。
#      它不是參照：不查存在，也不算「已指向測試」。有佔位的遊戲，待補清單一定要有 `<id>	placeholder` 這一列
#      （new-game 會寫入），沒有就失敗；反過來，規章已經沒有佔位卻還留著那一列也失敗，要刪掉。
#      所以佔位一定看得見：待補清單的警告逐項印出，上架檢查（第 6 項）也擋得住。
#  10. 逐項檢查（B1、B4；items 登記表）：企劃書（docs/design-brief.md 存在且不是範本）、設計產物（docs/design/ 除
#      README.md 外有檔）、數學複核紀錄（docs/math-review/*.md 有「結論：」行）。具備了就不得留著對應的待補列（要刪）；
#      沒具備又沒登記待補列就失敗；沒具備但登記了，只由待補清單那段警告（有待補項目的遊戲不得上架）。
#      B1 的「早於實作」只查存在，順序由審查者看 PR（07 的檢查方式欄）。
#  11. 使用 platform 模組（docs/handoff/08 第 3 節）：scripts/platform-modules.tsv 逐列寫模組、遊戲裡的自有實作路徑、
#      擋下日。模組交付（platform/<模組>/ 有 .go）後，遊戲還留著自有實作又沒 import 它：擋下日（含）以前警告，之後失敗。
#      CONFORMANCE_TODAY 可指定今天（腳本測試用，預設台北時間）。
#  12. 規章測試欄的路徑參照要指到檔案，指到目錄不算（目錄一建立就算通過等於沒檢查）。
# 還缺的項目（弱網路、UI 檢查、純積分聲明、統計介面、第 1–3 條的數學報告與每局只結算一次）等 tools/netsim、tools/uicheck 等交付後，
# 在 items 加一項並刪掉對應的待補列。
# CHECK_ROOT 指定 repo 根目錄（腳本測試用）；CONFORMANCE_BASE 指定比對基準（預設 refs/remotes/origin/main）。
set -uo pipefail
here=$(cd "$(dirname "$0")" && pwd) || exit 1
source "$here/lib/date.sh" || exit 1
root=${CHECK_ROOT:-$(cd "$here/.." && pwd)}
cd "$root" || exit 1
base=${CONFORMANCE_BASE:-refs/remotes/origin/main}
pending=scripts/conformance-pending.tsv
bad=0
err() { echo "$*"; bad=1; }

# 印出表格裡「測試／腳本」欄：<行號>\t<所在的 ## 章節>\t<第一欄>\t<測試欄>
test_cells() {
  awk -F'|' '
    /^## / { sec = substr($0, 4) }
    /^\|/ {
      if (!intable) { intable = 1; hdr = 1; col = 0
        for (i = 2; i < NF; i++) if ($i ~ /測試|腳本/) col = i
        next }
      if (hdr) { hdr = 0; next }               # 分隔列
      if (col) { c = (col < NF) ? $col : ""; f = $2
        gsub(/^[ \t]+|[ \t]+$/, "", f); print NR "\t" sec "\t" f "\t" c }
      next }
    { intable = 0 }' "$1"
}

# $1 遊戲 id、$2 參照；0 = 存在，1 = 不存在，2 = 指到目錄（目錄一建立就算通過，等於沒檢查：#25 的資安審查）
resolve() {
  local id=$1 ref=$2 p
  if [[ "$ref" =~ ^((Test|Fuzz|Benchmark)[A-Za-z0-9_]+)(/.*)?$ ]]; then
    grep -rqE --include='*_test.go' "^func ${BASH_REMATCH[1]}\(" "games/$id"
  elif [[ "$ref" =~ ^make\ ([a-z0-9-]+) ]]; then
    grep -qE "^${BASH_REMATCH[1]}:" Makefile 2>/dev/null
  else
    p=${ref%%#*}
    [[ -d "$p" ]] && return 2
    [[ -f "$p" ]]
  fi
}

# ---- 逐項檢查（第 10 項）：待補項目名 → 具備與否 ----
# 新增一項檢查 = 在 items 加名字、寫 have_<名字>（連字號換底線）與 missing_<名字> 的說明。
items=(design-brief design-artifacts math-review)
have_design_brief() { [[ -f "games/$1/docs/design-brief.md" ]] && ! grep -q '^…（' "games/$1/docs/design-brief.md"; }
have_design_artifacts() { [[ -n $(find "games/$1/docs/design" -type f ! -name README.md 2>/dev/null | head -n1) ]]; }
have_math_review() {
  local f
  for f in games/$1/docs/math-review/*.md; do grep -qE '結論[:：]' "$f" && return 0; done
  return 1
}
missing_text() { # $1 項目、$2 遊戲
  case $1 in
    design-brief) echo "缺企劃書（games/$2/docs/design-brief.md 不存在，或還是範本：有「…（」佔位行）" ;;
    design-artifacts) echo "缺設計產物（games/$2/docs/design/ 除了 README.md 以外沒有任何檔；空目錄不算）" ;;
    math-review) echo "缺數學複核紀錄（games/$2/docs/math-review/*.md 沒有含「結論：」行的檔）" ;;
  esac
}

# ---- 使用 platform 模組（第 11 項；docs/handoff/08 第 3 節）----
platform_list=scripts/platform-modules.tsv
today=${CONFORMANCE_TODAY:-$(TZ=Asia/Taipei date +%F)}

# 待補清單有沒有 <遊戲>／<項目> 這一列
pending_has() { [[ -f "$pending" ]] && tail -n +2 "$pending" | awk -F'\t' -v g="$1" -v i="$2" '$1 == g && $2 == i {f = 1} END {exit !f}'; }
# 登記了 spec-stage 的遊戲
spec_stage() { [[ -f "$pending" ]] && tail -n +2 "$pending" | awk -F'\t' -v g="$1" '$1 == g && $2 == "spec-stage" {f = 1} END {exit !f}'; }
# 規格階段的目錄樹：games/<id>/ 只有 RULES.md 與 docs/**（允許清單，不看副檔名），且沒有 proto/<id 去掉連字號>/。
# 不合時印出第一個多出來的東西。
spec_tree_extra() {
  local id=$1 extra
  extra=$(find "games/$id" -mindepth 1 \( -type f -o -type l \) ! -path "games/$id/RULES.md" ! -path "games/$id/docs/*" | sort | head -n1)
  [[ -n "$extra" ]] && { echo "$extra"; return; }
  [[ -e "proto/${id//-/}" ]] && echo "proto/${id//-/}/"
}

shopt -s nullglob
ids=()
for d in games/*/; do ids+=("$(basename "$d")"); done
((${#ids[@]})) || { echo "games/ 底下沒有任何遊戲"; exit 1; }

# platform 模組清單：模組、自有實作（相對 games/<id>/）、擋下日、原因；日期要真的有這一天。
valid_ymd "$today" || { echo "CONFORMANCE_TODAY「$today」要寫成真的有這一天的 YYYY-MM-DD"; exit 1; }
if [[ ! -f $platform_list ]]; then
  err "缺 $platform_list（沒有項目也要保留表頭）"
else
  [[ "$(head -n1 "$platform_list")" == $'module\town_impl\tblock_after\treason' ]] || err "$platform_list 的表頭要是：module、own_impl、block_after、reason"
  while IFS=$'\t' read -r module own block_after reason extra; do
    [[ -z "$module$own" ]] && continue
    [[ -n $module && -n $own && -n $block_after && -n $reason && -z ${extra:-} ]] || { err "$platform_list：$module 四欄要齊全"; continue; }
    valid_ymd "$block_after" || err "$platform_list：$module 的擋下日「$block_after」要寫成真的有這一天的 YYYY-MM-DD"
  done < <(tail -n +2 "$platform_list")
fi

for id in "${ids[@]}"; do
  rules=games/$id/RULES.md
  [[ -f "$rules" ]] || { err "[$id] 缺 $rules（憲法「適用範圍與分層」）"; continue; }
  if spec_stage "$id"; then
    extra=$(spec_tree_extra "$id")
    if [[ -n "$extra" ]]; then
      err "[$id] 已離開規格階段（出現 $extra）：刪掉 $pending 的 spec-stage 列，完整規則生效；尚缺的項目逐項列進待補清單並附這個 PR 新增的裁決"
    else
      echo "::warning::[$id] 規格階段：只查了規章存在。第 14 條還缺：企劃書與設計產物、第 1、2、3 條的測試、弱網路、UI 檢查、純積分聲明、統計介面；不得上架（裁決 D-2026-12-08-G0-02）"
    fi
    continue
  fi
  rows=0 placeholders=0
  while IFS=$'\t' read -r line sec first cell; do
    rows=$((rows + 1))
    mapfile -t refs < <(grep -oE '`[^`]+`' <<<"$cell" | tr -d '`')
    if ((${#refs[@]} == 0)); then
      err "[$id] $rules:$line「$first」沒有指向測試或腳本（用反引號寫測試名或路徑）"; continue
    fi
    for r in "${refs[@]}"; do
      if [[ "$r" == 待建 ]]; then placeholders=$((placeholders + 1)); continue; fi # 佔位不是參照（第 9 項）
      resolve "$id" "$r"
      case $? in
        0) ;;
        2) err "[$id] $rules:$line「$first」指向的 \`$r\` 是目錄；要指到具體的檔案（目錄一建立就算通過，等於沒檢查）" ;;
        *) err "[$id] $rules:$line「$first」指向的 \`$r\` 不存在" ;;
      esac
    done
  done < <(test_cells "$rules")
  if ((placeholders > 0)) && ! pending_has "$id" placeholder; then
    err "[$id] $rules 有 $placeholders 處佔位（\`待建\`），但 $pending 沒有「$id／placeholder」這一列；佔位一定要登記，沒登記的遊戲不得放行（裁決 D-2026-12-08-F0-01）"
  elif ((placeholders == 0)) && pending_has "$id" placeholder; then
    err "[$id] $rules 已經沒有佔位，但 $pending 還留著「$id／placeholder」這一列；刪掉它"
  fi
  for n in 1 2 3; do
    test_cells "$rules" | awk -F'\t' -v n="第 $n 條" '$2 == "憲法條文對應" && $3 == n {found = 1} END {exit !found}' ||
      err "[$id] $rules 的「## 憲法條文對應」缺第 $n 條"
  done
  # 逐項檢查（第 10 項）：具備了就不得留著待補列；沒具備又沒登記就失敗；沒具備但登記了，由待補清單那段警告。
  for item in "${items[@]}"; do
    if "have_${item//-/_}" "$id"; then
      pending_has "$id" "$item" && err "[$id] 「$item」已經具備，但 $pending 還留著「$id／$item」這一列；刪掉它"
    elif ! pending_has "$id" "$item"; then
      err "[$id] $(missing_text "$item" "$id")；做不到就在 $pending 登記「$id／$item」並附裁決"
    fi
  done
  # 使用 platform 模組（第 11 項）：模組已交付（platform/<模組>/ 有 .go）、這款遊戲還留著同功能的自有實作、又沒有 import 它。
  # 擋下日（含）之前只警告，之後失敗。
  while IFS=$'\t' read -r module own block_after _; do
    [[ -z $module || $module == module ]] && continue
    [[ -n $(compgen -G "platform/$module/*.go") ]] || continue
    [[ -d "games/$id/$own" ]] || continue
    grep -rqE --include='*.go' "\"github.com/MiskaWu/realtime-arcade/platform/$module(/[^\"]*)?\"" "games/$id" && continue
    msg="[$id] games/$id/$own 是自己的實作，但 platform/$module 已經交付，改用它（docs/handoff/08 第 3 節；$block_after 後擋下）"
    if [[ $today > $block_after ]]; then err "$msg"; else echo "::warning::$msg"; fi
  done < <([[ -f $platform_list ]] && cat "$platform_list")
  if ((placeholders > 0)); then
    echo "[$id] 規章 $rows 條，其中 $placeholders 處佔位（待建），其餘指向存在的測試或腳本"
  else
    echo "[$id] 規章 $rows 條都指向存在的測試或腳本"
  fi
done

# ---- 待補清單 ----
[[ -f "$pending" ]] || { err "缺 $pending（沒有待補項目也要保留表頭）"; }
header=$'game\titem\treason\tlane\tdue\tdecision'
if [[ -f "$pending" ]]; then
  [[ "$(head -n1 "$pending")" == "$header" ]] || err "$pending 的表頭要是：${header//$'\t'/、}"
  while IFS=$'\t' read -r game item reason lane due decision extra; do
    [[ -z "$game$item" ]] && continue
    where="$pending：$game／$item"
    [[ -n "$game" && -n "$item" && -n "$reason" && -n "$lane" && -n "$due" && -n "$decision" && -z "${extra:-}" ]] ||
      { err "$where 六欄要齊全（遊戲、項目、原因、負責線、期限、裁決紀錄）"; continue; }
    [[ -d "games/$game" ]] || err "$where 的遊戲不存在"
    valid_ymd "$due" || err "$where 的期限「$due」要寫成真的有這一天的 YYYY-MM-DD"
    [[ -f "$decision" ]] || err "$where 的裁決紀錄 $decision 不存在"
    echo "::warning::[$game] 第 14 條「$item」未強制：$reason（負責：$lane，期限 $due）"
    if [[ "$item" != spec-stage ]] && spec_stage "$game"; then
      err "$where：同一款遊戲已登記 spec-stage，不得再有其他待補列（離開規格階段時刪掉 spec-stage 再逐項列）"
    fi
  done < <(tail -n +2 "$pending")
fi

# 只能變短：基準上已有的遊戲，新增的待補列要附這次新增的裁決紀錄。
if git rev-parse --verify -q "$base" >/dev/null; then
  if git cat-file -e "$base:$pending" 2>/dev/null && [[ -f "$pending" ]]; then
    old=$(git show "$base:$pending" | tail -n +2 | cut -f1,2 | sort -u)
    while IFS=$'\t' read -r game item _ _ _ decision; do
      grep -qxF "$game"$'\t'"$item" <<<"$old" && continue
      git cat-file -e "$base:games/$game" 2>/dev/null || continue # 新遊戲，不受限
      if git cat-file -e "$base:$decision" 2>/dev/null; then
        err "$pending：既有遊戲 $game 新增待補項目「$item」，要附這個 PR 新增的裁決紀錄（目前指向既有的 $decision）"
      fi
    done < <(tail -n +2 "$pending")
  fi
elif [[ "${CI:-}" == true ]]; then
  err "找不到 $base，無法確認待補清單只減不增（checkout 要 fetch-depth: 0）"
else
  echo "本機沒有 $base，略過「待補清單只能變短」；先 git fetch origin"
fi

# 有待補項目的遊戲不得上架。
# docs/fable-queue.md「## 待處理」表的第 3 欄（遊戲），略過表頭與分隔列
fable_pending() {
  awk -F'|' '/^## /{ on = ($0 ~ /^## 待處理/); n = 0; next } on && /^\|/ { n++; if (n > 2) { g = $4; gsub(/^[ \t]+|[ \t]+$/, "", g); print g } }' docs/fable-queue.md
}

if [[ -f release/manifest.json ]]; then
  [[ -f "$pending" ]] || pending=/dev/null
  while read -r g; do
    if cut -f1 "$pending" | grep -qxF "$g"; then
      err "release/manifest.json 列了 $g，但它還有第 14 條的待補項目（$pending），不得上架"
    fi
    if [[ -f docs/fable-queue.md ]] && fable_pending | grep -qxF "$g"; then
      err "release/manifest.json 列了 $g，但 docs/fable-queue.md 還有它的降級複核待 Fable 補做，不得上架"
    fi
  done < <(jq -r '.games[]? | if type == "object" then .id else . end' release/manifest.json)
fi

((bad)) && exit 1
echo "第 14 條：${#ids[@]} 款遊戲通過已強制的項目；未強制的項目見上方警告與 $pending"
