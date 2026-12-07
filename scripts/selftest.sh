#!/usr/bin/env bash
# make check-selftest：治理檢查腳本自己的測試。每個檢查至少一組「一定過」與一組「一定不過」的資料，
# 證明它真的會擋（lessons L-014：一個沒在跑的檢查看起來和全綠一樣）。
# 資料在暫存目錄現做（CHECK_ROOT 指過去），不放進 repo，免得被其他掃描誤認。
# 每一案自己檢查結束碼；全部通過時最後一行印「selftest：全部通過」。
set -uo pipefail
here=$(cd "$(dirname "$0")" && pwd)
work=$(mktemp -d) || exit 1
trap 'rm -rf "$work"' EXIT
fail=0 n=0

# expect <0|1> <名稱> <指令…>：0 = 要通過，1 = 要失敗。
expect() {
  local want=$1 name=$2; shift 2
  n=$((n + 1))
  local out code
  out=$("$@" 2>&1); code=$?
  if { [[ $want == 0 && $code == 0 ]] || [[ $want == 1 && $code != 0 ]]; }; then
    echo "通過  $name"
  else
    echo "失敗  $name（預期$([[ $want == 0 ]] && echo 通過 || echo 擋下)，結束碼 $code）"
    sed 's/^/      /' <<<"$out" | tail -n 15
    fail=1
  fi
}

# 一個帶 git 歷史的空 repo：commit 存在檢查、origin/main 比對要用。
newrepo() {
  local d=$work/$1
  rm -rf "$d" && mkdir -p "$d" && git -C "$d" init -q -b main &&
    git -C "$d" -c user.name=t -c user.email=t@example.com commit -q --allow-empty -m init
  echo "$d"
}
commit_all() { git -C "$1" add -A && git -C "$1" -c user.name=t -c user.email=t@example.com commit -q -m "${2:-x}"; }

# ---------- check-metrics-table（憲法第 8 條） ----------
metrics_fixture() { # $1 目錄 $2 README 的實測欄 $3 環境欄 $4 結果檔的 instance_type $5 結果檔的 commit（空 = HEAD）
  local d=$1 commit=${5:-$(git -C "$1" rev-parse --short=12 HEAD)}
  mkdir -p "$d/games/demo/perf/results"
  jq -n --arg it "$4" --arg c "$commit" \
    '{schema: 1, env: {instance_type: $it, cpu: "x", os: "linux", go: "go1.27.4", commit: $c, command: "bot loadtest", started_at: "2026-12-09T10:00:00+08:00"}, rooms: 4321}' \
    >"$d/games/demo/perf/results/r.json"
  printf '<!-- metrics:demo:begin -->\n| 指標 | 目標 | 實測 | 環境 |\n|---|---|---|---|\n| 房間數 | TBD | %s | %s |\n<!-- metrics:demo:end -->\n' "$2" "$3" >"$d/README.md"
}
d=$(newrepo m1); metrics_fixture "$d" TBD TBD c7g.large
expect 0 "指標表：全部 TBD" env CHECK_ROOT="$d" "$here/check-metrics-table.sh"
d=$(newrepo m2); metrics_fixture "$d" "4321 房" "c7g.large，commit x" c7g.large
expect 0 "指標表：數字來自租用機器的結果檔" env CHECK_ROOT="$d" "$here/check-metrics-table.sh"
d=$(newrepo m3); metrics_fixture "$d" "4321 房" "c7g.large" ""
expect 1 "指標表：結果檔沒有雲端機型" env CHECK_ROOT="$d" "$here/check-metrics-table.sh"
d=$(newrepo m4); metrics_fixture "$d" "4321 房" "16 核開發機" c7g.large
expect 1 "指標表：環境欄不是結果檔的機型" env CHECK_ROOT="$d" "$here/check-metrics-table.sh"
d=$(newrepo m5); metrics_fixture "$d" "9999 房" "c7g.large" c7g.large
expect 1 "指標表：數字不在結果檔裡" env CHECK_ROOT="$d" "$here/check-metrics-table.sh"
d=$(newrepo m6); metrics_fixture "$d" TBD TBD c7g.large "0123456789ab-dirty"
expect 1 "指標表：結果檔量的是未 commit 的程式" env CHECK_ROOT="$d" "$here/check-metrics-table.sh"
d=$(newrepo m7); metrics_fixture "$d" TBD TBD c7g.large "0123456789ab"
expect 1 "指標表：結果檔的 commit 不在歷史裡" env CHECK_ROOT="$d" "$here/check-metrics-table.sh"

