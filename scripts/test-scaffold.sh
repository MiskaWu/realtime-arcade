#!/usr/bin/env bash
# make test-scaffold：腳手架自測。產生一款暫時的空遊戲，確認（1）它的 lint 與 sim 純度全過、（2）已存在的遊戲不會被覆寫、
# （3）故意放一個違規 import（sim 引入 time）時 depguard 真的擋下、（4）沒有重播工具的遊戲不能 golden-init。
# 結束時（含失敗）移除暫時的遊戲目錄、協定與產生碼，並重產 .golangci.yml。
# 會暫時改動工作樹，不要和別的 make 同時跑。
set -uo pipefail
cd "$(dirname "$0")/.." || exit 1
GOTOOL=(go tool -modfile=tools/go.mod)
# 路徑寫死（不用變數拼出來的路徑去刪）。
[[ ! -e games/scaffold-probe && ! -e proto/scaffoldprobe ]] || { echo "games/scaffold-probe 或 proto/scaffoldprobe 已存在（上次沒清乾淨？）"; exit 1; }
cleanup() {
  rm -r games/scaffold-probe proto/scaffoldprobe gen/go/scaffoldprobe 2>/dev/null
  scripts/gen-golangci.sh >/dev/null
}
trap cleanup EXIT
fail() { echo "test-scaffold 失敗：$1"; exit 1; }

scripts/new-game.sh scaffold-probe request >/dev/null || fail "make new-game 沒有成功"
scripts/gen-golangci.sh --check >/dev/null || fail "產生後 .golangci.yml 與 games/* 不同步"
GAME=scaffold-probe scripts/check-sim-purity.sh >/dev/null || fail "空遊戲的 sim 純度沒過"
"${GOTOOL[@]}" golangci-lint run ./games/scaffold-probe/... >/dev/null || fail "空遊戲的 golangci-lint 沒過"
if scripts/new-game.sh scaffold-probe request >/dev/null 2>&1; then fail "已存在的遊戲應該被拒絕覆寫"; fi

cat >games/scaffold-probe/internal/sim/violation.go <<'GO'
package sim

import "time"

// Now 故意違規：sim 不能 import time。
func Now() int64 { return time.Now().Unix() }
GO
if "${GOTOOL[@]}" golangci-lint run ./games/scaffold-probe/... >/dev/null 2>&1; then
  fail "sim 引入 time 時 depguard 沒有擋下（規則失效）"
fi
rm -f games/scaffold-probe/internal/sim/violation.go
if scripts/golden-init.sh scaffold-probe >/dev/null 2>&1; then fail "沒有 cmd/replay 的遊戲不該 golden-init 成功"; fi
echo "test-scaffold：通過"
