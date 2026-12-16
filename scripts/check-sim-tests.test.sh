#!/usr/bin/env bash
# check-sim-tests.sh（憲法第 5 條：動 sim 要附測試）與 check-sim-purity.sh 逐款走訪的性質（lessons L-017、L-026）：
# 一款遊戲的測試不能替另一款的 sim 變更放行；純度檢查走訪每一款，不只預設遊戲。
# 封閉：暫存 git repo 放一份腳本，不碰工作中的 repo。突變案例確認「任何一款的測試都算數」的舊寫法會被測試抓到。
source "$(dirname "$0")/lib/script-test.sh" || exit 1

mkrepo() { # $1 名稱：兩款遊戲 a、b，各有一個 sim 檔與一個測試檔，基準 commit 為 main
  local d
  d=$(newrepo "$1") || exit 1
  mkdir -p "$d/scripts/lib"
  cp "$here/check-sim-tests.sh" "$d/scripts/"
  for g in a b; do
    mkdir -p "$d/games/$g/internal/sim"
    printf 'package sim\n\nfunc F() int { return 1 }\n' >"$d/games/$g/internal/sim/x.go"
    printf 'package sim\n\nimport "testing"\n\nfunc TestF(t *testing.T) {}\n' >"$d/games/$g/internal/sim/x_test.go"
  done
  commit_all "$d" "base" && git -C "$d" branch base HEAD
  git -C "$d" checkout -q -b work
  echo "$d"
}
touch_file() { printf '// change\n' >>"$1/$2"; }
# 外層的 PR_BASE 不能滲進來（有值時只看 commit）：一般情況清掉，CI 的情況用 run_ci 自己帶。
run_check() { (cd "$1" && env -u PR_BASE "${2:-scripts/check-sim-tests.sh}" base); }
run_ci() { (cd "$1" && env PR_BASE=base scripts/check-sim-tests.sh base); }

d=$(mkrepo t1); touch_file "$d" games/a/internal/sim/x.go; touch_file "$d" games/b/internal/sim/x_test.go; commit_all "$d" "a sim, b test"
expect_out 1 "A 改 sim、B 改測試：要失敗，並點名 a" "a：動到 sim 原始碼但沒有動到任何測試" run_check "$d"

d=$(mkrepo t2); touch_file "$d" games/a/internal/sim/x.go; touch_file "$d" games/a/internal/sim/x_test.go; commit_all "$d" "a sim, a test"
expect 0 "A 改 sim、A 改測試：通過" run_check "$d"

d=$(mkrepo t3); touch_file "$d" games/a/internal/sim/x_test.go; commit_all "$d" "only test"
expect 0 "只改測試：通過" run_check "$d"

d=$(mkrepo t4); touch_file "$d" games/a/internal/sim/x.go; touch_file "$d" games/b/internal/sim/x.go; touch_file "$d" games/a/internal/sim/x_test.go; commit_all "$d" "both sim, only a test"
expect_out 1 "兩款都改 sim、b 沒附測試：要失敗，並點名 b" "b：動到 sim 原始碼但沒有動到任何測試" run_check "$d"
out=$(run_check "$d" 2>&1); grep -q '^a：sim 變更附有測試' <<<"$out" || { echo "失敗  a 附了測試，輸出應該說 a 通過：$out"; fail=1; }

# 突變：改回「任何一款的測試都算數」（把測試檔的比對從該款 id 改成任一款），t1 的情況就會放行，證明上面的斷言咬得到。
d=$(mkrepo t5); touch_file "$d" games/a/internal/sim/x.go; touch_file "$d" games/b/internal/sim/x_test.go; commit_all "$d" "a sim, b test"
sed 's#\^games/\$id/internal/sim/\.\*_test#^games/[^/]+/internal/sim/.*_test#' "$here/check-sim-tests.sh" >"$d/scripts/mutant.sh"
chmod +x "$d/scripts/mutant.sh"
grep -q 'games/\[^/\]+/internal/sim/.\*_test' "$d/scripts/mutant.sh" || { echo "失敗  突變前提：沒有改到比對那一行"; fail=1; }
expect 0 "突變：任何一款的測試都算數的舊寫法，會放行 A 改 sim、B 改測試（證明斷言咬得到）" run_check "$d" scripts/mutant.sh

# 本機的 make verify-l0 與 verify-fast 也跑這支（lessons L-028），多半在 commit 之前：未 commit 與未追蹤的變更也算。
# CI 的工作樹是乾淨的，結果與只看 commit 相同。
d=$(mkrepo t6); touch_file "$d" games/a/internal/sim/x.go
expect_out 1 "未 commit 的 sim 變更沒附測試：要失敗" "a：動到 sim 原始碼但沒有動到任何測試" run_check "$d"
d=$(mkrepo t7); printf 'package sim\n' >"$d/games/a/internal/sim/new.go"
expect_out 1 "未追蹤的新 sim 檔沒附測試：要失敗並點名那個檔" "games/a/internal/sim/new.go" run_check "$d"
d=$(mkrepo t8); touch_file "$d" games/a/internal/sim/x.go; commit_all "$d" "a sim"; touch_file "$d" games/a/internal/sim/x_test.go
expect 0 "sim 已 commit、測試還沒 commit：通過（全部 commit 之後就是 PR 的樣子）" run_check "$d"
# 基準是分岔點：基準分支在分岔之後才動的 sim 不算這個分支的（拿基準的頂端直接比，會把它當成分支「改回去」）。
d=$(mkrepo t9); git -C "$d" checkout -q base && touch_file "$d" games/b/internal/sim/x.go && commit_all "$d" "base b sim" && git -C "$d" checkout -q work
touch_file "$d" games/a/internal/sim/x_test.go; commit_all "$d" "a test"
expect_out 0 "基準在分岔之後動了 b 的 sim：不算這個分支的" "未動到 sim 原始碼" run_check "$d"

