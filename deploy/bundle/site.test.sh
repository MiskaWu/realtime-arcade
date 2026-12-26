#!/usr/bin/env bash
# 站台設定的行為測試：用 image.yml 釘版的 Caddy 映像，實際載入 build.sh 產生的站台設定；上游換成兩個假的位子
# （回報自己是哪個位子、收到的路徑、Host 與 X-Real-IP；位子 b 模擬換版時排空中的舊位子，/readyz 回 503），從主機逐條打路徑比對回應。
# 站台設定收三款（搶記憶體、百家樂、老虎機），後兩款各一個假的上游：驗每款只到自己的伺服器、一款倒了別款照常，
# 以及只收搶記憶體時另外兩款的網址是 404。
# 驗的是：遊戲在 /memory-rush/ 底下、前綴剝掉才轉給伺服器；根目錄是大廳（GET、HEAD，內容和站台設定裡的一字不差、列出放了的每一款）、
# 沒部署的後台（/backoffice/、/gm/）不列在大廳、網址是一般的 404；部署了平台服務（GM 後台、營運後台）時 /gm/、/backoffice/ 照遊戲一樣轉送、
# 大廳的那一格連過去、
# /memory-rush 補斜線並保留查詢字串、其餘 404；
# 前綴底下與根目錄的 /metrics、/debug、/internal（遊戲給平台服務的內部端點） 都擋，大小寫、多的斜線、名稱後面接 ; . 空白 NUL 也擋（驗收 E3）；
# 兩段 reverse_proxy 都覆寫用戶端帶的 X-Real-IP（驗收 E4）、Host 原樣轉給伺服器（WebSocket 同源檢查靠它）；
# 排空中的位子仍收帶它 cookie 的 WebSocket 重連、其餘請求改到另一個位子（驗收 E5）；位子跟著 cookie 走。
# site-check.sh 只看代入後的字面，這些行為它看不出來，所以另有這支。
# 用法：deploy/bundle/site.test.sh；DOCKER 預設 docker（本機用 podman：DOCKER=podman）。CADDY_IMAGE 沒給就讀 image.yml 的 env。
# edge-caddy 平台的全域設定（只信任 Cloudflare 的網段、只看 CF-Connecting-IP）也實際載入，灰色雲與橘色雲各驗一次。
# 需要 docker（或 podman）與 curl；會起十二個容器與一個網路，結束時收掉。
set -uo pipefail
here=$(cd "$(dirname "$0")" && pwd)
root=$(cd "$here/../.." && pwd)
docker=${DOCKER:-docker}
image=${CADDY_IMAGE:-$(sed -nE 's/^  CADDY_IMAGE: (.+)$/\1/p' "$root/.github/workflows/image.yml")}
[[ "$image" == *@sha256:* ]] || { echo "site.test.sh：讀不到釘了摘要的 Caddy 映像（「$image」）"; exit 1; }

project=arcade-next
domain=arcade-next.miskawu.com
name=site-test-$$
tmp=$(mktemp -d)
cleanup() {
  "$docker" rm -f "$name-edge" "$name-edge-loose" "$name-edge-orange" "$name-edge-gray" "$name-edge-solo" "$name-a" "$name-b" \
    "$name-baccarat" "$name-slots" "$name-gm" "$name-gm-demo" "$name-backoffice" "$name-edge-gm" >/dev/null 2>&1
  "$docker" network rm "$name" >/dev/null 2>&1
  rm -rf "$tmp"
}
trap cleanup EXIT
die() { echo "site.test.sh：$*"; exit 1; }

# site <輸出檔> <遊戲…>：產生收這幾款的站台設定。
# 只改站台位址：改成只聽 http 的 8080（測試不簽憑證），網域照舊，所以 Host 比對不變；其餘一字不改。
site() {
  local to=$1
  shift
  # 標籤照部署的格式 sha-<7>：預備環境的部署版本不是這個格式，build.sh 就擋
  "$here/build.sh" "$project" localhost/realtime-arcade:sha-5173e57 "$domain" "$to.d" "$@" >"$tmp/build.log" 2>&1 ||
    { cat "$tmp/build.log"; die "範本產生不出部署包（$*）"; }
  sed "s#^$domain {#http://$domain:8080 {#" "$to.d/$project/site.caddy" >"$to"
  grep -q "^http://$domain:8080 {" "$to" || die "站台設定裡找不到「$domain {」這一行"
}
site "$tmp/edge.caddy" baccarat memory-rush slots
site "$tmp/edge-solo.caddy" memory-rush
site "$tmp/edge-gm.caddy" baccarat memory-rush slots gm gm-demo backoffice

# 假的位子：每個請求都回報位子、路徑、X-Real-IP、Host。b 是排空中的舊位子：/readyz 回 503（伺服器排空時就是這樣），/healthz 照常 200。
for slot in a b; do
  {
    printf '%s\n' '{' '	admin off' '}' ':8080 {'
    [[ "$slot" == a ]] || printf '\t%s\n' 'respond /readyz "draining" 503'
    printf '\t%s\n' "respond \"slot=$slot path={http.request.uri.path} real_ip={http.request.header.X-Real-IP} host={http.request.hostport}\" 200"
    printf '%s\n' '}'
  } >"$tmp/up-$slot.caddy"
