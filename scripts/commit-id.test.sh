#!/usr/bin/env bash
# commit-id.sh 的測試：量測輸出（games/*/perf/、games/*/docs/images/）不算 dirty，原始檔才算。
# 封閉：在 mktemp 的暫存 git repo 裡跑，不碰工作中的 repo。
set -uo pipefail
src=$(cd "$(dirname "$0")" && pwd)/commit-id.sh
tmp=$(mktemp -d) || exit 1
trap 'rm -r "$tmp"' EXIT
cd "$tmp" || exit 1
mkdir scripts && cp "$src" scripts/commit-id.sh
git init -q . && git add -A
git -c user.name=t -c user.email=t@example.invalid commit -q -m init || exit 1
fail() { echo "commit-id.test 失敗：$1"; exit 1; }

id=$(scripts/commit-id.sh) || fail "乾淨工作樹執行失敗"
[[ $id != *-dirty ]] || fail "乾淨工作樹不該是 dirty：$id"

mkdir -p games/g1/perf/results games/g1/docs/images
echo '{}' >games/g1/perf/results/r.json
echo x >games/g1/docs/images/shot.png
id=$(scripts/commit-id.sh) || fail "有量測輸出時執行失敗"
[[ $id != *-dirty ]] || fail "量測與截圖輸出不該讓 id 變 dirty：$id（排除寫法要用 games/*/perf/**）"

mkdir -p games/g1/internal && echo 'package x' >games/g1/internal/x.go
id=$(scripts/commit-id.sh) || fail "有原始檔變更時執行失敗"
[[ $id == *-dirty ]] || fail "未追蹤的原始檔該讓 id 變 dirty：$id"
echo "commit-id.test：通過"
