#!/usr/bin/env bash
# 憲法第 5 條：動到 games/<id>/internal/sim 非測試檔的變更，必須同時動到同一款遊戲的 _test.go 或 testdata/。用法：check-sim-tests.sh <base>
# 每款遊戲各自判斷：A 遊戲的測試不能替 B 遊戲的 sim 變更放行。
# 變更範圍：<base> 與 HEAD 的分岔點到工作樹，含未 commit 與未追蹤的檔：本機的 make verify-l0 與 verify-fast 也跑這支
# （經 pr-check.sh，lessons L-028），多半在 commit 之前；CI 的工作樹是乾淨的，結果與只看 commit 相同。
set -uo pipefail
base=${1:?用法：check-sim-tests.sh <base>}
cd "$(git rev-parse --show-toplevel)" || exit 1 # 未追蹤的檔要從根目錄列，路徑才和 git diff 的一致
fork=$(git merge-base "$base" HEAD) || exit 1
files=$({ git diff --name-only "$fork" && git ls-files --others --exclude-standard; } | sort -u) || exit 1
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
