#!/usr/bin/env bash
# deploy/bundle/check.sh 的回歸測試：照範本產生的部署包要通過；每種違反平台約定的改動都要被擋下，而且說得出是哪一條。
# 用法：deploy/bundle/check.test.sh（從任何目錄都可以；只在暫存目錄裡動檔案）。
set -uo pipefail
here=$(cd "$(dirname "$0")" && pwd)
tmp=$(mktemp -d)
trap 'rm -rf "$tmp"' EXIT

project=arcade-next
image=registry.example.com/arcade-next:0123456789abcdef0123456789abcdef01234567
domain=arcade-next.example.com
fail=0

# 打包時替每個檔加上延伸屬性（macOS 上從 Finder 或別的程式碰過的檔都會有），macOS 的 tar 沒設 COPYFILE_DISABLE=1 時
# 就會把它們存成 ._<檔名>；沒有 xattr 指令的系統（Linux）原樣交給真的 tar。
real_tar=$(command -v tar)
mkdir -p "$tmp/bin"
cat >"$tmp/bin/tar" <<EOF
#!/usr/bin/env bash
if [[ " \$* " == *" -czf "* ]] && command -v xattr >/dev/null; then
  prev=
  for a in "\$@"; do [[ "\$prev" == -C ]] && find "\$a" -type f -exec xattr -w com.example.check-test 1 {} +; prev=\$a; done
fi
exec "$real_tar" "\$@"
EOF
chmod +x "$tmp/bin/tar"

if ! PATH="$tmp/bin:$PATH" "$here/build.sh" "$project" "$image" "$domain" "$tmp/good" memory-rush >"$tmp/build.log" 2>&1; then
  echo "失敗：範本產生不出部署包"; cat "$tmp/build.log"; exit 1
fi
# 三款都有伺服器時的部署包：百家樂、老虎機還沒宣告 server，這裡先用名字產生，兩條遊戲線一宣告就是這個樣子
if ! PATH="$tmp/bin:$PATH" "$here/build.sh" "$project" "$image" "$domain" "$tmp/multi" baccarat memory-rush slots >"$tmp/build.log" 2>&1; then
  echo "失敗：三款的部署包產生不出來"; cat "$tmp/build.log"; exit 1
fi
[[ -f "$tmp/good/bundle.tar.gz" ]] || { echo "失敗：沒有 bundle.tar.gz"; exit 1; }
if tar -tzf "$tmp/good/bundle.tar.gz" | grep -q '__PROJECT__'; then echo "失敗：壓縮檔裡還有沒換掉的 __PROJECT__"; fail=1; fi
if grep -rqE '__[A-Z_]+__' "$tmp/good/$project" "$tmp/multi/$project"; then echo "失敗：產生的檔案還有沒換掉的佔位"; fail=1; fi

# 壓縮檔的版面要合平台的 tenant-deploy（aws-infra 的 infra/host/platform/tenant-deploy、docs/host-platform.md「專案的約定」）：
# 根目錄只有 quadlet/、site.caddy、backup.sh（hourly.sh 選配，這裡沒有）；單元檔都在 quadlet/、以專案名稱開頭；沒有符號連結。
# layout <部署包> <除了資料庫、遷移、網路以外的單元檔…>
layout() {
  local x="$tmp/layout" got want b="$tmp/$1"
  shift
  rm -rf "$x"; mkdir -p "$x"
  tar -xzf "$b/bundle.tar.gz" -C "$x" || { echo "失敗：部署包解不開"; fail=1; return; }
  got=$(cd "$x" && find . -mindepth 1 -maxdepth 1 | sed 's#^\./##' | sort | tr '\n' ' ')
  want="backup.sh quadlet site.caddy "
  [[ "$got" == "$want" ]] || { echo "失敗：部署包根目錄要是「$want」，現在是「$got」"; fail=1; }
  got=$(cd "$x" && find quadlet -mindepth 1 2>/dev/null | sed 's#^quadlet/##' | sort | tr '\n' ' ')
  want=$(printf "%s\n" "$project-db.container" "$project-db.volume" "$project-migrate.container" "$project.network" "$@" | sort | tr "\n" " ")
  [[ "$got" == "$want" ]] || { echo "失敗：quadlet/ 要是「$want」，現在是「$got」"; fail=1; }
  [[ -x "$x/backup.sh" ]] || { echo "失敗：backup.sh 要可執行（平台以 root 直接執行它）"; fail=1; }
  [[ -z "$(find "$x" -type l)" ]] || { echo "失敗：部署包裡不能有符號連結"; fail=1; }
  # macOS 的 tar 列出內容時會把 ._ 項目藏起來（併回成延伸屬性），平台主機的 GNU tar 卻會把它解成檔案、整包拒收：直接掃壓縮檔裡的名稱。
  if gzip -dc "$b/bundle.tar.gz" | LC_ALL=C grep -aqE '(^|/)\._'; then
    echo "失敗：部署包夾帶 ._ 檔（macOS 打包要設 COPYFILE_DISABLE=1）"; fail=1
  fi
  ((fail)) || echo "通過：部署包的版面合平台的 tenant-deploy（quadlet/、site.caddy、backup.sh，沒有 ._ 檔；$# 款遊戲）"
}
layout good "$project-memory-rush@.container"
layout multi "$project-memory-rush@.container" "$project-x-baccarat@.container" "$project-x-slots@.container"

