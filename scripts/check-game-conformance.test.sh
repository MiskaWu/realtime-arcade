#!/usr/bin/env bash
# check-game-conformance.sh 的回歸測試：每款遊戲必備的門檻（憲法第 14 條；裁決 D-2026-12-08-G0-01、G0-02）
# 由 make test-scripts（scripts/run-script-tests.sh）在誘餌 repo 裡執行；每支至少一組「一定過」與一組「一定不過」的資料，
# 證明檢查真的會擋（lessons L-014）。資料在暫存目錄現做，不放進 repo。用法：check-game-conformance.test.sh
source "$(dirname "$0")/lib/script-test.sh" || exit 1
# 一律照 CI 的條件跑（GitHub Actions 會設 CI=true，沒有主線基準就報錯）：本機沒設時腳本只略過，
# 夾具漏建基準的案例在本機會綠、到 CI 才紅（#150 的試營運夾具就是這樣）。
export CI=true
# conf_err <目錄> <訊息>：檢查要失敗，而且是因為這則訊息（不只看結束碼，免得規章本身不合格、
# 或缺主線基準就算過）。預期失敗的案例一律用它，不用只看結束碼的 expect 1。
conf_err() {
  local out
  out=$(env CI=true CHECK_ROOT="$1" "$here/check-game-conformance.sh" 2>&1) && return 1
  grep -qF -- "$2" <<<"$out"
}
# 建主線基準（在改壞夾具之前）：沒有基準時 CI=true 下一定報「找不到 origin/main」，預期失敗的案例會假綠（#150 第四輪審查）
based() { commit_all "$1" && git -C "$1" update-ref refs/remotes/origin/main HEAD; }

conformance_fixture() { # 一款合格的遊戲 demo，待補清單有一列
  local d=$1
  mkdir -p "$d/games/demo/internal/sim" "$d/docs/decisions" "$d/scripts"
  printf 'package sim\n\nfunc TestLedgerConservation(t *testing.T) {}\nfunc TestRTPExhaustive(t *testing.T) {}\nfunc TestDeterminism(t *testing.T) {}\nfunc TestMaliciousFires(t *testing.T) {}\n' >"$d/games/demo/internal/sim/sim_test.go"
  printf "#!/usr/bin/env bash\n" >"$d/scripts/check-sim-purity.sh"; touch "$d/docs/decisions/2026-12-08-G0-01.md"
  # 第 14 條的逐項檢查（企劃書、設計產物、數學複核）：合格範例三項都已具備
  mkdir -p "$d/games/demo/docs/design" "$d/games/demo/docs/math-review"
  printf "# Demo 企劃書\n\n一句話：玩家押注，看牌桌翻牌。\n" >"$d/games/demo/docs/design-brief.md"
  printf "# Demo 設計產物\n" >"$d/games/demo/docs/design/README.md"; printf "版面稿\n" >"$d/games/demo/docs/design/layout.md"
  printf "## 數學複核結論：通過\n### 必須修\n無\n" >"$d/games/demo/docs/math-review/2026-12-09-R-001.md"
  printf 'module\town_impl\tblock_after\treason\n' >"$d/scripts/platform-modules.tsv"
  cat >"$d/games/demo/RULES.md" <<'EOF'
# Demo 規章

## 憲法條文對應
| 條文 | 本遊戲怎麼滿足 | 測試或腳本 |
|---|---|---|
| 第 1 條 | 惡意用戶端被拒 | `TestMaliciousFires` |
| 第 2 條 | sim 純函式 | `TestDeterminism`、`scripts/check-sim-purity.sh` |
| 第 3 條 | 守恆與 RTP | `TestLedgerConservation`、`TestRTPExhaustive` |

## 數值
| 項目 | 值 | 規格章節 | 測試 |
|---|---|---|---|
| RTP | 96% | §10 | `TestRTPExhaustive` |
EOF
  printf 'game\titem\treason\tlane\tdue\tdecision\ndemo\tweak-network\t還沒有弱網路套件\tF0\t2026-12-09\tdocs/decisions/2026-12-08-G0-01.md\n' >"$d/scripts/conformance-pending.tsv"
}
d=$(newrepo c1) || exit 1; conformance_fixture "$d"; commit_all "$d" && git -C "$d" update-ref refs/remotes/origin/main HEAD
expect 0 "conformance：合格的遊戲" env CHECK_ROOT="$d" "$here/check-game-conformance.sh"
d=$(newrepo c2) || exit 1; conformance_fixture "$d"; based "$d"; rm "$d/games/demo/RULES.md"
expect 0 "conformance：缺規章" conf_err "$d" "[demo] 缺 games/demo/RULES.md"
d=$(newrepo c3) || exit 1; conformance_fixture "$d"; based "$d"; sed -i.bak 's/`TestRTPExhaustive` |$/`TestRTPGone` |/' "$d/games/demo/RULES.md"
expect 0 "conformance：規章指向不存在的測試" conf_err "$d" "TestRTPGone"
d=$(newrepo c4) || exit 1; conformance_fixture "$d"; based "$d"; sed -i.bak 's/| 守恆與 RTP | .*|$/| 守恆與 RTP | 之後補 |/' "$d/games/demo/RULES.md"
expect 0 "conformance：規章有一條沒指向測試" conf_err "$d" "沒有指向測試或腳本"
d=$(newrepo c5) || exit 1; conformance_fixture "$d"; based "$d"; sed -i.bak '/^| 第 2 條/d' "$d/games/demo/RULES.md"
expect 0 "conformance：缺第 2 條的對應" conf_err "$d" "缺第 2 條"
d=$(newrepo c6) || exit 1; conformance_fixture "$d"; based "$d"; printf 'demo\tui-check\t\tF0\t2026-12-09\tdocs/decisions/2026-12-08-G0-01.md\n' >>"$d/scripts/conformance-pending.tsv"
expect 0 "conformance：待補清單缺原因" conf_err "$d" "六欄要齊全"
d=$(newrepo c7) || exit 1; conformance_fixture "$d"; commit_all "$d" && git -C "$d" update-ref refs/remotes/origin/main HEAD
printf 'demo\tui-check\t還沒有\tF0\t2026-12-09\tdocs/decisions/2026-12-08-G0-01.md\n' >>"$d/scripts/conformance-pending.tsv"
expect 1 "conformance：既有遊戲的待補清單變長、沒附新裁決" env CHECK_ROOT="$d" "$here/check-game-conformance.sh"
touch "$d/docs/decisions/2026-12-09-F0-01.md" && sed -i.bak '$d' "$d/scripts/conformance-pending.tsv" &&
  printf 'demo\tui-check\t還沒有\tF0\t2026-12-09\tdocs/decisions/2026-12-09-F0-01.md\n' >>"$d/scripts/conformance-pending.tsv"
