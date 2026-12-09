#!/usr/bin/env bash
# deploy/ci 腳本的回歸測試：用假的 aws、curl、docker（放在 PATH 最前面）走過成功與每一種失敗。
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
    printf '%s\n' "$@" >"$FAKE_DIR/send-args" # 一行一個參數，測試拿來查文件名與有沒有帶參數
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
  *StandardErrorContent*) printf "%s\n" "${FAKE_STDERR-}" ;;
  *) echo "假 aws 不認得：$*" >&2; exit 99 ;;
esac
EOF
# 假的 curl：FAKE_CODES 是「網址=狀態碼」的清單；狀態碼 000 代表連不上。
cat >"$tmp/bin/curl" <<'EOF'
#!/usr/bin/env bash
url=${*: -1}
if [[ "$url" == *audience=* ]]; then
  [[ -n "${FAKE_OIDC-}" ]] || { echo "curl: (22) The requested URL returned error: 403" >&2; exit 22; }
  printf '%s' "$FAKE_OIDC"; exit 0
fi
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
# 假的 docker：倉庫與本機映像各一個目錄，每個參照一個檔，內容是「revision 摘要」（還沒推過的本機映像摘要是 -）。
# FAKE_MANIFEST_ERR：查倉庫改回這段錯誤（權限、網路）；FAKE_PUSH=denied：推送被拒；
# FAKE_USER、FAKE_PLATFORM、FAKE_REV：本機沒有這個參照時 image inspect 回的值（映像檢查用）。
cat >"$tmp/bin/docker" <<'EOF'
#!/usr/bin/env bash
reg=$FAKE_DIR/registry loc=$FAKE_DIR/local
mkdir -p "$reg" "$loc"
key() { tr '/:@' '___' <<<"$1"; }
get() { cat "$1/$(key "$2")" 2>/dev/null; }
case "$1 ${2-}" in
  "manifest inspect")
    [[ -z "${FAKE_MANIFEST_ERR-}" ]] || { echo "$FAKE_MANIFEST_ERR" >&2; exit 1; }
    [[ -f "$reg/$(key "$3")" ]] && { echo '{}'; exit 0; }
    echo "no such manifest: $3" >&2; exit 1 ;;
  "pull "*)
    v=$(get "$reg" "$2") || { echo "Error response from daemon: manifest unknown" >&2; exit 1; }
    echo "$v" >"$loc/$(key "$2")" ;;
  "load ")
    rev=$(sed -n 's/^rev=//p')
    [[ -n "$rev" ]] || { echo "invalid tar header" >&2; exit 1; }
    echo "$rev -" >"$loc/$(key localhost/realtime-arcade:next)"
    echo "Loaded image: localhost/realtime-arcade:next" ;;
  "tag "*)
    v=$(get "$loc" "$2") || { echo "No such image: $2" >&2; exit 1; }
    echo "$v" >"$loc/$(key "$3")" ;;
  "push "*)
    [[ "${FAKE_PUSH-ok}" == ok ]] || { echo "denied: not authorized" >&2; exit 1; }
    [[ -f "$reg/$(key "$2")" ]] && { echo "tag invalid: the repository is immutable" >&2; exit 1; }
    read -r rev _ <<<"$(get "$loc" "$2")"
    d=sha256:$(cut -c1-64 <<<"$rev$rev")
    echo "$rev $d" >"$reg/$(key "$2")"
    echo "$rev $d" >"$loc/$(key "$2")"
    echo "${2##*:}: digest: $d size: 1" ;;
  "image inspect")
    fmt=$4 ref=$5
    [[ "$fmt" == *Config.User* ]] && { echo "${FAKE_USER-65532:65532}"; exit 0; }
    [[ "$fmt" == *Architecture* ]] && { echo "${FAKE_PLATFORM-linux/arm64}"; exit 0; }
    if ! v=$(get "$loc" "$ref"); then
      [[ -n "${FAKE_REV-}" ]] || { echo "Error: No such image: $ref" >&2; exit 1; }
      v="$FAKE_REV -"
    fi
    read -r rev d <<<"$v"
    [[ "$fmt" == *revision* ]] && { echo "$rev"; exit 0; }
    [[ "$fmt" == *RepoDigests* ]] && { [[ "$d" == - ]] || echo "${ref%:*}@$d"; exit 0; }
    echo "假 docker 不認得的格式：$fmt" >&2; exit 99 ;;
  *) echo "假 docker 不認得：$*" >&2; exit 99 ;;
esac
EOF
chmod +x "$tmp/bin/aws" "$tmp/bin/curl" "$tmp/bin/docker"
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
# 每個專案一份寫死專案的文件 TenantDeploy-<專案>（aws-infra 照 #41 資安 S1）：文件名對、不帶 --parameters。
sent() { # 用法：sent <應有的文件名>；檢查上一次 send-command 的參數
  local doc
  doc=$(grep -A1 -x -- --document-name "$tmp/send-args" 2>/dev/null | tail -n 1)
  if [[ "$doc" != "$1" ]]; then echo "未通過  送出的文件名是「$doc」，要「$1」"; fail=1; return; fi
  if grep -qx -- --parameters "$tmp/send-args"; then echo "未通過  $1 已寫死專案，不能再帶 --parameters"; fail=1; return; fi
  echo "通過    TenantDeploy：送出 $1、不帶參數"
}
sent TenantDeploy-arcade-next
FAKE_OUTPUT=$'MemAvailable:   512000 kB' FAKE_STATUSES="Success" \
  expect "TenantDeploy：正式專案成功" 0 "TenantDeploy-arcade 成功" -- "$td" arcade i-0abc "$o"
