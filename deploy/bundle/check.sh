#!/usr/bin/env bash
# 部署包檢查（驗收 E2 的「每個容器有記憶體與 CPU 上限」與交接 02 的平台約定）：deploy/bundle/check.sh <部署包目錄> <專案>
# 逐條檢查、全部列出才結束；任何一條不合就結束碼 1。build.sh 產生後會先跑這支，不合就不打包。
#   - 版面照平台的 tenant-deploy（aws-infra 的 infra/host/platform/tenant-deploy、docs/host-platform.md「專案的約定」）：
#     根目錄只有 quadlet/、site.caddy、backup.sh、hourly.sh；quadlet/ 一定要有，裡面每個檔名以「<專案>-」或「<專案>.」開頭；
#     哪裡都不能有隱藏檔（macOS 打包夾帶的 ._<檔名>）與符號連結
#   - 不寫 PublishPort；不開測試模式
#   - 每個容器的 [Service] 有 MemoryMax 與 CPUQuota；映像帶標籤或摘要、不用 latest
#   - 單元的 drop-in（quadlet/<單元檔>.d/*.conf）和單元一起看：下面每一條都把兩者合起來檢查；drop-in 資料夾要對得上單元檔、裡面只放 .conf
#   - 掛 edge.network 的只能是範本單元（a/b 位子），且有 HealthCmd、Notify=healthy、別名寫在 Network=edge.network:alias=<名稱> 上，
#     StopTimeout 大於伺服器的關機總期限（MR_SHUTDOWN_TIMEOUT_MS，預設 120 秒），systemd 的 TimeoutStopSec 又大於 StopTimeout
#   - 別款的單元檔（<專案>-x-<遊戲>@.container）排在搶記憶體後面：平台照檔名順序換位子，有一款起不來就停在那裡
#   - 對外服務的 MR_TRUSTED_PROXIES 是 edge-caddy 的固定位址（只收位址，驗收 E4）
#   - 本專案映像（Entrypoint 在 /app/ 底下）沒有 shell：HealthCmd 要寫成「CMD /app/…」（podman 唯一直接執行的寫法）
#   - 專案自己的網路 Internal=true（資料庫只在內部網路）
#   - 不用 NetworkAlias= 和 Network=…:alias= 並用（podman 會丟掉後者）；管理埠 MR_ADMIN_ADDR 只綁 127.0.0.1
#   - 契約：單元只收範本（build.sh 從 templates/、services/、peer/ 產生）會產生的寫法，其他一律擋（D-2026-12-10-B-01）：
#     每一行是範本的樣子（段名整行是 [段]、一個段在一個檔裡只寫一次；設定是行首不加空白、不含控制字元的「鍵=值」）；
#     單元檔名只收範本產生的那幾種（unit_stem），drop-in 只給範本單元、每個資料夾恰好一個 <專案>-<平台服務>.conf；
#     每一段只收範本用到的鍵，每個鍵的值有固定格式、一行一個值，有選項的鍵只收範本用到的選項，
#     只能出現一次的鍵（單元與它的 drop-in 合起來）只寫一次，同一條網路只加入一次、同一個變數只拿一個秘密；
#     名稱只收固定字元，容器名稱與別名照單元檔名決定；資料庫以外的容器都有 ReadOnly=true、NoNewPrivileges=true、DropCapability=ALL。
#     格式表是下面的 val_re；要用新的寫法就加在那裡，PR 說明為什麼安全。
#     另外核對指到的東西在這個部署包裡：Network= 只能是 edge.network 或部署包裡的網路，Volume= 只掛部署包裡的具名卷，Requires=、After= 只拉部署包裡的單元，
#     NetworkName=、VolumeName= 等於檔名。鍵名前後的空白照 systemd 去掉再比對；不用行尾反斜線接續、不用 CRLF
#   - 範圍：這支檢查防的是本 repo 的部署包寫錯；同主機的其他專案能做的事不在它的範圍，根治在主機平台（#114 P-26）
#   - 平台服務的私有網路 <專案>-<服務>-net.network（deploy/README.md「平台服務」）：加入它的單元恰好是拿權杖 <專案>_<服務>_token 的單元，
#     而且只有服務自己和它呼叫的遊戲（deploy/services.json 的 calls）；
#     內部端點（MR_<X>_ADDR，MR_ADDR 與 MR_ADMIN_ADDR 以外）只綁自己位子在私有網路上的名稱（含 %i），不綁 0.0.0.0、共用的名稱或 edge 上的名稱
#     私有網路是固定網段 Subnet=（10.250.0.0/16 裡，等於 deploy/services.json 的 peer_subnets），這個環境要在服務的 envs 裡（不靠 build.sh，照宣告自己擋）；
#     加入的單元都拿 MR_<服務>_PEER_NET=<網段>；網路上除了服務自己還要有它呼叫的遊戲；
#     呼叫方的網址（MR_<服務>_<遊戲>_URL）整串是 http://<私有網路上兩個位子共用的名稱>:<埠>；
#     私有網路上的別名不出現在任何別的網路上（查名稱會把每條網路的結果合在一起；比對時不分大小寫、不計尾端的點、%i 展開成 a、b）
#   - 沒有私有網路的部署包（正式環境、呼叫的遊戲沒放）：任何單元都不帶平台服務的權杖、網址、網段與內部端點（服務清單照 deploy/services.json）
#   - 站台設定：每個 reverse_proxy（含一行寫法）恰好一行 header_up X-Real-IP {client_ip}、不改寫 Host；每款掛在 /<遊戲>/（/<遊戲> 用 308 補斜線並保留查詢字串、
#     handle_path 剝前綴），底下 WebSocket 那段健康看 /healthz、其餘那段看 /readyz；位子的 cookie 叫 <遊戲>_slot；
#     /metrics、/debug 在根目錄與每款的前綴底下都擋（不分大小寫的正則，實際比對一組路徑）；上游名稱對得上對外範本單元的別名（實例 a、b）
#   - 根目錄是大廳：@lobby 只比對 / 的 GET、HEAD；handle @lobby 帶 CSP、HTML 的 Content-Type，整頁寫在唯一一段
#     respond <<LOBBY_HTML … LOBBY_HTML 200 裡；頁面列出每個對外服務（遊戲的「開始」、後台的「開啟」連到 /<id>/）、不連到沒放的、有純積分聲明、
#     沒有會被 Caddy 換掉的字樣；根目錄不再轉址。heredoc 的內容（HTML 的大括號、#）先拿掉，其餘的站台設定照舊解析
#   - 後台只列這個環境部署了的：大廳的每一格（lobby-tool-<id>）都是這次放了的服務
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
root=$(cd "$(dirname "$0")/../.." && pwd)
svc() { "$root/deploy/ci/services.sh" "$@"; }
peer_subnet_re='^10\.250\.(25[0-5]|2[0-4][0-9]|1[0-9][0-9]|[1-9]?[0-9])\.0/24$' # 同 deploy/ci/services.sh

