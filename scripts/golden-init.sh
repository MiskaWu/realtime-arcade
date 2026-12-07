#!/usr/bin/env bash
# make golden-init GAME=<id>：第一次建立黃金重播。games/<id>/testdata/golden/ 已有 .replay.pb 就拒絕：
# 覆寫既有黃金重播要走 make golden-update（憲法第 5 條，會先詢問擁有者）。
set -uo pipefail
cd "$(dirname "$0")/.." || exit 1
id=${1:-}
[[ -n $id ]] || { echo "用法：make golden-init GAME=<id>" >&2; exit 2; }
[[ -d games/$id ]] || { echo "找不到 games/$id" >&2; exit 1; }
[[ -d games/$id/cmd/replay ]] || { echo "games/$id/cmd/replay 不存在：這款遊戲還沒有重播錄製工具" >&2; exit 1; }
dir=games/$id/testdata/golden
if compgen -G "$dir/*.replay.pb" >/dev/null; then
  echo "$dir 已有黃金重播，golden-init 拒絕覆寫；規則真的變了才用 make golden-update（PR 需說明原因）" >&2
  exit 1
fi
mkdir -p "$dir" || exit 1
go run "./games/$id/cmd/replay" record --out "$dir" || exit 1
echo "golden-init：$dir 已建立，請 git add 後提交"
