#!/usr/bin/env bash
# 本機服務與測試用的埠號（lessons L-1500）：
#   1. scripts/lib/games.sh 的 port() 只給 1024–32767 的埠（含 PORT_OFFSET），超出就失敗。
#      Linux 的臨時埠範圍是 32768–60999，連出去的連線會拿到那一段的埠當本機來源埠，
#      固定埠落在裡面，就會偶發撞上「前一步留下的連線」而 bind 失敗。
#   2. 腳本裡每個 `port <基準>` 的基準加上 PORT_OFFSET 上限後仍在範圍內，而且彼此不重複。
#   3. 腳本裡不寫死 127.0.0.1:<臨時埠範圍的埠>。
source "$(dirname "$0")/lib/script-test.sh" || exit 1
source "$here/lib/games.sh" || exit 1
# 外層環境的位移不帶進來（#187）：每個案例的位移由案例自己明寫，預設位移的案例才真的是 0。
unset PORT_OFFSET

MAX_OFFSET=1000 # 同時並行的份數上限（PORT_OFFSET 的實用上界）

# check_ports <腳本目錄>：違反的每一條印一行，有任何一條就失敗。
check_ports() {
  local dir=$1 bad=0 f line base seen=""
  for f in "$dir"/*.sh; do
    [[ $f == *.test.sh ]] && continue
    while read -r base; do
      [[ -n $base ]] || continue
      if ((base + MAX_OFFSET >= 32768 || base < 1024)); then
        echo "$(basename "$f")：port $base 加上位移 $MAX_OFFSET 落在 1024–32767 之外"; bad=1
      fi
      if [[ " $seen " == *" $base "* ]]; then
        echo "$(basename "$f")：port $base 已被別處用過"; bad=1
      fi
      seen="$seen $base"
    done < <(grep -oE '\$\((port|local_addr) [0-9]+\)' "$f" | grep -oE '[0-9]+')
    while read -r line; do
      [[ -n $line ]] || continue
      if ((line >= 32768)); then echo "$(basename "$f")：寫死的埠 $line 在臨時埠範圍內"; bad=1; fi
    done < <(grep -vE '^\s*#' "$f" | grep -oE '127\.0\.0\.1:[0-9]{5}' | grep -oE '[0-9]+$')
  done
  return $bad
}

expect 0 "目前 scripts/ 裡每個埠都在臨時埠範圍之外、彼此不重複" check_ports "$here"

mkdir -p "$work/bad" || exit 1
printf 'ADDR=127.0.0.1:$(port 38080)\n' >"$work/bad/a.sh"
expect_out 1 "基準落在臨時埠範圍（38080）要被擋下" "port 38080" check_ports "$work/bad"
printf 'ADDR=127.0.0.1:$(port 27080)\nB=127.0.0.1:$(port 27080)\n' >"$work/bad/a.sh"
expect_out 1 "兩處用同一個基準要被擋下" "已被別處用過" check_ports "$work/bad"
printf 'ADDR=127.0.0.1:39090\n' >"$work/bad/a.sh"
expect_out 1 "寫死臨時埠範圍的埠要被擋下" "寫死的埠 39090" check_ports "$work/bad"
printf 'ADDR=127.0.0.1:$(port 27080)\n' >"$work/bad/a.sh"
expect 0 "範圍內的基準通過" check_ports "$work/bad"

expect_out 0 "port 27080 在預設位移下是 27080" "27080" port 27080
(export PORT_OFFSET=10; expect_out 0 "位移 10 加進去" "27090" port 27080)
(export PORT_OFFSET=6000; expect_out 1 "位移把埠推進臨時埠範圍（27080+6000）要失敗" "臨時埠範圍" port 27080)
expect_out 1 "基準本身就在臨時埠範圍（38080）要失敗" "臨時埠範圍" port 38080
expect 1 "太小的埠（80）要失敗" port 80
# #187：並行的 worktree 會在環境裡設 PORT_OFFSET；外層的位移不能讓上面「預設位移」的案例變紅。
# 用自己再跑一次本測試來釘住（PORTS_TEST_INNER 防止無限遞迴）。
if [[ -z ${PORTS_TEST_INNER:-} ]]; then
  expect 0 "外層環境帶 PORT_OFFSET=2000 時本測試照樣通過" env PORTS_TEST_INNER=1 PORT_OFFSET=2000 bash "$here/ports.test.sh"
fi
finish ports.test