done

for g in baccarat slots gm gm-demo backoffice; do
  printf "%s\n" "{" "	admin off" "}" ":8080 {" \
    "	respond \"game=$g path={http.request.uri.path} real_ip={http.request.header.X-Real-IP} host={http.request.hostport}\" 200" "}" >"$tmp/up-$g.caddy"
done

"$docker" network create "$name" >/dev/null || die "建不了網路"
for slot in a b; do
  "$docker" run -d --name "$name-$slot" --network "$name" --network-alias "$project-memory-rush-$slot" \
    -v "$tmp/up-$slot.caddy:/etc/caddy/Caddyfile:ro" "$image" >/dev/null || die "起不了假的位子 $slot"
done
# 另外兩款只起位子 a：平常就只有一個位子在跑，另一個名字查不到
for g in baccarat slots gm gm-demo backoffice; do
  "$docker" run -d --name "$name-$g" --network "$name" --network-alias "$project-$g-a" \
    -v "$tmp/up-$g.caddy:/etc/caddy/Caddyfile:ro" "$image" >/dev/null || die "起不了假的 $g"
done
# req <路徑> [curl 參數…]：對 $port 上的 Caddy 打請求，印狀態碼；回應的標頭與內文留在 $tmp/hdr、$tmp/body
req() {
  local path=$1
  shift
  curl -sS --path-as-is --max-time 5 -o "$tmp/body" -D "$tmp/hdr" -w '%{http_code}' -H "Host: $domain" "$@" "http://127.0.0.1:$port$path" 2>"$tmp/curl.err"
}
# start_edge <容器名> <站台設定檔>：起一個 edge Caddy，等到它就緒，$port 指向它
start_edge() {
  "$docker" run -d --name "$1" --network "$name" -p 127.0.0.1::8080 \
    -v "$2:/etc/caddy/Caddyfile:ro" "$image" >/dev/null || die "起不了 Caddy（$1）"
  port=$("$docker" port "$1" 8080/tcp | head -n1)
  port=${port##*:}
  [[ "$port" =~ ^[0-9]+$ ]] || die "讀不到 Caddy 對外的埠（$1：「$port」）"
  local ready=0
  for _ in $(seq 1 60); do
    if [[ "$(req /memory-rush/healthz)" == 200 ]]; then ready=1; break; fi
    sleep 0.5
  done
  ((ready)) || { "$docker" logs "$1" 2>&1 | tail -n 20; die "Caddy 30 秒內沒有就緒（$1）"; }
}
start_edge "$name-edge" "$tmp/edge.caddy"

fail=0
# check <名稱> <路徑> <預期狀態碼> <內文要含（空字串不查）> [curl 參數…]；狀態碼 404 時另外確認沒有轉到上游
check() {
  local what=$1 path=$2 want=$3 has=$4
  shift 4
  local got ok=1
  got=$(req "$path" "$@")
  [[ "$got" == "$want" ]] || ok=0
  [[ -z "$has" ]] || grep -qF -- "$has" "$tmp/body" || ok=0
  [[ "$want" != 404 ]] || ! grep -qE 'slot=|game=' "$tmp/body" || ok=0
  if ((ok)); then
    echo "通過  $what"
  else
    echo "未通過  $what：$path 得到 $got（要 $want${has:+，內文要含「$has」}）；內文：$(head -c 200 "$tmp/body" | tr -d '\000')"
    fail=1
  fi
}
# location <名稱> <路徑> <預期狀態碼> <預期 Location>
location() {
  local what=$1 path=$2 want=$3 to=$4 got loc
  got=$(req "$path")
  loc=$(sed -nE 's/^[Ll]ocation: ([^[:space:]]+).*/\1/p' "$tmp/hdr")
  if [[ "$got" == "$want" && "$loc" == "$to" ]]; then
    echo "通過  $what"
  else
    echo "未通過  $what：$path 得到 $got、Location「$loc」（要 $want、「$to」）"
    fail=1
  fi
}

check "前綴底下的健康檢查轉給伺服器，前綴已剝掉" /memory-rush/healthz 200 " path=/healthz "
check "前綴的首頁轉給伺服器的 /" /memory-rush/ 200 " path=/ "
check "WebSocket 路徑剝掉前綴" /memory-rush/v1/ws 200 " path=/v1/ws "
check "API 路徑剝掉前綴" /memory-rush/v1/auth/guest 200 " path=/v1/auth/guest "
check "名稱只是開頭像管理路徑的檔案照常轉給伺服器" /memory-rush/debugger.js 200 " path=/debugger.js "
# 名稱後面接 ; . 空白、NUL 這幾種寫法對不上字面的路徑比對，會落到伺服器（伺服器的公開埠本來就不掛管理路徑，這層是縱深防禦）
for p in /memory-rush/metrics /memory-rush/metrics/x /memory-rush/debug /memory-rush/debug/pprof/ /memory-rush/debug/hash \
  /memory-rush//metrics /memory-rush/Metrics /Memory-Rush/METRICS /memory-rush/metrics\;x /memory-rush/metrics%20 \
  /memory-rush/metrics%00 /memory-rush/metrics. /memory-rush/debug\;x /memory-rush/./metrics /memory-rush/x/../metrics \
  /memory-rush/%6detrics /memory-rush/%2e/metrics /memory-rush/metrics%2fx /metrics /METRICS /debug/pprof/ \
  /memory-rush/internal /memory-rush/internal/gm/v1/adjust /memory-rush/Internal/x /memory-rush/internal\;x /internal /internal/gm/v1/balance; do
  check "管理路徑對公網 404：$p（驗收 E3）" "$p" 404 ""
done
# 管理路徑的其他變形寫法（#114 P-10）：雙重編碼的 ..、斜線與反斜線、反斜線本身。edge 不一定擋（解碼一次之後不像管理路徑），
# 要守的是「轉到上游時，上游看到的路徑不是管理路徑」：上游（和伺服器一樣）只解碼一次，看到的就是下面 path= 那一段。
# not_admin <名稱> <路徑>：edge 沒轉給上游（4xx、內文沒有位子），或上游看到的路徑不是 /metrics、/debug、/internal 開頭
not_admin() {
  local what=$1 path=$2 got seen
  got=$(req "$path")
  seen=$(grep -oE 'path=[^ ]*' "$tmp/body" | head -n 1)
  seen=${seen#path=}
  if [[ "$got" == 4* ]] && ! grep -qE 'slot=|game=' "$tmp/body"; then
    echo "通過  $what：edge 回 $got，沒轉給上游"
  elif [[ "$got" == 200 && -n "$seen" ]] && ! grep -qiE '^/+(metrics|debug|internal)([^a-z0-9_-]|$)' <<<"$seen"; then
    echo "通過  $what：轉給上游時是 $seen，不是管理路徑"
  else
    echo "未通過  $what：$path 得到 $got，上游看到「$seen」；內文：$(head -c 200 "$tmp/body" | tr -d '\000')"
    fail=1
  fi
}
for p in '/memory-rush/%252e%252e/metrics' '/memory-rush/x/%252e%252e/metrics' '/memory-rush/%252e%252e/debug/pprof/' \
  '/memory-rush/%252e%252e%252fmetrics' '/memory-rush/..%252fmetrics' '/memory-rush/%252fmetrics' '/memory-rush/%2e%2e%2fmetrics' \
  '/memory-rush/\metrics' '/memory-rush/\debug/pprof/' '/memory-rush/x/..\metrics' '/memory-rush/%5cmetrics' '/memory-rush/%5Cdebug/hash' \
  '/memory-rush/%255cmetrics' '/memory-rush/%5cinternal/gm/v1/adjust' '/slots/%252e%252e/metrics' '/slots/\metrics' '/baccarat/%5cdebug/pprof/'; do
  not_admin "管理路徑的變形寫法不會以管理路徑轉給上游：$p（#114 P-10）" "$p"
done
location "前綴少了結尾斜線就補上" /memory-rush 308 /memory-rush/
location "補斜線時保留查詢字串" '/memory-rush?room=1&x=2' 308 '/memory-rush/?room=1&x=2'

# 網站根目錄是大廳：整頁寫在站台設定裡（build.sh 從 web-lobby/render.sh 產生），Caddy 原樣送出。
# 和站台設定裡那一段逐字比對：Caddy 會把 {path} 這類字樣換掉，換了就對不上。
lobby_of() { awk '/respond <<LOBBY_HTML$/ { on = 1; next } on && /^[[:space:]]*LOBBY_HTML 200$/ { exit } on { print }' "$1"; }
lobby_of "$tmp/edge.caddy" >"$tmp/lobby-want.html"
[[ -s "$tmp/lobby-want.html" ]] || die "站台設定裡找不到大廳那一段（respond <<LOBBY_HTML … LOBBY_HTML 200）"
check "網站根目錄是大廳" / 200 'data-testid="lobby"'
if cmp -s <(printf '%s' "$(cat "$tmp/body")") <(printf '%s' "$(cat "$tmp/lobby-want.html")"); then
  echo "通過  大廳的內容和站台設定裡的一字不差（沒有被 Caddy 當成佔位換掉）"
else
  echo "未通過  大廳送出的內容和站台設定裡的不同：$(diff <(cat "$tmp/body") "$tmp/lobby-want.html" | head -n 6 | tr '\n' ' ')"
  fail=1
fi
header_has() { # header_has <名稱> <標頭（不分大小寫的正則）>
  if grep -qiE "$2" "$tmp/hdr"; then echo "通過  $1"; else echo "未通過  $1：回應標頭沒有 /$2/"; fail=1; fi
}
header_has "大廳是 UTF-8 的 HTML" '^content-type: text/html; charset=utf-8'
# CSP 照 Caddy 實際送出的標頭逐條拆開看：預設全擋；圖只放行 data:（主視覺與道具小圖由 render.sh 內嵌）；樣式只放行內嵌；
# 沒有放行腳本的指令。其他來源的圖（同源、https:、別的網域、*）不在 img-src 裡，瀏覽器照樣擋下。
csp=$(sed -nE 's/^[Cc]ontent-[Ss]ecurity-[Pp]olicy: (.*)$/\1/p' "$tmp/hdr" | tr -d '\r')
csp_dir() { tr ';' '\n' <<<"$csp" | awk -v d="$1" '$1 == d { $1 = ""; sub(/^ +/, ""); print }'; }
csp_is() { # csp_is <名稱> <指令> <要恰好等於的來源（空字串＝沒有這條指令）>
  local got
  got=$(csp_dir "$2")
  if [[ "$got" == "$3" ]]; then echo "通過  $1"; else echo "未通過  $1：$2 是「$got」（要「$3」；整條 CSP「$csp」）"; fail=1; fi
}
[[ -n "$csp" ]] || { echo "未通過  大廳沒有送出 CSP"; fail=1; }
csp_is "大廳的 CSP 預設全擋（default-src 'none'）" default-src "'none'"
csp_is "大廳的圖只放行內嵌的 data:，其他來源的圖（同源、https:、別的網域）仍被擋" img-src "data:"
csp_is "大廳的樣式只放行內嵌的" style-src "'unsafe-inline'"
for d in script-src script-src-elem script-src-attr connect-src font-src; do
  csp_is "大廳的 CSP 沒有 $d（落到 default-src 'none'）" "$d" ""
done
extra=$(tr ';' '\n' <<<"$csp" | awk 'NF { print $1 }' | grep -vxE 'default-src|img-src|style-src|base-uri|form-action|frame-ancestors')
if [[ -z "$extra" ]]; then echo "通過  大廳的 CSP 沒有其他放行來源的指令"; else echo "未通過  大廳的 CSP 多了指令：$extra"; fail=1; fi
header_has "大廳不快取，換版就看得到" '^cache-control: no-cache'
for g in memory-rush baccarat slots; do
  check "大廳列出 $g，「開始」連到 /$g/（遊戲網址照舊）" / 200 "data-testid=\"lobby-start-$g\" href=\"/$g/\""
done
check "大廳帶查詢字串也是大廳" '/?from=share' 200 'data-testid="lobby"'
check "大廳收 HEAD" / 200 "" -I
check "根目錄用 POST 不是大廳，也不落到遊戲" / 404 "" -X POST
check "根目錄的其他路徑 404（不落到遊戲）" /v1/auth/guest 404 ""
check "根目錄的前端檔名 404" /index.html 404 ""
check "大廳沒有第二個網址" /lobby/ 404 ""

# 後台（營運後台、GM 後台）只列這個環境部署了的（deploy/services.json）：這份站台三款都沒有後台，大廳沒有後台區、網址是一般的 404
check "大廳沒有後台區（沒部署後台）" / 200 "lobby-card-memory-rush"
if grep -qE 'lobby-tools|lobby-tool-|建置中' "$tmp/body"; then echo "未通過  沒部署後台，大廳卻有後台區或「建置中」"; fail=1; else echo "通過  沒部署後台時大廳沒有後台區"; fi
for t in backoffice gm gm-demo; do
  check "沒部署的後台 /$t/ 是一般的 404" "/$t/" 404 ""
  check "沒部署的後台 /$t（少了斜線）也是 404" "/$t" 404 ""
  check "沒部署的後台底下的管理路徑也是 404：/$t/metrics" "/$t/metrics" 404 ""
done
check "只是開頭像後台的路徑照舊 404" /backofficex 404 ""

# 用戶端自己帶的 X-Real-IP 要被覆寫成 Caddy 看到的來源位址（驗收 E4）。WebSocket 與其餘請求是兩段 reverse_proxy，兩段都打。
# 全域沒設 trusted_proxies（這支起的 edge 就是）時，用戶端帶的 X-Forwarded-For 也不影響 {client_ip}。
for p in /memory-rush/v1/ws /memory-rush/v1/auth/guest; do
  req "$p" -H 'X-Real-IP: 203.0.113.9' -H 'X-Forwarded-For: 203.0.113.8, 198.51.100.7' >/dev/null
  real=$(sed -nE 's/.* real_ip=([^[:space:]]*).*/\1/p' "$tmp/body")
  case "$real" in
  '' | *203.0.113.* | *198.51.100.*)
    echo "未通過  $p 的 X-Real-IP 沒被覆寫成 TCP 對端：伺服器看到「$real」"
    fail=1
    ;;
  *) echo "通過  用戶端帶的 X-Real-IP、X-Forwarded-For 都不影響：$p（伺服器看到 $real）" ;;
  esac
