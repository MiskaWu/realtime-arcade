#!/usr/bin/env bash
# 演練前後檢查其他租戶健康（驗收 H3）。每個網址 GET 一次（不跟隨轉址），2xx 或 3xx 算健康；任何一個不健康就失敗。
# 用法：tenants.sh "<網址，以空白分隔>" <時機（演練前／演練後）>
# 只印序號「租戶 N」不印網址：公開 repo 的執行紀錄是公開的（同 deploy/ci/after-deploy.sh；那支綁著部署文件的記憶體輸出，這裡只要租戶那半）。
set -uo pipefail
(($# == 2)) || { echo "用法：tenants.sh \"<網址>\" <時機>" >&2; exit 2; }
urls=$1 when=$2
why() {
  case $1 in
    6) echo "找不到主機（DNS）" ;; 7) echo "連不上" ;; 28) echo "等待逾時" ;; 35) echo "TLS 交握失敗" ;;
    52) echo "伺服器沒回任何內容" ;; 56) echo "接收中斷" ;; 60) echo "憑證驗不過" ;; *) echo "curl 結束碼 $1" ;;
  esac
}
fail=0
echo "| $when | 結果 | 說明 |"
echo "|---|---|---|"
read -r -a list <<<"$urls"
((${#list[@]})) || { echo "| 其他租戶 | 未通過 | 沒有網址可查（repo secret TENANT_HEALTH_URLS） |"; exit 1; }
i=0
for u in "${list[@]}"; do
  i=$((i + 1))
  [[ $u =~ ^https?:// ]] || { echo "| 租戶 $i | 未通過 | 不是 http(s) 網址 |"; fail=1; continue; }
  code=$(curl -sS -o /dev/null -w '%{http_code}' --max-time 10 --retry 2 --retry-delay 3 "$u" 2>/dev/null)
  rc=$?
  if [[ $code =~ ^[23][0-9][0-9]$ ]]; then echo "| 租戶 $i | 通過 | $code |"
  elif ((rc == 0)); then echo "| 租戶 $i | 未通過 | ${code:-000} |"; fail=1
  else echo "| 租戶 $i | 未通過 | ${code:-000} $(why "$rc") |"; fail=1; fi
done
exit "$fail"
