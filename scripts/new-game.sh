#!/usr/bin/env bash
# make new-game ID=<id> KIND=<realtime|request|table>：產生空遊戲骨架。
# 內容：games/<id>/{game.mk,RULES.md,docs/{design-brief,roadmap,conformance}.md,docs/spec/game-rules.md,docs/design/,internal/sim/}、
# 協定骨架 proto/<協定套件>/v1/、.golangci.yml 的逐款規則（scripts/gen-golangci.sh）與該協定的 Go 產生碼。
# 範本在 scripts/templates/game/。協定套件名 = id 去掉連字號（ADR-0001）。已存在的遊戲或協定目錄一律拒絕。
# 同時在 scripts/conformance-pending.tsv 登記這款遊戲第 14 條還缺的項目（裁決 D-2026-12-08-F0-01）：規章的佔位 `待建`
# 對應 placeholder 這一列，其餘與 memory-rush 那組對齊（含 math-report、settle-once）；有待補項目的遊戲只能以試營運上架（憲法第 14 條）。期限用環境變數 DUE（YYYY-MM-DD），預設七天後。
set -uo pipefail
cd "$(dirname "$0")/.." || exit 1
id=${1:-} kind=${2:-}
[[ -n $id && -n $kind ]] || { echo "用法：make new-game ID=<id> KIND=<realtime|request|table>" >&2; exit 2; }
[[ $id =~ ^[a-z][a-z0-9]*(-[a-z0-9]+)*$ ]] || { echo "ID 只能是小寫英數與連字號、以字母開頭：$id" >&2; exit 2; }
case $kind in
  realtime) kind_zh="即時多人" ;;
  request)  kind_zh="請求回應" ;;
  table)    kind_zh="共用牌桌" ;;
  *) echo "KIND 要是 realtime、request、table 其中之一：$kind" >&2; exit 2 ;;
esac
proto=${id//-/}
[[ ! -e games/$id ]] || { echo "games/$id 已存在，拒絕覆寫" >&2; exit 1; }
[[ ! -e proto/$proto ]] || { echo "proto/$proto 已存在，拒絕覆寫" >&2; exit 1; }
t=scripts/templates/game

# 待補清單（第 14 條）：新遊戲剛產生時什麼都還沒有，缺的項目一次登記，裁決指向 D-2026-12-08-F0-01。
pending=scripts/conformance-pending.tsv
decision=docs/decisions/2026-12-08-F0-01.md
due=${DUE:-$(date -v+7d +%F 2>/dev/null || date -d '+7 days' +%F)}
source scripts/lib/date.sh || exit 1
valid_ymd "$due" || { echo "DUE 要寫成真的有這一天的 YYYY-MM-DD：$due" >&2; exit 2; }
[[ -f $decision ]] || { echo "缺 $decision" >&2; exit 1; }
if awk -F'\t' -v g="$id" '$1 == g {f = 1} END {exit !f}' "$pending"; then
  echo "$pending 已經有 $id 的列，拒絕覆寫" >&2; exit 1
fi
add_pending() { # 項目 原因
  printf '%s\t%s\t%s\t%s\t%s\t%s\n' "$id" "$1" "$2" "該遊戲的負責線" "$due" "$decision" >>"$pending"
}
drop_pending() { # 失敗時只拿掉這款遊戲的列
  [[ -f $pending ]] || return 0
  awk -F'\t' -v g="$id" '$1 != g' "$pending" >"$pending.tmp" && mv "$pending.tmp" "$pending"
}
# 中途失敗就清掉這次建立的半套目錄（上面已確認它們原本不存在）。
ok=0
trap 'if ((ok == 0)); then rm -r "games/$id" "proto/$proto" "gen/go/$proto" 2>/dev/null; drop_pending; scripts/gen-golangci.sh >/dev/null 2>&1; fi' EXIT

render() { # $1 範本 $2 目的
  mkdir -p "$(dirname "$2")" || exit 1
  sed -e "s/@ID@/$id/g" -e "s/@PROTO@/$proto/g" -e "s/@KIND@/$kind/g" -e "s/@KIND_ZH@/$kind_zh/g" "$1" >"$2" || exit 1
}

render $t/game.mk games/$id/game.mk
render $t/RULES.md games/$id/RULES.md
render $t/docs/design-brief.md games/$id/docs/design-brief.md
render $t/docs/roadmap.md games/$id/docs/roadmap.md
render $t/docs/conformance.md games/$id/docs/conformance.md
render $t/docs/design/README.md games/$id/docs/design/README.md
render $t/docs/spec/game-rules.md games/$id/docs/spec/game-rules.md
sed -e "s/@ID@/$id/g" -e "s/@KIND_ZH@/$kind_zh/g" "$t/kind/$kind.md" >>games/$id/docs/spec/game-rules.md || exit 1
render $t/internal-sim-doc.go.tmpl games/$id/internal/sim/doc.go
render $t/proto.proto proto/$proto/v1/$proto.proto

# 登記第 14 條還缺的項目。placeholder 對應規章裡的 `待建`；其餘與 memory-rush 那組對齊（含 math-report、settle-once）。
[[ -z $(tail -c1 "$pending") ]] || echo >>"$pending" # 檔尾沒有換行時補上
add_pending placeholder "規章表格的測試欄還是佔位（待建）；規格 PR 換成實際測試後刪掉這一列"
add_pending design-brief "企劃書還是範本，還沒寫"
add_pending design-artifacts "沒有 Design 版面與狀態稿"
add_pending weak-network "沒有四種網路條件的自動測試；共用套件 tools/netsim 未交付"
add_pending ui-check "沒有視覺回歸、無障礙、元件不重疊的檢查；tools/uicheck 未交付"
add_pending points-only-notice "對外頁面還沒有純積分聲明"
add_pending stats-interface "沒有統計介面（營運後台讀取用）"
add_pending math-review "沒有結論為通過的數學複核紀錄（docs/math-review/ 最新一份）"
add_pending math-report "第 3 條要求 CI 產生數學報告、未過不得合併；新遊戲還沒有報告產物（沒有押注的遊戲在規格 PR 以「不適用」加裁決刪列）"
add_pending settle-once "缺重複、亂序、重送下每局只結算一次的測試（沒有押注的遊戲在規格 PR 以「不適用」加裁決刪列）"

scripts/gen-golangci.sh || exit 1
# 協定的 Go 產生碼（gen/go/<協定套件>）：與 CI 的 gen-check 一致，一起提交。
go tool -modfile=tools/go.mod buf generate || exit 1
ok=1
echo "new-game：games/$id（$kind_zh）已建立，$pending 已登記 10 列待補項目（期限 $due）。下一步：寫企劃書與規格，再開始實作；docs/conformance.md 是驗收清單。"
