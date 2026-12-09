#!/usr/bin/env bash
# 審查的第一步：依 PR 的變更路徑決定要哪些審查者、各用什麼模型（docs/handoff/04「審查流程」、docs/handoff/11、docs/ai-workflow.md §4）。
# 用法：review-plan.sh <變更檔清單（一行一個路徑）> [輪次] [上一輪有必須修的審查者]；輸出 GitHub Actions 的 matrix=<JSON 陣列>。
#   輪次省略等於 1（審查 workflow 的呼叫方式），第 1 輪不帶第三個參數。第 2 輪起清單給的是上一輪之後的差異，只派一份差異複審，
#   差異碰到資安路徑、或上一輪資安有必須修時另加資安。第 2 輪起第三個參數必填（逗號分隔；上一輪沒有任何必須修寫 -）：
#   省略就當成「上一輪資安沒有必須修」會漏派資安核對（#36 第二輪就是這樣漏的），所以沒帶就失敗。
# 只讀路徑字串，不讀也不執行 PR 的任何檔案。
set -uo pipefail
(($# <= 3)) || { echo "參數太多：最多三個（變更檔清單、輪次、上一輪有必須修的審查者）" >&2; exit 1; }
files=$(sed '/^[[:space:]]*$/d' "${1:?用法：review-plan.sh <變更檔清單> [輪次] [上一輪有必須修的審查者]}")
round=${2:-1} prev=${3-}
[[ -n "$files" ]] || { echo "變更檔清單是空的" >&2; exit 1; }
[[ "$round" =~ ^[1-9][0-9]*$ ]] || { echo "輪次要是正整數：$round" >&2; exit 1; }
if ((round > 1)); then
  [[ -n "$prev" ]] || { echo "第 $round 輪要帶第三個參數：上一輪有必須修的審查者（逗號分隔），沒有就寫 -" >&2; exit 1; }
else
  [[ -z "$prev" ]] || { echo "第 1 輪沒有上一輪，不能帶上一輪有必須修的審查者" >&2; exit 1; }
fi
prev_security=false
if [[ -n "$prev" && "$prev" != - ]]; then
  # 整串只收小寫名稱、連字號與逗號：換行、空白等其他分隔在拆逗號時只會讀到一部分，可能漏派資安核對。
  [[ "$prev" =~ ^[a-z,-]+$ ]] || { echo "上一輪有必須修的審查者不認得：只收逗號分隔的名稱" >&2; exit 1; }
  IFS=, read -ra prevs <<<"$prev"
  ((${#prevs[@]})) || { echo "上一輪有必須修的審查者是空的：$prev" >&2; exit 1; }
  for r in "${prevs[@]}"; do
    case $r in
      security-reviewer) prev_security=true ;;
      general-reviewer | code-reviewer | architecture-reviewer | math-reviewer | design-reviewer) ;;
      *) echo "上一輪有必須修的審查者不認得：$r" >&2; exit 1 ;;
    esac
  done
fi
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
# 03 的憲法與權限、憲法本身），以及 scripts/。
# 搶記憶體的帳本與種子在 sim 底下（sim/ledger、sim/prf），種子揭露、下行編碼與連線限制在 room 的 room.go、encode.go、conn.go。
# token 的欄位、用途值與效期不論放在哪個套件，檔名都含 token（搶記憶體的 room/token.go、百家樂與老虎機接 platform/session 的
# app/tokens.go）：遊戲 internal 底下檔名含 token 的 Go 檔一律派資安，不再逐檔列（#88 資安審查必須修 1）。
# scripts/ 全部派資安：審查閘門、CI 與上架閘門、秘密與金流的檢查都在這裡，CI 跑的是 PR 自己那份；
# 要畫出「CI 跑不到」的例外，得跟著 workflow 與測試執行器重算誰呼叫誰，#45 三輪都畫不準（D-2026-12-08-Z-04）。
security='^\.github/|^\.claude/|^CONSTITUTION\.md$|^docs/handoff/0[23]-|^scripts/|/internal/(api|token|ratelimit|admin|gm|config|ledger|settle|fairness|seed|ids|store)/|^games/[^/]+/internal/sim/(ledger|prf)/|^games/[^/]+/internal/room/(room|encode|conn)\.go$|^games/[^/]+/internal/.*token[^/]*\.go$|^games/[^/]+/db/migrations/|^platform/(session|wsconn|backoffice|gm|runtime|ledger|fairness|sourcelimit)/|^deploy/|^release/|^infra/|(^|/)Dockerfile[^/]*$|^\.dockerignore$|(^|/)go\.(mod|sum)$|(^|/)package\.json$|pnpm-lock\.yaml$|pyproject\.toml$|uv\.lock$|^tools/|^\.gitleaks\.toml$'
needs_security() { has "$security"; }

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
