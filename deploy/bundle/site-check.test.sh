#!/usr/bin/env bash
# 產出端的測試（驗收 b-bundle-whole-tree BW8、BW9）：
#   1. 每一種（環境、服務清單）組合各產生一次部署包（build.sh 產生後跑 site-check.sh，不過就不打包），
#      正式環境的每一種組合都沒有 GM 的設定、營運後台的統計連線只在三款與營運後台的單元（ADR-0006 決策 5）
#   2. 站台設定的每一條規則各改一處，site-check.sh 都要擋下、而且說得出是哪一條
# 用法：deploy/bundle/site-check.test.sh（從任何目錄都可以；只在暫存目錄裡動檔案）。
set -uo pipefail
here=$(cd "$(dirname "$0")" && pwd)
root=$(cd "$here/../.." && pwd)
tmp=$(mktemp -d)
trap 'rm -rf "$tmp"' EXIT
fail=0
tag=sha-0123456
domain_of() { echo "$1.example.com"; }

# 1. 每一種組合：搶記憶體一定在（資料庫是它的），其他遊戲與平台服務各放或不放；平台服務只放 envs 列了這個環境的
games=(baccarat slots)
declare -A built=()
# build_one <輸出目錄> <專案> <服務…>：產生一包，產生不出來就留下 <輸出目錄>.fail
build_one() {
  local out=$1 project=$2
  shift 2
  "$here/build.sh" "$project" "registry.example.com/$project:$tag" "$(domain_of "$project")" "$out" "$@" >"$out.log" 2>&1 || touch "$out.fail"
}
jobs_max=$(getconf _NPROCESSORS_ONLN) || jobs_max=4
mkdir -p "$tmp/b"
keys=()
for env in next prod; do
  project=arcade
  [[ "$env" == next ]] && project=arcade-next
  plats=()
  for p in $("$root/deploy/ci/services.sh" ids); do
    [[ " $("$root/deploy/ci/services.sh" envs "$p") " == *" $env "* ]] && plats+=("$p")
  done
  n=$((${#games[@]} + ${#plats[@]}))
  for ((m = 0; m < (1 << n); m++)); do
    list=()
    for ((i = 0; i < ${#games[@]}; i++)); do ((m >> i & 1)) && list+=("${games[i]}"); done
    # 遊戲照名稱排序（和 services.sh 的清單同一個順序），平台服務在後
    mapfile -t list < <(printf "%s\n" "${list[@]}" memory-rush | LC_ALL=C sort)
    for ((i = 0; i < ${#plats[@]}; i++)); do ((m >> (${#games[@]} + i) & 1)) && list+=("${plats[i]}"); done
    key="$env:${list[*]}"
    keys+=("$key")
    built[$key]="$tmp/b/$env-$m/$project"
    build_one "$tmp/b/$env-$m" "$project" "${list[@]}" &
    while (($(jobs -rp | wc -l) >= jobs_max)); do wait -n; done
  done
done
wait
for key in "${keys[@]}"; do
  out=${built[$key]%/*}
  if [[ -e "$out.fail" || ! -f "$out/bundle.tar.gz" ]]; then
    echo "失敗：${key%%:*} 的「${key#*:}」產生不出部署包："; sed 's/^/  /' "$out.log"; fail=1; unset "built[$key]"; continue
  fi
  # 決策 5：正式環境只有營運後台的統計連線。任何組合的單元都沒有 GM 的憑據、帳號與埠，遊戲不帶環境（MR_STAGE 只在 gm、gm-demo 與營運後台的單元）；
  # 統計連線的行只在遊戲與營運後台的單元（每個單元恰好哪幾行由 check.test.sh 的「正式包的依環境設定」查）
  if [[ "$key" == prod:* ]]; then
    q=${built[$key]}/quadlet
    { grep -rnE 'svc_gm|gm_accounts|MR_GM' "$q"
      grep -rnE 'MR_STAGE=' "$q" | grep -vE '/arcade-x-(gm|gm-demo|backoffice)@\.container:[0-9]+:Environment=MR_STAGE=prod$'
      grep -rnE 'svc_|ops_key|drill_key|_PORT=|MR_EDGE_NET|MR_SLOT|MR_PROJECT' "$q" | grep -vE '/arcade-(memory-rush|x-(baccarat|slots|backoffice))@\.container:'
    } >"$tmp/leak.log"
    if [[ -s "$tmp/leak.log" ]]; then
      echo "失敗：正式環境的「${key#*:}」有不該有的依環境設定："; sed 's/^/  /' "$tmp/leak.log"; fail=1
    fi
  fi
done
echo "通過：每一種組合都產生得出部署包、站台設定合產出端的規則（${#built[@]} 種；正式環境的都沒有 GM 的設定，統計連線只在三款與營運後台）"
((${#built[@]} >= 64)) || { echo "失敗：組合只有 ${#built[@]} 種，少於兩個環境、兩款遊戲與三個平台服務各放或不放的 64 種"; fail=1; }

# 2. 站台設定的規則：拿產生好的站台設定改一處，直接跑 site-check.sh
good="next:memory-rush" multi="next:baccarat memory-rush slots" gm="next:baccarat memory-rush slots gm"
plat="next:baccarat memory-rush slots gm backoffice" prod="prod:baccarat memory-rush slots"
project=arcade-next
domain=$(domain_of "$project")
# 案例：部署包（上面的組合）｜要對站台設定 site.caddy 做的改動（在它的目錄裡執行）｜擋下時輸出要包含的字｜[給 site-check.sh 的服務清單，不給就是那個組合的]
cases=(
  "$good|sed -i.bak '/X-Real-IP/d' site.caddy|X-Real-IP"
  "$good|sed -i.bak '/@internal/d' site.caddy|/metrics"
  "$good|sed -i.bak 's#(memory-rush/+)?##' site.caddy|/memory-rush/metrics"
  "$good|sed -i.bak 's#internal (?i)#internal #' site.caddy|(?i)"
  "$good|sed -i.bak 's#\[^a-z0-9_-]#/#' site.caddy|metrics;x"
  "$good|sed -i.bak 's#(\[^a-z0-9_-]#(.#' site.caddy|debugger.js"
  "$good|sed -i.bak 's#health_uri /healthz#health_uri /readyz#' site.caddy|WebSocket 那段的健康檢查"
  "$good|sed -i.bak 's#health_uri /readyz#health_uri /healthz#' site.caddy|其餘請求那段的健康檢查"
  "$good|awk '/header_up X-Real-IP/ && !d { d = 1; next } 1' site.caddy >x.tmp && mv x.tmp site.caddy|WebSocket 那段沒帶"
  "$good|awk '/^\thandle @lobby \{/ { print \"\thandle /extra {\"; print \"\t\treverse_proxy $project-memory-rush-a:8080\"; print \"\t}\" } 1' site.caddy >x.tmp && mv x.tmp site.caddy|reverse_proxy（other）沒帶"
  "$good|sed -i.bak 's#header_up X-Real-IP {client_ip}#header_up X-Real-IP {http.request.header.X-Forwarded-For}#' site.caddy|恰好一行 header_up X-Real-IP {client_ip}"
  "$good|sed -i.bak 's#header_up X-Real-IP#header_up +X-Real-IP#' site.caddy|+x-real-ip"
  "$good|awk '/header_up X-Real-IP/ { print; print \"\t\t\t\theader_up -X-*\"; next } 1' site.caddy >x.tmp && mv x.tmp site.caddy|x-real-ip={client_ip},-x-*="
  "$good|awk '/header_up X-Real-IP/ { print; print \"\t\t\t\theader_up -*\"; next } 1' site.caddy >x.tmp && mv x.tmp site.caddy|x-real-ip={client_ip},-*="
  "$good|awk '/header_up X-Real-IP/ { print; print \"\t\t\t\theader_up -*-Ip\"; next } 1' site.caddy >x.tmp && mv x.tmp site.caddy|x-real-ip={client_ip},-*-ip="
  "$good|awk '/header_up X-Real-IP/ { print; print \"\t\t\t\theader_up -x-real-*\"; next } 1' site.caddy >x.tmp && mv x.tmp site.caddy|x-real-ip={client_ip},-x-real-*="
  "$good|sed -i.bak '/redir \/memory-rush /d' site.caddy|308"
  "$good|sed -i.bak 's#/memory-rush/{?query} 308#/memory-rush/ 308#' site.caddy|查詢字串"
  "$good|sed -i.bak 's#handle_path /memory-rush/\*#handle /memory-rush/*#' site.caddy|handle_path"
  "$good|awk '/^\thandle @lobby \{/ { print; print \"\t\tredir * /memory-rush/ 302\"; next } 1' site.caddy >x.tmp && mv x.tmp site.caddy|不再轉址"
  "$good|sed -i.bak 's/method GET HEAD/method GET HEAD POST/' site.caddy|@lobby 要恰好是"
  "$good|sed -i.bak 's#^\([[:space:]]*\)path /\$#\1path /*#' site.caddy|@lobby 要恰好是"
  "$good|sed -i.bak 's/handle @lobby {/handle @lobbyx {/' site.caddy|handle @lobby"
  "$good|sed -i.bak '/Content-Security-Policy/d' site.caddy|CSP"
  "$good|sed -i.bak \"s#default-src 'none';#default-src 'self';#\" site.caddy|CSP"
  "$good|sed -i.bak \"s#img-src data:;#img-src data: https:;#\" site.caddy|CSP"
  "$good|sed -i.bak \"s#img-src data:;#img-src 'self' data:;#\" site.caddy|CSP"
  "$good|sed -i.bak \"s#img-src data:;#img-src data:; script-src 'unsafe-inline';#\" site.caddy|CSP"
  "$good|sed -i.bak 's#<title>Realtime Arcade#<title>url(https://x.test/a.png)#' site.caddy|內嵌圖以外"
  "$good|sed -i.bak '/header Content-Type/d' site.caddy|Content-Type"
  "$good|sed -i.bak 's/^LOBBY_HTML 200\$/    LOBBY_HTML 200/' site.caddy|行首"
  "$good|sed -i.bak '/^LOBBY_HTML 200\$/d' site.caddy|-unterminated-"
  "$good|awk '/^\thandle @lobby \{/ { print \"\thandle /x {\"; print \"\t\trespond <<OTHER\"; print \"hi\"; print \"OTHER 200\"; print \"\t}\" } 1' site.caddy >x.tmp && mv x.tmp site.caddy|只能有一段 heredoc"
  "$good|sed -i.bak 's/data-testid=\"lobby\"/data-testid=\"lobbyx\"/' site.caddy|data-testid"
  "$good|sed -i.bak 's/純積分，無儲值、無兌換/純積分/g' site.caddy|B13"
  "$good|sed -i.bak 's#<title>Realtime Arcade#<title>{path}#' site.caddy|佔位"
  "$good|sed -i.bak 's#<title>Realtime Arcade#<title>{file./etc/hostname}#' site.caddy|佔位"
  "$good|sed -i.bak 's#<title>Realtime Arcade#<title>{>X-Real-IP}#' site.caddy|佔位"
  "$good|sed -i.bak '/lobby-start-memory-rush/d' site.caddy|沒有連到 /memory-rush/"
  "$good|sed -i.bak 's#href=\"/memory-rush/\"#href=\"/slots/\"#' site.caddy|只能連到"
  "$good|sed -i.bak 's#lb_try_duration 5s#header_up Host {upstream_hostport}#' site.caddy|Host"
  "$good|sed -i.bak 's/memory-rush-a:8080/memory-rash-a:8080/' site.caddy|上游"
  "$multi|awk '/handle_path \/slots/ { s = 1 } s && /X-Real-IP/ { next } 1' site.caddy >x.tmp && mv x.tmp site.caddy|/slots/* 底下"
  "$multi|sed -i.bak 's#handle_path /slots/#handle /slots/#' site.caddy|handle_path /slots/"
  "$multi|sed -i.bak '/redir \/baccarat /d' site.caddy|/baccarat 要用 308"
  "$multi|sed -i.bak 's#slots/+#nope/+#' site.caddy|/slots/metrics"
  "$multi|sed -i.bak '/lobby-start-[a-z0-9-]*\" href=\"\\/slots\\//d' site.caddy|沒有連到 /slots/"
  "$multi|true|上游|baccarat memory-rush"
  "$multi|sed -i.bak 's#cookie slots_slot#cookie memory_rush_slot#' site.caddy|slots_slot"
  "$multi|awk '/handle_path \/slots\// { s = 1 } s && /Content-Security-Policy/ { s = 0; next } 1' site.caddy >x.tmp && mv x.tmp site.caddy|/slots/ 底下要帶內容安全政策"
  "$multi|awk '/handle_path \/slots\// { s = 1 } s && /Content-Security-Policy/ { c = \$0; next } s && /^\t\thandle \{/ { print; print \"\t\" c; s = 0; next } 1' site.caddy >x.tmp && mv x.tmp site.caddy|要直接放在 handle_path /slots/"
  "$multi|awk '/handle_path \/memory-rush\// { s = 1 } s && /Content-Security-Policy/ { print; s = 0 } 1' site.caddy >x.tmp && mv x.tmp site.caddy|/memory-rush/ 底下的內容安全政策要恰好一行"
  "$multi|sed -i.bak -E 's#header (Content-Security-Policy(-Report-Only)?) (.default-src .self.)#header >\1 \3#' site.caddy|要寫成 header Content-Security-Policy"
  "$multi|sed -i.bak \"s#default-src 'self';#default-src 'self'; script-src 'self' 'unsafe-eval';#\" site.caddy|例外表沒有的指令 script-src"
  "$multi|sed -i.bak \"s#img-src 'self' data:;#img-src 'self' data:; font-src https://fonts.gstatic.com;#\" site.caddy|例外表沒有的指令 font-src"
  "$multi|sed -i.bak \"s#img-src 'self' data:;#img-src 'self' data: https:;#\" site.caddy|img-src 不能放行 https:"
  "$multi|sed -i.bak \"s#default-src 'self';#default-src *;#\" site.caddy|default-src 不能放行 *"
  "$multi|sed -i.bak \"s#; frame-ancestors 'none'##\" site.caddy|少了 frame-ancestors"
  "$multi|sed -i.bak \"s#wss://$domain#wss://evil.example.com#\" site.caddy|connect-src 不能放行 wss://evil.example.com"
  "$multi|sed -i.bak \"s#object-src 'none';#object-src 'none'; object-src 'self';#\" site.caddy|object-src 重複"
  "$multi|awk '/handle_path \/slots\// { s = 1 } s && /^\t\thandle \{/ { print; print \"\t\t\theader {\"; print \"\t\t\t\t-Content-Security-Policy\"; print \"\t\t\t}\"; s = 0; next } 1' site.caddy >x.tmp && mv x.tmp site.caddy|/slots/ 底下的內容安全政策要恰好一行"
  "$multi|awk '/handle_path \/memory-rush\// { s = 1 } s && /Content-Security-Policy/ { print; print \"\t\theader /v1/* -Content-Security-Policy\"; s = 0; next } 1' site.caddy >x.tmp && mv x.tmp site.caddy|/memory-rush/ 底下的內容安全政策要恰好一行"
  "$multi|awk '/handle_path \/baccarat\// { s = 1 } s && /header_up X-Real-IP/ { print; print \"\t\t\t\theader_down -Content-Security-Policy\"; s = 0; next } 1' site.caddy >x.tmp && mv x.tmp site.caddy|/baccarat/ 底下的內容安全政策要恰好一行"
  "$multi|awk '/handle_path \/slots\// { s = 1 } s && /^\t\thandle \{/ { print; print \"\t\t\theader -Content-*\"; s = 0; next } 1' site.caddy >x.tmp && mv x.tmp site.caddy|多出「header -Content-"
  "$multi|awk '/handle_path \/memory-rush\// { s = 1 } s && /^\t\thandle \{/ { print; print \"\t\t\theader {http.request.uri.query.h} x\"; s = 0; next } 1' site.caddy >x.tmp && mv x.tmp site.caddy|多出「header {http.request.uri.query.h}"
  "$multi|awk '/^\tencode zstd gzip\$/ { print; print \"\theader -Content-Security-Policy\"; next } 1' site.caddy >x.tmp && mv x.tmp site.caddy|只能寫在每款 handle_path 的第一層"
  "$multi|awk '/^\tencode zstd gzip\$/ { print; print \"\thandle_path /zz/* {\"; print \"\t\theader -Content-Security-Policy\"; print \"\t}\"; next } 1' site.caddy >x.tmp && mv x.tmp site.caddy|只能寫在每款 handle_path 的第一層"
  "$multi|awk '/header Cache-Control/ { print; print \"\t\theader >Content-Security-Policy \\\"default-src *\\\"\"; next } 1' site.caddy >x.tmp && mv x.tmp site.caddy|handle @lobby 的內容安全政策要恰好一行"
  "$multi|awk '/handle_path \/slots\// { s = 1 } s && /^\t\thandle \{/ { print; print \"\t\t\timport /etc/caddy/extra.caddy\"; s = 0; next } 1' site.caddy >x.tmp && mv x.tmp site.caddy|不用 import"
  "$gm|sed -i.bak '/lobby-open-gm/d' site.caddy|沒有連到 /gm/"
  "$gm|sed -i.bak 's/data-testid=\"lobby-tool-gm\"/data-testid=\"lobby-tool-backoffice\"/' site.caddy|沒部署的後台 backoffice"
  "$gm|sed -i.bak 's#data-testid=\"lobby-open-gm\" href=\"/gm/\"#data-testid=\"lobby-open-gm\" href=\"/backoffice/\"#' site.caddy|/backoffice/"
  "$gm|sed -i.bak 's/internal)(/xinternalx)(/' site.caddy|/gm/internal"
  "$gm|awk '/handle_path \/gm\// { s = 1 } s && /Content-Security-Policy/ { s = 0; next } 1' site.caddy >x.tmp && mv x.tmp site.caddy|/gm/ 底下要帶內容安全政策"
  "$plat|awk '/handle_path \/backoffice\// { s = 1 } s && /X-Real-IP/ { next } 1' site.caddy >x.tmp && mv x.tmp site.caddy|/backoffice/* 底下"
  "$prod|sed -i.bak \"s/header Content-Security-Policy \\\"default-src 'self'/header Content-Security-Policy-Report-Only \\\"default-src 'self'/\" site.caddy|要用強制的 header Content-Security-Policy"
)

n=0
for c in "${cases[@]}"; do
  IFS='|' read -r key mutate want list <<<"$c"
  n=$((n + 1))
  name="${key%%:*} 的「${key#*:}」第 $n 案：$mutate"
  dir=${built[$key]-}
  [[ -n "$dir" ]] || { echo "失敗：沒有產生「$key」，無從改"; fail=1; continue; }
  p=${dir##*/}
  read -r -a svcs <<<"${list:-${key#*:}}"
  rm -rf "$tmp/case" && mkdir "$tmp/case" && cp "$dir/site.caddy" "$tmp/case/"
  (cd "$tmp/case" && eval "$mutate") || { echo "失敗：$name：改動本身沒成功"; fail=1; continue; }
  if cmp -s "$dir/site.caddy" "$tmp/case/site.caddy" && [[ -z "$list" ]]; then
    echo "失敗：$name：改動沒改到任何東西"; fail=1; continue
  fi
  if "$here/site-check.sh" "$tmp/case/site.caddy" "$p" "${svcs[@]}" >"$tmp/case.log" 2>&1; then
    echo "失敗：$name：沒被擋下"; fail=1
  elif ! grep -qF -- "$want" "$tmp/case.log"; then
    echo "失敗：$name：被擋下了，但訊息沒提到「$want」："; sed 's/^/  /' "$tmp/case.log"; fail=1
  else
    echo "通過：擋下「$want」（$key）"
  fi
done

# 預備環境可以把內容安全政策改回只回報、試新的政策（#114 P-06；正式環境不行，見上面最後一案），照樣通過；
# 每個服務那段都要真的換到（大廳那行一直是強制，不算）
dir=${built[$gm]}
rm -rf "$tmp/case" && mkdir "$tmp/case" && cp "$dir/site.caddy" "$tmp/case/"
sed -i.bak "s/header Content-Security-Policy \"default-src 'self'/header Content-Security-Policy-Report-Only \"default-src 'self'/" "$tmp/case/site.caddy"
report_only=$(grep -cF "header Content-Security-Policy-Report-Only \"default-src 'self';" "$tmp/case/site.caddy")
read -r -a svcs <<<"${gm#*:}"
if [[ "$report_only" != 4 ]]; then
  echo "失敗：改回只回報後，四個服務（三款與 GM 後台）那段應該各有一行只回報的內容安全政策，現在 $report_only 行"; fail=1
elif "$here/site-check.sh" "$tmp/case/site.caddy" "$project" "${svcs[@]}" >"$tmp/case.log" 2>&1; then
  echo "通過：預備環境的內容安全政策改回只回報照樣通過"
else
  echo "失敗：預備環境的內容安全政策改回只回報被擋下："; sed 's/^/  /' "$tmp/case.log"; fail=1
fi

# 萬用字元刪標頭只在涵蓋得到 X-Real-IP 時才算動到它（#114 P-17）：刪掉 X-Forwarded-* 這類別的標頭照樣通過
dir=${built[$good]}
rm -rf "$tmp/case" && mkdir "$tmp/case" && cp "$dir/site.caddy" "$tmp/case/"
awk '/header_up X-Real-IP/ { print; print "\t\t\t\theader_up -X-Forwarded-*"; next } 1' "$dir/site.caddy" >"$tmp/case/site.caddy"
read -r -a svcs <<<"${good#*:}"
if ! grep -qF 'header_up -X-Forwarded-*' "$tmp/case/site.caddy"; then
  echo "失敗：沒加進 header_up -X-Forwarded-*"; fail=1
elif "$here/site-check.sh" "$tmp/case/site.caddy" "${dir##*/}" "${svcs[@]}" >"$tmp/case.log" 2>&1; then
  echo "通過：萬用字元刪掉的標頭涵蓋不到 X-Real-IP（header_up -X-Forwarded-*）照樣通過"
else
  echo "失敗：header_up -X-Forwarded-* 涵蓋不到 X-Real-IP，卻被擋下："; sed 's/^/  /' "$tmp/case.log"; fail=1
fi

((fail)) && { echo "site-check.test.sh：有失敗"; exit 1; }
echo "site-check.test.sh：全部通過（${#built[@]} 種組合、${#cases[@]} 個改動案例）"
