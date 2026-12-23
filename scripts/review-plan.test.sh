#!/usr/bin/env bash
# review-plan.sh 的回歸測試：每張 PR 一份審查、一輪，依路徑決定這份審查要特別看的重點（docs/handoff/04「審查流程」、
# D-2026-12-11-Z-01）。由 make test-scripts（scripts/run-script-tests.sh）在誘餌 repo 裡執行；每支至少一組「一定過」
# 與一組「一定不過」的資料，證明檢查真的會擋（lessons L-014）。資料在暫存目錄現做，不放進 repo。用法：review-plan.test.sh
source "$(dirname "$0")/lib/script-test.sh" || exit 1

# plan <輪次> <變更檔…>：輪次空字串表示不帶第二個參數（審查 workflow 的呼叫方式）。
plan() {
  local round=$1
  shift
  printf '%s\n' "$@" >"$work/changed.txt" || return 1
  if [[ -z $round ]]; then "$here/review-plan.sh" "$work/changed.txt"; else "$here/review-plan.sh" "$work/changed.txt" "$round"; fi |
    sed -n 's/^matrix=//p'
}
# planp <輪次> <第一輪的審查角色> <變更檔…>：帶第三個參數（協調線派第二輪複查時用）。
planp() {
  local round=$1 prev=$2
  shift 2
  printf '%s\n' "$@" >"$work/changed.txt" || return 1
  "$here/review-plan.sh" "$work/changed.txt" "$round" "$prev" | sed -n 's/^matrix=//p'
}
# only <matrix> <角色> <模型>：只有一列，而且就是這個角色與模型。
only() { jq -e --arg r "$2" --arg m "$3" 'length == 1 and .[0].reviewer == $r and .[0].model == $m and .[0].effort == "high"' <<<"$1" >/dev/null; }
fns=$(declare -f only)
FABLE=claude-fable-5-2 OPUS=claude-opus-5-5 SONNET=claude-sonnet-5-5

# 純文件：一份，用 Sonnet。憲法第 6 條要每次合併都有獨立審查通過，所以純文件也派，只是最便宜。
m=$(plan '' docs/handoff.md README.md)
expect 0 "純文件只派一份，Sonnet" bash -c "$fns; only '$m' reviewer $SONNET"
# Makefile 與 .mk 決定每一層驗證怎麼跑（寫一行 .IGNORE: 就能讓全部測試層變綠），帶資安重點（#114 P-21）
for f in Makefile deploy/Makefile games/memory-rush/game.mk scripts/templates/game/game.mk mk/extra.mk; do
  m=$(plan '' "$f" docs/lessons.md)
  expect 0 "$f：一份，Opus，帶資安重點" bash -c "$fns; only '$m' reviewer-security $OPUS"
done

# 資安重點：同一份審查多看憑證與權限，不另派一份
m=$(plan '' Makefile docs/lessons.md games/memory-rush/game.mk scripts/check-game-caps.sh scripts/check-game-caps.test.sh scripts/templates/game/game.mk)
expect 0 "#43 的六個檔：一份，帶資安重點" bash -c "$fns; only '$m' reviewer-security $OPUS"
m=$(plan '' scripts/review-gate.sh scripts/review-gate.test.sh)
expect 0 "審查閘門的腳本：一份，帶資安重點" bash -c "$fns; only '$m' reviewer-security $OPUS"
m=$(plan '' .github/workflows/ci.yml)
expect 0 "workflow：一份，帶資安重點" bash -c "$fns; only '$m' reviewer-security $OPUS"
m=$(plan '' games/demo/internal/api/http.go)
expect 0 "對外 api：一份，帶資安重點、沒有數學重點" bash -c "$fns; only '$m' reviewer-security $OPUS"
# 搶記憶體實際的帳本、種子、連線限制、儲存與遷移位置（#45 資安審查的反例），每條各一案
for f in games/memory-rush/internal/room/room.go games/memory-rush/internal/room/encode.go games/memory-rush/internal/room/conn.go \
  games/memory-rush/internal/ids/ids.go games/memory-rush/internal/store/postgres.go games/memory-rush/db/migrations/0001_init.sql \
  games/memory-rush/internal/room/token.go games/baccarat/internal/app/tokens.go games/slots/internal/app/tokens_test.go \
  platform/sourcelimit/conns.go platform/session/session.go scripts/check-pr-evidence.sh scripts/conformance-pending.tsv \
  docs/handoff/02-aws-infra-pr-spec.md docs/handoff/03-constitution-and-permissions.md CONSTITUTION.md go.mod; do
  m=$(plan '' "$f")
  expect 0 "$f：一份，帶資安重點" bash -c "$fns; jq -e 'length == 1 and (.[0].reviewer | test(\"^reviewer-security\"))' <<<'$m' >/dev/null"
