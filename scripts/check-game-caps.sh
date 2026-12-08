#!/usr/bin/env bash
# 每款遊戲 games/<id>/game.mk 的 CAPS_<id>（sim botai web py golden e2e sqlc buf server）要和目錄樹對得上（lessons L-031）。
# Makefile 只走訪宣告了能力的層；漏宣告時那一層什麼都不做、結束碼是 0，是安靜的綠燈。所以兩個方向都擋：
#   有標誌檔卻沒宣告 → 該層被略過；宣告了卻沒有標誌檔 → 該層對空氣跑。
# 標誌檔：sim=internal/sim  botai=internal/botai  web=web/package.json  py=bots/python/pyproject.toml
#         golden=testdata/golden/*.replay.pb  e2e=web/playwright.config.ts  sqlc=sqlc.yaml  buf=buf.gen.yaml
#         server=cmd/server/main.go（這款有可部署的伺服器；映像與部署線依它選遊戲）
# 沒有 game.mk 的遊戲（只有規格）不能有任何標誌檔。CHECK_ROOT 指定 repo 根目錄（腳本測試用）。
# 宣告以 make 求值後的結果為準（追蹤單 #51；lessons L-035）：不讀 game.mk 的字面。
set -uo pipefail
root=${CHECK_ROOT:-$(cd "$(dirname "$0")/.." && pwd)}
cd "$root" || exit 1
shopt -s nullglob
declare -A marker=(
  [sim]="internal/sim" [botai]="internal/botai" [web]="web/package.json" [py]="bots/python/pyproject.toml"
  [golden]="testdata/golden/*.replay.pb" [e2e]="web/playwright.config.ts" [sqlc]="sqlc.yaml" [buf]="buf.gen.yaml" [server]="cmd/server/main.go"
)
caps_all=(sim botai web py golden e2e sqlc buf server)
ids=()
for d in games/*/; do ids+=("$(basename "$d")"); done

# 宣告以 make 求值後的結果為準，不讀 game.mk 的字面（追蹤單 #51）：make 取的是最後一次賦值，
# 字面上第一行寫對、末尾又加一行空宣告（或 +=、override、在別款的 game.mk 裡改這款的）時，只有求值結果看得到。
# 求值方式和 Makefile 一樣：games/*/game.mk 依序 include。MAKEFLAGS 等清掉，免得外層 make 的旗標滲進來。
if ! eval_out=$(env -u MAKEFLAGS -u MAKELEVEL -u MFLAGS make -s -f - __caps_eval__ IDS="${ids[*]}" 2>&1 <<'EOF'
include $(wildcard games/*/game.mk)
$(foreach g,$(IDS),$(info ORIGIN:$(g)=$(origin CAPS_$(g))))
$(foreach g,$(IDS),$(info CAPS:$(g)=$(strip $(CAPS_$(g)))))
__caps_eval__: ; @:
EOF
); then
  echo "games/*/game.mk 讓 make 讀不了（語法或 include 錯誤），無法確認能力宣告："
  tail -n 5 <<<"$eval_out" | sed 's/^/  /'
  exit 1
fi
evaluated() { sed -n "s/^$1:$2=//p" <<<"$eval_out" | tail -n1; } # $1 ORIGIN 或 CAPS、$2 遊戲 id

bad=0 n=0
for id in "${ids[@]}"; do
  n=$((n + 1))
  declared=" "
  origin=$(evaluated ORIGIN "$id")
  if [[ -f games/$id/game.mk ]]; then
    [[ $origin != undefined && -n $origin ]] || { echo "[$id] games/$id/game.mk 沒有 CAPS_$id 這一行（沒有任何能力也要寫成空的）"; bad=1; continue; }
    declared=" $(evaluated CAPS "$id") "
    for c in $declared; do
      [[ " ${caps_all[*]} " == *" $c "* ]] || { echo "[$id] CAPS_$id 有不認得的能力「$c」（可用：${caps_all[*]}）"; bad=1; }
    done
  elif [[ $origin != undefined && -n $origin ]]; then
    echo "[$id] 沒有 games/$id/game.mk，但別款的 game.mk 設了 CAPS_$id（跨檔設定別款的能力）"; bad=1
  fi
  for c in "${caps_all[@]}"; do
    has=0
    for f in games/$id/${marker[$c]}; do [[ -e $f ]] && has=1; done # 沒有萬用字元的路徑 nullglob 不會丟掉，所以逐個用 -e 判斷
    if [[ $declared == *" $c "* ]]; then
      ((has)) || { echo "[$id] CAPS_$id 宣告了 $c，但找不到 games/$id/${marker[$c]}；該層會對空氣跑"; bad=1; }
    else
      ((has)) && { echo "[$id] 有 games/$id/${marker[$c]}，但 CAPS_$id 沒宣告 $c；該層會被略過、結束碼卻是 0（games/$id/game.mk 補上 $c）"; bad=1; }
    fi
  done
done
((bad)) && exit 1
echo "遊戲能力宣告：$n 款都和目錄樹一致"
