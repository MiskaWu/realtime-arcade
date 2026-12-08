#!/usr/bin/env bash
# 腳手架自測（make test-scaffold）：在暫存副本裡產生一款空遊戲，確認
#  1. 空遊戲的逐款規則、sim 純度、lint 全過；已存在的遊戲不會被覆寫；沒有重播工具的遊戲不能 golden-init；
#  2. sim 最上層檔案 import "time" 時，是 depguard 的 sim-pure 規則擋下（不是別的 linter）；
#  3. 自檢：把範本裡「sim 最上層檔案」的 glob 拿掉（L-025 的舊寫法）重產之後，同一個違規不再被 depguard 擋下，
#     證明第 2 項的斷言真的依賴那兩行。
# 封閉：只複製 git 追蹤的檔案到 mktemp 的暫存目錄，所有改動都在副本裡；工作中的 repo 不動。
# 未提交的新檔要先 git add，副本才看得到。
set -uo pipefail
# 在 git hook 裡跑時 GIT_DIR 等變數指向真的 repo；清掉，這支只會讀 git ls-files（lessons L-020）。
while read -r v; do unset "$v"; done < <(git rev-parse --local-env-vars)
export GIT_CONFIG_GLOBAL=/dev/null GIT_CONFIG_NOSYSTEM=1
root=$(cd "$(dirname "$0")/.." && pwd)
tmp=$(mktemp -d) || exit 1
trap 'rm -r "$tmp"' EXIT
fail() { echo "scaffold.test 失敗：$1"; exit 1; }

cd "$root" || exit 1
git ls-files | while IFS= read -r f; do [[ -e $f ]] && echo "$f"; done | tar -cf - -T - | tar -xf - -C "$tmp" || fail "複製副本失敗"
cd "$tmp" || exit 1
GOTOOL=(go tool -modfile=tools/go.mod)
lint() { "${GOTOOL[@]}" golangci-lint run ./games/scaffold-probe/... 2>&1; }

scripts/new-game.sh scaffold-probe request >/dev/null || fail "make new-game 沒有成功"
scripts/gen-golangci.sh --check >/dev/null || fail "產生後 .golangci.yml 與 games/* 不同步"
GAME=scaffold-probe scripts/check-sim-purity.sh >/dev/null || fail "空遊戲的 sim 純度沒過"
scripts/check-game-conformance.sh >/dev/null || fail "空遊戲沒通過第 14 條的規章檢查（scripts/check-game-conformance.sh）：範本的 RULES.md 要指向存在的測試或腳本"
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

# 自檢：拿掉範本裡最上層檔案的 glob，同一個違規應該不再被擋。
grep -v 'internal/sim/\*\.go"\|internal/sim/\*_test\.go"' scripts/templates/golangci-game.yml.tmpl >"$tmp/tmpl.mutated"
cp "$tmp/tmpl.mutated" scripts/templates/golangci-game.yml.tmpl
scripts/gen-golangci.sh >/dev/null || fail "自檢：重產失敗"
if grep -q '(depguard)' <<<"$(lint)"; then fail "自檢：拿掉最上層 glob 後 depguard 仍擋下，斷言沒有依賴那兩行"; fi
echo "scaffold.test：通過"
