#!/usr/bin/env bash
# CI 路徑過濾（docs/verification.md「變更範圍 → 必跑層」）。main 上一律全跑。
# 用法：ci-changes.sh <event_name> <base_ref>；輸出 GitHub Actions 的 key=value。路徑對所有 games/<id>/ 通用。
set -uo pipefail
event=${1:-push} base=${2:-}
if [[ "$event" != pull_request || -z "$base" ]]; then
  printf 'go=true\nweb=true\nproto=true\nsim=true\npy=true\n'; exit 0
fi
files=$(git diff --name-only "origin/$base...HEAD") || exit 1
# Makefile 與 games/<id>/game.mk 決定每一層走訪哪些遊戲、跑什麼指令，動到它們就全部的層都要跑（lessons L-031）。
ALL='^Makefile$|^games/[^/]+/game\.mk$'
has() { grep -qE "$1|$ALL" <<<"$files" && echo true || echo false; }
G='^games/[^/]+'
# 平台模組的程式與嵌進服務的頁面檔（任何一層的 static、templates：.js、.css、.html、圖，例如 platform/gm/server/static）；文件不算（docs/verification.md「platform/**」）
P="^platform/.+\\.(go|ts|tsx|js|css|html|json|ya?ml)\$|^platform/(.+/)?(static|templates)/"
echo "go=$(has "\\.go\$|^go\\.(mod|sum)\$|^tools/|$G/db/|$G/shared/|$P")"
echo "web=$(has "^package\\.json\$|^pnpm-(lock|workspace)\\.yaml\$|^tools/(netsim|uicheck)/|$G/web/|$G/shared/|$P")"
echo "proto=$(has '^proto/|^buf\.')"
echo "sim=$(has "$G/internal/sim/|$G/shared/|^proto/|$P")"
echo "py=$(has "$G/bots/python/")"
