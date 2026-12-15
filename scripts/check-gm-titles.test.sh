#!/usr/bin/env bash
# check-gm-titles.sh 的回歸測試：GM 的遊戲清單（platform/gm/internal/app/games.yaml）裡老虎機的款式要和 games/slots/titles/ 一一對上
#（g-gm-slots-link S2）。資料在暫存目錄現做，不放進 repo；每條規則都有「一定過」與「一定不過」的資料（lessons L-014）。
source "$(dirname "$0")/lib/script-test.sh" || exit 1

chk="$here/check-gm-titles.sh"
r=$work/root

# tree <GM 表的老虎機列…>：重做一棵樹，老虎機有 a（甲）、b（乙）兩款；GM 表先放百家樂與搶記憶體，再接給的列。
tree() {
  rm -rf "$r" && mkdir -p "$r/platform/gm/internal/app" "$r/games/slots/titles/a" "$r/games/slots/titles/b" || exit 1
  printf 'id: a\nname: 甲\ngrid: {reels: 5, rows: 3}\n' >"$r/games/slots/titles/a/title.yaml"
  printf 'id: b\nname: 乙\nstages: [next]\n' >"$r/games/slots/titles/b/title.yaml"
  {
    printf '# 說明\ngames:\n  - {id: baccarat, name: 百家樂, link: {game: baccarat}}\n'
    for row in "$@"; do printf '  - %s\n' "$row"; done
    printf '  - {id: memory-rush, name: 搶記憶體}\n'
  } >"$r/platform/gm/internal/app/games.yaml"
}
run() { CHECK_ROOT=$r "$chk"; }

ok_a='{id: slots-a, name: 老虎機・甲, link: {game: slots, title: a}}'
ok_b='{id: slots-b, name: 老虎機・乙, link: {game: slots, title: b}}'

tree "$ok_a" "$ok_b"
expect_out 0 "兩邊一致" "2 款" run

tree "$ok_a"
expect_out 1 "GM 少一款" "少了老虎機的款式 b" run

tree "$ok_a" "$ok_b" '{id: slots-c, name: 老虎機・丙, link: {game: slots, title: c}}'
expect_out 1 "GM 多一款" "c 不在 games/slots/titles" run

tree "$ok_a" '{id: slots-b, name: 老虎機・丁, link: {game: slots, title: b}}'
expect_out 1 "畫面名稱和款式名不同" "老虎機・乙" run

tree "$ok_a" '{id: slots-x, name: 老虎機・乙, link: {game: slots, title: b}}'
expect_out 1 "編號不是 slots-<款式>" "slots-b" run

tree "$ok_a" "$ok_b"
printf 'id: c\nname: 丙\n' >"$r/games/slots/titles/b/title.yaml"
expect_out 1 "款式檔的 id 和目錄名不同" "目錄 b" run

tree "$ok_a" "$ok_b"
rm -rf "$r/games/slots/titles/a" "$r/games/slots/titles/b"
expect_out 1 "老虎機一款都沒有" "一款都沒有" run

tree "$ok_a" "$ok_b"
printf 'games: [\n' >"$r/platform/gm/internal/app/games.yaml"
expect 1 "GM 的表不是 YAML" run

tree "$ok_a" "$ok_b"
rm "$r/games/slots/titles/a/title.yaml"
expect 1 "款式目錄沒有 title.yaml" run

finish check-gm-titles
