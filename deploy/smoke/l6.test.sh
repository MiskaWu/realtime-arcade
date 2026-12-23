#!/usr/bin/env bash
# deploy/smoke/l6.sh 的測試：在臨時目錄放一份 l6.sh 與假的遊戲，curl、go、pnpm 換成替身，
# 驗「遊戲 → 網址」清單、彙整（一項紅不遮住其他項、待補不算失敗）與結束碼。不連網、不起伺服器。
set -uo pipefail

here=$(cd "$(dirname "$0")" && pwd)
work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT

# 假的 repo：兩款有 bot 與冒煙腳本的遊戲；哪些宣告了 server 由 make 替身決定
tree="$work/repo"
mkdir -p "$tree/deploy/smoke/games" "$tree/scripts" "$work/bin"
cp "$here/l6.sh" "$tree/deploy/smoke/l6.sh"
printf 'game\titem\tnote\n' >"$tree/scripts/conformance-pending.tsv"
for g in memory-rush zz; do
  mkdir -p "$tree/games/$g/cmd/server" "$tree/games/$g/cmd/bot" "$tree/games/$g/web"
  echo 'package main' >"$tree/games/$g/cmd/server/main.go"
  echo '// 替身' >"$tree/deploy/smoke/games/$g.mjs"
done

# curl：記下打了哪個網址；/healthz、/readyz 回 200，其餘 404；FAKE_CODES 可覆寫（「網址=碼」以空白分隔）。
# 打 FAKE_LOBBY_URL 時把 FAKE_LOBBY_HTML 這個檔寫到 -o 指定的檔（大廳頁），碼照上面的規則。
# 有 -D <檔> 時把回應標頭寫進去：FAKE_HDR（printf %b 展開），沒設就是一個合格、只回報的內容安全政策；設成空字串就是沒有。
cat >"$work/bin/curl" <<'EOF'
#!/usr/bin/env bash
url=${!#}
echo "$url" >>"$FAKE_DIR/curl.log"
prev='' to='' hdr=''
for a in "$@"; do [[ "$prev" == -o ]] && to=$a; [[ "$prev" == -D ]] && hdr=$a; prev=$a; done
if [[ -n "${FAKE_LOBBY_URL:-}" && "$url" == "$FAKE_LOBBY_URL" && -n "$to" && "$to" != /dev/null ]]; then cp "$FAKE_LOBBY_HTML" "$to"; fi
good="content-security-policy-report-only: default-src 'self'; img-src 'self' data:; connect-src 'self' wss://a.test; object-src 'none'; base-uri 'none'; frame-ancestors 'none'; form-action 'none'\r\n"
[[ -z "$hdr" ]] || { echo "headers $url" >>"$FAKE_DIR/curl.log"; printf "HTTP/1.1 200 OK\r\n%b\r\n" "${FAKE_HDR-$good}" >"$hdr"; }
for kv in ${FAKE_CODES:-}; do [[ "${kv%=*}" == "$url" ]] && { printf '%s' "${kv##*=}"; exit 0; }; done
case "$url" in */healthz | */readyz) printf 200 ;; *) printf 404 ;; esac
EOF
# go build -o <檔> <套件>：產生假的 bot，印出網址與三行「一局結束」；FAKE_BOT_SLEEP 讓它晚結束
cat >"$work/bin/go" <<'EOF'
#!/usr/bin/env bash
[[ "$1 $2" == "build -o" ]] || exit 3
cat >"$3" <<'BOT'
#!/usr/bin/env bash
echo "bot base=$3"
sleep "${FAKE_BOT_SLEEP:-0}"
for _ in 1 2 3; do echo 一局結束; done
BOT
chmod +x "$3"
EOF
# make … print-games CAPS=server：印 FAKE_SERVER_GAMES（預設 memory-rush）；FAKE_MAKE_FAIL=1 時失敗。
# GAME 或 MAKEFLAGS 漏進來（會把宣告縮小）就失敗。
cat >"$work/bin/make" <<'EOF'
#!/usr/bin/env bash
[[ " $* " == *" print-games "* && " $* " == *" CAPS=server "* ]] || { echo "make 替身：沒預期的參數 $*" >&2; exit 3; }
[[ -z "${GAME+x}" && -z "${MAKEFLAGS+x}" ]] || { echo "make 替身：GAME 或 MAKEFLAGS 漏進來" >&2; exit 4; }
[[ -z "${FAKE_MAKE_FAIL:-}" ]] || { echo "make 替身：失敗" >&2; exit 2; }
echo "${FAKE_SERVER_GAMES-memory-rush}"
EOF
# pnpm -C <目錄> exec node <腳本> <網址> <產物目錄>：FAKE_PW 決定結果（ok、fail、hook；csp 是有一則違規、nocsp 是沒印違規統計）
cat >"$work/bin/pnpm" <<'EOF'
#!/usr/bin/env bash
echo "playwright url=$6" >>"$FAKE_DIR/pw.log"
case "${FAKE_PW:-ok}" in
  ok) echo 'testhook absent'; [[ "${L6_NOTICE_PENDING:-0}" == 1 ]] || echo 'notice ok'; echo 'csp violations 0'; exit 0 ;;
  hook) echo 'testhook present'; echo 'notice ok'; echo 'csp violations 0'; exit 0 ;;
  csp) echo 'testhook absent'; echo 'notice ok'; echo 'csp violation report script-src eval http://a.test/assets/pixi.js:36'; echo 'csp violations 1'; exit 0 ;;
  nocsp) echo 'testhook absent'; echo 'notice ok'; exit 0 ;;
  *) echo '[L6] 失敗：替身'; exit 1 ;;