# vals <檔> <段> <鍵>：印出該段裡這個鍵的每個值（一行一個）；同名的段出現多次都算。段名只去掉整行前後的空白（[ Service ] 不算 [Service]）；
# 鍵名前後與值開頭的空白照 systemd 去掉（Key = value 也算）。不是範本樣子的行另外擋（見 shape）。
# 單元的 drop-in（<檔>.d/*.conf，檔名順序）一起讀：podman 照這個順序合併，清單類的鍵（Network、Secret、Environment）是累加的。
vals() {
  local files=("$1") d
  for d in "$1".d/*.conf; do [[ -f "$d" ]] && files+=("$d"); done
  awk -v sec="[$2]" -v key="$3" '
    FNR == 1 { cur = "" }
    /^[[:space:]]*[#;]/ { next }
    /^[[:space:]]*\[.*\][[:space:]]*$/ { cur = $0; gsub(/^[[:space:]]+|[[:space:]]+$/, "", cur); next }
    cur == sec { i = index($0, "="); if (i == 0) next; k = substr($0, 1, i - 1); v = substr($0, i + 1)
      gsub(/^[[:space:]]+|[[:space:]]+$/, "", k); sub(/^[[:space:]]+/, "", v); if (k == key) print v }
  ' "${files[@]}"
}
# 契約：單元只收範本（deploy/bundle/templates、services、peer）產生的寫法（D-2026-12-10-B-01）。這支檢查自己讀單元檔，讀法和 quadlet、systemd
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
  [container:Container:Secret]="^${P}_[A-Za-z0-9_]+,type=env,target=[A-Z][A-Z0-9_]*$"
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
  [network:Network:Subnet]="$peer_subnet_re"
  [volume:Volume:VolumeName]="^$P(-[a-z0-9]+)*$"
)
multi_keys=" Environment Network Secret " # 可以寫好幾行的鍵（清單，podman 累加）；其他鍵在單元與它的 drop-in 合起來只能出現一次
# 值不合格式時的說明（沒列的用通用的那句）。理由一律寫「範本就是這樣」，不寫別的寫法會造成什麼
declare -A val_hint=(
  [Secret]="一行一個秘密，整串是 ${P}_<名稱>,type=env,target=<變數>；平台建的 podman secret 叫 ${P}_<名稱>（名稱只有英數與底線，對應 Parameter Store 的 /$P/<名稱>）"
  [Environment]="一行一個 KEY=VALUE：鍵是大寫英數與底線，值不加引號、不含空白、反斜線與 \$，% 只收 %i"
  [Network]="只收 <網路>.network，選項只收 alias=，別名只收 $P-<小寫英數與連字號>[-%i]"
  [NetworkAlias]="別名只收 $P-<小寫英數與連字號>[-%i]"
  [ContainerName]="只收 $P-<小寫英數與連字號>[-%i]"
  [Volume]="只掛這個部署包裡的具名卷（$P-<名稱>.volume:<容器內路徑>），不帶選項"
  [Requires]="只收這個部署包裡的單元（$P-<名稱>.service），一行一個"
  [After]="只收這個部署包裡的單元（$P-<名稱>.service），一行一個"
)
# unit_stem <檔名>：範本產生的單元檔名才成功，並印出單元的主幹（容器名稱與別名照它取；專案自己的網路印空字串）。範本產生的只有這幾種：
#   <專案>.network、<專案>-db.volume、<專案>-db.container、<專案>-migrate.container、<專案>-memory-rush@.container、
#   <專案>-x-<服務>@.container（服務是 deploy/services.json 或 games/ 認得的 id）、<專案>-<平台服務>-net.network（平台服務的私有網路）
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
    "$P"-*-net.network)
      id=${n#"$P"-} id=${id%-net.network}
      [[ "$id" =~ ^[a-z0-9]+(-[a-z0-9]+)*$ ]] && k=$(svc kind "$id" 2>&1) && [[ "$k" == platform ]] && echo "$id-net" ;;
    *) return 1 ;;
  esac
}
# conf_ok <檔名>：drop-in 檔名是範本產生的 <專案>-<平台服務>.conf（build.sh 照呼叫它的平台服務命名）
conf_ok() {
  local id=${1#"$P"-} k
  [[ "$1" == "$P"-*.conf ]] && id=${id%.conf} && [[ "$id" =~ ^[a-z0-9]+(-[a-z0-9]+)*$ ]] && k=$(svc kind "$id" 2>&1) && [[ "$k" == platform ]]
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
  # 檔名只收範本產生的那幾種（unit_stem）；drop-in 資料夾只給範本單元（<專案>-…@.container），裡面恰好一個 <專案>-<平台服務>.conf
  if [[ -d "$f" ]]; then
    u=${n%.d}
    { [[ "$n" == *.d && "$u" == *@.container && -f "$dir/quadlet/$u" ]] && unit_stem "$u" >/dev/null; } ||
      err "quadlet/$n" "資料夾只能是範本單元檔（<專案>-…@.container）的 drop-in（<單元檔>.d），而且要有那個單元檔；單元檔名照固定格式（不收以「-」結尾的截名）"
    c=0
    for x in "$f"/*; do # dotglob 開著：隱藏檔也看得到
      [[ -e "$x" ]] || continue
      c=$((c + 1))
      { [[ -f "$x" ]] && conf_ok "${x##*/}"; } || err "quadlet/$n/${x##*/}" "drop-in 資料夾裡只放 $project-<平台服務>.conf 檔（範本產生的名稱）"
    done
    ((c <= 1)) || err "quadlet/$n" "drop-in 資料夾裡只放一個檔：範本只替呼叫的那一個平台服務產生一份"
  elif ! unit_stem "$n" >/dev/null; then
    err "quadlet/$n" "單元檔名要照固定格式：只收範本產生的 $project.network、$project-db.volume、$project-db.container、$project-migrate.container、$project-memory-rush@.container、$project-x-<服務>@.container、$project-<平台服務>-net.network（不收以「-」結尾的截名與別的種類）"
  fi
done
# 每一行的原文要是範本的樣子：空行、行首的 # 或 ; 註解、一行一個段名（整行等於 [Unit] 這類，不帶空白）、
# 或「鍵=值」（行首不加空白、鍵只有英文字母、整行不含控制字元）；同一個段在一個檔裡只出現一次。只收範本的樣子，這支檢查和 quadlet、systemd 就讀出同一個東西
while IFS= read -r x; do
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
done

# 每一段只收範本用到的鍵、每個值照固定格式、只能出現一次的鍵只寫一次（契約見 val_re 上面）。drop-in 照它所屬單元的種類，和單元合起來算次數
declare -A seen
for f in "$dir"/quadlet/*; do
  [[ -f "$f" ]] || continue
  t=${f##*.}
  { [[ -n "${unit_secs[$t]-}" ]] && unit_stem "${f##*/}" >/dev/null; } || continue # 檔名或種類不對，上面已經擋
  seen=()
  envkeys=' '
  for x in "$f" "$f".d/*.conf; do
    [[ -f "$x" ]] || continue
    xn=${x#"$dir/"}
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
          ((c == 0)) || err "$xn" "$k= 只能有一個（單元與 drop-in 合起來）：quadlet、systemd 只取其中一行，檢查讀到的可能和實際的不同"
        elif [[ "$k" == Environment ]]; then
          ek=${v%%=*}
          [[ "$envkeys" != *" $ek "* ]] || err "$xn" "Environment=$ek 只能設一次（單元與 drop-in 合起來）：兩行時 systemd 只用後面那行，檢查讀到的可能和實際的不同"
          envkeys+="$ek "
        fi
      fi
    done < <(lines "$x")
  done
done
# 網路與卷的名稱等於檔名：寫成別的名稱就是借用別人（別的專案、別的環境）的網路或資料
for f in "$dir"/quadlet/*.network "$dir"/quadlet/*.volume; do
  n=${f##*/}
  case "$n" in *.network) sec=Network k=NetworkName what=網路 ;; *) sec=Volume k=VolumeName what=資料卷 ;; esac
  nm=$(vals "$f" "$sec" "$k" | tail -n 1)
  [[ "$nm" == "${n%.*}" ]] || err "$n" "$k=${nm:-沒設}：要等於檔名 ${n%.*}（寫成別的名稱就是借用別的專案或環境的$what）"
