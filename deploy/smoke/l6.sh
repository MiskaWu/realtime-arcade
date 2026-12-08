#!/usr/bin/env bash
# L6 部署後冒煙：deploy/smoke/l6.sh <網址> [產物目錄]
# 對一個跑起來的站（本機容器或預備環境）逐項檢查，每項各自記結果，一項紅不遮住其他項（lessons L-014）：
#   1. /healthz、/readyz 回 200
#   2. 公網打 /metrics、/debug/pprof/、/debug/hash 得 404（驗收 E3；/debug/hash 只在測試模式存在，正式不能開）
#   3. 每款遊戲（games/<id>/cmd/server）一局：Go bot 3 個與手機尺寸的 Playwright 單頁同時配對，打進同一房
#      - bot：go run ./games/<id>/cmd/bot play --base <網址>（約定：每款的 bot 指令吃同樣的參數）
#      - Playwright：deploy/smoke/games/<id>.mjs（沒有這個檔就算失敗，新遊戲上線前要補）；錄整局影片
#   4. 純積分聲明（憲法第 12 條）：由各款的 Playwright 腳本檢查；該款在 scripts/conformance-pending.tsv
#      還有 points-only-notice 這一列時記「待補」，不算失敗（列在待補清單的遊戲本來就不得上架）
# 結果表印到標準輸出，並寫到 <產物目錄>/l6-report.md；全部通過才結束碼 0。
# 從 repo 根目錄執行；需要 curl、go、pnpm（各款前端的 node_modules 已安裝）與 Playwright 的 chromium。
set -uo pipefail

base=${1:?用法：deploy/smoke/l6.sh <網址> [產物目錄]}
base=${base%/}
root=$(cd "$(dirname "$0")/../.." && pwd)
out=${2:-$root/deploy/smoke/out}
mkdir -p "$out"
cd "$root" || exit 2

rows=()
fail=0
record() { # 名稱 結果(通過|未通過|待補) 說明
  rows+=("| $1 | $2 | $3 |")
  [[ "$2" == 未通過 ]] && fail=1
  printf '%-34s %s  %s\n' "$1" "$2" "$3"
}

status_of() { curl -sS -o /dev/null -w '%{http_code}' --max-time 10 "$base$1" 2>/dev/null || true; }

expect_status() { # 路徑 預期碼
  local got
  got=$(status_of "$1")
  if [[ "$got" == "$2" ]]; then record "GET $1" 通過 "回 $got"; else record "GET $1" 未通過 "預期 $2，得到 ${got:-連不上}"; fi
}

pending() { # 遊戲 項目
  awk -F'\t' -v g="$1" -v i="$2" '$1 == g && $2 == i { found = 1 } END { exit !found }' scripts/conformance-pending.tsv
}

expect_status /healthz 200
expect_status /readyz 200
expect_status /metrics 404
expect_status /debug/pprof/ 404
expect_status /debug/hash 404

for d in games/*/cmd/server; do
  [[ -d "$d" ]] || continue
  id=${d#games/}
  id=${id%/cmd/server}
  game_out="$out/$id"
  mkdir -p "$game_out"

  bot_pid=
  if [[ -d "games/$id/cmd/bot" ]]; then
    go run "./games/$id/cmd/bot" play --base "$base" --count 3 --name L6 >"$game_out/bot.log" 2>&1 &
    bot_pid=$!
  else
    record "$id：bot 一局" 未通過 "沒有 games/$id/cmd/bot"
  fi

  script="deploy/smoke/games/$id.mjs"
  if [[ -f "$script" ]]; then
    notice=0
    pending "$id" points-only-notice && notice=1
    if L6_NOTICE_PENDING=$notice pnpm -C "games/$id/web" exec node "$root/$script" "$base" "$game_out" >"$game_out/playwright.log" 2>&1; then
      record "$id：Playwright 手機一局" 通過 "影片與截圖在 $game_out"
    else
      record "$id：Playwright 手機一局" 未通過 "見 $game_out/playwright.log：$(tail -n 1 "$game_out/playwright.log")"
    fi
    if ((notice)); then
      record "$id：純積分聲明" 待補 "scripts/conformance-pending.tsv 的 points-only-notice"
    elif grep -q '^notice ok$' "$game_out/playwright.log"; then
      record "$id：純積分聲明" 通過 "頁面上看得到"
    else
      record "$id：純積分聲明" 未通過 "頁面上沒有 data-testid=points-only-notice"
    fi
  else
    record "$id：Playwright 手機一局" 未通過 "沒有 $script"
  fi

  if [[ -n "$bot_pid" ]]; then
    if wait "$bot_pid"; then
      record "$id：bot 一局" 通過 "$(grep -c 一局結束 "$game_out/bot.log") 個 bot 打完"
    else
      record "$id：bot 一局" 未通過 "見 $game_out/bot.log：$(tail -n 1 "$game_out/bot.log")"
    fi
  fi
done

{
  echo "## L6 冒煙：$base"
  echo
  echo "| 項目 | 結果 | 說明 |"
  echo "|---|---|---|"
  printf '%s\n' "${rows[@]}"
} >"$out/l6-report.md"

if ((fail)); then
  echo "L6：有未通過的項目（$out/l6-report.md）"
  exit 1
fi
echo "L6：全部通過（$out/l6-report.md）"
