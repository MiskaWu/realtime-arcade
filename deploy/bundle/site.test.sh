#!/usr/bin/env bash
# 站台設定的行為測試：用 image.yml 釘版的 Caddy 映像，實際載入 build.sh 產生的站台設定；上游換成兩個假的位子
# （回報自己是哪個位子、收到的路徑、Host 與 X-Real-IP；位子 b 模擬換版時排空中的舊位子，/readyz 回 503），從主機逐條打路徑比對回應。
# 驗的是：遊戲在 /memory-rush/ 底下、前綴剝掉才轉給伺服器；根目錄轉址、/memory-rush 補斜線並保留查詢字串、其餘 404；
# 前綴底下與根目錄的 /metrics、/debug 都擋，大小寫、多的斜線、名稱後面接 ; . 空白 NUL 也擋（驗收 E3）；
# 兩段 reverse_proxy 都覆寫用戶端帶的 X-Real-IP（驗收 E4）、Host 原樣轉給伺服器（WebSocket 同源檢查靠它）；
# 排空中的位子仍收帶它 cookie 的 WebSocket 重連、其餘請求改到另一個位子（驗收 E5）；位子跟著 cookie 走。
# check.sh 只看字面，這些行為它看不出來，所以另有這支。
# 用法：deploy/bundle/site.test.sh；DOCKER 預設 docker（本機用 podman：DOCKER=podman）。CADDY_IMAGE 沒給就讀 image.yml 的 env。
# 需要 docker（或 podman）與 curl；會起五個容器與一個網路，結束時收掉。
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
  "$docker" rm -f "$name-edge" "$name-edge-loose" "$name-edge-strict" "$name-a" "$name-b" >/dev/null 2>&1
  "$docker" network rm "$name" >/dev/null 2>&1
  rm -rf "$tmp"
}
trap cleanup EXIT
die() { echo "site.test.sh：$*"; exit 1; }

"$here/build.sh" "$project" localhost/realtime-arcade:site-test "$domain" "$tmp/b" >"$tmp/build.log" 2>&1 ||
  { cat "$tmp/build.log"; die "範本產生不出部署包"; }
# 只改站台位址：改成只聽 http 的 8080（測試不簽憑證），網域照舊，所以 Host 比對不變；其餘一字不改。
sed "s#^$domain {#http://$domain:8080 {#" "$tmp/b/$project/$project-site.caddy" >"$tmp/edge.caddy"
grep -q "^http://$domain:8080 {" "$tmp/edge.caddy" || die "站台設定裡找不到「$domain {」這一行"

# 假的位子：每個請求都回報位子、路徑、X-Real-IP、Host。b 是排空中的舊位子：/readyz 回 503（伺服器排空時就是這樣），/healthz 照常 200。
for slot in a b; do
  {
    printf '%s\n' '{' '	admin off' '}' ':8080 {'
    [[ "$slot" == a ]] || printf '\t%s\n' 'respond /readyz "draining" 503'
    printf '\t%s\n' "respond \"slot=$slot path={http.request.uri.path} real_ip={http.request.header.X-Real-IP} host={http.request.hostport}\" 200"
    printf '%s\n' '}'
  } >"$tmp/up-$slot.caddy"
done

"$docker" network create "$name" >/dev/null || die "建不了網路"
for slot in a b; do
  "$docker" run -d --name "$name-$slot" --network "$name" --network-alias "$project-memory-rush-$slot" \
    -v "$tmp/up-$slot.caddy:/etc/caddy/Caddyfile:ro" "$image" >/dev/null || die "起不了假的位子 $slot"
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
  [[ "$want" != 404 ]] || ! grep -q 'slot=' "$tmp/body" || ok=0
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
  /memory-rush/%6detrics /memory-rush/%2e/metrics /memory-rush/metrics%2fx /metrics /METRICS /debug/pprof/; do
  check "管理路徑對公網 404：$p（驗收 E3）" "$p" 404 ""
done
location "網站根目錄轉址到搶記憶體" / 302 /memory-rush/
location "前綴少了結尾斜線就補上" /memory-rush 308 /memory-rush/
location "補斜線時保留查詢字串" '/memory-rush?room=1&x=2' 308 '/memory-rush/?room=1&x=2'
check "根目錄的其他路徑 404（留給大廳，不落到遊戲）" /v1/auth/guest 404 ""
check "根目錄的前端檔名 404" /index.html 404 ""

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

# edge-caddy 全域 trusted_proxies 的前提（deploy/README.md「待對照平台說明的假設」第 5 點，驗收 E4）。
# 站台設定一字不改，只在前面加全域設定，信任前一跳。前一跳在這裡是容器網路的私有位址（podman 轉埠時是容器自己的位址，
# 每個容器不同，所以寫成 private_ranges）。用戶端送「X-Forwarded-For: 203.0.113.9, 198.51.100.7」，兩個都是公網文件用位址、不在信任範圍：
# 前者是用戶端自己偽造的，後者模擬前端代理附加的真實位址。
# 不開 trusted_proxies_strict 時 {client_ip} 取最左的偽造值；開了才從右往左跳過信任的位址，取到真實位址。
# 前一條是負面對照：Caddy 哪天改了行為、這裡由綠轉紅，README 的前提就要跟著改。
for mode in loose strict; do
  {
    printf '%s\n' '{' '	servers {' '		trusted_proxies static private_ranges'
    [[ "$mode" == loose ]] || printf '%s\n' '		trusted_proxies_strict'
    printf '%s\n' '	}' '}'
    cat "$tmp/edge.caddy"
  } >"$tmp/edge-$mode.caddy"
  start_edge "$name-edge-$mode" "$tmp/edge-$mode.caddy"
  for p in /memory-rush/v1/ws /memory-rush/v1/auth/guest; do
    req "$p" -H 'X-Forwarded-For: 203.0.113.9, 198.51.100.7' -H 'X-Real-IP: 203.0.113.10' >/dev/null
    real=$(sed -nE 's/.* real_ip=([^[:space:]]*).*/\1/p' "$tmp/body")
    if [[ "$mode" == loose && "$real" == 203.0.113.9 ]]; then
      echo "通過  負面對照：信任前一跳、沒開 trusted_proxies_strict 時，$p 收到用戶端偽造的 X-Forwarded-For 最左值"
    elif [[ "$mode" == strict && "$real" == 198.51.100.7 ]]; then
      echo "通過  信任前一跳並開 trusted_proxies_strict 時，$p 收到前端代理附加的真實位址"
    else
      echo "未通過  trusted_proxies（$mode）：$p 的伺服器看到「$real」（loose 預期 203.0.113.9、strict 預期 198.51.100.7；前一跳不在私有網段時這個對照不成立）"
      fail=1
    fi
  done
done

if ((fail)); then
  echo "站台設定行為測試：有失敗"
  exit 1
fi
echo "站台設定行為測試：全部通過（$image）"
