#!/usr/bin/env bash
# check-game-caps.sh：game.mk 的 CAPS 宣告要和目錄樹對得上，兩個方向都擋（lessons L-031）。
# 封閉：暫存目錄放假的遊戲樹，用 CHECK_ROOT 指過去，不碰工作中的 repo。
source "$(dirname "$0")/lib/script-test.sh" || exit 1

mk() { # $1 名稱 $2 CAPS 內容；建一款遊戲 g，樹上有 sim、web、golden 的標誌檔
  local d
  d=$(newrepo "$1") || exit 1
  cp "$here/../Makefile" "$d/Makefile"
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

# 追蹤單 #51：腳本只讀第一個 CAPS 賦值，make 卻取最後一次求值的結果。判斷改放在根 Makefile，解析時就跑，核對各層實際走訪的 GAMES_<能力>。
d=$(mk e1 "sim web golden"); printf 'CAPS_g :=\n' >>"$d/games/g/game.mk"
expect_out 1 "game.mk 末尾又加一行空宣告（make 取最後一次，L1、L2 會被略過）：要失敗並點名沒宣告" "沒宣告 sim" chk "$d"
d=$(mk e2 "sim web golden"); printf 'CAPS_g += hover\n' >>"$d/games/g/game.mk"
expect_out 1 "game.mk 末尾用 += 加一個不認得的能力：要失敗" "不認得的能力「hover」" chk "$d"
d=$(mk e3 "sim web golden"); printf 'override CAPS_g := web\n' >>"$d/games/g/game.mk"
expect_out 1 "game.mk 末尾用 override 改成別的內容：要失敗" "沒宣告 sim" chk "$d"
d=$(mk e4 "sim web golden"); mkdir -p "$d/games/a/internal/sim"; printf "CAPS_a := sim\n" >"$d/games/a/game.mk"
printf 'CAPS_a :=\n' >>"$d/games/g/game.mk"
expect_out 1 "一款的 game.mk 跨檔把另一款（a，排在前面）的能力清空：要失敗並點名 a 沒宣告 sim" "[a] 有 games/a/internal/sim" chk "$d"
d=$(mk e5 "sim web golden"); printf 'CAPS_g := $(CAPS_g) \\\n  e2e\n' >>"$d/games/g/game.mk"
expect_out 1 "game.mk 用接續行重新賦值成多出 e2e：要失敗並點名 e2e" "宣告了 e2e" chk "$d"
d=$(mk e6 "sim web golden"); printf 'CAPS_g = sim web golden\n' >"$d/games/g/game.mk"
expect 0 "用 = 宣告（遞迴展開）、求值結果一致：通過" chk "$d"
d=$(mk e7 "sim web golden"); printf 'ifneq ($(wildcard nope),)\nCAPS_g :=\nendif\n' >>"$d/games/g/game.mk"
expect 0 "條件式沒成立，求值結果不變：通過（看求值結果，不看字面）" chk "$d"
d=$(mk e8 "sim web golden"); printf 'this is not make syntax ((\n' >>"$d/games/g/game.mk"
expect_out 1 "game.mk 語法錯誤、make 讀不了：要失敗並說明" "make 讀不了" chk "$d"

# #53 第一輪資安審查：守門和各層用同一次解析，不是另外模擬 include。
d=$(mk m1 "sim web golden"); printf "ifdef GAME_DIR\nCAPS_g :=\nendif\n" >>"$d/games/g/game.mk"
expect_out 1 "game.mk 用根 Makefile 先設好的變數（GAME_DIR）當條件清空能力：要失敗" "沒宣告 sim" chk "$d"
d=$(mk m2 "sim web golden"); printf "override GAMES_sim :=\n" >>"$d/games/g/game.mk"
expect 0 "game.mk 用 override 清空 GAMES_sim：根 Makefile 的 override 會蓋回來，各層照樣走訪，檢查通過" chk "$d"
expect_out 0 "同一份 game.mk：make 實際會走訪 g 的 sim（l1 的指令裡有 games/g/internal/sim）" "games/g/internal/sim" make -C "$d" -n verify-l1
d=$(mk m3 "sim web golden"); printf "override GAMES :=\n" >>"$d/games/g/game.mk"
expect_out 1 "game.mk 用 override 把 GAMES 清空（各層什麼都不走訪）：要失敗" "GAMES 被 game.mk 改過" chk "$d"
d=$(mk m4 "sim web golden"); printf "__caps_eval__ caps-check: bogus\nbogus: ; @echo ORIGIN:g=file\n" >>"$d/games/g/game.mk"
expect_out 1 "game.mk 加前置目標、配方印假行：輸出不是預期的那一行，不採信（舊寫法會採用最後一行）" "不採信" chk "$d"
d=$(mk m5 ""); printf 'ifeq ($(MAKECMDGOALS),caps-check)\nCAPS_g := sim web golden\nendif\n' >>"$d/games/g/game.mk"
expect 0 "game.mk 只在目標是 caps-check 時才宣告完整：這支腳本看到完整、通過" chk "$d"
expect_out 1 "同一份 game.mk，一般的 make 呼叫（各層真正會走的路）要在解析時失敗" "能力宣告不一致" make -C "$d" -n help
d=$(mk m6 "sim web golden"); printf '$(info 我是 game.mk 印的雜訊)\n' >>"$d/games/g/game.mk"
expect_out 1 "game.mk 在解析時印東西：輸出不是預期的那一行，不採信" "不採信" chk "$d"
d=$(mk m7 "sim web golden"); mkdir -p "$d/games/spec"; printf "CAPS_spec := sim\n" >>"$d/games/g/game.mk"
expect_out 1 "沒有 game.mk 的遊戲被別款設了 CAPS（跨檔設定）：要失敗並點名" "別款的 game.mk 設了 CAPS_spec" chk "$d"

# #53 第二輪審查：「該有哪些遊戲」不能由 game.mk 決定（GAME_SET、GAME、GAMES 三行讓守門與各層一起變空）。
d=$(mk n1 "sim web golden"); printf 'GAME_SET := yes\nGAME :=\nGAMES :=\n' >>"$d/games/g/game.mk"
expect_out 1 "game.mk 末尾加 GAME_SET、GAME、GAMES 三行把清單清空：要失敗，不能印「0 款一致」" "GAMES 被 game.mk 改過" chk "$d"
expect_out 1 "同一份 game.mk，make -n verify-l1 也要失敗（各層不能安靜變空）" "能力宣告不一致" make -C "$d" -n verify-l1
expect_out 1 "同一份 game.mk，make -n verify-l2 也要失敗" "能力宣告不一致" make -C "$d" -n verify-l2
d=$(mk n2 "sim web golden"); mkdir -p "$d/games/h/internal/sim"; printf 'CAPS_h := sim\n' >"$d/games/h/game.mk"
printf 'GAME_SET := yes\nGAME := g\nGAMES := g\n' >>"$d/games/g/game.mk"
expect_out 1 "game.mk 把清單改成只剩 g（另一款 h 被略過）：要失敗" "GAMES 被 game.mk 改過" chk "$d"
d=$(mk n3 "sim web golden"); mkdir -p "$d/games/h/internal/sim"; printf 'CAPS_h := sim\n' >"$d/games/h/game.mk"
printf 'override GAME := g\noverride GAMES := g\n' >>"$d/games/g/game.mk"
expect_out 1 "game.mk 用 override 改 GAME 與 GAMES：要失敗" "GAMES 被 game.mk 改過" chk "$d"
d=$(mk n4 "sim web golden"); mkdir -p "$d/games/h/internal/sim"; printf 'CAPS_h := sim\n' >"$d/games/h/game.mk"
expect 0 "命令列指定 GAME=g 只查那一款（h 不在範圍），是正當用法：make -n GAME=g caps-check 通過" make -C "$d" -n GAME=g caps-check
d=$(mk n5 "sim web golden"); printf 'CAPS_g :=\n' >>"$d/games/g/game.mk"
expect_out 1 "一條問題只印在一行（訊息裡的分號不把它拆成兩行）" "沒宣告 sim，該層會被略過" chk "$d"
d=$(mk n6 "sim web golden"); rm "$d/Makefile"
expect_out 1 "沒有 Makefile：要失敗並說明" "沒有 Makefile" chk "$d"
d=$(mk n7 "sim web golden"); rm -r "$d/games"
expect_out 1 "沒有任何遊戲目錄：要失敗，不印「0 款一致」" "沒有東西可檢查" chk "$d"
d=$(mk n8 "sim web golden")
expect_out 1 "找不到 make：要失敗並說明" "找不到 make" env PATH=/nonexistent CHECK_ROOT="$d" /bin/bash "$here/check-game-caps.sh"

finish check-game-caps.test
