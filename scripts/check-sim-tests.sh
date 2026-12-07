#!/usr/bin/env bash
# 憲法第 5 條：動到 games/memory-rush/internal/sim 非測試檔的變更，必須同時動到 _test.go 或 games/memory-rush/testdata/。用法：check-sim-tests.sh <base>
set -uo pipefail
base=${1:?用法：check-sim-tests.sh <base>}
files=$(git diff --name-only "$base...HEAD") || exit 1
src=$(grep -E '^games/memory-rush/internal/sim/.*\.go$' <<<"$files" | grep -v '_test\.go$' || true)
[[ -z "$src" ]] && { echo "未動到 sim 原始碼"; exit 0; }
if grep -qE '^games/memory-rush/internal/sim/.*_test\.go$|^games/memory-rush/testdata/|^games/memory-rush/shared/testdata/' <<<"$files"; then
  echo "sim 變更附有測試"; exit 0
fi
echo "動到 sim 原始碼但沒有動到任何測試或 testdata（憲法第 5 條）："; echo "$src"
exit 1
