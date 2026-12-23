#!/usr/bin/env bash
# 審查的第一步：每張 PR 派一份審查、一輪，依變更路徑決定這份審查要特別看的重點與模型
#   （docs/handoff/04「審查流程」、docs/ai-workflow.md §4、D-2026-12-11-Z-01）。
# 用法：review-plan.sh <變更檔清單（一行一個路徑）> [輪次] [第一輪的審查角色]；輸出 GitHub Actions 的 matrix=<JSON 陣列>，永遠只有一列。
#   角色是 reviewer，碰到資安路徑加 -security（多看憑證、權限、秘密、限流），碰到數學路徑加 -math（多看機率與結算）。
#   輪次省略等於 1（審查 workflow 的呼叫方式），第 1 輪不帶第三個參數。
#   第 2 輪只在第一輪有必須修時才有：清單給第一輪之後的差異，第三個參數寫第一輪的角色，派同一個角色只複查那幾條的修法
#   （提示用 review-prompt.sh recheck；差異裡不屬於修法的改動列為必須修，免得沒人審就合進去）。沒有第三輪：第二輪還不過交協調線決定（04 第 6 點）。
# 只讀路徑字串，不讀也不執行 PR 的任何檔案。
set -uo pipefail
(($# <= 3)) || { echo "參數太多：最多三個（變更檔清單、輪次、第一輪的審查角色）" >&2; exit 1; }
files=$(sed '/^[[:space:]]*$/d' "${1:?用法：review-plan.sh <變更檔清單> [輪次] [第一輪的審查角色]}")
round=${2:-1} prev=${3-}
[[ -n "$files" ]] || { echo "變更檔清單是空的" >&2; exit 1; }
[[ "$round" =~ ^[1-9][0-9]*$ ]] || { echo "輪次要是正整數：$round" >&2; exit 1; }
((round <= 2)) || { echo "沒有第三輪：第二輪還不過交協調線決定（docs/handoff/04「審查流程」第 6 點）" >&2; exit 1; }
if ((round == 2)); then
  [[ -n "$prev" ]] || { echo "第 2 輪要帶第三個參數：第一輪的審查角色" >&2; exit 1; }
  [[ "$prev" != - ]] || { echo "第一輪沒有必須修就沒有第二輪" >&2; exit 1; }
  [[ "$prev" =~ ^reviewer(-security)?(-math)?$ ]] || { echo "第一輪的審查角色不認得：$prev（只收 reviewer、reviewer-security、reviewer-math、reviewer-security-math）" >&2; exit 1; }
else
  [[ -z "$prev" ]] || { echo "第 1 輪沒有上一輪，不能帶第三個參數" >&2; exit 1; }
fi
has() { grep -qE "$1" <<<"$files"; }
all() { ! grep -qvE "$1" <<<"$files"; }

FABLE=claude-fable-5-2 OPUS=claude-opus-5-5 SONNET=claude-sonnet-5-5
# 核心路徑：sim、帳本、結算、協定、platform、同步（前端連線與狀態層）、規格。審查用與撰寫者（Opus）不同的模型。
core='^games/[^/]+/internal/(sim|room|ledger|settle|engine)/|^proto/|^platform/|^games/[^/]+/web/src/(net|state)/|^games/[^/]+/docs/spec/'
docs='\.md$|^docs/|^games/[^/]+/docs/|^art/'
# 數學重點：規則與數學規格、sim、帳本、結算、賠付表與輪帶、公平性。
math='/internal/sim/|/internal/(ledger|settle|engine|paytable)/|^platform/(ledger|fairness)/|/docs/spec/(game-rules|math)|/docs/math|paytable|reels'
# 資安重點：帳本、種子、token、連線限制、workflow 與權限、對外 API、後台、部署、依賴，信任邊界的文件（交接 02 的部署角色、
# 03 的憲法與權限、憲法本身），以及 scripts/。
# 種子與公平性在 platform/fairness（也帶數學重點）。搶記憶體與百家樂原本各自的 sim/prf 改用它；兩款的刪除合併之前，sim/prf 照舊帶資安重點，
# 刪完就把 prf 從下面的樣式拿掉。搶記憶體的帳本在 sim/ledger；種子揭露、下行編碼與連線限制在 room 的 room.go、encode.go、conn.go。
# token 的欄位、用途值與效期不論放在哪個套件，檔名都含 token（搶記憶體的 room/token.go、百家樂與老虎機接 platform/session 的
# app/tokens.go）：遊戲 internal 底下檔名含 token 的 Go 檔一律帶資安重點（#88 資安審查必須修 1）。
# scripts/ 全部帶資安重點：審查閘門、CI 與上架閘門、秘密與金流的檢查都在這裡，CI 跑的是 PR 自己那份（D-2026-12-08-Z-04）。
# Makefile 與 .mk 決定每一層驗證怎麼跑：寫一行 .IGNORE: 或 SHELL := true 就能讓全部測試層變綠（#114 P-21）。
# 前端驗牌與種子的檔（verify、seed、fair）也帶（#114 P-22）。遊戲 internal 與 platform 底下的套件另外預設帶，見下面的 plain。
security='^\.github/|^\.claude/|^CONSTITUTION\.md$|^docs/handoff/0[23]-|^scripts/|(^|/)Makefile$|\.mk$|^games/[^/]+/web/src/.*([Vv]erify|[Ss]eed|[Ff]air)[^/]*\.ts$|/internal/(api|token|ratelimit|admin|gm|config|ledger|settle|fairness|seed|ids|store)/|^games/[^/]+/internal/sim/(ledger|prf)/|^games/[^/]+/internal/room/(room|encode|conn)\.go$|^games/[^/]+/internal/.*token[^/]*\.go$|^games/[^/]+/db/migrations/|^platform/(session|wsconn|backoffice|gm|runtime|ledger|fairness|sourcelimit)/|^deploy/|^release/|^infra/|(^|/)Dockerfile[^/]*$|^\.dockerignore$|(^|/)go\.(mod|sum)$|(^|/)package\.json$|pnpm-lock\.yaml$|pyproject\.toml$|uv\.lock$|^tools/|^\.gitleaks\.toml$'
# 遊戲 internal 與 platform 底下的套件預設帶資安重點（#114 P-22）：經手種子、連線、憑證的檔散在許多套件（room 全部、app 的種子與服務連線接線、
# match、replay、老虎機的 keyring 與 fair、wsconn、百家樂 table 的 conn.go、gameday 與 drill 的演練憑證、GM 與營運統計的連線），一條條列舉遲早會漏。
# 只有 plain 列的確定不經手種子（遊戲的種子；bot 自己的亂數種子不算）、連線、憑證與帳本，不帶；新的套件沒列就帶。要不帶，在這裡加一筆並寫理由：
#   botai（只看公開視圖做決定）、clock（時間來源）、engine（老虎機的規則與賠付表載入，雜湊只算內容摘要；數學重點照舊）、gen（產生碼）、
#   mathreport（固定種子的模擬報告）、mech、mechset、roundwin（老虎機的機制與派彩計算，數學重點照舊）、sim（純函式模擬；sim/ledger、sim/prf 在上面另外帶）、
#   platform/web（共用的介面素材）。
owned='^games/[^/]+/internal/[^/]+/|^platform/[^/]+/'
plain='^games/[^/]+/internal/(botai|clock|engine|gen|mathreport|mech|mechset|roundwin|sim)/|^platform/web/'

# 第二輪沿用第一輪的重點；修法碰到資安或數學路徑時，同一份複查也加上那個重點。
sec=false mth=false
[[ "$prev" == *-security* ]] && sec=true
[[ "$prev" == *-math ]] && mth=true
has "$security" && sec=true
grep -E "$owned" <<<"$files" | grep -qvE "$plain" && sec=true
has "$math" && mth=true
role=reviewer
$sec && role+=-security
$mth && role+=-math

# 模型：數學重點或核心路徑用 Fable（與撰寫者不同）；純文件且沒有資安重點用 Sonnet；其餘 Opus。
if $mth || has "$core"; then model=$FABLE
elif all "$docs" && ! $sec; then model=$SONNET
else model=$OPUS; fi

printf 'matrix=%s\n' "$(jq -nc --arg r "$role" --arg m "$model" '[{reviewer: $r, model: $m, effort: "high"}]')"