expect 0 "conformance：待補清單變長但附了新裁決" env CHECK_ROOT="$d" "$here/check-game-conformance.sh"
d=$(newrepo c8) || exit 1; conformance_fixture "$d"; based "$d"; mkdir -p "$d/release" && echo '{"games":[{"id":"demo"}]}' >"$d/release/manifest.json"
expect 0 "conformance：有待補項目的遊戲進了上架清單" conf_err "$d" "還有第 14 條的待補項目"
fable_queue() { # $1 目錄 $2 待處理表裡的遊戲（空 = 沒有列）
  printf '# x\n\n## 待處理\n\n| 編號 | 登記日 | 遊戲 | 事 | 降級複核 | 材料 |\n|---|---|---|---|---|---|\n' >"$1/docs/fable-queue.md"
  [[ -n $2 ]] && printf '| F-001 | 2026-12-09 | %s | 數學複核 | #9 opus xhigh 通過 | abc |\n' "$2" >>"$1/docs/fable-queue.md"
  printf '\n## 已處理\n\n| 編號 | 處理日 | 結論 | 後續 commit |\n|---|---|---|---|\n| F-000 | 2026-12-08 | demo 通過 | abc |\n' >>"$1/docs/fable-queue.md"
}
d=$(newrepo c9) || exit 1; conformance_fixture "$d"; sed -i.bak '$d' "$d/scripts/conformance-pending.tsv"
mkdir -p "$d/release" && echo '{"games":[{"id":"demo"}]}' >"$d/release/manifest.json"; fable_queue "$d" ""
commit_all "$d" && git -C "$d" update-ref refs/remotes/origin/main HEAD
expect 0 "conformance：沒有待補項目的遊戲可以上架（已處理的 Fable 項目不算）" env CHECK_ROOT="$d" "$here/check-game-conformance.sh"
fable_queue "$d" demo
expect 1 "conformance：還有降級複核待 Fable 補做的遊戲進了上架清單" env CHECK_ROOT="$d" "$here/check-game-conformance.sh"
fable_queue "$d" other
expect 0 "conformance：別款遊戲的降級複核不影響上架" env CHECK_ROOT="$d" "$here/check-game-conformance.sh"

# 規格階段（裁決 D-2026-12-08-G0-02）：只有 RULES.md 與 docs/ 的遊戲登記一列 spec-stage，只查規章存在、不得上架。
# 規章故意不合完整規則（測試欄寫「待建」「同上」、沒有條文對應），證明放寬的只有登記過的規格階段。
# 不用 sed -i：它留下的 .bak 會被當成程式碼。
spec_fixture() { # $1 目錄 $2 是否登記 spec-stage（1／0）
  local d=$1
  conformance_fixture "$d"
  mkdir -p "$d/games/card-game/docs/spec"
  printf '# Card 規章\n\n## 數值\n| 項目 | 值 | 測試 |\n|---|---|---|\n| 抽水 | 5%% | 待建 |\n| 上限 | 10 | 同上 |\n' >"$d/games/card-game/RULES.md"
  echo '# 企劃書' >"$d/games/card-game/docs/design-brief.md"
  echo '# 規則' >"$d/games/card-game/docs/spec/game-rules.md"
  touch "$d/docs/decisions/2026-12-08-G0-02.md"
  [[ $2 == 1 ]] && printf 'card-game\tspec-stage\t規格階段\tH\t2026-12-10\tdocs/decisions/2026-12-08-G0-02.md\n' >>"$d/scripts/conformance-pending.tsv"
  commit_all "$d" && git -C "$d" update-ref refs/remotes/origin/main HEAD
}
d=$(newrepo s1) || exit 1; spec_fixture "$d" 1
expect 0 "conformance：規格階段已登記，只查規章存在" env CI=true CHECK_ROOT="$d" "$here/check-game-conformance.sh"
d=$(newrepo s2) || exit 1; spec_fixture "$d" 0
expect 0 "conformance：只有規格、沒登記 spec-stage，照完整規則擋下" conf_err "$d" "[card-game] games/card-game/RULES.md 的「## 憲法條文對應」缺第 1 條"
d=$(newrepo s3) || exit 1; spec_fixture "$d" 1; mkdir -p "$d/games/card-game/internal/sim" && echo 'package sim' >"$d/games/card-game/internal/sim/sim.go"
expect 0 "conformance：登記了 spec-stage 但遊戲目錄已有程式碼" conf_err "$d" "[card-game] 已離開規格階段（出現 games/card-game/internal/sim/sim.go）"
d=$(newrepo s4) || exit 1; spec_fixture "$d" 1; mkdir -p "$d/proto/cardgame/v1" && echo 'syntax = "proto3";' >"$d/proto/cardgame/v1/card.proto"
expect 0 "conformance：登記了 spec-stage 但已有 proto（識別字去掉連字號）" conf_err "$d" "[card-game] 已離開規格階段（出現 proto/cardgame/）"
d=$(newrepo s5) || exit 1; spec_fixture "$d" 1; mkdir -p "$d/release" && echo '{"games":["card-game"]}' >"$d/release/manifest.json"
expect 0 "conformance：規格階段的遊戲進了上架清單" conf_err "$d" "release/manifest.json 列了 card-game"
d=$(newrepo s6) || exit 1; spec_fixture "$d" 1; printf 'card-game\tui-check\t還沒有\tH\t2026-12-10\tdocs/decisions/2026-12-08-G0-02.md\n' >>"$d/scripts/conformance-pending.tsv"
expect 0 "conformance：spec-stage 與其他待補列並存" conf_err "$d" "不得再有其他待補列"


# 佔位（裁決 D-2026-12-08-F0-01）：規章測試欄寫反引號的 `待建` 不算參照，一定要在待補清單有 <id>／placeholder 這一列，
# 兩個方向都擋：有佔位沒有列、有列沒有佔位。輸出訊息要對（不只看結束碼，免得規章本身不合格就算過）。
ph_fixture() { # $1 目錄 $2 規章有佔位（1／0） $3 待補清單有 placeholder 列（1／0）
  local d=$1
  conformance_fixture "$d"
  [[ $2 == 1 ]] && printf '| 守恆 | 待補 | §1 | `待建` |\n' >>"$d/games/demo/RULES.md"
  [[ $3 == 1 ]] && printf 'demo\tplaceholder\t規章測試欄還是佔位\tF0\t2026-12-09\tdocs/decisions/2026-12-08-G0-01.md\n' >>"$d/scripts/conformance-pending.tsv"
  commit_all "$d" && git -C "$d" update-ref refs/remotes/origin/main HEAD
}
d=$(newrepo p1) || exit 1; ph_fixture "$d" 1 1
expect 0 "conformance：佔位有對應的待補列，通過（並印出警告）" env CI=true CHECK_ROOT="$d" "$here/check-game-conformance.sh"
d=$(newrepo p2) || exit 1; ph_fixture "$d" 1 0
expect 0 "conformance：有佔位、待補清單沒有 placeholder 列" conf_err "$d" "沒有「demo／placeholder」這一列"
d=$(newrepo p3) || exit 1; ph_fixture "$d" 0 1
expect 0 "conformance：待補清單留著 placeholder 列、規章已沒有佔位" conf_err "$d" "已經沒有佔位"
d=$(newrepo p4) || exit 1; ph_fixture "$d" 1 1; mkdir -p "$d/release" && echo '{"games":[{"id":"demo"}]}' >"$d/release/manifest.json"
expect 0 "conformance：還有佔位的遊戲進了上架清單" conf_err "$d" "release/manifest.json 列了 demo"
d=$(newrepo p5) || exit 1; ph_fixture "$d" 1 1; sed 's/`待建`/`TestNotThere`/' "$d/games/demo/RULES.md" >"$d/games/demo/RULES.new" && mv "$d/games/demo/RULES.new" "$d/games/demo/RULES.md"
expect 0 "conformance：佔位換成不存在的測試名，照樣擋下" conf_err "$d" "指向的 \`TestNotThere\` 不存在"
d=$(newrepo p6) || exit 1; ph_fixture "$d" 1 1
expect_out 0 "conformance：有佔位時摘要印「其中 N 處佔位」，不說全部都指向測試" "[demo] 規章 5 條，其中 1 處佔位" env CI=true CHECK_ROOT="$d" "$here/check-game-conformance.sh"
d=$(newrepo p7) || exit 1; ph_fixture "$d" 0 0
expect_out 0 "conformance：沒有佔位時摘要照舊" "[demo] 規章 4 條都指向存在的測試或腳本" env CI=true CHECK_ROOT="$d" "$here/check-game-conformance.sh"