done

# Host 原樣轉給伺服器：伺服器的 WebSocket 同源檢查拿 Origin 比 Host，被改成上游名稱就會拒絕瀏覽器的連線。
# WebSocket 與其餘請求是兩段 reverse_proxy，兩段都打。
for p in /memory-rush/v1/ws /memory-rush/v1/auth/guest; do
  req "$p" >/dev/null
  host=$(sed -nE 's/.* host=([^[:space:]]*).*/\1/p' "$tmp/body")
  if [[ "$host" == "$domain" ]]; then
    echo "通過  Host 原樣轉給伺服器：$p（$host）"
  else
    echo "未通過  $p 轉給伺服器的 Host 是「$host」（要 $domain）"
    fail=1
  fi
done

# 換版時排空中的舊位子（b，/readyz 回 503）：帶它 cookie 的 WebSocket 重連仍到它，進行中的局才打得完；
# 其餘請求（新配對、登入、前端）改到就緒的位子 a（驗收 E5）。WebSocket 那段健康看 /healthz、其餘那段看 /readyz 才會這樣。
slot_of() { sed -nE 's/^slot=([ab]) .*/\1/p' "$tmp/body"; }
cookie_of() { sed -nE 's/^[Ss]et-[Cc]ookie: (memory_rush_slot=[^;[:space:]]+).*/\1/p' "$tmp/hdr"; }
bcookie=''
for _ in $(seq 1 40); do # 沒帶 cookie 時在健康的位子裡隨機挑，40 次都沒挑到 b 的機率是 2^-40
  req /memory-rush/v1/ws >/dev/null
  if [[ "$(slot_of)" == b ]]; then bcookie=$(cookie_of); break; fi
