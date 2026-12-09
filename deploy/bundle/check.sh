#!/usr/bin/env bash
# 部署包檢查（驗收 E2 的「每個容器有記憶體與 CPU 上限」與交接 02 的平台約定）：deploy/bundle/check.sh <部署包目錄> <專案>
# 逐條檢查、全部列出才結束；任何一條不合就結束碼 1。build.sh 產生後會先跑這支，不合就不打包。
#   - 版面照平台的 tenant-deploy（aws-infra 的 infra/host/platform/tenant-deploy、docs/host-platform.md「專案的約定」）：
#     根目錄只有 quadlet/、site.caddy、backup.sh、hourly.sh；quadlet/ 一定要有，裡面每個檔名以「<專案>-」或「<專案>.」開頭；
#     哪裡都不能有隱藏檔（macOS 打包夾帶的 ._<檔名>）與符號連結
#   - 不寫 PublishPort；不開測試模式
#   - 每個容器的 [Service] 有 MemoryMax 與 CPUQuota；映像帶標籤或摘要、不用 latest
#   - 掛 edge.network 的只能是範本單元（a/b 位子），且有 HealthCmd、Notify=healthy、NetworkAlias，
#     StopTimeout 大於伺服器的關機總期限（MR_SHUTDOWN_TIMEOUT_MS，預設 120 秒），systemd 的 TimeoutStopSec 又大於 StopTimeout
#   - 別款的單元檔（<專案>-x-<遊戲>@.container）排在搶記憶體後面：平台照檔名順序換位子，有一款起不來就停在那裡
#   - 對外服務的 MR_TRUSTED_PROXIES 是 edge-caddy 的固定位址（只收位址，驗收 E4）
#   - 本專案映像（Entrypoint 在 /app/ 底下）沒有 shell：HealthCmd 要寫成「CMD /app/…」（podman 唯一直接執行的寫法）
#   - 專案自己的網路 Internal=true（資料庫只在內部網路）
#   - 站台設定：每個 reverse_proxy（含一行寫法）恰好一行 header_up X-Real-IP {client_ip}、不改寫 Host；每款掛在 /<遊戲>/（/<遊戲> 用 308 補斜線並保留查詢字串、
#     handle_path 剝前綴），底下 WebSocket 那段健康看 /healthz、其餘那段看 /readyz；位子的 cookie 叫 <遊戲>_slot；
#     /metrics、/debug 在根目錄與每款的前綴底下都擋（不分大小寫的正則，實際比對一組路徑）；上游名稱對得上對外範本單元的別名（實例 a、b）
#   - 根目錄是大廳：@lobby 只比對 / 的 GET、HEAD；handle @lobby 帶 CSP、HTML 的 Content-Type，整頁寫在唯一一段
#     respond <<LOBBY_HTML … LOBBY_HTML 200 裡；頁面列出每一款（「開始」連到 /<遊戲>/）、不連到沒放的遊戲、有純積分聲明、
#     沒有會被 Caddy 換掉的字樣；根目錄不再轉址。heredoc 的內容（HTML 的大括號、#）先拿掉，其餘的站台設定照舊解析
#   - 後台建置中：大廳標「建置中」的每一格（lobby-building-<後台>），站台設定都有 @building-<後台> path /<後台> /<後台>/* 回 503「建置中」，
#     反過來每段預留都列在大廳；頁面不連到建置中的後台；後台和遊戲不同名
#   - 根目錄有可執行的 backup.sh（平台每天以 root 執行、不帶參數，標準輸出就是備份）
set -uo pipefail
(($# == 2)) || { echo "用法：check.sh <部署包目錄> <專案>"; exit 2; }
dir=$1 project=$2
# 平台的 edge 單元把 edge-caddy 固定在這個位址（edge.network 的動態分配只用 .128/25），平台約定也只信任它
EDGE_CADDY_IP=172.30.0.2
FIRST_UNIT=$project-memory-rush@.container # 平台照檔名順序換位子，這一款要排第一
[[ -d "$dir" ]] || { echo "$dir 不是目錄"; exit 2; }
bad=0
err() { echo "$1：$2"; bad=1; }

# vals <檔> <段> <鍵>：印出該段裡這個鍵的每個值（一行一個）；同名的段出現多次都算。
vals() {
  awk -v sec="[$2]" -v key="$3" '
    /^[[:space:]]*[#;]/ { next }
    /^\[.*\]$/ { cur = $0; next }
    cur == sec { i = index($0, "="); if (i > 0 && substr($0, 1, i - 1) == key) print substr($0, i + 1) }
  ' "$1"
}

# proxies <站台設定>：每個 reverse_proxy（區塊或一行寫法）印一行「<前綴> <段> <health_uri> <X-Real-IP 的設定> <位子的 cookie>」。
# 前綴取自外層的 handle_path（沒有就是 -）；段是 ws（handle /v1/ws）、rest（不帶比對條件的 handle）或 other。
# X-Real-IP 的設定：區塊裡每一行動到它的 header_up（含 +、- 前綴）寫成「<小寫名稱>=<其餘參數以 _ 相連>」，多行以 , 相連，沒有就是 -；
# 恰好一行 header_up X-Real-IP {client_ip} 時是 x-real-ip={client_ip}。
# 註解先拿掉；大括號逐行計數（{client_ip} 這類佔位在同一行開合，不影響層數）。
proxies() {
  awk '
    { sub(/#.*/, ""); line = $0; opens = gsub(/\{/, "{", line); closes = gsub(/\}/, "}", line) }
    $1 == "handle_path" && opens > closes { pfx = $2; pdepth = depth + 1 }
    $1 == "handle" && opens > closes { seg = ($2 == "/v1/ws") ? "ws" : (($2 == "{") ? "rest" : "other"); sdepth = depth + 1 }
    $1 == "reverse_proxy" { n++; rp[n] = pfx; rs[n] = seg; if (opens > closes) { rdepth = depth + 1; inrp = 1 } }
    inrp && $1 == "health_uri" { hu[n] = $2 }
    inrp && $1 == "lb_policy" && $2 == "cookie" { ck[n] = $3 }
    inrp && $1 == "header_up" {
      name = tolower($2); bare = name; sub(/^[+-]/, "", bare)
      if (bare == "x-real-ip") {
        v = name "="
        for (k = 3; k <= NF; k++) v = v (k > 3 ? "_" : "") $k
        xr[n] = (xr[n] == "" ? v : xr[n] "," v)
      }
    }
    { depth += opens - closes }
    inrp && depth < rdepth { inrp = 0 }
    seg != "" && depth < sdepth { seg = "" }
    pfx != "" && depth < pdepth { pfx = "" }
    END {
      for (i = 1; i <= n; i++)
        printf "%s %s %s %s %s\n", (rp[i] == "" ? "-" : rp[i]), (rs[i] == "" ? "-" : rs[i]), (hu[i] == "" ? "-" : hu[i]), (xr[i] == "" ? "-" : xr[i]), (ck[i] == "" ? "-" : ck[i])
    }
  ' "$1"
}

shopt -s nullglob
# 版面：平台在動任何檔案之前先驗這幾條，不合就整包拒收（tenant-deploy 第 1 步）
[[ -d "$dir/quadlet" ]] || { echo "$dir：沒有 quadlet/（單元檔要放在這裡；平台的 tenant-deploy 會拒收）"; exit 1; }
shopt -s dotglob
for f in "$dir"/*; do
  case "${f##*/}" in
    quadlet | site.caddy | backup.sh | hourly.sh) ;;
    *) err "${f##*/}" "部署包根目錄只能放 quadlet/、site.caddy、backup.sh、hourly.sh（平台的 tenant-deploy）；單元檔放在 quadlet/" ;;
  esac
done
for f in "$dir"/quadlet/*; do
  n=${f##*/}
  case "$n" in "$project"-* | "$project".*) ;; *) err "quadlet/$n" "檔名要以「$project-」或「$project.」開頭（平台的 tenant-deploy）" ;; esac
