#!/usr/bin/env bash
# 憲法第 5 條：動到 games/<id>/internal/sim 非測試檔的變更，必須同時動到同一款遊戲的 _test.go 或 testdata/。用法：check-sim-tests.sh <base>
# 每款遊戲各自判斷：A 遊戲的測試不能替 B 遊戲的 sim 變更放行。
# 變更範圍：<base> 與 HEAD 的分岔點到工作樹，含未 commit 與未追蹤的檔：本機的 make verify-l0 與 verify-fast 也跑這支
# （經 pr-check.sh，lessons L-028），多半在 commit 之前。CI（PR_BASE 有值）只看分岔點到 HEAD 的 commit：
# PR 的變更就是 commit 的變更，前面步驟在工作樹留下的檔不算。
set -uo pipefail
base=${1:?用法：check-sim-tests.sh <base>}
# 未追蹤的檔要從根目錄列，路徑才和 git diff 的一致；根目錄是空的時不能 cd ""（會留在原地往下跑）。
top=$(git rev-parse --show-toplevel) && [[ -n $top ]] || { echo "check-sim-tests：找不到 repo 的根目錄（不在 git repo 裡？）" >&2; exit 1; }
cd "$top" || exit 1
fork=$(git merge-base "$base" HEAD) || exit 1
if [[ -n ${PR_BASE:-} ]]; then
  files=$(git diff --name-only "$fork" HEAD) || exit 1
else
  files=$({ git diff --name-only "$fork" && git ls-files --others --exclude-standard; } | sort -u) || exit 1
fi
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
