#!/usr/bin/env bash
# review-plan.sh 的回歸測試：審查 workflow 與協調線依變更路徑組合審查者與模型（docs/handoff/04「審查流程」、docs/handoff/11）
# 由 make test-scripts（scripts/run-script-tests.sh）在誘餌 repo 裡執行；每支至少一組「一定過」與一組「一定不過」的資料，
# 證明檢查真的會擋（lessons L-014）。資料在暫存目錄現做，不放進 repo。用法：review-plan.test.sh
source "$(dirname "$0")/lib/script-test.sh" || exit 1

# plan <輪次> <變更檔…>：輪次空字串表示不帶第二個參數（審查 workflow 的呼叫方式）。
plan() {
  local round=$1
  shift
  printf '%s\n' "$@" >"$work/changed.txt" || return 1
  if [[ -z $round ]]; then "$here/review-plan.sh" "$work/changed.txt"; else "$here/review-plan.sh" "$work/changed.txt" "$round"; fi |
    sed -n 's/^matrix=//p'
}
# planp <輪次> <上一輪有必須修的審查者> <變更檔…>：帶第三個參數（協調線派第二輪起的差異複審時用）。
planp() {
  local round=$1 prev=$2
  shift 2
  printf '%s\n' "$@" >"$work/changed.txt" || return 1
  "$here/review-plan.sh" "$work/changed.txt" "$round" "$prev" | sed -n 's/^matrix=//p'
}
has_row() { jq -e --arg r "$2" --arg m "$3" 'any(.[]; .reviewer == $r and .model == $m and .effort == "high")' <<<"$1" >/dev/null; }
lacks() { jq -e --arg r "$2" 'all(.[]; .reviewer != $r)' <<<"$1" >/dev/null; }
rows() { jq -e --argjson k "$2" 'length == $k' <<<"$1" >/dev/null; }
fns=$(declare -f has_row lacks rows)

# 第一輪：純文件與只改治理檢查的 PR 只派一份綜合審查（程式與架構合併）
m=$(plan '' docs/handoff.md README.md)
expect 0 "第一輪：純文件只派一份綜合（Sonnet）" bash -c "$fns; rows '$m' 1 && has_row '$m' general-reviewer claude-sonnet-5-5"
m=$(plan '' Makefile docs/lessons.md games/memory-rush/game.mk)
expect 0 "第一輪：只改 Makefile 與能力宣告只派一份綜合，不派資安" bash -c "$fns; rows '$m' 1 && has_row '$m' general-reviewer claude-opus-5-5 && lacks '$m' security-reviewer"
m=$(plan '' Makefile docs/lessons.md games/memory-rush/game.mk scripts/check-game-caps.sh scripts/check-game-caps.test.sh scripts/templates/game/game.mk)
expect 0 "第一輪：#43 的六個檔有 check-governance 跑的腳本，派綜合加資安" bash -c "$fns; rows '$m' 2 && has_row '$m' general-reviewer claude-opus-5-5 && has_row '$m' security-reviewer claude-opus-5-5"
m=$(plan '' games/demo/docs/spec/game-rules.md games/demo/RULES.md)
expect 0 "第一輪：規格文件派數學加一份綜合，不派資安" bash -c "$fns; rows '$m' 2 && has_row '$m' math-reviewer claude-fable-5-2 && has_row '$m' general-reviewer claude-fable-5-2"
# 審查閘門、秘密與金流的檢查腳本仍加資安：審查 workflow 帶著秘密與寫入權執行前者
m=$(plan '' scripts/review-gate.sh scripts/review-gate.test.sh)
expect 0 "第一輪：審查閘門的腳本加資安" bash -c "$fns; rows '$m' 2 && has_row '$m' general-reviewer claude-opus-5-5 && has_row '$m' security-reviewer claude-opus-5-5"
m=$(plan '' scripts/check-no-secrets.sh)
expect 0 "第一輪：秘密掃描的腳本加資安" bash -c "$fns; has_row '$m' security-reviewer claude-opus-5-5"

