#!/usr/bin/env bash
# 憲法第 14 條：每款遊戲必備的門檻（CI 的憲法閘門 gate，結果經 l0-static 成為必要檢查）。
# 這是骨架（裁決 docs/decisions/2026-12-08-G0-01.md）：今晚查得到的項目真的會擋；查不到的項目列在
# scripts/conformance-pending.tsv（待補清單），逐項印出 ::warning::，不擋合併；有待補項目的遊戲只能以試營運上架（第 6 項）。
#
# 會擋的項目：
#   1. 每款 games/<id>/ 都有 RULES.md。
#   2. RULES.md 每一張表，凡有「測試」或「腳本」欄的，每一列都要在該欄用反引號指向存在的東西：
#      Go 測試名（TestX、FuzzX、BenchmarkX，在 games/<id> 的 *_test.go 裡有 func）、repo 內的路徑、或 `make <目標>`。
#   3. RULES.md 的「## 憲法條文對應」有第 1、2、3 條三列（第 3 條沒有押注的遊戲寫「不適用」並指向證明的測試）。
#   4. 待補清單每一列六欄齊全（game、item、reason、lane、due、decision），遊戲與裁決紀錄都存在，期限是日期。
#   5. 既有遊戲的待補清單只能變短：相對分岔點（與 origin/main 的 merge-base）新增的列，要附這個 PR 新增的裁決紀錄。
#   6. release/manifest.json 存在時，裡面有待補項目的遊戲只能以試營運上架（憲法第 14 條 2026-12-10 修正案，
#      紀錄 docs/decisions/2026-12-10-Z-01.md）：寫成 {"id": "<遊戲>", "stage": "trial"}，而且大廳產生器
#      web-lobby/render.sh 要會標「試營運」（有 lobby-trial-）；規格階段的遊戲一律不得上架。stage 只能是 trial 或不寫。
#   7. docs/fable-queue.md「待處理」表裡有降級複核項目的遊戲，同樣只能以試營運上架（docs/ai-workflow.md §5；D-2026-12-10-Z-03）。
#   8. 規格階段（裁決 docs/decisions/2026-12-08-G0-02.md）：待補清單有一列 `<id>	spec-stage` 的遊戲，
#      只要 games/<id>/ 底下只有 RULES.md 與 docs/**、而且沒有 proto/<id 去掉連字號>/，就只查 RULES.md 存在，
#      不查第 2、3 項，並逐項警告第 14 條還缺什麼；目錄樹一出現其他檔就失敗（離開規格階段要刪掉這一列）。
#      spec-stage 不得與同一款遊戲的其他待補列並存。沒登記的遊戲不論有沒有程式碼，一律照完整規則。
#   9. 佔位（裁決 docs/decisions/2026-12-08-F0-01.md）：`make new-game` 產生的規章，測試欄寫反引號的 `待建`。
#      它不是參照：不查存在，也不算「已指向測試」。有佔位的遊戲，待補清單一定要有 `<id>	placeholder` 這一列
#      （new-game 會寫入），沒有就失敗；反過來，規章已經沒有佔位卻還留著那一列也失敗，要刪掉。
#      所以佔位一定看得見：待補清單的警告逐項印出，上架檢查（第 6 項）也擋得住。
#  10. 逐項檢查（B1、B4；items 登記表，漏寫 have_ 函式或說明一開始就失敗）：企劃書（docs/design-brief.md 存在，沒有 `…` 開頭的
#      範本佔位行）、設計產物（docs/design/ 除 README.md 與點檔（含點目錄）外有內容非空白的檔）、數學複核紀錄
#      （docs/math-review/ 最新一份的第一行是 `## 數學複核結論：通過`、後面沒有別的 `## ` 標題；
#      挑檔與完整規則見 have_math_review 上面的說明）。具備了就不得留著對應的待補列（要刪）；沒具備又沒登記待補列就失敗；
#      沒具備但登記了，只由待補清單那段警告（有待補項目的遊戲只能以試營運上架）。
#      B1 的「早於實作」只查存在，順序由審查者看 PR（07 的檢查方式欄）；B1 的「規格」還沒檢查（追蹤在 docs/handoff.md「沒人在做」的 conformance 一項）。
#  11. 使用 platform 模組（docs/handoff/08 第 3 節）：scripts/platform-modules.tsv 逐列寫模組、遊戲裡的自有實作路徑、
#      擋下日。模組交付（platform/<模組>/ 有非測試的 .go）後，遊戲還留著自有實作、又沒有任何非測試檔真的 import 它：
#      擋下日（含）以前警告，之後失敗。對基準刪列或延後擋下日，要附這個 PR 新增的裁決（比照待補清單）。
#      CONFORMANCE_TODAY 可指定今天（腳本測試用，預設台北時間）。
#  12. 規章測試欄的路徑參照只收 repo 底下的非空實檔：目錄、絕對路徑、`..`、符號連結、空檔都不算。
#      還沒限定只收測試或腳本檔名（lessons L-034 的缺口）。
# 還缺的項目（弱網路、UI 檢查、純積分聲明、統計介面、第 1–3 條的數學報告與每局只結算一次）等 tools/netsim、tools/uicheck 等交付後，
# 在 items 加一項並刪掉對應的待補列。
# CHECK_ROOT 指定 repo 根目錄（腳本測試用）；CONFORMANCE_BASE 指定比對基準（預設是 HEAD 與 refs/remotes/origin/main 的分岔點）。
set -uo pipefail
here=$(cd "$(dirname "$0")" && pwd) || exit 1
source "$here/lib/date.sh" || exit 1
root=${CHECK_ROOT:-$(cd "$here/.." && pwd)}
cd "$root" || exit 1
rootp=$(pwd -P) # 路徑參照解析後要在這底下（符號連結、.. 跳不出去）
# 比對基準是分岔點（git merge-base origin/main HEAD），不是主線頂端：主線在分岔後改了清單、分支沒動，不是分支新增或刪除。
# 拿頂端比，#116 移掉老虎機 stats-interface 那列後，在它之前開的分支都被誤判成「新增待補項目」。
# 兩種 checkout 都對：PR 頂端（本機的 verify、證據表）的分岔點就是開分支的地方；合併結果（CI 的 l0，checkout 的預設）
# 已經包含主線，分岔點就是主線那顆。找不到分岔點（沒有 origin/main、淺層 clone）時退回 origin/main 本身，後面照舊處理。
main_ref=refs/remotes/origin/main
if [[ -n ${CONFORMANCE_BASE:-} ]]; then
  base=$CONFORMANCE_BASE