done
if [[ -z "$bcookie" ]]; then
  echo "未通過  WebSocket 那段 40 次都沒送到排空中的位子 b（它被當成不健康，換版會斷掉進行中的局）"
  fail=1
else
  # 等主動健康檢查（每 2 秒）把 b 排出其餘那段：帶 b 的 cookie 的請求改到 a，最多等 15 秒
  moved=0
  for _ in $(seq 1 30); do
    req /memory-rush/v1/auth/guest -H "Cookie: $bcookie" >/dev/null
    if [[ "$(slot_of)" == a ]]; then moved=1; break; fi
    sleep 0.5
  done
  if ((moved)); then
    echo "通過  帶排空中位子 cookie 的其餘請求改到就緒的位子 a"
  else
    echo "未通過  帶排空中位子 cookie 的其餘請求 15 秒內都還送到 b（/readyz 回 503 也沒排除）"
    fail=1
  fi
  stay=1
  for p in /memory-rush/v1/ws /memory-rush/v1/ws /memory-rush/v1/ws; do
    req "$p" -H "Cookie: $bcookie" >/dev/null
    [[ "$(slot_of)" == b ]] || stay=0
  done
  if ((stay)); then
    echo "通過  帶排空中位子 cookie 的 WebSocket 重連仍到 b"
  else
    echo "未通過  帶排空中位子 cookie 的 WebSocket 重連跑到 $(slot_of)（進行中的局會斷）"
    fail=1
  fi