# ---------- check-pr-evidence（憲法第 7 條） ----------
d=$work/pr && mkdir -p "$d/docs/acceptance" "$d/docs/decisions" && touch "$d/docs/acceptance/g0.md" "$d/docs/decisions/2026-12-08-G0-01.md"
evidence='| 層 | 指令 | 結果 | 結束碼 | 耗時 |
|---|---|---|---|---|
| L0 | make verify-l0 | 通過 | 0 | 10 秒 |'
pr_body() { # $1 驗收條件內容 $2 證據內容 $3 本次裁決內容
  printf '## 做了什麼\n改了東西\n\n## 驗收條件\n%s\n\n## 證據\n%s\n\n## 本次裁決\n%s\n\n## 請協調線處理\n無\n\n## 已知限制\n無\n' "$1" "$2" "$3"
}
ok_accept='- [x] [G0 治理](docs/acceptance/g0.md)：全部成立'
expect 0 "PR 說明：欄位齊全" env CHECK_ROOT="$d" PR_BODY="$(pr_body "$ok_accept" "$evidence" 無)" "$here/check-pr-evidence.sh"
expect 0 "PR 說明：裁決連到存在的紀錄" env CHECK_ROOT="$d" PR_BODY="$(pr_body "$ok_accept" "$evidence" '- [D-2026-12-08-G0-01](docs/decisions/2026-12-08-G0-01.md)')" "$here/check-pr-evidence.sh"
expect 1 "PR 說明：驗收條件空白（只有範本註解）" env CHECK_ROOT="$d" PR_BODY="$(pr_body '<!-- 連到 docs/acceptance/ -->' "$evidence" 無)" "$here/check-pr-evidence.sh"
expect 1 "PR 說明：驗收條件沒連到 docs/acceptance/" env CHECK_ROOT="$d" PR_BODY="$(pr_body '- 都做完了' "$evidence" 無)" "$here/check-pr-evidence.sh"
expect 1 "PR 說明：驗收條件連到不存在的檔" env CHECK_ROOT="$d" PR_BODY="$(pr_body '- [x](docs/acceptance/nope.md)' "$evidence" 無)" "$here/check-pr-evidence.sh"
expect 0 "PR 說明：證據原樣貼上腳本輸出（自帶「## 驗證結果」標題）" env CHECK_ROOT="$d" PR_BODY="$(pr_body "$ok_accept" "$(printf '## 驗證結果：全部通過\n\n%s\n\ncommit：abc' "$evidence")" 無)" "$here/check-pr-evidence.sh"
expect 1 "PR 說明：證據沒有腳本的表" env CHECK_ROOT="$d" PR_BODY="$(pr_body "$ok_accept" '測試都過了' 無)" "$here/check-pr-evidence.sh"
expect 1 "PR 說明：本次裁決留空" env CHECK_ROOT="$d" PR_BODY="$(pr_body "$ok_accept" "$evidence" '')" "$here/check-pr-evidence.sh"
expect 1 "PR 說明：裁決連到不存在的紀錄" env CHECK_ROOT="$d" PR_BODY="$(pr_body "$ok_accept" "$evidence" '- [x](docs/decisions/2026-12-08-G0-99.md)')" "$here/check-pr-evidence.sh"
expect 1 "PR 說明：缺「已知限制」段" env CHECK_ROOT="$d" PR_BODY="$(pr_body "$ok_accept" "$evidence" 無 | sed '/## 已知限制/,$d')" "$here/check-pr-evidence.sh"

