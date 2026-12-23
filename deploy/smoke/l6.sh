#!/usr/bin/env bash
# L6 部署後冒煙：deploy/smoke/l6.sh <遊戲>=<網址> [<遊戲>=<網址> …]
# 要測的遊戲是能力宣告了 server 的每一款（make print-games CAPS=server，和映像同一個來源）；
# 每款是自己的伺服器、有自己的網址，網址由呼叫端明確給（本機 deploy/Makefile、CI image.yml、make verify-l6），不拿一個網址套到別款。
# 網址可以帶路徑前綴（對外是 https://<網域>/memory-rush/），結尾斜線可有可無：先去掉結尾斜線，curl 接 /healthz 這類路徑、
# bot 的 --base 用去掉斜線的網址（bot 自己補斜線再解析），Playwright 開頁時補回斜線。
# 清單是空的、項目格式不對、列了沒宣告 server 的遊戲、或宣告了的遊戲沒給網址，都記未通過。
# 這個環境故意沒放的遊戲用 L6_SKIP 列出（以空白分隔，deploy/ci/services.sh 的 skipped）：報告裡記「略過」，不算失敗。
# 每款逐項檢查，每項各自記結果，一項紅不遮住其他項（lessons L-014）：
#   1. /healthz、/readyz 回 200
#   2. 公網打 /metrics、/debug、/debug/、/debug/pprof/、/debug/hash 得 404（驗收 E3，#44；/debug/hash 只在測試模式存在，正式不能開）
#   3. bot 一局：games/<id>/cmd/bot 先建成執行檔，play --base <網址> --count 3，限時 L6_BOT_TIMEOUT 秒（預設 300）
#   4. Playwright 手機一局：deploy/smoke/games/<id>.mjs（沒有這個檔就算失敗，新遊戲上線前要補）；錄整局影片
#      bot 與 Playwright 同時起跑、各自配對打完一局，不保證進同一個房間。
#   5. 正式版前端沒有測試鉤子：各款腳本在頁面就緒後檢查，印出 testhook absent
#   6. 純積分聲明（憲法第 12 條）：由各款的 Playwright 腳本檢查；該款在 scripts/conformance-pending.tsv
#      還有 points-only-notice 這一列時記「待補」，不算失敗（列在待補清單的遊戲只能以試營運上架，大廳標「試營運」）
#   7. 內容安全政策（#114 P-06，只在走 edge、給了 L6_LOBBY 時查：政策由 edge 的站台設定加，本機一款一個埠直連伺服器時沒有）：
#      頁面恰好帶一個 Content-Security-Policy 或 -Report-Only，有 default-src 'self'、object-src 'none'、base-uri 'none'、
#      frame-ancestors 'none'，沒放行 'unsafe-…；Playwright 那局收到的違規（deploy/smoke/csp.mjs，強制與只回報都算）是 0 則。
#      只回報的階段靠這一項確認改成強制不會擋到遊戲。
# 大廳（L6_LOBBY=<網站根目錄>，例如 https://<網域>/；本機一款一個埠的冒煙沒有大廳，不給就不查）：
#   根目錄回 200 且是大廳頁、這次測的每一款都有連到 /<遊戲>/ 的「開始」、頁面上每個「開始」都連得到（200）、
#   L6_SKIP 的遊戲不在大廳上。「開始」的連結從頁面讀（data-testid="lobby-start-…" href="…" 同一行，web-lobby/render.sh 的寫法）。
#   後台（平台服務，大廳只列這個環境部署了的）：每一格的「開啟」（data-testid="lobby-open-…"）要連到本站的 /<後台>/，
#   那一頁與 /<後台>/healthz 都回 200。平台服務沒有 bot 與 Playwright，冒煙只到這裡。
# 產物目錄是 L6_OUT（預設 deploy/smoke/out），每款一個子目錄；結果表印到標準輸出，並寫到 <產物目錄>/l6-report.md。
# 全部通過才結束碼 0。從 repo 根目錄執行；需要 make、curl、go、timeout、pnpm（各款前端的 node_modules 已安裝）與 Playwright 的 chromium。
set -uo pipefail

root=$(cd "$(dirname "$0")/../.." && pwd)
out=${L6_OUT:-$root/deploy/smoke/out}
bot_timeout=${L6_BOT_TIMEOUT:-300}
mkdir -p "$out"
cd "$root" || exit 2

