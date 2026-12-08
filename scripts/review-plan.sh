#!/usr/bin/env bash
# 審查的第一步：依 PR 的變更路徑決定要哪些審查者、各用什麼模型（docs/handoff/04「審查流程」、docs/handoff/11、docs/ai-workflow.md §4）。
# 用法：review-plan.sh <變更檔清單（一行一個路徑）> [輪次]；輸出 GitHub Actions 的 matrix=<JSON 陣列>。
#   輪次省略等於 1（審查 workflow 的呼叫方式）。第 2 輪起清單給的是上一輪之後的差異，只派一份差異複審。
# 只讀路徑字串，不讀也不執行 PR 的任何檔案。
set -uo pipefail
files=$(sed '/^[[:space:]]*$/d' "${1:?用法：review-plan.sh <變更檔清單> [輪次]}")
round=${2:-1}
[[ -n "$files" ]] || { echo "變更檔清單是空的" >&2; exit 1; }
[[ "$round" =~ ^[1-9][0-9]*$ ]] || { echo "輪次要是正整數：$round" >&2; exit 1; }
has() { grep -qE "$1" <<<"$files"; }
all() { ! grep -qvE "$1" <<<"$files"; }

FABLE=claude-fable-5-2 OPUS=claude-opus-5-5 SONNET=claude-sonnet-5-5
# 核心路徑：sim、帳本、結算、協定、platform、同步（前端連線與狀態層）、規格。審查用與撰寫者（Opus）不同的模型。
core='^games/[^/]+/internal/(sim|room|ledger|settle|engine)/|^proto/|^platform/|^games/[^/]+/web/src/(net|state)/|^games/[^/]+/docs/spec/'
docs='\.md$|^docs/|^games/[^/]+/docs/|^art/'
# 治理與檢查：腳本、Makefile、各遊戲的能力宣告、代理設定。和文件一樣只派一份綜合審查（程式與架構合併）。
governance="$docs|^scripts/|^Makefile$|\\.mk$|^\\.claude/"
# 數學：規則與數學規格、sim、帳本、結算、賠付表與輪帶、公平性。
math='/internal/sim/|/internal/(ledger|settle|engine|paytable)/|^platform/(ledger|fairness)/|/docs/spec/(game-rules|math)|/docs/math|paytable|reels'
# 資安：帳本、種子、token、workflow 與權限、對外 API、後台、部署、依賴，以及管審查閘門、秘密、金流的檢查腳本
# （審查 workflow 帶著秘密與寫入權執行 review-*、check-review-check）。其餘治理與檢查腳本不加（#43 的例子）。
security='^\.github/|^\.claude/|^CONSTITUTION\.md$|/internal/(api|token|ratelimit|admin|gm|config|ledger|settle|fairness|seed)/|^platform/(session|wsconn|backoffice|gm|runtime|ledger|fairness)/|^deploy/|^release/|^infra/|(^|/)Dockerfile[^/]*$|^\.dockerignore$|(^|/)go\.(mod|sum)$|(^|/)package\.json$|pnpm-lock\.yaml$|pyproject\.toml$|uv\.lock$|^tools/|^scripts/(review-|check-review-check|check-workflow-|check-no-secrets|check-public-patterns|public-patterns-allow|check-no-cashout|check-no-payment)|^\.gitleaks\.toml$'

docs_only=false
all "$docs" && docs_only=true
if has "$core"; then code=$FABLE
elif ! $docs_only; then code=$OPUS
else code=$SONNET; fi
$docs_only && arch=$SONNET || arch=$OPUS

rows=()
if ((round > 1)); then
  # 差異複審：核對上一輪的必須修解掉了沒有、新改動有沒有犯四種錯；有數學推導的改動用數學，否則用綜合。
  if has "$math"; then rows+=("math-reviewer $FABLE"); else rows+=("general-reviewer $code"); fi
else
  if all "$governance"; then rows+=("general-reviewer $code")
  else rows+=("code-reviewer $code" "architecture-reviewer $arch"); fi
  has "$security" && rows+=("security-reviewer $OPUS")
  has "$math" && rows+=("math-reviewer $FABLE")
  # 畫面：前端畫面層、ui-kit、設計稿、風格與素材。
  has '^games/[^/]+/web/src/(view|ui|app)/|^platform/web/ui-kit/|^games/[^/]+/docs/design/|^art/|\.css$' &&
    rows+=("design-reviewer $OPUS")
fi

printf 'matrix=%s\n' "$(printf '%s\n' "${rows[@]}" | jq -Rnc '[inputs | split(" ") | {reviewer: .[0], model: .[1], effort: "high"}]')"