done
# 種子與公平性：platform/fairness 帶資安重點（也帶數學重點），仍是一份。搶記憶體與百家樂的 sim/prf 改用它，刪除合併之前 sim/prf 照舊帶資安。
for f in platform/fairness/fairness.go platform/fairness/commit_test.go \
  games/memory-rush/internal/sim/prf/prf.go games/baccarat/internal/sim/prf/prf.go; do
  m=$(plan '' "$f")
  expect 0 "$f：一份，帶資安與數學重點" bash -c "$fns; only '$m' reviewer-security-math $FABLE"
done
# 遊戲 internal 與 platform 底下預設帶資安重點（#114 P-22）：經手種子、連線、憑證的檔散在許多套件，列舉會漏。
# 實際的套件逐一各一案，加上一個清單上沒有的新套件
for f in games/memory-rush/internal/room/metrics.go games/memory-rush/internal/app/app.go games/baccarat/internal/app/link.go \
  games/memory-rush/internal/match/match.go games/memory-rush/internal/replay/replay.go games/slots/internal/wsconn/wsconn.go \
  games/baccarat/internal/table/conn.go games/slots/internal/gameday/conn.go games/baccarat/internal/drill/drill.go \
  games/slots/internal/keyring/keyring.go games/slots/internal/fair/fair.go games/slots/internal/gmapi/gmapi.go \
  games/memory-rush/internal/gmlookup/lookup.go games/memory-rush/internal/botclient/client.go games/memory-rush/internal/loadtest/loadtest.go \
  games/baccarat/internal/opsstats/stats.go games/memory-rush/internal/opsrec/rec.go games/demo/internal/newpkg/x.go \
  platform/svclink/link.go platform/opsmetrics/metrics.go platform/newmod/x.go \
  games/slots/web/src/state/verify.ts games/memory-rush/web/src/state/verify.ts games/slots/web/src/app/testSeed.ts; do
  m=$(plan '' "$f")
  expect 0 "$f：一份，帶資安重點" bash -c "$fns; jq -e 'length == 1 and (.[0].reviewer | test(\"^reviewer-security\"))' <<<'$m' >/dev/null"
done
# 確定不經手種子、連線、憑證與帳本的套件不帶（review-plan.sh 的 plain 清單）
for f in games/memory-rush/internal/botai/botai.go games/slots/internal/clock/clock.go games/slots/internal/engine/load.go \
  games/memory-rush/internal/gen/sqlc/db.go games/slots/internal/mathreport/report.go games/slots/internal/mech/mech.go \
  games/slots/internal/mechset/set.go games/slots/internal/roundwin/win.go games/memory-rush/internal/sim/step.go \
  platform/web/ui-kit/design/tokens.css games/slots/web/src/state/game.ts; do
  m=$(plan '' "$f")
  expect 0 "$f：一份，不帶資安重點" bash -c "$fns; jq -e 'length == 1 and (.[0].reviewer | test(\"security\") | not)' <<<'$m' >/dev/null"
done
for f in games/demo/internal/sim/tokenizer/lex.go games/demo/internal/botai/token.md; do
  m=$(plan '' "$f")
  expect 0 "$f 不因檔名通則帶資安重點" bash -c "$fns; jq -e 'length == 1 and (.[0].reviewer | test(\"security\") | not)' <<<'$m' >/dev/null"
done

# 數學重點：機率與結算；核心路徑用與撰寫者不同的模型（Fable）
m=$(plan '' games/demo/docs/spec/game-rules.md games/demo/RULES.md)
expect 0 "規格文件：一份，帶數學重點，Fable" bash -c "$fns; only '$m' reviewer-math $FABLE"
m=$(plan '' games/demo/internal/sim/step.go games/demo/internal/sim/step_test.go)
expect 0 "sim：一份，帶數學重點，Fable" bash -c "$fns; only '$m' reviewer-math $FABLE"
m=$(plan '' games/demo/internal/ledger/entry.go)
expect 0 "帳本：一份，同時帶資安與數學重點" bash -c "$fns; only '$m' reviewer-security-math $FABLE"
m=$(plan '' games/memory-rush/internal/sim/ledger/ledger.go games/memory-rush/internal/api/http.go)
expect 0 "帳本加 api：還是一份" bash -c "$fns; only '$m' reviewer-security-math $FABLE"

# 一般程式與畫面：一份，沒有加派；畫面由擁有者自己看，不派畫面審查
m=$(plan '' games/demo/internal/botai/move.go)
expect 0 "一般程式：一份，Opus" bash -c "$fns; only '$m' reviewer $OPUS"
m=$(plan '' games/demo/web/src/view/hud.ts games/demo/web/src/ui/button.css art/styles/demo.md)
expect 0 "畫面：一份，不派畫面審查" bash -c "$fns; only '$m' reviewer $OPUS"
m=$(plan 1 games/demo/internal/api/http.go)
expect 0 "明寫第 1 輪與不帶輪次相同" bash -c "$fns; only '$m' reviewer-security $OPUS"