rows=()
fail=0
record() { # 名稱 結果(通過|未通過|待補|略過) 說明
  rows+=("| $1 | $2 | $3 |")
  [[ "$2" == 未通過 ]] && fail=1
  printf '%-34s %s  %s\n' "$1" "$2" "$3"
}

expect_status() { # 遊戲 網址 路徑 預期碼
  local got
  got=$(curl -sS -o /dev/null -w '%{http_code}' --max-time 10 "$2$3" 2>/dev/null || true)
  if [[ "$got" == "$4" ]]; then
    record "$1：GET $3" 通過 "回 $got"
  else
    record "$1：GET $3" 未通過 "預期 $4，得到 ${got:-連不上}"
  fi
}

csp_header() { # 遊戲 頁面網址 產物目錄：頁面恰好帶一個內容安全政策、必要的指令都在、沒放行 'unsafe-…
  local hdr="$3/page-headers.txt" got policy d miss='' mode=強制 lines=()
  got=$(curl -sS -o /dev/null -D "$hdr" -w '%{http_code}' --max-time 10 "$2" 2>/dev/null || true)
  if [[ "$got" != 200 ]]; then
    record "$1：內容安全政策" 未通過 "頁面預期 200，得到 ${got:-連不上}"
    return
  fi
  mapfile -t lines < <(grep -iE '^content-security-policy(-report-only)?:' "$hdr" | tr -d '\r')
  if ((${#lines[@]} == 0)); then
    record "$1：內容安全政策" 未通過 "頁面沒有內容安全政策標頭（edge 的站台設定每款那段要帶，deploy/bundle/game/site.caddy）"
    return
  elif ((${#lines[@]} > 1)); then
    record "$1：內容安全政策" 未通過 "有 ${#lines[@]} 個內容安全政策標頭，要恰好一個（$hdr）"
    return
  fi
  [[ "${lines[0],,}" != content-security-policy-report-only:* ]] || mode=只回報
  policy=${lines[0]#*:}
  for d in "default-src 'self'" "object-src 'none'" "base-uri 'none'" "frame-ancestors 'none'"; do
    [[ "$policy" == *"$d"* ]] || miss+="${miss:+、}$d"
  done
  if [[ -n "$miss" ]]; then
    record "$1：內容安全政策" 未通過 "少了 $miss（$hdr）"
  elif [[ "$policy" == *"'unsafe-"* ]]; then
    record "$1：內容安全政策" 未通過 "放行了 'unsafe-…（eval、內嵌腳本或樣式；$hdr）"
  else
    record "$1：內容安全政策" 通過 "$mode（${lines[0]%%:*}）"
  fi
}

csp_violations() { # 遊戲 Playwright 的紀錄：那局收到的違規是 0 則（各款腳本以 deploy/smoke/csp.mjs 印「csp violations <則數>」）
  local total first
  total=$(sed -nE 's/^csp violations ([0-9]+)$/\1/p' "$2" 2>/dev/null | tail -n 1)
  if [[ -z "$total" ]]; then
    record "$1：內容安全政策的違規" 未通過 "沒有拿到 Playwright 那局的違規統計（見 $2）"
  elif ((total == 0)); then
    record "$1：內容安全政策的違規" 通過 "Playwright 那局沒有違規（強制與只回報都算）"
  else
    first=$(grep -m 1 '^csp violation ' "$2")
    record "$1：內容安全政策的違規" 未通過 "$total 則，第一則：${first#csp violation }（全部在 $2）"
  fi
}

pending() { # 遊戲 項目
  awk -F'\t' -v g="$1" -v i="$2" '$1 == g && $2 == i { found = 1 } END { exit !found }' scripts/conformance-pending.tsv
}

smoke_game() { # 遊戲 網址
  local id=$1 url=$2 game_out="$out/$1" bot_pid='' notice=0 script="deploy/smoke/games/$1.mjs"
  mkdir -p "$game_out"

  expect_status "$id" "$url" /healthz 200
  expect_status "$id" "$url" /readyz 200
  expect_status "$id" "$url" /metrics 404
  expect_status "$id" "$url" /debug 404 # /debug 與 /debug/ 本身也擋（#44，驗收 E3 的字面）
  expect_status "$id" "$url" /debug/ 404
  expect_status "$id" "$url" /debug/pprof/ 404
  expect_status "$id" "$url" /debug/hash 404

  # bot 先建好再起跑，配對等待（每款伺服器自己的上限）不會被編譯時間吃掉
  if [[ ! -d "games/$id/cmd/bot" ]]; then
    record "$id：bot 一局" 未通過 "沒有 games/$id/cmd/bot"
  elif ! go build -o "$game_out/bot" "./games/$id/cmd/bot" >"$game_out/bot-build.log" 2>&1; then
    record "$id：bot 一局" 未通過 "建不出 bot，見 $game_out/bot-build.log"
  else
    timeout "$bot_timeout" "$game_out/bot" play --base "$url" --count 3 --name L6 >"$game_out/bot.log" 2>&1 &
    bot_pid=$!
  fi

  if [[ -f "$script" ]]; then
    pending "$id" points-only-notice && notice=1
    # 頁面網址要以 / 結尾（protocol.md §4「網址的基準」）：直接開補上斜線的網址，不靠站台設定的 308 轉址
    if L6_NOTICE_PENDING=$notice pnpm -C "games/$id/web" exec node "$root/$script" "$url/" "$game_out" >"$game_out/playwright.log" 2>&1; then
      record "$id：Playwright 手機一局" 通過 "影片與截圖在 $game_out"
    else
      record "$id：Playwright 手機一局" 未通過 "見 $game_out/playwright.log：$(tail -n 1 "$game_out/playwright.log")"
    fi
    if grep -q '^testhook absent$' "$game_out/playwright.log"; then
      record "$id：正式版前端" 通過 "頁面上沒有測試鉤子"
    else
      record "$id：正式版前端" 未通過 "沒有確認到測試鉤子不存在（見 $game_out/playwright.log）"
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
  # 內容安全政策只在走 edge 時查（本機一款一個埠直連伺服器，政策由 edge 加，這裡沒有）
  if [[ -n "${L6_LOBBY-}" ]]; then
    csp_header "$id" "$url/" "$game_out"
    csp_violations "$id" "$game_out/playwright.log"
  fi

  if [[ -n "$bot_pid" ]]; then
    local rc=0
    wait "$bot_pid" || rc=$?
    if ((rc == 0)); then
      record "$id：bot 一局" 通過 "$(grep -c 一局結束 "$game_out/bot.log") 個 bot 打完"
    elif ((rc == 124)); then
      record "$id：bot 一局" 未通過 "$bot_timeout 秒內沒打完，見 $game_out/bot.log"
    else
      record "$id：bot 一局" 未通過 "見 $game_out/bot.log：$(tail -n 1 "$game_out/bot.log")"
    fi
  fi
}

# 要測哪些遊戲由能力宣告決定（和映像收哪些遊戲同一個來源）；清單只負責給每款的網址。
# 從 make 呼叫時（verify-l6、deploy/Makefile）不讓 GAME 與命令列變數把宣告縮小。
if ! declared=$(env -u GAME -u MAKEFLAGS make -s --no-print-directory -C "$root" print-games CAPS=server 2>"$out/print-games.err") ||
  [[ -z "$declared" ]]; then
  record "能力宣告" 未通過 "make print-games CAPS=server 沒有給出遊戲：$(head -n 1 "$out/print-games.err")"
fi
declared=" $declared "

if (($# == 0)); then
  record "遊戲清單" 未通過 "沒有給任何「遊戲=網址」"
fi
given=" "
skip=" ${L6_SKIP-} "
# 網址：主機、可選的埠、可選的路徑前綴（遊戲在 /<遊戲>/ 底下時，各項檢查、bot、Playwright 都接在前綴後面）。
# 不收帳號密碼（會被 curl 與 bot 當成認證送出，也會進到報告與產物）、查詢字串與片段（接上路徑後會變成別的網址）。
url_re='^https?://[A-Za-z0-9.-]+(:[0-9]{1,5})?(/[A-Za-z0-9._~-]+)*$'
for pair in "$@"; do
  id=${pair%%=*}
  url=${pair#*=}
  url=${url%/}
  if [[ "$pair" != *=* || ! "$id" =~ ^[a-z0-9][a-z0-9-]*$ || ! "$url" =~ $url_re ]]; then
    record "清單項目 $pair" 未通過 "要寫成 <遊戲>=<http(s)://主機[:埠][/路徑]>，不帶帳號密碼、查詢字串與片段"
  elif [[ "$declared" != *" $id "* ]]; then
    record "$id" 未通過 "沒有宣告 server（games/$id/game.mk 的 CAPS_$id），不是可部署的遊戲"
  elif [[ "$given" == *" $id "* ]]; then
    record "$id" 未通過 "清單裡出現兩次"
  elif [[ "$skip" == *" $id "* ]]; then
    given+="$id "
    record "$id" 未通過 "又要略過、又給了網址"
  else
    given+="$id "
    smoke_game "$id" "$url"
  fi
done
for id in $declared; do
  [[ "$given" == *" $id "* ]] && continue
  if [[ "$skip" == *" $id "* ]]; then
    record "$id" 略過 "這個環境沒放（deploy/ci/services.sh）"
  else
    record "$id" 未通過 "宣告了 server，清單卻沒有它的網址"
  fi
done
for id in $skip; do
  [[ "$declared" == *" $id "* ]] || record "$id" 未通過 "要略過的遊戲沒有宣告 server"
done

if [[ -n "${L6_LOBBY-}" ]]; then
  lobby=${L6_LOBBY%/}
  lobby_re='^https?://[A-Za-z0-9.-]+(:[0-9]{1,5})?$'
  page="$out/lobby.html"
  if [[ ! "$lobby" =~ $lobby_re ]]; then
    record "大廳" 未通過 "L6_LOBBY 要寫成 http(s)://主機[:埠]/（網站根目錄），不帶路徑、查詢字串與帳號密碼：$L6_LOBBY"
  else
    got=$(curl -sS -o "$page" -w '%{http_code}' --max-time 10 "$lobby/" 2>/dev/null || true)
    if [[ "$got" != 200 ]]; then
      record "大廳：GET /" 未通過 "預期 200，得到 ${got:-連不上}"
    elif ! grep -q 'data-testid="lobby"' "$page"; then
      record "大廳：GET /" 未通過 "回 200，但不是大廳頁（沒有 data-testid=lobby，存在 $page）"
    else
      record "大廳：GET /" 通過 "回 200"
      hrefs=()
      mapfile -t hrefs < <(sed -nE 's/.*data-testid="lobby-start-[a-z0-9-]+" href="([^"]*)".*/\1/p' "$page")
      lists() { local h; for h in "${hrefs[@]}"; do [[ "$h" == "/$1/"* ]] && return 0; done; return 1; }
      for id in $given; do
        if lists "$id"; then
          record "大廳：列出 $id" 通過 "有連到 /$id/ 的「開始」"
        else
          record "大廳：列出 $id" 未通過 "大廳沒有連到 /$id/ 的「開始」"
        fi
      done
      for id in $skip; do
        if lists "$id"; then
          record "大廳：沒列 $id" 未通過 "這個環境沒放 $id，大廳卻列了"
        else
          record "大廳：沒列 $id" 通過 "這個環境沒放它"
        fi
      done
      for h in "${hrefs[@]}"; do
        if [[ "$h" != /* || "$h" == //* ]]; then
          record "大廳：「開始」$h" 未通過 "要連到本站的 /<遊戲>/"
          continue
        fi
        got=$(curl -sS -o /dev/null -w '%{http_code}' --max-time 10 "$lobby${h//&amp;/&}" 2>/dev/null || true)
        if [[ "$got" == 200 ]]; then
          record "大廳：「開始」$h 連得到" 通過 "回 200"
        else
          record "大廳：「開始」$h 連得到" 未通過 "預期 200，得到 ${got:-連不上}"
        fi
      done
      # 後台（平台服務）：大廳只列這個環境部署了的（web-lobby/render.sh），每一格的「開啟」頁面與它底下的 /healthz 都要 200
      tools=()
      mapfile -t tools < <(sed -nE 's/.*data-testid="lobby-open-[a-z0-9-]+" href="([^"]*)".*/\1/p' "$page")
      for h in "${tools[@]}"; do
        if [[ ! "$h" =~ ^/[a-z0-9-]+/$ ]]; then
          record "大廳：「開啟」$h" 未通過 "要連到本站的 /<後台>/"
          continue
        fi
        got=$(curl -sS -o /dev/null -w '%{http_code}' --max-time 10 "$lobby$h" 2>/dev/null || true)
        if [[ "$got" == 200 ]]; then
          record "大廳：「開啟」$h 連得到" 通過 "回 200"
        else
          record "大廳：「開啟」$h 連得到" 未通過 "預期 200，得到 ${got:-連不上}"
        fi
        got=$(curl -sS -o /dev/null -w '%{http_code}' --max-time 10 "${lobby}${h}healthz" 2>/dev/null || true)
        if [[ "$got" == 200 ]]; then
          record "大廳：「開啟」$h 的 healthz" 通過 "回 200"
        else
          record "大廳：「開啟」$h 的 healthz" 未通過 "預期 200，得到 ${got:-連不上}"
        fi
      done
    fi
  fi
fi

{
  echo "## L6 冒煙：$*"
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
