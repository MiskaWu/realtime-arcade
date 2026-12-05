#!/usr/bin/env bash
# CI 路徑過濾（docs/verification.md「變更範圍 → 必跑層」）。main 上一律全跑。
# 用法：ci-changes.sh <event_name> <base_ref>；輸出 GitHub Actions 的 key=value。
set -uo pipefail
event=${1:-push} base=${2:-}
if [[ "$event" != pull_request || -z "$base" ]]; then
  printf 'go=true\nweb=true\nproto=true\nsim=true\npy=true\n'; exit 0
fi
files=$(git diff --name-only "origin/$base...HEAD") || exit 1
has() { grep -qE "$1" <<<"$files" && echo true || echo false; }
echo "go=$(has '\.go$|^go\.(mod|sum)$|^tools/|^db/|^shared/')"
echo "web=$(has '^web/|^shared/')"
echo "proto=$(has '^proto/|^buf\.')"
echo "sim=$(has '^internal/sim/|^shared/|^proto/')"
echo "py=$(has '^bots/python/')"
