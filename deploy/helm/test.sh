#!/usr/bin/env bash
# Helm 套件 deploy/helm/arcade 的靜態檢查（不需要叢集）。交接 05「X EKS 驗證」第 1 項；說明在 deploy/helm/README.md。
# 用 tools/k8s 釘版的 helm 產生資源，轉成 JSON 逐條比對約定：
#   1. 每款一個 Deployment 與一個 Service，名稱帶 release；Service 只選到自己那款的 Pod、只開叢集內部（ClusterIP）；
#      games 只給一款就只產生那一款；映像一律寫成 倉庫:標籤@摘要。
#   2. 探針：就緒看 /readyz；存活與啟動看 /healthz（伺服器排空時 /readyz 回 503，存活若看它會把排空中的 Pod 殺掉）。
#   3. 停止前先等幾秒（preStop sleep），讓轉送規則先拿掉這個 Pod；停止寬限大於「等待 + 關機總期限（MR_SHUTDOWN_TIMEOUT_MS）」。
#   4. 資源上限、關機總期限、停止寬限、GOMEMLIMIT 和部署包的單元（deploy/bundle 的兩份範本）一致：兩邊漂開就紅。
#   5. 安全設定：非 root、唯讀根檔案系統、拿掉全部權能、不升權、不掛服務帳號權杖；登入密鑰只從既有的 Secret 讀。
#   6. 換版先起新的再停舊的（maxUnavailable 0）；副本數只能是 1（房間在單一行程的記憶體裡）。
#   7. 擋錯的值：沒給映像或摘要、用 latest、遊戲清單空的、名稱不合格、覆寫打錯欄位、停止寬限不大於關機期限、副本數 2、
#      設了服務類型、密鑰名稱不合格。
#   7b. 繞過結構描述（--skip-schema-validation）時範本自己也守住：服務仍是 ClusterIP、沒摘要就失敗、密鑰名稱只當字串。
#   7c. 同樣繞過結構描述，values.yaml 的每個值換成帶換行的字串，都只當一個值，不會變成 YAML 結構。
#   8. helm lint --strict 通過。
# 結構對不對 Kubernetes API（未知欄位、型別）不在這裡驗：kind.test.sh 對真的 API 伺服器嚴格比對。
# 用法：deploy/helm/test.sh。需要 go、jq。每項各自記結果，一項紅不遮住其他項（lessons L-014）；
# 全部通過時最後一行印「helm test：全部通過」。
set -uo pipefail
here=$(cd "$(dirname "$0")" && pwd)
root=$(cd "$here/../.." && pwd)
chart="$here/arcade"
tmp=$(mktemp -d)
trap 'rm -rf "$tmp"' EXIT

fail=0
ok() { printf '通過    %s\n' "$1"; }
bad() { printf '未通過  %s：%s\n' "$1" "$2"; fail=$((fail + 1)); }
# same <名稱> <得到> <預期> [未通過時的說明]：相等就通過；不等就未通過，說明預設是「得到 <得到>」。
same() { if [[ $2 == "$3" ]]; then ok "$1"; else bad "$1" "${4:-得到 $2}"; fi; }

# go -C 換了目錄，路徑一律給絕對路徑。stdout 是產物；stderr 另收（乾淨機器第一次會印下載訊息，lessons L-024）。
helm_run() { go -C "$root/tools/k8s" tool helm "$@"; }
to_json() { go -C "$root/tools/yq" tool yq -o=json -I=0 '.' - | jq -s 'map(select(. != null))'; }

digest=sha256:$(printf '%064d' 7)
image=(--set image.repository=registry.example/realtime-arcade --set image.tag=sha-0123456 --set "image.digest=$digest")

# render <輸出檔> <helm template 的參數…>：成功回 0，JSON 陣列寫進輸出檔；失敗回 1，錯誤留在 <輸出檔>.err。
render() {
  local to=$1
  shift
  helm_run template arcade "$chart" --namespace arcade "$@" >"$to.yaml" 2>"$to.err" || return 1
  to_json <"$to.yaml" >"$to" 2>>"$to.err"
}

