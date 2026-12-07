#!/usr/bin/env bash
# Stop：收工前強制 make verify-fast；失敗則 exit 2 把輸出丟回給 Claude 繼續修（憲法第 6 條）。
# 範圍是相對 origin/main 的全部變更：已 commit、未 commit、未追蹤都算。只看未 commit 的話，
# 先 commit 再收工就能整個跳過檢查。
# 連續阻擋 8 次會被 Claude Code 覆寫（docs/references.md §5），屆時應停下來回報人。
set -uo pipefail
cd "${CLAUDE_PROJECT_DIR:-.}" || exit 0

[[ -f go.mod || -f package.json ]] || exit 0

base=$(scripts/verify-base.sh)
changed=$({ git diff --name-only "$base" -- 2>/dev/null; git ls-files --others --exclude-standard; } | sort -u)
# 只改了文件就不跑。
code=$(grep -vE '^docs/|^games/[^/]+/docs/|\.md$' <<<"$changed" || true)
[[ -z "$code" ]] && exit 0

if ! out=$(timeout 170 make verify-fast 2>&1); then
  echo "make verify-fast 失敗，請修正後再結束（最後 60 行）：" >&2
  echo "$out" | tail -n 60 >&2
  exit 2
fi
exit 0
