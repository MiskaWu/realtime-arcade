#!/usr/bin/env bash
# 腳手架自測（make test-scaffold）：在暫存副本裡產生一款空遊戲，確認
#  1. 空遊戲的逐款規則、sim 純度、lint 全過；已存在的遊戲不會被覆寫；沒有重播工具的遊戲不能 golden-init；
#  2. sim 最上層檔案 import "time" 時，是 depguard 的 sim-pure 規則擋下（不是別的 linter）；
#  3. 自檢：把範本裡「sim 最上層檔案」的 glob 拿掉（L-025 的舊寫法）重產之後，同一個違規不再被 depguard 擋下，
#     證明第 2 項的斷言真的依賴那兩行。
# 封閉：只複製 git 追蹤的檔案與未追蹤但沒被 .gitignore 忽略的檔案（例如剛 make new-game、還沒 commit 的新遊戲）到 mktemp 的暫存目錄，
# 所有改動都在副本裡；工作中的 repo 不動。
set -uo pipefail
# 在 git hook 裡跑時 GIT_DIR 等變數指向真的 repo；清掉，這支只會讀 git ls-files（lessons L-020）。
while read -r v; do unset "$v"; done < <(git rev-parse --local-env-vars)
export GIT_CONFIG_GLOBAL=/dev/null GIT_CONFIG_NOSYSTEM=1
export CI=true # 一律用 CI 的條件跑：本機沒設 CI 時規章檢查會略過基準，只有 CI 才會紅的錯誤就看不到（lessons L-028）
root=$(cd "$(dirname "$0")/.." && pwd)
tmp=$(mktemp -d) || exit 1
trap 'rm -r "$tmp"' EXIT
fail() { echo "scaffold.test 失敗：$1"; exit 1; }

cd "$root" || exit 1
git ls-files -co --exclude-standard | while IFS= read -r f; do [[ -e $f ]] && echo "$f"; done | tar -cf - -T - | tar -xf - -C "$tmp" || fail "複製副本失敗"
cd "$tmp" || exit 1
# 副本要是 git repo 並有 origin/main：CI（CI=true）下規章檢查找不到基準會直接判失敗（lessons L-028）。
# 基準放在產生新遊戲之前，新遊戲就「不在基準上」，同時涵蓋待補清單「只能變短」對新遊戲不設限。
git init -q . && git add -A && git -c user.name=t -c user.email=test -c commit.gpgsign=false commit -q -m base || fail "副本建立 git 基準失敗"
git update-ref refs/remotes/origin/main HEAD || fail "副本建立 origin/main 失敗"
GOTOOL=(go tool -modfile=tools/go.mod)
lint() { "${GOTOOL[@]}" golangci-lint run ./games/scaffold-probe/... 2>&1; }
# 別的 session 的 golangci-lint 拿著鎖時要排隊，不能 5 秒後失敗（lessons L-1700，#189）：下面每次 lint 的結果都靠它
grep -qx "  allow-serial-runners: true" .golangci.yml || fail ".golangci.yml 的 run 沒有 allow-serial-runners: true：同機器另一個 lint 在跑時，這裡的 lint 會撞鎖失敗"

step_out=$(DUE=2026-13-45 scripts/new-game.sh scaffold-baddue request 2>&1) && fail "DUE=2026-13-45 不是真的日期，new-game 卻放行"
grep -qF "DUE 要寫成真的有這一天" <<<"$step_out" || fail "DUE 不合法被擋下，但原因不是日期檢查：$(tail -n 5 <<<"$step_out")"
[[ ! -e games/scaffold-baddue ]] || fail "DUE 不合法時 new-game 不該留下任何東西"
step_out=$(scripts/new-game.sh scaffold-probe request 2>&1) || fail "make new-game 沒有成功：$(tail -n 8 <<<"$step_out")"
step_out=$(scripts/gen-golangci.sh --check 2>&1) || fail "產生後 .golangci.yml 與 games/* 不同步：$(tail -n 8 <<<"$step_out")"
mkdir games/Bad_Name
bad_out=$(scripts/gen-golangci.sh --check 2>&1) && { rmdir games/Bad_Name; fail "目錄名 Bad_Name 不合規則，gen-golangci 卻放行"; }
rmdir games/Bad_Name
# 多一個目錄時 --check 本來就會因規則不同步失敗，所以要比對原因：必須是目錄名檢查擋的。
grep -qF "目錄名不合規則" <<<"$bad_out" || fail "目錄名 Bad_Name 被擋下，但原因不是目錄名檢查：$(tail -n 4 <<<"$bad_out")"
step_out=$(GAME=scaffold-probe scripts/check-sim-purity.sh 2>&1) || fail "空遊戲的 sim 純度沒過：$(tail -n 8 <<<"$step_out")"
conf_out=$(scripts/check-game-conformance.sh 2>&1) || fail "空遊戲沒通過第 14 條的規章檢查（scripts/check-game-conformance.sh）：$(grep -vE '^::warning|^\[.*\] 規章 [0-9]+ 條' <<<"$conf_out" | tail -n 8)"