sent TenantDeploy-arcade
FAKE_OUTPUT="boom" FAKE_STDERR="tenant-deploy: quadlet/ 裡不能有隱藏檔" FAKE_STATUSES="InProgress Failed" \
  expect "TenantDeploy：主機端失敗時印出主機端的錯誤輸出" 1 "quadlet/ 裡不能有隱藏檔" -- "$td" arcade-next i-0abc "$o"
FAKE_OUTPUT="" FAKE_STDERR="timed out" FAKE_STATUSES="TimedOut" \
  expect "TenantDeploy：主機端逾時，錯誤輸出也印" 1 "timed out" -- "$td" arcade-next i-0abc "$o"
rm -f "$tmp/polls"
got=$(FAKE_OUTPUT=ok FAKE_STDERR="成功時不該出現" FAKE_STATUSES=Success "$td" arcade-next i-0abc "$o" 2>&1)
rc=$?
# 等待上限要比部署文件的主機端逾時（aws-infra infra/ci-deploy.tf 的 timeoutSeconds = 900）長，否則接近逾時的部署會被誤報成「仍未結束」。
w=$(sed -nE 's/.*最多等 ([0-9]+) 秒.*/\1/p' <<<"$got")
if ((rc != 0)) || [[ "$got" == *成功時不該出現* ]]; then
  echo "未通過  TenantDeploy 成功時不印錯誤輸出（結束碼 $rc）"; indent "$got"; fail=1
elif ! [[ "$w" =~ ^[0-9]+$ ]] || ((w < 960)); then
  echo "未通過  TenantDeploy 預設等待上限「$w」要 960 秒以上"; fail=1
else
  echo "通過    TenantDeploy：成功時不印錯誤輸出；預設等待上限 $w 秒，比主機端逾時 900 秒長"
fi
FAKE_OUTPUT="" FAKE_STATUSES="InProgress" DEPLOY_WAIT_SECONDS=0 \
  expect "TenantDeploy：等到上限仍在跑" 1 "仍未結束" -- "$td" arcade-next i-0abc "$o"
FAKE_OUTPUT="" FAKE_STATUSES="NotYet" DEPLOY_WAIT_SECONDS=0 \
  expect "TenantDeploy：等到上限仍未登記" 1 "仍未結束" -- "$td" arcade-next i-0abc "$o"
FAKE_OUTPUT="" FAKE_STATUSES="Denied" \
  expect "TenantDeploy：查狀態沒權限立刻停" 1 "AccessDenied" -- "$td" arcade-next i-0abc "$o"
FAKE_SEND=denied FAKE_STATUSES="Success" \
  expect "TenantDeploy：送出失敗" 1 "送出 TenantDeploy-arcade-next 失敗" -- "$td" arcade-next i-0abc "$o"
FAKE_STATUSES="Success" expect "TenantDeploy：專案名稱不合法" 1 "專案名稱" -- "$td" 'Arcade;rm' i-0abc "$o"
FAKE_STATUSES="Success" expect "TenantDeploy：沒有主機 ID" 1 "DEPLOY_HOST_ID" -- "$td" arcade-next "" "$o"

ad="$here/after-deploy.sh"
printf 'ok\nMemAvailable:   512000 kB\n' >"$tmp/mem-ok"
printf 'ok\nMemAvailable:   204800 kB\n' >"$tmp/mem-low"
printf 'ok\n' >"$tmp/mem-none"
both="https://a.example.com https://b.example.com"
FAKE_CODES="https://a.example.com=200 https://b.example.com=302" \
  expect "部署後：記憶體夠、租戶都健康" 0 "| 租戶 2 | 通過 | 302 |" -- "$ad" "$tmp/mem-ok" 300 "$both"
FAKE_CODES="https://a.example.com=200 https://b.example.com=200" \
  expect "部署後：記憶體低於安全線" 1 "低於安全線 300 MB" -- "$ad" "$tmp/mem-low" 300 "$both"
FAKE_CODES="https://a.example.com=200 https://b.example.com=200" \
  expect "部署後：輸出沒有記憶體" 1 "沒有 MemAvailable" -- "$ad" "$tmp/mem-none" 300 "$both"
FAKE_CODES="https://a.example.com=200 https://b.example.com=200" \
  expect "部署後：沒有輸出檔" 1 "沒有 MemAvailable" -- "$ad" "$tmp/missing" 300 "$both"
FAKE_CODES="https://a.example.com=200 https://b.example.com=502" \
  expect "部署後：一個租戶回 502" 1 "| 租戶 2 | 未通過 | 502 |" -- "$ad" "$tmp/mem-ok" 300 "$both"