fi

# 位子跟著 cookie：第一次回應給 memory_rush_slot，帶著它回來的後續請求（含 WebSocket 路徑）都到同一個位子
req /memory-rush/ >/dev/null
cookie=$(cookie_of)
first=$(slot_of)
if [[ -n "$cookie" && -n "$first" ]]; then
  same=1
  for p in /memory-rush/ /memory-rush/v1/ws /memory-rush/healthz /memory-rush/v1/ws /memory-rush/; do
    req "$p" -H "Cookie: $cookie" >/dev/null
    [[ "$(slot_of)" == "$first" ]] || same=0
  done
  if ((same)); then
    echo "通過  帶著 memory_rush_slot 的請求都到同一個位子（$first）"
  else
    echo "未通過  帶著 $cookie 的請求跑到別的位子"
    fail=1
  fi
else
  echo "未通過  第一次回應沒有 memory_rush_slot cookie 或讀不到位子（Set-Cookie：「$cookie」）"
  fail=1
fi

# 另外兩款：同一個區塊範本產生，所以只驗「每款只到自己的伺服器」與規矩各走一次
for g in baccarat slots; do
  for _ in $(seq 1 30); do [[ "$(req "/$g/readyz")" == 200 ]] && break; sleep 0.5; done # 等主動健康檢查看到它
  check "$g：首頁到自己的伺服器、前綴已剝掉" "/$g/" 200 "game=$g path=/ "
  check "$g：WebSocket 路徑到自己的伺服器" "/$g/v1/ws" 200 "game=$g path=/v1/ws "
  check "$g：API 路徑到自己的伺服器" "/$g/v1/auth/guest" 200 "game=$g path=/v1/auth/guest "
  location "$g：少了結尾斜線就補上、保留查詢字串" "/$g?x=1" 308 "/$g/?x=1"
  for p in "/$g/metrics" "/$g/debug/pprof/" "/$g//metrics" "/$g/METRICS" "/$g/metrics;x" "/$g/x/../metrics" "/$g/internal/gm/v1/adjust"; do
    check "$g：管理路徑對公網 404：$p（驗收 E3）" "$p" 404 ""
  done
  for p in "/$g/v1/ws" "/$g/v1/auth/guest"; do
    req "$p" -H "X-Real-IP: 203.0.113.9" -H "X-Forwarded-For: 203.0.113.8" >/dev/null
    real=$(sed -nE "s/.* real_ip=([^[:space:]]*).*/\1/p" "$tmp/body")
    host=$(sed -nE "s/.* host=([^[:space:]]*).*/\1/p" "$tmp/body")
    if [[ -n "$real" && "$real" != 203.0.113.* && "$host" == "$domain" ]]; then
      echo "通過  $g：X-Real-IP 被覆寫、Host 原樣：$p"
    else
      echo "未通過  $g：$p 的伺服器看到 X-Real-IP「$real」、Host「$host」"
      fail=1
    fi
  done
  req "/$g/" >/dev/null
  if grep -qiE "^set-cookie: ${g}_slot=" "$tmp/hdr" && ! grep -qi "memory_rush_slot=" "$tmp/hdr"; then
    echo "通過  $g：位子的 cookie 是自己的名字"
  else
    echo "未通過  $g：位子的 cookie 不是 ${g}_slot（$(grep -i "^set-cookie" "$tmp/hdr" | tr -d "\r")）"
    fail=1
  fi