# 佔位一定看得見（裁決 D-2026-12-08-F0-01）：待補清單有這款遊戲的列、放進上架清單會被擋、刪掉列但留著佔位會失敗。
pend=scripts/conformance-pending.tsv
for item in placeholder design-brief design-artifacts weak-network ui-check points-only-notice stats-interface math-review math-report settle-once; do
  awk -F'\t' -v g=scaffold-probe -v i="$item" '$1 == g && $2 == i {f = 1} END {exit !f}' "$pend" || fail "new-game 沒有在待補清單登記 scaffold-probe／$item"
done
grep -q '`待建`' games/scaffold-probe/RULES.md || fail "範本的 RULES.md 沒有佔位 \`待建\`（這支測試的前提）"
# 範本規格不得把 RULES.md 當成規則數值的定義來源（憲法第 5 條：來源是規格與 sim/rules/rules.go，RULES.md 只指向）。
gr=games/scaffold-probe/docs/spec/game-rules.md
grep -q 'sim/rules/rules.go' "$gr" || fail "範本的 game-rules.md 沒有指出規則數值的來源是 sim/rules/rules.go"
if grep '規則數值' "$gr" | grep -q '與 RULES.md\|在這裡與'; then fail "範本的 game-rules.md 把 RULES.md 列為規則數值的定義來源"; fi
# 憲法第 3 條要四種 L1 測試：RULES.md 的第 3 條至少四列。
[[ $(grep -c '^| 第 3 條' games/scaffold-probe/RULES.md) -ge 4 ]] || fail "範本的 RULES.md 第 3 條應拆成四列（帳本不變量、RTP、收斂、單次結算）"
mkdir -p release && echo '{"games":[{"id":"scaffold-probe"}]}' >release/manifest.json
out=$(scripts/check-game-conformance.sh 2>&1) && fail "空遊戲放進 release/manifest.json 卻沒有被擋下"
grep -q 'release/manifest.json 列了 scaffold-probe' <<<"$out" || fail "擋下的原因不是上架檢查：$out"
rm -r release
cp "$pend" "$tmp/pend.bak"
awk -F'\t' '$1 != "scaffold-probe"' "$tmp/pend.bak" >"$pend"
out=$(scripts/check-game-conformance.sh 2>&1) && fail "留著佔位、刪掉待補列，規章檢查卻沒有失敗（無聲通過）"
grep -q 'scaffold-probe／placeholder' <<<"$out" || fail "失敗的原因不是缺 placeholder 這一列：$out"
cp "$tmp/pend.bak" "$pend"
cp games/scaffold-probe/RULES.md "$tmp/rules.bak"
sed 's/`待建`/`scripts\/check-sim-purity.sh`/g' "$tmp/rules.bak" >games/scaffold-probe/RULES.md
out=$(scripts/check-game-conformance.sh 2>&1) && fail "佔位都換掉了、placeholder 那一列還在，規章檢查卻沒有失敗"
grep -q '已經沒有佔位' <<<"$out" || fail "失敗的原因不是多餘的 placeholder 列：$out"
# 數學相關的缺項要留著：佔位都換掉、placeholder 列也刪掉之後，math-report、settle-once 兩列仍在，規章檢查通過，但照樣只能以試營運上架。
awk -F'\t' '!($1 == "scaffold-probe" && $2 == "placeholder")' "$tmp/pend.bak" >"$pend"
out=$(scripts/check-game-conformance.sh 2>&1) || fail "佔位都換掉、placeholder 列也刪了，規章檢查不該失敗：$out"
grep -q '「math-report」' <<<"$out" && grep -q '「settle-once」' <<<"$out" || fail "math-report、settle-once 的待補警告沒有印出：$out"
mkdir -p release && echo '{"games":[{"id":"scaffold-probe"}]}' >release/manifest.json
out=$(scripts/check-game-conformance.sh 2>&1) && fail "只剩 math-report、settle-once 等待補列的遊戲放進 release/manifest.json 卻沒有被擋下"
grep -q 'release/manifest.json 列了 scaffold-probe' <<<"$out" || fail "擋下的原因不是上架檢查：$out"
rm -r release
cp "$tmp/pend.bak" "$pend"
cp "$tmp/rules.bak" games/scaffold-probe/RULES.md
out=$(lint) || fail "空遊戲的 golangci-lint 沒過：$out"
if scripts/new-game.sh scaffold-probe request >/dev/null 2>&1; then fail "已存在的遊戲應該被拒絕覆寫"; fi
if scripts/golden-init.sh scaffold-probe >/dev/null 2>&1; then fail "沒有 cmd/replay 的遊戲不該 golden-init 成功"; fi