# 待補清單的期限要真的有這一天（只比樣式的話 2026-13-45 會放過）。
d=$(newrepo q1) || exit 1; conformance_fixture "$d"; sed -i.bak 's/2026-12-09/2026-13-45/' "$d/scripts/conformance-pending.tsv"; rm -f "$d/scripts/conformance-pending.tsv.bak"
commit_all "$d" && git -C "$d" update-ref refs/remotes/origin/main HEAD
expect 0 "conformance：待補清單的期限不是真的日期（2026-13-45）要擋下" conf_err "$d" "要寫成真的有這一天"

# 新遊戲不受「待補清單只能變短」限制：基準上沒有這款遊戲，新增的待補列即使指向既有的裁決也放行。
d=$(newrepo n1) || exit 1; conformance_fixture "$d"
cp "$d/scripts/conformance-pending.tsv" "$d/pending.full" && mv "$d/games/demo" "$d/demo.away"
head -n1 "$d/pending.full" >"$d/scripts/conformance-pending.tsv"
commit_all "$d" && git -C "$d" update-ref refs/remotes/origin/main HEAD
mv "$d/demo.away" "$d/games/demo" && cp "$d/pending.full" "$d/scripts/conformance-pending.tsv"
printf 'demo\tui-check\t還沒有\tF0\t2026-12-09\tdocs/decisions/2026-12-08-G0-01.md\n' >>"$d/scripts/conformance-pending.tsv"
expect 0 "conformance：基準上沒有的新遊戲，新增待補列指向既有裁決也放行" env CI=true CHECK_ROOT="$d" "$here/check-game-conformance.sh"
# 對照：同樣的待補列、遊戲已在基準上，就要擋下（c7 的情況，這裡確認 n1 的放行確實來自「新遊戲」）。
git -C "$d" add -A && git -C "$d" -c user.name=t -c user.email=test -c commit.gpgsign=false commit -q -m demo-in-base && git -C "$d" update-ref refs/remotes/origin/main HEAD
printf 'demo\tstats-interface\t還沒有\tF0\t2026-12-09\tdocs/decisions/2026-12-08-G0-01.md\n' >>"$d/scripts/conformance-pending.tsv"
expect 0 "conformance：遊戲已在基準上，同樣的新增就擋下" conf_err "$d" "既有遊戲 demo 新增待補項目"

# ---- 第 14 條逐項檢查：企劃書、設計產物、數學複核（B1、B4）----
# 規則：項目具備就不得留著待補列（要刪）；沒具備又沒登記待補列就失敗；沒具備但登記了只警告。
item_repo() { # $1 名稱：合格範例，基準已記下（新遊戲不受「只能變短」限制，所以先把這款放進基準）
  local d
  d=$(newrepo "$1") || exit 1; conformance_fixture "$d"
  commit_all "$d" && git -C "$d" update-ref refs/remotes/origin/main HEAD
  echo "$d"
}
add_pending_row() { # 既有遊戲新增待補列要附這個 PR 新增的裁決，所以用一份新的
  touch "$1/docs/decisions/2026-12-09-F0-01.md"
  printf 'demo\t%s\t還沒有\tF0\t2026-12-09\tdocs/decisions/2026-12-09-F0-01.md\n' "$2" >>"$1/scripts/conformance-pending.tsv"
}

d=$(item_repo i1); rm "$d/games/demo/docs/design-brief.md"
expect 0 "conformance：沒有企劃書、也沒登記待補列，失敗" conf_err "$d" "缺企劃書"
add_pending_row "$d" design-brief
expect 0 "conformance：沒有企劃書但登記了待補列，只警告（不得上架）" env CI=true CHECK_ROOT="$d" "$here/check-game-conformance.sh"
d=$(item_repo i2); add_pending_row "$d" design-brief
expect 0 "conformance：企劃書已經有了還留著待補列，要刪掉" conf_err "$d" "design-brief」這一列"
d=$(item_repo i3); printf '# Demo 企劃書\n\n## 一句話\n…（玩家在這款遊戲裡做什麼）\n' >"$d/games/demo/docs/design-brief.md"
expect 0 "conformance：企劃書還是範本（有「…（」佔位行），算沒寫" conf_err "$d" "缺企劃書"

d=$(item_repo i4); rm "$d/games/demo/docs/design/layout.md"
expect 0 "conformance：設計目錄只有 README，沒有任何稿，失敗" conf_err "$d" "缺設計產物"
mkdir "$d/games/demo/docs/design/states"
expect 0 "conformance：設計目錄多了空子目錄不算稿，失敗" conf_err "$d" "缺設計產物"
add_pending_row "$d" design-artifacts
expect 0 "conformance：設計產物沒有但登記了待補列，只警告" env CI=true CHECK_ROOT="$d" "$here/check-game-conformance.sh"
d=$(item_repo i5); add_pending_row "$d" design-artifacts
expect 0 "conformance：設計產物已經有了還留著待補列，要刪掉" conf_err "$d" "design-artifacts」這一列"

d=$(item_repo i6); rm "$d/games/demo/docs/math-review/2026-12-09-R-001.md"
expect 0 "conformance：沒有數學複核紀錄、也沒登記待補列，失敗" conf_err "$d" "缺數學複核紀錄"
printf '# 複核\n\n只有過程，沒有結論行\n' >"$d/games/demo/docs/math-review/2026-12-09-R-002.md"
expect 0 "conformance：複核紀錄沒有「結論」行，不算" conf_err "$d" "缺數學複核紀錄"
add_pending_row "$d" math-review
expect 0 "conformance：沒有複核紀錄但登記了待補列，只警告" env CI=true CHECK_ROOT="$d" "$here/check-game-conformance.sh"
d=$(item_repo i7); add_pending_row "$d" math-review
expect 0 "conformance：複核紀錄已經有了還留著待補列，要刪掉" conf_err "$d" "math-review」這一列"