done

aliases=() # 對外範本單元在 edge.network 上的別名，%i 換成 a、b
games=()   # 對外範本單元對應的服務（<專案>-[x-]<id>@.container：遊戲與平台服務），站台設定要把它掛在 /<id>/
declare -A unit_nets=() unit_secrets=() # 每個單元（含 drop-in）加入的網路、拿的秘密，以空白分隔；私有網路的檢查用
net_aliases='' # 每個單元在每條網路上的別名：一行「<單元> <網路> <別名>」（NetworkAlias= 的網路寫成 *），別名唯一性的檢查用
bundle_nets=" edge.network " # 單元可以加入的網路：平台的 edge 與這個部署包裡的 .network
for f in "$dir"/quadlet/*.network; do [[ -f "$f" ]] && bundle_nets+="${f##*/} "; done
# 行尾反斜線：systemd 會把下一行接上來，逐行的檢查就看不到接上來的那段
while IFS= read -r f; do err "${f#"$dir/"}" "不用行尾反斜線接續：下一行會被接上來，檢查看不到"; done < <(grep -rlE '\\[[:space:]]*$' "$dir/quadlet")
# CRLF：quadlet 會去掉行尾的 \r，這裡逐字比對時值多一個 \r，比對就看錯
while IFS= read -r f; do err "${f#"$dir/"}" "不用 CRLF 換行（Windows 的換行）：quadlet 會去掉 \\r，這裡逐字比對就看錯"; done < <(grep -rl $'\r' "$dir/quadlet")
for f in "$dir"/quadlet/*.container; do
  n=${f##*/}
  [[ -n "$(vals "$f" Service MemoryMax)" ]] || err "$n" "[Service] 要設 MemoryMax（每個容器有記憶體上限，驗收 E2）"
  [[ -n "$(vals "$f" Service CPUQuota)" ]] || err "$n" "[Service] 要設 CPUQuota（每個容器有 CPU 上限，驗收 E2）"
  # 秘密的寫法在上面的值格式（平台把 Parameter Store 的 /<專案>/<名稱> 同步成 podman secret <專案>_<名稱>，tenant-deploy 第 2 步）。
  # 這裡照空白拆開再記：格式不合時，下面的權杖檢查也把同一行裡的每一個都算進去（保守的算法）
  unit_secrets[$n]=$(vals "$f" Container Secret | tr -s '[:blank:]' '\n' | sed 's/,.*//' | tr '\n' ' ')
  nl=$(nets "$f")
  unit_nets[$n]=$(awk '{ print $1 }' <<<"$nl" | tr '\n' ' ')
  while read -r net al; do
    [[ "$al" != - ]] || continue
    IFS=, read -r -a as <<<"$al"
    for a in "${as[@]}"; do net_aliases+="$n $net $a"$'\n'; done
  done <<<"$nl"
  while IFS= read -r a; do [[ -n "$a" ]] && net_aliases+="$n * $a"$'\n'; done < <(vals "$f" Container NetworkAlias)
  # 容器名稱在它所在的每條網路上都查得到：和 NetworkAlias= 一樣算進唯一性（網路寫成 *）
  while IFS= read -r a; do [[ -n "$a" ]] && net_aliases+="$n * $a"$'\n'; done < <(vals "$f" Container ContainerName)
  # 名稱照單元檔名決定（範本就是這樣）：容器名稱是 <專案>-<主幹>（範本單元加 -%i）；edge 上的別名是 <專案>-<主幹>-%i；
  # 平台服務私有網路上的別名是 <專案>-<主幹>-<服務>[-%i]；專案自己的網路上不帶別名；NetworkAlias= 只給非範本單元，等於 <專案>-<主幹>。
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
        "$P"-*-net.network) s=${net#"$P"-} s=${s%-net.network} ok="$P-$st-$s $P-$st-$s-%i" ;;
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
  # Network= 只能是 edge 或這個部署包裡的網路（別的 .network 是別人的網路）；[Unit] 的相依只拉這個部署包裡的單元；Volume= 只掛這個部署包裡的具名卷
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
    [[ -f "$dir/quadlet/${v%%:*}" ]] || err "$n" "Volume=$v：只掛這個部署包裡的具名卷（$project-<名稱>.volume:<容器內路徑>），不掛主機路徑或別人的卷"
  done < <(vals "$f" Container Volume)
  if [[ -n "$(vals "$f" Container NetworkAlias)" ]] && awk '$2 != "-" { f = 1 } END { exit !f }' <<<"$nl"; then
    err "$n" "NetworkAlias= 和 Network=…:alias= 不能並用：有 NetworkAlias= 時 podman 會丟掉逐網路的別名，私有網路上的名稱就查不到（本機 podman 6.2 實測，deploy/README.md「平台服務」）"
  fi
  envs=$(vals "$f" Container Environment)
  adm=$(sed -n 's/^MR_ADMIN_ADDR=//p' <<<"$envs" | tail -n 1)
  [[ -z "$adm" || "$adm" == 127.0.0.1:* ]] ||
    err "$n" "管理埠 MR_ADMIN_ADDR 只綁 127.0.0.1（/metrics、/debug/pprof 只給容器內，不上任何網路），目前是：$adm"
  # 內部端點（MR_<X>_ADDR）只綁自己位子在私有網路上的名稱：Go 的 Listen 收名稱時只綁它解析到的那個位址，所以 edge 網路與公網都打不到
  while IFS='=' read -r k v; do
    [[ "$k" =~ ^MR_[A-Z0-9_]+_ADDR$ && "$k" != MR_ADMIN_ADDR ]] || continue
    host=${v%:*} ok=0
    while read -r net al; do
      [[ "$net" =~ ^"$project"-[a-z0-9-]+-net\.network$ && "$al" != - ]] || continue
      IFS=, read -r -a as <<<"$al"
      for a in "${as[@]}"; do [[ "$a" == *%i* && "$host" == "$a" ]] && ok=1; done
    done <<<"$nl"
    ((ok)) || err "$n" "$k=$v：內部端點只綁自己位子在私有網路上的名稱（<專案>-<遊戲>-<服務>-%i），不綁 0.0.0.0、兩個位子共用的名稱或 edge 上的名稱"
  done <<<"$envs"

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
      err "$n" "對外服務的別名要寫在 Network=edge.network:alias=<名稱> 上（edge-caddy 用它找上游；不用 NetworkAlias=：它套在每一條網路上，有它時 podman 又會丟掉逐網路的別名）"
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

# 平台服務的私有網路（<專案>-<服務>-net.network）：加入的單元恰好是拿那把權杖的單元（呼叫方與被呼叫的遊戲）。
# 權杖給了網路外的單元等於多一個拿得到 GM 寫入權限的服務；網路上多一個沒權杖的單元，就多一個摸得到內部端點的服務。
for f in "$dir"/quadlet/*.network; do
  nn=${f##*/}
  [[ "$nn" != "$project.network" ]] || continue
  if [[ ! "$nn" =~ ^"$project"-([a-z0-9-]+)-net\.network$ ]]; then
    err "$nn" "專案的網路只有 $project.network（資料庫）與平台服務的私有網路 $project-<服務>-net.network"
    continue
  fi
  pc=${BASH_REMATCH[1]}
  tok="${project}_${pc//-/_}_token"
  pcu=${pc^^}
  pcu=${pcu//-/_}
  # 這個環境要在服務的 envs 裡：照 deploy/services.json 自己擋，不靠 build.sh（正式環境不放 GM，就不能有它的網路與權杖）
  want=''
  if ! penv=$(svc env-of "$project" 2>&1); then
    err "$nn" "不知道專案 $project 是哪個環境，私有網路沒辦法對宣告：$penv"
  elif ! pen=$(svc envs "$pc" 2>&1); then
    err "$nn" "$pc 不是 deploy/services.json 宣告的平台服務：$pen"
  elif [[ " $pen " != *" $penv "* ]]; then
    err "$nn" "這個環境（$penv）不放 $pc（deploy/services.json 的 envs 是「$pen」）：不給它私有網路與權杖"
  else
    want=$(svc peer-subnet "$pc" "$penv" 2>&1) || { err "$nn" "$want"; want=''; }
  fi
  sn=$(vals "$f" Network Subnet | tail -n 1)
  if [[ -z "$sn" ]]; then
    err "$nn" "私有網路要設固定網段 Subnet=（deploy/services.json 的 peer_subnets）：兩邊的程式只認這個網段裡的位址"
  elif [[ ! "$sn" =~ $peer_subnet_re ]]; then
    err "$nn" "Subnet=$sn：私有網路的網段要是 10.250.0.0/16 裡的一個 /24（不和 edge、VPC、podman 自動配的網段重疊）"
  elif [[ -n "$want" && "$sn" != "$want" ]]; then
    err "$nn" "Subnet=$sn 和宣告的不同：deploy/services.json 的 peer_subnets.$penv 是 $want"
  fi
  # 私有網路上兩個位子共用的名稱（不含 %i）：呼叫方的網址只能用這些
  shared=" "
  while read -r u net a; do [[ "$net" == "$nn" && "$a" != *%i* ]] && shared+="$a "; done <<<"$net_aliases"
  for u in "${!unit_nets[@]}"; do
    in_net=0 has_tok=0
    [[ " ${unit_nets[$u]} " != *" $nn "* ]] || in_net=1
    [[ " ${unit_secrets[$u]} " != *" $tok "* ]] || has_tok=1
    if ((in_net)); then
      pn=$(vals "$dir/quadlet/$u" Container Environment | sed -n "s/^MR_${pcu}_PEER_NET=//p" | tail -n 1)
      [[ -n "$sn" && "$pn" == "$sn" ]] ||
        err "$u" "加入 $nn 就要拿網段 MR_${pcu}_PEER_NET=${sn:-<Subnet>}（撥號與綁定只認這個網段裡的位址），目前是「${pn:-沒設}」"
    fi
    while IFS='=' read -r k v; do
      [[ "$k" =~ ^MR_${pcu}_[A-Z0-9_]+_URL$ ]] || continue
      # 整串比對：拆主機名的寫法會被使用者資訊（http://<名稱>:<埠>@<別的主機>/）騙過
      [[ "$v" =~ ^http://([a-z0-9-]+):[0-9]{1,5}$ && "$shared" == *" ${BASH_REMATCH[1]} "* ]] ||
        err "$u" "$k=$v：網址整串要是 http://<私有網路 $nn 上兩個位子共用的名稱>:<埠>（<專案>-<遊戲>-$pc），不帶路徑與使用者資訊，不用 edge 或別的網路上的名稱"
    done < <(vals "$dir/quadlet/$u" Container Environment)
    if ((in_net && !has_tok)); then
      err "$u" "加入 $nn 就要拿權杖 $tok：私有網路上只放呼叫方（$pc）與它呼叫的遊戲，兩邊都靠這把權杖認對方"
    elif ((has_tok && !in_net)); then
      err "$u" "權杖 $tok 只給加入 $nn 的單元（$pc 與它呼叫的遊戲）"
    fi
  done
  # 網路上只放呼叫方與它呼叫的遊戲（deploy/services.json 的 calls），而且至少有一款被呼叫的：
  # 它呼叫的遊戲都沒放時 build.sh 不產生這條網路，只剩呼叫方就是多給了權杖與網址；多一款沒被呼叫的就多一個摸得到內部端點的服務
  calls=$(svc calls "$pc" 2>&1) || { err "$nn" "$calls"; calls=''; }
  callee_in=0
  for u in "${!unit_nets[@]}"; do
    [[ " ${unit_nets[$u]} " == *" $nn "* ]] || continue
    g=${u#"$project"-}
    g=${g#x-}
    g=${g%.container}
    g=${g%@}
    if [[ " $calls " == *" $g "* ]]; then
      callee_in=1
    elif [[ "$g" != "$pc" ]]; then
      err "$u" "私有網路 $nn 上只放 $pc 與它呼叫的遊戲（${calls:-沒有}）：$g 不在 deploy/services.json 的 calls 裡"
    fi
  done
  ((callee_in)) || err "$nn" "私有網路上只有 $pc 自己：它呼叫的遊戲都沒放在這個部署包，不給它網路、網址與權杖"
done

# 沒有私有網路的部署包（這個環境不放那個平台服務、或它呼叫的遊戲都沒放）：任何單元都不帶它的權杖、網址、網段與內部端點。
# 服務清單照 deploy/services.json，不從部署包裡有哪些網路推：上面那段只看得到有網路的服務
if ! pids=$(svc ids 2>&1); then
  err "deploy/services.json" "讀不到平台服務清單：$pids"
  pids=''
fi
for pc in $pids; do
  nn=$project-$pc-net.network
  [[ ! -f "$dir/quadlet/$nn" ]] || continue
  tok="${project}_${pc//-/_}_token"
  pcu=${pc^^}
  pcu=${pcu//-/_}
  why="這個部署包沒有這條網路 $nn（deploy/services.json 的 $pc 沒放在這個環境，或它呼叫的遊戲都沒放）"
  for f in "$dir"/quadlet/*.container; do
    n=${f##*/}
    while IFS= read -r v; do
      read -r -a items <<<"$v" # 照空白拆開，同一行裡的每一個都算
      for s in "${items[@]}"; do
        t=''
        [[ ",$s," =~ ,target=([^,]*), ]] && t=${BASH_REMATCH[1]}
        [[ "${s%%,*}" != "$tok" && ! "$t" =~ ^MR_${pcu}_ ]] || err "$n" "Secret=$s：$why，不給 $pc 的權杖"
      done
    done < <(vals "$f" Container Secret)
    while IFS='=' read -r k v; do
      [[ ! "$k" =~ ^MR_${pcu}_([A-Z0-9_]+_URL|PEER_NET|ADDR|TOKEN)$ ]] || err "$n" "$k=$v：$why，不給 $pc 的網址、網段、內部端點與權杖"
    done < <(vals "$f" Container Environment)
  done
done

# 私有網路上的別名只在那條網路上：查名稱時 podman 會把容器所在每條網路的結果合在一起，別的網路上同名的就會混進來。
# %i 展開成 a、b 再比（位子的名稱也會和 edge 上的撞）；大寫、尾端的點這類寫法上面的字元白名單已經擋掉
forms() { # forms <別名>：查名稱時它代表的名稱，以空白分隔
  if [[ "$1" == *%i* ]]; then echo "${1//%i/a} ${1//%i/b}"; else echo "$1"; fi
}
norm_aliases=''
while read -r u net a; do
  [[ -n "$u" ]] || continue
  read -r -a fs <<<"$(forms "$a")"
  for x in "${fs[@]}"; do norm_aliases+="$u $net $x $a"$'\n'; done
done <<<"$net_aliases"
while read -r u net x a; do
  [[ "$net" =~ ^"$project"-[a-z0-9-]+-net\.network$ ]] || continue
  while read -r u2 net2 x2 a2; do
    [[ "$net2" != "$net" && "$x2" == "$x" ]] &&
      err "$u2" "別名 $a2 只能在私有網路 $net 上（和那裡的 $a 查名稱時是同一個）：查名稱時兩邊的位址會混在一起"
  done <<<"$norm_aliases"
done <<<"$norm_aliases"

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
