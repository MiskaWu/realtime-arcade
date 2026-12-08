#!/usr/bin/env bash
# 部署包檢查（驗收 E2 的「每個容器有記憶體與 CPU 上限」與交接 02 的平台約定）：deploy/bundle/check.sh <部署包目錄> <專案>
# 逐條檢查、全部列出才結束；任何一條不合就結束碼 1。build.sh 產生後會先跑這支，不合就不打包。
#   - 每個檔名以專案名稱開頭；不寫 PublishPort；不開測試模式
#   - 每個容器的 [Service] 有 MemoryMax 與 CPUQuota；映像帶標籤或摘要、不用 latest
#   - 掛 edge.network 的只能是範本單元（a/b 位子），且有 HealthCmd、Notify=healthy、NetworkAlias，
#     StopTimeout 大於伺服器的關機總期限（MR_SHUTDOWN_TIMEOUT_MS，預設 120 秒），systemd 的 TimeoutStopSec 又大於 StopTimeout
#   - 對外服務的 MR_TRUSTED_PROXIES 是 edge-caddy 的固定位址（只收位址，驗收 E4）
#   - 本專案映像（Entrypoint 在 /app/ 底下）沒有 shell：HealthCmd 要用 JSON 陣列
#   - 專案自己的網路 Internal=true（資料庫只在內部網路）
#   - 站台設定帶 header_up X-Real-IP、不改寫 Host；每款掛在 /<遊戲>/（/<遊戲> 用 308 補斜線、handle_path 剝前綴），
#     根目錄用暫時性轉址；/metrics、/debug 在根目錄與每款的前綴底下都擋；上游名稱對得上對外範本單元的別名（實例 a、b）
#   - 有可執行的 <專案>-backup.sh
set -uo pipefail
(($# == 2)) || { echo "用法：check.sh <部署包目錄> <專案>"; exit 2; }
dir=$1 project=$2
# 平台的 edge 單元把 edge-caddy 固定在這個位址（edge.network 的動態分配只用 .128/25），平台約定也只信任它
EDGE_CADDY_IP=172.30.0.2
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

shopt -s nullglob
files=("$dir"/*)
((${#files[@]})) || { echo "$dir 是空的"; exit 1; }

for f in "${files[@]}"; do
  n=${f##*/}
  case "$n" in "$project"-* | "$project".* | "$project"@*) ;; *) err "$n" "檔名要以專案名稱「$project」開頭（平台約定）" ;; esac
  grep -qE '^[[:space:]]*PublishPort[[:space:]]*=' "$f" && err "$n" "不寫 PublishPort：對外只經 edge-caddy（平台約定）"
  grep -qE '^[^#]*MR_TEST_MODE' "$f" && err "$n" "不得開測試模式（MR_TEST_MODE）：正式密鑰由 podman secret 提供"
done