done
check "搶記憶體照舊到自己的伺服器" /memory-rush/v1/auth/guest 200 "slot="
check "沒有的遊戲 404" /nope/ 404 ""

# 內容安全政策（#114 P-06）：每款 /<遊戲>/ 底下的每個回應（頁面、前端檔、API、WebSocket）都恰好帶一個，值就是站台設定裡那段寫的
# （網域換好）；大廳照舊只帶自己的那一個。政策本身合不合例外表由 site-check.sh 管，這裡驗 Caddy 真的送出去、沒有漏或重複。
csp_want=$(sed -nE "s/^[[:space:]]*header Content-Security-Policy(-Report-Only)? \"(default-src 'self'[^\"]*)\"$/\2/p" "$tmp/edge.caddy" | sort -u)
if [[ -z "$csp_want" ]] || (($(wc -l <<<"$csp_want") != 1)); then
  echo "未通過  站台設定裡每款的內容安全政策要有、而且各款相同（目前「$csp_want」）"; fail=1
fi
csp_on() { # csp_on <名稱> <路徑>：回應恰好帶一個內容安全政策標頭，值等於站台設定裡寫的
  local got
  req "$2" >/dev/null
  csp_n=$(grep -ciE '^content-security-policy(-report-only)?:' "$tmp/hdr")
  got=$(sed -nE 's/^[Cc]ontent-[Ss]ecurity-[Pp]olicy(-[Rr]eport-[Oo]nly)?: (.*)\r?$/\2/p' "$tmp/hdr" | tr -d '\r')
  if [[ "$csp_n" == 1 && -n "$csp_want" && "$got" == "$csp_want" ]]; then
    echo "通過  $1：帶內容安全政策"
  else
    echo "未通過  $1：$2 的內容安全政策標頭有 $csp_n 個、值「$got」（要恰好一個「$csp_want」）"; fail=1
  fi
}
for g in memory-rush baccarat slots; do
  for p in "/$g/" "/$g/assets/index.js" "/$g/v1/auth/guest" "/$g/v1/ws"; do csp_on "$g 的 $p" "$p"; done
done
[[ "$csp_want" == *"wss://$domain"* ]] || { echo "未通過  內容安全政策的 connect-src 要明寫 wss://$domain（目前「$csp_want」）"; fail=1; }
req / >/dev/null
if [[ $(grep -ciE '^content-security-policy(-report-only)?:' "$tmp/hdr") == 1 ]] && ! grep -qiF "default-src 'self'" "$tmp/hdr"; then
  echo "通過  大廳只帶自己的內容安全政策，沒有疊上遊戲的"
else
  echo "未通過  大廳的內容安全政策標頭不是恰好一個、或疊上了遊戲的：$(grep -iE '^content-security-policy' "$tmp/hdr" | tr -d '\r' | tr '\n' ' ')"; fail=1
fi

# 一款倒了，別款照常（驗收 E5 以外的隔離：請求層互不影響）
"$docker" stop -t 1 "$name-baccarat" >/dev/null || die "停不了假的 baccarat"
for _ in $(seq 1 10); do # 打十輪，涵蓋健康檢查把它標成不可用的前後
  [[ "$(req /memory-rush/readyz)" == 200 && "$(req /slots/readyz)" == 200 ]] || { echo "未通過  百家樂倒了之後別款不正常"; fail=1; break; }
done
code=$(req /baccarat/v1/ws)
if [[ "$code" =~ ^50[234]$ ]]; then echo "通過  百家樂倒了只有它自己回 $code，搶記憶體與老虎機照常"; else echo "未通過  百家樂倒了卻回 $code"; fail=1; fi