FAKE_CODES="https://a.example.com=200 https://b.example.com=000" \
  expect "部署後：一個租戶連不上" 1 "| 租戶 2 | 未通過 | 000 找不到主機" -- "$ad" "$tmp/mem-ok" 300 "$both"
FAKE_CODES="" expect "部署後：沒設租戶網址" 1 "TENANT_HEALTH_URLS" -- "$ad" "$tmp/mem-ok" 300 ""
FAKE_CODES="" expect "部署後：網址不是 http(s)" 1 "| 租戶 1 | 未通過 | 不是 http(s) 網址 |" -- "$ad" "$tmp/mem-ok" 300 "file:///etc/passwd"
expect "部署後：安全線不是整數" 1 "安全線要是整數" -- "$ad" "$tmp/mem-ok" 3x0 "$both"
# 公開 repo 的執行紀錄與摘要是公開的：其他租戶的網址與主機名一律不印，只印序號（照變數裡的順序）。
# 照 workflow 的接法把輸出 tee 進摘要；標準錯誤也併進來一起查（執行紀錄裡看得到它）。
many="https://a.example.com/healthz https://b.example.com http://c.example.com:8080/x file:///etc/passwd https://d.example.com"
rm -f "$tmp/summary"
got=$(FAKE_CODES="https://a.example.com/healthz=200 https://b.example.com=502 http://c.example.com:8080/x=000" \
  "$ad" "$tmp/mem-ok" 300 "$many" 2>&1 | tee -a "$tmp/summary"; exit "${PIPESTATUS[0]}")
rc=$?
want=$'| 租戶 1 | 通過 | 200 |\n| 租戶 2 | 未通過 | 502 |\n| 租戶 3 | 未通過 | 000 找不到主機（DNS） |\n| 租戶 4 | 未通過 | 不是 http(s) 網址 |\n| 租戶 5 | 未通過 | 000 連不上 |'
if ((rc != 1)); then
  echo "未通過  部署後：不印網址，結束碼 $rc"; indent "$got"; fail=1
elif LC_ALL=C grep -qE 'example|passwd|https?:|file:' <<<"$got" || LC_ALL=C grep -qE 'example|passwd|https?:|file:' "$tmp/summary"; then
  echo "未通過  部署後：輸出或摘要含其他租戶的網址"; indent "$got"; fail=1
elif [[ "$(grep '租戶 [0-9]' <<<"$got")" != "$want" ]]; then
  echo "未通過  部署後：租戶序號要照變數裡的順序"; indent "$got"; fail=1
else
  echo "通過    部署後：輸出與摘要只有租戶序號，不含網址與主機名"
fi

sha=0123456789abcdef0123456789abcdef01234567
other=fedcba9876543210fedcba9876543210fedcba98
repo=registry.example.com/arcade-next
dig() { printf 'sha256:%s' "$(cut -c1-64 <<<"$1$1")"; } # 和假 docker 推送時算的摘要相同
fresh() { rm -rf "$tmp/registry" "$tmp/local"; mkdir -p "$tmp/registry" "$tmp/local"; }
seed() { echo "$2 $(dig "$2")" >"$tmp/registry/$(tr '/:@' '___' <<<"$1")"; } # 倉庫裡先放一個參照，$2 是它的 revision
in_registry() { [[ -f "$tmp/registry/$(tr '/:@' '___' <<<"$1")" ]] || { echo "未通過  倉庫裡應該要有 $1"; fail=1; }; }

ci_="$here/check-image.sh"
img=localhost/realtime-arcade:ci
FAKE_REV=$sha expect "映像檢查：非 root、arm64、revision 是這次的 commit" 0 "映像檢查通過" -- "$ci_" "$img" linux/arm64 "$sha"
FAKE_REV=$sha FAKE_USER=root expect "映像檢查：以 root 執行" 1 "以 root 執行" -- "$ci_" "$img" linux/arm64 "$sha"
FAKE_REV=$sha FAKE_USER=0:0 expect "映像檢查：UID 0" 1 "以 root 執行" -- "$ci_" "$img" linux/arm64 "$sha"
FAKE_REV=$sha FAKE_USER="" expect "映像檢查：沒設使用者（等於 root）" 1 "以 root 執行" -- "$ci_" "$img" linux/arm64 "$sha"
FAKE_REV=$sha FAKE_PLATFORM=linux/amd64 expect "映像檢查：平台不對" 1 "要 linux/arm64" -- "$ci_" "$img" linux/arm64 "$sha"
FAKE_REV=$other expect "映像檢查：revision 不是這次的 commit" 1 "不是這次的 commit" -- "$ci_" "$img" linux/arm64 "$sha"
expect "映像檢查：沒有這個映像" 1 "讀不到映像" -- "$ci_" "$img" linux/arm64 "$sha"

