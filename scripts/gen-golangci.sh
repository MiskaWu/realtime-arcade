#!/usr/bin/env bash
# 依 games/* 產生 .golangci.yml 裡 depguard 的逐款規則（sim-pure、層次、隔離，範本在 scripts/templates/golangci-game.yml.tmpl）。
# depguard 的套件比對只有前綴、不能放萬用字元，所以每款遊戲一組規則；新增遊戲只要有目錄，重新產生即可。
# 用法：gen-golangci.sh [--check]；--check 只比對、不改檔（漂移就失敗）。
# 協定套件名 = 遊戲 id 去掉連字號（ADR-0001：識別字不加分隔）。
set -uo pipefail
cd "$(dirname "$0")/.." || exit 1
cfg=.golangci.yml tmpl=scripts/templates/golangci-game.yml.tmpl
begin='        # games:begin（scripts/gen-golangci.sh 產生，不要手改；make new-game 與 make gen-lint 會重產）'
end='        # games:end'
grep -qxF "$begin" "$cfg" && grep -qxF "$end" "$cfg" || { echo "$cfg 找不到 games:begin / games:end 標記" >&2; exit 1; }
body=$(mktemp) || exit 1
new=$(mktemp) || exit 1
trap 'rm -f "$body" "$new"' EXIT
n=0
for d in games/*/; do
  [[ -d $d ]] || continue
  id=$(basename "$d")
  [[ $id =~ ^[a-z][a-z0-9]*(-[a-z0-9]+)*$ ]] || { echo "games/$id：目錄名不合規則（小寫英數與連字號、以字母開頭，和 make new-game 一致）" >&2; exit 1; }
  n=$((n + 1))
  sed -e "s/@ID@/$id/g" -e "s/@PROTO@/${id//-/}/g" "$tmpl" >>"$body" || exit 1
done
awk -v b="$begin" -v e="$end" -v bodyfile="$body" '
  $0 == b { print; while ((getline line < bodyfile) > 0) print line; skip = 1; next }
  $0 == e { skip = 0 }
  !skip { print }' "$cfg" >"$new" || exit 1
if [[ ${1:-} == --check ]]; then
  if ! cmp -s "$new" "$cfg"; then echo "$cfg 的逐款規則與 games/* 不同步：跑 make gen-lint"; exit 1; fi
  echo "golangci 逐款規則與 games/* 同步（$n 款）"
  exit 0
fi
cp "$new" "$cfg" || exit 1
echo "已更新 $cfg（$n 款）"