# ---------- check-decisions（自主決策紀錄的格式） ----------
decision() { # $1 檔名主幹 $2 可否復原的值
  cat <<EOF
# D-$1 先用替身

- 時間：2026-12-08 14:20（台北）　提出：C 線　裁決模型：Opus 5.5／high
- 問題：模組還沒好
- 選項：
  1. 用替身（利：不擋／弊：之後要換）
  2. 先不做、繞過（利：省事／弊：擋住驗收）
- 決定：用替身
- 理由：主張 3
- 可否復原：$2
- 復原方法與成本：換掉替身，半小時
- 影響的檔案或 PR：games/x
- 請擁有者回看的重點：無
- 擁有者的回應：
EOF
}
d=$work/dec && mkdir -p "$d/docs/decisions"
decision 2026-12-08-C-01 可 >"$d/docs/decisions/2026-12-08-C-01.md"
expect 0 "裁決紀錄：格式齊全" env CHECK_ROOT="$d" "$here/check-decisions.sh"
decision 2026-12-08-C-02 也許 >"$d/docs/decisions/2026-12-08-C-02.md"
expect 1 "裁決紀錄：可否復原不是 可／部分／否" env CHECK_ROOT="$d" "$here/check-decisions.sh"
rm "$d/docs/decisions/2026-12-08-C-02.md"
decision 2026-12-08-C-03 可 | grep -v '理由' >"$d/docs/decisions/2026-12-08-C-03.md"
expect 1 "裁決紀錄：缺欄位" env CHECK_ROOT="$d" "$here/check-decisions.sh"
rm "$d/docs/decisions/2026-12-08-C-03.md"
decision 2026-12-08-C-04 可 | grep -v '  2\.' >"$d/docs/decisions/2026-12-08-C-04.md"
expect 1 "裁決紀錄：選項少於兩個" env CHECK_ROOT="$d" "$here/check-decisions.sh"
rm "$d/docs/decisions/2026-12-08-C-04.md"
decision 2026-12-08-C-01 可 >"$d/docs/decisions/c-1.md"
expect 1 "裁決紀錄：檔名不是 <日期>-<線>-<序號>" env CHECK_ROOT="$d" "$here/check-decisions.sh"
rm "$d/docs/decisions/c-1.md"
decision 2026-12-08-C-09 可 >"$d/docs/decisions/2026-12-08-C-05.md"
expect 1 "裁決紀錄：標題編號與檔名不一致" env CHECK_ROOT="$d" "$here/check-decisions.sh"