# 部署包單元裡的值：unit <範本檔> <鍵>，例如 unit x StopTimeout。Environment= 的值用「Environment=<名稱>」查。
unit_file() { case $1 in mr) echo "$root/deploy/bundle/templates/quadlet/__PROJECT__-memory-rush@.container" ;; x) echo "$root/deploy/bundle/game/quadlet/__PROJECT__-x-__GAME__@.container" ;; esac; }
unit() { sed -nE "s/^$2=(.*)$/\1/p" "$(unit_file "$1")" | head -n1; }
# 數量換算：記憶體一律成 MiB（systemd 的 M 與 Kubernetes 的 Mi 都是 1024²），CPU 一律成千分之一顆。
mib() { case $1 in *Mi) echo "${1%Mi}" ;; *Gi) echo $((${1%Gi} * 1024)) ;; *M) echo "${1%M}" ;; *G) echo $((${1%G} * 1024)) ;; *) echo "?$1" ;; esac; }
milli() { case $1 in *m) echo "${1%m}" ;; *%) echo $((${1%\%} * 10)) ;; *) echo $(($1 * 1000)) ;; esac; }

# ---- 1. 預設三款 ----
if ! render "$tmp/all.json" "${image[@]}"; then
  bad "預設值產生得出資源" "$(cat "$tmp/all.json.err")"
  printf 'helm test：%d 項未通過（產生不出資源，後面的項目無從比對）\n' "$fail"
  exit 1
fi
ok "預設值產生得出資源"

kinds=$(jq -r 'map("\(.kind)/\(.metadata.name)") | sort | join(" ")' "$tmp/all.json")
want="Deployment/arcade-baccarat Deployment/arcade-memory-rush Deployment/arcade-slots Service/arcade-baccarat Service/arcade-memory-rush Service/arcade-slots"
same "預設三款各一個 Deployment 與 Service" "$kinds" "$want"

if render "$tmp/one.json" "${image[@]}" --set 'games={baccarat}'; then
  kinds=$(jq -r 'map("\(.kind)/\(.metadata.name)") | sort | join(" ")' "$tmp/one.json")
  same "games 只給一款就只產生那一款" "$kinds" "Deployment/arcade-baccarat Service/arcade-baccarat"
else
  bad "games 只給一款就只產生那一款" "$(cat "$tmp/one.json.err")"
fi

