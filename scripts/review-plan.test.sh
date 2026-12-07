#!/usr/bin/env bash
# review-plan.sh 的回歸測試：審查 workflow 依變更路徑組合審查者與模型（docs/handoff/11）
# 由 make test-scripts（scripts/run-script-tests.sh）在誘餌 repo 裡執行；每支至少一組「一定過」與一組「一定不過」的資料，
# 證明檢查真的會擋（lessons L-014）。資料在暫存目錄現做，不放進 repo。用法：review-plan.test.sh
source "$(dirname "$0")/lib/script-test.sh" || exit 1

plan() { printf '%s\n' "$@" >"$work/changed.txt" && "$here/review-plan.sh" "$work/changed.txt" | sed -n 's/^matrix=//p'; }
has_row() { jq -e --arg r "$2" --arg m "$3" 'any(.[]; .reviewer == $r and .model == $m and .effort == "high")' <<<"$1" >/dev/null; }
lacks() { jq -e --arg r "$2" 'all(.[]; .reviewer != $r)' <<<"$1" >/dev/null; }
m=$(plan docs/handoff.md README.md)
expect 0 "審查組合：純文件用 Sonnet" bash -c "$(declare -f has_row lacks); has_row '$m' code-reviewer claude-sonnet-5-5 && has_row '$m' architecture-reviewer claude-sonnet-5-5 && lacks '$m' security-reviewer && lacks '$m' math-reviewer"
m=$(plan games/demo/internal/sim/step.go games/demo/internal/sim/step_test.go)
expect 0 "審查組合：sim 用 Fable，加數學複核" bash -c "$(declare -f has_row lacks); has_row '$m' code-reviewer claude-fable-5-2 && has_row '$m' math-reviewer claude-fable-5-2 && has_row '$m' architecture-reviewer claude-opus-5-5"
m=$(plan .github/workflows/ci.yml)
expect 0 "審查組合：workflow 加資安審查" bash -c "$(declare -f has_row lacks); has_row '$m' security-reviewer claude-opus-5-5 && has_row '$m' code-reviewer claude-opus-5-5"
m=$(plan games/demo/internal/api/http.go)
expect 0 "審查組合：api 加資安審查" bash -c "$(declare -f has_row lacks); has_row '$m' security-reviewer claude-opus-5-5 && lacks '$m' math-reviewer"
m=$(plan games/demo/web/src/view/hud.ts)
expect 0 "審查組合：畫面加 UI 審查" bash -c "$(declare -f has_row lacks); has_row '$m' design-reviewer claude-opus-5-5"
expect 1 "審查組合：沒有變更檔" "$here/review-plan.sh" /dev/null

finish review-plan