esac
EOF
chmod +x "$work/bin/"*

fail=0
n=0
expect=() # 報告要含的列片段，每次 run 前設定
# run <名稱> <預期結束碼> -- <l6.sh 參數…>
run() {
  local name=$1 want_rc=$2
  shift 3
  n=$((n + 1))
  local case_dir="$work/case$n"
  mkdir -p "$case_dir"
  export FAKE_DIR="$case_dir"
  local rc=0
  (cd "$tree" && PATH="$work/bin:$PATH" L6_OUT="$case_dir/out" deploy/smoke/l6.sh "$@") >"$case_dir/stdout" 2>&1 || rc=$?
  local report="$case_dir/out/l6-report.md" ok=1 part
  [[ "$rc" == "$want_rc" ]] || ok=0
  for part in "${expect[@]}"; do grep -qF -- "$part" "$report" 2>/dev/null || ok=0; done
  if ((ok)); then
    echo "ok   $name"
  else
    echo "FAIL $name（結束碼 $rc，要 $want_rc；報告要含：${expect[*]}）"
    sed 's/^/     /' "$case_dir/stdout"
    fail=1
  fi
  expect=()
}

expect=("遊戲清單 | 未通過 | 沒有給任何")
run "清單是空的：未通過" 1 --
expect=("清單項目 memory-rush | 未通過")
run "項目格式不對：未通過" 1 -- memory-rush
expect=("清單項目 memory-rush=ftp://x | 未通過")
run "網址不是 http(s)：未通過" 1 -- memory-rush=ftp://x
expect=("清單項目 memory-rush=https://u:p@example.com | 未通過")
run "網址帶帳號密碼：未通過" 1 -- memory-rush=https://u:p@example.com
expect=("清單項目 memory-rush=https://a.test/memory-rush/?x=1 | 未通過")
run "網址帶查詢字串：未通過" 1 -- "memory-rush=https://a.test/memory-rush/?x=1"
expect=("清單項目 memory-rush=https://a.test/memory-rush/#x | 未通過")
run "網址帶片段：未通過" 1 -- "memory-rush=https://a.test/memory-rush/#x"
expect=("nope | 未通過 | 沒有宣告 server" "memory-rush | 未通過 | 宣告了 server，清單卻沒有它的網址")
run "列了沒宣告 server 的遊戲：未通過" 1 -- nope=http://n.test
expect=("memory-rush：GET /healthz | 通過" "memory-rush：bot 一局 | 通過 | 3 個 bot 打完" "memory-rush：正式版前端 | 通過" "memory-rush：純積分聲明 | 通過")
run "一款全部通過（網址結尾的斜線去掉）" 0 -- memory-rush=http://a.test/
expect=("memory-rush：GET /healthz | 通過" "zz | 未通過 | 宣告了 server，清單卻沒有它的網址")
FAKE_SERVER_GAMES="memory-rush zz" run "宣告了卻沒給網址：未通過" 1 -- memory-rush=http://a.test
expect=("memory-rush | 未通過 | 清單裡出現兩次")
run "同一款列兩次：未通過" 1 -- memory-rush=http://a.test memory-rush=http://b.test
expect=("能力宣告 | 未通過 | make print-games CAPS=server 沒有給出遊戲" "memory-rush | 未通過 | 沒有宣告 server")
FAKE_MAKE_FAIL=1 run "讀不到能力宣告：未通過" 1 -- memory-rush=http://a.test
expect=("能力宣告 | 未通過 | make print-games CAPS=server 沒有給出遊戲")
FAKE_SERVER_GAMES="" run "沒有任何遊戲宣告 server：未通過" 1 -- memory-rush=http://a.test
expect=("memory-rush：GET /healthz | 通過")
GAME=zz MAKEFLAGS=" -- GAME=zz" run "從 make 呼叫時 GAME 不會把宣告縮小" 0 -- memory-rush=http://a.test