for b in good multi; do
  if "$here/check.sh" "$tmp/$b/$project" "$project" >"$tmp/good.log" 2>&1; then
    echo "通過：範本產生的部署包（$b）"
  else
    echo "失敗：範本產生的部署包（$b）沒通過"; cat "$tmp/good.log"; fail=1
  fi
done

# 沒收的遊戲不能在部署包裡留下任何東西；多收兩款也不能動到搶記憶體、資料庫、遷移的單元檔（動到會多重啟一次）
if grep -rqiE "baccarat|slots/" "$tmp/good/$project"; then echo "失敗：只收搶記憶體的部署包出現了別款"; fail=1; else echo "通過：只收搶記憶體時沒有別款的東西"; fi
for f in "$tmp/good/$project"/quadlet/*; do
  cmp -s "$f" "$tmp/multi/$project/quadlet/${f##*/}" || { echo "失敗：多收兩款之後 ${f##*/} 不一樣了"; fail=1; }
done

# 遊戲清單由呼叫端給（deploy/ci/games.sh）；寫錯就不產生
bad_games() { # bad_games <名稱> <訊息要含> <遊戲…>
  local name=$1 want=$2
  shift 2
  if "$here/build.sh" "$project" "$image" "$domain" "$tmp/bad" "$@" >"$tmp/bad.log" 2>&1; then
    echo "失敗：「$name」沒被擋下"; fail=1
  elif ! grep -q -- "$want" "$tmp/bad.log" || [[ -e "$tmp/bad" ]]; then
    echo "失敗：「$name」的訊息要含「$want」、而且不留下輸出目錄："; sed "s/^/  /" "$tmp/bad.log"; fail=1
  else
    echo "通過：擋下「$name」"
  fi
}
bad_games "沒給遊戲" "用法"
bad_games "沒有搶記憶體（資料庫是它的）" "memory-rush" baccarat slots
bad_games "遊戲名稱不合法" "遊戲名稱" memory-rush "../x"
bad_games "同一款給兩次" "兩次" memory-rush slots slots

# 案例：名稱｜要對產生出的目錄做的改動（在該目錄裡執行）｜擋下時輸出要包含的字
cases=(
  "少了記憶體上限|sed -i.bak '/^MemoryMax=/d' quadlet/$project-db.container|MemoryMax"
  "少了 CPU 上限|sed -i.bak '/^CPUQuota=/d' quadlet/$project-memory-rush@.container|CPUQuota"
  "對外發布埠|printf 'PublishPort=8080:8080\n' >>quadlet/$project-db.container|PublishPort"
  "映像用 latest|sed -i.bak 's#^Image=.*#Image=docker.io/library/postgres:latest#' quadlet/$project-db.container|latest"
  "映像沒有標籤|sed -i.bak 's#^Image=.*#Image=docker.io/library/postgres#' quadlet/$project-db.container|標籤"
  "quadlet/ 裡的檔名不是專案名稱開頭|mv quadlet/$project-db.volume quadlet/other-db.volume|開頭"
  "對外服務不是範本單元|mv quadlet/$project-memory-rush@.container quadlet/$project-memory-rush.container|範本"
  "對外服務沒有健康檢查|sed -i.bak '/^HealthCmd=/d' quadlet/$project-memory-rush@.container|HealthCmd"
  "對外服務沒有 Notify=healthy|sed -i.bak '/^Notify=/d' quadlet/$project-memory-rush@.container|Notify=healthy"
  "對外服務沒有網路別名|sed -i.bak '/^NetworkAlias=/d' quadlet/$project-memory-rush@.container|NetworkAlias"
  "停止等待不比關機總期限長|sed -i.bak 's/^StopTimeout=.*/StopTimeout=60/' quadlet/$project-memory-rush@.container|StopTimeout"
  "systemd 的停止期限比容器的短|sed -i.bak 's/^TimeoutStopSec=.*/TimeoutStopSec=100/' quadlet/$project-memory-rush@.container|TimeoutStopSec"
  "資料庫掛上對外網路|printf '[Container]\nNetwork=edge.network\n' >>quadlet/$project-db.container|edge.network"
  "信任的代理寫成名稱|sed -i.bak 's/^Environment=MR_TRUSTED_PROXIES=.*/Environment=MR_TRUSTED_PROXIES=edge-caddy/' quadlet/$project-memory-rush@.container|MR_TRUSTED_PROXIES"
  "沒設信任的代理|sed -i.bak '/^Environment=MR_TRUSTED_PROXIES=/d' quadlet/$project-memory-rush@.container|MR_TRUSTED_PROXIES"
  "開了測試模式|printf '[Container]\nEnvironment=MR_TEST_MODE=1\n' >>quadlet/$project-memory-rush@.container|MR_TEST_MODE"
  "本專案映像用 shell 形式的健康檢查|sed -i.bak 's#^HealthCmd=.*#HealthCmd=/app/bin/healthcheck#' quadlet/$project-memory-rush@.container|CMD /app/"
  "健康檢查寫成一個元素的 JSON 陣列（podman 當成 shell 形式）|sed -i.bak 's#^HealthCmd=.*#HealthCmd=[\"/app/bin/healthcheck\"]#' quadlet/$project-memory-rush@.container|CMD /app/"
  "健康檢查寫成 CMD 開頭的 JSON 陣列（podman 整串當成一個指令）|sed -i.bak 's#^HealthCmd=.*#HealthCmd=[\"CMD\",\"/app/bin/healthcheck\"]#' quadlet/$project-memory-rush@.container|CMD /app/"
  "站台設定沒帶 X-Real-IP|sed -i.bak '/X-Real-IP/d' site.caddy|X-Real-IP"
  "站台設定沒擋管理路徑|sed -i.bak '/@internal/d' site.caddy|/metrics"
  "前綴底下沒擋管理路徑|sed -i.bak 's#(memory-rush/+)?##' site.caddy|/memory-rush/metrics"
  "管理路徑分大小寫|sed -i.bak 's#internal (?i)#internal #' site.caddy|(?i)"
  "名稱後接其他字元的管理路徑沒擋|sed -i.bak 's#\[^a-z0-9_-]#/#' site.caddy|metrics;x"
  "管理路徑擋到遊戲自己的檔案|sed -i.bak 's#(\[^a-z0-9_-]#(.#' site.caddy|debugger.js"
  "WebSocket 那段的健康檢查改看 /readyz|sed -i.bak 's#health_uri /healthz#health_uri /readyz#' site.caddy|WebSocket 那段的健康檢查"
  "其餘請求那段的健康檢查改看 /healthz|sed -i.bak 's#health_uri /readyz#health_uri /healthz#' site.caddy|其餘請求那段的健康檢查"
  "WebSocket 那段沒帶 X-Real-IP|awk '/header_up X-Real-IP/ && !d { d = 1; next } 1' site.caddy >x.tmp && mv x.tmp site.caddy|WebSocket 那段沒帶"
  "一行寫法的 reverse_proxy 沒帶 X-Real-IP|awk '/^\thandle @lobby \{/ { print \"\thandle /extra {\"; print \"\t\treverse_proxy $project-memory-rush-a:8080\"; print \"\t}\" } 1' site.caddy >x.tmp && mv x.tmp site.caddy|reverse_proxy（other）沒帶"
  "X-Real-IP 的值不是 {client_ip}|sed -i.bak 's#header_up X-Real-IP {client_ip}#header_up X-Real-IP {http.request.header.X-Forwarded-For}#' site.caddy|恰好一行 header_up X-Real-IP {client_ip}"
  "X-Real-IP 用附加的寫法|sed -i.bak 's#header_up X-Real-IP#header_up +X-Real-IP#' site.caddy|+x-real-ip"
  "少了結尾斜線不轉址|sed -i.bak '/redir \/memory-rush /d' site.caddy|308"
  "補斜線時丟掉查詢字串|sed -i.bak 's#/memory-rush/{?query} 308#/memory-rush/ 308#' site.caddy|查詢字串"
  "前綴沒剝掉|sed -i.bak 's#handle_path /memory-rush/\*#handle /memory-rush/*#' site.caddy|handle_path"
  "根目錄又轉址到遊戲|awk '/^\thandle @lobby \{/ { print; print \"\t\tredir * /memory-rush/ 302\"; next } 1' site.caddy >x.tmp && mv x.tmp site.caddy|不再轉址"
  "大廳也收 POST|sed -i.bak 's/method GET HEAD/method GET HEAD POST/' site.caddy|@lobby 要恰好是"
  "大廳不限根目錄|sed -i.bak 's#^\([[:space:]]*\)path /\$#\1path /*#' site.caddy|@lobby 要恰好是"
  "根目錄沒有大廳|sed -i.bak 's/handle @lobby {/handle @lobbyx {/' site.caddy|handle @lobby"
  "大廳沒有 CSP|sed -i.bak '/Content-Security-Policy/d' site.caddy|CSP"
  "大廳的 CSP 放行同源的腳本|sed -i.bak \"s#default-src 'none';#default-src 'self';#\" site.caddy|CSP"
  "大廳沒標 HTML|sed -i.bak '/header Content-Type/d' site.caddy|Content-Type"
  "大廳的結尾標記有縮排|sed -i.bak 's/^LOBBY_HTML 200\$/    LOBBY_HTML 200/' site.caddy|行首"
  "大廳的 heredoc 沒有結尾|sed -i.bak '/^LOBBY_HTML 200\$/d' site.caddy|-unterminated-"
  "站台設定多一段 heredoc|awk '/^\thandle @lobby \{/ { print \"\thandle /x {\"; print \"\t\trespond <<OTHER\"; print \"hi\"; print \"OTHER 200\"; print \"\t}\" } 1' site.caddy >x.tmp && mv x.tmp site.caddy|只能有一段 heredoc"
  "大廳少了 data-testid=lobby|sed -i.bak 's/data-testid=\"lobby\"/data-testid=\"lobbyx\"/' site.caddy|data-testid"
  "大廳沒有純積分聲明|sed -i.bak 's/純積分，無儲值、無兌換/純積分/g' site.caddy|B13"
  "大廳頁有 Caddy 的佔位|sed -i.bak 's#<title>Realtime Arcade#<title>{path}#' site.caddy|佔位"
  "大廳頁有讀主機檔案的 Caddy 佔位|sed -i.bak 's#<title>Realtime Arcade#<title>{file./etc/hostname}#' site.caddy|佔位"
  "大廳頁有讀請求標頭的 Caddy 佔位|sed -i.bak 's#<title>Realtime Arcade#<title>{>X-Real-IP}#' site.caddy|佔位"
  "大廳沒列搶記憶體|sed -i.bak '/lobby-start-memory-rush/d' site.caddy|沒有連到 /memory-rush/"
  "大廳連到沒放的遊戲|sed -i.bak 's#href=\"/memory-rush/\"#href=\"/slots/\"#' site.caddy|只能連到"
  "建置中的後台沒預留路由|sed -i.bak 's/handle @building-ops {/handle @building-opsx {/' site.caddy|handle @building-ops 要回 503"
  "後台的預留路由回 200|sed -i.bak 's/respond \"建置中\" 503/respond \"建置中\" 200/' site.caddy|要回 503"
  "後台預留的比對範圍不對|sed -i.bak 's#path /ops /ops/\\*#path /ops*#' site.caddy|@building-ops path /ops /ops/\\*"
  "預留的後台沒列在大廳|sed -i.bak '/data-testid=\"lobby-building-gm\"/d' site.caddy|沒列在大廳"
  "建置中的後台有連結|sed -i.bak 's#<h3>營運後台</h3>#<h3><a href=\"/ops/\">營運後台</a></h3>#' site.caddy|不連過去"
  "後台和遊戲同名|sed -i.bak 's/lobby-building-ops/lobby-building-memory-rush/' site.caddy|同名"
  "改寫轉給上游的 Host|sed -i.bak 's#lb_try_duration 5s#header_up Host {upstream_hostport}#' site.caddy|Host"
  "站台上游對不上單元的別名|sed -i.bak 's/memory-rush-a:8080/memory-rash-a:8080/' site.caddy|上游"
  "內部網路沒設 Internal|sed -i.bak '/^Internal=/d' quadlet/$project.network|Internal"
  "秘密名稱用連字號（平台建的是 <專案>_<名稱>）|sed -i.bak 's/^Secret=${project}_db_password,/Secret=$project-db-password,/' quadlet/$project-db.container|podman secret"
  "秘密名稱不是這個專案的|sed -i.bak 's/^Secret=${project}_jwt_secret,/Secret=other_jwt_secret,/' quadlet/$project-memory-rush@.container|podman secret"
  "沒有備份腳本|rm backup.sh|backup.sh"
  "備份腳本不可執行|chmod -x backup.sh|backup.sh"
  "沒有 quadlet/|mkdir u && mv quadlet/* u/ && rmdir quadlet && mv u/* . && rmdir u|沒有 quadlet/"
  "單元檔放在根目錄|mv quadlet/$project-db.volume .|根目錄只能放"
  "quadlet/ 裡有 macOS 夾帶的 ._ 檔|cp quadlet/$project-db.volume quadlet/._$project-db.volume|隱藏檔"
  "部署包裡有符號連結|ln -s $project-db.volume quadlet/$project-db2.volume|符號連結"
)

# 三款的部署包才看得出來的案例
multi_cases=(
  "別款的單元檔排到搶記憶體前面|mv quadlet/$project-x-baccarat@.container quadlet/$project-baccarat@.container|排在 $project-memory-rush@.container 後面"
  "別款少了記憶體上限|sed -i.bak '/^MemoryMax=/d' quadlet/$project-x-slots@.container|MemoryMax"
  "別款沒帶 X-Real-IP|awk '/handle_path \/slots/ { s = 1 } s && /X-Real-IP/ { next } 1' site.caddy >x.tmp && mv x.tmp site.caddy|/slots/\\* 底下"
  "別款的前綴沒剝掉|sed -i.bak 's#handle_path /slots/#handle /slots/#' site.caddy|handle_path /slots/"
  "別款少了結尾斜線不轉址|sed -i.bak '/redir \/baccarat /d' site.caddy|/baccarat 要用 308"
  "別款的前綴底下沒擋管理路徑|sed -i.bak 's#slots/+#nope/+#' site.caddy|/slots/metrics"
  "大廳少列一款|sed -i.bak '/lobby-start-slots/d' site.caddy|沒有連到 /slots/"
  "站台轉到沒有單元的遊戲|rm quadlet/$project-x-slots@.container|上游"
  "兩款的位子用同一個 cookie|sed -i.bak 's#cookie slots_slot#cookie memory_rush_slot#' site.caddy|slots_slot"
)

for c in "${cases[@]/#/good|}" "${multi_cases[@]/#/multi|}"; do
  IFS='|' read -r b name mutate want <<<"$c"
  dir="$tmp/case"
  rm -rf "$dir"; cp -R "$tmp/$b/$project" "$dir"
  (cd "$dir" && eval "$mutate" && find . -name "*.bak" -delete) || { echo "失敗：「$name」的改動本身沒成功"; fail=1; continue; }
  if "$here/check.sh" "$dir" "$project" >"$tmp/case.log" 2>&1; then
    echo "失敗：「$name」沒被擋下"; fail=1
  elif ! grep -q -- "$want" "$tmp/case.log"; then
    echo "失敗：「$name」被擋下了，但訊息沒提到「$want」："; sed 's/^/  /' "$tmp/case.log"; fail=1
  else
    echo "通過：擋下「$name」"
  fi
done

((fail)) && { echo "check.test.sh：有失敗"; exit 1; }
echo "check.test.sh：全部通過"