# 第二輪：只在第一輪有必須修時才有，派同一個角色複查那幾條的修法
m=$(planp 2 reviewer-security games/demo/internal/botai/move.go)
expect 0 "第二輪：沿用第一輪的角色，一份" bash -c "$fns; only '$m' reviewer-security $OPUS"
m=$(planp 2 reviewer-math games/demo/internal/botai/move.go)
expect 0 "第二輪：第一輪有數學重點，複查仍用 Fable" bash -c "$fns; only '$m' reviewer-math $FABLE"
m=$(planp 2 reviewer games/demo/internal/api/http.go)
expect 0 "第二輪：修法碰到資安路徑，複查加資安重點，仍是一份" bash -c "$fns; only '$m' reviewer-security $OPUS"
m=$(planp 2 reviewer docs/handoff.md)
expect 0 "第二輪：修法只動文件，Sonnet" bash -c "$fns; only '$m' reviewer $SONNET"
printf 'docs/x.md\n' >"$work/one.txt"
expect_out 1 "第二輪：第一輪沒有必須修就沒有第二輪" "沒有第二輪" "$here/review-plan.sh" "$work/one.txt" 2 -
expect_out 1 "第二輪沒帶第一輪的審查角色" "第三個參數" "$here/review-plan.sh" "$work/one.txt" 2
expect_out 1 "第二輪的第三個參數是空字串" "第三個參數" "$here/review-plan.sh" "$work/one.txt" 2 ''
expect_out 1 "沒有第三輪" "沒有第三輪" "$here/review-plan.sh" "$work/one.txt" 3 reviewer
expect_out 1 "第 1 輪帶了第三個參數" "第 1 輪" "$here/review-plan.sh" "$work/one.txt" 1 reviewer
expect_out 1 "多出第四個參數" "參數太多" "$here/review-plan.sh" "$work/one.txt" 2 reviewer extra
# 舊的角色名稱（一張 PR 派好幾份的時代）不再收，免得照舊派法派出好幾份
for r in security-reviewer general-reviewer code-reviewer reviewer-math-security 'reviewer,reviewer-security'; do
  expect_out 1 "第三個參數 $r 不認得" "不認得" "$here/review-plan.sh" "$work/one.txt" 2 "$r"
done
mkdir -p "$work/glob" && : >"$work/glob/reviewer"
expect_out 1 "第三個參數的 * 不展開成檔名" "不認得" bash -c "cd '$work/glob' && '$here/review-plan.sh' '$work/one.txt' 2 '*'"

# 派得出來的每個角色，三種模式的審查提示都組得出來（審查 workflow、本機退路、第二輪複查）
roles() { for r in reviewer reviewer-security reviewer-math reviewer-security-math; do
  for mode in workflow fallback recheck; do "$here/review-prompt.sh" "$mode" "$r" 1 >/dev/null || return 1; done
done; }
expect 0 "每個角色、每種模式都組得出審查提示" roles
expect_out 0 "提示寫明必須修只限三類" "必須修只限三類" "$here/review-prompt.sh" fallback reviewer 1
expect_out 0 "提示把代理定義裡其他種類的必須修改列建議" "改列建議" "$here/review-prompt.sh" fallback reviewer 1
expect_out 0 "資安重點的提示帶資安清單" "JWT" "$here/review-prompt.sh" fallback reviewer-security 1
expect_out 0 "數學重點的提示帶數學清單" "RTP" "$here/review-prompt.sh" fallback reviewer-math 1
expect_out 0 "第二輪複查的提示只看上一輪的必須修" "只複查" "$here/review-prompt.sh" recheck reviewer 1
# 第二輪不重審整個差異，所以修法以外的改動不能就這樣合進去：要列為必須修（#182 第 1 輪審查必須修 1，憲法第 6 條）
expect_out 0 "第二輪複查：修法以外的改動列為必須修" "不屬於那幾條修法的改動，列為必須修" "$here/review-prompt.sh" recheck reviewer 1
expect_out 0 "第二輪複查：修法以外的改動標資安、繞過必要的審查" "繞過必要的審查" "$here/review-prompt.sh" recheck reviewer 1
expect_out 0 "不確定是不是資安就列為必須修" "不確定是否屬於資安，列為必須修" "$here/review-prompt.sh" fallback reviewer 1
expect_out 0 "審查 workflow 的提示要填每條必須修的類別" "must_fix_kinds" "$here/review-prompt.sh" workflow reviewer 1
nodesign() { ! "$here/review-prompt.sh" fallback reviewer 1 | grep -qE '設計評分表|JWT'; }
expect 0 "沒有重點的提示不帶設計評分表與資安清單" nodesign
expect_out 1 "舊的綜合審查角色不再收" "沒有這個審查角色" "$here/review-prompt.sh" fallback general-reviewer 1
expect_out 1 "模式不認得" "模式" "$here/review-prompt.sh" nosuch reviewer 1

expect 1 "沒有變更檔" "$here/review-plan.sh" /dev/null
expect_out 1 "輪次不是正整數（0）" "輪次" "$here/review-plan.sh" "$work/one.txt" 0
expect_out 1 "輪次不是正整數（文字）" "輪次" "$here/review-plan.sh" "$work/one.txt" abc

finish review-plan