# 只收搶記憶體（百家樂、老虎機還沒宣告 server 的現在）：另外兩款的網址是 404，搶記憶體照常
keep=$port
start_edge "$name-edge-solo" "$tmp/edge-solo.caddy"
for p in /baccarat/ /baccarat /slots/ /slots/v1/ws; do check "只收搶記憶體時 $p 是 404" "$p" 404 ""; done
check "只收搶記憶體時搶記憶體照常" /memory-rush/v1/auth/guest 200 "slot="
check "只收搶記憶體時大廳列出它" / 200 'data-testid="lobby-start-memory-rush" href="/memory-rush/"'
if grep -qE 'lobby-card-(baccarat|slots)' "$tmp/body"; then
  echo "未通過  只收搶記憶體時大廳卻列出沒放的遊戲"; fail=1
else
  echo "通過  只收搶記憶體時大廳不列沒放的遊戲"
fi
port=$keep

# 部署了平台服務 GM 後台與營運後台（預備環境，deploy/services.json）：/gm/、/backoffice/ 照遊戲一樣轉送（同一個區塊範本），
# 大廳的那兩格是「開啟」連過去
keep=$port
start_edge "$name-edge-gm" "$tmp/edge-gm.caddy"
for _ in $(seq 1 30); do [[ "$(req /gm/readyz)" == 200 ]] && break; sleep 0.5; done # 等主動健康檢查看到它
check "GM 後台：首頁到自己的伺服器、前綴已剝掉" /gm/ 200 "game=gm path=/ "
check "GM 後台：API 路徑到自己的伺服器" /gm/api/v1/players 200 "game=gm path=/api/v1/players "
csp_on "GM 後台的首頁（和遊戲同一個區塊範本）" /gm/
location "GM 後台：少了結尾斜線就補上" /gm 308 /gm/
for p in /gm/metrics /gm/debug/pprof/ /gm//metrics /gm/METRICS /gm/internal/../metrics /gm/internal/gm/v1/adjust; do
  check "GM 後台：管理路徑對公網 404：$p" "$p" 404 ""
done
req /gm/api/v1/players -H "X-Real-IP: 203.0.113.9" -H "X-Forwarded-For: 203.0.113.8" >/dev/null
real=$(sed -nE "s/.* real_ip=([^[:space:]]*).*/\1/p" "$tmp/body")
if [[ -n "$real" && "$real" != 203.0.113.* ]]; then echo "通過  GM 後台：X-Real-IP 被覆寫"; else echo "未通過  GM 後台的伺服器看到 X-Real-IP「$real」"; fail=1; fi
check "放了 GM 後台時大廳的那一格連到 /gm/" / 200 'data-testid="lobby-open-gm" href="/gm/"'
if grep -qE '建置中' "$tmp/body"; then echo "未通過  部署了後台時大廳還有「建置中」"; fail=1; else echo "通過  部署了後台時大廳沒有「建置中」"; fi
# GM 的示範那一份（服務 gm-demo，驗收 b-gm-demo-service DS8）：/gm-demo/ 到它自己的伺服器，不會被 /gm/ 吃掉；
# 管理路徑一樣對公網 404（前綴清單裡 gm 與 gm-demo 並存）
for _ in $(seq 1 30); do [[ "$(req /gm-demo/readyz)" == 200 ]] && break; sleep 0.5; done
check "GM 示範：首頁到自己的伺服器、前綴已剝掉" /gm-demo/ 200 "game=gm-demo path=/ "
check "GM 示範：API 路徑到自己的伺服器" /gm-demo/v1/info 200 "game=gm-demo path=/v1/info "
check "GM 示範：健康檢查到自己的伺服器（L6 打這個）" /gm-demo/healthz 200 "game=gm-demo path=/healthz "
csp_on "GM 示範的首頁（和遊戲同一個區塊範本）" /gm-demo/
location "GM 示範：少了結尾斜線就補上" /gm-demo 308 /gm-demo/
check "GM 後台照舊到自己的伺服器" /gm/v1/info 200 "game=gm path=/v1/info "
for p in /gm-demo/metrics /gm-demo/debug/pprof/ /gm-demo//metrics /gm-demo/METRICS /gm-demo/internal/x; do
  check "GM 示範：管理路徑對公網 404：$p" "$p" 404 ""
done
req /gm-demo/v1/info -H "X-Real-IP: 203.0.113.9" -H "X-Forwarded-For: 203.0.113.8" >/dev/null
real=$(sed -nE "s/.* real_ip=([^[:space:]]*).*/\1/p" "$tmp/body")
if [[ -n "$real" && "$real" != 203.0.113.* ]]; then echo "通過  GM 示範：X-Real-IP 被覆寫"; else echo "未通過  GM 示範的伺服器看到 X-Real-IP「$real」"; fail=1; fi
check "放了 GM 示範時大廳的那一格連到 /gm-demo/" / 200 'data-testid="lobby-open-gm-demo" href="/gm-demo/"'
for _ in $(seq 1 30); do [[ "$(req /backoffice/readyz)" == 200 ]] && break; sleep 0.5; done
check "營運後台：首頁到自己的伺服器、前綴已剝掉" /backoffice/ 200 "game=backoffice path=/ "
check "營運後台：頁面路徑到自己的伺服器" /backoffice/static/style.css 200 "game=backoffice path=/static/style.css "
check "營運後台：健康檢查到自己的伺服器（L6 打這個）" /backoffice/healthz 200 "game=backoffice path=/healthz "
csp_on "營運後台的首頁（和遊戲同一個區塊範本）" /backoffice/
location "營運後台：少了結尾斜線就補上" /backoffice 308 /backoffice/
for p in /backoffice/metrics /backoffice/debug/pprof/ /backoffice//metrics /backoffice/METRICS /backoffice/internal/x; do
  check "營運後台：管理路徑對公網 404：$p" "$p" 404 ""
