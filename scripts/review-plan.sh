#!/usr/bin/env bash
# 審查 workflow 的第一步：依 PR 的變更路徑決定要哪些審查者、各用什麼模型（docs/ai-workflow.md「審查組合」，依 docs/handoff/11）。
# 用法：review-plan.sh <變更檔清單（一行一個路徑）>；輸出 GitHub Actions 的 matrix=<JSON 陣列>。
# 只讀路徑字串，不讀也不執行 PR 的任何檔案。
set -uo pipefail
files=$(sed '/^[[:space:]]*$/d' "${1:?用法：review-plan.sh <變更檔清單>}")
[[ -n "$files" ]] || { echo "變更檔清單是空的" >&2; exit 1; }
has() { grep -qE "$1" <<<"$files"; }

FABLE=claude-fable-5-2 OPUS=claude-opus-5-5 SONNET=claude-sonnet-5-5
# 核心路徑：sim、帳本、結算、協定、platform、同步（前端連線與狀態層）、規格。審查用與撰寫者（Opus）不同的模型。
core='^games/[^/]+/internal/(sim|room|ledger|settle|engine)/|^proto/|^platform/|^games/[^/]+/web/src/(net|state)/|^games/[^/]+/docs/spec/'
docs_only=true
grep -qvE '\.md$|^docs/|^games/[^/]+/docs/|^art/' <<<"$files" && docs_only=false

if has "$core"; then code=$FABLE
elif ! $docs_only; then code=$OPUS
else code=$SONNET; fi
$docs_only && arch=$SONNET || arch=$OPUS

rows=("code-reviewer $code" "architecture-reviewer $arch")
# 資安：api、token、限流、後台、部署、workflow 與權限、依賴、治理檢查本身。
has '^\.github/|^\.claude/|^CONSTITUTION\.md$|/internal/(api|token|ratelimit|admin|gm|config)/|^platform/(session|wsconn|backoffice|gm|runtime)/|^deploy/|^release/|^infra/|(^|/)go\.(mod|sum)$|(^|/)package\.json$|pnpm-lock\.yaml$|pyproject\.toml$|uv\.lock$|^tools/|^scripts/|^\.gitleaks\.toml$' &&
  rows+=("security-reviewer $OPUS")
# 數學：規則與數學規格、sim、帳本、結算、賠付表與輪帶、公平性。
has '/internal/sim/|/internal/(ledger|settle|engine|paytable)/|^platform/(ledger|fairness)/|/docs/spec/(game-rules|math)|/docs/math|paytable|reels' &&
  rows+=("math-reviewer $FABLE")
# 畫面：前端畫面層、ui-kit、設計稿、風格與素材。
has '^games/[^/]+/web/src/(view|ui|app)/|^platform/web/ui-kit/|^games/[^/]+/docs/design/|^art/|\.css$' &&
  rows+=("design-reviewer $OPUS")

printf 'matrix=%s\n' "$(printf '%s\n' "${rows[@]}" | jq -Rnc '[inputs | split(" ") | {reviewer: .[0], model: .[1], effort: "high"}]')"
