#!/usr/bin/env bash
# make new-game ID=<id> KIND=<realtime|request|table>：產生空遊戲骨架。
# 內容：games/<id>/{game.mk,RULES.md,docs/{design-brief,roadmap,conformance}.md,docs/spec/game-rules.md,docs/design/,internal/sim/}、
# 協定骨架 proto/<協定套件>/v1/、.golangci.yml 的逐款規則（scripts/gen-golangci.sh）與該協定的 Go 產生碼。
# 範本在 scripts/templates/game/。協定套件名 = id 去掉連字號（ADR-0001）。已存在的遊戲或協定目錄一律拒絕。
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
# 中途失敗就清掉這次建立的半套目錄（上面已確認它們原本不存在）。
ok=0
trap 'if ((ok == 0)); then rm -r "games/$id" "proto/$proto" "gen/go/$proto" 2>/dev/null; scripts/gen-golangci.sh >/dev/null 2>&1; fi' EXIT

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

scripts/gen-golangci.sh || exit 1
# 協定的 Go 產生碼（gen/go/<協定套件>）：與 CI 的 gen-check 一致，一起提交。
go tool -modfile=tools/go.mod buf generate || exit 1
ok=1
echo "new-game：games/$id（$kind_zh）已建立。下一步：寫企劃書與規格，再開始實作；docs/conformance.md 是驗收清單。"
