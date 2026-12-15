#!/usr/bin/env bash
# 部署包檢查（驗收 E2 的「每個容器有記憶體與 CPU 上限」與交接 02 的平台約定）：deploy/bundle/check.sh <部署包目錄> <專案>
# 逐條檢查、全部列出才結束；任何一條不合就結束碼 1。build.sh 產生後會先跑這支，不合就不打包。
#   - 版面照平台的 tenant-deploy（aws-infra 的 infra/host/platform/tenant-deploy、docs/host-platform.md「專案的約定」）：
#     根目錄只有 quadlet/、site.caddy、backup.sh、hourly.sh；quadlet/ 一定要有，裡面每個檔名以「<專案>-」或「<專案>.」開頭；
#     哪裡都不能有隱藏檔（macOS 打包夾帶的 ._<檔名>）與符號連結
#   - 不寫 PublishPort；不開測試模式
#   - 每個容器的 [Service] 有 MemoryMax 與 CPUQuota；映像帶標籤或摘要、不用 latest
#   - quadlet/ 裡沒有資料夾：範本不產生 drop-in（<單元檔>.d/ 這類），一律不收；單元的設定只看單元檔本身
#   - 掛 edge.network 的只能是範本單元（a/b 位子），且有 HealthCmd、Notify=healthy、別名寫在 Network=edge.network:alias=<名稱> 上，
#     StopTimeout 大於伺服器的關機總期限（MR_SHUTDOWN_TIMEOUT_MS，預設 120 秒），systemd 的 TimeoutStopSec 又大於 StopTimeout
#   - 別款的單元檔（<專案>-x-<遊戲>@.container）排在搶記憶體後面：平台照檔名順序換位子，有一款起不來就停在那裡
#   - 對外服務的 MR_TRUSTED_PROXIES 是 edge-caddy 的固定位址（只收位址，驗收 E4）
#   - 本專案映像（Entrypoint 在 /app/ 底下）沒有 shell：HealthCmd 要寫成「CMD /app/…」（podman 唯一直接執行的寫法）
#   - 專案自己的網路 Internal=true（資料庫只在內部網路）
#   - 不用 NetworkAlias= 和 Network=…:alias= 並用（範本只用後者）；管理埠 MR_ADMIN_ADDR 只綁 127.0.0.1
#   - 拿資料庫連線字串（Secret=<專案>_database_url）的容器都設 PGREQUIREAUTH=scram-sha-256：資料庫的名稱被冒用時要不到密碼（#114 P-26 的緩解）
#   - 契約：單元的每一行只收範本（build.sh 從 templates/、game/、services/ 產生）會產生的寫法，其他一律擋（D-2026-12-10-B-01）；
#     還沒綁的是「哪個單元能寫哪些鍵與值」（平台服務的單元已照下面那條綁），終局是逐行對照範本，另開追蹤：
#     每一行是範本的樣子（段名整行是 [段]、一個段在一個檔裡只寫一次；設定是行首不加空白、不含控制字元的「鍵=值」）；
#     單元檔名只收範本產生的那幾種（unit_stem）；
#     每一段只收範本用到的鍵，每個鍵的值有固定格式、一行一個值，有選項的鍵只收範本用到的選項，
#     只能出現一次的鍵只寫一次，同一條網路只加入一次、同一個變數只拿一個秘密；
#     名稱只收固定字元，容器名稱與別名照單元檔名決定；資料庫以外的容器都有 ReadOnly=true、NoNewPrivileges=true、DropCapability=ALL。
#     格式表是下面的 val_re；要用新的寫法就加在那裡，PR 說明為什麼安全。
#     另外核對指到的東西在這個部署包裡：Network= 只能是 edge.network 或部署包裡的網路，Volume= 只掛部署包裡的具名卷，Requires=、After= 只拉部署包裡的單元，
#     NetworkName=、VolumeName= 等於檔名。鍵名前後的空白照 systemd 去掉再比對；不用行尾反斜線接續、不用 CRLF
#   - 範圍：這支檢查防的是本 repo 的部署包寫錯；同主機的其他專案能做的事不在它的範圍，根治在主機平台（#114 P-26）
#   - 平台服務不呼叫遊戲（D-2026-12-10-B-01 丙；服務清單照 deploy/services.json）：任何單元都不拿平台服務的權杖
#     （秘密名稱 <專案>_<服務>_token 不分大小寫、target 是 MR_<服務>_…），不寫 MR_<服務>_… 變數（自己的單元也不寫；
#     依環境掛的秘密表列給這個單元的路徑變數除外），也不開內部端點（MR_ADDR、MR_ADMIN_ADDR 以外的 MR_<X>_ADDR）；
#     平台服務自己的單元只放進 envs 列了的環境、只加入 edge.network、不收 Exec=、Requires=、After=、
#     秘密只掛依環境掛的秘密表列給它的；Volume= 只有 plat_volume 列了的服務能寫，而且只掛自己的卷 <專案>-x-<服務>.volume 到表上的路徑、
#     MR_STATE_DIR 指到那裡（別的單元不掛它）；Environment 只收範本的鍵（plat_env）與表列給它的路徑變數、值不含 ://，
#     Image 是專案的映像，Entrypoint 是 /app/<服務>/server
#   - 專案是哪個環境（deploy/ci/services.sh env-of）要知道：不知道就擋，不略過依環境的檢查
#   - 環境與部署版本（裁決 D-2026-12-11-D-01）：遊戲與營運後台的範本單元帶 MR_BUILD_VERSION，等於自己映像的標籤，
#     預備環境另外要是 sha- 加 7 位十六進位（營運後台照這個格式核對，不合就不啟動）；
#     營運後台與 GM 後台的單元帶 MR_STAGE，等於這個專案的環境（next 或 prod）；其他單元兩個都不帶
#   - 依環境的設定（deploy/bundle/secrets.tsv、vars.tsv，讀表是 per-env.sh）：表上列給這個服務在這個環境的每一行（Secret=、Environment=）
#     恰好一次；表上列給這個服務、但不是這個環境的秘密與路徑變數不在；掛成檔案（type=mount）的秘密只來自這張表；
#     內部連線憑據與營運金鑰（名稱有 _svc_、_ops_key_ 或目標是 MR_OPS_KEY…，不分大小寫）只來自這張表，MR_OPS_KEY… 不寫成 Environment=
#   - 站台設定：每個 reverse_proxy（含一行寫法）恰好一行 header_up X-Real-IP {client_ip}、不改寫 Host；每款掛在 /<遊戲>/（/<遊戲> 用 308 補斜線並保留查詢字串、
#     handle_path 剝前綴），底下 WebSocket 那段健康看 /healthz、其餘那段看 /readyz；位子的 cookie 叫 <遊戲>_slot；
#     /metrics、/debug 在根目錄與每款的前綴底下都擋（不分大小寫的正則，實際比對一組路徑）；上游名稱對得上對外範本單元的別名（實例 a、b）
#   - 根目錄是大廳：@lobby 只比對 / 的 GET、HEAD；handle @lobby 帶 CSP（只放行內嵌樣式與 data: 的圖）、HTML 的 Content-Type，整頁寫在唯一一段
#     respond <<LOBBY_HTML … LOBBY_HTML 200 裡；頁面列出每個對外服務（遊戲的「開始」、後台的「開啟」連到 /<id>/）、不連到沒放的、有純積分聲明、
#     沒有會被 Caddy 換掉的字樣；根目錄不再轉址。heredoc 的內容（HTML 的大括號、#）先拿掉，其餘的站台設定照舊解析
#   - 後台只列這個環境部署了的：大廳的每一格（lobby-tool-<id>）都是這次放了的服務
#   - 根目錄有可執行的 backup.sh（平台每天以 root 執行、不帶參數，標準輸出就是備份）
#   - 內容安全政策（#114 P-06）：每個 /<服務>/ 的 handle_path 第一層恰好一行 header Content-Security-Policy[-Report-Only] "<政策>"，
#     政策只用例外表 csp_allow 列的指令與來源，csp_required 的指令都在、每個指令只寫一次；只回報只准在 csp_report_only_envs 列的環境
#     （正式環境只收強制的）。那一行與 handle @lobby 的一行以外，動到這個標頭的寫法一律不收（#146 資安審查）；站台設定不用 import
set -uo pipefail
(($# == 2)) || { echo "用法：check.sh <部署包目錄> <專案>"; exit 2; }
dir=$1 project=$2
# 平台的 edge 單元把 edge-caddy 固定在這個位址（edge.network 的動態分配只用 .128/25），平台約定也只信任它
EDGE_CADDY_IP=172.30.0.2
FIRST_UNIT=$project-memory-rush@.container # 平台照檔名順序換位子，這一款要排第一
[[ -d "$dir" ]] || { echo "$dir 不是目錄"; exit 2; }
bad=0
err() { echo "$1：$2"; bad=1; }
root=$(cd "$(dirname "$0")/../.." && pwd)
svc() { "$root/deploy/ci/services.sh" "$@"; }

# vals <檔> <段> <鍵>：印出該段裡這個鍵的每個值（一行一個）；同名的段出現多次都算。段名只去掉整行前後的空白（[ Service ] 不算 [Service]）；
# 鍵名前後與值開頭的空白照 systemd 去掉（Key = value 也算）。不是範本樣子的行另外擋（見 shape）。
vals() {
  awk -v sec="[$2]" -v key="$3" '
    FNR == 1 { cur = "" }
    /^[[:space:]]*[#;]/ { next }
    /^[[:space:]]*\[.*\][[:space:]]*$/ { cur = $0; gsub(/^[[:space:]]+|[[:space:]]+$/, "", cur); next }
    cur == sec { i = index($0, "="); if (i == 0) next; k = substr($0, 1, i - 1); v = substr($0, i + 1)
      gsub(/^[[:space:]]+|[[:space:]]+$/, "", k); sub(/^[[:space:]]+/, "", v); if (k == key) print v }
  ' "$1"
}
# 契約：單元只收範本（deploy/bundle/templates、game、services）產生的寫法（D-2026-12-10-B-01）。這支檢查自己讀單元檔，讀法和 quadlet、systemd
# 不一定一樣；只收範本的寫法，兩邊就不會讀出不同的東西。所以每一段只收範本用到的鍵、每個鍵的值有固定格式（一行一個值，有選項的只收範本用到的選項）、
# 只能出現一次的鍵只寫一次。要用新的鍵或新的寫法，就加在這張表，PR 說明為什麼安全。
# 名單外的鍵（PodmanArgs=、ExecStartPre=、AddHost= 這類）範本沒用到，一律不收。
P=$project
name_re="$P-[a-z0-9]+(-[a-z0-9]+)*(-%i)?" # 別名與容器名稱：專案開頭、小寫英數與連字號，展開符號只收結尾的 -%i
tok_re='[A-Za-z0-9_./-]+'                 # 指令的一個參數：不加引號、不含 %、$、反斜線
declare -A unit_secs=([container]="Unit Container Service Install" [network]="Network" [volume]="Volume")
declare -A val_re=(
  [container:Unit:Description]='^[^%\\]*(%i[^%\\]*)*$'
  [container:Unit:Requires]="^$P-[a-z0-9]+(-[a-z0-9]+)*\.service$"
  [container:Unit:After]="^$P-[a-z0-9]+(-[a-z0-9]+)*\.service$"
  [container:Container:ContainerName]="^$name_re$"
  [container:Container:DropCapability]='^ALL$'
  [container:Container:Entrypoint]='^/app/[a-z0-9]+(-[a-z0-9]+)*/[a-z0-9]+(-[a-z0-9]+)*$'
  [container:Container:Environment]="^[A-Z][A-Z0-9_]*=([^[:space:]\"'\\\\%\$]|%i)*\$"
  [container:Container:Exec]="^$tok_re( $tok_re)*$"
  [container:Container:HealthCmd]="^$tok_re( $tok_re)*$"
  [container:Container:HealthInterval]='^[0-9]+s$'
  [container:Container:HealthRetries]='^[0-9]+$'
  [container:Container:HealthStartPeriod]='^[0-9]+s$'
  [container:Container:HealthTimeout]='^[0-9]+s$'
  [container:Container:Image]='^[a-z0-9]([a-z0-9.-]*[a-z0-9])?(:[0-9]+)?(/[a-z0-9]+([._-][a-z0-9]+)*)+(:[A-Za-z0-9_][A-Za-z0-9_.-]*)?(@sha256:[0-9a-f]{64})?$'
  [container:Container:Network]="^[a-z0-9]+(-[a-z0-9]+)*\.network(:alias=$name_re(,alias=$name_re)*)?$"
  [container:Container:NetworkAlias]="^$name_re$"
  [container:Container:NoNewPrivileges]='^true$'
  [container:Container:Notify]='^healthy$'
  [container:Container:ReadOnly]='^true$'
  [container:Container:Secret]="^${P}_[A-Za-z0-9_]+,type=(env,target=[A-Z][A-Z0-9_]*|mount,target=[a-z0-9]+(_[a-z0-9]+)*)$"
  [container:Container:ShmSize]='^[0-9]+[kmg]$'
  [container:Container:StopTimeout]='^[0-9]+$'
  [container:Container:Volume]="^$P-[a-z0-9]+(-[a-z0-9]+)*\.volume:/[a-z0-9_]+(/[a-z0-9_]+)*$"
  [container:Service:CPUQuota]='^[0-9]+%$'
  [container:Service:MemoryMax]='^[0-9]+[KMG]$'
  [container:Service:RemainAfterExit]='^yes$'
  [container:Service:Restart]='^on-failure$'
  [container:Service:TimeoutStartSec]='^[0-9]+$'
  [container:Service:TimeoutStopSec]='^[0-9]+$'
  [container:Service:Type]='^oneshot$'
  [container:Install:WantedBy]='^default\.target$'
  [network:Network:Internal]='^true$'
  [network:Network:NetworkName]="^$P(-[a-z0-9]+)*$"
  [volume:Volume:VolumeName]="^$P(-[a-z0-9]+)*$"
)
multi_keys=" Environment Network Secret " # 可以寫好幾行的鍵（清單，podman 累加）；其他鍵只能出現一次
# 值不合格式時的說明（沒列的用通用的那句）。理由一律寫「範本就是這樣」，不寫別的寫法會造成什麼
declare -A val_hint=(
  [Secret]="一行一個秘密，整串是 ${P}_<名稱>,type=env,target=<變數> 或 ${P}_<名稱>,type=mount,target=<檔名>（/run/secrets/ 底下，小寫英數與底線）；平台建的 podman secret 叫 ${P}_<名稱>（名稱只有英數與底線，對應 Parameter Store 的 /$P/<名稱>）"
  [Environment]="一行一個 KEY=VALUE：鍵是大寫英數與底線，值不加引號、不含空白、反斜線與 \$，% 只收 %i"
  [Network]="只收 <網路>.network，選項只收 alias=，別名只收 $P-<小寫英數與連字號>[-%i]"
  [NetworkAlias]="別名只收 $P-<小寫英數與連字號>[-%i]"
  [ContainerName]="只收 $P-<小寫英數與連字號>[-%i]"
  [Volume]="只掛這個部署包裡的具名卷（$P-<名稱>.volume:<容器內路徑>），不帶選項"
  [Requires]="只收這個部署包裡的單元（$P-<名稱>.service），一行一個"
  [After]="只收這個部署包裡的單元（$P-<名稱>.service），一行一個"
)
# 有自己的卷的平台服務（驗收 d-backoffice-real BR12）：服務 → 容器內的掛載點。卷是 <專案>-x-<服務>.volume，只有那個服務自己的單元掛，
# 而且要掛（MR_STATE_DIR 指到掛載點）：營運後台的界線倒退標記放這裡，重啟、換位子都還在。要加別的服務就加一列，PR 說明為什麼安全
declare -A plat_volume=([backoffice]=/var/lib/backoffice)
# unit_stem <檔名>：範本產生的單元檔名才成功，並印出單元的主幹（容器名稱與別名照它取；專案自己的網路印空字串）。範本產生的只有這幾種：
#   <專案>.network、<專案>-db.volume、<專案>-db.container、<專案>-migrate.container、<專案>-memory-rush@.container、
#   <專案>-x-<服務>@.container（服務是 deploy/services.json 或 games/ 認得的 id）
#   <專案>-x-<服務>.volume（服務列在 plat_volume）
# 名稱照這張表決定，所以正式環境（arcade）的部署包也拿不到預備環境（arcade-next）的名稱。
unit_stem() {
  local n=$1 id k
  case "$n" in
    "$P.network") echo "" ;;
    "$P-db.volume" | "$P-db.container") echo db ;;
    "$P-migrate.container") echo migrate ;;
    "$P-memory-rush@.container") echo memory-rush ;;
    "$P"-x-*@.container)
      id=${n#"$P"-x-} id=${id%@.container}
      [[ "$id" =~ ^[a-z0-9]+(-[a-z0-9]+)*$ && "$id" != memory-rush ]] && k=$(svc kind "$id" 2>&1) && [[ "$k" == game || "$k" == platform ]] && echo "$id" ;;
    "$P"-x-*.volume)
      id=${n#"$P"-x-} id=${id%.volume}
      [[ -n "${plat_volume[$id]-}" ]] && echo "$id" ;;
    *) return 1 ;;
  esac
}
# lines <檔>：每一行設定印成「<段>\t<鍵>\t<值>」（註解與空行略過；段外的行段名是 -；沒有 = 的行整行當鍵；值開頭的空白照 systemd 去掉）
lines() {
  awk '
    /^[[:space:]]*[#;]/ || /^[[:space:]]*$/ { next }
    /^[[:space:]]*\[.*\][[:space:]]*$/ { cur = $0; gsub(/^[[:space:]]+|[[:space:]]+$/, "", cur); cur = substr(cur, 2, length(cur) - 2); next }
    { i = index($0, "="); k = (i ? substr($0, 1, i - 1) : $0); v = (i ? substr($0, i + 1) : ""); gsub(/^[[:space:]]+|[[:space:]]+$/, "", k); sub(/^[[:space:]]+/, "", v)
      print (cur == "" ? "-" : cur) "\t" k "\t" v }
  ' "$1"
}
# nets <單元>：每個 Network= 一行「<網路> <逐網路的別名，以逗號相連，沒有就是 ->」（Network=<網路>[:<選項>,…]，選項裡的 alias=<名稱>）
nets() {
  local v name opts al o x
  while IFS= read -r v; do
    name=${v%%:*} al=''
    if [[ "$v" == *:* ]]; then
      opts=${v#*:}
      IFS=, read -r -a o <<<"$opts"
      for x in "${o[@]}"; do [[ "$x" == alias=* ]] && al+="${al:+,}${x#alias=}"; done
    fi
    echo "$name ${al:--}"
  done < <(vals "$1" Container Network)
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
      err "$n" "/$g/ 的內容安全政策有例外表沒有的指令 $name：要加例外先在 check.sh 的 csp_allow 加一列並寫理由"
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
  # 檔名只收範本產生的那幾種（unit_stem）；資料夾一律不收：範本不產生 drop-in
  if [[ -d "$f" ]]; then
    err "quadlet/$n" "quadlet/ 裡不放資料夾：範本不產生 drop-in（<單元檔>.d/ 這類），單元的設定只寫在單元檔裡"
  elif ! unit_stem "$n" >/dev/null; then
    err "quadlet/$n" "單元檔名要照固定格式：只收範本產生的 $project.network、$project-db.volume、$project-db.container、$project-migrate.container、$project-memory-rush@.container、$project-x-<服務>@.container、$project-x-<服務>.volume（有自己的卷的平台服務）（不收以「-」結尾的截名與別的種類）"
  fi
done
# 每一行的原文要是範本的樣子：空行、行首的 # 或 ; 註解、一行一個段名（整行等於 [Unit] 這類，不帶空白）、
# 或「鍵=值」（行首不加空白、鍵只有英文字母、整行不含控制字元）；同一個段在一個檔裡只出現一次。只收範本的樣子，這支檢查和 quadlet、systemd 就讀出同一個東西
# 控制字元另外照位元組數（tab 與換行以外，NUL 也算）：不同平台的 awk 對 NUL 的處理不一樣
while IFS= read -r x; do
  (($(LC_ALL=C tr -d '\000-\010\013-\037\177' <"$x" | wc -c) == $(wc -c <"$x"))) || err "${x#"$dir/"}" "含控制字元（tab 與換行以外，NUL 也算）：範本不用"
  while IFS=$'\t' read -r ln why; do err "${x#"$dir/"}" "第 $ln 行$why"; done < <(LC_ALL=C awk '
    /^$/ || /^[#;]/ { next }
    /^\[(Unit|Container|Service|Install|Network|Volume)\]$/ { if (seen[$0]++) print FNR "\t" $0 " 重複了：一個段在一個檔裡只寫一次"; next }
    /^[A-Za-z]+=/ && !/[[:cntrl:]]/ { next }
    { print FNR "\t不是範本產生的樣子：段名一行一個、整行是 [段]；設定寫成「鍵=值」，行首不加空白、不含控制字元（tab、換頁這類）" }
  ' "$x")
done < <(find "$dir/quadlet" -type f | sort)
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
  grep -qE '^[^#]*MR_TEST_SERVER_SEED' "$f" && err "$n" "不得帶固定伺服器種子（MR_TEST_SERVER_SEED）：知道它就知道每一局的結果，只給本機的 L4"
done

# 每一段只收範本用到的鍵、每個值照固定格式、只能出現一次的鍵只寫一次（契約見 val_re 上面）
declare -A seen
for f in "$dir"/quadlet/*; do
  [[ -f "$f" ]] || continue
  t=${f##*.}
  { [[ -n "${unit_secs[$t]-}" ]] && unit_stem "${f##*/}" >/dev/null; } || continue # 檔名或種類不對，上面已經擋
  seen=()
  envkeys=' '
  xn=${f#"$dir/"}
  while IFS=$'\t' read -r sec k v; do
    if [[ "$sec" == - ]]; then
      err "$xn" "段外的設定（第一個 [段] 之前的 $k）不收"
    elif [[ " ${unit_secs[$t]} " != *" $sec "* ]]; then
      err "$xn" "[$sec] 這一段 .$t 不收（只收 ${unit_secs[$t]}）"
    elif [[ -z "${val_re[$t:$sec:$k]+x}" ]]; then
      err "$xn" "$k= 不在 .$t 的 [$sec] 白名單：範本沒用到；真的要用就加進 check.sh 的 val_re，PR 說明為什麼安全"
    else
      [[ "$v" =~ ${val_re[$t:$sec:$k]} ]] || err "$xn" "$k=$v：不是範本產生的寫法；${val_hint[$k]:-格式見 check.sh 的 val_re}"
      if [[ " $multi_keys " != *" $k "* ]]; then
        c=${seen[$sec:$k]:-0}
        seen[$sec:$k]=$((c + 1))
        ((c == 0)) || err "$xn" "$k= 只能有一個：範本只寫一行"
      elif [[ "$k" == Environment ]]; then
        ek=${v%%=*}
        [[ "$envkeys" != *" $ek "* ]] || err "$xn" "Environment=$ek 只能設一次：範本只寫一行"
        envkeys+="$ek "
      fi
    fi
  done < <(lines "$f")
done
# 網路與卷的名稱等於檔名（範本就是這樣）
for f in "$dir"/quadlet/*.network "$dir"/quadlet/*.volume; do
  n=${f##*/}
  case "$n" in *.network) sec=Network k=NetworkName what=網路 ;; *) sec=Volume k=VolumeName what=資料卷 ;; esac
  nm=$(vals "$f" "$sec" "$k" | tail -n 1)
  [[ "$nm" == "${n%.*}" ]] || err "$n" "$k=${nm:-沒設}：要等於檔名 ${n%.*}（範本產生的${what}名稱就是檔名）"
done

aliases=() # 對外範本單元在 edge.network 上的別名，%i 換成 a、b
games=()   # 對外範本單元對應的服務（<專案>-[x-]<id>@.container：遊戲與平台服務），站台設定要把它掛在 /<id>/
bundle_nets=" edge.network " # 單元可以加入的網路：平台的 edge 與這個部署包裡的 .network
for f in "$dir"/quadlet/*.network; do [[ -f "$f" ]] && bundle_nets+="${f##*/} "; done
# 行尾反斜線接續與 CRLF 換行：範本都不用
while IFS= read -r f; do err "${f#"$dir/"}" "不用行尾反斜線接續（範本不用）"; done < <(grep -rlE '\\[[:space:]]*$' "$dir/quadlet")
while IFS= read -r f; do err "${f#"$dir/"}" "不用 CRLF 換行（Windows 的換行；範本用 LF）"; done < <(grep -rl $'\r' "$dir/quadlet")
for f in "$dir"/quadlet/*.container; do
  n=${f##*/}
  [[ -n "$(vals "$f" Service MemoryMax)" ]] || err "$n" "[Service] 要設 MemoryMax（每個容器有記憶體上限，驗收 E2）"
  [[ -n "$(vals "$f" Service CPUQuota)" ]] || err "$n" "[Service] 要設 CPUQuota（每個容器有 CPU 上限，驗收 E2）"
  nl=$(nets "$f")
  # 名稱照單元檔名決定（範本就是這樣）：容器名稱是 <專案>-<主幹>（範本單元加 -%i）；edge 上的別名是 <專案>-<主幹>-%i；
  # 專案自己的網路上不帶別名；NetworkAlias= 只給非範本單元，等於 <專案>-<主幹>。
  # 同一條網路只加入一次、同一個變數只拿一個秘密；資料庫以外的容器都有 ReadOnly、NoNewPrivileges、DropCapability
  if st=$(unit_stem "$n"); then
    sfx=''
    [[ "$n" == *@.container ]] && sfx=-%i
    while IFS= read -r a; do
      [[ "$a" == "$P-$st$sfx" ]] || err "$n" "ContainerName=$a：容器名稱照單元檔名，要是 $P-$st$sfx（範本產生的就是這樣）"
    done < <(vals "$f" Container ContainerName)
    while IFS= read -r a; do
      [[ -z "$a" ]] && continue
      [[ -z "$sfx" && "$a" == "$P-$st" ]] || err "$n" "NetworkAlias=$a：別名照單元檔名，只有非範本單元能寫，而且要是 $P-$st"
    done < <(vals "$f" Container NetworkAlias)
    seen_net=' '
    while read -r net al; do
      [[ -n "$net" ]] || continue
      [[ "$seen_net" != *" $net "* ]] || err "$n" "Network=$net 寫了兩次：一條網路只加入一次"
      seen_net+="$net "
      [[ "$al" != - ]] || continue
      case "$net" in
        edge.network) ok="$P-$st-%i" ;;
        *) ok='' ;;
      esac
      IFS=, read -r -a as <<<"$al"
      for a in "${as[@]}"; do
        [[ " $ok " == *" $a "* ]] || err "$n" "$net 上的別名 $a：別名照單元檔名，這條網路上只收 ${ok:-（不帶別名）}（範本產生的就是這樣）"
      done
    done <<<"$nl"
    dup=$(vals "$f" Container Secret | sed -n 's/.*,target=//p' | sort | uniq -d | tr '\n' ' ')
    [[ -z "$dup" ]] || err "$n" "Secret= 的 target 重複（$dup）：一個變數只拿一個秘密"
    if [[ "$n" != "$P-db.container" ]]; then
      for kv in ReadOnly=true NoNewPrivileges=true DropCapability=ALL; do
        [[ "$(vals "$f" Container "${kv%%=*}")" == "${kv#*=}" ]] || err "$n" "[Container] 要有 $kv（範本的每個容器都有，只有資料庫沒有）"
      done
    fi
  fi
  # 寫法照上面的值格式；這裡核對指到的東西在這個部署包裡：
  # Network= 只能是 edge 或這個部署包裡的網路；[Unit] 的相依只拉這個部署包裡的單元；Volume= 只掛這個部署包裡的具名卷
  while IFS= read -r v; do
    [[ " $bundle_nets " == *" ${v%%:*} "* ]] ||
      err "$n" "Network=$v：只能加入 edge.network 或這個部署包裡的網路（不用 host、container:、ns: 這類共用別人網路空間的寫法）"
  done < <(vals "$f" Container Network)
  for k in Requires After; do
    while IFS= read -r v; do
      [[ -f "$dir/quadlet/${v%.service}.container" ]] || err "$n" "$k=$v：只收這個部署包裡的單元（對到 quadlet/ 裡的 .container），不拉主機上別的單元"
    done < <(vals "$f" Unit "$k")
  done
  while IFS= read -r v; do
    [[ -f "$dir/quadlet/${v%%:*}" ]] || err "$n" "Volume=$v：只掛這個部署包裡的具名卷（$project-<名稱>.volume:<容器內路徑>），不掛主機路徑"
  done < <(vals "$f" Container Volume)
  if [[ -n "$(vals "$f" Container NetworkAlias)" ]] && awk '$2 != "-" { f = 1 } END { exit !f }' <<<"$nl"; then
    err "$n" "NetworkAlias= 和 Network=…:alias= 不能並用：範本只用 Network=…:alias="
  fi
  envs=$(vals "$f" Container Environment)
  adm=$(sed -n 's/^MR_ADMIN_ADDR=//p' <<<"$envs" | tail -n 1)
  [[ -z "$adm" || "$adm" == 127.0.0.1:* ]] ||
    err "$n" "管理埠 MR_ADMIN_ADDR 只綁 127.0.0.1（/metrics、/debug/pprof 只給容器內，不上任何網路），目前是：$adm"
  # 不開內部端點（MR_ADDR、MR_ADMIN_ADDR 以外的 MR_<X>_ADDR）：平台服務不呼叫遊戲（D-2026-12-10-B-01 丙）
  while IFS='=' read -r k v; do
    [[ "$k" =~ ^MR_[A-Z0-9_]+_ADDR$ && "$k" != MR_ADMIN_ADDR ]] || continue
    err "$n" "$k=$v：不開內部端點（範本只有 MR_ADDR 與 MR_ADMIN_ADDR）"
  done <<<"$envs"
  # 拿資料庫連線字串的容器只接受 SCRAM 驗證：冒名的資料庫要求明文或 MD5 密碼、或不驗證直接放行，連線都在送出密碼之前中止。
  # 照秘密判斷、不照容器種類：伺服器另外寫死在程式裡，遷移工具（goose）只靠這個環境變數，之後新加的容器也照這條
  if vals "$f" Container Secret | grep -qi "^${P}_database_url,"; then # 不分大小寫，同平台服務權杖那條
    rq=$(sed -n 's/^PGREQUIREAUTH=//p' <<<"$envs" | tail -n 1)
    [[ "$rq" == scram-sha-256 ]] ||
      err "$n" "拿資料庫連線字串（${P}_database_url）的容器要設 Environment=PGREQUIREAUTH=scram-sha-256（只接受 SCRAM 驗證，冒名的資料庫要不到密碼），目前是：${rq:-沒設}"
  fi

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

  if awk '$1 == "edge.network" { f = 1 } END { exit !f }' <<<"$nl"; then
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
    mapfile -t al < <(awk '$1 == "edge.network" && $2 != "-" { print $2 }' <<<"$nl" | tr ',' '\n')
    ((${#al[@]})) ||
      err "$n" "對外服務的別名要寫在 Network=edge.network:alias=<名稱> 上（範本就是這樣；edge-caddy 用它找上游）"
    for a in "${al[@]}"; do aliases+=("${a//%i/a}" "${a//%i/b}"); done
    tp=$(vals "$f" Container Environment | sed -n "s/^MR_TRUSTED_PROXIES=//p" | tail -n 1)
    [[ "$tp" == "$EDGE_CADDY_IP" ]] ||
      err "$n" "MR_TRUSTED_PROXIES 要是 edge-caddy 的固定位址 $EDGE_CADDY_IP（只收位址，驗收 E4），目前是：${tp:-沒設}"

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

# 這個專案是哪個環境：平台服務放不放、預備環境的部署版本格式、MR_STAGE、依環境的設定都照它核對。
# 不知道（不認得的專案）就擋下：當成空字串略過，那幾條檢查就安靜放行了（B 顆快審）
if ! env_now=$(svc env-of "$project" 2>&1); then
  err "$project" "不知道這個專案是哪個環境（$env_now）：依環境的檢查（平台服務、部署版本的格式、MR_STAGE、依環境的設定）無從核對"
  env_now=''
fi
# 每個單元是哪個服務（unit_of，遊戲與平台服務的範本單元才有），以及依環境的設定給它哪幾行（unit_want，per-env.sh lines）
declare -A unit_of=() unit_want=() unit_kind=()
for f in "$dir"/quadlet/*.container; do
  n=${f##*/}
  [[ "$n" == "$project"-*@.container ]] || continue
  id=${n#"$project"-}
  id=${id#x-}
  id=${id%@.container}
  k=$(svc kind "$id" 2>&1) || continue
  [[ "$k" == game || "$k" == platform ]] || continue
  unit_of[$n]=$id unit_kind[$n]=$k
  [[ -n "$env_now" ]] || continue
  if ! unit_want[$n]=$("$root/deploy/bundle/per-env.sh" lines "$env_now" "$id" "$project" 2>&1); then
    err "$n" "讀不到 $id 在 $env_now 的依環境設定：${unit_want[$n]}"
    unit_want[$n]=''
  fi
done
# wanted <單元檔名> <整行>：依環境的設定給這個單元的行裡有這一行
# 範本本來就有的秘密（L-1301）：單元的 Secret= 只能是依環境的設定給它的，或這張表列給它的角色的；名字取成什麼都一樣。
# 角色：db、migrate、memory-rush 照單元檔名；game 是 x-<遊戲>@ 的遊戲單元；平台服務與其他單元沒有（只收表給的）。
# 範本多了秘密就要改這張表，PR 說明為什麼安全
declare -A tmpl_secrets=(
  [db]="${project}_db_password,type=env,target=POSTGRES_PASSWORD"
  [migrate]="${project}_database_url,type=env,target=GOOSE_DBSTRING"
  [memory-rush]="${project}_jwt_secret,type=env,target=MR_JWT_SECRET
${project}_database_url,type=env,target=MR_DATABASE_URL"
  [game]="${project}_jwt_secret,type=env,target=MR_JWT_SECRET"
)
unit_role() {
  local r=${1#"$project"-}
  r=${r%.container}
  case "$r" in
  db | migrate) echo "$r" ;;
  memory-rush@) echo memory-rush ;;
  x-*@) [[ "${unit_kind[$1]-}" == game ]] && echo game || echo none ;;
  *) echo none ;;
  esac
}
wanted() { [[ -n "${unit_want[$1]-}" ]] && grep -qxF -- "$2" <<<"${unit_want[$1]}"; }

# 平台服務（D-2026-12-10-B-01 丙：平台服務不呼叫遊戲）。服務清單照 deploy/services.json，規則照下面兩張表：
#   - 任何單元（含那個服務自己的）：不拿平台服務的權杖（秘密名稱 <專案>_<服務>_token 不分大小寫，或 target 是 MR_<服務>_…），不寫 MR_<服務>_… 變數
#     （依環境的設定給這個單元的變數除外：表上的每一列都經過審查）
#   - 平台服務自己的單元：只放進 envs 列了的環境；只加入 edge.network；不收 plat_unit_none 列的鍵；秘密只掛表上給它的；
#     Environment 只收 plat_env 列的鍵與依環境的設定給它的變數、值不含 ://（秘密照下面依環境設定段的允許清單）；Image 和 <專案>-memory-rush@.container 的一樣（專案的映像）；
#     Entrypoint 是 /app/<服務>/server。範本就是這樣；要放寬就改這幾張表，PR 說明為什麼安全
declare -A plat_env=(
  [gm]="MR_ADDR MR_SHUTDOWN_TIMEOUT_MS MR_TRUSTED_PROXIES GOMEMLIMIT MR_STAGE"
  [backoffice]="MR_ADDR MR_SHUTDOWN_TIMEOUT_MS MR_TRUSTED_PROXIES GOMEMLIMIT MR_STAGE MR_BUILD_VERSION MR_STATE_DIR"
)
# Secret= 與 Volume= 各有自己的檢查（秘密：依環境設定段的允許清單；卷：plat_volume），不在這張「一律不收」的表裡
plat_unit_none="Container:Exec Unit:Requires Unit:After"
if ! pids=$(svc ids 2>&1); then
  err "deploy/services.json" "讀不到平台服務清單：$pids"
  pids=''
fi
for pc in $pids; do
  tok="${project}_${pc//-/_}_token"
  pcu=${pc^^}
  pcu=${pcu//-/_}
  own="$project-x-$pc@.container"
  for f in "$dir"/quadlet/*.container; do
    n=${f##*/}
    while IFS= read -r v; do
      read -r -a items <<<"$v" # 照空白拆開，同一行裡的每一個都算
      for s in "${items[@]}"; do
        t='' sn=${s%%,*}
        [[ ",$s," =~ ,target=([^,]*), ]] && t=${BASH_REMATCH[1]}
        [[ "${sn,,}" != "${tok,,}" && ! "${t^^}" =~ ^MR_${pcu}_ ]] || err "$n" "Secret=$s：不給平台服務 $pc 的權杖（範本不產生）"
      done
    done < <(vals "$f" Container Secret)
    while IFS='=' read -r k v; do
      [[ "${k^^}" =~ ^MR_${pcu}_ ]] || continue
      wanted "$n" "Environment=$k=$v" && continue
      err "$n" "$k=$v：不給平台服務 $pc 的變數（範本不寫 MR_${pcu}_…，只收依環境的設定 deploy/bundle/secrets.tsv、vars.tsv 給這個單元的）"
    done < <(vals "$f" Container Environment)
    while IFS= read -r v; do
      [[ "$n" != "$own" && "${v%%:*}" == "$project-x-$pc.volume" ]] && err "$n" "Volume=$v：平台服務 $pc 的卷只給它自己的單元掛"
    done < <(vals "$f" Container Volume)
  done
  f="$dir/quadlet/$own"
  [[ -f "$f" ]] || continue
  envs=$(svc envs "$pc" 2>&1) || envs=''
  [[ -n "$env_now" && " $envs " == *" $env_now "* ]] ||
    err "$own" "$pc 不放進 ${env_now:-$project 這個} 環境（deploy/services.json 的 envs 是「$envs」）"
  while IFS= read -r v; do
    [[ "${v%%:*}" == edge.network ]] || err "$own" "Network=$v：平台服務的單元只加入 edge.network（範本就是這樣）"
  done < <(vals "$f" Container Network)
  for sk in $plat_unit_none; do
    [[ -z "$(vals "$f" "${sk%%:*}" "${sk#*:}")" ]] || err "$own" "平台服務的單元不收 ${sk#*:}=（範本沒有）"
  done
  # 卷（plat_volume）：列了的服務只掛自己的卷、而且要掛，MR_STATE_DIR 指到掛載點；沒列的服務不收 Volume=
  want_vol=''
  [[ -n "${plat_volume[$pc]-}" ]] && want_vol="$project-x-$pc.volume:${plat_volume[$pc]}"
  while IFS= read -r v; do
    [[ -n "$want_vol" ]] || { err "$own" "平台服務的單元不收 Volume=（範本沒有；有自己的卷的服務列在 check.sh 的 plat_volume）"; continue; }
    [[ "$v" == "$want_vol" ]] || err "$own" "Volume=$v：平台服務的單元只掛自己的卷（$want_vol）"
  done < <(vals "$f" Container Volume)
  if [[ -n "$want_vol" ]]; then
    [[ "$(vals "$f" Container Volume)" == "$want_vol" ]] || err "$own" "要掛自己的卷 Volume=$want_vol（狀態放這裡，重啟才還在；範本就是這樣）"
    [[ -f "$dir/quadlet/$project-x-$pc.volume" ]] || err "$own" "部署包裡要有 $project-x-$pc.volume（範本跟著 $pc 一起放）"
    [[ "$(vals "$f" Container Environment | grep '^MR_STATE_DIR=' | tail -n 1)" == "MR_STATE_DIR=${plat_volume[$pc]}" ]] ||
      err "$own" "要有 Environment=MR_STATE_DIR=${plat_volume[$pc]}（指到卷的掛載點，範本就是這樣）"
  fi
  while IFS='=' read -r k v; do
    wanted "$own" "Environment=$k=$v" && continue
    [[ " ${plat_env[$pc]-} " == *" $k "* ]] || err "$own" "Environment=$k=$v：平台服務的單元只收範本的環境變數（${plat_env[$pc]:-沒有}）與依環境的設定給它的變數"
    [[ "$v" != *://* ]] || err "$own" "Environment=$k=$v：平台服務的單元不帶網址（範本沒有）"
  done < <(vals "$f" Container Environment)
  img=$(vals "$f" Container Image | tail -n 1) ref=''
  [[ -f "$dir/quadlet/$FIRST_UNIT" ]] && ref=$(vals "$dir/quadlet/$FIRST_UNIT" Container Image | tail -n 1)
  [[ -n "$ref" && "$img" == "$ref" ]] || err "$own" "Image=$img：平台服務的單元用專案的映像（和 $FIRST_UNIT 的 Image 一樣，範本就是這樣）"
  ep=$(vals "$f" Container Entrypoint | tail -n 1)
  [[ "$ep" == "/app/$pc/server" ]] || err "$own" "Entrypoint=$ep：平台服務的單元要是 /app/$pc/server（範本就是這樣）"
done

# 環境與部署版本（裁決 D-2026-12-11-D-01：預備站的營運後台把部署版本當成唯一允許的版本，遊戲回報同一個值）：
#   - 遊戲的範本單元與 build_units 列的平台服務的單元帶 MR_BUILD_VERSION，值是自己 Image 的標籤（build.sh 的 __BUILD__）；其他單元不帶
#   - stage_units 列的平台服務的單元帶 MR_STAGE，值是這個專案的環境（services.sh env-of：next 或 prod）；其他單元只帶 vars.tsv 給的。
#     營運後台靠它選模式：正式環境寫成 next 就會在 ADR-0006 決策 5 之前去連遊戲，預備環境漏寫就一直是示範資料；
#     GM 後台靠它決定收不收真的東西：正式環境寫成 next 就收得下正式帳號與接遊戲，預備環境漏寫就帶著那些設定起不來
build_units=" backoffice " stage_units=" backoffice gm "
for f in "$dir"/quadlet/*.container; do
  n=${f##*/}
  id=${n#"$project"-}
  id=${id#x-}
  id=${id%@.container}
  want_build='' want_stage=''
  if [[ "$n" == *@.container ]]; then
    kind=$(svc kind "$id" 2>&1) || kind=''
    [[ "$kind" == game || ("$kind" == platform && "$build_units" == *" $id "*) ]] && want_build=1
    [[ "$kind" == platform && "$stage_units" == *" $id "* ]] && want_stage=1
  fi
  img=$(vals "$f" Container Image | tail -n 1) tag=''
  last=${img##*/}
  ref=${last%%@*}
  [[ "$ref" == *:* ]] && tag=${ref##*:}
  envs=$(vals "$f" Container Environment)
  bv=$(sed -n 's/^MR_BUILD_VERSION=//p' <<<"$envs")
  if [[ -n "$want_build" ]]; then
    [[ -n "$tag" && "$bv" == "$tag" ]] ||
      err "$n" "MR_BUILD_VERSION=${bv:-（沒設）}：要等於映像的標籤「${tag:-（映像沒有標籤）}」（服務回報的部署版本，營運後台拿它當允許的版本）"
    # 預備環境：營運後台把它當成唯一允許的版本，格式不合就不啟動（D-01）；打包時就擋，不等部署上去才發現
    [[ "$env_now" != next || "$bv" =~ ^sha-[0-9a-f]{7}$ ]] ||
      err "$n" "MR_BUILD_VERSION=${bv:-（沒設）}：預備環境的部署版本要是 sha- 加 7 位十六進位（營運後台照這個格式核對，不合就不啟動）"
  elif [[ -n "$bv" ]]; then
    err "$n" "MR_BUILD_VERSION=$bv：範本只給遊戲與${build_units}的範本單元"
  fi
  st=$(sed -n 's/^MR_STAGE=//p' <<<"$envs")
  if [[ -n "$want_stage" ]]; then
    [[ -n "$env_now" && "$st" == "$env_now" ]] ||
      err "$n" "MR_STAGE=${st:-（沒設）}：要是這個專案的環境「${env_now:-（不知道）}」（後台靠它選跑法：示範或正式、唯讀或寫入）"
  elif [[ -n "$st" ]] && ! wanted "$n" "Environment=MR_STAGE=$st"; then
    err "$n" "MR_STAGE=$st：範本只給${stage_units}的單元，其他服務只帶 deploy/bundle/vars.tsv 給它的"
  fi
done

# 依環境的設定（deploy/bundle/secrets.tsv、vars.tsv；build.sh 把範本的 __PER_ENV__ 換成表上給這個服務在這個環境的行）：
#   - 表上給這個單元的每一行（Secret=、Environment=）恰好一次
#   - 表上列給這個服務、但不是這個環境的秘密與變數不在（正式包拿不到只給預備的秘密，也不開只給預備的監聽）
#   - 每個單元的 Secret= 只能是表給它的，或 tmpl_secrets 列給它的角色的（允許清單，L-1301）：名字、大小寫、選項順序怎麼換都一樣；
#     只給別的環境的那一個，訊息會說表上只給哪個環境
#   - _PORT 結尾的變數（內部監聽與連別人的監聽）只來自 vars.tsv：哪個單元都一樣，連資料庫與遷移的單元也是；
#     表本身不收正式環境的任何列（per-env.sh，ADR-0006 決策 5）
for f in "$dir"/quadlet/*.container; do
  n=${f##*/}
  id=${unit_of[$n]-}
  while IFS= read -r w; do
    [[ -n "$w" ]] || continue
    k=${w%%=*} v=${w#*=}
    c=$(vals "$f" Container "$k" | grep -cxF -- "$v")
    ((c == 1)) || err "$n" "$w：依環境的設定（deploy/bundle/secrets.tsv、vars.tsv）列給 $id 在 $env_now 的這一行要恰好一次（現在 $c 次）"
  done <<<"${unit_want[$n]-}"
  keys=''
  if [[ -n "$id" && -n "$env_now" ]] && ! keys=$("$root/deploy/bundle/per-env.sh" keys "$id" 2>&1); then
    err "$n" "讀不到依環境的設定：$keys"
    keys=''
  fi
  role=$(unit_role "$n")
  while IFS= read -r v; do
    wanted "$n" "Secret=$v" && continue
    [[ -n "$v" ]] && grep -qxF -- "$v" <<<"${tmpl_secrets[$role]-}" && continue # 空字串會對到空清單的那一行（第二道，格式檢查先擋）
    hint=''
    while IFS=$'\t' read -r re rk rn; do
      [[ "$rk" == secret && -n "$re" && "$re" != "$env_now" && "$v" == "${project}_$rn,"* ]] && hint+="；表上只給 $id 在 $re 掛"
    done <<<"$keys"
    err "$n" "Secret=$v：秘密只掛依環境的設定（deploy/bundle/secrets.tsv）給${id:+ $id}${env_now:+ 在 $env_now}的，或範本本來就有的（check.sh 的 tmpl_secrets，這個單元是 $role）$hint"
  done < <(vals "$f" Container Secret)
  while IFS='=' read -r k v; do
    [[ ! "${k^^}" =~ ^MR_OPS_KEY($|_) ]] ||
      err "$n" "$k=…：營運金鑰只經 Secret= 掛（deploy/bundle/secrets.tsv），不寫成 Environment="
    [[ ! "${k^^}" =~ ^MR_DRILL_KEY($|_) ]] ||
      err "$n" "$k=…：演練憑證只經 Secret= 掛（deploy/bundle/secrets.tsv），不寫成 Environment="
  done < <(vals "$f" Container Environment)
  while IFS='=' read -r k v; do
    [[ "$k" =~ ^MR_[A-Z0-9_]+_PORT$ ]] || continue
    wanted "$n" "Environment=$k=$v" ||
      err "$n" "$k=$v：內部監聽與連別人監聽的埠只來自 deploy/bundle/vars.tsv（表上沒有給${id:+ $id}${env_now:+ 在 $env_now}的這一個；正式環境一律不給，ADR-0006 決策 5）"
  done < <(vals "$f" Container Environment)
  # 只給別的環境的變數不在（秘密已由上面的允許清單擋下）
  while IFS=$'\t' read -r re rk rn; do
    [[ -n "$re" && "$re" != "$env_now" && "$rk" != secret ]] || continue
    while IFS= read -r v; do
      [[ "$v" == "$rn="* ]] && ! wanted "$n" "Environment=$v" && err "$n" "Environment=$v：$rn 是表上只給 $id 在 $re 的變數（deploy/bundle/secrets.tsv、vars.tsv）"
    done < <(vals "$f" Container Environment)
  done <<<"$keys"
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
    ((ok)) || err "$n" "上游 $up 對不上任何對外範本單元在 edge.network 上的別名（實例 a、b）"
  done < <(sed -n 's/^[^#]*reverse_proxy[[:space:]]//p' <<<"$stripped" | tr ' ' '\n' | grep -E '^[a-z0-9.-]+:[0-9]+$' | sort -u)
done

[[ -x "$dir/backup.sh" ]] || err "$dir" "根目錄沒有可執行的 backup.sh（平台每天執行它、把標準輸出存成資料庫備份）"

if ((bad)); then
  echo "部署包檢查：有不合的項目（$dir）"
  exit 1
fi
echo "部署包檢查：$dir 的 ${#files[@]} 個檔都合平台約定"