else
  base=$(git merge-base "$main_ref" HEAD 2>/dev/null) || base=$main_ref
fi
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

# $1 遊戲 id、$2 參照。0 = 存在且合格；1 = 不存在；2 = 目錄；3 = 絕對路徑；4 = 含 ..；5 = 符號連結或實際路徑在 repo 外；6 = 空檔。
# 路徑參照只收 repo 底下的實檔：目錄、絕對路徑、..、符號連結、空檔都不是證據（#25、#36 的資安審查；L-034）。
# 還沒做的：只接受測試或腳本檔名（目前任何非空檔都收），列在 L-034 的缺口。
resolve() {
  local id=$1 ref=$2 p dirp
  if [[ "$ref" =~ ^((Test|Fuzz|Benchmark)[A-Za-z0-9_]+)(/.*)?$ ]]; then
    grep -rqE --include='*_test.go' "^func ${BASH_REMATCH[1]}\(" "games/$id"
  elif [[ "$ref" =~ ^make\ ([a-z0-9-]+) ]]; then
    grep -qE "^${BASH_REMATCH[1]}:" Makefile 2>/dev/null
  else
    p=${ref%%#*}
    [[ $p == /* ]] && return 3
    [[ "/$p/" == */../* ]] && return 4
    [[ -L $p ]] && return 5
    [[ -d $p ]] && return 2
    [[ -f $p ]] || return 1
    dirp=$(cd "$(dirname "$p")" 2>/dev/null && pwd -P) && [[ "$dirp/" == "$rootp"/* ]] || return 5
    nonblank "$p" || return 6
  fi
}

# 檔案裡至少有一個非空白字元（只有換行的檔不算內容；LC_ALL=C 讓圖檔等二進位也照位元組判斷）
nonblank() { LC_ALL=C grep -q '[^[:space:]]' "$1"; }

# ---- 逐項檢查（第 10 項）：待補項目名 → 具備與否 ----
# 新增一項檢查 = 在 items 加名字，並寫 have_<名字>（連字號換底線）與 missing_text 的 case；
# 漏寫任何一個，腳本一開始就失敗（下面的登記表自檢），不會默默少檢查。
items=(design-brief design-artifacts math-review)
have_design_brief() { [[ -f "games/$1/docs/design-brief.md" ]] && ! grep -q '^…' "games/$1/docs/design-brief.md"; }
# 設計稿：docs/design/ 底下、README.md 與點檔（含點目錄裡的檔）以外，至少一個有內容的檔
have_design_artifacts() {
  local f
  while IFS= read -r f; do nonblank "$f" && return 0; done < <(find "games/$1/docs/design" -type f ! -name 'README.md' -not -path '*/.*' 2>/dev/null)
  return 1
}
# 數學複核紀錄（裁決 docs/decisions/2026-12-09-Z-07.md；lessons L-036）。不判讀 Markdown。
# 內容：最新一份要同時符合兩條。
#   一、第一行去掉檔頭 BOM 與行尾的空白、tab、CR 之後，逐位元組等於「## 數學複核結論：通過」。
#   二、第一行以外，沒有別的行以「## 」開頭（行首空白不計）。用來擋「把下一輪貼在同一份後面」，不看標題寫什麼字。
# 挑最新一份：games/<id>/docs/math-review/ 裡數字開頭的 .md，先比檔名的日期，同一天再比 -r<輪次> 的數字（照數值，沒寫算 0）。
# -r 要小寫、數字後面要緊接「-」或「.」（有多個取第一個符合的）；其他寫法輪次算 0。
# 下面三種都不算具備：最新的有兩份並列；有數字開頭、但不是 <YYYY-MM-DD>.md 或 <YYYY-MM-DD>-….md 的 .md；
# 最新一份是符號連結或不是一般檔。
# 防誠實的疏失（讀到引用的前次結論、把「通過，但…」當通過、多輪寫在一份、挑到舊的一份），不防刻意偽裝：
# 能寫這個檔的人本來就能寫一行「通過」，真不真由審查看。
have_math_review() {
  local LC_ALL=C f base date round latest="" best_date="" best_round=0 tie=0 first line rest
  local name_re='^([0-9]{4}-[0-9]{2}-[0-9]{2})(-.*)?\.md$' round_re='-r([0-9]+)[-.]'
  for f in games/$1/docs/math-review/[0-9]*.md; do
    base=${f##*/}
    [[ $base =~ $name_re ]] || return 1
    date=${BASH_REMATCH[1]} round=0
    [[ $base =~ $round_re ]] && round=$((10#${BASH_REMATCH[1]}))
    if [[ -z $latest || $date > $best_date ]] || [[ $date == "$best_date" && $round -gt $best_round ]]; then
      latest=$f best_date=$date best_round=$round tie=0
    elif [[ $date == "$best_date" && $round -eq $best_round ]]; then
      tie=1
    fi
  done
  [[ -n $latest && $tie -eq 0 && -f $latest && ! -L $latest ]] || return 1
  {
    IFS= read -r first || [[ -n $first ]] || return 1
    first=${first#$'\xef\xbb\xbf'}
    while [[ $first == *[$' \t\r'] ]]; do first=${first%?}; done
    [[ $first == '## 數學複核結論：通過' ]] || return 1
    while IFS= read -r line || [[ -n $line ]]; do
      rest=${line#"${line%%[![:space:]]*}"}
      [[ $rest != '## '* ]] || return 1
    done
  } <"$latest"
}
missing_text() { # $1 項目、$2 遊戲
  case $1 in
    design-brief) echo "缺企劃書（games/$2/docs/design-brief.md 不存在，或還有以「…」開頭的佔位行，也就是還是範本）" ;;
    design-artifacts) echo "缺設計產物（games/$2/docs/design/ 除了 README.md 與點檔以外，沒有任何非空的稿；README.md、點檔、只有空白的檔、空目錄都不算）" ;;
    math-review) echo "缺數學複核紀錄（games/$2/docs/math-review/ 最新一份要第一行就是「## 數學複核結論：通過」、後面沒有別的「## 」標題；檔名是 <YYYY-MM-DD>.md 或 <YYYY-MM-DD>-….md，同一天多輪加 -r<輪次>（小寫、數字後面緊接 - 或 .，其他寫法輪次算 0），最新的兩份並列、數字開頭但格式不合、符號連結都不算）" ;;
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
  while IFS=$'\t' read -r module own block_after reason extra || [[ -n ${module:-} ]]; do # 最後一列沒換行也要讀到
    [[ -z "$module$own" ]] && continue
    [[ -n $module && -n $own && -n $block_after && -n $reason && -z ${extra:-} ]] || { err "$platform_list：$module 四欄要齊全"; continue; }
    valid_ymd "$block_after" || err "$platform_list：$module 的擋下日「$block_after」要寫成真的有這一天的 YYYY-MM-DD"
    # 鍵是「模組＋自有實作」：同一個模組可以有多列（例如 Go 與前端各一處），但同一個鍵不能出現兩次
    [[ $'\n'"${seen_keys:-}" == *$'\n'"$module"$'\t'"$own"$'\n'* ]] && err "$platform_list：「$module／$own」重複出現；每個「模組＋自有實作」只能一列"
    seen_keys+="$module"$'\t'"$own"$'\n'
  done < <(tail -n +2 "$platform_list")
  # 只能收緊：基準上有的列，不得刪掉、不得把擋下日延後，除非這個 PR 新增了裁決紀錄（比照待補清單，不能是更弱的第二套豁免）。
  if git rev-parse --verify -q "$base" >/dev/null && git cat-file -e "$base:$platform_list" 2>/dev/null; then
    new_decision=0
    for f in docs/decisions/*.md; do git cat-file -e "$base:$f" 2>/dev/null || { new_decision=1; break; }; done
    while IFS=$'\t' read -r bm bown bb _ || [[ -n ${bm:-} ]]; do
      [[ -z $bm ]] && continue
      cur=$(awk -F'\t' -v m="$bm" -v o="$bown" '$1 == m && $2 == o { print $3; exit }' "$platform_list") # 用「模組＋自有實作」找同一列
      if [[ -z $cur ]]; then why="刪掉了「$bm／$bown」這一列（或改掉了它的自有實作路徑）"
      elif [[ $cur > $bb ]]; then why="把「$bm／$bown」的擋下日從 $bb 延後到 $cur"
      else continue; fi
      ((new_decision)) || err "$platform_list：$why，要附這個 PR 新增的裁決紀錄（docs/decisions/）；不能默默放寬"
    done < <(git show "$base:$platform_list" | tail -n +2)
  fi
fi

# items 登記表自檢：登記了項目卻漏寫 have_ 函式或 missing_text 說明，一開始就失敗，不讓檢查無聲失效。
for item in "${items[@]}"; do
  declare -F "have_${item//-/_}" >/dev/null || err "items 登記了「$item」，但沒有 have_${item//-/_} 函式"
  [[ -n $(missing_text "$item" x) ]] || err "items 登記了「$item」，但 missing_text 沒有它的說明"
done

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
        3) err "[$id] $rules:$line「$first」指向的 \`$r\` 是絕對路徑；要寫 repo 底下的相對路徑" ;;
        4) err "[$id] $rules:$line「$first」指向的 \`$r\` 不得含 ..；要寫 repo 底下的相對路徑" ;;
        5) err "[$id] $rules:$line「$first」指向的 \`$r\` 是符號連結，或實際路徑不在 repo 底下；要指到 repo 裡的實檔" ;;
        6) err "[$id] $rules:$line「$first」指向的 \`$r\` 是空檔；空檔不是證據" ;;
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
    declare -F "have_${item//-/_}" >/dev/null || continue # 漏寫的已在上面的自檢報錯
    if "have_${item//-/_}" "$id"; then
      pending_has "$id" "$item" && err "[$id] 「$item」已經具備，但 $pending 還留著「$id／$item」這一列；刪掉它"
    elif ! pending_has "$id" "$item"; then
      err "[$id] $(missing_text "$item" "$id")；做不到就在 $pending 登記「$id／$item」並附裁決"
    fi
  done
  # 使用 platform 模組（第 11 項）：模組已交付（platform/<模組>/ 有 .go）、這款遊戲還留著同功能的自有實作、又沒有 import 它。
  # 擋下日（含）之前只警告，之後失敗。
  while IFS=$'\t' read -r module own block_after _ || [[ -n ${module:-} ]]; do
    [[ -z $module || $module == module ]] && continue
    [[ -n $(find "platform/$module" -name '*.go' ! -name '*_test.go' 2>/dev/null | head -n1) ]] || continue # 交付 = 有非測試的 .go
    [[ -e "games/$id/$own" ]] || continue
    # 只認非測試檔裡真的 import 行（可帶別名或 import 關鍵字）；註解與測試檔不算改用
    grep -rEq --include='*.go' --exclude='*_test.go' "^[[:space:]]*(import[[:space:]]+)?([A-Za-z_.][A-Za-z0-9_]*[[:space:]]+)?\"github.com/MiskaWu/realtime-arcade/platform/$module(/[^\"]*)?\"" "games/$id" && continue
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
  while IFS=$'\t' read -r game item reason lane due decision extra || [[ -n ${game:-} ]]; do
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
    while IFS=$'\t' read -r game item _ _ _ decision || [[ -n ${game:-} ]]; do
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

# 上架清單（第 6、7 項）：有待補項目或 Fable 降級複核待補的遊戲只能以試營運上架；規格階段的遊戲不得上架。
# docs/fable-queue.md「## 待處理」表的第 3 欄（遊戲），略過表頭與分隔列
fable_pending() {
  awk -F'|' '/^## /{ on = ($0 ~ /^## 待處理/); n = 0; next } on && /^\|/ { n++; if (n > 2) { g = $4; gsub(/^[ \t]+|[ \t]+$/, "", g); print g } }' docs/fable-queue.md
}

if [[ -f release/manifest.json ]]; then
  [[ -f "$pending" ]] || pending=/dev/null
  # 嚴格解析：形狀不對就失敗，不能靜靜跳過。部署端（deploy/ci/services.sh）只讀 id，這裡讀得比它多，
  # 解析失敗若不擋，就成了「檢查看不懂、部署照樣上架」（#150 審查）。名稱規則與 services.sh 的 name_re 相同。
  if ! manifest_rows=$(jq -r --arg re '^[a-z][a-z0-9-]*$' '
      if (.games | type) != "array" then error("games 要是陣列") else .games[] end
      | if type == "string" then {id: ., stage: ""}
        elif type == "object" and (.id | type) == "string" and ((has("stage") | not) or (.stage | type) == "string") then {id, stage: (.stage // "")}
        else error("每一項要是遊戲名稱，或 id 為字串、stage 不寫或為字串的物件：\(tojson)") end
      | if (.id | test($re)) then . else error("遊戲名稱只能是小寫英數與連字號：\(.id | tojson)") end
      | [.id, .stage] | @tsv' release/manifest.json); then
    # jq 的錯誤訊息直接印到 stderr（就在下一行之前），不併進 manifest_rows：成功時若有警告，會被當成遊戲名稱。
    err "release/manifest.json 的格式不對，不得上架（原因見上一行 jq 的訊息）"
    manifest_rows=""
  fi
  while IFS=$'\t' read -r g stage; do
    [[ -z "$g" ]] && continue
    case "$stage" in
    '' | trial) ;;
    *) err "release/manifest.json 的 $g：stage 只能是 trial 或不寫（寫的是「$stage」）" ;;
    esac
    # 試營運（憲法第 14 條，2026-12-10 修正案）：有待補項目的遊戲只能標 trial 上架，大廳要會標「試營運」；規格階段一律不得上架。
    # Fable 降級複核待補的遊戲視同有待補項目，同樣只能以試營運上架（擁有者 2026-12-10「照樣試營運上」，D-2026-12-10-Z-03）。
    in_pending=0 fq=0
    tail -n +2 "$pending" | cut -f1 | grep -qxF "$g" && in_pending=1
    [[ -f docs/fable-queue.md ]] && fable_pending | grep -qxF "$g" && fq=1
    if ((in_pending)) && spec_stage "$g"; then
      err "release/manifest.json 列了 $g，但它還在規格階段（$pending 有 spec-stage），不得上架，試營運也不行"
    elif ((in_pending || fq)); then
      if [[ "$stage" != trial ]]; then
        ((in_pending)) && err "release/manifest.json 列了 $g，但它還有第 14 條的待補項目（$pending）：只能以試營運上架，寫成 {\"id\": \"$g\", \"stage\": \"trial\"}"
        ((fq)) && err "release/manifest.json 列了 $g，但 docs/fable-queue.md 還有它的降級複核待 Fable 補做：只能以試營運上架，寫成 {\"id\": \"$g\", \"stage\": \"trial\"}"
      elif ! { [[ -f web-lobby/render.sh ]] && grep -qF 'lobby-trial-' web-lobby/render.sh; }; then
        err "release/manifest.json 把 $g 標成試營運，但大廳產生器 web-lobby/render.sh 還不會標「試營運」（找不到 lobby-trial-），不得上架"
      else
        ((in_pending)) && echo "::warning::[$g] 以試營運上架：第 14 條還有待補項目（$pending）"
        ((fq)) && echo "::warning::[$g] 以試營運上架：docs/fable-queue.md 還有它的降級複核待 Fable 補做"
      fi
    elif [[ "$stage" == trial ]]; then
      echo "::warning::[$g] 標了試營運，但待補清單與 Fable 待處理都已經沒有它：拿掉 release/manifest.json 的 stage"
    fi
  done <<<"$manifest_rows"
fi

((bad)) && exit 1
echo "第 14 條：${#ids[@]} 款遊戲通過已強制的項目；未強制的項目見上方警告與 $pending"
