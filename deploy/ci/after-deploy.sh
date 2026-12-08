#!/usr/bin/env bash
# 部署後檢查（驗收 E7）：其他租戶健康、主機可用記憶體高於安全線。結果印成 Markdown 表（workflow 接到摘要），任一項不過就失敗。
# 用法：after-deploy.sh <TenantDeploy 的主機端輸出檔> <安全線 MB> "<其他租戶的網址，以空白分隔>"
# 主機可用記憶體從 TenantDeploy 的輸出讀「MemAvailable: <數字> kB」（/proc/meminfo 的格式）：部署角色只能執行 TenantDeploy，
# 沒有別的管道讀主機狀態。輸出沒有這一行就算未通過——這是假設，待對照平台說明（deploy/README.md）。
# 其他租戶：每個網址 GET 一次（不跟隨轉址），回 2xx 或 3xx 算健康。
set -uo pipefail

die() { echo "after-deploy.sh：$*" >&2; exit 2; }
(($# == 3)) || die "用法：after-deploy.sh <輸出檔> <安全線 MB> \"<其他租戶網址>\""
out=$1 floor=$2 urls=$3
[[ "$floor" =~ ^[0-9]+$ ]] || die "安全線要是整數 MB：$floor"
err=$(mktemp) || die "建不了暫存檔"
trap 'rm -f "$err"' EXIT

fail=0
echo "| 檢查 | 結果 | 說明 |"
echo "|---|---|---|"

kb=
[[ -f "$out" ]] && kb=$(awk '$1 == "MemAvailable:" && $2 ~ /^[0-9]+$/ { print $2; exit }' "$out")
if [[ -z "$kb" ]]; then
  echo "| 主機可用記憶體 | 未通過 | TenantDeploy 的輸出沒有 MemAvailable，無法確認 |"
  fail=1
elif ((kb / 1024 < floor)); then
  echo "| 主機可用記憶體 | 未通過 | $((kb / 1024)) MB，低於安全線 $floor MB |"
  fail=1
else
  echo "| 主機可用記憶體 | 通過 | $((kb / 1024)) MB（安全線 $floor MB） |"
fi

read -r -a list <<<"$urls"
if ((${#list[@]} == 0)); then
  echo "| 其他租戶 | 未通過 | 沒有網址可查（repo 變數 TENANT_HEALTH_URLS） |"
  fail=1
fi
for u in "${list[@]}"; do
  [[ "$u" =~ ^https?:// ]] || { echo "| $u | 未通過 | 不是 http(s) 網址 |"; fail=1; continue; }
  code=$(curl -sS -o /dev/null -w '%{http_code}' --max-time 10 --retry 2 --retry-delay 3 "$u" 2>"$err")
  if [[ "$code" =~ ^[23][0-9][0-9]$ ]]; then
    echo "| $u | 通過 | $code |"
  else
    why=$(head -n1 "$err" | tr '|' '/')
    echo "| $u | 未通過 | ${code:-000} ${why} |"
    fail=1
  fi
done
exit "$fail"