# 第一輪：程式 PR 照舊分開派程式與架構，再依風險加
m=$(plan '' games/demo/internal/sim/step.go games/demo/internal/sim/step_test.go)
expect 0 "第一輪：sim 用 Fable，加數學複核" bash -c "$fns; has_row '$m' code-reviewer claude-fable-5-2 && has_row '$m' math-reviewer claude-fable-5-2 && has_row '$m' architecture-reviewer claude-opus-5-5 && lacks '$m' general-reviewer"
m=$(plan '' .github/workflows/ci.yml)
expect 0 "第一輪：workflow 加資安審查" bash -c "$fns; has_row '$m' security-reviewer claude-opus-5-5 && has_row '$m' code-reviewer claude-opus-5-5"
m=$(plan '' games/demo/internal/api/http.go)
expect 0 "第一輪：對外 api 加資安審查" bash -c "$fns; has_row '$m' security-reviewer claude-opus-5-5 && lacks '$m' math-reviewer"
m=$(plan '' games/demo/internal/ledger/entry.go)
expect 0 "第一輪：帳本加資安審查" bash -c "$fns; has_row '$m' security-reviewer claude-opus-5-5 && has_row '$m' math-reviewer claude-fable-5-2"
# 搶記憶體實際的帳本、種子、連線限制、儲存與遷移位置（#45 資安審查的反例），每條各一案
for f in games/memory-rush/internal/sim/ledger/ledger.go games/memory-rush/internal/sim/prf/prf.go \
  games/memory-rush/internal/room/room.go games/memory-rush/internal/room/encode.go games/memory-rush/internal/room/conn.go \
  games/memory-rush/internal/ids/ids.go games/memory-rush/internal/store/postgres.go games/memory-rush/db/migrations/0001_init.sql; do
  m=$(plan '' "$f")
  expect 0 "第一輪：$f 加資安審查" bash -c "$fns; has_row '$m' security-reviewer claude-opus-5-5"
done
m=$(plan '' games/memory-rush/internal/room/metrics.go)
expect 0 "第一輪：room 的指標檔不加資安（只有種子揭露、下行編碼、連線限制與 token 欄位的檔加）" bash -c "$fns; lacks '$m' security-reviewer"
# token 欄位與用途值放在哪個套件都派資安：檔名含 token 的通則（#88 資安審查必須修 1：room/token.go 第 1、2 輪都沒派）。
# 搶記憶體的房間 token、百家樂與老虎機把 platform/session 接起來的轉接層與它們的測試，各一案。
for f in games/memory-rush/internal/room/token.go games/memory-rush/internal/room/token_test.go \
  games/baccarat/internal/app/tokens.go games/slots/internal/app/tokens_test.go; do
  m=$(plan '' "$f")
  expect 0 "第一輪：$f 加資安審查" bash -c "$fns; has_row '$m' security-reviewer claude-opus-5-5"
done
# 平台裡經手憑證、帳本與連線的模組都加資安；sourcelimit 是 #114 P-01～P-03 的防灌上限（P-22：派審路徑漏了經手連線的檔）
for f in platform/sourcelimit/conns.go platform/sourcelimit/README.md platform/session/session.go platform/ledger/memory.go; do
  m=$(plan '' "$f")
  expect 0 "第一輪：$f 加資安審查" bash -c "$fns; has_row '$m' security-reviewer claude-opus-5-5"
done
# 對照：token 只出現在目錄名、或不是 Go 檔，不靠這條通則（各自由別的規則決定）
for f in games/demo/internal/tokenizer/lex.go games/demo/internal/bot/token.md; do
  m=$(plan '' "$f")
  expect 0 "第一輪：$f 不因檔名通則加資安" bash -c "$fns; lacks '$m' security-reviewer"
done
# scripts/ 全部加資安（D-2026-12-08-Z-04）。ci-changes 決定必要檢查跑不跑、check-sim-tests 由 ci.yml 直接呼叫、
# check-game-conformance 與 conformance-pending.tsv 是上架閘門（#45 第二輪資安審查必須修 1 的反例）；
# new-game、scaffold.test、腳手架範本、golden-init 經 make test-scripts 在 CI 執行（#45 第三輪必須修 1 的反例）。
for f in scripts/lib/yq-json.sh scripts/lib/script-test.sh scripts/check-pr-evidence.sh scripts/check-commit-msg.sh scripts/check-commit-msgs.sh \
  scripts/no-cashout-allow.txt scripts/check-new-gate.sh scripts/ci-changes.sh scripts/ci-changes.test.sh \
  scripts/check-sim-tests.sh scripts/check-game-conformance.sh scripts/conformance-pending.tsv \
  scripts/check-sim-purity.sh scripts/gen-golangci.sh scripts/templates/golangci-game.yml.tmpl scripts/check-decisions.sh scripts/check-lessons.sh \
  scripts/new-game.sh scripts/scaffold.test.sh scripts/golden-init.sh scripts/bench-report.sh scripts/perf-report.sh; do
  m=$(plan '' "$f")
  expect 0 "第一輪：$f 加資安審查" bash -c "$fns; has_row '$m' general-reviewer claude-opus-5-5 && has_row '$m' security-reviewer claude-opus-5-5"
