#!/usr/bin/env bash
# 每款遊戲 games/<id>/game.mk 的 CAPS_<id>（sim botai web py golden e2e sqlc buf server）要和目錄樹對得上（lessons L-031）。
# Makefile 只走訪宣告了能力的層；漏宣告時那一層什麼都不做、結束碼是 0，是安靜的綠燈。所以兩個方向都擋：
#   有標誌檔卻沒宣告 → 該層被略過；宣告了卻沒有標誌檔 → 該層對空氣跑。
# 標誌檔：sim=internal/sim  botai=internal/botai  web=web/package.json  py=bots/python/pyproject.toml
#         golden=testdata/golden/*.replay.pb  e2e=web/playwright.config.ts  sqlc=sqlc.yaml  buf=buf.gen.yaml
#         server=cmd/server/main.go（這款有可部署的伺服器；映像與部署線依它選遊戲）
# 沒有 game.mk 的遊戲（只有規格）不能有任何標誌檔。CHECK_ROOT 指定 repo 根目錄（腳本測試用）。
set -uo pipefail
root=${CHECK_ROOT:-$(cd "$(dirname "$0")/.." && pwd)}
cd "$root" || exit 1
shopt -s nullglob
declare -A marker=(
  [sim]="internal/sim" [botai]="internal/botai" [web]="web/package.json" [py]="bots/python/pyproject.toml"
  [golden]="testdata/golden/*.replay.pb" [e2e]="web/playwright.config.ts" [sqlc]="sqlc.yaml" [buf]="buf.gen.yaml" [server]="cmd/server/main.go"
)
caps_all=(sim botai web py golden e2e sqlc buf server)
bad=0 n=0
for d in games/*/; do
  id=$(basename "$d"); n=$((n + 1))
  declared=" "
  if [[ -f games/$id/game.mk ]]; then
    line=$(grep -E "^CAPS_$id[[:space:]]*:=" "games/$id/game.mk" | head -n1)
    [[ -n $line ]] || { echo "[$id] games/$id/game.mk 沒有 CAPS_$id 這一行（沒有任何能力也要寫成空的）"; bad=1; continue; }
    declared=" $(sed -E 's/^[^:]*:=[[:space:]]*//; s/[[:space:]]+$//' <<<"$line") "
    for c in $declared; do
      [[ " ${caps_all[*]} " == *" $c "* ]] || { echo "[$id] CAPS_$id 有不認得的能力「$c」（可用：${caps_all[*]}）"; bad=1; }
    done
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
