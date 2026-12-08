#!/usr/bin/env bash
# 審查的第一步：依 PR 的變更路徑決定要哪些審查者、各用什麼模型（docs/handoff/04「審查流程」、docs/handoff/11、docs/ai-workflow.md §4）。
# 用法：review-plan.sh <變更檔清單（一行一個路徑）> [輪次] [上一輪有必須修的審查者]；輸出 GitHub Actions 的 matrix=<JSON 陣列>。
#   輪次省略等於 1（審查 workflow 的呼叫方式）。第 2 輪起清單給的是上一輪之後的差異，只派一份差異複審，
#   差異碰到資安路徑、或上一輪資安有必須修（第三個參數，逗號或空白分隔）時另加資安。
# 只讀路徑字串，不讀也不執行 PR 的任何檔案。
set -uo pipefail
files=$(sed '/^[[:space:]]*$/d' "${1:?用法：review-plan.sh <變更檔清單> [輪次]}")
round=${2:-1} prev=${3:-}
[[ -n "$files" ]] || { echo "變更檔清單是空的" >&2; exit 1; }
[[ "$round" =~ ^[1-9][0-9]*$ ]] || { echo "輪次要是正整數：$round" >&2; exit 1; }
prev_security=false
for r in ${prev//,/ }; do
  case $r in
    security-reviewer) prev_security=true ;;
    general-reviewer | code-reviewer | architecture-reviewer | math-reviewer | design-reviewer) ;;
    *) echo "上一輪有必須修的審查者不認得：$r" >&2; exit 1 ;;
  esac
done
[[ -z "$prev" ]] || ((round > 1)) || { echo "第 1 輪沒有上一輪，不能帶上一輪有必須修的審查者" >&2; exit 1; }
has() { grep -qE "$1" <<<"$files"; }
all() { ! grep -qvE "$1" <<<"$files"; }

FABLE=claude-fable-5-2 OPUS=claude-opus-5-5 SONNET=claude-sonnet-5-5
# 核心路徑：sim、帳本、結算、協定、platform、同步（前端連線與狀態層）、規格。審查用與撰寫者（Opus）不同的模型。
core='^games/[^/]+/internal/(sim|room|ledger|settle|engine)/|^proto/|^platform/|^games/[^/]+/web/src/(net|state)/|^games/[^/]+/docs/spec/'
docs='\.md$|^docs/|^games/[^/]+/docs/|^art/'
# 治理與檢查：腳本、Makefile、各遊戲的能力宣告、代理設定。和文件一樣，程式與架構只派一份綜合審查；資安另外判斷。
governance="$docs|^scripts/|^Makefile$|\\.mk$|^\\.claude/"
# 數學：規則與數學規格、sim、帳本、結算、賠付表與輪帶、公平性。
math='/internal/sim/|/internal/(ledger|settle|engine|paytable)/|^platform/(ledger|fairness)/|/docs/spec/(game-rules|math)|/docs/math|paytable|reels'
# 資安：帳本、種子、token、連線限制、workflow 與權限、對外 API、後台、部署、依賴，信任邊界的文件（交接 02 的部署角色、
# 03 的憲法與權限、憲法本身），以及 scripts/ 底下除了排除清單以外的全部（審查閘門、CI 閘門、秘密與金流的檢查和它們的相依）。
# 搶記憶體的帳本與種子在 sim 底下（sim/ledger、sim/prf），種子揭露、下行編碼與連線限制在 room 的 room.go、encode.go、conn.go。
security='^\.github/|^\.claude/|^CONSTITUTION\.md$|^docs/handoff/0[23]-|/internal/(api|token|ratelimit|admin|gm|config|ledger|settle|fairness|seed|ids|store)/|^games/[^/]+/internal/sim/(ledger|prf)/|^games/[^/]+/internal/room/(room|encode|conn)\.go$|^games/[^/]+/db/migrations/|^platform/(session|wsconn|backoffice|gm|runtime|ledger|fairness)/|^deploy/|^release/|^infra/|(^|/)Dockerfile[^/]*$|^\.dockerignore$|(^|/)go\.(mod|sum)$|(^|/)package\.json$|pnpm-lock\.yaml$|pyproject\.toml$|uv\.lock$|^tools/|^\.gitleaks\.toml$'
# scripts/ 預設加資安：新寫的閘門腳本、抽進 scripts/lib/ 的閘門邏輯不會悄悄落到沒有資安的那一邊。
# 排除清單只放不經手秘密、權杖、審查結論與金流的治理檢查，每列寫理由；拿不準就不要放進來。
scripts_exempt=(
  'check-game-caps(\.test)?\.sh' # 核對能力宣告和目錄樹一致；改壞的結果是某層少跑或多跑，屬品質，由綜合審查看
  'check-game-conformance(\.test)?\.sh' 'conformance-pending\.tsv' # 第 14 條的遊戲門檻齊不齊；上架另有 prod 環境的人工核准，不經手秘密與權限
  'ci-changes(\.test)?\.sh' # 決定 PR 要跑哪幾層；改壞的結果是少跑測試，屬品質，必要檢查的結論仍由 workflow 自己產生
  'check-lessons\.sh' 'check-decisions(\.test)?\.sh' 'check-doc-tests\.sh' 'check-metrics-table(\.test)?\.sh' # 文件的格式與一致性
  'check-sim-purity\.sh' 'check-sim-tests(\.test)?\.sh' # sim 純度與「動 sim 要動測試」，屬程式品質
  'gen-golangci\.sh' 'new-game\.sh' 'scaffold\.test\.sh' 'golden-init(\.test)?\.sh' 'templates/.*' # 腳手架與產生器；depguard 規則的同步由 lint-games 擋
  'bench-report\.sh' 'perf-report\.sh' # 量測報表
)
scripts_all='^scripts/'
scripts_exempt_re="^scripts/($(IFS='|'; echo "${scripts_exempt[*]}"))$"
# 有一個檔是「scripts/ 底下、不在排除清單」就算碰到資安。
scripts_sensitive() { grep -E "$scripts_all" <<<"$files" | grep -qvE "$scripts_exempt_re"; }
needs_security() { has "$security" || scripts_sensitive; }

docs_only=false
all "$docs" && docs_only=true
if has "$core"; then code=$FABLE
elif ! $docs_only; then code=$OPUS
else code=$SONNET; fi
$docs_only && arch=$SONNET || arch=$OPUS

rows=()
if ((round > 1)); then
  # 差異複審：核對上一輪的必須修解掉了沒有、新改動有沒有犯四種錯；有數學推導的改動用數學，否則用綜合。
  # 差異碰到資安路徑照派資安；上一輪資安開的必須修，也由資安核對有沒有解掉。
  if has "$math"; then rows+=("math-reviewer $FABLE"); else rows+=("general-reviewer $code"); fi
  if needs_security || $prev_security; then rows+=("security-reviewer $OPUS"); fi
else
  if all "$governance"; then rows+=("general-reviewer $code")
  else rows+=("code-reviewer $code" "architecture-reviewer $arch"); fi
  needs_security && rows+=("security-reviewer $OPUS")
  has "$math" && rows+=("math-reviewer $FABLE")
  # 畫面：前端畫面層、ui-kit、設計稿、風格與素材。
  has '^games/[^/]+/web/src/(view|ui|app)/|^platform/web/ui-kit/|^games/[^/]+/docs/design/|^art/|\.css$' &&
    rows+=("design-reviewer $OPUS")
fi

printf 'matrix=%s\n' "$(printf '%s\n' "${rows[@]}" | jq -Rnc '[inputs | split(" ") | {reviewer: .[0], model: .[1], effort: "high"}]')"
