#!/usr/bin/env bash
# deploy/ci 兩支腳本的回歸測試：用假的 aws 與 curl（放在 PATH 最前面）走過成功與每一種失敗。
# 真的 aws 只能在 main 的 workflow 裡跑（角色的信任條件只收 main），所以這裡是部署前唯一能驗的地方。
set -uo pipefail
here=$(cd "$(dirname "$0")" && pwd)
tmp=$(mktemp -d) || exit 2
trap 'rm -rf "$tmp"' EXIT
mkdir -p "$tmp/bin"

# 假的 aws：FAKE_STATUSES 是每次查狀態依序回的值（用完重複最後一個）；NotYet = 還沒登記，Denied = 沒權限。
cat >"$tmp/bin/aws" <<'EOF'
#!/usr/bin/env bash
state=$FAKE_DIR/polls
case "$*" in
  *send-command*)
    [[ "${FAKE_SEND:-ok}" == ok ]] || { echo "An error occurred (AccessDeniedException)" >&2; exit 254; }
    echo "0b5c4d2e-1111-2222-3333-444455556666" ;;
  *"--query Status"*)
    n=$(cat "$state" 2>/dev/null || echo 0); echo $((n + 1)) >"$state"
    read -r -a seq <<<"$FAKE_STATUSES"
    s=${seq[$n]:-${seq[-1]}}
    case $s in
      NotYet) echo "An error occurred (InvocationDoesNotExist) when calling the GetCommandInvocation operation" >&2; exit 254 ;;
      Denied) echo "An error occurred (AccessDeniedException) when calling the GetCommandInvocation operation" >&2; exit 254 ;;
      *) echo "$s" ;;
    esac ;;
  *StandardOutputContent*) printf '%s\n' "${FAKE_OUTPUT-}" ;;
  *) echo "假 aws 不認得：$*" >&2; exit 99 ;;