done
m=$(plan '' scripts/templates/game/RULES.md)
expect 0 "第一輪：腳手架範本的文件也加資安（綜合照純文件用 Sonnet）" bash -c "$fns; rows '$m' 2 && has_row '$m' general-reviewer claude-sonnet-5-5 && has_row '$m' security-reviewer claude-opus-5-5"

# 只改文件、但內容是信任邊界的：能用路徑判斷的加資安
for f in docs/handoff/02-aws-infra-pr-spec.md docs/handoff/03-constitution-and-permissions.md CONSTITUTION.md; do
  m=$(plan '' "$f")
  expect 0 "第一輪：$f 加資安審查" bash -c "$fns; has_row '$m' general-reviewer claude-sonnet-5-5 && has_row '$m' security-reviewer claude-opus-5-5"
done
m=$(plan '' games/demo/internal/bot/move.go)
expect 0 "第一輪：一般程式不加資安" bash -c "$fns; rows '$m' 2 && has_row '$m' code-reviewer claude-opus-5-5 && has_row '$m' architecture-reviewer claude-opus-5-5"
m=$(plan '' games/demo/web/src/view/hud.ts)
expect 0 "第一輪：畫面加 UI 審查" bash -c "$fns; has_row '$m' design-reviewer claude-opus-5-5"
m=$(plan 1 games/demo/internal/api/http.go)
expect 0 "明寫第 1 輪與不帶輪次相同" bash -c "$fns; has_row '$m' security-reviewer claude-opus-5-5 && has_row '$m' code-reviewer claude-opus-5-5"

# 第二輪起：只派一份差異複審。變更檔是上一輪之後的差異；有數學推導的路徑用數學，否則用綜合
m=$(planp 2 - games/demo/internal/sim/step.go)
expect 0 "第二輪：動到數學路徑只派一份數學" bash -c "$fns; rows '$m' 1 && has_row '$m' math-reviewer claude-fable-5-2"
m=$(planp 3 - games/demo/internal/bot/move.go games/demo/docs/design-brief.md)
expect 0 "第三輪：其他只派一份綜合" bash -c "$fns; rows '$m' 1 && has_row '$m' general-reviewer claude-opus-5-5"
# 第二輪起差異碰到資安路徑照派資安（#45 資安審查必須修 1 的四個反例）
for f in .github/workflows/ci.yml games/memory-rush/internal/room/token.go games/baccarat/internal/app/tokens.go go.mod scripts/review-gate.sh; do
  m=$(planp 2 - "$f")
  expect 0 "第二輪：差異有 $f 加資安" bash -c "$fns; rows '$m' 2 && has_row '$m' security-reviewer claude-opus-5-5"
