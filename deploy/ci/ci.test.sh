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
    [[ "${FAKE_SEND:-ok}" == ok ]] || { echo "An error occurred (AccessDeniedException)${FAKE_DENIED_EXTRA-}" >&2; exit 254; }
    echo "${FAKE_CMD_ID-0b5c4d2e-1111-2222-3333-444455556666}" ;;
  *"--query Status"*)
    n=$(cat "$state" 2>/dev/null || echo 0); echo $((n + 1)) >"$state"
    read -r -a seq <<<"$FAKE_STATUSES"
    s=${seq[$n]:-${seq[-1]}}
    case $s in
      NotYet) echo "An error occurred (InvocationDoesNotExist) when calling the GetCommandInvocation operation" >&2; exit 254 ;;
      Denied) echo "An error occurred (AccessDeniedException) when calling the GetCommandInvocation operation${FAKE_DENIED_EXTRA-}" >&2; exit 254 ;;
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

# 主機端與雲端指令的輸出進公開的執行紀錄之前先遮蔽（#114 P-15、#63）：連線字串的帳密、key=value 的密碼、已知的秘密樣式。
# 每案同時斷言「秘密不見」與「前後文還在」：遮蔽器若把整段吞掉，只查秘密不見的測試也會過。
rd="$here/redact.sh"
# 用法：masked <說明> <輸入> <不能出現的字…> -- <必須留下的字…>
masked() {
  local name=$1 input=$2 got rc s bad=
  shift 2
  got=$(printf '%s' "$input" | "$rd" 2>&1)
  rc=$?
  ((rc == 0)) || bad="結束碼 $rc"
  while (($#)) && [[ $1 != -- ]]; do [[ -z $bad && "$got" == *"$1"* ]] && bad="還看得到「$1」"; shift; done
  (($#)) && shift
  for s in "$@"; do [[ -z $bad && "$got" != *"$s"* ]] && bad="少了「$s」（遮過頭）"; done
  if [[ -n $bad ]]; then echo "未通過  遮蔽：$name：$bad"; indent "$got"; fail=1; else echo "通過    遮蔽：$name"; fi
}
masked "postgres:// 在一行中間" 'error: dial postgres://app:Pw1Secret@example.com:5432/arcade?sslmode=disable: connection refused' \
  Pw1Secret app:Pw1 -- 'error: dial postgres://' '@example.com:5432/arcade?sslmode=disable: connection refused'
masked "postgresql:// 用雙引號包住" 'DATABASE_URL="postgresql://app:Pw2Secret@db/arcade"' Pw2Secret -- 'DATABASE_URL="postgresql://' '@db/arcade"'
masked "單引號包住" "conn='postgres://app:Pw3Secret@db/arcade' failed" Pw3Secret -- "@db/arcade' failed"
masked "多行、CRLF，秘密在第三行" $'line1\r\nline2\r\n  postgres://app:Pw4Secret@db/arcade\r\nMemAvailable:   512000 kB\r\n' \
  Pw4Secret -- line1 line2 '@db/arcade' 'MemAvailable:   512000 kB'
masked "同一行兩個、一般 scheme://user:pass@" 'a=postgres://u1:Pw5Secret@h1/d b=redis://:Pw6Secret@h2:6379/0 c=amqp://mq:Pw7Secret@h3' \
  Pw5Secret Pw6Secret Pw7Secret u1: -- '@h1/d b=redis://' '@h2:6379/0 c=amqp://' '@h3'
masked "密碼裡有 @ 與 /（沒照規定編碼）" 'postgres://app:p@ss/Pw8Secret@db:5432/arcade next' Pw8Secret p@ss -- '@db:5432/arcade next'
masked "權杖放在網址的使用者欄" 'fatal: https://x-access-token:Tok9Secret@example.com/o/r.git' Tok9Secret -- '@example.com/o/r.git'
masked "key=value 形式的連線字串" 'host=db user=app password=Pw10Secret dbname=arcade' Pw10Secret -- 'host=db user=app' 'dbname=arcade'
masked "key=value 的值用引號、含空白" "password='Pw11 Secret' sslmode=require" Pw11 -- 'sslmode=require'
masked "環境變數與 JSON 裡的密碼" $'PGPASSWORD=Pw12Secret\nMR_JWT_SECRET=Jw13Secret\n{"password": "Pw14Secret", "user": "app"}' \
  Pw12Secret Jw13Secret Pw14Secret -- PGPASSWORD MR_JWT_SECRET '"user": "app"'
# 資安快審第一輪（#124）：網址使用者欄與 key=value 的值，原本遇到引號、角括號、跳脫字元、分號、逗號就停，後半段原樣印出
masked "網址的密碼含單引號與括號" "dial postgres://app:Ab'c9(x)!Qs1Secret@example.com:5432/app" Qs1Secret "Ab'c9" -- 'dial postgres://' '@example.com:5432/app'
masked "網址的密碼含雙引號" 'postgres://app:pa"Qs2Secret@db/x' Qs2Secret -- 'postgres://' '@db/x'
masked "網址的密碼含角括號" 'postgres://app:p>Qs3Secret@db/x' Qs3Secret -- 'postgres://' '@db/x'
masked "JSON 的值裡有跳脫的雙引號" '{"password":"ab\"cdQs4Secret","user":"app"}' Qs4Secret -- '{"password":' '"user":"app"}'
masked "單引號的值裡有跳脫的單引號" "password='it\\'sQs5Secret' host=x" Qs5Secret -- 'host=x'
masked "沒引號的值，分號後面還有" 'password=abc;Qs6Secret host=x' Qs6Secret -- 'host=x'
masked "沒引號的值，逗號後面還有" 'password=abc,Qs7Secret host=x' Qs7Secret -- 'host=x'
masked "沒引號的值用反斜線跳脫空白" 'PGPASSWORD=Qs8\ Secret\ Tail next' Qs8 Tail -- 'PGPASSWORD=' next
masked "Authorization 的值，分號後面還有" 'Authorization: Bearer abc;Qs9Secret next' Qs9Secret -- 'Authorization: Bearer' next
masked "Authorization 的值是全英文字、後面還有字" 'Authorization: abcQsSecret next' QsSecret -- 'Authorization: ' next
masked "Bearer 後面的憑證，分號後面還有" 'got bearer abcdefgh;Qs10Secret next' Qs10Secret -- 'got bearer' next
masked "鍵名是 PASS（DB_PASS）" 'DB_PASS=Qs11Secret next' Qs11Secret -- 'DB_PASS=' next
masked "沒有 scheme 的 帳號:密碼@主機" 'dsn app:Qs12Secret@db:5432/arcade next' Qs12Secret -- 'dsn ' '@db:5432/arcade next'
masked "只是含 pass 字樣的鍵、映像的摘要不遮" 'bypass=true passport=x pull docker.io/library/postgres:16@sha256:abc123 ok' \
  -- 'bypass=true passport=x' 'docker.io/library/postgres:16@sha256:abc123 ok'
# 資安快審第二輪（#124）：單行 JSON 日誌遮過頭，主機名與後面的欄位被吃掉，部署除錯看不懂。秘密照樣要遮
masked "單行 JSON：網址的使用者欄不跨到下一欄" \
  '{"msg":"dial failed","url":"https://api.example.com/v1/x","image":"ghcr.io/o/app@sha256:abc","dsn":"postgres://app:Js1Secret@db/x","err":"timeout"}' \
  Js1Secret -- '"url":"https://api.example.com/v1/x","image":"ghcr.io/o/app@sha256:abc","dsn":"postgres://***@db/x","err":"timeout"}'
masked "單行 JSON：沒引號的值（數字）遮到下一欄為止" \
  '{"level":"INFO","msg":"tokens","token_count":3,"host":"example.com","port":5432,"password":"Js2Secret"}' \
  Js2Secret -- '"token_count":***,"host":"example.com","port":5432,"password":***}'
masked "單行 JSON：最後一欄是沒引號的值" '{"a":1,"token_count":3}' -- '{"a":1,"token_count":***}'
masked "單行 JSON：網址密碼裡跳脫的引號後面接逗號，照樣遮" '{"dsn":"postgres://app:pa\",Js3Secret@db/x","n":1}' Js3Secret -- '@db/x","n":1}'
masked "映像的「名稱:標籤@摘要」前面沒有 / 也不遮" 'pull postgres:16@sha256:abc123 ok' -- 'pull postgres:16@sha256:abc123 ok'
masked "Go 測試輸出的 --- PASS: 不是密碼" $'--- PASS: TestRedact (0.00s)\n    --- PASS: TestRedact/x (0.00s)' -- '--- PASS: TestRedact (0.00s)' '    --- PASS: TestRedact/x (0.00s)'
# 資安快審第三輪（#134）：上一案的例外原本放過「--- 」後面的任何鍵，秘密整段原樣印出。例外只給 Go 測試輸出的形狀
masked "「--- 」後面的 PASSWORD= 照樣遮" '--- PASSWORD=Lk1Secret next' Lk1Secret -- '--- PASSWORD=' next
masked "「--- 」後面的 token: 照樣遮" '--- token: Lk2Secret next' Lk2Secret -- '--- token: ' next
masked "行中間的「--- 」後面的 db_password= 照樣遮" '2026/12/10 --- db_password=Lk3Secret next' Lk3Secret -- '2026/12/10 --- db_password=' next
masked "「--- PASS: 」後面不是測試名稱的照樣遮" '--- PASS: Lk4Secret next' Lk4Secret -- '--- PASS: ' next
# 權杖與帳號編號在執行時才拼起來：寫成字面會被 repo 自己的全歷史金鑰掃描（gitleaks）與識別資訊掃描當成真的。
acct=123456""789012
toks="key AKIA""IOSFODNN7EXAMPLE"$'\n'"gh gh""p_aBcDeFgHiJkLmNoPqRsTuVwXyZ0123456789"$'\n'"pat github""_pat_11ABCDEFG0123456789_abcdefghijklmnopqrstuvwxyzABCDEFGHIJ"
toks+=$'\n'"ant sk-""ant-api03-AbCdEf0123456789_-xyz"$'\n'"jwt e""yJhbGciOiJIUzI1NiJ9.e""yJzdWIiOiJ4In0.c2lnbmF0dXJlLXNlY3JldA"$'\n'"Authorization: Bearer abcdef0123456789.tokenSecret"
masked "已知的權杖樣式" "$toks" \
  IOSFODNN7EXAMPLE aBcDeFgHiJkLmNoPqRsTuVwXyZ0123456789 abcdefghijklmnopqrstuvwxyz AbCdEf0123456789 eyJzdWIiOiJ4In0 c2lnbmF0dXJlLXNlY3JldA tokenSecret \
  -- 'key ' 'gh ' 'pat ' 'ant ' 'jwt ' 'Authorization: Bearer'
masked "私鑰區塊整段" "before"$'\n'"-----BEGIN OPENSSH PRIVATE"" KEY-----"$'\nb3BlbnNzaC1rZXktdjEAAAAKeySecret\nAAAAMoreKeySecret\n'"-----END OPENSSH PRIVATE"" KEY-----"$'\nafter' \
  KeySecret MoreKeySecret -- before after 'PRIVATE KEY'
masked "私鑰區塊被截斷、沒有結尾：遮到最後" "x"$'\n'"-----BEGIN RSA PRIVATE"" KEY-----"$'\nMIIEcutKeySecret\nMIIEmoreCutSecret' \
  cutKeySecret moreCutSecret null -- 'PRIVATE KEY'
masked "ARN 裡的帳號編號" "User: arn:aws:sts::$acct:assumed-role/github-deploy-arcade/x is not authorized" "$acct" -- 'arn:aws:sts::' ':assumed-role/github-deploy-arcade/x is not authorized'
plain=$'pulled\nMemAvailable:   512000 kB\ntenant-deploy: quadlet/ 裡不能有隱藏檔\n密碼驗證失敗 for user "app"\n'
got=$(printf '%s' "$plain" | "$rd"; echo x)
if [[ "${got%x}" != "$plain" ]]; then echo "未通過  遮蔽：沒有秘密的輸出要原樣保留（含結尾換行）"; indent "$got"; fail=1; else echo "通過    遮蔽：沒有秘密的輸出原樣保留"; fi
got=$(printf '' | "$rd"); rc=$?
if ((rc != 0)) || [[ -n "$got" ]]; then echo "未通過  遮蔽：空輸入要回空、結束碼 0（$rc）"; fail=1; else echo "通過    遮蔽：空輸入"; fi
# 遮不了就不印：PATH 上沒有 jq 時，標準輸出什麼都沒有、結束碼非 0（不能退回原文）
mkdir -p "$tmp/nojq" && ln -sf "$(command -v bash)" "$tmp/nojq/bash"
got=$(printf 'postgres://app:PwNoJq@db/x' | PATH="$tmp/nojq" "$rd" 2>/dev/null); rc=$?
if ((rc == 0)) || [[ -n "$got" ]]; then echo "未通過  遮蔽：沒有 jq 時要失敗且不印原文（結束碼 $rc）"; indent "$got"; fail=1; else echo "通過    遮蔽：沒有 jq 時失敗、不印原文"; fi
rm -f "$tmp/polls"
mkdir -p "$tmp/badjq" && printf '#!/bin/sh\necho "jq: 壞了" >&2\nexit 3\n' >"$tmp/badjq/jq" && chmod +x "$tmp/badjq/jq"
got=$(FAKE_OUTPUT=$'postgres://app:PwNoJq2@db/x\nMemAvailable:   512000 kB' FAKE_STATUSES=Success PATH="$tmp/badjq:$PATH" "$td" arcade-next i-0abc "$o" 2>&1)
if [[ "$got" == *PwNoJq2* || -s "$o" ]]; then echo "未通過  TenantDeploy：遮蔽失敗時不能印原文、輸出檔要是空的"; indent "$got"; fail=1
else echo "通過    TenantDeploy：遮蔽失敗時不印原文、輸出檔是空的（部署後檢查會判未通過）"; fi

# tenant-deploy.sh 每一條會印出外部內容的路徑都要經過遮蔽：主機端標準輸出（也寫進給部署後檢查讀的檔）、主機端錯誤輸出、雲端指令的錯誤。
leaked() { # 用法：leaked <說明> <秘密> <輸出要含的字> <輸出>
  if [[ "$4" == *"$2"* ]]; then echo "未通過  TenantDeploy：$1 印出了秘密"; indent "$4"; fail=1
  elif [[ "$4" != *"$3"* ]]; then echo "未通過  TenantDeploy：$1 少了「$3」"; indent "$4"; fail=1
  else echo "通過    TenantDeploy：$1 有遮蔽"; fi
}
rm -f "$tmp/polls"
got=$(FAKE_OUTPUT=$'migrate: postgres://app:PwOut1@db/arcade\nMemAvailable:   512000 kB\nSrvAvailableMB: 8192' FAKE_STATUSES=Success "$td" arcade-next i-0abc "$o" 2>&1)
leaked "主機端標準輸出" PwOut1 "@db/arcade" "$got"
leaked "寫給部署後檢查讀的輸出檔" PwOut1 "MemAvailable:   512000 kB" "$(cat "$o")"
leaked "寫給部署後檢查讀的輸出檔（資料碟那一行）" PwOut1 "SrvAvailableMB: 8192" "$(cat "$o")"
rm -f "$tmp/polls"
got=$(FAKE_OUTPUT="" FAKE_STDERR=$'journal: arcade-next-memory-rush@a[12]: dial "postgresql://app:PwErr2@arcade-next-db:5432/arcade": refused' \
  FAKE_STATUSES=Failed "$td" arcade-next i-0abc "$o" 2>&1)
leaked "主機端錯誤輸出" PwErr2 '@arcade-next-db:5432/arcade": refused' "$got"
rm -f "$tmp/polls"
got=$(FAKE_STATUSES=Denied FAKE_DENIED_EXTRA=" (password=PwAws3 arn:aws:ssm:ap-northeast-1:$acct:document/x)" "$td" arcade-next i-0abc "$o" 2>&1)
leaked "查狀態時雲端指令的錯誤" PwAws3 "AccessDenied" "$got"
leaked "查狀態時雲端指令的錯誤裡的帳號編號" "$acct" "document/x" "$got"
rm -f "$tmp/polls"
got=$(FAKE_SEND=denied FAKE_DENIED_EXTRA=' postgres://app:PwSend4@db/x' "$td" arcade-next i-0abc "$o" 2>&1)
leaked "送出時雲端指令的錯誤" PwSend4 "@db/x" "$got"
rm -f "$tmp/polls"
got=$(FAKE_CMD_ID='oops password=PwId5' "$td" arcade-next i-0abc "$o" 2>&1)
leaked "送出後沒拿到指令 ID 時印的內容" PwId5 "沒拿到指令 ID" "$got"

ad="$here/after-deploy.sh"
printf 'ok\nMemAvailable:   512000 kB\nSrvAvailableMB: 8192\n' >"$tmp/mem-ok"
printf 'ok\nMemAvailable:   204800 kB\nSrvAvailableMB: 8192\n' >"$tmp/mem-low"
printf 'ok\nSrvAvailableMB: 8192\n' >"$tmp/mem-none"
both="https://a.example.com https://b.example.com"
FAKE_CODES="https://a.example.com=200 https://b.example.com=302" \
  expect "部署後：記憶體夠、租戶都健康" 0 "| 租戶 2 | 通過 | 302 |" -- "$ad" "$tmp/mem-ok" 300 "$both" 3072
FAKE_CODES="https://a.example.com=200 https://b.example.com=200" \
  expect "部署後：記憶體低於安全線" 1 "低於安全線 300 MB" -- "$ad" "$tmp/mem-low" 300 "$both" 3072
FAKE_CODES="https://a.example.com=200 https://b.example.com=200" \
  expect "部署後：輸出沒有記憶體" 1 "沒有 MemAvailable" -- "$ad" "$tmp/mem-none" 300 "$both" 3072
FAKE_CODES="https://a.example.com=200 https://b.example.com=200" \
  expect "部署後：沒有輸出檔" 1 "沒有 MemAvailable" -- "$ad" "$tmp/missing" 300 "$both" 3072
# 資料碟 /srv 的剩餘空間（2026-12-24 正式部署時 /srv 被舊映像塞滿，所有租戶的資料庫一起掛）。記憶體與租戶都健康，結束碼只看資料碟。
printf 'ok\nMemAvailable:   512000 kB\nSrvAvailableMB: 8192\n' >"$tmp/srv-ok"
printf 'ok\nMemAvailable:   512000 kB\nSrvAvailableMB: 3072\n' >"$tmp/srv-edge"
printf 'ok\nMemAvailable:   512000 kB\nSrvAvailableMB: 1024\n' >"$tmp/srv-low"
printf 'ok\nMemAvailable:   512000 kB\nSrvAvailableMB: 12GB\n' >"$tmp/srv-bad"
printf 'ok\r\nMemAvailable:   512000 kB\r\nSrvAvailableMB: 8192\r\n' >"$tmp/srv-crlf"
printf 'ok\nMemAvailable:   512000 kB\nSrvAvailableMB:\n' >"$tmp/srv-empty"
printf 'ok\nMemAvailable:   512000 kB\n' >"$tmp/srv-none"
healthy="https://a.example.com=200 https://b.example.com=200"
FAKE_CODES=$healthy expect "部署後：資料碟夠" 0 "| 資料碟 | 通過 | 8192 MB（安全線 3072 MB） |" -- "$ad" "$tmp/srv-ok" 300 "$both" 3072
FAKE_CODES=$healthy expect "部署後：資料碟剛好等於安全線" 0 "| 資料碟 | 通過 | 3072 MB（安全線 3072 MB） |" -- "$ad" "$tmp/srv-edge" 300 "$both" 3072
FAKE_CODES=$healthy expect "部署後：資料碟低於安全線" 1 "| 資料碟 | 未通過 | 1024 MB，低於安全線 3072 MB |" -- "$ad" "$tmp/srv-low" 300 "$both" 3072
FAKE_CODES=$healthy expect "部署後：資料碟的值不是整數" 1 "| 資料碟 | 未通過 | SrvAvailableMB 不是整數 MB |" -- "$ad" "$tmp/srv-bad" 300 "$both" 3072
FAKE_CODES=$healthy expect "部署後：資料碟那一行沒有值" 1 "| 資料碟 | 未通過 | SrvAvailableMB 不是整數 MB |" -- "$ad" "$tmp/srv-empty" 300 "$both" 3072
FAKE_CODES=$healthy expect "部署後：主機端輸出是 CRLF" 0 "| 資料碟 | 通過 | 8192 MB（安全線 3072 MB） |" -- "$ad" "$tmp/srv-crlf" 300 "$both" 3072
FAKE_CODES=$healthy expect "部署後：輸出沒有資料碟那一行" 1 "| 資料碟 | 未通過 | 部署文件的輸出沒有 SrvAvailableMB，無法確認 |" -- "$ad" "$tmp/srv-none" 300 "$both" 3072
FAKE_CODES=$healthy expect "部署後：沒傳資料碟的安全線" 1 "用法：after-deploy.sh" -- "$ad" "$tmp/srv-ok" 300 "$both"
expect "部署後：資料碟的安全線不是整數" 1 "資料碟的安全線要是整數" -- "$ad" "$tmp/srv-ok" 300 "$both" 3k
FAKE_CODES="https://a.example.com=200 https://b.example.com=502" \
  expect "部署後：一個租戶回 502" 1 "| 租戶 2 | 未通過 | 502 |" -- "$ad" "$tmp/mem-ok" 300 "$both" 3072
FAKE_CODES="https://a.example.com=200 https://b.example.com=000" \
  expect "部署後：一個租戶連不上" 1 "| 租戶 2 | 未通過 | 000 找不到主機" -- "$ad" "$tmp/mem-ok" 300 "$both" 3072
FAKE_CODES="" expect "部署後：沒設租戶網址" 1 "TENANT_HEALTH_URLS" -- "$ad" "$tmp/mem-ok" 300 "" 3072
FAKE_CODES="" expect "部署後：網址不是 http(s)" 1 "| 租戶 1 | 未通過 | 不是 http(s) 網址 |" -- "$ad" "$tmp/mem-ok" 300 "file:///etc/passwd" 3072
expect "部署後：安全線不是整數" 1 "安全線要是整數" -- "$ad" "$tmp/mem-ok" 3x0 "$both" 3072
# 公開 repo 的執行紀錄與摘要是公開的：其他租戶的網址與主機名一律不印，只印序號（照變數裡的順序）。
# 照 workflow 的接法把輸出 tee 進摘要；標準錯誤也併進來一起查（執行紀錄裡看得到它）。
many="https://a.example.com/healthz https://b.example.com http://c.example.com:8080/x file:///etc/passwd https://d.example.com"
rm -f "$tmp/summary"
got=$(FAKE_CODES="https://a.example.com/healthz=200 https://b.example.com=502 http://c.example.com:8080/x=000" \
  "$ad" "$tmp/mem-ok" 300 "$many" 3072 2>&1 | tee -a "$tmp/summary"; exit "${PIPESTATUS[0]}")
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
# 試營運（修憲 2026-12-10：第 14 條待補清單上的遊戲只能以試營運上架，上架清單寫 {"id": …, "stage": "trial"}）：
# 大廳在這幾款標「試營運」；試營運也是上架，正式環境照樣放
rm -f "$gr/release/manifest.json"
FAKE_MAKE_FAIL=1 games "試營運：沒有上架清單就是空的" 0 "" -- trial
manifest '{"version":"v1.0.0","games":[{"id":"memory-rush","stage":"trial"},"slots",{"id":"baccarat"}]}'
FAKE_MAKE_FAIL=1 games "試營運：只列 stage 是 trial 的" 0 "memory-rush" -- trial
FAKE_MAKE_FAIL=1 games "試營運：也算上架" 0 "memory-rush slots baccarat" -- released
FAKE_SERVER_GAMES=$three games "試營運：正式環境照樣放" 0 "$three" -- prod list
manifest '{"games":[{"id":"memory-rush","stage":"trial"},{"id":"slots","stage":"trial"}]}'
FAKE_MAKE_FAIL=1 games "試營運：好幾款照上架清單的順序" 0 "memory-rush slots" -- trial
manifest '{"games":[{"id":"memory-rush","stage":"beta"}]}'
games "試營運：stage 只認 trial" 1 "stage" -- trial
games "試營運：stage 寫錯時上架的也讀不出來" 1 "stage" -- released
FAKE_SERVER_GAMES=$three games "試營運：stage 寫錯時正式環境不部署" 1 "stage" -- prod list
manifest '{"games":[{"id":"memory-rush","stage":null}]}'
games "試營運：stage 寫成 null 也擋（要嘛不寫、要嘛 trial）" 1 "stage" -- trial
manifest '{"games":[{"id":"memory-rush","stage":"trial"}]}'
games "試營運：多給參數" 1 "用法" -- trial next
rm -f "$gr/release/manifest.json"
games "環境名稱打錯" 1 "用法" -- staging list
games "網域不合法" 1 "網域" -- next urls "a b"

# 平台服務（deploy/services.json）：宣告了 server 才進映像與部署包；envs 決定放哪個環境；遊戲在前、平台服務在後
gm='{"id":"gm","kind":"platform","caps":["server"],"envs":["next"]}'
decl '{"id":"gm","kind":"platform","caps":[],"envs":["next"]}'
FAKE_SERVER_GAMES=$three games "平台：還沒有伺服器的不放" 0 "$three" -- next list
FAKE_SERVER_GAMES=$three games "平台：還沒有伺服器的不進映像" 0 "games/baccarat games/memory-rush games/slots" -- dirs server
games "平台：宣告了 kind 就是平台服務" 0 "platform" -- kind gm
games "平台：games/ 底下的是遊戲" 0 "game" -- kind slots
games "平台：兩邊都沒有的不猜" 1 "既不是" -- kind nope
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
decl '{"id":"gm","kind":"game","caps":["server"],"envs":["next"]}'
games "宣告：kind 只能是 platform" 1 "kind 只能是 platform" -- check
decl '{"id":"gm","kind":"platform","caps":["server","golden"],"envs":["next"]}'
games "宣告：不認得的能力" 1 "golden" -- check
decl '{"id":"gm","kind":"platform","caps":["web"],"envs":["next"]}'
games "宣告：有 web 沒有 server" 1 "要有 server" -- check
decl '{"id":"gm","kind":"platform","caps":["server","web"],"envs":["next"]}'
games "宣告：宣告了 web 卻沒有前端" 1 "platform/gm/web/package.json" -- check
decl '{"id":"gm","kind":"platform","caps":["server"],"envs":["staging"]}'
games "宣告：envs 只能是 next、prod" 1 "staging" -- check
decl '{"id":"gm","kind":"platform","caps":["server"],"envs":["next"],"calls":["baccarat"]}'
games "宣告：多了欄位（平台服務不呼叫遊戲）" 1 "多了 calls" -- check
decl '{"id":"gm","kind":"platform","caps":["server"],"envs":["next"],"peer_subnets":{"next":"10.250.1.0/24"}}'
games "宣告：多了欄位（沒有私有網路）" 1 "多了 peer_subnets" -- check
decl "$gm,$gm"
games "宣告：同一個服務寫兩次" 1 "出現兩次" -- check
decl '{"id":"slots","kind":"platform","caps":[],"envs":["next"]}'
games "宣告：和遊戲同名" 1 "games/slots" -- check
decl '{"id":"gm","kind":"platform","caps":"server","envs":["next"]}'
games "宣告：caps 要是陣列" 1 "字串陣列" -- check
decl '{"id":"gm","kind":"platform","caps":["server"]}'
games "宣告：envs 沒有也要寫成空的" 1 "字串陣列" -- check
printf '{"services":{}}' >"$gr/deploy/services.json"
games "宣告：services 要是陣列" 1 "services 要是陣列" -- check
rm -f "$gr/deploy/services.json"
games "宣告：沒有宣告檔" 1 "deploy/services.json" -- next list
decl "$gm"
games "平台：所有宣告的平台服務" 0 "gm" -- ids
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

# 部署包上傳前比對（驗收 b-bundle-whole-tree BW10）：workflow 裡每一行產生部署包的 build.sh，下一行都是用同一組參數的 check.sh；
# 那個 job 在產生之前裝了 Go（actions/setup-go，封裝工具要用），上傳的檔就是比對過的那一個
for wf in image.yml release.yml; do
  file=$here/../../.github/workflows/$wf
  job='' go=0 want='' checked=' ' builds=0 bad=''
  while IFS= read -r line; do
    t=${line#"${line%%[![:space:]]*}"}
    if [[ "$line" =~ ^\ \ ([a-z0-9-]+):$ ]]; then job=${BASH_REMATCH[1]} go=0 checked=' '; fi
    [[ "$t" != "- uses: actions/setup-go@"* ]] || go=1
    if [[ -n "$want" ]]; then
      read -r -a c <<<"$t"
      [[ "${c[*]}" == "$want" ]] || bad+="$job：build.sh 的下一行要是「$want」，現在是「$t」；"
      want=''
    fi
    if [[ "$t" == "deploy/bundle/build.sh "* ]]; then
      builds=$((builds + 1))
      ((go)) || bad+="$job：產生部署包之前沒裝 Go；"
      read -r -a w <<<"$t"
      want="deploy/bundle/check.sh ${w[4]%\"}/bundle.tar.gz\" ${w[*]:1:3}${w[5]+ ${w[*]:5}}"
      checked+="${w[4]%\"}/bundle.tar.gz\" "
    fi
    if [[ "$t" == *"aws s3 cp"*bundle.tar.gz* ]]; then
      up=$(grep -oE '"\$RUNNER_TEMP/[^"]*bundle\.tar\.gz"' <<<"$t")
      [[ -n "$up" && "$checked" == *" $up "* ]] || bad+="$job：上傳的檔（${up:-找不到}）不是比對過的那一個；"
    fi
  done <"$file"
  [[ -z "$want" ]] || bad+="最後一行 build.sh 後面沒有 check.sh；"
  ((builds > 0)) || bad+="找不到產生部署包的那一行（build.sh）；"
  if [[ -n "$bad" ]]; then echo "未通過  部署包上傳前比對：$wf：$bad"; fail=1; else echo "通過    部署包上傳前比對：$wf 的 $builds 處產生部署包都裝了 Go、下一行用同一組參數比對、上傳的是比對過的檔"; fi
done

# 部署後檢查（驗收 E7）：每一處呼叫都把資料碟 /srv 的安全線當第四個參數傳進去，同一個 job 裡要把 SRV_FLOOR_MB 設成整數 MB
# （lessons L-305：2026-12-24 正式部署時 /srv 被舊映像塞滿，只量記憶體的檢查沒發現）。沒傳時 after-deploy.sh 會失敗，但要到部署之後才看得到，所以這裡先擋。
for wf in image.yml release.yml; do
  file=$here/../../.github/workflows/$wf
  job='' srv='' calls=0 bad='' seen=''
  while IFS= read -r line; do
    t=${line#"${line%%[![:space:]]*}"}
    if [[ "$line" =~ ^\ \ ([a-z0-9-]+):$ ]]; then job=${BASH_REMATCH[1]} srv=''; fi
    if [[ "$t" =~ ^SRV_FLOOR_MB:\ \"([0-9]+)\"( |$) ]]; then srv=${BASH_REMATCH[1]}; fi
    if [[ "$t" == *"deploy/ci/after-deploy.sh "* ]]; then
      calls=$((calls + 1))
      read -r -a a <<<"${t#*after-deploy.sh }"
      [[ "${a[3]-}" == '"$SRV_FLOOR_MB"' ]] || bad+="$job：第四個參數要是 \"\$SRV_FLOOR_MB\"，現在是「${a[3]-（沒有）}」；"
      [[ -n "$srv" ]] || bad+="$job：env 沒有把 SRV_FLOOR_MB 設成整數 MB；"
      seen+="${srv:+$srv MB }"
    fi
  done <"$file"
  ((calls > 0)) || bad+="找不到呼叫部署後檢查的那一行；"
  if [[ -n "$bad" ]]; then echo "未通過  部署後檢查的資料碟安全線：$wf：$bad"; fail=1; else echo "通過    部署後檢查的資料碟安全線：$wf 的 $calls 處都傳了（安全線 ${seen% }）"; fi
done

if ((fail)); then echo "deploy/ci 測試：有失敗"; exit 1; fi
echo "deploy/ci 測試：全部通過"
