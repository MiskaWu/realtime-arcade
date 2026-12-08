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

if ! "$here/build.sh" "$project" "$image" "$domain" "$tmp/good" >"$tmp/build.log" 2>&1; then
  echo "失敗：範本產生不出部署包"; cat "$tmp/build.log"; exit 1
fi
[[ -f "$tmp/good/bundle.tar.gz" ]] || { echo "失敗：沒有 bundle.tar.gz"; exit 1; }
if tar -tzf "$tmp/good/bundle.tar.gz" | grep -q '__PROJECT__'; then echo "失敗：壓縮檔裡還有沒換掉的 __PROJECT__"; fail=1; fi
if grep -rq '__PROJECT__\|__IMAGE__\|__DOMAIN__' "$tmp/good/$project"; then echo "失敗：產生的檔案還有沒換掉的佔位"; fail=1; fi

if "$here/check.sh" "$tmp/good/$project" "$project" >"$tmp/good.log" 2>&1; then
  echo "通過：範本產生的部署包"
else
  echo "失敗：範本產生的部署包沒通過"; cat "$tmp/good.log"; fail=1
fi

# 案例：名稱｜要對產生出的目錄做的改動（在該目錄裡執行）｜擋下時輸出要包含的字
cases=(
  "少了記憶體上限|sed -i.bak '/^MemoryMax=/d' $project-db.container|MemoryMax"
  "少了 CPU 上限|sed -i.bak '/^CPUQuota=/d' $project-memory-rush@.container|CPUQuota"
  "對外發布埠|printf 'PublishPort=8080:8080\n' >>$project-db.container|PublishPort"
  "映像用 latest|sed -i.bak 's#^Image=.*#Image=docker.io/library/postgres:latest#' $project-db.container|latest"
  "映像沒有標籤|sed -i.bak 's#^Image=.*#Image=docker.io/library/postgres#' $project-db.container|標籤"
  "檔名不是專案名稱開頭|mv $project-db.volume other-db.volume|開頭"
  "對外服務不是範本單元|mv $project-memory-rush@.container $project-memory-rush.container|範本"
  "對外服務沒有健康檢查|sed -i.bak '/^HealthCmd=/d' $project-memory-rush@.container|HealthCmd"
  "對外服務沒有 Notify=healthy|sed -i.bak '/^Notify=/d' $project-memory-rush@.container|Notify=healthy"
  "對外服務沒有網路別名|sed -i.bak '/^NetworkAlias=/d' $project-memory-rush@.container|NetworkAlias"
  "停止等待不比關機總期限長|sed -i.bak 's/^StopTimeout=.*/StopTimeout=60/' $project-memory-rush@.container|StopTimeout"
  "systemd 的停止期限比容器的短|sed -i.bak 's/^TimeoutStopSec=.*/TimeoutStopSec=100/' $project-memory-rush@.container|TimeoutStopSec"
  "資料庫掛上對外網路|printf '[Container]\nNetwork=edge.network\n' >>$project-db.container|edge.network"
  "信任的代理寫成名稱|sed -i.bak 's/^Environment=MR_TRUSTED_PROXIES=.*/Environment=MR_TRUSTED_PROXIES=edge-caddy/' $project-memory-rush@.container|MR_TRUSTED_PROXIES"
  "沒設信任的代理|sed -i.bak '/^Environment=MR_TRUSTED_PROXIES=/d' $project-memory-rush@.container|MR_TRUSTED_PROXIES"
  "開了測試模式|printf '[Container]\nEnvironment=MR_TEST_MODE=1\n' >>$project-memory-rush@.container|MR_TEST_MODE"
  "本專案映像用 shell 形式的健康檢查|sed -i.bak 's#^HealthCmd=.*#HealthCmd=/app/bin/healthcheck#' $project-memory-rush@.container|JSON"
  "站台設定沒帶 X-Real-IP|sed -i.bak '/X-Real-IP/d' $project-site.caddy|X-Real-IP"
  "站台設定沒擋管理路徑|sed -i.bak '/@internal/d' $project-site.caddy|/metrics"
  "前綴底下沒擋管理路徑|sed -i.bak 's#(memory-rush/+)?##' $project-site.caddy|/memory-rush/metrics"
  "管理路徑分大小寫|sed -i.bak 's#internal (?i)#internal #' $project-site.caddy|(?i)"
  "名稱後接其他字元的管理路徑沒擋|sed -i.bak 's#\[^a-z0-9_-]#/#' $project-site.caddy|metrics;x"
  "管理路徑擋到遊戲自己的檔案|sed -i.bak 's#(\[^a-z0-9_-]#(.#' $project-site.caddy|debugger.js"
  "WebSocket 那段的健康檢查改看 /readyz|sed -i.bak 's#health_uri /healthz#health_uri /readyz#' $project-site.caddy|WebSocket 那段的健康檢查"
  "其餘請求那段的健康檢查改看 /healthz|sed -i.bak 's#health_uri /readyz#health_uri /healthz#' $project-site.caddy|其餘請求那段的健康檢查"
  "WebSocket 那段沒帶 X-Real-IP|awk '/header_up X-Real-IP/ && !d { d = 1; next } 1' $project-site.caddy >x.tmp && mv x.tmp $project-site.caddy|WebSocket 那段沒帶"
  "一行寫法的 reverse_proxy 沒帶 X-Real-IP|awk '/^\thandle \/ \{/ { print \"\thandle /extra {\"; print \"\t\treverse_proxy $project-memory-rush-a:8080\"; print \"\t}\" } 1' $project-site.caddy >x.tmp && mv x.tmp $project-site.caddy|reverse_proxy（other）沒帶"
  "X-Real-IP 的值不是 {client_ip}|sed -i.bak 's#header_up X-Real-IP {client_ip}#header_up X-Real-IP {http.request.header.X-Forwarded-For}#' $project-site.caddy|恰好一行 header_up X-Real-IP {client_ip}"
  "X-Real-IP 用附加的寫法|sed -i.bak 's#header_up X-Real-IP#header_up +X-Real-IP#' $project-site.caddy|+x-real-ip"
  "少了結尾斜線不轉址|sed -i.bak '/redir \/memory-rush /d' $project-site.caddy|308"
  "補斜線時丟掉查詢字串|sed -i.bak 's#/memory-rush/{?query} 308#/memory-rush/ 308#' $project-site.caddy|查詢字串"
  "前綴沒剝掉|sed -i.bak 's#handle_path /memory-rush/\*#handle /memory-rush/*#' $project-site.caddy|handle_path"
  "根目錄改成永久轉址|sed -i.bak 's#redir \* /memory-rush/ 302#redir * /memory-rush/ 308#' $project-site.caddy|暫時性"
  "改寫轉給上游的 Host|sed -i.bak 's#lb_try_duration 5s#header_up Host {upstream_hostport}#' $project-site.caddy|Host"
  "站台上游對不上單元的別名|sed -i.bak 's/memory-rush-a:8080/memory-rash-a:8080/' $project-site.caddy|上游"
  "內部網路沒設 Internal|sed -i.bak '/^Internal=/d' $project.network|Internal"
  "沒有備份腳本|rm $project-backup.sh|backup"
)

for c in "${cases[@]}"; do
  IFS='|' read -r name mutate want <<<"$c"
  dir="$tmp/case"
  rm -rf "$dir"; cp -R "$tmp/good/$project" "$dir"
  (cd "$dir" && eval "$mutate" && rm -f ./*.bak) || { echo "失敗：「$name」的改動本身沒成功"; fail=1; continue; }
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