pi="$here/push-image.sh"
printf 'rev=%s\n' "$sha" | gzip >"$tmp/img-ok.tar.gz"
printf 'rev=%s\n' "$other" | gzip >"$tmp/img-other.tar.gz"
fresh; expect "推映像：新標籤，載入、推送、印出標籤與摘要" 0 "digest=$(dig "$sha")" -- "$pi" "$tmp/img-ok.tar.gz" "$repo" "$sha"
in_registry "$repo:sha-0123456"
fresh; seed "$repo:sha-0123456" "$sha"
expect "推映像：重跑時倉庫已有同 commit 的標籤，沿用不重推" 0 "沿用倉庫裡的 sha-0123456" -- "$pi" "$tmp/img-ok.tar.gz" "$repo" "$sha"
fresh; seed "$repo:sha-0123456" "$other"
expect "推映像：短 SHA 撞號，不覆寫" 1 "短 SHA 撞號" -- "$pi" "$tmp/img-ok.tar.gz" "$repo" "$sha"
fresh; expect "推映像：產物裡的映像不是這個 commit 建的" 1 "不是 $sha" -- "$pi" "$tmp/img-other.tar.gz" "$repo" "$sha"
fresh; FAKE_MANIFEST_ERR="unauthorized: authentication required" \
  expect "推映像：查不出標籤在不在，不當成「沒有」去推" 1 "查不出倉庫裡有沒有 sha-0123456" -- "$pi" "$tmp/img-ok.tar.gz" "$repo" "$sha"
fresh; FAKE_PUSH=denied expect "推映像：推送被拒" 1 "推送 sha-0123456 失敗" -- "$pi" "$tmp/img-ok.tar.gz" "$repo" "$sha"
fresh; expect "推映像：正式環境另加 vX.Y.Z" 0 "tag=sha-0123456" -- "$pi" "$tmp/img-ok.tar.gz" "$repo" "$sha" v1.2.3
in_registry "$repo:v1.2.3"
fresh; seed "$repo:sha-0123456" "$sha"; seed "$repo:v1.2.3" "$sha"
expect "推映像：重跑時兩個標籤都在且是同一份" 0 "和 sha-0123456 是同一份" -- "$pi" "$tmp/img-ok.tar.gz" "$repo" "$sha" v1.2.3
fresh; seed "$repo:v1.2.3" "$other"
expect "推映像：vX.Y.Z 已指向別的映像，不覆寫" 1 "v1.2.3 已指向別的映像" -- "$pi" "$tmp/img-ok.tar.gz" "$repo" "$sha" v1.2.3
expect "推映像：額外標籤不是 vX.Y.Z" 1 "只收 vX.Y.Z" -- "$pi" "$tmp/img-ok.tar.gz" "$repo" "$sha" latest
expect "推映像：commit 不是 40 碼" 1 "40 碼" -- "$pi" "$tmp/img-ok.tar.gz" "$repo" abc1234
expect "推映像：倉庫帶了標籤" 1 "不帶標籤" -- "$pi" "$tmp/img-ok.tar.gz" "$repo:latest" "$sha"
# repo secret 若只填倉庫名稱（沒有登錄位址），docker 會把它當成 Docker Hub 的映像去推：在推之前就擋下。
fresh; expect "推映像：倉庫只有名稱、沒有登錄位址" 1 "登錄位址" -- "$pi" "$tmp/img-ok.tar.gz" arcade-next "$sha"
fresh; expect "推映像：第一段不是主機名稱" 1 "登錄位址" -- "$pi" "$tmp/img-ok.tar.gz" library/arcade-next "$sha"