done
m=$(planp 2 - games/memory-rush/internal/sim/ledger/ledger.go games/memory-rush/internal/api/http.go)
expect 0 "第二輪：帳本加 api 派數學與資安" bash -c "$fns; rows '$m' 2 && has_row '$m' math-reviewer claude-fable-5-2 && has_row '$m' security-reviewer claude-opus-5-5"
# 上一輪有資安必須修：差異沒碰資安路徑，也由資安核對
m=$(planp 2 security-reviewer docs/handoff.md)
expect 0 "第二輪：上一輪資安有必須修就派資安核對" bash -c "$fns; rows '$m' 2 && has_row '$m' general-reviewer claude-sonnet-5-5 && has_row '$m' security-reviewer claude-opus-5-5"
m=$(planp 2 architecture-reviewer docs/handoff.md)
expect 0 "第二輪：上一輪只有架構有必須修，綜合就核對得到" bash -c "$fns; rows '$m' 1 && has_row '$m' general-reviewer claude-sonnet-5-5"
m=$(planp 2 security-reviewer,general-reviewer docs/handoff.md)
expect 0 "第二輪：上一輪有兩份必須修（逗號分隔）也派資安核對" bash -c "$fns; rows '$m' 2 && has_row '$m' security-reviewer claude-opus-5-5"
printf 'docs/x.md\n' >"$work/one.txt"
expect_out 1 "上一輪的審查者名稱不認得" "審查者" "$here/review-plan.sh" "$work/one.txt" 2 nosuch-reviewer
# 第二輪起第三個參數必填：省略就當成「上一輪資安沒有必須修」會漏派資安核對（#45 第二輪資安審查，#36 第二輪的實例）
expect_out 1 "第二輪沒帶上一輪有必須修的審查者" "第三個參數" "$here/review-plan.sh" "$work/one.txt" 2
expect_out 1 "第二輪的第三個參數是空字串" "第三個參數" "$here/review-plan.sh" "$work/one.txt" 2 ''
expect_out 1 "第 1 輪帶了上一輪有必須修的審查者" "第 1 輪" "$here/review-plan.sh" "$work/one.txt" 1 security-reviewer
expect_out 1 "多出第四個參數" "參數太多" "$here/review-plan.sh" "$work/one.txt" 2 - extra
# 第三個參數不展開成檔名：目錄裡有叫 security-reviewer 的檔時，* 也不能變成「上一輪資安有必須修」而通過
mkdir -p "$work/glob" && : >"$work/glob/security-reviewer"
expect_out 1 "第三個參數的 * 不展開成檔名" "不認得" bash -c "cd '$work/glob' && '$here/review-plan.sh' '$work/one.txt' 2 '*'"
expect_out 1 "第三個參數用空白分隔不算（只認逗號）" "不認得" "$here/review-plan.sh" "$work/one.txt" 2 'security-reviewer general-reviewer'
# 換行分隔不算：只讀第一行會結束碼 0 卻漏派資安（#45 第三輪必須修 2），兩種順序都要失敗
expect_out 1 "第三個參數用換行分隔不算（資安在第二行）" "不認得" "$here/review-plan.sh" "$work/one.txt" 2 $'general-reviewer\nsecurity-reviewer'
expect_out 1 "第三個參數用換行分隔不算（資安在第一行）" "不認得" "$here/review-plan.sh" "$work/one.txt" 2 $'security-reviewer\ngeneral-reviewer'
m=$(planp 2 security-reviewer, docs/handoff.md)
expect 0 "第二輪：第三個參數結尾多一個逗號仍派資安核對" bash -c "$fns; rows '$m' 2 && has_row '$m' security-reviewer claude-opus-5-5"
m=$(planp 2 - docs/handoff.md)
expect 0 "第二輪：純文件只派一份綜合（Sonnet）" bash -c "$fns; rows '$m' 1 && has_row '$m' general-reviewer claude-sonnet-5-5"

# 派得出來的每個角色，審查提示都組得出來（審查 workflow 與本機退路都用 review-prompt.sh）
roles() { for r in general-reviewer code-reviewer architecture-reviewer security-reviewer math-reviewer design-reviewer; do
  "$here/review-prompt.sh" fallback "$r" 1 >/dev/null || return 1
done; }
expect 0 "每個角色都組得出審查提示" roles
expect_out 0 "綜合審查的提示同時帶程式與架構的清單" "設計評分表" "$here/review-prompt.sh" fallback general-reviewer 1
expect_out 0 "綜合審查的提示同時帶程式與架構的清單（程式那份）" "審查清單（依序）" "$here/review-prompt.sh" fallback general-reviewer 1
expect_out 0 "綜合審查的提示指定只交一份輸出" "只交一份" "$here/review-prompt.sh" fallback general-reviewer 1

expect 1 "沒有變更檔" "$here/review-plan.sh" /dev/null
printf 'docs/x.md\n' >"$work/one.txt"
expect_out 1 "輪次不是正整數（0）" "輪次" "$here/review-plan.sh" "$work/one.txt" 0
expect_out 1 "輪次不是正整數（文字）" "輪次" "$here/review-plan.sh" "$work/one.txt" abc

finish review-plan