# 規章測試欄的路徑參照要指到檔案：目錄一建立就算通過等於沒檢查（#25 的資安審查）。
d=$(item_repo r1); mkdir -p "$d/games/demo/e2e-dir"
sed -i.bak 's#| RTP | 96% | §10 | `TestRTPExhaustive` |#| RTP | 96% | §10 | `TestRTPExhaustive`、`games/demo/e2e-dir` |#' "$d/games/demo/RULES.md"; rm -f "$d/games/demo/RULES.md.bak"
expect 0 "conformance：測試欄只指到目錄，失敗並說要指到檔案" conf_err "$d" "是目錄"
echo "test(1)" >"$d/games/demo/e2e-dir/a.spec.ts"
sed -i.bak 's#`games/demo/e2e-dir`#`games/demo/e2e-dir/a.spec.ts`#' "$d/games/demo/RULES.md"; rm -f "$d/games/demo/RULES.md.bak"
expect 0 "conformance：指到目錄裡的檔案，通過" env CI=true CHECK_ROOT="$d" "$here/check-game-conformance.sh"

# ---- 使用 platform 模組（docs/handoff/08 第 3 節；擋下日之前警告、之後失敗）----
plat_repo() { # $1 名稱：platform/session 已交付；demo 有自己的 internal/token、沒有 import 它
  local d
  d=$(item_repo "$1") || exit 1
  mkdir -p "$d/platform/session" "$d/games/demo/internal/token"
  printf 'package session\n' >"$d/platform/session/session.go"
  printf 'package token\n' >"$d/games/demo/internal/token/token.go"
  printf 'module\town_impl\tblock_after\treason\nsession\tinternal/token\t2026-12-11\t訪客登入與 token\n' >"$d/scripts/platform-modules.tsv"
  echo "$d"
}
plat() { env CI=true CONFORMANCE_TODAY="$2" CHECK_ROOT="$1" "$here/check-game-conformance.sh"; }
plat_err() { local out; out=$(plat "$1" "$2" 2>&1) && return 1; grep -qF -- "$3" <<<"$out"; }
plat_warn() { local out; out=$(plat "$1" "$2" 2>&1) || return 1; grep -qF -- "$3" <<<"$out"; }
d=$(plat_repo p1)
expect 0 "platform 模組：擋下日當天還只是警告" plat_warn "$d" 2026-12-11 "自己的實作"
expect 0 "platform 模組：擋下日之後失敗" plat_err "$d" 2026-12-12 "自己的實作"
printf 'package token\n\nimport _ "github.com/MiskaWu/realtime-arcade/platform/session"\n' >"$d/games/demo/internal/token/token.go"
expect 0 "platform 模組：有 import 就通過（擋下日之後也一樣）" plat "$d" 2026-12-20
d=$(plat_repo p2); rm -r "$d/platform/session"; mkdir -p "$d/platform/session"; : >"$d/platform/session/README.md"
expect 0 "platform 模組：模組還沒交付（只有 README，沒有 .go）時不查" plat "$d" 2026-12-20
d=$(plat_repo p3); rm -r "$d/games/demo/internal/token"
expect 0 "platform 模組：遊戲沒有自己的同功能實作時通過" plat "$d" 2026-12-20
d=$(plat_repo p4); sed -i.bak 's/2026-12-11/2026-13-45/' "$d/scripts/platform-modules.tsv"; rm -f "$d/scripts/platform-modules.tsv.bak"
expect 0 "platform 模組：清單的日期不是真的日期，失敗" plat_err "$d" 2026-12-01 "platform-modules.tsv"

