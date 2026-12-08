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
m=$(plan '' Makefile docs/lessons.md games/memory-rush/game.mk scripts/templates/game/game.mk)
expect 0 "第一輪：只改 Makefile、能力宣告與腳手架範本只派一份綜合，不派資安" bash -c "$fns; rows '$m' 1 && has_row '$m' general-reviewer claude-opus-5-5 && lacks '$m' security-reviewer"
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
expect 0 "第一輪：room 的指標檔不加資安（只有種子揭露、下行編碼、連線限制那三個檔加）" bash -c "$fns; lacks '$m' security-reviewer"
# scripts/ 預設加資安，只有排除清單上 CI 與上架流程都跑不到的腳本不加。
# 後三組是 #45 第二輪資安審查必須修 1 的反例：ci-changes 決定必要檢查跑不跑、check-sim-tests 由 ci.yml 直接呼叫、
# check-game-conformance 與 conformance-pending.tsv 是上架閘門。
for f in scripts/lib/yq-json.sh scripts/check-pr-evidence.sh scripts/check-commit-msg.sh scripts/check-commit-msgs.sh \
  scripts/no-cashout-allow.txt scripts/check-new-gate.sh scripts/ci-changes.sh scripts/ci-changes.test.sh \
  scripts/check-sim-tests.sh scripts/check-game-conformance.sh scripts/conformance-pending.tsv \
  scripts/check-sim-purity.sh scripts/gen-golangci.sh scripts/templates/golangci-game.yml.tmpl scripts/check-decisions.sh scripts/check-lessons.sh; do
  m=$(plan '' "$f")
  expect 0 "第一輪：$f 加資安審查" bash -c "$fns; has_row '$m' general-reviewer claude-opus-5-5 && has_row '$m' security-reviewer claude-opus-5-5"
done
for f in scripts/new-game.sh scripts/scaffold.test.sh scripts/templates/game/RULES.md scripts/golden-init.sh scripts/bench-report.sh scripts/perf-report.sh; do
  m=$(plan '' "$f")
  expect 0 "第一輪：$f 在排除清單，只派一份綜合" bash -c "$fns; rows '$m' 1 && lacks '$m' security-reviewer"
done

# 排除清單的準則（review-plan.sh 的註解）逐檔核對：scripts/ 底下每個不派資安的檔，CI 與上架流程都不能跑到它。
# CI 會跑的指令用 make -n 展開 workflow 點名的 make 目標（含前置目標、樣式規則、各遊戲的 game.mk），只印不執行。
root=$(cd "$here/.." && pwd) || exit 1
ci_targets=()
while IFS= read -r t; do ci_targets+=("$t"); done < <(grep -ohE '(^|[^-[:alnum:]])make( +[A-Za-z0-9_.%=-]+)+' "$root"/.github/workflows/*.yml |
  sed -E 's/^.?make +//' | tr ' ' '\n' | grep -vE '=|^$' | sort -u)
ci_ok=0
ci_cmds=$(CI=true make -n -C "$root" "${ci_targets[@]}" 2>&1) || ci_ok=$?
expect 0 "make -n 展開得出 CI 的指令（${#ci_targets[@]} 個目標）" test "$ci_ok" = 0 -a "${#ci_targets[@]}" -gt 0
expect_out 0 "對照：展開結果含直接點名的目標（lint-sim）" "scripts/check-sim-purity.sh" printf '%s' "$ci_cmds"
expect_out 0 "對照：展開結果含前置目標（lint-go 的 lint-games）" "scripts/gen-golangci.sh --check" printf '%s' "$ci_cmds"
expect_out 0 "對照：展開結果含樣式規則（verify-l2 的 l2-golden-<遊戲>）" "cmd/replay verify" printf '%s' "$ci_cmds"
exempt=() gates=()
while IFS= read -r p; do
  f=scripts/${p#"$root"/scripts/}
  m=$(plan '' "$f")
  if jq -e 'all(.[]; .reviewer != "security-reviewer")' <<<"$m" >/dev/null; then exempt+=("$f")
  elif [[ $f != *.test.sh && $f != scripts/review-plan.sh ]]; then gates+=("$f"); fi
done < <(find "$root/scripts" -type f | sort)
subject() { # 要核對的名字：測試檔換成它測的那支腳本，腳手架範本換成範本目錄，其他用 scripts/ 底下的相對路徑
  local f=${1#scripts/}
  case $f in
    templates/game/*) echo templates/game ;;
    *.test.sh) if [[ -e $root/scripts/${f%.test.sh}.sh ]]; then echo "${f%.test.sh}.sh"; else echo "$f"; fi ;;
    *) echo "$f" ;;
  esac
}
check_one() { # $1 = scripts/ 底下的檔；CI 或上架流程跑得到就印出原因、回 1
  local s why g
  s=$(subject "$1")
  why=$(
    grep -lF -- "$s" "$root"/.github/workflows/*.yml | sed 's|^.*/|workflow 直接引用：|'
    grep -F -- "$s" <<<"$ci_cmds" | sed 's/^/CI 的 make 指令：/'
    for g in "${gates[@]}"; do grep -vE '^[[:space:]]*(#|//)' "$root/$g" | grep -qF -- "$s" && echo "不在排除清單的 $g 引用它（註解行不算）"; done
  )
  [[ -z $why ]] || { printf '%s（核對 %s）不合排除準則：\n%s\n' "$1" "$s" "$why"; return 1; }
}
check_all() {
  local bad=0 f
  ((${#exempt[@]})) || { echo "排除清單一個實際的檔都沒對到"; return 1; }
  for f in "${exempt[@]}"; do check_one "$f" || bad=1; done
  return $bad
}
expect 0 "scripts/ 底下不派資安的 ${#exempt[@]} 個檔都合排除準則（CI、上架、閘門腳本都跑不到）" check_all
for f in scripts/ci-changes.sh scripts/check-sim-tests.sh scripts/check-game-conformance.sh scripts/check-sim-purity.sh \
  scripts/gen-golangci.sh scripts/templates/golangci-game.yml.tmpl scripts/check-game-caps.test.sh; do
  expect 1 "對照：$f 放進排除清單會被準則擋下" check_one "$f"
done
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
for f in .github/workflows/ci.yml games/memory-rush/internal/token/token.go go.mod scripts/review-gate.sh; do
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
