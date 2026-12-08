#!/usr/bin/env bash
# check-no-cashout.sh 的回歸測試：不碰現金：協定、伺服器、前端不得出現提領、儲值、玩家間轉移（憲法第 12 條）
# 由 make test-scripts（scripts/run-script-tests.sh）在誘餌 repo 裡執行；每支至少一組「一定過」與一組「一定不過」的資料，
# 證明檢查真的會擋（lessons L-014）。資料在暫存目錄現做，不放進 repo。用法：check-no-cashout.test.sh
source "$(dirname "$0")/lib/script-test.sh" || exit 1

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

finish check-no-cashout