# CI（PR_BASE 有值）只看分岔點到 HEAD 的 commit：工作樹裡前面步驟留下的檔不算 PR 的變更。
d=$(mkrepo t10); touch_file "$d" games/a/internal/sim/x.go
expect_out 0 "CI：未 commit 的 sim 變更不算" "未動到 sim 原始碼" run_ci "$d"
d=$(mkrepo t11); printf 'package sim\n' >"$d/games/a/internal/sim/new.go"
expect_out 0 "CI：未追蹤的新 sim 檔不算" "未動到 sim 原始碼" run_ci "$d"
d=$(mkrepo t12); touch_file "$d" games/a/internal/sim/x.go; commit_all "$d" "a sim"; touch_file "$d" games/a/internal/sim/x_test.go
expect_out 1 "CI：sim 已 commit、測試只在工作樹：要失敗（PR 裡沒有測試）" "a：動到 sim 原始碼但沒有動到任何測試" run_ci "$d"
# 不在任何 repo 裡：找不到根目錄要失敗並說明，不能留在原地往下跑（work 保證不在 repo 裡）。
expect_out 1 "不在 repo 裡：失敗並說明找不到根目錄" "找不到 repo 的根目錄" bash -c "cd '$work' && '$here/check-sim-tests.sh' base"

# sim 純度：走訪每一款，不只預設遊戲（DEFAULT_GAME = memory-rush）。
mkpurity() { # $1 名稱：memory-rush 乾淨、zed（非預設）可放違規
  local d
  d=$(newrepo "$1") || exit 1
  mkdir -p "$d/scripts/lib"
  cp "$here/check-sim-purity.sh" "$d/scripts/"; cp "$here/lib/games.sh" "$d/scripts/lib/"
  for g in memory-rush zed; do
    mkdir -p "$d/games/$g/internal/sim"
    printf 'package sim\n\nfunc F() int { return 1 }\n' >"$d/games/$g/internal/sim/x.go"
  done
  echo "$d"
}
# env -u GAME：從 make 裡呼叫這支測試時（Makefile 會 export GAME），外層的 GAME 不能滲進來，
# 否則純度檢查只走訪那一款、看不到 zed 的違規（寫法同 makefile-layers.test.sh 的 run）。要測 GAME 的案例自己明確帶。
purity() { (cd "$1" && env -u GAME scripts/check-sim-purity.sh); }
d=$(mkpurity p1)
expect 0 "sim 純度：兩款都乾淨，通過" purity "$d"
d=$(mkpurity p2); printf 'package sim\n\nvar V float64\n' >"$d/games/zed/internal/sim/bad.go"
expect_out 1 "sim 純度：非預設遊戲（zed）的 sim 放 float64，要失敗並點名該檔" "games/zed/internal/sim/bad.go" purity "$d"
# 外層設了 GAME（Makefile 會 export；AGENTS.md 預設就是 GAME=memory-rush）時，p2 仍要失敗：測試用的 purity() 要把外層 GAME 清掉。
purity_outer() { GAME=memory-rush purity "$1"; }
d=$(mkpurity p2b); printf 'package sim\n\nvar V float64\n' >"$d/games/zed/internal/sim/bad.go"
expect_out 1 "sim 純度：外層 GAME=memory-rush 時，非預設遊戲（zed）的違規仍要被抓到" "games/zed/internal/sim/bad.go" purity_outer "$d"
d=$(mkpurity p3); printf 'package sim\n\nvar V float64\n' >"$d/games/zed/internal/sim/bad.go"
expect 0 "sim 純度：GAME=memory-rush 只看那一款，不受 zed 影響" env GAME=memory-rush bash -c "cd '$d' && scripts/check-sim-purity.sh"
# platform/fairness 被每一款的 sim import，純度和 sim 一樣（scripts/check-sim-purity.sh 開頭）：不論 GAME 都走訪，測試檔不查。
d=$(mkpurity p4); mkdir -p "$d/platform/fairness"
printf 'package fairness\n\nfunc F() int { return 1 }\n' >"$d/platform/fairness/ok.go"
printf 'package fairness\n\nvar V float64\n' >"$d/platform/fairness/ok_test.go"
expect 0 "sim 純度：platform/fairness 乾淨（測試檔裡的 float64 不算），通過" purity "$d"
printf 'package fairness\n\nfunc G() { go G() }\n' >"$d/platform/fairness/bad.go"
expect_out 1 "sim 純度：platform/fairness 放 go 敘述，要失敗並點名該檔" "platform/fairness/bad.go" purity "$d"
expect_out 1 "sim 純度：GAME=memory-rush 時 platform/fairness 的違規仍要被抓到" "platform/fairness/bad.go" env GAME=memory-rush bash -c "cd '$d' && scripts/check-sim-purity.sh"

finish check-sim-tests.test