esac
EOF
# 假的 curl：FAKE_CODES 是「網址=狀態碼」的清單；狀態碼 000 代表連不上。
cat >"$tmp/bin/curl" <<'EOF'
#!/usr/bin/env bash
url=${*: -1}
for pair in $FAKE_CODES; do
  if [[ "${pair%%=*}" == "$url" ]]; then
    code=${pair#*=}
    printf '%s' "$code"
    [[ "$code" == 000 ]] && { echo "curl: (6) Could not resolve host" >&2; exit 6; }
    exit 0
  fi
done
printf 000; echo "curl: (7) Failed to connect" >&2; exit 7
EOF
chmod +x "$tmp/bin/aws" "$tmp/bin/curl"
export PATH="$tmp/bin:$PATH" FAKE_DIR="$tmp" DEPLOY_POLL_SECONDS=0

fail=0
indent() { local l; while IFS= read -r l; do printf '    %s\n' "$l"; done <<<"$1"; }
# 用法：expect <說明> <應有的結束碼：0 或 非0> <輸出要含的字（空字串 = 不檢查）> -- <指令…>
expect() {
  local name=$1 want=$2 needle=$3
  shift 4
  rm -f "$tmp/polls"
  local got rc
  got=$("$@" 2>&1)
  rc=$?
  if [[ "$want" == 0 && $rc -ne 0 ]] || [[ "$want" != 0 && $rc -eq 0 ]]; then
    echo "未通過  $name：結束碼 $rc"; indent "$got"; fail=1; return
  fi
  if [[ -n "$needle" && "$got" != *"$needle"* ]]; then
    echo "未通過  $name：輸出沒有「$needle」"; indent "$got"; fail=1; return
  fi
  echo "通過    $name"
}

td="$here/tenant-deploy.sh"
o="$tmp/out"
FAKE_OUTPUT=$'pulled\nMemAvailable:   512000 kB' FAKE_STATUSES="NotYet InProgress Success" \
  expect "TenantDeploy：還沒登記、進行中、成功" 0 "MemAvailable" -- "$td" arcade-next i-0abc "$o"
grep -q "MemAvailable:   512000 kB" "$o" || { echo "未通過  TenantDeploy 成功時主機端輸出要寫進檔案"; fail=1; }
FAKE_OUTPUT="boom" FAKE_STATUSES="InProgress Failed" \
  expect "TenantDeploy：主機端失敗" 1 "結束狀態：Failed" -- "$td" arcade-next i-0abc "$o"
FAKE_OUTPUT="" FAKE_STATUSES="TimedOut" \
  expect "TenantDeploy：主機端逾時" 1 "結束狀態：TimedOut" -- "$td" arcade-next i-0abc "$o"
FAKE_OUTPUT="" FAKE_STATUSES="InProgress" DEPLOY_WAIT_SECONDS=0 \
  expect "TenantDeploy：等到上限仍在跑" 1 "仍未結束" -- "$td" arcade-next i-0abc "$o"
FAKE_OUTPUT="" FAKE_STATUSES="NotYet" DEPLOY_WAIT_SECONDS=0 \
  expect "TenantDeploy：等到上限仍未登記" 1 "仍未結束" -- "$td" arcade-next i-0abc "$o"
FAKE_OUTPUT="" FAKE_STATUSES="Denied" \
  expect "TenantDeploy：查狀態沒權限立刻停" 1 "AccessDenied" -- "$td" arcade-next i-0abc "$o"
FAKE_SEND=denied FAKE_STATUSES="Success" \
  expect "TenantDeploy：送出失敗" 1 "送出 TenantDeploy 失敗" -- "$td" arcade-next i-0abc "$o"
FAKE_STATUSES="Success" expect "TenantDeploy：專案名稱不合法" 1 "專案名稱" -- "$td" 'Arcade;rm' i-0abc "$o"
FAKE_STATUSES="Success" expect "TenantDeploy：沒有主機 ID" 1 "DEPLOY_HOST_ID" -- "$td" arcade-next "" "$o"

ad="$here/after-deploy.sh"
printf 'ok\nMemAvailable:   512000 kB\n' >"$tmp/mem-ok"
printf 'ok\nMemAvailable:   204800 kB\n' >"$tmp/mem-low"
printf 'ok\n' >"$tmp/mem-none"
both="https://a.example.com https://b.example.com"
FAKE_CODES="https://a.example.com=200 https://b.example.com=302" \
  expect "部署後：記憶體夠、租戶都健康" 0 "| 主機可用記憶體 | 通過 | 500 MB" -- "$ad" "$tmp/mem-ok" 300 "$both"
FAKE_CODES="https://a.example.com=200 https://b.example.com=200" \
  expect "部署後：記憶體低於安全線" 1 "低於安全線 300 MB" -- "$ad" "$tmp/mem-low" 300 "$both"
FAKE_CODES="https://a.example.com=200 https://b.example.com=200" \
  expect "部署後：輸出沒有記憶體" 1 "沒有 MemAvailable" -- "$ad" "$tmp/mem-none" 300 "$both"
FAKE_CODES="https://a.example.com=200 https://b.example.com=200" \
  expect "部署後：沒有輸出檔" 1 "沒有 MemAvailable" -- "$ad" "$tmp/missing" 300 "$both"
FAKE_CODES="https://a.example.com=200 https://b.example.com=502" \
  expect "部署後：一個租戶回 502" 1 "| https://b.example.com | 未通過 | 502" -- "$ad" "$tmp/mem-ok" 300 "$both"
FAKE_CODES="https://a.example.com=200 https://b.example.com=000" \
  expect "部署後：一個租戶連不上" 1 "Could not resolve host" -- "$ad" "$tmp/mem-ok" 300 "$both"
FAKE_CODES="" expect "部署後：沒設租戶網址" 1 "TENANT_HEALTH_URLS" -- "$ad" "$tmp/mem-ok" 300 ""
FAKE_CODES="" expect "部署後：網址不是 http(s)" 1 "不是 http(s) 網址" -- "$ad" "$tmp/mem-ok" 300 "file:///etc/passwd"
expect "部署後：安全線不是整數" 1 "安全線要是整數" -- "$ad" "$tmp/mem-ok" 3x0 "$both"

if ((fail)); then echo "deploy/ci 測試：有失敗"; exit 1; fi
echo "deploy/ci 測試：全部通過"