done
req /backoffice/ -H "X-Real-IP: 203.0.113.9" -H "X-Forwarded-For: 203.0.113.8" >/dev/null
real=$(sed -nE "s/.* real_ip=([^[:space:]]*).*/\1/p" "$tmp/body")
if [[ -n "$real" && "$real" != 203.0.113.* ]]; then echo "通過  營運後台：X-Real-IP 被覆寫"; else echo "未通過  營運後台的伺服器看到 X-Real-IP「$real」"; fail=1; fi
check "放了營運後台時大廳的那一格連到 /backoffice/" / 200 'data-testid="lobby-open-backoffice" href="/backoffice/"'
check "放了後台時遊戲照常" /memory-rush/v1/auth/guest 200 "slot="
port=$keep

# edge-caddy 平台的全域設定（deploy/README.md「平台的約定」來源 IP 那一條，驗收 E4）：aws-infra 的 install.sh 產生
#   servers { trusted_proxies static <Cloudflare 的網段> ; client_ip_headers CF-Connecting-IP }
# 站台設定一字不改，前面加這段全域設定。Cloudflare 的網段在這裡換成：
#   - 橘色雲：private_ranges（前一跳是容器網路的私有位址，扮演 Cloudflare）。伺服器要收到 CF-Connecting-IP 的值。
#   - 灰色雲：203.0.113.0/24（文件用位址，前一跳不在裡面，等於用戶端直連）。用戶端偽造的 CF-Connecting-IP、X-Forwarded-For、
#     X-Real-IP 都不能到伺服器，伺服器收到的是前一跳本身。
# 另有一條負面對照：如果平台改成信任 X-Forwarded-For、又沒開 trusted_proxies_strict，{client_ip} 會取用戶端偽造的最左值。
# Caddy 哪天改了行為、這裡由綠轉紅，README 的說法就要跟著改。
forged=(-H 'CF-Connecting-IP: 203.0.113.9' -H 'X-Forwarded-For: 203.0.113.11, 198.51.100.7' -H 'X-Real-IP: 203.0.113.10')
edge_global() { # edge_global <模式>：印出那個模式的全域設定
  case $1 in
    orange) printf '%s\n' '{' '	servers {' '		trusted_proxies static private_ranges' '		client_ip_headers CF-Connecting-IP' '	}' '}' ;;
    gray) printf '%s\n' '{' '	servers {' '		trusted_proxies static 203.0.113.0/24' '		client_ip_headers CF-Connecting-IP' '	}' '}' ;;
    loose) printf '%s\n' '{' '	servers {' '		trusted_proxies static private_ranges' '	}' '}' ;;
  esac
}
for mode in orange gray loose; do
  { edge_global "$mode"; cat "$tmp/edge.caddy"; } >"$tmp/edge-$mode.caddy"
  start_edge "$name-edge-$mode" "$tmp/edge-$mode.caddy"
  for p in /memory-rush/v1/ws /memory-rush/v1/auth/guest; do
    if [[ "$mode" == orange ]]; then
      req "$p" -H 'CF-Connecting-IP: 198.51.100.7' -H 'X-Forwarded-For: 203.0.113.11' -H 'X-Real-IP: 203.0.113.10' >/dev/null
    else
      req "$p" "${forged[@]}" >/dev/null
    fi
    real=$(sed -nE 's/.* real_ip=([^[:space:]]*).*/\1/p' "$tmp/body")
    case $mode:$real in
      orange:198.51.100.7) echo "通過  平台設定、橘色雲（前一跳是 Cloudflare）：$p 收到 CF-Connecting-IP 的值" ;;
      gray:*203.0.113.* | gray:*198.51.100.* | gray:) echo "未通過  平台設定、灰色雲：$p 的伺服器看到「$real」，用戶端偽造的標頭傳過去了"; fail=1 ;;
      gray:*) echo "通過  平台設定、灰色雲（用戶端直連）：$p 收到前一跳本身（$real），偽造的 CF-Connecting-IP、X-Forwarded-For、X-Real-IP 都沒傳過去" ;;
      loose:203.0.113.11) echo "通過  負面對照：信任 X-Forwarded-For、沒開 trusted_proxies_strict 時，$p 收到用戶端偽造的最左值" ;;
      *) echo "未通過  trusted_proxies（$mode）：$p 的伺服器看到「$real」（orange 預期 198.51.100.7；loose 預期 203.0.113.11；前一跳不在私有網段時這個對照不成立）"; fail=1 ;;
    esac
  done
done

if ((fail)); then
  echo "站台設定行為測試：有失敗"
  exit 1
fi
echo "站台設定行為測試：全部通過（$image）"
