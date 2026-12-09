#!/usr/bin/env bash
# 在本機 kind 叢集實際部署 Helm 套件並演練（交接 05「X EKS 驗證」第 1、3 項的本機版；說明在 deploy/helm/README.md）。
# 叢集的 Kubernetes 版本同 EKS 標準支援的最新版（docs/references.md「EKS」「kind」）。逐項記結果，一項紅不遮住其他項：
#   1. 結構：helm 產生的資源對真的 API 伺服器嚴格比對（kubectl apply --dry-run=server --validate=strict，未知欄位就紅）。
#   2. 命名空間開 Pod Security「restricted」強制：套件的 Pod 要在最嚴的等級下建得起來。
#   3. 部署：helm upgrade --install --wait，每款 Pod 就緒（/readyz 200）。
#   4. L6：每款經 port-forward 跑 deploy/smoke/l6.sh（HELM_KIND_L6=0 略過；需要的工具見 l6.sh 檔頭）。
#   5. 滾動更新：helm upgrade 換一個映像標籤（同一份映像），期間從節點內每 0.2 秒打一次 Service 的首頁，記非 200 的次數；
#      舊 Pod 的日誌要有「關機完成」（停止寬限內自己結束，不是被強制停掉）。
#   6. 強制刪 Pod（--grace-period=0 --force）：量新 Pod 就緒花幾秒、期間失敗幾次。
# 用法：deploy/helm/kind.test.sh。IMAGE 沒給就用 make -C deploy image 建一份；DOCKER 預設 podman。
# 結果表印到標準輸出，並寫到 $HELM_KIND_OUT/kind-report.md（預設 deploy/helm/out）。全部通過才結束碼 0。
# 會起一個 kind 叢集（一個節點容器），結束時刪掉；HELM_KIND_KEEP=1 留著除錯。
set -uo pipefail
here=$(cd "$(dirname "$0")" && pwd)
root=$(cd "$here/../.." && pwd)
docker=${DOCKER:-podman}
out=${HELM_KIND_OUT:-$here/out}
offset=${PORT_OFFSET:-0}
cluster=arcade-helm-$$
ns=arcade
release=arcade
# kind 0.33.0 的預設節點映像（kind 原始碼 pkg/apis/config/defaults/image.go）；Kubernetes 1.37.0 = EKS 標準支援的最新版
node_image=docker.io/kindest/node:v1.37.0@sha256:a1ed56cfb0e7b93589bdf97c8cd566405a265939e3620fc4f5de89adff580ae5
node=$cluster-control-plane
tmp=$(mktemp -d)
mkdir -p "$out"

kind() { KIND_EXPERIMENTAL_PROVIDER=$docker go -C "$root/tools/k8s" tool kind "$@"; }
helm_run() { go -C "$root/tools/k8s" tool helm --kubeconfig "$tmp/kubeconfig" "$@"; }
# kubectl 用節點容器裡的那一份（版本與叢集相同），主機不必安裝
kc() { "$docker" exec -i "$node" kubectl --kubeconfig=/etc/kubernetes/admin.conf "$@"; }

# shellcheck disable=SC2329 # 由 trap 呼叫
cleanup() {
  "$docker" exec "$node" pkill -f 'kubectl.*port-forward' >/dev/null 2>&1
  if [[ ${HELM_KIND_KEEP:-0} == 1 ]]; then
    echo "留著叢集 $cluster（kubeconfig：$tmp/kubeconfig）；收掉：KIND_EXPERIMENTAL_PROVIDER=$docker go -C tools/k8s tool kind delete cluster --name $cluster"
  else
    kind delete cluster --name "$cluster" >/dev/null 2>&1
    rm -rf "$tmp"
  fi
}
trap cleanup EXIT

