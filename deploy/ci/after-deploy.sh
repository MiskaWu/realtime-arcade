#!/usr/bin/env bash
# 部署後檢查（驗收 E7）：其他租戶健康、主機可用記憶體高於安全線。結果印成 Markdown 表（workflow 接到摘要），任一項不過就失敗。
# 用法：after-deploy.sh <部署文件 TenantDeploy-<專案> 的主機端輸出檔> <安全線 MB> "<其他租戶的網址，以空白分隔>"
# 主機可用記憶體從部署文件的輸出讀「MemAvailable: <數字> kB」（/proc/meminfo 的格式）：部署角色只能執行自己專案的部署文件，
# 沒有別的管道讀主機狀態。文件在部署後印這一行（deploy/README.md「部署文件」）；輸出沒有這一行就算未通過。
# 其他租戶：每個網址 GET 一次（不跟隨轉址），回 2xx 或 3xx 算健康；結果只印序號「租戶 N」，不印網址。
set -uo pipefail

die() { echo "after-deploy.sh：$*" >&2; exit 2; }
(($# == 3)) || die "用法：after-deploy.sh <輸出檔> <安全線 MB> \"<其他租戶網址>\""
out=$1 floor=$2 urls=$3
[[ "$floor" =~ ^[0-9]+$ ]] || die "安全線要是整數 MB：$floor"

fail=0
echo "| 檢查 | 結果 | 說明 |"
echo "|---|---|---|"

kb=
[[ -f "$out" ]] && kb=$(awk '$1 == "MemAvailable:" && $2 ~ /^[0-9]+$/ { print $2; exit }' "$out")
if [[ -z "$kb" ]]; then
  echo "| 主機可用記憶體 | 未通過 | 部署文件的輸出沒有 MemAvailable，無法確認 |"
  fail=1
elif ((kb / 1024 < floor)); then
  echo "| 主機可用記憶體 | 未通過 | $((kb / 1024)) MB，低於安全線 $floor MB |"
  fail=1
else
  echo "| 主機可用記憶體 | 通過 | $((kb / 1024)) MB（安全線 $floor MB） |"
fi

# 其他租戶只印序號：公開 repo 的執行紀錄與摘要是公開的，別人的網址與主機名不該出現在這裡。序號照 secret 裡的順序，從 1 起算
# （deploy/README.md「要先有的 repo secrets」）。連不上時也不印 curl 的錯誤訊息（裡面有主機名），只把結束碼翻成類別。
why() {
  case $1 in
    6) echo "找不到主機（DNS）" ;;
    7) echo "連不上" ;;
    28) echo "等待逾時" ;;
    35) echo "TLS 交握失敗" ;;
    52) echo "伺服器沒回任何內容" ;;
    56) echo "接收中斷" ;;
    60) echo "憑證驗不過" ;;
    *) echo "curl 結束碼 $1" ;;
  esac
}
read -r -a list <<<"$urls"
if ((${#list[@]} == 0)); then
  echo "| 其他租戶 | 未通過 | 沒有網址可查（repo secret TENANT_HEALTH_URLS） |"
  fail=1
fi
i=0
for u in "${list[@]}"; do
  i=$((i + 1))
  [[ "$u" =~ ^https?:// ]] || { echo "| 租戶 $i | 未通過 | 不是 http(s) 網址 |"; fail=1; continue; }
  code=$(curl -sS -o /dev/null -w '%{http_code}' --max-time 10 --retry 2 --retry-delay 3 "$u" 2>/dev/null)
  rc=$?
  if [[ "$code" =~ ^[23][0-9][0-9]$ ]]; then
    echo "| 租戶 $i | 通過 | $code |"
  elif ((rc == 0)); then
    echo "| 租戶 $i | 未通過 | ${code:-000} |"
    fail=1
  else
    echo "| 租戶 $i | 未通過 | ${code:-000} $(why "$rc") |"
    fail=1
  fi
done
exit "$fail"