# ---- 數學複核（裁決 D-2026-12-09-Z-07；lessons L-036）：只看最新一份的第一行、有沒有第二個「## 」標題，檔名照日期與輪次排 ----
tmpl=$here/../.claude/agents/math-reviewer.md
tmpl_all=$(awk '/^## 輸出/ {sec = 1; next} sec && /^```/ {if (on) exit; on = 1; next} on' "$tmpl")
tmpl_head=${tmpl_all%%$'\n'*}
[[ $tmpl_head == '## 數學複核結論：通過｜不通過' ]] || { echo "math-reviewer.md 的輸出範本第一行變了：$tmpl_head"; exit 1; }
mrdir() { echo "$1/games/demo/docs/math-review"; }
mr() { # $1 目錄、$2 檔名、$3 結論的值：照 math-reviewer 的範本寫成一份紀錄（先清掉別的檔）
  rm -f "$(mrdir "$1")"/*.md
  printf '%s\n' "${tmpl_all/通過｜不通過/$3}" >"$(mrdir "$1")/$2"
}
mrraw() { # $1 目錄、$2 檔名、$3 整份原文（printf %b 展開）
  rm -f "$(mrdir "$1")"/*.md
  printf '%b' "$3" >"$(mrdir "$1")/$2"
}
mradd() { printf '## 數學複核結論：%s\n' "$3" >"$(mrdir "$1")/$2"; } # $1 目錄、$2 檔名、$3 結論的值（不清別的檔）
ZW=$'\xe2\x80\x8b' NB=$'\xc2\xa0' FW=$'\xe3\x80\x80' BOM=$'\xef\xbb\xbf' COMPAT=$'\xef\xa5\xaa'
H='## 數學複核結論'
R=2026-12-09-R-001.md
yes_() { expect 0 "$1" env CI=true CHECK_ROOT="$d" "$here/check-game-conformance.sh"; }
no_() { expect 0 "$1" conf_err "$d" "缺數學複核紀錄"; }
raw_yes() { mrraw "$d" $R "$2"; yes_ "複核：$1，算具備"; }
raw_no() { mrraw "$d" $R "$2"; no_ "複核：$1，不算具備"; }

d=$(item_repo m1); mr "$d" $R 通過; yes_ "複核：math-reviewer 的整段範本、結論換成通過，算具備"
raw_yes "結論行尾有空白與 tab" "$H：通過 \t \n"
raw_yes "換行是 CRLF" "$H：通過\r\n### 必須修\r\n"
raw_yes "檔頭有 BOM 的合法紀錄" "${BOM}$H：通過\n"
raw_no "範本原文「通過｜不通過」" "$tmpl_head\n"
for v in 不通過 待填 '' 通過不了 '通過，但有兩項必須修' '通過（必須修 2 項）' '通過；必須修 0 項' '**通過**'; do
  mr "$d" $R "$v"; no_ "複核：結論寫「$v」，不算具備"
done
raw_no "只有摘要行「- 結論：通過」" "# 複核\n\n- 結論：通過\n"
raw_no "沒有結論行" "# 複核\n\n只有過程\n"
raw_no "三個井字號的標題" "### 數學複核結論：通過\n"
raw_no "標題前有說明文字" "# 複核\n\n說明文字\n$H：通過\n"
raw_no "標題前有摘要行" "- 結論：不通過\n\n$H：通過\n"
raw_no "摘要行寫通過、標題行是不通過" "- 結論：通過\n\n$H：不通過\n"
raw_no "有序清單與行首「結論：通過」" "1. 結論：不通過\n結論：通過\n"
raw_no "標題在程式碼區塊裡" "\`\`\`\n$H：通過\n\`\`\`\n$H：不通過\n"
raw_no "只有程式碼區塊裡的標題" "\`\`\`\n$H：通過\n\`\`\`\n"
raw_no "波浪線區塊裡的標題" "~~~\n$H：通過\n~~~\n"
raw_no "四反引號圍欄裡的標題" "\`\`\`\`\n\`\`\`python\n$H：通過\n\`\`\`\n\`\`\`\`\n"
raw_no "HTML 註解裡的標題" "<!-- $H：通過 -->\n"
raw_no "多行註解裡的通過、後面是不通過" "<!--\n$H：通過\n-->\n$H：不通過\n"
raw_no "標題前有無關的註解" "<!-- 草稿 -->\n$H：通過\n"
raw_no "標題前有一個空格接 <?" " <?\n$H：通過\n"
raw_no "標題前有縮排的 <details>" "  <details>\n$H：通過\n"
raw_no "標題前有行中的 <details>" "文字 <details>\n$H：通過\n"
raw_no "BOM 加 <?" "${BOM}<?\n$H：通過\n"
raw_no "首行是 ---" "---\n$H：通過\n"
raw_no "BOM 加「# 結論：不通過」、後面一行合格的通過" "${BOM}# 結論：不通過\n$H：通過\n"
raw_no "NBSP 代替空格" "##${NB}數學複核結論：通過\n"
raw_no "結尾是全形空白" "$H：通過${FW}\n"
raw_no "值裡有零寬空白" "## 數學複核結論：通${ZW}過\n"
raw_no "第一行開頭有零寬空白" "${ZW}$H：通過\n"
# 第二個「## 」標題：不看它寫什麼字
raw_no "同一份寫了兩行通過標題" "$H：通過\n$H：通過\n"
raw_no "第二個標題前面有空白" "$H：通過\n  $H：不通過\n"
raw_no "第二個標題的字夾零寬空白" "$H：通過\n## 數學複核${ZW}結${ZW}論：不通過\n"
raw_no "第二個標題用 ASCII 冒號" "$H：通過\n## 數學複核結論:不通過\n"
raw_no "第二個標題用相容漢字" "$H：通過\n## 數學複核結${COMPAT}：不通過\n"
raw_no "第二個標題用簡體" "$H：通過\n## 数学复核结论：不通过\n"
raw_no "第二個標題用實體當冒號" "$H：通過\n## 數學複核結論&#xFF1A;不通過\n"
raw_no "第二個標題中間夾空註解" "$H：通過\n## 數學複核結<!-- -->論：不通過\n"
raw_no "第二個標題夾 NBSP" "$H：通過\n## 數學複核${NB}結論：不通過\n"
raw_no "第二個標題是「結論：不通過」" "$H：通過\n## 結論：不通過\n"
raw_no "行內程式碼的註解記號夾著第二個標題" "$H：通過\n\`<!--\`\n$H：不通過\n\`-->\`\n"
raw_no "沒關閉的註解後面有第二個標題" "$H：通過\n文字 <!-- 沒有關閉\n$H：不通過\n"
raw_no "區塊裡一行註解記號、後面有第二個標題" "$H：通過\n\`\`\`\n<!--\n\`\`\`\n$H：不通過\n"
raw_no "縮排 4 格的反引號夾著第二個標題" "$H：通過\n    \`\`\`\n$H：不通過\n    \`\`\`\n"
raw_no "區塊裡的第二個標題" "$H：通過\n\`\`\`python\n$H：不通過\n\`\`\`\n"
raw_yes "內文提到前次「數學複核結論：不通過」" "$H：通過\n上一輪的數學複核結論：不通過\n"
raw_yes "引用區塊提到前次不通過" "$H：通過\n> $H：不通過\n"

# 挑最新一份：先比日期，同一天比 -r 輪次的數值
mr "$d" 2026-12-09.md 不通過; mradd "$d" 2026-12-09-r2.md 通過; yes_ "複核：同一天 -r2 通過、沒寫輪次的不通過，挑 -r2"
mr "$d" 2026-12-09.md 通過; mradd "$d" 2026-12-09-r2.md 不通過; no_ "複核：同一天 -r2 不通過、沒寫輪次的通過，挑 -r2"
mr "$d" 2026-12-09-r9.md 不通過; mradd "$d" 2026-12-09-r10.md 通過; yes_ "複核：-r10 通過、-r9 不通過，照數值挑 -r10"
mr "$d" 2026-12-09-r9.md 通過; mradd "$d" 2026-12-09-r10.md 不通過; no_ "複核：-r10 不通過、-r9 通過，照數值挑 -r10"
mr "$d" 2026-12-09-r9.md 不通過; mradd "$d" 2026-12-10.md 通過; yes_ "複核：日期較新的勝過日期舊、輪次大的"
mr "$d" 2026-12-09-FQ-001.md 不通過; mradd "$d" 2026-12-10-FQ-001-r2.md 通過; yes_ "複核：舊的不通過、最新一份是通過"
mr "$d" 2026-12-09-A.md 通過; mradd "$d" 2026-12-09-B.md 通過; no_ "複核：最新的兩份並列，不算具備"
mr "$d" 2026-12-10.md 通過; mradd "$d" 2026-12-9.md 通過; no_ "複核：有一份數字開頭但日期格式不合，不算具備"
mr "$d" 2026-12-09.md 不通過; mradd "$d" 2026-12-09_x.md 通過
expect_lang() { env LC_ALL="$2" CI=true CHECK_ROOT="$1" "$here/check-game-conformance.sh"; }
for l in C en_US.UTF-8; do expect_out 1 "複核：檔名帶 _x（格式不合），$l 下都不算具備" "缺數學複核紀錄" expect_lang "$d" "$l"; done
mr "$d" $R 通過
for l in C en_US.UTF-8; do expect 0 "複核：合法紀錄在 $l 下算具備" expect_lang "$d" "$l"; done
mr "$d" $R 通過; printf '%s：不通過\n' "$H" >"$(mrdir "$d")/README.md"; yes_ "複核：README.md 不被當成紀錄"
rm -f "$(mrdir "$d")"/*.md; printf '%s：通過\n' "$H" >"$d/real.md"; ln -s ../../../../real.md "$(mrdir "$d")/2026-12-10.md"
no_ "複核：最新一份是符號連結，不算具備"
rm -f "$(mrdir "$d")"/*.md; mkdir "$(mrdir "$d")/2026-12-10.md"; no_ "複核：最新一份是目錄，不算具備"

# 2) 路徑參照要在 repo 底下、是檔案、不是符號連結、不是空檔。
ref_fixture() { # $1 名稱 $2 要放進測試欄的參照
  local d
  d=$(item_repo "$1") || exit 1
  sed -i.bak "s#| RTP | 96% | §10 | \`TestRTPExhaustive\` |#| RTP | 96% | §10 | \`TestRTPExhaustive\`、\`$2\` |#" "$d/games/demo/RULES.md"; rm -f "$d/games/demo/RULES.md.bak"
  echo "$d"
}
d=$(ref_fixture e1 /etc/hosts)
expect 0 "路徑參照：絕對路徑不收" conf_err "$d" "絕對路徑"
d=$(ref_fixture e2 ../outside.txt); echo x >"$d/../outside.txt"
expect 0 "路徑參照：含 .. 不收" conf_err "$d" "不得含 .."
d=$(ref_fixture e3 games/demo/link.txt); echo x >"$d/../target-outside.txt"; ln -s "$d/../target-outside.txt" "$d/games/demo/link.txt"
expect 0 "路徑參照：符號連結（指到 repo 外）不收" conf_err "$d" "符號連結"
d=$(ref_fixture e4 games/demo/inlink.txt); echo x >"$d/games/demo/real.txt"; ln -s real.txt "$d/games/demo/inlink.txt"
expect 0 "路徑參照：符號連結（指到 repo 內）也不收" conf_err "$d" "符號連結"
d=$(ref_fixture e5 games/demo/empty.txt); : >"$d/games/demo/empty.txt"
expect 0 "路徑參照：空檔不收" conf_err "$d" "是空檔"

# 3) 空殼不能過：設計目錄只有點檔或空檔；企劃書另四段的單獨「…」佔位；platform 的 import 只認非測試檔的真 import 行。
d=$(item_repo s1); rm "$d/games/demo/docs/design/layout.md"; : >"$d/games/demo/docs/design/.gitkeep"
expect 0 "空殼：設計目錄只有 .gitkeep，不算有稿" conf_err "$d" "缺設計產物"
: >"$d/games/demo/docs/design/layout.md"
expect 0 "空殼：設計目錄的稿是空檔，不算有稿" conf_err "$d" "缺設計產物"
d=$(item_repo s2); printf '# Demo 企劃書\n\n## 一句話\n玩家押注。\n\n## 核心循環\n…\n' >"$d/games/demo/docs/design-brief.md"
expect 0 "空殼：企劃書只填一段、另一段單獨「…」，算沒寫完" conf_err "$d" "缺企劃書"
d=$(plat_repo s3); printf 'package token\n\nimport _ "github.com/MiskaWu/realtime-arcade/platform/session"\n' >"$d/games/demo/internal/token/token_test.go"
expect 0 "空殼：只有測試檔 import platform 模組，不算改用" plat_err "$d" 2026-12-12 "自己的實作"
d=$(plat_repo s4); printf 'package token\n\n// import _ "github.com/MiskaWu/realtime-arcade/platform/session"\n' >"$d/games/demo/internal/token/token.go"
expect 0 "空殼：註解裡的 import 行，不算改用" plat_err "$d" 2026-12-12 "自己的實作"
d=$(plat_repo s5); printf 'package token\n\nimport (\n\tsess "github.com/MiskaWu/realtime-arcade/platform/session"\n)\n\nvar _ = sess.X\n' >"$d/games/demo/internal/token/token.go"
expect 0 "空殼：區塊 import 加別名，算改用" plat "$d" 2026-12-20
d=$(plat_repo s6); rm -r "$d/games/demo/internal/token"; printf 'package demo\n' >"$d/games/demo/token.go"; sed -i.bak 's#internal/token#token.go#' "$d/scripts/platform-modules.tsv"; rm -f "$d/scripts/platform-modules.tsv.bak"
expect 0 "platform 模組：自有實作是單一檔案時也看得到" plat_err "$d" 2026-12-12 "自己的實作"

# 4) platform-modules.tsv 刪列或延後擋下日，要附這個 PR 新增的裁決（比照待補清單，不能是更弱的第二套豁免）。
tsv_base() { # $1 名稱：基準上就有 session 一列、擋下日 2026-12-11
  local d
  d=$(plat_repo "$1") || exit 1
  commit_all "$d" && git -C "$d" update-ref refs/remotes/origin/main HEAD
  echo "$d"
}
d=$(tsv_base t1); printf 'module\town_impl\tblock_after\treason\n' >"$d/scripts/platform-modules.tsv"
expect 0 "platform 清單：刪掉一列沒附新裁決，失敗" plat_err "$d" 2026-12-01 "要附這個 PR 新增的裁決"
touch "$d/docs/decisions/2026-12-09-F0-02.md"
expect 0 "platform 清單：刪掉一列並附了新裁決，通過" plat "$d" 2026-12-01
d=$(tsv_base t2); sed -i.bak 's/2026-12-11/2026-12-30/' "$d/scripts/platform-modules.tsv"; rm -f "$d/scripts/platform-modules.tsv.bak"
expect 0 "platform 清單：把擋下日延後沒附新裁決，失敗" plat_err "$d" 2026-12-01 "要附這個 PR 新增的裁決"
touch "$d/docs/decisions/2026-12-09-F0-02.md"
expect 0 "platform 清單：延後擋下日並附了新裁決，通過" plat "$d" 2026-12-01
d=$(tsv_base t3); sed -i.bak 's/2026-12-11/2026-12-10/' "$d/scripts/platform-modules.tsv"; rm -f "$d/scripts/platform-modules.tsv.bak"
expect 0 "platform 清單：把擋下日提前（更嚴），不需要裁決" plat "$d" 2026-12-01

# 5) items 登記了項目卻漏寫 have_ 函式，要失敗（不能讓「具備了就得刪列」那一側無聲失效）。
mutant_err() { local out; out=$(env CI=true CHECK_ROOT="$1" "$1/scripts/check-game-conformance.sh" 2>&1) && return 1; grep -qF -- "$2" <<<"$out"; }
mutant_repo() { # $1 名稱 $2 sed 表達式（改 items 那一行）：登記了 bogus-item 的待補列（這樣失敗只可能來自登記表自檢，不是「沒具備又沒登記」）
  local d
  d=$(item_repo "$1") || exit 1; mkdir -p "$d/scripts/lib"; cp "$here/lib/date.sh" "$d/scripts/lib/"
  add_pending_row "$d" bogus-item
  sed "$2" "$here/check-game-conformance.sh" >"$d/scripts/check-game-conformance.sh"; chmod +x "$d/scripts/check-game-conformance.sh"
  grep -q 'bogus-item' "$d/scripts/check-game-conformance.sh" || { echo "失敗  $1 前提：沒有加到 items"; fail=1; }
  echo "$d"
}
d=$(mutant_repo x1 's/^items=(design-brief design-artifacts math-review)/items=(design-brief design-artifacts math-review bogus-item)/')
expect 0 "items 漏寫 have_ 函式（待補列已登記）：自檢失敗並點名" mutant_err "$d" "但沒有 have_bogus_item 函式"
d=$(mutant_repo x2 's/^items=(design-brief design-artifacts math-review)/items=(design-brief design-artifacts math-review bogus-item); have_bogus_item() { return 1; }/')
expect 0 "items 漏寫 missing_text 說明（待補列已登記）：自檢失敗並點名" mutant_err "$d" "missing_text 沒有它的說明"

# 建議收下：待補清單與 platform 清單的最後一列沒有換行也要讀得到。
d=$(item_repo z1); rm "$d/games/demo/docs/design-brief.md"; touch "$d/docs/decisions/2026-12-09-F0-01.md"
printf 'demo\tdesign-brief\t還沒有\tF0\t2026-12-09' >>"$d/scripts/conformance-pending.tsv" # 缺裁決欄，而且最後沒有換行
expect 0 "待補清單：最後一列沒換行又缺欄，仍要被讀到並報錯（舊寫法會把它丟掉）" conf_err "$d" "六欄要齊全"

# ---- #36 第二輪審查（b384b95）----

# 3) platform 清單：同一模組可以有多列，用「模組＋自有實作」當鍵；刪掉任何一列、改掉自有實作路徑都要附新裁決。
two_rows_base() { # $1 名稱：基準上 session 有兩列（internal/token、internal/auth）
  local d
  d=$(plat_repo "$1") || exit 1
  printf 'session\tinternal/auth\t2026-12-11\t驗證也改用 platform/session\n' >>"$d/scripts/platform-modules.tsv"
  commit_all "$d" && git -C "$d" update-ref refs/remotes/origin/main HEAD
  echo "$d"
}
d=$(two_rows_base k1); sed -i.bak '/internal\/auth/d' "$d/scripts/platform-modules.tsv"; rm -f "$d/scripts/platform-modules.tsv.bak"
expect 0 "platform 清單：同一模組兩列、刪掉第二列沒附新裁決，失敗" plat_err "$d" 2026-12-01 "要附這個 PR 新增的裁決"
touch "$d/docs/decisions/2026-12-09-F0-02.md"
expect 0 "platform 清單：同一模組兩列、刪掉第二列並附了新裁決，通過" plat "$d" 2026-12-01
d=$(two_rows_base k2); sed -i.bak 's#internal/auth#internal/other#' "$d/scripts/platform-modules.tsv"; rm -f "$d/scripts/platform-modules.tsv.bak"
expect 0 "platform 清單：把自有實作路徑改成別的（等於刪列），沒附新裁決，失敗" plat_err "$d" 2026-12-01 "要附這個 PR 新增的裁決"
d=$(two_rows_base k3); printf 'session\tinternal/auth\t2026-12-11\t重複的鍵\n' >>"$d/scripts/platform-modules.tsv"
expect 0 "platform 清單：同一個「模組＋自有實作」出現兩列，格式失敗" plat_err "$d" 2026-12-01 "重複"

# 4) 失敗訊息要和現行判斷一致（企劃書：…開頭；設計產物：非空、非點檔；複核：最新一份的第一行）。
d=$(item_repo w1); rm "$d/games/demo/docs/design-brief.md"
expect 0 "訊息：企劃書的說明提到「…」開頭的佔位行" conf_err "$d" "以「…」開頭的佔位行"
d=$(item_repo w2); rm "$d/games/demo/docs/design/layout.md"
expect 0 "訊息：設計產物的說明提到非空檔與點檔" conf_err "$d" "非空"
expect 0 "訊息：設計產物的說明也提到空白檔與空目錄不算" conf_err "$d" "只有空白的檔、空目錄都不算"
d=$(item_repo w3); mr "$d" 2026-12-09-R-001.md '不通過'
expect 0 "訊息：數學複核的說明點名第一行的規定" conf_err "$d" "最新一份要第一行就是"


# 建議收下：只有空白的檔不算稿或證據；點目錄裡的檔不算稿。
d=$(item_repo y1); printf '\n\n' >"$d/games/demo/docs/design/layout.md"
expect 0 "只有換行的稿，不算有稿" conf_err "$d" "缺設計產物"
d=$(item_repo y2); rm "$d/games/demo/docs/design/layout.md"; mkdir "$d/games/demo/docs/design/.cache"; echo x >"$d/games/demo/docs/design/.cache/a.bin"
expect 0 "點目錄裡的檔，不算有稿" conf_err "$d" "缺設計產物"
d=$(ref_fixture y3 games/demo/blank.txt); printf '\n' >"$d/games/demo/blank.txt"
expect 0 "路徑參照：只有換行的檔，算空檔" conf_err "$d" "是空檔"

# ---- 比對基準是分岔點（git merge-base origin/main HEAD），不是主線頂端 ----
# #116 移掉老虎機 stats-interface 那列後，在它之前開的分支都被誤判成「新增待補項目」。主線在分岔後改了清單、分支沒動，
# 不算分支新增或刪除；分支自己新增的照樣要附新裁決。CI 的 l0 拿到的是合併結果（checkout 的預設），本機的 verify 與證據表
# 跑在 PR 頂端，兩種都驗。
mainline() { # $1 目錄、其餘是在主線上執行的指令：HEAD 留在分岔點，主線往前一顆，origin/main 指過去
  local d=$1; shift
  git -C "$d" switch -q -c mainline && "$@" && commit_all "$d" main-moves &&
    git -C "$d" update-ref refs/remotes/origin/main HEAD && git -C "$d" switch -q -
}
drop_row() { grep -v "	$2	" "$1/scripts/conformance-pending.tsv" >"$1/p.tmp" && mv "$1/p.tmp" "$1/scripts/conformance-pending.tsv"; }
row_after_header() { # 插在表頭後面：和主線刪的那列隔開，合併時不衝突
  awk -v r="demo	$2	還沒有	F0	2026-12-09	docs/decisions/2026-12-08-G0-01.md" 'NR == 1 { print; print r; next } 1' \
    "$1/scripts/conformance-pending.tsv" >"$1/p.tmp" && mv "$1/p.tmp" "$1/scripts/conformance-pending.tsv"
}
mb_repo() { # $1 名稱：分岔點的待補清單有 weak-network、ui-check 兩列；主線之後移掉 ui-check，HEAD 停在分岔點
  local d
  d=$(newrepo "$1") || exit 1; conformance_fixture "$d"
  printf 'demo\tui-check\t還沒有\tF0\t2026-12-09\tdocs/decisions/2026-12-08-G0-01.md\n' >>"$d/scripts/conformance-pending.tsv"
  commit_all "$d" fork && mainline "$d" drop_row "$d" ui-check || exit 1
  echo "$d"
}
d=$(mb_repo mb1)
expect 0 "基準：主線在分岔後移掉一列、分支還留著（PR 頂端），不算新增" env CI=true CHECK_ROOT="$d" "$here/check-game-conformance.sh"
row_after_header "$d" stats-interface
expect 0 "基準：分支自己新增一列、沒附新裁決（PR 頂端），照樣擋" conf_err "$d" "既有遊戲 demo 新增待補項目「stats-interface」"
d=$(mb_repo mb2); printf '# x\n' >"$d/README.md"; commit_all "$d" branch-work && tgit -C "$d" merge -q --no-ff --no-edit mainline >/dev/null
expect 0 "基準：合併結果（CI 的 checkout）也放行" env CI=true CHECK_ROOT="$d" "$here/check-game-conformance.sh"
d=$(mb_repo mb3); row_after_header "$d" stats-interface; commit_all "$d" branch-adds && tgit -C "$d" merge -q --no-ff --no-edit mainline >/dev/null
expect 0 "基準：合併結果裡分支自己新增的一列，照樣擋" conf_err "$d" "既有遊戲 demo 新增待補項目「stats-interface」"
d=$(plat_repo pb1); commit_all "$d" fork
mainline "$d" eval "printf 'session\tinternal/auth\t2026-12-11\t驗證也改用 platform/session\n' >>'$d/scripts/platform-modules.tsv'"
expect 0 "基準：主線在分岔後加了一列平台清單、分支沒有（PR 頂端），不算刪列" plat "$d" 2026-12-01


# 試營運（憲法第 14 條 2026-12-10 修正案，紀錄 D-2026-12-10-Z-01）：有待補項目的遊戲只能標 trial 上架，
# 大廳產生器要會標「試營運」；規格階段一律不得上架；stage 只收 trial。
trial_fixture() { # $1 目錄 $2 manifest 內容 $3 大廳產生器會不會標試營運（1／0）
  conformance_fixture "$1"; mkdir -p "$1/release" "$1/web-lobby"
  printf '%s\n' "$2" >"$1/release/manifest.json"
  if [[ $3 == 1 ]]; then printf '#!/usr/bin/env bash\necho "<span data-testid=\\"lobby-trial-$id\\">試營運</span>"\n' >"$1/web-lobby/render.sh"
  else printf '#!/usr/bin/env bash\necho "<span data-testid=\\"lobby-unlisted-$id\\">預覽版</span>"\n' >"$1/web-lobby/render.sh"; fi
  commit_all "$1" && git -C "$1" update-ref refs/remotes/origin/main HEAD # 主線基準：「待補清單只減不增」要有東西比
}
d=$(newrepo t1) || exit 1; trial_fixture "$d" '{"games":[{"id":"demo","stage":"trial"}]}' 1
expect 0 "conformance：有待補項目的遊戲標 trial、大廳會標試營運，可以上架" env CHECK_ROOT="$d" "$here/check-game-conformance.sh"
d=$(newrepo t2) || exit 1; trial_fixture "$d" '{"games":[{"id":"demo"}]}' 1
expect 0 "conformance：有待補項目的遊戲沒標 trial" conf_err "$d" "只能以試營運上架"
d=$(newrepo t3) || exit 1; trial_fixture "$d" '{"games":["demo"]}' 1
expect 0 "conformance：有待補項目的遊戲寫成字串（沒有 stage）" conf_err "$d" "只能以試營運上架"
d=$(newrepo t4) || exit 1; trial_fixture "$d" '{"games":[{"id":"demo","stage":"trial"}]}' 0
expect 0 "conformance：標了 trial 但大廳產生器還不會標試營運" conf_err "$d" "還不會標「試營運」"
d=$(newrepo t5) || exit 1; trial_fixture "$d" '{"games":[{"id":"demo","stage":"beta"}]}' 1
expect 0 "conformance：stage 寫了 trial 以外的值" conf_err "$d" "stage 只能是 trial 或不寫"
d=$(newrepo t6) || exit 1; spec_fixture "$d" 1; mkdir -p "$d/release" "$d/web-lobby"
echo '{"games":[{"id":"card-game","stage":"trial"}]}' >"$d/release/manifest.json"; printf 'echo lobby-trial-x\n' >"$d/web-lobby/render.sh"
expect 0 "conformance：規格階段的遊戲標 trial 也不得上架" conf_err "$d" "還在規格階段"
d=$(newrepo t7) || exit 1; trial_fixture "$d" '{"games":[{"id":"demo","stage":"trial"}]}' 1; fable_queue "$d" demo
expect 0 "conformance：有待補項目、也有 Fable 降級複核待補的遊戲標 trial，可以上架" env CHECK_ROOT="$d" "$here/check-game-conformance.sh"

# 上架清單要嚴格解析：形狀不對就失敗，不能靜靜跳過。#150 審查：stage 是陣列或物件時 jq 的 @tsv 出錯、
# 迴圈一圈不跑就以 0 結束，連 Fable 那關也略過，而部署端（deploy/ci/services.sh）只讀 id、照樣上架。
d=$(newrepo t8) || exit 1; trial_fixture "$d" '{"games":[{"id":"demo","stage":["trial"]}]}' 0
expect 0 "conformance：stage 是陣列" conf_err "$d" "release/manifest.json 的格式不對"
d=$(newrepo t9) || exit 1; trial_fixture "$d" '{"games":[{"id":"other","stage":{}},{"id":"demo"}]}' 1; fable_queue "$d" demo
expect 0 "conformance：stage 是物件、排在待補遊戲前面" conf_err "$d" "release/manifest.json 的格式不對"
d=$(newrepo t10) || exit 1; trial_fixture "$d" '{"games":[' 1
expect 0 "conformance：上架清單不是合法 JSON" conf_err "$d" "release/manifest.json 的格式不對"
d=$(newrepo t11) || exit 1; trial_fixture "$d" '{"games":"demo"}' 1
expect 0 "conformance：games 不是陣列" conf_err "$d" "release/manifest.json 的格式不對"
d=$(newrepo t12) || exit 1; trial_fixture "$d" '{"game":["demo"]}' 1
expect 0 "conformance：games 拼錯" conf_err "$d" "release/manifest.json 的格式不對"
d=$(newrepo t13) || exit 1; trial_fixture "$d" '{"games":[{"id":"Demo","stage":"trial"}]}' 1
expect 0 "conformance：遊戲名稱有大寫" conf_err "$d" "遊戲名稱只能是小寫英數與連字號"
d=$(newrepo t14) || exit 1; trial_fixture "$d" '{"games":[{"stage":"trial"}]}' 1
expect 0 "conformance：物件缺 id" conf_err "$d" "release/manifest.json 的格式不對"
# 待補清單清空後還標 trial：通過，但要提醒拿掉 stage（憲法：清空後才拿掉）
conf_warn() { # conf_warn <目錄> <訊息>：檢查要通過，而且印出這則提醒
  local out
  out=$(env CHECK_ROOT="$1" "$here/check-game-conformance.sh" 2>&1) || return 1
  grep -qF -- "$2" <<<"$out"
}
d=$(newrepo t15) || exit 1; trial_fixture "$d" '{"games":[{"id":"demo","stage":"trial"}]}' 1
printf 'game\titem\treason\tlane\tdue\tdecision\n' >"$d/scripts/conformance-pending.tsv"
expect 0 "conformance：待補清單已清空卻還標 trial，提醒拿掉" conf_warn "$d" "標了試營運，但待補清單與 Fable 待處理都已經沒有它"
# Fable 降級複核待補，視同待補項目：只能以試營運上架（擁有者 2026-12-10「照樣試營運上」，D-2026-12-10-Z-03）
conf_warn_only() { # conf_warn_only <目錄> <要有的提醒> <不該有的提醒>
  local out
  out=$(env CHECK_ROOT="$1" "$here/check-game-conformance.sh" 2>&1) || return 1
  grep -qF -- "$2" <<<"$out" && ! grep -qF -- "$3" <<<"$out"
}
fable_only() { # $1 目錄 $2 manifest $3 大廳會不會標試營運：待補清單已清空，只剩 Fable 降級複核待補
  trial_fixture "$1" "$2" "$3"
  printf 'game\titem\treason\tlane\tdue\tdecision\n' >"$1/scripts/conformance-pending.tsv"; fable_queue "$1" demo
}
d=$(newrepo t16) || exit 1; fable_only "$d" '{"games":[{"id":"demo","stage":"trial"}]}' 1
expect 0 "conformance：只剩 Fable 降級複核待補、標 trial：通過並提醒，不叫人拿掉 stage" conf_warn_only "$d" "降級複核待 Fable 補做" "拿掉 release/manifest.json 的 stage"
d=$(newrepo t17) || exit 1; fable_only "$d" '{"games":["demo"]}' 1
expect 0 "conformance：只剩 Fable 降級複核待補、沒標 trial：擋下" conf_err "$d" "降級複核待 Fable 補做：只能以試營運上架"
d=$(newrepo t18) || exit 1; fable_only "$d" '{"games":[{"id":"demo","stage":"trial"}]}' 0
expect 0 "conformance：只剩 Fable 降級複核待補、標 trial，但大廳還不會標試營運：擋下" conf_err "$d" "還不會標「試營運」"

finish check-game-conformance
