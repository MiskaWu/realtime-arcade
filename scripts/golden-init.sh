#!/usr/bin/env bash
# make golden-init GAME=<id>：第一次建立黃金重播。games/<id>/testdata/golden/ 已有 .replay.pb 就拒絕：
# 已有的判斷：工作樹、git 追蹤、基準 origin/main 任一有就算。覆寫既有黃金重播要走 make golden-update（憲法第 5 條，會先詢問擁有者）。
set -uo pipefail
cd "$(dirname "$0")/.." || exit 1
id=${1:-}
[[ -n $id ]] || { echo "用法：make golden-init GAME=<id>" >&2; exit 2; }
[[ -d games/$id ]] || { echo "找不到 games/$id" >&2; exit 1; }
[[ -d games/$id/cmd/replay ]] || { echo "games/$id/cmd/replay 不存在：這款遊戲還沒有重播錄製工具" >&2; exit 1; }
dir=games/$id/testdata/golden
# 「已有黃金重播」不能只看工作樹：已進 git 但被刪掉、或基準 origin/main 上有，也算已有（lessons L-029）。
have=""
compgen -G "$dir/*.replay.pb" >/dev/null && have="工作樹"
[[ -z $have && -n $(git ls-files -- ":(glob)$dir/*.replay.pb") ]] && have="git 已追蹤"
base=refs/remotes/origin/main
[[ -z $have ]] && git rev-parse --verify -q "$base" >/dev/null && git ls-tree -r --name-only "$base" -- "$dir" | grep -q '\.replay\.pb$' && have="基準 origin/main"
if [[ -n $have ]]; then
  echo "$dir 已有黃金重播（$have），golden-init 拒絕覆寫；規則真的變了才用 make golden-update（PR 需說明原因，憲法第 5 條）" >&2
  exit 1
fi
mkdir -p "$dir" || exit 1
go run "./games/$id/cmd/replay" record --out "$dir" || exit 1
echo "golden-init：$dir 已建立，請 git add 後提交"