# 這個環境故意沒放的遊戲（deploy/ci/services.sh 的 skipped）：看得到「略過」，不算失敗；只認宣告了 server、又沒給網址的
expect=("memory-rush：GET /healthz | 通過" "zz | 略過 |")
FAKE_SERVER_GAMES="memory-rush zz" L6_SKIP=zz run "這個環境故意沒放的遊戲：略過" 0 -- memory-rush=http://a.test
expect=("zz | 未通過 | 又要略過、又給了網址")
FAKE_SERVER_GAMES="memory-rush zz" L6_SKIP=zz run "又要略過、又給了網址：未通過" 1 -- memory-rush=http://a.test zz=http://b.test
expect=("nope | 未通過 | 要略過的遊戲沒有宣告 server")
L6_SKIP=nope run "略過沒宣告 server 的遊戲：未通過" 1 -- memory-rush=http://a.test

# 兩款各打自己的網址：curl、bot、Playwright 都不能跨款
expect=("memory-rush：Playwright 手機一局 | 通過" "zz：Playwright 手機一局 | 通過")
FAKE_SERVER_GAMES="memory-rush zz" run "兩款都通過" 0 -- memory-rush=http://a.test zz=http://b.test
case_dir="$work/case$n"
if grep -q '^http://a.test/' "$case_dir/curl.log" && grep -q '^http://b.test/' "$case_dir/curl.log" &&
  grep -q 'base=http://a.test$' "$case_dir/out/memory-rush/bot.log" && grep -q 'base=http://b.test$' "$case_dir/out/zz/bot.log" &&
  [[ $(grep -c 'url=http://a.test/$' "$case_dir/pw.log") == 1 && $(grep -c 'url=http://b.test/$' "$case_dir/pw.log") == 1 ]]; then
  echo "ok   兩款的 curl、bot、Playwright 各自打自己的網址"
else
  echo "FAIL 兩款的 curl、bot、Playwright 沒有各自打自己的網址"
  fail=1
fi

# 網址帶路徑前綴，結尾斜線可有可無：curl 接在前綴後面（不出現 //），bot 拿不帶斜線的服務根（它自己補），
# Playwright 開帶斜線的頁面（頁面網址要以 / 結尾，protocol.md §4「網址的基準」；不靠站台設定的 308）
for u in https://a.test/memory-rush/ https://a.test/memory-rush; do
  expect=("memory-rush：GET /healthz | 通過" "memory-rush：Playwright 手機一局 | 通過")
  run "帶路徑前綴：$u" 0 -- "memory-rush=$u"
  case_dir="$work/case$n"
  if grep -qx 'https://a.test/memory-rush/healthz' "$case_dir/curl.log" && ! grep -qE '[^:]//' "$case_dir/curl.log" &&
    grep -qx 'bot base=https://a.test/memory-rush' "$case_dir/out/memory-rush/bot.log" &&
    grep -qx 'playwright url=https://a.test/memory-rush/' "$case_dir/pw.log"; then
    echo "ok   帶路徑前綴（$u）：curl、bot、Playwright 的網址都對"
  else
    echo "FAIL 帶路徑前綴（$u）：curl、bot、Playwright 的網址不對"
    cat "$case_dir/curl.log" "$case_dir/out/memory-rush/bot.log" "$case_dir/pw.log" | sed 's/^/     /'
    fail=1
  fi
done

