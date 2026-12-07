#!/usr/bin/env bash
# Stop：收工前強制 make verify-fast；失敗則 exit 2 把輸出丟回給 Claude 繼續修（憲法第 6 條）。
# 連續阻擋 8 次會被 Claude Code 覆寫（docs/references.md §5），屆時應停下來回報人。
set -uo pipefail
cd "${CLAUDE_PROJECT_DIR:-.}" || exit 0

# D1 之前還沒有程式碼可驗。
[[ -f go.mod || -f package.json ]] || exit 0
# 只改了文件就不跑。
if git diff --quiet HEAD -- . ':!docs' ':!games/*/docs' ':!*.md' 2>/dev/null && [[ -z "$(git ls-files --others --exclude-standard -- . ':!docs' ':!games/*/docs' ':!*.md')" ]]; then
  exit 0
fi

if ! out=$(timeout 170 make verify-fast 2>&1); then
  echo "make verify-fast 失敗，請修正後再結束（最後 60 行）：" >&2
  echo "$out" | tail -n 60 >&2
  exit 2
fi
exit 0
