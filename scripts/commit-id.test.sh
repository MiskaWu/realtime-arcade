#!/usr/bin/env bash
# commit-id.sh 的測試：量測輸出（games/*/perf/、games/*/docs/images/）不算 dirty，原始檔才算。
# 封閉：在 mktemp 的暫存 git repo 裡跑，不碰工作中的 repo。
set -uo pipefail
# 在 git hook 裡跑時 GIT_DIR 等變數指向真的 repo，不清掉的話暫存 repo 的操作會做到真的 repo 上（lessons L-020）。
while read -r v; do unset "$v"; done < <(git rev-parse --local-env-vars)
export GIT_CONFIG_GLOBAL=/dev/null GIT_CONFIG_NOSYSTEM=1
fail() { echo "commit-id.test 失敗：$1"; exit 1; }
src=$(cd "$(dirname "$0")" && pwd)/commit-id.sh
tmp=$(mktemp -d) || exit 1
trap 'rm -r "$tmp"' EXIT
# 暫存目錄不能落在任何 repo 裡，否則 git 指令會找到上層的 repo。
git -C "$tmp" rev-parse --git-dir >/dev/null 2>&1 && fail "暫存目錄 $tmp 在某個 git repo 裡"
mkdir "$tmp/scripts" && cp "$src" "$tmp/scripts/commit-id.sh"
git -C "$tmp" init -q . && git -C "$tmp" add -A
git -C "$tmp" -c user.name=t -c user.email=t@example.invalid -c commit.gpgsign=false commit -q -m init || exit 1
cd "$tmp" || exit 1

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