expect=("memory-rush：GET /metrics | 未通過 | 預期 404，得到 200" "memory-rush：GET /debug/hash | 通過" "memory-rush：bot 一局 | 通過")
FAKE_CODES="http://a.test/metrics=200" run "一項紅不遮住其他項" 1 -- memory-rush=http://a.test
# /debug 與 /debug/ 本身也要 404（#44，驗收 E3 的字面）：整理路徑時去掉結尾斜線，回首頁 200 也算未通過
expect=("memory-rush：GET /debug | 未通過 | 預期 404，得到 200" "memory-rush：GET /debug/ | 未通過 | 預期 404，得到 200" "memory-rush：GET /debug/pprof/ | 通過")
FAKE_CODES="http://a.test/debug=200 http://a.test/debug/=200" run "/debug 與 /debug/ 回首頁：未通過" 1 -- memory-rush=http://a.test
expect=("memory-rush：GET /debug | 通過" "memory-rush：GET /debug/ | 通過")
run "/debug 與 /debug/ 回 404：通過" 0 -- memory-rush=http://a.test
expect=("memory-rush：GET /healthz | 未通過 | 預期 200，得到 000")
FAKE_CODES="http://a.test/healthz=000" run "連不上記未通過" 1 -- memory-rush=http://a.test
expect=("memory-rush：bot 一局 | 未通過 | 1 秒內沒打完")
FAKE_BOT_SLEEP=3 L6_BOT_TIMEOUT=1 run "bot 超過時限：未通過" 1 -- memory-rush=http://a.test
expect=("memory-rush：正式版前端 | 未通過")
FAKE_PW=hook run "前端還有測試鉤子：未通過" 1 -- memory-rush=http://a.test
expect=("memory-rush：Playwright 手機一局 | 未通過" "memory-rush：正式版前端 | 未通過")
FAKE_PW=fail run "Playwright 失敗：未通過" 1 -- memory-rush=http://a.test
# 大廳（L6_LOBBY 給了才查；本機一款一個埠的冒煙沒有大廳）：根目錄 200、列出每款、「開始」都連得到、略過的不列
lobby_page() { # lobby_page <款式 id=網址…> [+<後台 id>=網址…]：寫一份大廳頁，每張卡一行「開始」，+ 開頭的是後台那一格的「開啟」
  {
    echo '<main data-testid="lobby">'
    for kv in "$@"; do
      if [[ "$kv" == +* ]]; then
        kv=${kv#+}
        echo "<a class=\"btn\" data-testid=\"lobby-open-${kv%%=*}\" href=\"${kv#*=}\" aria-label=\"開啟\">開啟</a>"
      else
        echo "<a class=\"btn\" data-testid=\"lobby-start-${kv%%=*}\" href=\"${kv#*=}\" aria-label=\"開始\">開始</a>"
      fi
    done
    echo '</main>'
  } >"$work/lobby.html"
}
export FAKE_LOBBY_HTML="$work/lobby.html" FAKE_LOBBY_URL=https://a.test/
both=(memory-rush=https://a.test/memory-rush/ zz=https://a.test/zz/)
ok_codes="https://a.test/=200 https://a.test/memory-rush/=200 https://a.test/zz/=200"
lobby_page memory-rush=/memory-rush/ zz=/zz/
expect=("大廳：GET / | 通過" "大廳：列出 memory-rush | 通過" "大廳：列出 zz | 通過" "大廳：「開始」/zz/ 連得到 | 通過")
FAKE_SERVER_GAMES="memory-rush zz" FAKE_CODES=$ok_codes L6_LOBBY=https://a.test/ run "大廳列出每款並連得到" 0 -- "${both[@]}"
lobby_page memory-rush=/memory-rush/
expect=("大廳：列出 memory-rush | 通過" "大廳：列出 zz | 未通過 | 大廳沒有連到 /zz/ 的「開始」")
FAKE_SERVER_GAMES="memory-rush zz" FAKE_CODES=$ok_codes L6_LOBBY=https://a.test/ run "大廳少列一款：未通過" 1 -- "${both[@]}"
lobby_page memory-rush=/memory-rush/ zz=/zz/ neon=/zz/?title=neon
expect=("大廳：「開始」/zz/?title=neon 連得到 | 未通過 | 預期 200，得到 404")
FAKE_SERVER_GAMES="memory-rush zz" FAKE_CODES=$ok_codes L6_LOBBY=https://a.test/ run "大廳的連結打不開：未通過" 1 -- "${both[@]}"
lobby_page memory-rush=/memory-rush/ zz=https://evil.test/zz/
expect=("大廳：「開始」https://evil.test/zz/ | 未通過 | 要連到本站的 /<遊戲>/")
FAKE_SERVER_GAMES="memory-rush zz" FAKE_CODES=$ok_codes L6_LOBBY=https://a.test/ run "大廳連到站外：未通過" 1 -- "${both[@]}"
lobby_page memory-rush=/memory-rush/ zz=/zz/
expect=("大廳：GET / | 未通過 | 預期 200，得到 500")
FAKE_SERVER_GAMES="memory-rush zz" FAKE_CODES="https://a.test/=500" L6_LOBBY=https://a.test/ run "大廳打不開：未通過" 1 -- "${both[@]}"
expect=("zz | 略過 |" "大廳：沒列 zz | 未通過 | 這個環境沒放 zz，大廳卻列了")
FAKE_SERVER_GAMES="memory-rush zz" FAKE_CODES=$ok_codes L6_SKIP=zz L6_LOBBY=https://a.test/ run "大廳列了沒放的遊戲：未通過" 1 -- memory-rush=https://a.test/memory-rush/
lobby_page memory-rush=/memory-rush/
expect=("zz | 略過 |" "大廳：沒列 zz | 通過")
FAKE_SERVER_GAMES="memory-rush zz" FAKE_CODES=$ok_codes L6_SKIP=zz L6_LOBBY=https://a.test/ run "略過的遊戲不在大廳" 0 -- memory-rush=https://a.test/memory-rush/
expect=("大廳 | 未通過 | L6_LOBBY 要寫成")
L6_LOBBY="https://a.test/?x=1" run "大廳網址不合法：未通過" 1 -- memory-rush=http://a.test
expect=("memory-rush：GET /healthz | 通過")
run "沒給 L6_LOBBY 就不查大廳" 0 -- memory-rush=http://a.test
if grep -q '大廳' "$work/case$n/out/l6-report.md"; then echo "FAIL 沒給 L6_LOBBY 卻查了大廳"; fail=1; else echo "ok   沒給 L6_LOBBY 時報告裡沒有大廳"; fi
if grep -q '內容安全政策' "$work/case$n/out/l6-report.md"; then
  echo "FAIL 沒給 L6_LOBBY（本機一款一個埠、沒有 edge）卻查了內容安全政策"; fail=1
else
  echo "ok   沒給 L6_LOBBY 時不查內容安全政策（政策由 edge 加，本機直連伺服器沒有）"
fi

# 內容安全政策（#114 P-06）：走 edge（給了 L6_LOBBY）時，每款的頁面恰好帶一個、要有的指令都在、沒放行 unsafe-；
# Playwright 那局收到的違規（強制與只回報兩種都算）是 0 則。
mr=(memory-rush=https://a.test/memory-rush/)
mr_codes="https://a.test/=200 https://a.test/memory-rush/=200"
lobby_page memory-rush=/memory-rush/
strict="default-src 'self'; img-src 'self' data:; connect-src 'self' wss://a.test; object-src 'none'; base-uri 'none'; frame-ancestors 'none'; form-action 'none'"
expect=("memory-rush：內容安全政策 | 通過 | 只回報" "memory-rush：內容安全政策的違規 | 通過 | Playwright 那局沒有違規")
FAKE_CODES=$mr_codes L6_LOBBY=https://a.test/ run "走 edge：頁面帶只回報的內容安全政策、沒有違規" 0 -- "${mr[@]}"
if grep -qx 'headers https://a.test/memory-rush/' "$work/case$n/curl.log"; then echo "ok   內容安全政策看的是遊戲頁（補上結尾斜線的網址）"; else echo "FAIL 沒有打遊戲頁拿標頭"; fail=1; fi
expect=("memory-rush：內容安全政策 | 通過 | 強制")
FAKE_HDR="Content-Security-Policy: $strict\r\n" FAKE_CODES=$mr_codes L6_LOBBY=https://a.test/ run "走 edge：強制的內容安全政策" 0 -- "${mr[@]}"
expect=("memory-rush：內容安全政策 | 未通過 | 頁面沒有內容安全政策標頭")
FAKE_HDR="" FAKE_CODES=$mr_codes L6_LOBBY=https://a.test/ run "走 edge：頁面沒有內容安全政策：未通過" 1 -- "${mr[@]}"
expect=("memory-rush：內容安全政策 | 未通過 | 少了 object-src 'none'")
FAKE_HDR="content-security-policy: default-src 'self'; base-uri 'none'; frame-ancestors 'none'\r\n" FAKE_CODES=$mr_codes L6_LOBBY=https://a.test/ run "走 edge：政策少了 object-src：未通過" 1 -- "${mr[@]}"
expect=("memory-rush：內容安全政策 | 未通過 | 放行了 'unsafe-")
FAKE_HDR="content-security-policy: $strict; script-src 'self' 'unsafe-eval'\r\n" FAKE_CODES=$mr_codes L6_LOBBY=https://a.test/ run "走 edge：政策放行 unsafe-eval：未通過" 1 -- "${mr[@]}"
expect=("memory-rush：內容安全政策 | 未通過 | 有 2 個")
FAKE_HDR="content-security-policy: $strict\r\ncontent-security-policy-report-only: $strict\r\n" FAKE_CODES=$mr_codes L6_LOBBY=https://a.test/ run "走 edge：兩個內容安全政策標頭：未通過" 1 -- "${mr[@]}"
expect=("memory-rush：內容安全政策的違規 | 未通過 | 1 則" "memory-rush：Playwright 手機一局 | 通過")
FAKE_PW=csp FAKE_CODES=$mr_codes L6_LOBBY=https://a.test/ run "走 edge：Playwright 那局有違規：未通過" 1 -- "${mr[@]}"
expect=("memory-rush：內容安全政策的違規 | 未通過 | 沒有拿到")
FAKE_PW=nocsp FAKE_CODES=$mr_codes L6_LOBBY=https://a.test/ run "走 edge：沒拿到違規統計：未通過" 1 -- "${mr[@]}"

# 後台（平台服務）：大廳只列這個環境部署了的，每一格的「開啟」頁面與它底下的 /healthz 都要 200
lobby_page memory-rush=/memory-rush/ +backoffice=/backoffice/
bo_codes="$mr_codes https://a.test/backoffice/=200"
expect=("大廳：「開啟」/backoffice/ 連得到 | 通過 | 回 200" "大廳：「開啟」/backoffice/ 的 healthz | 通過 | 回 200")
FAKE_CODES=$bo_codes L6_LOBBY=https://a.test/ run "大廳的後台連得到、健康" 0 -- "${mr[@]}"
if grep -qx 'https://a.test/backoffice/healthz' "$work/case$n/curl.log"; then echo "ok   後台的健康看的是 /<後台>/healthz"; else echo "FAIL 沒有打後台的 /healthz"; fail=1; fi
expect=("大廳：「開啟」/backoffice/ 連得到 | 未通過 | 預期 200，得到 503")
FAKE_CODES="$mr_codes https://a.test/backoffice/=503" L6_LOBBY=https://a.test/ run "大廳的後台打不開：未通過" 1 -- "${mr[@]}"
expect=("大廳：「開啟」/backoffice/ 的 healthz | 未通過 | 預期 200，得到 404")
FAKE_CODES="$bo_codes https://a.test/backoffice/healthz=404" L6_LOBBY=https://a.test/ run "大廳的後台不健康：未通過" 1 -- "${mr[@]}"
lobby_page memory-rush=/memory-rush/ +backoffice=https://evil.test/backoffice/
expect=("大廳：「開啟」https://evil.test/backoffice/ | 未通過 | 要連到本站的 /<後台>/")
FAKE_CODES=$bo_codes L6_LOBBY=https://a.test/ run "大廳的後台連到站外：未通過" 1 -- "${mr[@]}"
lobby_page memory-rush=/memory-rush/ +backoffice=/backoffice
expect=("大廳：「開啟」/backoffice | 未通過 | 要連到本站的 /<後台>/")
FAKE_CODES=$bo_codes L6_LOBBY=https://a.test/ run "大廳的後台連結少了結尾斜線：未通過" 1 -- "${mr[@]}"
unset FAKE_LOBBY_HTML FAKE_LOBBY_URL

printf 'memory-rush\tpoints-only-notice\t待補\n' >>"$tree/scripts/conformance-pending.tsv"
expect=("memory-rush：純積分聲明 | 待補")
run "聲明待補不算失敗" 0 -- memory-rush=http://a.test

if ((fail)); then
  echo "deploy/smoke 測試：有失敗"
  exit 1
fi
echo "deploy/smoke 測試：全部通過（$n 案加 7 項額外檢查）"
