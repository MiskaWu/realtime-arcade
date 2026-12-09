#!/usr/bin/env bash
# 根 Makefile 的逐款層測試：某一款失敗時整個 make 必須回非 0（舊的 shell 迴圈會吞掉前面的失敗）。
# 封閉：在 mktemp 的暫存目錄放一份 Makefile、兩款假遊戲（排前面的那款失敗）與假的 go／pnpm，不碰工作中的 repo。
set -uo pipefail
root=$(cd "$(dirname "$0")/.." && pwd)
tmp=$(mktemp -d) || exit 1
trap 'rm -r "$tmp"' EXIT
fail() { echo "makefile-layers.test 失敗：$1"; exit 1; }

cp "${MAKEFILE_UNDER_TEST:-$root/Makefile}" "$tmp/Makefile" || exit 1
mkdir -p "$tmp/bin" "$tmp/games/aaa-first/internal/sim" "$tmp/games/zzz-second/internal/sim" "$tmp/games/spec-only"
for g in aaa-first zzz-second; do
  mkdir -p "$tmp/games/$g/web" "$tmp/games/$g/testdata/golden" # 宣告了 web、golden 就要有標誌檔，根 Makefile 的守門會核對
  : >"$tmp/games/$g/web/package.json"; : >"$tmp/games/$g/testdata/golden/a.replay.pb"
  printf 'CAPS_%s := sim web golden\n' "$g" >"$tmp/games/$g/game.mk"
done
# spec-only：只有規格、沒有 game.mk，沒有任何能力，任何層都不該走訪它。
echo spec >"$tmp/games/spec-only/RULES.md"

# 假 go：依環境變數決定成功或失敗，並記下被呼叫的參數。
cat >"$tmp/bin/go" <<'EOF'
#!/usr/bin/env bash
echo "go $*" >>"$FAKE_LOG"
[[ -n ${FAKE_GO_FAIL:-} && $* == *"$FAKE_GO_FAIL"* ]] && exit 1
exit 0
EOF
cat >"$tmp/bin/pnpm" <<'EOF'
#!/usr/bin/env bash
echo "pnpm $*" >>"$FAKE_LOG"
[[ -n ${FAKE_PNPM_FAIL:-} && $* == *"$FAKE_PNPM_FAIL"* ]] && exit 1
exit 0
EOF
chmod +x "$tmp/bin/go" "$tmp/bin/pnpm"

run() { # 在暫存目錄跑 make，輸出留在 $out，回傳它的結束碼
  : >"$tmp/log"
  # env -u：從 make 裡呼叫這支測試時，外層的 GAME、MAKEFLAGS 不能滲進內層 make。
  out=$(cd "$tmp" && env -u GAME -u MAKEFLAGS -u MAKELEVEL -u MFLAGS FAKE_LOG="$tmp/log" make --no-print-directory "$@" GO="$tmp/bin/go" PNPM="$tmp/bin/pnpm" 2>&1)
}

# 對照：全部成功時結束碼為 0，且兩款宣告了 sim 的遊戲都走訪到，spec-only 沒有。
run verify-l1 || fail "全部成功時 make verify-l1 應該回 0：$out"
grep -q 'aaa-first/internal/sim' "$tmp/log" && grep -q 'zzz-second/internal/sim' "$tmp/log" || fail "兩款宣告了 sim 的遊戲都該被走訪"
! grep -q 'spec-only' "$tmp/log" || fail "沒有 game.mk 的遊戲不該被走訪"

# 逐行斷言：每款每個指令都各自出現一次（把某一行加 || true 或併進同一行，這裡會抓到）。
for g in aaa-first zzz-second; do
  grep -qxF "go test -race -count=1 ./games/$g/internal/sim/..." "$tmp/log" || fail "缺 $g 的第一個 go test 指令"
  grep -qxF "go test -race -count=20 -run TestDeterminism ./games/$g/internal/sim/" "$tmp/log" || fail "缺 $g 的第二個 go test 指令"
done

# 只讓排前面那款的「第一個」go test 失敗：整個 make 要失敗，而且那一款的第二個指令與下一款都不該再跑。
FAKE_GO_FAIL='-count=1 ./games/aaa-first/' run verify-l1 && fail "aaa-first 的第一個 go test 失敗時 make verify-l1 卻回 0（失敗被吞掉）"
! grep -q 'count=20.*aaa-first' "$tmp/log" || fail "同一款的第一個指令失敗後不該繼續跑第二個指令"
! grep -q 'zzz-second/internal/sim' "$tmp/log" || fail "前一款失敗後不該繼續跑下一款"

# 只讓第二個指令失敗（確保失敗不只在第一行才被看見）。
FAKE_GO_FAIL='-count=20 -run TestDeterminism ./games/aaa-first/' run verify-l1 && fail "aaa-first 的第二個 go test 失敗時 make verify-l1 卻回 0"

# 排前面的一款前端 lint 失敗（只讓 lint 那個指令失敗）。
FAKE_PNPM_FAIL='games/aaa-first/web lint' run lint-web && fail "aaa-first 的前端檢查失敗時 make lint-web 卻回 0（失敗被吞掉）"
! grep -q 'zzz-second/web' "$tmp/log" || fail "前一款失敗後不該繼續跑下一款的前端檢查"

# GAME 的值：空值會讓每一層走訪零款遊戲、什麼都不跑卻回 0，必須失敗；不存在的遊戲也失敗；指定一款就只跑那一款（lessons L-031）。
run verify-l1 GAME= && fail "make verify-l1 GAME=（空值）卻回 0：每一層都走訪零款遊戲，是安靜的綠燈"
grep -q '空值' <<<"$out" || fail "GAME 空值被擋下，但訊息沒說原因：$out"
run verify-l1 GAME=no-such-game && fail "GAME 指向不存在的遊戲卻回 0"
run verify-l1 GAME=zzz-second || fail "make verify-l1 GAME=zzz-second 應該回 0：$out"
grep -q 'zzz-second/internal/sim' "$tmp/log" && ! grep -q 'aaa-first' "$tmp/log" || fail "GAME=zzz-second 應該只跑那一款"

# 弱點掃描：主模組之外，tools/go.mod 與每個 tools/*/go.mod 都要掃。模組是自動找的，不靠清單：
# 清單寫死時 tools/k8s、tools/yq、tools/actionlint、tools/gitleaks 都漏掉過（#94 資安審查）。
# 一個模組有漏洞時整個 make 要失敗，但其他模組照樣掃完，結果都看得到（lessons L-014）。
mkdir -p "$tmp/tools/aaa" "$tmp/tools/zzz"
: >"$tmp/tools/go.mod"
: >"$tmp/tools/aaa/go.mod"
: >"$tmp/tools/zzz/go.mod"
run vuln || fail "沒有漏洞時 make vuln 應該回 0：$out"
for m in tools tools/aaa tools/zzz; do
  grep -q -- "govulncheck -C $m tool\$" "$tmp/log" || fail "make vuln 沒有掃工具模組 $m：$(cat "$tmp/log")"
done
FAKE_GO_FAIL='-C tools/aaa tool' run vuln && fail "工具模組 tools/aaa 有漏洞時 make vuln 卻回 0（失敗被吞掉）"
grep -q -- '-C tools/zzz tool' "$tmp/log" || fail "tools/aaa 失敗後 tools/zzz 也要掃完，結果才看得到"

echo "makefile-layers.test：通過"
