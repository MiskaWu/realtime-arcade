#!/usr/bin/env bash
# check-game-caps.sh：game.mk 的 CAPS 宣告要和目錄樹對得上，兩個方向都擋（lessons L-031）。
# 封閉：暫存目錄放假的遊戲樹，用 CHECK_ROOT 指過去，不碰工作中的 repo。
source "$(dirname "$0")/lib/script-test.sh" || exit 1

mk() { # $1 名稱 $2 CAPS 內容；建一款遊戲 g，樹上有 sim、web、golden 的標誌檔
  local d
  d=$(newrepo "$1") || exit 1
  mkdir -p "$d/games/g/internal/sim" "$d/games/g/web" "$d/games/g/testdata/golden"
  : >"$d/games/g/web/package.json"; : >"$d/games/g/testdata/golden/a.replay.pb"
  printf 'CAPS_g := %s\n' "$2" >"$d/games/g/game.mk"
  echo "$d"
}
chk() { env CHECK_ROOT="$1" "$here/check-game-caps.sh"; }

d=$(mk c1 "sim web golden")
expect 0 "宣告和目錄樹一致，通過" chk "$d"
d=$(mk c2 "sim golden")
expect_out 1 "有 web/package.json 卻沒宣告 web：要失敗並點名 web" "沒宣告 web" chk "$d"
d=$(mk c3 "sim web")
expect_out 1 "有黃金重播卻沒宣告 golden（L2 會變成空的綠燈）：要失敗並點名 golden" "沒宣告 golden" chk "$d"
d=$(mk c4 "sim web golden e2e")
expect_out 1 "宣告了 e2e 卻沒有 playwright.config.ts：要失敗並點名 e2e" "宣告了 e2e" chk "$d"
d=$(mk c5 "sim web golden hover")
expect_out 1 "不認得的能力名稱：要失敗" "不認得的能力「hover」" chk "$d"
d=$(mk c6 "sim web golden"); printf '# 沒有 CAPS\n' >"$d/games/g/game.mk"
expect_out 1 "game.mk 沒有 CAPS_<id> 這一行：要失敗" "沒有 CAPS_g" chk "$d"
d=$(mk c7 "sim web golden"); mkdir -p "$d/games/spec/docs"; : >"$d/games/spec/RULES.md"
expect 0 "只有規格的遊戲（沒有 game.mk、沒有標誌檔）：通過" chk "$d"
d=$(mk c8 "sim web golden"); mkdir -p "$d/games/spec/internal/sim"
expect_out 1 "沒有 game.mk 的遊戲卻有 internal/sim：要失敗" "[spec] 有 games/spec/internal/sim" chk "$d"
d=$(mk c9 ""); rm -r "$d/games/g/internal" "$d/games/g/web" "$d/games/g/testdata"
expect 0 "沒有任何能力的遊戲：CAPS 寫成空的也通過" chk "$d"
d=$(mk c10 "sim web golden"); mkdir -p "$d/games/g/cmd/server"; : >"$d/games/g/cmd/server/main.go"
expect_out 1 "有 cmd/server/main.go 卻沒宣告 server（部署線會漏掉這款）：要失敗並點名 server" "沒宣告 server" chk "$d"
d=$(mk c11 "sim web golden server")
expect_out 1 "宣告了 server 卻沒有 cmd/server/main.go：要失敗並點名 server" "宣告了 server" chk "$d"
d=$(mk c12 "sim web golden server"); mkdir -p "$d/games/g/cmd/server"; : >"$d/games/g/cmd/server/main.go"
expect 0 "宣告了 server 且有 cmd/server/main.go：通過" chk "$d"

finish check-game-caps.test