aliases=() # 對外範本單元的別名，%i 換成 a、b
games=()   # 對外範本單元對應的遊戲（<專案>-<遊戲>@.container），站台設定要把它掛在 /<遊戲>/
for f in "$dir"/*.container; do
  n=${f##*/}
  [[ -n "$(vals "$f" Service MemoryMax)" ]] || err "$n" "[Service] 要設 MemoryMax（每個容器有記憶體上限，驗收 E2）"
  [[ -n "$(vals "$f" Service CPUQuota)" ]] || err "$n" "[Service] 要設 CPUQuota（每個容器有 CPU 上限，驗收 E2）"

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
  if [[ "$(vals "$f" Container Entrypoint | tail -n 1)" == /app/* && -n "$hc" && "$hc" != \[* ]]; then
    err "$n" "本專案映像沒有 shell，HealthCmd 要用 JSON 陣列（exec 形式），目前是：$hc"
  fi

  if grep -qx 'edge.network' < <(vals "$f" Container Network); then
    if [[ "$n" == *@.container ]]; then
      g=${n#"$project"-}
      games+=("${g%@.container}")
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

for f in "$dir"/*.network; do
  [[ "$(vals "$f" Network Internal | tail -n 1)" == true ]] || err "${f##*/}" "專案自己的網路要 Internal=true（資料庫只在內部網路）"
done

caddy=("$dir"/*.caddy)
((${#caddy[@]})) || err "$dir" "沒有站台設定（$project-site.caddy）"
for c in "${caddy[@]}"; do
  n=${c##*/}
  body=$(grep -v '^[[:space:]]*#' "$c")
  grep -qE 'header_up[[:space:]]+X-Real-IP[[:space:]]' <<<"$body" || err "$n" "反向代理要帶 header_up X-Real-IP（伺服器只信任 edge-caddy 給的來源位址，驗收 E4）"
  if grep -qiE 'header_up[[:space:]]+[-+]?Host([[:space:]]|$)' <<<"$body"; then
    err "$n" "不得改寫轉給上游的 Host：伺服器的 WebSocket 同源檢查靠原樣的 Host（reverse_proxy 預設就不改）"
  fi

  # 管理路徑兩層都擋：根目錄與每款的前綴底下（驗收 E3）
  read -ra words <<<"$(grep -E '^[[:space:]]*@internal[[:space:]]+path[[:space:]]' <<<"$body" | head -n 1)"
  need=(/metrics '/metrics/*' /debug '/debug/*')
  for g in "${games[@]}"; do need+=("/$g/metrics" "/$g/metrics/*" "/$g/debug" "/$g/debug/*"); done
  for p in "${need[@]}"; do
    ok=0
    for w in "${words[@]}"; do [[ "$w" == "$p" ]] && ok=1; done
    ((ok)) || err "$n" "@internal 要擋 $p（根目錄與每款的前綴底下兩層都要，驗收 E3）"
  done

  # 每款掛在 /<遊戲>/：少結尾斜線用 308 補上，剝掉前綴再轉給伺服器
  for g in "${games[@]}"; do
    grep -qE "^[[:space:]]*redir[[:space:]]+/${g}[[:space:]]+/${g}/[[:space:]]+308([[:space:]]|$)" <<<"$body" ||
      err "$n" "/$g 要用 308 轉到 /$g/（前端的相對路徑以結尾斜線為基準）"
    grep -qE "^[[:space:]]*handle_path[[:space:]]+/$g/\\*[[:space:]]*\\{" <<<"$body" ||
      err "$n" "要用 handle_path /$g/* 剝掉前綴（伺服器只認 /v1/…、/healthz、/readyz）"
  done
  # 根目錄的轉址要暫時性：之後大廳接手根目錄，永久轉址會被瀏覽器記住
  grep -qE '^[[:space:]]*redir[[:space:]]+\*[[:space:]]+/[a-z0-9-]+/[[:space:]]+(302|307|temporary)([[:space:]]|$)' <<<"$body" ||
    err "$n" "根目錄要用暫時性的轉址（302、307）轉到遊戲：之後大廳接手根目錄，301、308 會被瀏覽器永久記住"

  while read -r up; do
    host=${up%:*}
    ok=0
    for a in "${aliases[@]}"; do [[ "$host" == "$a" ]] && ok=1; done
    ((ok)) || err "$n" "上游 $up 對不上任何對外範本單元的 NetworkAlias（實例 a、b）"
  done < <(sed -n 's/^[^#]*reverse_proxy[[:space:]]//p' "$c" | tr ' ' '\n' | grep -E '^[a-z0-9.-]+:[0-9]+$' | sort -u)
done

[[ -x "$dir/$project-backup.sh" ]] || err "$dir" "沒有可執行的 $project-backup.sh（平台約定的 backup.sh：輸出資料庫備份）"

if ((bad)); then
  echo "部署包檢查：有不合的項目（$dir）"
  exit 1
fi
echo "部署包檢查：$dir 的 ${#files[@]} 個檔都合平台約定"