# ---------- check-game-conformance（憲法第 14 條；裁決 D-2026-12-08-G0-01） ----------
conformance_fixture() { # 一款合格的遊戲 demo，待補清單有一列
  local d=$1
  mkdir -p "$d/games/demo/internal/sim" "$d/docs/decisions" "$d/scripts"
  printf 'package sim\n\nfunc TestLedgerConservation(t *testing.T) {}\nfunc TestRTPExhaustive(t *testing.T) {}\nfunc TestDeterminism(t *testing.T) {}\nfunc TestMaliciousFires(t *testing.T) {}\n' >"$d/games/demo/internal/sim/sim_test.go"
  touch "$d/scripts/check-sim-purity.sh" "$d/docs/decisions/2026-12-08-G0-01.md"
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
d=$(newrepo c1); conformance_fixture "$d"; commit_all "$d" && git -C "$d" update-ref refs/remotes/origin/main HEAD
expect 0 "conformance：合格的遊戲" env CHECK_ROOT="$d" "$here/check-game-conformance.sh"
d=$(newrepo c2); conformance_fixture "$d"; rm "$d/games/demo/RULES.md"
expect 1 "conformance：缺規章" env CHECK_ROOT="$d" "$here/check-game-conformance.sh"
d=$(newrepo c3); conformance_fixture "$d"; sed -i.bak 's/`TestRTPExhaustive` |$/`TestRTPGone` |/' "$d/games/demo/RULES.md"
expect 1 "conformance：規章指向不存在的測試" env CHECK_ROOT="$d" "$here/check-game-conformance.sh"
d=$(newrepo c4); conformance_fixture "$d"; sed -i.bak 's/| 守恆與 RTP | .*|$/| 守恆與 RTP | 之後補 |/' "$d/games/demo/RULES.md"
expect 1 "conformance：規章有一條沒指向測試" env CHECK_ROOT="$d" "$here/check-game-conformance.sh"
d=$(newrepo c5); conformance_fixture "$d"; sed -i.bak '/^| 第 2 條/d' "$d/games/demo/RULES.md"
expect 1 "conformance：缺第 2 條的對應" env CHECK_ROOT="$d" "$here/check-game-conformance.sh"
d=$(newrepo c6); conformance_fixture "$d"; printf 'demo\tui-check\t\tF0\t2026-12-09\tdocs/decisions/2026-12-08-G0-01.md\n' >>"$d/scripts/conformance-pending.tsv"
expect 1 "conformance：待補清單缺原因" env CHECK_ROOT="$d" "$here/check-game-conformance.sh"
d=$(newrepo c7); conformance_fixture "$d"; commit_all "$d" && git -C "$d" update-ref refs/remotes/origin/main HEAD
printf 'demo\tui-check\t還沒有\tF0\t2026-12-09\tdocs/decisions/2026-12-08-G0-01.md\n' >>"$d/scripts/conformance-pending.tsv"
expect 1 "conformance：既有遊戲的待補清單變長、沒附新裁決" env CHECK_ROOT="$d" "$here/check-game-conformance.sh"
touch "$d/docs/decisions/2026-12-09-F0-01.md" && sed -i.bak '$d' "$d/scripts/conformance-pending.tsv" &&
  printf 'demo\tui-check\t還沒有\tF0\t2026-12-09\tdocs/decisions/2026-12-09-F0-01.md\n' >>"$d/scripts/conformance-pending.tsv"
expect 0 "conformance：待補清單變長但附了新裁決" env CHECK_ROOT="$d" "$here/check-game-conformance.sh"
d=$(newrepo c8); conformance_fixture "$d"; mkdir -p "$d/release" && echo '{"games":[{"id":"demo"}]}' >"$d/release/manifest.json"
expect 1 "conformance：有待補項目的遊戲進了上架清單" env CHECK_ROOT="$d" "$here/check-game-conformance.sh"
fable_queue() { # $1 目錄 $2 待處理表裡的遊戲（空 = 沒有列）
  printf '# x\n\n## 待處理\n\n| 編號 | 登記日 | 遊戲 | 事 | 降級複核 | 材料 |\n|---|---|---|---|---|---|\n' >"$1/docs/fable-queue.md"
  [[ -n $2 ]] && printf '| F-001 | 2026-12-09 | %s | 數學複核 | #9 opus xhigh 通過 | abc |\n' "$2" >>"$1/docs/fable-queue.md"
  printf '\n## 已處理\n\n| 編號 | 處理日 | 結論 | 後續 commit |\n|---|---|---|---|\n| F-000 | 2026-12-08 | demo 通過 | abc |\n' >>"$1/docs/fable-queue.md"
}
d=$(newrepo c9); conformance_fixture "$d"; sed -i.bak '$d' "$d/scripts/conformance-pending.tsv"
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
# conf_err <目錄> <訊息>：檢查要失敗，而且是因為這則訊息（不只看結束碼，免得規章本身不合格就算過）。
conf_err() {
  local out
  out=$(env CI=true CHECK_ROOT="$1" "$here/check-game-conformance.sh" 2>&1) && return 1
  grep -qF -- "$2" <<<"$out"
}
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
d=$(newrepo s1); spec_fixture "$d" 1
expect 0 "conformance：規格階段已登記，只查規章存在" env CI=true CHECK_ROOT="$d" "$here/check-game-conformance.sh"
d=$(newrepo s2); spec_fixture "$d" 0
expect 0 "conformance：只有規格、沒登記 spec-stage，照完整規則擋下" conf_err "$d" "[card-game] games/card-game/RULES.md 的「## 憲法條文對應」缺第 1 條"
d=$(newrepo s3); spec_fixture "$d" 1; mkdir -p "$d/games/card-game/internal/sim" && echo 'package sim' >"$d/games/card-game/internal/sim/sim.go"
expect 0 "conformance：登記了 spec-stage 但遊戲目錄已有程式碼" conf_err "$d" "[card-game] 已離開規格階段（出現 games/card-game/internal/sim/sim.go）"
d=$(newrepo s4); spec_fixture "$d" 1; mkdir -p "$d/proto/cardgame/v1" && echo 'syntax = "proto3";' >"$d/proto/cardgame/v1/card.proto"
expect 0 "conformance：登記了 spec-stage 但已有 proto（識別字去掉連字號）" conf_err "$d" "[card-game] 已離開規格階段（出現 proto/cardgame/）"
d=$(newrepo s5); spec_fixture "$d" 1; mkdir -p "$d/release" && echo '{"games":["card-game"]}' >"$d/release/manifest.json"
expect 0 "conformance：規格階段的遊戲進了上架清單" conf_err "$d" "release/manifest.json 列了 card-game"
d=$(newrepo s6); spec_fixture "$d" 1; printf 'card-game\tui-check\t還沒有\tH\t2026-12-10\tdocs/decisions/2026-12-08-G0-02.md\n' >>"$d/scripts/conformance-pending.tsv"
expect 0 "conformance：spec-stage 與其他待補列並存" conf_err "$d" "不得再有其他待補列"

# ---------- check-commit-msgs（憲法第 11、15 條） ----------
d=$(newrepo m1); echo a >"$d/a" && commit_all "$d" base && git -C "$d" update-ref refs/remotes/origin/main HEAD
nr=37805889+demo@users.noreply.github.com
echo b >"$d/b" && git -C "$d" add -A && git -C "$d" -c user.name=demo -c user.email=$nr commit -q -m 'docs(x): 合格的訊息與信箱'
expect 0 "commit 檢查：訊息合格、信箱是 noreply" bash -c 'cd "$1" && "$2" refs/remotes/origin/main' _ "$d" "$here/check-commit-msgs.sh"
echo c >"$d/c" && git -C "$d" add -A && git -C "$d" -c user.name=demo -c user.email=someone@example.com commit -q -m 'docs(x): 作者是一般信箱'
expect 1 "commit 檢查：作者信箱不是 noreply" bash -c 'cd "$1" && "$2" refs/remotes/origin/main' _ "$d" "$here/check-commit-msgs.sh"
git -C "$d" reset -q --soft HEAD~1 && git -C "$d" -c user.name=demo -c user.email=$nr commit -q -m 'fix(x): 修了東西但沒有教訓行'
expect 1 "commit 檢查：fix 沒有 Lesson 行" bash -c 'cd "$1" && "$2" refs/remotes/origin/main' _ "$d" "$here/check-commit-msgs.sh"

# ---------- check-no-cashout（憲法第 12 條） ----------
d=$work/cash && mkdir -p "$d/proto/demo/v1" "$d/games/demo/internal/room" "$d/games/demo/web/src"
printf 'syntax = "proto3";\nmessage Settle { int64 payout = 1; int64 escrow = 2; }\n' >"$d/proto/demo/v1/demo.proto"
printf 'package room\n\n// 派彩只進遊戲內帳本。\nfunc payout() {}\n' >"$d/games/demo/internal/room/room.go"
expect 0 "no-cashout：只有遊戲內帳本用語" env CHECK_ROOT="$d" "$here/check-no-cashout.sh"
printf 'syntax = "proto3";\nmessage WithdrawRequest { int64 amount = 1; }\n' >"$d/proto/demo/v1/bank.proto"
expect 1 "no-cashout：協定出現提領" env CHECK_ROOT="$d" "$here/check-no-cashout.sh"
rm "$d/proto/demo/v1/bank.proto"
printf 'export const label = "儲值 100 點";\n' >"$d/games/demo/web/src/shop.ts"
expect 1 "no-cashout：前端出現儲值" env CHECK_ROOT="$d" "$here/check-no-cashout.sh"
rm "$d/games/demo/web/src/shop.ts"
printf 'package room\n\nfunc transferChips(from, to int) {}\n' >"$d/games/demo/internal/room/gift.go"
expect 1 "no-cashout：玩家之間轉移積分" env CHECK_ROOT="$d" "$here/check-no-cashout.sh"

# ---------- check-workflow-secrets（憲法第 15 條） ----------
d=$work/wf && mkdir -p "$d/.github/workflows"
printf 'jobs:\n  a:\n    steps:\n      - run: echo ${{ secrets.GITHUB_TOKEN }}\n      - uses: x\n        with: { claude_code_oauth_token: "${{ secrets.CLAUDE_CODE_OAUTH_TOKEN }}" }\n' >"$d/.github/workflows/ok.yml"
expect 0 "workflow 金鑰：只用短效與允許的秘密" env CHECK_ROOT="$d" "$here/check-workflow-secrets.sh"
printf 'jobs:\n  a:\n    steps:\n      - uses: aws-actions/configure-aws-credentials@x\n        with: { aws-access-key-id: "${{ secrets.AWS_ACCESS_KEY_ID }}" }\n' >"$d/.github/workflows/bad.yml"
expect 1 "workflow 金鑰：長效雲端金鑰" env CHECK_ROOT="$d" "$here/check-workflow-secrets.sh"
printf 'jobs:\n  a:\n    steps:\n      - run: echo ${{ secrets.DEPLOY_PASSWORD }}\n' >"$d/.github/workflows/bad.yml"
expect 1 "workflow 金鑰：不在允許清單的秘密" env CHECK_ROOT="$d" "$here/check-workflow-secrets.sh"
printf 'jobs:\n  a:\n    env: { ALL: "${{ toJSON(secrets) }}" }\n' >"$d/.github/workflows/bad.yml"
expect 1 "workflow 金鑰：toJSON(secrets) 一次取出全部秘密" env CHECK_ROOT="$d" "$here/check-workflow-secrets.sh"
printf 'jobs:\n  a:\n    uses: ./.github/workflows/x.yml\n    secrets: inherit\n' >"$d/.github/workflows/bad.yml"
expect 1 "workflow 金鑰：secrets: inherit" env CHECK_ROOT="$d" "$here/check-workflow-secrets.sh"
printf 'jobs:\n  a:\n    uses: ./.github/workflows/x.yml\n    secrets:\n      token: ${{ secrets.GITHUB_TOKEN }}\n    steps:\n      - run: make check-secrets-history # secrets 只在註解\n' >"$d/.github/workflows/bad.yml"
expect 0 "workflow 金鑰：具名傳遞與指令名稱裡的 secrets 不算" env CHECK_ROOT="$d" "$here/check-workflow-secrets.sh"

# ---------- check-review-check（憲法第 10 條：review-passed 只能由審查 workflow 產生） ----------
d=$work/rc && mkdir -p "$d/.github/workflows"
printf 'on:\n  pull_request_target:\n    branches: [main]\njobs:\n  review-passed:\n    runs-on: x\n' >"$d/.github/workflows/review.yml"
printf 'on: [pull_request]\njobs:\n  l0:\n    name: l0-static\n    permissions: { contents: read }\n    steps:\n      - name: ${{ matrix.x }}\n        run: echo review 通過與否不在這裡決定 # review-passed 只在註解\n' >"$d/.github/workflows/ci.yml"
expect 0 "審查檢查：只有 review.yml 產生 review-passed" "$here/check-review-check.sh" "$d"
printf 'on: [pull_request]\njobs:\n  review-passed:\n    runs-on: x\n' >"$d/.github/workflows/fake.yml"
expect 1 "審查檢查：別的 workflow 用 review-passed 當 job" "$here/check-review-check.sh" "$d"
printf 'on: [pull_request]\njobs:\n  a:\n    permissions: { checks: write }\n' >"$d/.github/workflows/fake.yml"
expect 1 "審查檢查：別的 workflow 要 checks: write" "$here/check-review-check.sh" "$d"
printf 'on: [pull_request]\njobs:\n  a:\n    name: ${{ format(\x27review-{0}\x27, \x27passed\x27) }}\n' >"$d/.github/workflows/fake.yml"
expect 1 "審查檢查：job 名稱用運算式拼字" "$here/check-review-check.sh" "$d"
rm "$d/.github/workflows/fake.yml"
printf 'on:\n  pull_request_target:\n  pull_request:\njobs:\n  review-passed:\n    runs-on: x\n' >"$d/.github/workflows/review.yml"
expect 1 "審查檢查：review.yml 加上 pull_request 觸發" "$here/check-review-check.sh" "$d"
printf 'on: [pull_request_target, pull_request]\njobs:\n  review-passed:\n    runs-on: x\n' >"$d/.github/workflows/review.yml"
expect 1 "審查檢查：review.yml 用行內寫法加觸發" "$here/check-review-check.sh" "$d"

# ---------- check-public-patterns（憲法第 15 條的樣式掃描） ----------
d=$(newrepo pub)
printf 'Co-Authored-By: Claude <noreply@anthropic.com>\nssh: git@github.com:o/r.git\nhttps://arcade.miskawu.com\n' >"$d/ok.md"; commit_all "$d"
expect 0 "樣式掃描：允許的信箱與公開網域" env CHECK_ROOT="$d" "$here/check-public-patterns.sh"
printf 'role: arn:aws:iam::123456789012:role/deploy\n' >"$d/bad.md"; commit_all "$d"
expect 1 "樣式掃描：雲端帳號識別碼" env CHECK_ROOT="$d" "$here/check-public-patterns.sh"
printf 'contact: someone@company.example.tw\n' >"$d/bad.md"; commit_all "$d"
expect 1 "樣式掃描：信箱" env CHECK_ROOT="$d" "$here/check-public-patterns.sh"
printf 'db: pg01.corp\n' >"$d/bad.md"; commit_all "$d"
expect 1 "樣式掃描：私有網域" env CHECK_ROOT="$d" "$here/check-public-patterns.sh"
printf 'url: https://db.prod.internal:5432\n' >"$d/bad.md"; commit_all "$d"
expect 1 "樣式掃描：網址裡的 .internal" env CHECK_ROOT="$d" "$here/check-public-patterns.sh"
printf 'from google.protobuf.internal import x\ns.internal(w, r)\n' >"$d/bad.md"; commit_all "$d"
expect 0 "樣式掃描：程式識別字裡的 .internal 不算" env CHECK_ROOT="$d" "$here/check-public-patterns.sh"
printf 'arn:aws:iam::123456789012:role/x\n' >"$d/bad.md" && printf 'bad.md\t測試資料\n' >"$d/allow.txt" && mkdir -p "$d/scripts" && mv "$d/allow.txt" "$d/scripts/public-patterns-allow.txt"; commit_all "$d"
expect 0 "樣式掃描：登記在略過清單的測試資料" env CHECK_ROOT="$d" "$here/check-public-patterns.sh"

# ---------- review-plan（審查 workflow 依變更路徑組合審查者與模型；docs/handoff/11） ----------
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

# ---------- review-gate（「必須修」為 0 才讓 review-passed 成功） ----------
g=$work/gate && mkdir -p "$g/code-reviewer" "$g/architecture-reviewer"
echo '{"verdict":"通過","must_fix":0,"body":"## 審查結論：通過"}' >"$g/code-reviewer/result.json"
echo '{"verdict":"通過","must_fix":0,"body":"## 架構審查結論：通過"}' >"$g/architecture-reviewer/result.json"
expect 0 "審查閘門：全部通過" "$here/review-gate.sh" "$g" "code-reviewer architecture-reviewer"
expect 1 "審查閘門：少一份結論" "$here/review-gate.sh" "$g" "code-reviewer architecture-reviewer security-reviewer"
echo '{"verdict":"不通過","must_fix":2,"body":"## 審查結論：不通過"}' >"$g/architecture-reviewer/result.json"
expect 1 "審查閘門：有必須修" "$here/review-gate.sh" "$g" "code-reviewer architecture-reviewer"
echo '{"verdict":"通過","must_fix":1,"body":"x"}' >"$g/architecture-reviewer/result.json"
expect 1 "審查閘門：結論說通過但必須修不是 0" "$here/review-gate.sh" "$g" "code-reviewer architecture-reviewer"
echo 'not json' >"$g/architecture-reviewer/result.json"
expect 1 "審查閘門：結論不是 JSON" "$here/review-gate.sh" "$g" "code-reviewer architecture-reviewer"

# ---------- actionlint 的 shellcheck（L-019：PATH 上沒有 shellcheck 時 actionlint 會安靜略過） ----------
# 用 Makefile 同一個寫法（-shellcheck=scripts/shellcheck.sh），不靠 PATH；
# 「會擋」那案比對輸出裡的規則編號，不只看結束碼，免得因為別的原因失敗也算過。
d=$work/actionlint && mkdir -p "$d"
printf 'on: push\njobs:\n  a:\n    runs-on: ubuntu-24.04\n    steps:\n      - run: echo ok >f.txt\n' >"$d/ok.yml"
printf 'on: push\njobs:\n  a:\n    runs-on: ubuntu-24.04\n    steps:\n      - run: sed -n p f.txt >>f.txt\n' >"$d/bad.yml"
al() { (cd "$here/.." && go tool -modfile=tools/actionlint/go.mod actionlint -shellcheck=scripts/shellcheck.sh "$@"); }
expect 0 "actionlint：乾淨的 workflow 通過" al "$d/ok.yml"
expect 0 "actionlint：shellcheck 抓到同一指令讀寫同一檔（SC2094）" bash -c "$(declare -f al); here='$here'; al '$d/bad.yml' 2>&1 | grep -q SC2094"

if ((fail)); then
  echo "selftest：有失敗（共 $n 案）"
  exit 1
fi
echo "selftest：全部通過（$n 案）"
