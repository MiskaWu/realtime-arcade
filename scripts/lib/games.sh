#!/usr/bin/env bash
# 腳本共用：遊戲清單與埠號位移。用法：source "$(dirname "$0")/lib/games.sh"（呼叫端已 cd 到 repo 根）。
# 遊戲 = games/ 底下的目錄。GAME=<id> 縮小到單一遊戲；沒設時走訪全部。
# DEFAULT_GAME 是「單款遊戲的腳本」（壓測、效能報告、EXPLAIN）沒指定 GAME 時的預設值，整個 scripts/ 只有這一處寫死。
DEFAULT_GAME=memory-rush

# 全部遊戲 id，或 GAME 指定的那一款（不存在就報錯）。
list_games() {
  if [[ -n "${GAME:-}" ]]; then
    [[ -d "games/$GAME" ]] || { echo "找不到遊戲 games/$GAME" >&2; return 1; }
    echo "$GAME"
    return 0
  fi
  local d
  for d in games/*/; do [[ -d $d ]] && basename "$d"; done
}

# 單款遊戲的腳本用：GAME 或預設值。
one_game() {
  local g=${GAME:-$DEFAULT_GAME}
  [[ -d "games/$g" ]] || { echo "找不到遊戲 games/$g" >&2; return 1; }
  echo "$g"
}

# 埠號 = 基準 + PORT_OFFSET（環境變數，預設 0）。並行跑多份測試時各給不同位移。
# 埠號登記：本機服務與測試的基準埠一律在 1024–32767。Linux 的臨時埠範圍是 32768–60999，連出去的連線
# 會拿它當本機來源埠；固定埠落在裡面，就會偶發撞上前一步留下的連線而 bind 失敗（lessons L-1500）。
# 超出範圍（基準本身、或 PORT_OFFSET 推出去）直接失敗，不悄悄給一個會偶發撞埠的值。
# 用 `$(local_addr 基準) || exit 1` 取位址，失敗時腳本才會停下來（命令替換裡的失敗不會自己傳出去）。
port() {
  local p=$(($1 + ${PORT_OFFSET:-0}))
  if ((p < 1024 || p > 32767)); then
    echo "埠 $p（基準 $1 + PORT_OFFSET ${PORT_OFFSET:-0}）不在 1024–32767：32768 以上是 Linux 的臨時埠範圍，會偶發撞埠" >&2
    return 1
  fi
  echo "$p"
}
local_addr() { local p; p=$(port "$1") || return 1; echo "127.0.0.1:$p"; }
