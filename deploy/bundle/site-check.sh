#!/usr/bin/env bash
# 產出端的檢查（ADR-0006 決策 4，驗收 b-bundle-whole-tree BW9）：deploy/bundle/site-check.sh <站台設定> <專案> <服務…>
# 範本測試（lint.sh）看不到代入之後才有的東西：大廳頁與每個服務的站台區塊。build.sh 產生之後跑這支，不過就不打包；
# site-check.test.sh 對選法表的每一種（環境、服務清單）組合各產生一次。逐條檢查、全部列出才結束；任何一條不合就結束碼 1。
#   - 每個 reverse_proxy（含一行寫法）恰好一行 header_up X-Real-IP {client_ip}、不改寫 Host；每個服務掛在 /<服務>/（/<服務> 用 308 補斜線並保留查詢字串、
#     handle_path 剝前綴），底下 WebSocket 那段健康看 /healthz、其餘那段看 /readyz；位子的 cookie 叫 <服務>_slot（連字號換底線）；
#     /metrics、/debug、/internal 在根目錄與每個服務的前綴底下都擋（不分大小寫的正則，實際比對一組路徑，類 F 的防線）；
#     上游名稱只有清單上服務的位子別名 <專案>-<服務>-a、-b（單元的別名照檔名，範本測試綁住）
#   - 根目錄是大廳：@lobby 只比對 / 的 GET、HEAD；handle @lobby 帶 CSP（只放行內嵌樣式與 data: 的圖）、HTML 的 Content-Type，整頁寫在唯一一段
#     respond <<LOBBY_HTML … LOBBY_HTML 200 裡（結束標記在行首）；頁面列出每個服務（遊戲的「開始」、後台的「開啟」連到 /<id>/）、不連到沒放的、
#     後台只列放了的、有純積分聲明、沒有會被 Caddy 換掉的字樣、圖只用內嵌的 WebP；根目錄不再轉址。heredoc 的內容（HTML 的大括號、#）先拿掉，其餘照舊解析
#   - 內容安全政策（#114 P-06）：每個 /<服務>/ 的 handle_path 第一層恰好一行 header Content-Security-Policy[-Report-Only] "<政策>"，
#     政策只用例外表 csp_allow 列的指令與來源，csp_required 的指令都在、每個指令只寫一次；只回報只准在 csp_report_only_envs 列的環境
#     （正式環境只收強制的）。那一行與 handle @lobby 的一行以外，動到這個標頭的寫法一律不收（#146 資安審查）；站台設定不用 import
set -uo pipefail
(($# >= 3)) || { echo "用法：site-check.sh <站台設定> <專案> <服務…>"; exit 2; }
c=$1 project=$2
shift 2
games=("$@")
[[ -f "$c" ]] || { echo "$c 不是檔案"; exit 2; }
n=${c##*/}
bad=0
err() { echo "$1：$2"; bad=1; }
root=$(cd "$(dirname "$0")/../.." && pwd)
if ! env_now=$("$root/deploy/ci/services.sh" env-of "$project" 2>&1); then
  err "$project" "不知道這個專案是哪個環境（$env_now）：內容安全政策收不收只回報無從核對"
  env_now=''
fi
aliases=() # 上游只能是清單上服務的位子別名（實例 a、b）
for g in "${games[@]}"; do aliases+=("$project-$g-a" "$project-$g-b"); done

# proxies <站台設定>：每個 reverse_proxy（區塊或一行寫法）印一行「<前綴> <段> <health_uri> <X-Real-IP 的設定> <位子的 cookie>」。
# 前綴取自外層的 handle_path（沒有就是 -）；段是 ws（handle /v1/ws）、rest（不帶比對條件的 handle）或 other。
# X-Real-IP 的設定：區塊裡每一行動到它的 header_up（含 +、- 前綴）寫成「<小寫名稱>=<其餘參數以 _ 相連>」，多行以 , 相連，沒有就是 -；
# 恰好一行 header_up X-Real-IP {client_ip} 時是 x-real-ip={client_ip}。
# 名稱帶 * 的（Caddy 刪標頭的萬用字元，例如 -X-*、-*）涵蓋得到 X-Real-IP 也算動到它（#114 P-17）：刪掉之後伺服器收不到來源位址，
# 所有用戶端都算成 edge-caddy 這一個來源，每來源上限與登入限流跟著失效。
# 註解先拿掉；大括號逐行計數（{client_ip} 這類佔位在同一行開合，不影響層數）。
proxies() {
  awk '
    # covers <小寫名稱>：名稱（* 當萬用字元）涵蓋得到 x-real-ip
    function covers(bare,   re) {
      if (bare == "x-real-ip") return 1
      if (index(bare, "*") == 0) return 0
      re = bare
      gsub(/[^a-z0-9*-]/, ".", re)
      gsub(/\*/, ".*", re)
      return "x-real-ip" ~ ("^" re "$")
    }
    { sub(/#.*/, ""); line = $0; opens = gsub(/\{/, "{", line); closes = gsub(/\}/, "}", line) }
    $1 == "handle_path" && opens > closes { pfx = $2; pdepth = depth + 1 }
    $1 == "handle" && opens > closes { seg = ($2 == "/v1/ws") ? "ws" : (($2 == "{") ? "rest" : "other"); sdepth = depth + 1 }
    $1 == "reverse_proxy" { n++; rp[n] = pfx; rs[n] = seg; if (opens > closes) { rdepth = depth + 1; inrp = 1 } }
    inrp && $1 == "health_uri" { hu[n] = $2 }
    inrp && $1 == "lb_policy" && $2 == "cookie" { ck[n] = $3 }
    inrp && $1 == "header_up" {
      name = tolower($2); bare = name; sub(/^[+-]/, "", bare)
      if (covers(bare)) {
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

# 內容安全政策的例外表（#114 P-06）：每個 /<服務>/ 的政策只能用這裡列的指令，每個指令只能放行同一列列的來源
# （__DOMAIN__ 換成站台網域）。要加例外就在這裡加一列或一個來源，理由寫在同一列：誰需要、為什麼安全。
# 不在表裡的指令（script-src、style-src、font-src、worker-src…）一律擋：沒寫就退回 default-src 'self'，已經夠用。
csp_allow=(
  "default-src|'self'|只載入自己網域的腳本、樣式、圖片、字型；沒寫的指令都退回它"
  "img-src|'self' data:|老虎機的網站小圖示是 <link rel=icon href=\"data:,\">（不讓瀏覽器去要根目錄的 /favicon.ico）；Vite 預設把 4 KB 以下的圖片（程式 import 的與 CSS 的 url()）內嵌成 data: 網址（build.assetsInlineLimit，三款都沒改），之後加的小圖不會被擋；data: 圖片不會執行程式"
  "connect-src|'self' wss://__DOMAIN__|API 與 WebSocket 都打自己網域；'self' 涵蓋同網域的 wss 是 CSP 3 才有的規則，明寫給還沒跟上的瀏覽器"
  "object-src|'none'|不用外掛"
  "base-uri|'none'|頁面不用 <base>；擋掉被插入的 <base> 改寫相對路徑"
  "frame-ancestors|'none'|不讓別的網站嵌入（點擊劫持）；伺服器另外送 X-Frame-Options: DENY"
  "form-action|'none'|遊戲沒有送出表單；擋掉被插入的表單把資料送到別處"
)
csp_required=(default-src object-src base-uri frame-ancestors form-action) # 沒寫就不受限的指令（不退回 default-src）
# 只回報（Content-Security-Policy-Report-Only）只准在這些環境（deploy/ci/services.sh env-of）：預備環境用它試新的政策，L6 收違規。
# 正式環境只收強制的：沒有 report-uri，也沒人看玩家的主控台，只回報在正式等於沒有政策（#146 資安審查）。認不得的環境也不收。
csp_report_only_envs="next"
csp_re='^[[:space:]]*header[[:space:]]+Content-Security-Policy(-Report-Only)?[[:space:]]+"([^"]+)"[[:space:]]*$'

# csp_lines <站台設定>：整份站台設定裡動到內容安全政策的每一行，印「<位置>\t<top|nested>\t<csp|wild>\t<整行>」。
#   位置：handle_path 的前綴（/<服務>/*）、lobby（handle @lobby 裡）、-（其他地方：站台最外層、別的 handle、snippet）。
#   top 是直接在 handle_path 或 handle @lobby 的第一層（蓋到底下的每個回應），nested 是更裡面（handle、reverse_proxy、header 區塊）。
#   csp：這一行提到這個標頭（不分大小寫；含 + - > ? 前綴、header_down、帶比對器、header { } 區塊裡的一行）。
#   wild：回應標頭的操作（header、header_down 與它們的區塊）名稱帶 * 或 {…}：可能刪掉或蓋掉政策，卻看不出名字。
csp_lines() {
  awk '
    { sub(/#.*/, ""); line = $0; opens = gsub(/\{/, "{", line); closes = gsub(/\}/, "}", line) }
    $1 == "handle_path" && opens > closes && pfx == "" { pfx = $2; pdepth = depth + 1 }
    $1 == "handle" && $2 == "@lobby" && opens > closes && pfx == "" && !ldepth { ldepth = depth + 1 }
    {
      name = ""
      if (hdepth && depth >= hdepth) name = $1
      else if ($1 == "header" || $1 == "header_down") { i = 2; if ($i ~ /^[@\/]/ || $i == "*") i++; name = $i }
      if (name == "{") name = ""
      kind = index(tolower($0), "content-security-policy") ? "csp" : (name ~ /[*{]/ ? "wild" : "")
      if (kind != "") {
        if (pfx != "") { where = pfx; lvl = depth == pdepth ? "top" : "nested" }
        else if (ldepth) { where = "lobby"; lvl = depth == ldepth ? "top" : "nested" }
        else { where = "-"; lvl = "nested" }
        print where "\t" lvl "\t" kind "\t" $0
      }
    }
    ($1 == "header" || $1 == "header_down") && opens > closes && !hdepth { hdepth = depth + 1 }
    { depth += opens - closes }
    hdepth && depth < hdepth { hdepth = 0 }
    pfx != "" && depth < pdepth { pfx = "" }
    ldepth && depth < ldepth { ldepth = 0 }
  ' "$1"
}
csp_trim() { local s=$1; s=${s#"${s%%[![:space:]]*}"}; printf '%s' "${s%"${s##*[![:space:]]}"}"; }

# csp_policy <服務> <政策>：照例外表檢查；每個指令只寫一次（瀏覽器只認第一個）、必要的指令都在
csp_policy() {
  local g=$1 d name s row allowed seen=" "
  local -a dirs srcs
  IFS=';' read -r -a dirs <<<"$2"
  for d in "${dirs[@]}"; do
    read -r -a srcs <<<"$d"
    ((${#srcs[@]})) || continue
    name=${srcs[0]}
    if [[ "$seen" == *" $name "* ]]; then
      err "$n" "/$g/ 的內容安全政策 $name 重複：瀏覽器只認第一個，後面寫的不會生效"
      continue
    fi
    seen+="$name "
    allowed=''
    for row in "${csp_allow[@]}"; do
      [[ "${row%%|*}" == "$name" ]] || continue
      allowed=${row#*|}
      allowed=${allowed%%|*}
    done
    if [[ -z "$allowed" ]]; then
      err "$n" "/$g/ 的內容安全政策有例外表沒有的指令 $name：要加例外先在 site-check.sh 的 csp_allow 加一列並寫理由"
      continue
    fi
    allowed=${allowed//__DOMAIN__/$site_host}
    for s in "${srcs[@]:1}"; do
      [[ " $allowed " == *" $s "* ]] || err "$n" "/$g/ 的內容安全政策 $name 不能放行 $s（例外表只放行 $allowed）"
    done
  done
  for d in "${csp_required[@]}"; do
    [[ "$seen" == *" $d "* ]] || err "$n" "/$g/ 的內容安全政策少了 $d（沒寫就不受限，不會退回 default-src）"
  done
}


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

# 內容安全政策（#114 P-06）：每個 /<服務>/ 的 handle_path 第一層恰好一行 header Content-Security-Policy[-Report-Only] "<政策>"，
# 政策只用例外表（csp_allow）列的指令與來源、必要的指令都在；只回報只准在 csp_report_only_envs 列的環境。
# 這一行與 handle @lobby 的一行（政策內容由下面大廳的規則釘住）以外，動到這個標頭的寫法一律不收（#146 資安審查）：
# 別處多一份政策或刪掉它，部分回應就沒有政策，Caddy 照樣接受、這支只看字面也分不出是哪些回應。import 進來的設定看不到，也不收。
site_host=$(awk 'NF { print $1; exit }' <<<"$body")
csp_text=$(csp_lines <(printf '%s\n' "$stripped"))
! grep -qE '^[[:space:]]*import([[:space:]]|$)' <<<"$stripped" ||
  err "$n" "站台設定不用 import：引進來的設定這支檢查看不到（可能另外動到內容安全政策或其他標頭）"
declare -A csp_known=()
for g in "${games[@]}"; do csp_known["/$g/*"]=1; done
lobby_n=0
while IFS=$'\t' read -r where lvl kind line; do
  [[ -n "$where" ]] || continue
  if [[ "$where" == lobby ]]; then
    ((++lobby_n))
    if ((lobby_n > 1)) || [[ "$lvl" != top || ! "$line" =~ $csp_re || -n "${BASH_REMATCH[1]}" ]]; then
      err "$n" "handle @lobby 的內容安全政策要恰好一行 header Content-Security-Policy \"<政策>\"，直接放在第一層：多出「$(csp_trim "$line")」"
    fi
  elif [[ -z "${csp_known[$where]-}" ]]; then
    err "$n" "內容安全政策只能寫在每款 handle_path 的第一層與 handle @lobby：多出「$(csp_trim "$line")」（站台最外層、別的 handle 與 handle_path、名稱帶萬用字元或變數的標頭操作都不收）"
  fi
done <<<"$csp_text"
for g in "${games[@]}"; do
  mine=()
  while IFS= read -r l; do [[ "${l%%$'\t'*}" == "/$g/*" ]] && mine+=("$l"); done <<<"$csp_text"
  good=-1 ncsp=0 csp_name='' csp_val='' only=''
  for i in "${!mine[@]}"; do
    IFS=$'\t' read -r _ lvl kind line <<<"${mine[$i]}"
    [[ "$kind" == csp ]] || continue
    ((++ncsp))
    only="$lvl"$'\t'"$line"
    if ((good < 0)) && [[ "$lvl" == top && "$line" =~ $csp_re ]]; then
      good=$i csp_name=${BASH_REMATCH[1]} csp_val=${BASH_REMATCH[2]}
    fi
  done
  if ((ncsp == 0)); then
    err "$n" "/$g/ 底下要帶內容安全政策：handle_path /$g/* 的第一層要有一行 header Content-Security-Policy \"<政策>\"（#114 P-06）"
  elif ((good < 0 && ncsp > 1)); then
    err "$n" "/$g/ 底下的內容安全政策要恰好一行（目前 $ncsp 行）：多一行就是兩份政策，瀏覽器兩份都套"
  elif ((good < 0)) && [[ "${only%%$'\t'*}" != top ]]; then
    err "$n" "/$g/ 的內容安全政策要直接放在 handle_path /$g/* 底下（第一層）：放在裡面的 handle 只蓋到部分回應"
  elif ((good < 0)); then
    err "$n" "/$g/ 的內容安全政策要寫成 header Content-Security-Policy \"<政策>\"（一行、引號包住，不加 + - > ? 這類附加、刪除、延後或預設的寫法）"
  else
    csp_policy "$g" "$csp_val"
    if [[ -n "$csp_name" && " $csp_report_only_envs " != *" ${env_now:-?} "* ]]; then
      err "$n" "/$g/ 的內容安全政策在 $project（${env_now:-認不得的環境}）要用強制的 header Content-Security-Policy：只回報只准在 $csp_report_only_envs 環境試新的政策；正式環境沒有 report-uri，只回報等於沒有政策（#114 P-06）"
    fi
  fi
  # 那一行以外的：已經報過「恰好一行」的不重報，名稱帶萬用字元或變數的照報
  for i in "${!mine[@]}"; do
    ((i == good)) && continue
    IFS=$'\t' read -r _ lvl kind line <<<"${mine[$i]}"
    if ((good >= 0)) || [[ "$kind" == wild ]]; then
      err "$n" "/$g/ 底下的內容安全政策要恰好一行：多出「$(csp_trim "$line")」（區塊寫法、帶比對器、header_down、名稱帶萬用字元或變數的標頭操作都算；刪掉或多一份，部分回應就沒有政策）"
    fi
  done
done

# 管理路徑在根目錄與每款的前綴底下都擋（驗收 E3）：@internal 的正則不分大小寫，拿一組一定要擋、一定不能擋的路徑實際比對
# （Caddy 的正則是 RE2；這裡用到的寫法在 grep -E 的語意相同，(?i) 換成 grep -i）
re=$(grep -E '^[[:space:]]*@internal[[:space:]]+path_regexp[[:space:]]' <<<"$body" | head -n 1 | awk '{ print $NF }')
if [[ -z "$re" ]]; then
  err "$n" "要用 @internal path_regexp 擋 /metrics、/debug 與 /internal（根目錄與每款的前綴底下都要，驗收 E3）"
elif [[ "$re" != '(?i)'* ]]; then
  err "$n" "@internal 的正則要以 (?i) 開頭：不分大小寫，/METRICS 也要擋（驗收 E3）"
else
  ere=${re#'(?i)'}
  block=() allow=(/ /index.html) pfxs=('')
  for g in "${games[@]}"; do pfxs+=("/$g" "/$g/"); done # 後者是前綴後多一個斜線（/memory-rush//metrics）
  for pfx in "${pfxs[@]}"; do
    block+=("$pfx/metrics" "$pfx/metrics/x" "$pfx/debug" "$pfx/debug/pprof/" "$pfx/metrics;x" "$pfx/metrics." "$pfx/metrics x" "$pfx/debug;x" "$pfx/METRICS" "$pfx/internal" "$pfx/internal/gm/v1/adjust" "$pfx/INTERNAL")
  done
  for g in "${games[@]}"; do
    allow+=("/$g/" "/$g/v1/ws" "/$g/v1/auth/guest" "/$g/healthz" "/$g/readyz" "/$g/index.html" "/$g/debugger.js" "/$g/assets/metrics.js" "/$g/internals/")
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
# CSP 只放行內嵌樣式與內嵌圖（img-src data:：主視覺由 render.sh 內嵌，edge-caddy 送不了另外的圖檔）；不准腳本、不准任何網址的資源
grep -qxF "header Content-Security-Policy \"default-src 'none'; img-src data:; style-src 'unsafe-inline'; base-uri 'none'; form-action 'none'; frame-ancestors 'none'\"" <<<"$handler" ||
  err "$n" "handle @lobby 要帶 CSP：default-src 'none'，只放行內嵌樣式與 data: 的圖（大廳不用腳本、不載入任何網址的資源）"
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
  grep -qE "data-testid=\"(lobby-start-[a-z0-9-]+|lobby-open-$g)\" href=\"/$g/" <<<"$lobby" ||
    err "$n" "大廳沒有連到 /$g/：這個環境放了 $g（遊戲用「開始」，後台用「開啟」）"
done
# 後台的「開啟」（lobby-open-<後台>）只連到自己、而且是這個環境放了的
while read -r t href; do
  [[ -n "$t" ]] || continue
  ok=0
  for g in "${games[@]}"; do [[ "$g" == "$t" && "$href" == "/$t/" ]] && ok=1; done
  ((ok)) || err "$n" "大廳的「開啟」（$t）連到 $href：只能連到這個環境放了的 /$t/"
done < <(sed -nE 's/.*data-testid="lobby-open-([a-z0-9-]+)" href="([^"]*)".*/\1 \2/p' <<<"$lobby")
while read -r href; do
  [[ -z "$href" ]] && continue
  ok=0
  for g in "${games[@]}"; do [[ "$href" == "/$g/"* ]] && ok=1; done
  ((ok)) || err "$n" "大廳的「開始」連到 $href：只能連到這個環境放了的遊戲（/<遊戲>/ 底下）"
done < <(sed -nE 's/.*data-testid="lobby-start-[a-z0-9-]+" href="([^"]*)".*/\1/p' <<<"$lobby")
# 後台只列這個環境部署了的（deploy/services.json 的 envs 與 server，協調線 2026-12-09）：每一格（lobby-tool-<id>）都是這次放了的服務
while read -r t; do
  [[ -n "$t" ]] || continue
  ok=0
  for g in "${games[@]}"; do [[ "$g" == "$t" ]] && ok=1; done
  ((ok)) || err "$n" "大廳列了沒部署的後台 $t：只列這個環境部署了的（deploy/services.json 的 envs 與 server）"
done < <(sed -nE 's/.*data-testid="lobby-tool-([a-z0-9-]+)".*/\1/p' <<<"$lobby")
if bad_ph=$(grep -nE '\{[^[:space:]]|\\[{}]' <<<"$lobby"); then
  err "$n" "大廳頁有會被 Caddy 換掉的字樣（{ 後面緊接非空白：佔位、{file.…} 讀檔、環境變數；反斜線加大括號）：$(head -n 1 <<<"$bad_ph")"
fi
# 圖只能是內嵌的 WebP：CSP 的 img-src 只放行 data:，頁面引用別的網址會被瀏覽器擋下
if bad_url=$(grep -oE 'url\([^)]{0,40}' <<<"$lobby" | grep -vF 'url("data:image/webp;base64,'); then
  err "$n" "大廳頁引用了內嵌圖以外的網址（CSP 只放行 data: 的圖）：$(head -n 1 <<<"$bad_url")"
fi

while read -r up; do
  host=${up%:*}
  ok=0
  for a in "${aliases[@]}"; do [[ "$host" == "$a" ]] && ok=1; done
  ((ok)) || err "$n" "上游 $up 不是清單上服務的位子別名（<專案>-<服務>-a、-b）"
done < <(sed -n 's/^[^#]*reverse_proxy[[:space:]]//p' <<<"$stripped" | tr ' ' '\n' | grep -E '^[a-z0-9.-]+:[0-9]+$' | sort -u)

if ((bad)); then
  echo "站台設定檢查：有不合的項目（$c）"
  exit 1
fi
echo "站台設定檢查：$c 合產出端的規則（${#games[@]} 個服務）"
