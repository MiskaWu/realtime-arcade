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
has_row() { jq -e --arg r "$2" --arg m "$3" 'any(.[]; .reviewer == $r and .model == $m and .effort == "high")' <<<"$1" >/dev/null; }
lacks() { jq -e --arg r "$2" 'all(.[]; .reviewer != $r)' <<<"$1" >/dev/null; }
rows() { jq -e --argjson k "$2" 'length == $k' <<<"$1" >/dev/null; }
fns=$(declare -f has_row lacks rows)

# 第一輪：純文件與只改治理檢查的 PR 只派一份綜合審查（程式與架構合併）
m=$(plan '' docs/handoff.md README.md)
expect 0 "第一輪：純文件只派一份綜合（Sonnet）" bash -c "$fns; rows '$m' 1 && has_row '$m' general-reviewer claude-sonnet-5-5"
m=$(plan '' Makefile docs/lessons.md games/memory-rush/game.mk scripts/check-game-caps.sh scripts/check-game-caps.test.sh scripts/templates/game/game.mk)
expect 0 "第一輪：只改治理檢查（#43 的六個檔）只派一份綜合，不派資安" bash -c "$fns; rows '$m' 1 && has_row '$m' general-reviewer claude-opus-5-5 && lacks '$m' security-reviewer"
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
m=$(plan '' games/demo/internal/bot/move.go)
expect 0 "第一輪：一般程式不加資安" bash -c "$fns; rows '$m' 2 && has_row '$m' code-reviewer claude-opus-5-5 && has_row '$m' architecture-reviewer claude-opus-5-5"
m=$(plan '' games/demo/web/src/view/hud.ts)
expect 0 "第一輪：畫面加 UI 審查" bash -c "$fns; has_row '$m' design-reviewer claude-opus-5-5"
m=$(plan 1 games/demo/internal/api/http.go)
expect 0 "明寫第 1 輪與不帶輪次相同" bash -c "$fns; has_row '$m' security-reviewer claude-opus-5-5 && has_row '$m' code-reviewer claude-opus-5-5"

# 第二輪起：只派一份差異複審。變更檔是上一輪之後的差異；有數學推導的路徑用數學，否則用綜合
m=$(plan 2 games/demo/internal/sim/step.go)
expect 0 "第二輪：動到數學路徑只派一份數學" bash -c "$fns; rows '$m' 1 && has_row '$m' math-reviewer claude-fable-5-2"
m=$(plan 3 games/demo/internal/api/http.go .github/workflows/ci.yml)
expect 0 "第三輪：其他只派一份綜合" bash -c "$fns; rows '$m' 1 && has_row '$m' general-reviewer claude-opus-5-5"
m=$(plan 2 docs/handoff.md)
expect 0 "第二輪：純文件只派一份綜合（Sonnet）" bash -c "$fns; rows '$m' 1 && has_row '$m' general-reviewer claude-sonnet-5-5"

# 派得出來的每個角色，審查提示都組得出來（審查 workflow 與本機退路都用 review-prompt.sh）
roles() { for r in general-reviewer code-reviewer architecture-reviewer security-reviewer math-reviewer design-reviewer; do
  "$here/review-prompt.sh" fallback "$r" 1 >/dev/null || return 1
done; }
expect 0 "每個角色都組得出審查提示" roles
expect_out 0 "綜合審查的提示同時帶程式與架構的清單" "設計評分表" "$here/review-prompt.sh" fallback general-reviewer 1
expect_out 0 "綜合審查的提示同時帶程式與架構的清單（程式那份）" "審查清單（依序）" "$here/review-prompt.sh" fallback general-reviewer 1

expect 1 "沒有變更檔" "$here/review-plan.sh" /dev/null
printf 'docs/x.md\n' >"$work/one.txt"
expect_out 1 "輪次不是正整數（0）" "輪次" "$here/review-plan.sh" "$work/one.txt" 0
expect_out 1 "輪次不是正整數（文字）" "輪次" "$here/review-plan.sh" "$work/one.txt" abc

finish review-plan