oc="$here/oidc-claims.sh"
b64url() { base64 | tr -d '\n=' | tr '/+' '_-'; }
# 讓編出來的內容同時有 - 與 _、而且長度不是 4 的倍數（要補 =），解碼的三個步驟都走得到
for pad in "" a aa aaa ab abc; do
  claims='{"sub":"repo:o/r:ref:refs/heads/main","ref":"refs/heads/main","job_workflow_ref":"o/r/.github/workflows/image.yml@refs/heads/main","actor":"someone","x":"???>>>'"$pad"'"}'
  enc=$(printf '%s' "$claims" | b64url)
  [[ "$enc" == *-* && "$enc" == *_* ]] && ((${#enc} % 4)) && break
done
if ! [[ "$enc" == *-* && "$enc" == *_* ]] || ! ((${#enc} % 4)); then echo "未通過  OIDC 測試資料沒湊出 - 與 _ 又要補齊的內容"; fail=1; fi
tok="{\"value\":\"eyJhbGciOiJSUzI1NiJ9.$enc.c2ln\"}"
oidc_env=(ACTIONS_ID_TOKEN_REQUEST_URL="https://token.example/?api-version=2.0" ACTIONS_ID_TOKEN_REQUEST_TOKEN=t)
FAKE_OIDC=$tok expect "OIDC：印出 job_workflow_ref" 0 '"job_workflow_ref": "o/r/.github/workflows/image.yml@refs/heads/main"' -- env "${oidc_env[@]}" "$oc"
out=$(env FAKE_OIDC="$tok" "${oidc_env[@]}" "$oc" 2>&1)
[[ "$out" == *'"sub": "repo:o/r:ref:refs/heads/main"'* && "$out" == *'"ref": "refs/heads/main"'* && "$out" != *someone* ]] ||
  { echo "未通過  OIDC：要印 sub 與 ref、不印其他 claim"; indent "$out"; fail=1; }
FAKE_OIDC=$tok expect "OIDC：job 沒有 id-token 權限" 1 "id-token: write" -- env -u ACTIONS_ID_TOKEN_REQUEST_URL "$oc"
FAKE_OIDC='{"oops":1}' expect "OIDC：回應裡沒有權杖" 1 "沒有權杖" -- env "${oidc_env[@]}" "$oc"
expect "OIDC：端點回錯誤" 1 "取不到 OIDC 權杖" -- env "${oidc_env[@]}" "$oc"

# 部署 job 的第一步：secrets 都要設了；GitHub 只遮蔽秘密的完整值，子字串要自己遮（D-2026-12-08-B-02）
rs=$here/deploy-ids.sh
sec_env=(ARCADE_NEXT_PUSH_ROLE=arn:role/push ARCADE_NEXT_REPOSITORY=reg.example/arcade-next
  TENANT_HEALTH_URLS="https://a.example/healthz https://b.example/")
expect "secrets：都設了" 0 "::add-mask::reg.example" -- env "${sec_env[@]}" "$rs" ARCADE_NEXT_PUSH_ROLE ARCADE_NEXT_REPOSITORY TENANT_HEALTH_URLS
out=$(env "${sec_env[@]}" "$rs" ARCADE_NEXT_PUSH_ROLE ARCADE_NEXT_REPOSITORY TENANT_HEALTH_URLS 2>&1)
[[ "$out" == *"::add-mask::https://a.example/healthz"* && "$out" == *"::add-mask::https://b.example/"* ]] ||
  { echo "未通過  secrets：租戶網址要一個一個遮"; indent "$out"; fail=1; }
if grep -v '^::add-mask::' <<<"$out" | grep -qE 'example|arn:'; then
  echo "未通過  secrets：遮蔽指令以外的輸出不能有值"; indent "$out"; fail=1
fi
expect "secrets：少了就明確失敗並說出名稱" 1 "沒設 repo secret ARCADE_NEXT_DEPLOY_ROLE" -- \
  env "${sec_env[@]}" ARCADE_NEXT_DEPLOY_ROLE= "$rs" ARCADE_NEXT_DEPLOY_ROLE ARCADE_NEXT_REPOSITORY DEPLOY_HOST_ID
out=$(env -u DEPLOY_HOST_ID "${sec_env[@]}" ARCADE_NEXT_DEPLOY_ROLE= "$rs" ARCADE_NEXT_DEPLOY_ROLE ARCADE_NEXT_REPOSITORY DEPLOY_HOST_ID 2>&1)
[[ "$out" == *"沒設 repo secret DEPLOY_HOST_ID"* && "$out" == *"沒設 repo secret ARCADE_NEXT_DEPLOY_ROLE"* && "$out" != *"沒設 repo secret ARCADE_NEXT_REPOSITORY"* ]] ||
  { echo "未通過  secrets：少了幾個就列出幾個"; indent "$out"; fail=1; }
expect "secrets：沒給名稱" 1 "用法" -- "$rs"
expect "secrets：名稱不合格" 1 "名稱不合格" -- "$rs" 'X;rm'
# 部署後檢查只讀第一行：寫成多行時第二行以後的租戶會被靜默略過，所以一開始就擋（#62 第二輪）
out=$(env TENANT_HEALTH_URLS=$'https://a.example/healthz\nhttps://b.example/' "$rs" TENANT_HEALTH_URLS 2>&1)
rc=$?
if ((rc == 0)) || [[ "$out" != *"TENANT_HEALTH_URLS 要寫在同一行"* ]] || grep -v '^::add-mask::' <<<"$out" | grep -q 'example'; then
  echo "未通過  secrets：租戶網址有換行要失敗、說出原因、不印網址（結束碼 $rc）"; indent "$out"; fail=1
else
  echo "通過    secrets：租戶網址有換行要失敗、說出原因、不印網址"
fi

# 這次部署收哪些服務（services.sh）：臨時 repo 加 make 替身。遊戲：預備環境是宣告了 server 的扣掉暫停清單，正式環境是上架清單裡的；
# 平台服務（deploy/services.json）：宣告了 server、envs 列了這個環境的。
gr="$tmp/games-repo"
mkdir -p "$gr/deploy/ci" "$gr/release" "$gr/games/memory-rush" "$gr/games/baccarat" "$gr/games/slots" "$tmp/games-bin"
cp "$here/services.sh" "$gr/deploy/ci/services.sh" 2>/dev/null
cat >"$tmp/games-bin/make" <<'EOF'
#!/usr/bin/env bash
[[ " $* " == *" print-games "* && -z "${GAME+x}" && -z "${MAKEFLAGS+x}" ]] || { echo "make 替身：沒預期的呼叫 $*" >&2; exit 3; }
[[ -z "${FAKE_MAKE_FAIL-}" ]] || { echo "make 替身：失敗" >&2; exit 2; }
case " $* " in
  *" CAPS=server "*) echo "${FAKE_SERVER_GAMES-memory-rush}" ;;
  *" CAPS=server web "*) echo "${FAKE_WEB_GAMES-memory-rush}" ;;
  *) echo "make 替身：沒預期的能力 $*" >&2; exit 3 ;;
esac
EOF
chmod +x "$tmp/games-bin/make"
# games <名稱> <預期結束碼> <輸出要等於（失敗時是要含）> -- <services.sh 參數…>；暫停清單、上架清單、平台服務的宣告由呼叫前的 skip_list、manifest、decl 寫
games() {
  local name=$1 want=$2 text=$3 out rc=0
  shift 4
  out=$(PATH="$tmp/games-bin:$PATH" "$gr/deploy/ci/services.sh" "$@" 2>&1) || rc=$?
  if ((want == 0)) && [[ "$rc" == 0 && "$out" == "$text" ]]; then echo "通過    服務清單：$name"
  elif ((want != 0)) && [[ "$rc" != 0 && "$out" == *"$text"* ]]; then echo "通過    服務清單：$name"
  else echo "未通過  服務清單：$name（結束碼 $rc，要 $want；輸出要有「$text」）"; indent "$out"; fail=1; fi
}
skip_list() { printf "# 註解\n%s\n" "$*" >"$gr/deploy/next-skip-games.txt"; }
manifest() { printf "%s" "$1" >"$gr/release/manifest.json"; }
decl() { printf '{"services":[%s]}' "$1" >"$gr/deploy/services.json"; }
gm_server() { mkdir -p "$gr/platform/gm/cmd/server" && echo 'package main' >"$gr/platform/gm/cmd/server/main.go"; }
three="baccarat memory-rush slots"
decl ""
skip_list ""; rm -f "$gr/release/manifest.json"
games "預備：現在只有搶記憶體" 0 "memory-rush" -- next list
games "預備：現在沒有要略過的" 0 "" -- next skipped
GAME=slots MAKEFLAGS=" -- GAME=slots" games "預備：外面的 GAME 不會把清單縮小" 0 "memory-rush" -- next list
FAKE_SERVER_GAMES=$three games "預備：三款都宣告就三款" 0 "$three" -- next list
FAKE_SERVER_GAMES=$three games "預備：每款一個網址" 0 "baccarat=https://n.example.com/baccarat/ memory-rush=https://n.example.com/memory-rush/ slots=https://n.example.com/slots/" -- next urls n.example.com
skip_list "baccarat  # 12/9 起不來"
FAKE_SERVER_GAMES=$three games "預備：暫停清單裡的不放" 0 "memory-rush slots" -- next list
FAKE_SERVER_GAMES=$three games "預備：暫停的那款交給 L6 略過" 0 "baccarat" -- next skipped
games "預備：暫停清單寫了沒宣告 server 的（打錯字）" 1 "baccarat" -- next list
skip_list "memory-rush"
games "預備：不能暫停搶記憶體" 1 "memory-rush" -- next list
skip_list ""
FAKE_MAKE_FAIL=1 games "讀不到能力宣告" 1 "能力宣告" -- next list
FAKE_SERVER_GAMES="" games "沒有任何遊戲宣告 server" 1 "能力宣告" -- next list
games "正式：沒有上架清單" 1 "release/manifest.json" -- prod list
manifest "{\"version\":\"v1.0.0\",\"games\":[{\"id\":\"memory-rush\"}]}"
FAKE_SERVER_GAMES=$three games "正式：沒上架的不放" 0 "memory-rush" -- prod list
FAKE_SERVER_GAMES=$three games "正式：沒上架的交給 L6 略過" 0 "baccarat slots" -- prod skipped
manifest "{\"games\":[\"memory-rush\",\"slots\"]}"
FAKE_SERVER_GAMES=$three games "正式：清單寫成字串也收" 0 "memory-rush slots" -- prod list
games "正式：上架了卻沒有伺服器" 1 "slots" -- prod list
skip_list "slots"
FAKE_SERVER_GAMES=$three games "正式：不看預備環境的暫停清單" 0 "memory-rush slots" -- prod list
manifest "{\"games\":[\"slots\"]}"
FAKE_SERVER_GAMES=$three games "正式：沒有搶記憶體" 1 "memory-rush" -- prod list
manifest "{"
games "正式：上架清單不是 JSON" 1 "release/manifest.json" -- prod list
skip_list ""
# 上架了哪些（大廳用來決定標不標「預覽版」）：沒有上架清單就是一款都沒有，不看能力宣告
rm -f "$gr/release/manifest.json"
FAKE_MAKE_FAIL=1 games "上架的：沒有上架清單就是空的" 0 "" -- released
manifest "{\"version\":\"v1.0.0\",\"games\":[{\"id\":\"memory-rush\"},\"slots\"]}"
FAKE_MAKE_FAIL=1 games "上架的：照上架清單，物件與字串都收" 0 "memory-rush slots" -- released
manifest "{"
games "上架的：上架清單不是 JSON" 1 "release/manifest.json" -- released
manifest '{"games":["../x"]}'
games "上架的：名稱不合法" 1 "名稱" -- released
games "上架的：多給參數" 1 "用法" -- released next
rm -f "$gr/release/manifest.json"
games "環境名稱打錯" 1 "用法" -- staging list
games "網域不合法" 1 "網域" -- next urls "a b"

# 平台服務（deploy/services.json）：宣告了 server 才進映像與部署包；envs 決定放哪個環境；遊戲在前、平台服務在後
gm='{"id":"gm","kind":"platform","caps":["server"],"envs":["next"],"calls":["baccarat"],"peer_subnets":{"next":"10.250.1.0/24"}}'
decl '{"id":"gm","kind":"platform","caps":[],"envs":["next"],"calls":["baccarat"],"peer_subnets":{"next":"10.250.1.0/24"}}'
FAKE_SERVER_GAMES=$three games "平台：還沒有伺服器的不放" 0 "$three" -- next list
FAKE_SERVER_GAMES=$three games "平台：還沒有伺服器的不進映像" 0 "games/baccarat games/memory-rush games/slots" -- dirs server
games "平台：宣告了 kind 就是平台服務" 0 "platform" -- kind gm
games "平台：games/ 底下的是遊戲" 0 "game" -- kind slots
games "平台：兩邊都沒有的不猜" 1 "既不是" -- kind nope
games "平台：要呼叫哪幾款" 0 "baccarat" -- calls gm
games "平台：遊戲沒有宣告 calls" 0 "" -- calls baccarat
gm_server
games "平台：有伺服器卻沒宣告 server" 1 "caps 沒宣告 server" -- next list
decl "$gm"
FAKE_SERVER_GAMES=$three games "平台：預備環境放在遊戲後面" 0 "$three gm" -- next list
FAKE_SERVER_GAMES=$three games "平台：L6 的網址不含平台服務" 0 "baccarat=https://n.example.com/baccarat/ memory-rush=https://n.example.com/memory-rush/ slots=https://n.example.com/slots/" -- next urls n.example.com
FAKE_SERVER_GAMES=$three games "平台：L6 的略過也不含平台服務" 0 "" -- next skipped
FAKE_SERVER_GAMES=$three games "平台：只要遊戲" 0 "$three" -- next games
FAKE_SERVER_GAMES=$three games "平台：只要平台服務" 0 "gm" -- next platform
FAKE_MAKE_FAIL=1 games "平台：正式環境的平台服務不看上架清單與能力宣告" 0 "" -- prod platform
FAKE_SERVER_GAMES=$three games "平台：進映像的伺服器" 0 "games/baccarat games/memory-rush games/slots platform/gm" -- dirs server
FAKE_WEB_GAMES="memory-rush" games "平台：沒宣告 web 的不建前端" 0 "games/memory-rush" -- dirs server web
manifest '{"games":["memory-rush"]}'
FAKE_SERVER_GAMES=$three games "平台：envs 沒有 prod 就不進正式環境（不看上架清單）" 0 "memory-rush" -- prod list
manifest '{"games":["memory-rush","gm"]}'
FAKE_SERVER_GAMES=$three games "平台：上架清單列了平台服務也不算（它不是遊戲）" 1 "gm" -- prod list
rm -f "$gr/release/manifest.json"
skip_list "gm"
FAKE_SERVER_GAMES=$three games "平台：暫停清單只收遊戲" 1 "gm" -- next list
skip_list ""
games "平台：宣告都對" 0 "平台服務的宣告：1 個都和目錄樹一致（gm）" -- check
# 宣告寫錯的每一種都擋，訊息說出是哪一筆、哪裡錯
decl '{"id":"gm","kind":"game","caps":["server"],"envs":["next"],"calls":[]}'
games "宣告：kind 只能是 platform" 1 "kind 只能是 platform" -- check
decl '{"id":"gm","kind":"platform","caps":["server","golden"],"envs":["next"],"calls":[]}'
games "宣告：不認得的能力" 1 "golden" -- check
decl '{"id":"gm","kind":"platform","caps":["web"],"envs":["next"],"calls":[]}'
games "宣告：有 web 沒有 server" 1 "要有 server" -- check
decl '{"id":"gm","kind":"platform","caps":["server","web"],"envs":["next"],"calls":[]}'
games "宣告：宣告了 web 卻沒有前端" 1 "platform/gm/web/package.json" -- check
decl '{"id":"gm","kind":"platform","caps":["server"],"envs":["staging"],"calls":[]}'
games "宣告：envs 只能是 next、prod" 1 "staging" -- check
decl '{"id":"gm","kind":"platform","caps":["server"],"envs":["next"],"calls":["nope"]}'
games "宣告：calls 要是遊戲" 1 "nope" -- check
decl "$gm"',{"id":"ops","kind":"platform","caps":[],"envs":["next"],"calls":["baccarat"],"peer_subnets":{"next":"10.250.2.0/24"}}'
games "宣告：一款遊戲只能給一個平台服務呼叫" 1 "已經被 gm 呼叫" -- check
decl "$gm,$gm"
games "宣告：同一個服務寫兩次" 1 "出現兩次" -- check
decl '{"id":"slots","kind":"platform","caps":[],"envs":["next"],"calls":[]}'
games "宣告：和遊戲同名" 1 "games/slots" -- check
decl '{"id":"gm","kind":"platform","caps":"server","envs":["next"],"calls":[]}'
games "宣告：caps 要是陣列" 1 "字串陣列" -- check
decl '{"id":"gm","kind":"platform","caps":["server"],"envs":["next"]}'
games "宣告：calls 沒有也要寫成空的" 1 "字串陣列" -- check
printf '{"services":{}}' >"$gr/deploy/services.json"
games "宣告：services 要是陣列" 1 "services 要是陣列" -- check
rm -f "$gr/deploy/services.json"
games "宣告：沒有宣告檔" 1 "deploy/services.json" -- next list
decl "$gm"
# 私有網路的網段（peer_subnets）：要呼叫遊戲就要替每個環境宣告一個 10.250.<n>.0/24，整份宣告裡不重複（同一台主機上的網路網段不能重疊）
games "平台：私有網路的網段" 0 "10.250.1.0/24" -- peer-subnet gm next
games "平台：所有宣告的平台服務" 0 "gm" -- ids
games "平台：沒宣告的環境沒有網段" 1 "prod" -- peer-subnet gm prod
games "平台：遊戲沒有網段" 1 "不是平台服務" -- peer-subnet baccarat next
decl '{"id":"gm","kind":"platform","caps":["server"],"envs":["next"],"calls":["baccarat"]}'
games "宣告：要呼叫遊戲就要有每個環境的網段" 1 "peer_subnets" -- check
decl '{"id":"gm","kind":"platform","caps":["server"],"envs":["next"],"calls":["baccarat"],"peer_subnets":{"next":"10.89.0.0/24"}}'
games "宣告：網段要在 10.250.0.0/16 裡" 1 "10.250" -- check
decl '{"id":"gm","kind":"platform","caps":["server"],"envs":["next"],"calls":["baccarat"],"peer_subnets":{"next":"10.250.1.0/16"}}'
games "宣告：網段要是 /24" 1 "10.250" -- check
decl '{"id":"gm","kind":"platform","caps":["server"],"envs":["next"],"calls":["baccarat"],"peer_subnets":{"next":"10.250.256.0/24"}}'
games "宣告：網段的第三段不超過 255" 1 "10.250" -- check
decl '{"id":"gm","kind":"platform","caps":["server"],"envs":["next"],"calls":["baccarat"],"peer_subnets":{"next":"10.250.1.0/24","prod":"10.250.2.0/24"}}'
games "宣告：沒放的環境不給網段" 1 "prod" -- check
decl '{"id":"gm","kind":"platform","caps":["server"],"envs":["next"],"calls":[],"peer_subnets":{"next":"10.250.1.0/24"}}'
games "宣告：沒呼叫遊戲就不給網段" 1 "peer_subnets" -- check
decl "$gm"',{"id":"ops","kind":"platform","caps":[],"envs":["next"],"calls":["slots"],"peer_subnets":{"next":"10.250.1.0/24"}}'
games "宣告：兩個服務的網段重複" 1 "重複" -- check
decl '{"id":"gm","kind":"platform","caps":["server"],"envs":["next"],"calls":["baccarat"],"peer_subnets":{"next":1}}'
games "宣告：網段要是字串" 1 "peer_subnets" -- check
decl '{"id":"gm","kind":"platform","caps":["server"],"envs":["next"],"calls":["baccarat"],"peer_subnets":["10.250.1.0/24"]}'
games "宣告：peer_subnets 要是物件" 1 "peer_subnets" -- check
decl "$gm"
rm -rf "$gr/platform/gm"
games "宣告：宣告了 server 卻沒有伺服器" 1 "platform/gm/cmd/server/main.go" -- next list
decl "$gm"
gm_server
games "環境：預備環境的專案" 0 "next" -- env-of arcade-next
games "環境：正式環境的專案" 0 "prod" -- env-of arcade
games "環境：不認得的專案不猜" 1 "arcade-dev" -- env-of arcade-dev
games "平台服務放哪些環境" 0 "next" -- envs gm
games "遊戲沒有 envs（放哪個環境看清單）" 1 "不是平台服務" -- envs baccarat
# 專案與環境的對照要和 workflow 用的專案名稱一致（部署包靠它決定收不收平台服務）
for w in "image.yml NEXT_PROJECT next" "release.yml PROD_PROJECT prod"; do
  read -r wf var want <<<"$w"
  p=$(sed -nE "s/^  $var: ([a-z0-9-]+)\$/\\1/p" "$here/../../.github/workflows/$wf")
  games "環境：$wf 的 $var（$p）是 $want" 0 "$want" -- env-of "$p"
done
rm -rf "$gr/platform/gm"

if ((fail)); then echo "deploy/ci 測試：有失敗"; exit 1; fi
echo "deploy/ci 測試：全部通過"