for id in memory-rush baccarat slots; do
  dep=$(jq -c --arg n "arcade-$id" '.[] | select(.kind == "Deployment" and .metadata.name == $n)' "$tmp/all.json")
  svc=$(jq -c --arg n "arcade-$id" '.[] | select(.kind == "Service" and .metadata.name == $n)' "$tmp/all.json")
  c=$(jq -c '.spec.template.spec.containers[0]' <<<"$dep")
  envv() { jq -r --arg k "$1" '.env[] | select(.name == $k) | .value // empty' <<<"$c"; }

  # Service 選到的 Pod：選擇器是自己 Pod 標籤的子集，而且不是別款 Pod 標籤的子集。
  sel_ok=$(jq --argjson svc "$svc" --arg n "arcade-$id" '
    def sub($s; $l): $s | to_entries | all(.value == $l[.key]);
    [.[] | select(.kind == "Deployment") | {n: .metadata.name, hit: sub($svc.spec.selector; .spec.template.metadata.labels)}]
    | (map(select(.hit)) | map(.n)) == [$n]' "$tmp/all.json")
  same "$id：Service 只選到自己那款的 Pod" "$sel_ok" true "選擇器 $(jq -c .spec.selector <<<"$svc")"
  same "$id：Service 80 轉到容器的 http 埠" "$(jq -r '.spec.ports | map("\(.name):\(.port)->\(.targetPort)") | join(",")' <<<"$svc")" "http:80->http"
  same "$id：Service 只開叢集內部（ClusterIP）" "$(jq -r '.spec.type' <<<"$svc")" ClusterIP

  same "$id：執行 /app/$id/server" "$(jq -r '.command | join(" ")' <<<"$c")" "/app/$id/server"
  same "$id：容器埠 http=8080" "$(jq -r '.ports | map("\(.name)=\(.containerPort)") | join(",")' <<<"$c")" "http=8080"
  same "$id：MR_ADDR、MR_ADMIN_ADDR、MR_WEB_DIR 照部署包" "$(envv MR_ADDR) $(envv MR_ADMIN_ADDR) $(envv MR_WEB_DIR)" "0.0.0.0:8080 127.0.0.1:9090 /app/$id/web"
  same "$id：登入密鑰只從既有的 Secret 讀" \
    "$(jq -r '.env[] | select(.name == "MR_JWT_SECRET") | "\(.value // "沒有明文") \(.valueFrom.secretKeyRef.name)/\(.valueFrom.secretKeyRef.key)"' <<<"$c")" \
    "沒有明文 arcade-jwt/jwt_secret"
  # 部署包也寫成 倉庫:標籤@摘要：主機與叢集拉到的是同一份，標籤被改指別的映像也不會換掉
  same "$id：映像是 倉庫:標籤@摘要" "$(jq -r .image <<<"$c")" "registry.example/realtime-arcade:sha-0123456@$digest"

  # 2. 探針
  same "$id：就緒看 /readyz，存活與啟動看 /healthz" \
    "$(jq -r '[(.readinessProbe, .livenessProbe, .startupProbe) | "\(.httpGet.path)@\(.httpGet.port)"] | join(" ")' <<<"$c")" \
    "/readyz@http /healthz@http /healthz@http"
  startup=$(jq -r '.startupProbe | (.periodSeconds * .failureThreshold)' <<<"$c")
  if ((startup >= 60)); then ok "$id：啟動探針至少等 60 秒（部署包的 TimeoutStartSec）"; else bad "$id：啟動探針至少等 60 秒" "只等 $startup 秒"; fi

  # 3. 停止前先等轉送規則拿掉這個 Pod，再送 SIGTERM；停止寬限大於「等待 + 關機總期限」
  grace=$(jq -r .spec.template.spec.terminationGracePeriodSeconds <<<"$dep")
  shut_ms=$(envv MR_SHUTDOWN_TIMEOUT_MS)
  pre=$(jq -r '.lifecycle.preStop.sleep.seconds // "無"' <<<"$c")
  if [[ $pre =~ ^[0-9]+$ ]] && ((pre >= 3)); then
    ok "$id：停止前先等 $pre 秒（轉送規則拿掉這個 Pod 之後才開始關機）"
  else
    bad "$id：停止前先等至少 3 秒" "preStop sleep 是 $pre"
  fi
  if [[ $grace =~ ^[0-9]+$ && $shut_ms =~ ^[0-9]+$ && $pre =~ ^[0-9]+$ ]] && ((grace * 1000 > shut_ms + pre * 1000)); then
    ok "$id：停止寬限 ${grace} 秒大於等待 $pre 秒加關機總期限 $((shut_ms / 1000)) 秒"
  else
    bad "$id：停止寬限大於等待加關機總期限" "寬限 $grace 秒、等待 $pre 秒、MR_SHUTDOWN_TIMEOUT_MS=$shut_ms"
  fi

  # 4. 和部署包的單元一致
  if [[ $id == memory-rush ]]; then u=mr; else u=x; fi
  lim_mem=$(jq -r .resources.limits.memory <<<"$c")
  lim_cpu=$(jq -r .resources.limits.cpu <<<"$c")
  req_mem=$(jq -r .resources.requests.memory <<<"$c")
  got="記憶體 $(mib "$lim_mem") MiB、CPU $(milli "$lim_cpu")m、關機 ${shut_ms} ms、寬限 ${grace} 秒、GOMEMLIMIT $(envv GOMEMLIMIT)"
  exp="記憶體 $(mib "$(unit $u MemoryMax)") MiB、CPU $(milli "$(unit $u CPUQuota)")m、關機 $(unit $u Environment=MR_SHUTDOWN_TIMEOUT_MS) ms、寬限 $(unit $u StopTimeout) 秒、GOMEMLIMIT $(unit $u Environment=GOMEMLIMIT)"
  same "$id：上限與期限和部署包的單元一致（$exp）" "$got" "$exp" "套件：$got；單元：$exp"
  same "$id：記憶體的請求等於上限（不被超賣擠掉）" "$req_mem" "$lim_mem" "請求 $req_mem、上限 $lim_mem"

  # 5. 安全設定
  same "$id：Pod 非 root、不掛服務帳號權杖、seccomp RuntimeDefault" \
    "$(jq -c '.spec.template.spec | {automountServiceAccountToken, enableServiceLinks, runAsNonRoot: .securityContext.runAsNonRoot, runAsUser: .securityContext.runAsUser, seccomp: .securityContext.seccompProfile.type}' <<<"$dep")" \
    '{"automountServiceAccountToken":false,"enableServiceLinks":false,"runAsNonRoot":true,"runAsUser":65532,"seccomp":"RuntimeDefault"}'
  same "$id：容器唯讀、不升權、拿掉全部權能" \
    "$(jq -c '.securityContext | {readOnlyRootFilesystem, allowPrivilegeEscalation, drop: .capabilities.drop}' <<<"$c")" \
    '{"readOnlyRootFilesystem":true,"allowPrivilegeEscalation":false,"drop":["ALL"]}'

  # 6. 換版
  same "$id：一個副本，換版先起新的再停舊的" \
    "$(jq -c '{replicas: .spec.replicas, type: .spec.strategy.type, surge: .spec.strategy.rollingUpdate.maxSurge, unavail: .spec.strategy.rollingUpdate.maxUnavailable}' <<<"$dep")" \
    '{"replicas":1,"type":"RollingUpdate","surge":1,"unavail":0}'
done

# ---- 7. 擋錯的值：每一組都要產生失敗，而且錯誤訊息講到原因 ----
reject() { # 名稱 錯誤訊息要含的字 helm 參數…
  local name=$1 want=$2
  shift 2
  if render "$tmp/reject.json" "$@"; then
    bad "擋下：$name" "產生成功了"
  elif grep -q -- "$want" "$tmp/reject.json.err"; then
    ok "擋下：$name"
  else
    bad "擋下：$name" "失敗了但訊息沒提到「$want」：$(head -c 400 "$tmp/reject.json.err")"
  fi
}
reject "沒給映像倉庫" "image.repository" --set image.tag=sha-0123456 --set "image.digest=$digest"
reject "沒給映像標籤" "image.tag" --set image.repository=registry.example/realtime-arcade --set "image.digest=$digest"
reject "標籤用 latest" "latest" --set image.repository=registry.example/realtime-arcade --set image.tag=latest --set "image.digest=$digest"
reject "沒給映像摘要" "/image/digest" --set image.repository=registry.example/realtime-arcade --set image.tag=sha-0123456
reject "遊戲清單空的" "games" "${image[@]}" --set 'games=null'
reject "遊戲名稱有大寫" "games" "${image[@]}" --set 'games={Baccarat}'
reject "同一款列兩次" "games" "${image[@]}" --set 'games={baccarat,baccarat}'
reject "覆寫打錯欄位" "shutdownTimeoutSecond" "${image[@]}" --set overrides.baccarat.shutdownTimeoutSecond=10
reject "停止寬限不大於關機期限" "terminationGracePeriodSeconds" "${image[@]}" --set overrides.baccarat.terminationGracePeriodSeconds=30
reject "停止寬限蓋不住等待加關機期限" "terminationGracePeriodSeconds" "${image[@]}" --set overrides.baccarat.terminationGracePeriodSeconds=33
reject "副本數 2" "replicas" "${image[@]}" --set defaults.replicas=2
reject "摘要格式不對" "digest" "${image[@]}" --set image.digest=sha256:abc
# 只開叢集內部：LoadBalancer／NodePort 會用明文繞過 edge 的 TLS，來源也變成節點位址，每 IP 的登入限流失效（#94 資安審查）。
# 服務類型不是設定：values 沒有這個欄位，寫了就被結構描述當成打錯的欄位擋下。
reject "service.type=LoadBalancer" "additional properties 'type' not allowed" "${image[@]}" --set service.type=LoadBalancer
reject "service.type=NodePort" "additional properties 'type' not allowed" "${image[@]}" --set service.type=NodePort
reject "密鑰名稱有大寫與空白" "/jwtSecret/name" "${image[@]}" --set-string 'jwtSecret.name=Arcade JWT'
reject "密鑰的鍵有斜線" "/jwtSecret/key" "${image[@]}" --set-string 'jwtSecret.key=a/b'

# ---- 7b. 繞過結構描述時範本自己也守住（helm 的 --skip-schema-validation 部署端一個旗標就能關掉結構描述）----
noschema=(--skip-schema-validation --set 'games={slots}')
if render "$tmp/ns-svc.json" "${image[@]}" "${noschema[@]}" --set service.type=LoadBalancer; then
  same "繞過結構描述：服務仍是 ClusterIP" "$(jq -r '[.[] | select(.kind == "Service") | .spec.type] | unique | join(",")' "$tmp/ns-svc.json")" ClusterIP
else
  bad "繞過結構描述：服務仍是 ClusterIP" "$(cat "$tmp/ns-svc.json.err")"
fi
reject "繞過結構描述：沒給映像摘要" "image.digest" --set image.repository=registry.example/realtime-arcade --set image.tag=sha-0123456 "${noschema[@]}"
reject "繞過結構描述：摘要格式不對" "image.digest" --set image.repository=registry.example/realtime-arcade --set image.tag=sha-0123456 --set image.digest=sha256:abc "${noschema[@]}"
# 名稱裡有「: 」時沒加引號會變成 YAML 結構（另一個鍵）；加了引號只是一個不存在的 Secret 名稱，Pod 起不來但不會改到別的欄位
if render "$tmp/ns-secret.json" "${image[@]}" "${noschema[@]}" --set-string 'jwtSecret.name=a: b' --set-string 'jwtSecret.key=c: d'; then
  same "繞過結構描述：密鑰名稱與鍵只當字串" \
    "$(jq -r '.[] | select(.kind == "Deployment") | .spec.template.spec.containers[0].env[] | select(.name == "MR_JWT_SECRET") | .valueFrom.secretKeyRef | "\(.name)|\(.key)"' "$tmp/ns-secret.json")" "a: b|c: d"
else
  bad "繞過結構描述：密鑰名稱與鍵只當字串" "$(head -c 400 "$tmp/ns-secret.json.err")"
fi

# ---- 7c. 繞過結構描述時，每個設定值都只能是一個值（#111 資安審查）----
# 範本把值當文字貼進 YAML：沒加引號的值帶換行就能多塞一份資源或一個欄位（實測：service.port 塞進一份 LoadBalancer 的
# Service，image.pullPolicy 塞進 privileged）。走訪 values.yaml 的每個值（新加的欄位自動涵蓋），各換成「x、換行、記號」：
#   範本自己擋下（fail 的 execution error）：通過；
#   產生成功，記號只出現在「x、換行、記號」原樣還原的字串裡（引號或區塊字串），或沒出現（int 轉成數字）：通過；
#   其他都是換行進了 YAML 的結構：YAML 解析失敗、記號變成鍵、或接在空白後面變成別的字串，都不通過。
mark=ZZMARK
paths=$(go -C "$root/tools/yq" tool yq -o=json '.' "$chart/values.yaml" | jq -c '[paths(scalars) | map(if type == "number" then 0 else . end)] | unique | .[]')
for p in '["service","port"]' '["image","pullPolicy"]' '["games",0]'; do
  grep -qxF -- "$p" <<<"$paths" || bad "繞過結構描述：走訪設定值" "清單裡沒有 $p（讀 values.yaml 失敗？）"
done
i=0
while IFS= read -r p; do
  i=$((i + 1))
  jq -n --argjson p "$p" --arg v $'x\n'"$mark" --arg d "$digest" \
    '{image: {repository: "registry.example/realtime-arcade", tag: "sha-0123456", digest: $d}} | setpath($p; $v)' >"$tmp/fz$i.values.json"
  { helm_run template arcade "$chart" --namespace arcade --skip-schema-validation -f "$tmp/fz$i.values.json" >"$tmp/fz$i.yaml" 2>"$tmp/fz$i.err"; echo $? >"$tmp/fz$i.rc"; } &
done <<<"$paths"
wait
i=0
while IFS= read -r p; do
  i=$((i + 1))
  name="繞過結構描述：$(jq -r 'reduce .[] as $x (""; if ($x | type) == "number" then . + "[\($x)]" elif . == "" then $x else . + "." + $x end)' <<<"$p") 帶換行只當一個值"
  if [[ $(cat "$tmp/fz$i.rc") != 0 ]]; then
    if grep -q 'execution error' "$tmp/fz$i.err" && ! grep -q 'YAML parse error' "$tmp/fz$i.err"; then
      ok "$name"
    else
      bad "$name" "換行進了 YAML 的結構：$(head -c 300 "$tmp/fz$i.err")"
    fi
  elif ! to_json <"$tmp/fz$i.yaml" >"$tmp/fz$i.json" 2>"$tmp/fz$i.err"; then
    bad "$name" "換行進了 YAML 的結構，產出解析不了：$(head -c 300 "$tmp/fz$i.err")"
  else
    got=$(jq -r --arg m "$mark" --arg want $'x\n'"$mark" '
      if ([.. | objects | keys[] | select(contains($m))] | length) > 0 then "記號變成了鍵"
      else [.. | strings | select(contains($m))] as $s
        | if ($s | length) == 0 or ($s | all(contains($want))) then "ok" else "記號接進了別的字串：\($s[0] | @json)" end
      end' "$tmp/fz$i.json")
    same "$name" "$got" ok "換行進了 YAML 的結構：$got"
  fi
done <<<"$paths"

# ---- 8. helm lint ----
if out=$(helm_run lint --strict "$chart" "${image[@]}" 2>&1); then
  ok "helm lint --strict"
else
  bad "helm lint --strict" "$out"
fi

if ((fail == 0)); then
  echo "helm test：全部通過"
else
  echo "helm test：$fail 項未通過"
  exit 1
fi