done
shopt -u dotglob
while IFS= read -r f; do
  err "${f#"$dir/"}" "不能有隱藏檔：平台的 tenant-deploy 整包拒收（macOS 打包要設 COPYFILE_DISABLE=1，否則夾帶 ._<檔名>）"
done < <(find "$dir" -mindepth 1 -name '.*')
while IFS= read -r f; do err "${f#"$dir/"}" "不能有符號連結（平台的 tenant-deploy）"; done < <(find "$dir" -type l)

mapfile -t files < <(find "$dir" -type f | sort)
((${#files[@]})) || { echo "$dir 是空的"; exit 1; }
for f in "${files[@]}"; do
  n=${f#"$dir/"}
  grep -qE '^[[:space:]]*PublishPort[[:space:]]*=' "$f" && err "$n" "不寫 PublishPort：對外只經 edge-caddy（平台約定）"
  grep -qE '^[^#]*MR_TEST_MODE' "$f" && err "$n" "不得開測試模式（MR_TEST_MODE）：正式密鑰由 podman secret 提供"
done

aliases=() # 對外範本單元的別名，%i 換成 a、b
games=()   # 對外範本單元對應的遊戲（<專案>-<遊戲>@.container），站台設定要把它掛在 /<遊戲>/
for f in "$dir"/quadlet/*.container; do
  n=${f##*/}
  [[ -n "$(vals "$f" Service MemoryMax)" ]] || err "$n" "[Service] 要設 MemoryMax（每個容器有記憶體上限，驗收 E2）"
  [[ -n "$(vals "$f" Service CPUQuota)" ]] || err "$n" "[Service] 要設 CPUQuota（每個容器有 CPU 上限，驗收 E2）"
  # 平台把 Parameter Store 的 /<專案>/<名稱> 同步成 podman secret <專案>_<名稱>，名稱只收英數與底線（tenant-deploy 第 2 步）
  while IFS= read -r s; do
    [[ "${s%%,*}" =~ ^"$project"_[A-Za-z0-9_]+$ ]] ||
      err "$n" "Secret=${s%%,*}：平台建的 podman secret 叫 ${project}_<名稱>（名稱只有英數與底線，對應 Parameter Store 的 /$project/<名稱>）"
  done < <(vals "$f" Container Secret)

  img=$(vals "$f" Container Image | tail -n 1)
  last=${img##*/}
  if [[ -z "$img" ]]; then
    err "$n" "沒有 Image"
  elif [[ "$last" != *:* && "$img" != *@sha256:* ]]; then
    err "$n" "映像要帶標籤或摘要（不可覆寫）：$img"
  elif [[ "$last" == *:latest || "$last" == *:latest@* ]]; then
    err "$n" "映像不用 latest（標籤不可覆寫）：$img"
  fi

  hc=$(vals "$f" Container HealthCmd | tail -n 1)
  # podman 5.7 的 --health-cmd：只有「CMD <程式> [參數…]」會直接執行；一個元素的 JSON 陣列、不帶 CMD 的字串都交給 /bin/sh -c，
  # 「["CMD",…]」整串被當成一個指令（主機模擬器實測，docs/references.md「podman」）。
  if [[ "$(vals "$f" Container Entrypoint | tail -n 1)" == /app/* && -n "$hc" && ! "$hc" =~ ^CMD\ /app/ ]]; then
    err "$n" "本專案映像沒有 shell，HealthCmd 要寫成「CMD /app/…」（podman 只有這個寫法直接執行；一般字串與一個元素的 JSON 陣列交給 /bin/sh，「[\"CMD\",…]」整串當成一個指令），目前是：$hc"
  fi

  if grep -qx 'edge.network' < <(vals "$f" Container Network); then
    if [[ "$n" == *@.container ]]; then
      g=${n#"$project"-}
      g=${g#x-}
      games+=("${g%@.container}")
      if [[ "$n" != "$FIRST_UNIT" ]] && (LC_ALL=C; [[ "$n" < "$FIRST_UNIT" ]]); then
        err "$n" "檔名要排在 $FIRST_UNIT 後面（用 $project-x-<遊戲>@.container）：平台照檔名順序換位子，前面的起不來，搶記憶體就跟著不會更新"
      fi
    else
      err "$n" "掛 edge.network 的對外服務要用範本單元（<名稱>@.container，a/b 位子）；資料庫等內部服務不得掛"
    fi
    [[ -n "$hc" ]] || err "$n" "對外服務要有 HealthCmd"
    [[ "$(vals "$f" Container Notify | tail -n 1)" == healthy ]] || err "$n" "對外服務要設 Notify=healthy（健康了才算啟動完成，平台才停舊位子）"
    mapfile -t al < <(vals "$f" Container NetworkAlias)
    ((${#al[@]})) || err "$n" "對外服務要設 NetworkAlias（edge-caddy 用它找上游）"
    for a in "${al[@]}"; do aliases+=("${a//%i/a}" "${a//%i/b}"); done
    tp=$(vals "$f" Container Environment | sed -n "s/^MR_TRUSTED_PROXIES=//p" | tail -n 1)
    [[ "$tp" == "$EDGE_CADDY_IP" ]] ||
      err "$n" "MR_TRUSTED_PROXIES 要是 edge-caddy 的固定位址 $EDGE_CADDY_IP（只收位址：名稱可被同網路的別的專案冒用，驗收 E4），目前是：${tp:-沒設}"

    shutdown=120
    ms=$(vals "$f" Container Environment | sed -n 's/^MR_SHUTDOWN_TIMEOUT_MS=//p' | tail -n 1)
    [[ "$ms" =~ ^[0-9]+$ ]] && shutdown=$(((ms + 999) / 1000))
    st=$(vals "$f" Container StopTimeout | tail -n 1)
    ts=$(vals "$f" Service TimeoutStopSec | tail -n 1)
    if ! [[ "$st" =~ ^[0-9]+$ ]] || ((st <= shutdown)); then
      err "$n" "StopTimeout（${st:-沒設}）要大於伺服器的關機總期限 $shutdown 秒，進行中的局才打得完"
    elif ! [[ "$ts" =~ ^[0-9]+$ ]] || ((ts <= st)); then
      err "$n" "[Service] TimeoutStopSec（${ts:-沒設}）要大於 StopTimeout（$st），systemd 才不會先把容器砍掉"
    fi
  fi
done

for f in "$dir"/quadlet/*.network; do
  [[ "$(vals "$f" Network Internal | tail -n 1)" == true ]] || err "${f##*/}" "專案自己的網路要 Internal=true（資料庫只在內部網路）"
done

caddy=()
[[ -f "$dir/site.caddy" ]] && caddy=("$dir/site.caddy")
((${#caddy[@]})) || err "$dir" "沒有站台設定 site.caddy（根目錄）"
for c in "${caddy[@]}"; do
  n=${c##*/}
  # heredoc（respond <<標記 … 標記 狀態碼）的內容是大廳的 HTML：大括號與 # 會打亂下面的層數計算與註解處理，先分開。
  # heredoc：開頭那行（不是註解）以 <<標記 結尾；結尾那行第一個字是標記。stripped 留開頭與結尾兩行、拿掉內容；docs 記每段的標記。
  split_heredocs() { # split_heredocs <body|rest>
    awk -v want="$1" '
      inh { if ($1 == mark) { inh = 0; if (want == "rest") print; next } if (want == "body") print; next }
      !/^[[:space:]]*#/ && match($0, /<<[A-Za-z0-9_-]+[[:space:]]*$/) {
        mark = substr($0, RSTART + 2, RLENGTH - 2); sub(/[[:space:]]+$/, "", mark); inh = 1
        if (want == "marks") print mark
        if (want == "rest") print
        next
      }
      want == "rest" { print }
      END { if (inh && want == "marks") print "-unterminated-" }
    ' "$c"
  }
  stripped=$(split_heredocs rest)
  lobby=$(split_heredocs body)
  marks=$(split_heredocs marks | tr '\n' ' ')
  body=$(grep -v '^[[:space:]]*#' <<<"$stripped")
  if grep -qiE 'header_up[[:space:]]+[-+]?Host([[:space:]]|$)' <<<"$body"; then
    err "$n" "不得改寫轉給上游的 Host：伺服器的 WebSocket 同源檢查靠原樣的 Host（reverse_proxy 預設就不改）"
  fi

  # 每個 reverse_proxy（含一行寫法）都恰好一行 header_up X-Real-IP {client_ip}（驗收 E4）；
  # WebSocket 那段健康看 /healthz、其餘請求那段看 /readyz（驗收 E5）
  rps_text=$(proxies <(printf '%s\n' "$stripped"))
  rps=()
  [[ -z "$rps_text" ]] || mapfile -t rps <<<"$rps_text"
  ((${#rps[@]})) || err "$n" "沒有 reverse_proxy"
  for r in "${rps[@]}"; do
    read -r rp rs hu xr ck <<<"$r"
    case "$rs" in ws) seg="WebSocket 那段" ;; rest) seg="其餘請求那段" ;; *) seg="reverse_proxy（$rs）" ;; esac
    if [[ "$xr" == - ]]; then
      err "$n" "$rp 底下 $seg沒帶 header_up X-Real-IP {client_ip}：用戶端自己帶的值會原樣轉給伺服器，伺服器又信任 edge-caddy（驗收 E4）"
    elif [[ "$xr" != 'x-real-ip={client_ip}' ]]; then
      err "$n" "$rp 底下 $seg的 X-Real-IP 要恰好一行 header_up X-Real-IP {client_ip}（目前 $xr）：別的值、附加（+）或多一行都會讓用戶端影響伺服器看到的來源位址（驗收 E4）"
    fi
    if [[ "$rs" == ws && "$hu" != /healthz ]]; then
      err "$n" "$rp 底下 WebSocket 那段的健康檢查要看 /healthz（目前 $hu）：換版時排空中的舊位子 /readyz 回 503，仍要收得到重連，進行中的局才打得完（驗收 E5）"
    elif [[ "$rs" == rest && "$hu" != /readyz ]]; then
      err "$n" "$rp 底下 其餘請求那段的健康檢查要看 /readyz（目前 $hu）：新配對與登入只進就緒的位子（驗收 E5）"
    fi
  done

  # 位子的 cookie 每款一個名字：同網域的各款用同一個，會把對方的位子蓋掉，換版時就回不到進行中的局
  for g in "${games[@]}"; do
    while read -r rp rs hu xr ck; do
      [[ "$rp" != "/$g/*" || "$ck" == "${g//-/_}_slot" ]] || err "$n" "/$g/ 底下位子的 cookie 要叫 ${g//-/_}_slot（目前 $ck）：每款一個名字，才不會互相蓋掉"
    done <<<"$rps_text"
  done

  # 管理路徑在根目錄與每款的前綴底下都擋（驗收 E3）：@internal 的正則不分大小寫，拿一組一定要擋、一定不能擋的路徑實際比對
  # （Caddy 的正則是 RE2；這裡用到的寫法在 grep -E 的語意相同，(?i) 換成 grep -i）
  re=$(grep -E '^[[:space:]]*@internal[[:space:]]+path_regexp[[:space:]]' <<<"$body" | head -n 1 | awk '{ print $NF }')
  if [[ -z "$re" ]]; then
    err "$n" "要用 @internal path_regexp 擋 /metrics 與 /debug（根目錄與每款的前綴底下都要，驗收 E3）"
  elif [[ "$re" != '(?i)'* ]]; then
    err "$n" "@internal 的正則要以 (?i) 開頭：不分大小寫，/METRICS 也要擋（驗收 E3）"
  else
    ere=${re#'(?i)'}
    block=() allow=(/ /index.html) pfxs=('')
    for g in "${games[@]}"; do pfxs+=("/$g" "/$g/"); done # 後者是前綴後多一個斜線（/memory-rush//metrics）
    for pfx in "${pfxs[@]}"; do
      block+=("$pfx/metrics" "$pfx/metrics/x" "$pfx/debug" "$pfx/debug/pprof/" "$pfx/metrics;x" "$pfx/metrics." "$pfx/metrics x" "$pfx/debug;x" "$pfx/METRICS")
    done
    for g in "${games[@]}"; do
      allow+=("/$g/" "/$g/v1/ws" "/$g/v1/auth/guest" "/$g/healthz" "/$g/readyz" "/$g/index.html" "/$g/debugger.js" "/$g/assets/metrics.js")
    done
    for p in "${block[@]}"; do
      grep -iqE -- "$ere" <<<"$p" || err "$n" "@internal 要擋 $p（根目錄與每款的前綴底下都要，名稱後面接任何非名稱字元都算，驗收 E3）"
    done
    for p in "${allow[@]}"; do
      ! grep -iqE -- "$ere" <<<"$p" || err "$n" "@internal 不能擋到 $p（遊戲自己的路徑）"
    done
  fi

  # 每款掛在 /<遊戲>/：少結尾斜線用 308 補上並保留查詢字串，剝掉前綴再轉給伺服器；兩段 reverse_proxy 都要有
  for g in "${games[@]}"; do
    grep -qE "^[[:space:]]*redir[[:space:]]+/${g}[[:space:]]+/${g}/\\{\\?query\\}[[:space:]]+308([[:space:]]|$)" <<<"$body" ||
      err "$n" "/$g 要用 308 轉到 /$g/{?query}（補結尾斜線，前端的相對路徑以它為基準；{?query} 保留查詢字串）"
    grep -qE "^[[:space:]]*handle_path[[:space:]]+/$g/\\*[[:space:]]*\\{" <<<"$body" ||
      err "$n" "要用 handle_path /$g/* 剝掉前綴（伺服器只認 /v1/…、/healthz、/readyz）"
    grep -q "^/$g/\\* ws " <<<"$rps_text" || err "$n" "/$g/ 底下要有 WebSocket 那段（handle /v1/ws 的 reverse_proxy）"
    grep -q "^/$g/\\* rest " <<<"$rps_text" || err "$n" "/$g/ 底下要有其餘請求那段（不帶比對條件的 handle 裡的 reverse_proxy）"
  done
  # 根目錄是大廳（web-lobby/）：只比對 / 的 GET、HEAD，整頁寫在唯一一段 respond <<LOBBY_HTML … LOBBY_HTML 200
  ! grep -qE '^[[:space:]]*redir[[:space:]]+\*' <<<"$body" || err "$n" "根目錄不再轉址到遊戲：大廳接手了根目錄（redir * 會蓋掉大廳）"
  matcher=$(awk '$1 == "@lobby" && $2 == "{" { on = 1; next } on && $1 == "}" { exit } on { $1 = $1; print }' <<<"$body" | sort | tr '\n' ';')
  [[ "$matcher" == 'method GET HEAD;path /;' ]] ||
    err "$n" "@lobby 要恰好是 path / 加 method GET HEAD（目前「$matcher」）：大廳只在根目錄、只給看，別的路徑與方法落到 404"
  handler=$(awk '$1 == "handle" && $2 == "@lobby" && $3 == "{" { on = 1; next } on && $1 == "}" { exit } on { $1 = $1; print }' <<<"$body")
  [[ -n "$handler" ]] || err "$n" "根目錄要有 handle @lobby（大廳）"
  grep -qxF "header Content-Security-Policy \"default-src 'none'; style-src 'unsafe-inline'; base-uri 'none'; form-action 'none'; frame-ancestors 'none'\"" <<<"$handler" ||
    err "$n" "handle @lobby 要帶 CSP：default-src 'none'，只放行內嵌樣式（大廳不用腳本、不載入外部資源）"
  grep -qxF 'header Content-Type "text/html; charset=utf-8"' <<<"$handler" || err "$n" "handle @lobby 要帶 Content-Type text/html; charset=utf-8"
  if ! grep -qxF 'respond <<LOBBY_HTML' <<<"$handler" || ! grep -qxF 'LOBBY_HTML 200' <<<"$handler"; then
    err "$n" "handle @lobby 要用 respond <<LOBBY_HTML … LOBBY_HTML 200 送出大廳頁（結尾標記放在行首）"
  fi
  [[ "$marks" == 'LOBBY_HTML ' ]] ||
    err "$n" "站台設定只能有一段 heredoc，就是大廳的 LOBBY_HTML（目前「$marks」；-unterminated- 是沒有結尾的 heredoc）"
  grep -qE '^LOBBY_HTML 200$' "$c" || err "$n" "LOBBY_HTML 的結尾標記要放在行首：Caddy 會從每一行去掉和它一樣多的縮排"
  grep -q 'data-testid="lobby"' <<<"$lobby" || err "$n" "大廳頁要有 data-testid=\"lobby\""
  grep -qF '純積分，無儲值、無兌換' <<<"$lobby" || err "$n" "大廳頁要有「純積分，無儲值、無兌換」（驗收 B13）"
  for g in "${games[@]}"; do
    grep -qE "data-testid=\"lobby-start-[a-z0-9-]+\" href=\"/$g/" <<<"$lobby" || err "$n" "大廳沒有連到 /$g/ 的「開始」：這個環境放了 $g"
  done
  while read -r href; do
    [[ -z "$href" ]] && continue
    ok=0
    for g in "${games[@]}"; do [[ "$href" == "/$g/"* ]] && ok=1; done
    ((ok)) || err "$n" "大廳的「開始」連到 $href：只能連到這個環境放了的遊戲（/<遊戲>/ 底下）"
  done < <(sed -nE 's/.*data-testid="lobby-start-[a-z0-9-]+" href="([^"]*)".*/\1/p' <<<"$lobby")
  # 後台（web-lobby/catalog.json 的 backoffice）還沒上線：大廳標「建置中」的每一格，站台設定都預留 /<後台>/ 回 503；
  # 反過來每段預留都要在大廳標建置中。頁面不連過去；和遊戲不同名（同一個網址）。
  building=$(sed -nE 's/.*data-testid="lobby-building-([a-z0-9-]+)".*/\1/p' <<<"$lobby" | sort -u)
  reserved=$(awk '$1 ~ /^@building-/ { sub(/^@building-/, "", $1); print $1 }' <<<"$body" | sort -u)
  for t in $building; do
    for g in "${games[@]}"; do [[ "$g" != "$t" ]] || err "$n" "後台 $t 和遊戲同名：兩邊都要 /$t/ 這個網址"; done
    m=$(awk -v m="@building-$t" '$1 == m { $1 = ""; sub(/^ +/, ""); print }' <<<"$body")
    [[ "$m" == "path /$t /$t/*" ]] ||
      err "$n" "大廳標 $t 建置中：站台設定要用「@building-$t path /$t /$t/*」預留 /$t 與底下（目前「$m」）"
    h=$(awk -v m="@building-$t" '$1 == "handle" && $2 == m && $3 == "{" { on = 1; next } on && $1 == "}" { exit } on { $1 = $1; print }' <<<"$body")
    grep -qxF 'respond "建置中" 503' <<<"$h" ||
      err "$n" "大廳標 $t 建置中：handle @building-$t 要回 503「建置中」（respond \"建置中\" 503），不落到根目錄的 404"
    if grep -qE "href=\"/$t(/|\"|\\?|#)" <<<"$lobby"; then
      err "$n" "大廳連到建置中的後台 /$t/：還沒上線，只標建置中、不連過去"
    fi
  done
  for t in $reserved; do
    grep -qxF -- "$t" <<<"$building" ||
      err "$n" "站台設定預留了 /$t/（@building-$t），卻沒列在大廳：大廳要標它建置中（兩邊都從 web-lobby/catalog.json 的 backoffice 來）"
  done
  if bad_ph=$(grep -nE '\{[^[:space:]]|\\[{}]' <<<"$lobby"); then
    err "$n" "大廳頁有會被 Caddy 換掉的字樣（{ 後面緊接非空白：佔位、{file.…} 讀檔、環境變數；反斜線加大括號）：$(head -n 1 <<<"$bad_ph")"
  fi

  while read -r up; do
    host=${up%:*}
    ok=0
    for a in "${aliases[@]}"; do [[ "$host" == "$a" ]] && ok=1; done
    ((ok)) || err "$n" "上游 $up 對不上任何對外範本單元的 NetworkAlias（實例 a、b）"
  done < <(sed -n 's/^[^#]*reverse_proxy[[:space:]]//p' <<<"$stripped" | tr ' ' '\n' | grep -E '^[a-z0-9.-]+:[0-9]+$' | sort -u)
done

[[ -x "$dir/backup.sh" ]] || err "$dir" "根目錄沒有可執行的 backup.sh（平台每天執行它、把標準輸出存成資料庫備份）"

if ((bad)); then
  echo "部署包檢查：有不合的項目（$dir）"
  exit 1
fi
echo "部署包檢查：$dir 的 ${#files[@]} 個檔都合平台約定"