rows=()
fail=0
record() { # 名稱 結果(通過|未通過|略過) 說明
  rows+=("| $1 | $2 | $3 |")
  [[ $2 == 未通過 ]] && fail=1
  printf '%-30s %s  %s\n' "$1" "$2" "$3"
}
report() {
  {
    echo "# Helm 套件在 kind 上的演練"
    echo
    echo "- commit：$(git -C "$root" rev-parse --short HEAD)；Kubernetes：${k8s_version:-未知}；映像：${image:-未建}"
    echo "- 時間：$(TZ=Asia/Taipei date '+%Y-%m-%d %H:%M')（台北）；遊戲：${games[*]:-無}"
    echo
    echo "| 項目 | 結果 | 說明 |"
    echo "|---|---|---|"
    printf '%s\n' "${rows[@]}"
  } >"$out/kind-report.md"
  echo
  cat "$out/kind-report.md"
}
die() { record "$1" 未通過 "$2"; report; exit 1; }

# ---- 準備：遊戲清單、映像、叢集 ----
read -r -a games <<<"$(env -u GAME -u MAKEFLAGS make -s --no-print-directory -C "$root" print-games CAPS=server)"
((${#games[@]})) || die "遊戲清單" "make print-games CAPS=server 是空的"
games_set=$(IFS=,; echo "${games[*]}")

image=${IMAGE:-localhost/realtime-arcade:helm-kind}
if [[ -z ${IMAGE:-} ]]; then
  make -C "$root/deploy" image IMAGE="$image" PODMAN="$docker" >"$tmp/build.log" 2>&1 || { tail -n 30 "$tmp/build.log"; die "建映像" "make -C deploy image 失敗"; }
fi
repo=${image%:*}
tag=${image##*:}
tag2=$tag-roll
"$docker" tag "$image" "$repo:$tag2" || die "建映像" "標不了第二個標籤"

base=$((18080 + offset))
{
  printf '%s\n' "kind: Cluster" "apiVersion: kind.x-k8s.io/v1alpha4" "nodes:" "  - role: control-plane" "    image: $node_image" "    extraPortMappings:"
  for i in "${!games[@]}"; do
    printf '      - {containerPort: %d, hostPort: %d, listenAddress: 127.0.0.1}\n' $((18080 + i)) $((base + i))
  done
} >"$tmp/kind.yaml"
kind create cluster --name "$cluster" --config "$tmp/kind.yaml" --wait 120s >"$tmp/kind.log" 2>&1 || { tail -n 30 "$tmp/kind.log"; die "建 kind 叢集" "kind create cluster 失敗"; }
kind get kubeconfig --name "$cluster" >"$tmp/kubeconfig" 2>/dev/null || die "建 kind 叢集" "拿不到 kubeconfig"
k8s_version=$(kc version -o json 2>/dev/null | jq -r .serverVersion.gitVersion)
record "建 kind 叢集" 通過 "Kubernetes $k8s_version"

"$docker" save -o "$tmp/image.tar" "$image" "$repo:$tag2" >/dev/null 2>&1 || die "映像載進叢集" "$docker save 失敗"
kind load image-archive "$tmp/image.tar" --name "$cluster" >"$tmp/load.log" 2>&1 || { cat "$tmp/load.log"; die "映像載進叢集" "kind load 失敗"; }
# 套件的映像一律是 倉庫:標籤@摘要。kind load 進來的映像，節點只用 倉庫:標籤 認得它（摘要掛在 import-<日期> 底下），
# 用摘要參照會 ErrImageNeverPull；補一個 倉庫@摘要 的名字，等於從倉庫用摘要拉下來之後的樣子（2026-12-09 實測）。
# 摘要要讀節點上的：podman save 轉成 docker 格式後，摘要和 podman 那邊的不同。
digest=$("$docker" exec "$node" ctr -n k8s.io images ls "name==$image" | awk 'NR == 2 {print $3}')
[[ $digest =~ ^sha256:[0-9a-f]{64}$ ]] || die "映像載進叢集" "讀不到節點上的映像摘要（得到「$digest」）"
"$docker" exec "$node" ctr -n k8s.io images tag "$image" "$repo@$digest" >/dev/null || die "映像載進叢集" "補不上 $repo@$digest 這個名字"
record "映像載進叢集" 通過 "$image、$repo:$tag2（同一份，摘要 ${digest:7:12}…）"

values=(--set image.repository="$repo" --set "image.digest=$digest" --set image.pullPolicy=Never --set "games={$games_set}")

# ---- 1. 結構：對 API 伺服器嚴格比對 ----
kc create namespace "$ns" >/dev/null || die "建命名空間" "kubectl create namespace 失敗"
kc label namespace "$ns" pod-security.kubernetes.io/enforce=restricted pod-security.kubernetes.io/enforce-version=latest >/dev/null ||
  die "Pod Security restricted" "命名空間標不上 restricted"
if helm_run template "$release" "$here/arcade" --namespace "$ns" "${values[@]}" --set image.tag="$tag" >"$tmp/rendered.yaml" 2>"$tmp/render.err" &&
  kc apply --dry-run=server --validate=strict -n "$ns" -f - <"$tmp/rendered.yaml" >"$tmp/dry.log" 2>&1; then
  record "結構（API 伺服器嚴格比對）" 通過 "$(grep -c . "$tmp/dry.log") 個資源，未知欄位會被拒"
else
  record "結構（API 伺服器嚴格比對）" 未通過 "$(cat "$tmp/render.err" "$tmp/dry.log" | tr '\n' ' ' | cut -c1-300)"
fi

# ---- 2、3. 部署（restricted 命名空間）----
openssl rand -hex 32 | tr -d '\n' | kc create secret generic arcade-jwt -n "$ns" --from-file=jwt_secret=/dev/stdin >/dev/null ||
  die "登入密鑰" "建不了 Secret"
t0=$SECONDS
if helm_run upgrade --install "$release" "$here/arcade" --namespace "$ns" "${values[@]}" --set image.tag="$tag" --wait --timeout 3m >"$tmp/install.log" 2>&1; then
  record "部署（helm --wait）" 通過 "$((SECONDS - t0)) 秒全部就緒；命名空間強制 Pod Security restricted"
else
  kc get pods,events -n "$ns" >>"$tmp/install.log" 2>&1
  die "部署（helm --wait）" "$(tail -n 15 "$tmp/install.log" | tr '\n' ' ' | cut -c1-400)"
fi
for id in "${games[@]}"; do
  st=$(kc get deploy "$release-$id" -n "$ns" -o jsonpath='{.status.readyReplicas}/{.spec.replicas}')
  if [[ $st == 1/1 ]]; then record "$id：就緒" 通過 "readyReplicas $st"; else record "$id：就緒" 未通過 "readyReplicas $st"; fi
done

# ---- 4. L6 ----
if [[ ${HELM_KIND_L6:-1} == 1 ]]; then
  urls=()
  for i in "${!games[@]}"; do
    id=${games[$i]}
    "$docker" exec -d "$node" kubectl --kubeconfig=/etc/kubernetes/admin.conf port-forward --address 0.0.0.0 -n "$ns" "svc/$release-$id" "$((18080 + i)):80"
    urls+=("$id=http://127.0.0.1:$((base + i))")
  done
  for u in "${urls[@]}"; do
    for _ in $(seq 1 30); do curl -fsS -o /dev/null --max-time 2 "${u#*=}/readyz" 2>/dev/null && break; sleep 1; done
  done
  if (cd "$root" && L6_OUT="$out/l6" deploy/smoke/l6.sh "${urls[@]}") >"$tmp/l6.log" 2>&1; then
    record "L6（經 port-forward）" 通過 "$(grep -c '通過' "$tmp/l6.log") 項通過；報告在輸出目錄的 l6/l6-report.md"
  else
    record "L6（經 port-forward）" 未通過 "$(grep -E '未通過' "$tmp/l6.log" | head -n 5 | tr '\n' ' ')；報告在輸出目錄的 l6/l6-report.md"
  fi
  "$docker" exec "$node" pkill -f 'kubectl.*port-forward' >/dev/null 2>&1
else
  record "L6（經 port-forward）" 略過 "HELM_KIND_L6=0"
fi

# 探測：從節點內每 0.2 秒打一次 <Service 的 ClusterIP>/，直到 /tmp/stop-<名稱> 出現；每行一個狀態碼（連不上記 000）。
probe_start() { # 名稱 遊戲
  local ip
  ip=$(kc get svc "$release-$2" -n "$ns" -o jsonpath='{.spec.clusterIP}')
  "$docker" exec "$node" rm -f "/tmp/stop-$1"
  "$docker" exec "$node" bash -c "until [ -f /tmp/stop-$1 ]; do curl -s -o /dev/null -w '%{http_code}\n' --max-time 2 http://$ip/ || true; sleep 0.2; done" >"$tmp/probe-$1.log" 2>&1 &
  echo $! >"$tmp/probe-$1.pid"
}
probe_stop() { # 名稱 → 印「總數 失敗數」
  "$docker" exec "$node" touch "/tmp/stop-$1"
  wait "$(cat "$tmp/probe-$1.pid")" 2>/dev/null
  echo "$(grep -c . "$tmp/probe-$1.log") $(grep -vc '^200$' "$tmp/probe-$1.log")"
}
pod_of() { kc get pods -n "$ns" -l "app.kubernetes.io/name=$1,app.kubernetes.io/instance=$release" --field-selector=status.phase=Running -o jsonpath='{.items[*].metadata.name}'; }

# ---- 5. 滾動更新：helm upgrade 換標籤 ----
logs_pids=()
for id in "${games[@]}"; do
  probe_start "roll-$id" "$id"
  old=$(pod_of "$id")
  kc logs -f -n "$ns" "$old" >"$tmp/old-$id.log" 2>&1 &
  logs_pids+=($!)
done
sleep 2
t0=$SECONDS
if helm_run upgrade "$release" "$here/arcade" --namespace "$ns" "${values[@]}" --set image.tag="$tag2" --wait --timeout 5m >"$tmp/upgrade.log" 2>&1; then
  took=$((SECONDS - t0))
  sleep 2
  for id in "${games[@]}"; do
    read -r n failed <<<"$(probe_stop "roll-$id")"
    img=$(kc get deploy "$release-$id" -n "$ns" -o jsonpath='{.spec.template.spec.containers[0].image}')
    detail="helm upgrade $took 秒；探測 $n 次、非 200 共 $failed 次；新映像 $img"
    if [[ $failed == 0 && $img == "$repo:$tag2@$digest" ]]; then record "$id：滾動更新不斷線" 通過 "$detail"; else record "$id：滾動更新不斷線" 未通過 "$detail；狀態碼 $(sort "$tmp/probe-roll-$id.log" | uniq -c | tr '\n' ' ')"; fi
  done
else
  for id in "${games[@]}"; do probe_stop "roll-$id" >/dev/null; done
  record "滾動更新" 未通過 "$(tail -n 10 "$tmp/upgrade.log" | tr '\n' ' ')"
fi
sleep 3
kill "${logs_pids[@]}" 2>/dev/null
for id in "${games[@]}"; do
  if grep -q '關機完成' "$tmp/old-$id.log"; then
    record "$id：舊 Pod 自己排空結束" 通過 "日誌有「關機完成」：$(grep '關機完成' "$tmp/old-$id.log" | head -n1 | cut -c1-160)"
  else
    record "$id：舊 Pod 自己排空結束" 未通過 "日誌最後幾行：$(tail -n 3 "$tmp/old-$id.log" | tr '\n' ' ' | cut -c1-300)"
  fi
done

# ---- 6. 強制刪 Pod ----
for id in "${games[@]}"; do
  old=$(pod_of "$id")
  probe_start "kill-$id" "$id"
  sleep 1
  t0=$SECONDS
  kc delete pod "$old" -n "$ns" --grace-period=0 --force >/dev/null 2>&1
  back=""
  for _ in $(seq 1 120); do
    ready=$(kc get pods -n "$ns" -l "app.kubernetes.io/name=$id,app.kubernetes.io/instance=$release" \
      -o jsonpath='{range .items[*]}{.metadata.name}={.status.conditions[?(@.type=="Ready")].status}{"\n"}{end}' | grep -v "^$old=" | grep -c '=True$')
    if ((ready >= 1)); then back=$((SECONDS - t0)); break; fi
    sleep 1
  done
  sleep 1
  read -r n failed <<<"$(probe_stop "kill-$id")"
  if [[ -n $back ]]; then
    record "$id：強制刪 Pod 後恢復" 通過 "新 Pod ${back} 秒就緒；探測 $n 次、非 200 共 $failed 次（只有一個副本，這段時間打不到是預期）"
  else
    record "$id：強制刪 Pod 後恢復" 未通過 "120 秒內沒有新的就緒 Pod"
  fi
done

report
exit "$fail"
