#!/usr/bin/env bash
# 憲法第 5 條：動到 games/<id>/internal/sim 非測試檔的變更，必須同時動到同一款遊戲的 _test.go 或 testdata/。用法：check-sim-tests.sh <base>
# 每款遊戲各自判斷：A 遊戲的測試不能替 B 遊戲的 sim 變更放行。
set -uo pipefail
base=${1:?用法：check-sim-tests.sh <base>}
files=$(git diff --name-only "$base...HEAD") || exit 1
ids=$(grep -oE '^games/[^/]+/internal/sim/' <<<"$files" | cut -d/ -f2 | sort -u || true)
[[ -z "$ids" ]] && { echo "未動到 sim 原始碼"; exit 0; }
bad=0 checked=0
for id in $ids; do
  src=$(grep -E "^games/$id/internal/sim/.*\.go\$" <<<"$files" | grep -v '_test\.go$' || true)
  [[ -z "$src" ]] && continue
  checked=$((checked + 1))
  if grep -qE "^games/$id/internal/sim/.*_test\.go\$|^games/$id/testdata/|^games/$id/shared/testdata/" <<<"$files"; then
    echo "$id：sim 變更附有測試"
  else
    echo "$id：動到 sim 原始碼但沒有動到任何測試或 testdata（憲法第 5 條）："; echo "$src"; bad=1
  fi
done
((checked)) || { echo "未動到 sim 原始碼"; exit 0; }
exit $bad