# 違規：time.Second 不在 forbidigo 的名單裡（time.Now 在），所以只有 depguard 能擋。
cat >games/scaffold-probe/internal/sim/violation.go <<'GO'
package sim

import "time"

// D 故意違規：sim 不能 import time。
const D = time.Second
GO
out=$(lint) && fail "sim 最上層檔案 import time 卻沒有任何 linter 擋下"
grep -q '(depguard)' <<<"$out" || fail "違規不是 depguard 擋下的：$out"
grep -q 'sim-pure-scaffold-probe' <<<"$out" || fail "擋下的不是 sim-pure-scaffold-probe 這條規則：$out"

# 遊戲之間互不依賴：另一款遊戲 import 這款遊戲「根目錄」的套件（internal/ 外面，Go 不擋）要被 games-isolation-<id> 擋下（lessons L-030）。
rm games/scaffold-probe/internal/sim/violation.go
printf 'package scaffoldprobe\n\n// X 讓另一款遊戲有東西可引用。\nconst X = 1\n' >games/scaffold-probe/rootpkg.go
mkdir -p games/memory-rush/internal/api
printf 'package api\n\nimport sp "github.com/MiskaWu/realtime-arcade/games/scaffold-probe"\n\nvar _ = sp.X\n' >games/memory-rush/internal/api/isolation_probe.go
out=$("${GOTOOL[@]}" golangci-lint run ./games/memory-rush/internal/api/... 2>&1) && fail "另一款遊戲 import 探針遊戲的根套件，卻沒有任何 linter 擋下"
grep -q 'games-isolation-scaffold-probe' <<<"$out" || fail "擋下的不是 games-isolation-scaffold-probe：$out"
rm games/memory-rush/internal/api/isolation_probe.go games/scaffold-probe/rootpkg.go

# 自檢：拿掉範本裡最上層檔案的 glob，同一個違規應該不再被擋。
# 違規檔要放回去，lint 本身也要成功：原本在違規檔刪掉之後才跑，lint 撞鎖或掛掉也照樣通過，等於沒驗（lessons L-1700）。
# time.Second 只有 depguard 擋得到，所以拿掉 glob 之後 lint 應該整個通過。
grep -v 'internal/sim/\*\.go"\|internal/sim/\*_test\.go"' scripts/templates/golangci-game.yml.tmpl >"$tmp/tmpl.mutated"
cp "$tmp/tmpl.mutated" scripts/templates/golangci-game.yml.tmpl
scripts/gen-golangci.sh >/dev/null || fail "自檢：重產失敗"
printf 'package sim\n\nimport "time"\n\n// D 故意違規：sim 不能 import time。\nconst D = time.Second\n' >games/scaffold-probe/internal/sim/violation.go
out=$(lint) || fail "自檢：拿掉最上層 glob 後只有 depguard 擋得到的違規應該沒人擋、lint 整個通過，卻失敗：$out"
if grep -q '(depguard)' <<<"$out"; then fail "自檢：拿掉最上層 glob 後 depguard 仍擋下，斷言沒有依賴那兩行"; fi
echo "scaffold.test：通過"
