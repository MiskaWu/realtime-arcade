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
echo "go=$(has '\.go$|^go\.(mod|sum)$|^tools/|^games/memory-rush/db/|^games/memory-rush/shared/|^platform/.+\.(go|ts|tsx|json|ya?ml)$')"
echo "web=$(has '^package\.json$|^pnpm-(lock|workspace)\.yaml$|^games/memory-rush/web/|^games/memory-rush/shared/|^platform/.+\.(go|ts|tsx|json|ya?ml)$')"
echo "proto=$(has '^proto/|^buf\.')"
echo "sim=$(has '^games/memory-rush/internal/sim/|^games/memory-rush/shared/|^proto/|^platform/.+\.(go|ts|tsx|json|ya?ml)$')"
echo "py=$(has '^games/memory-rush/bots/python/')"
