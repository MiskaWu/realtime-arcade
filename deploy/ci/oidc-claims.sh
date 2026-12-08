#!/usr/bin/env bash
# 印出這個 job 的 GitHub OIDC 權杖裡的 sub、ref、job_workflow_ref 三個 claim（交接 02 驗收第 5 項：第一次 run 拿實際值對照角色的信任條件）。
# 只印這三個；權杖本身先遮蔽、不寫檔。audience 用 sts.amazonaws.com，和換身分時相同。
# 用法：在有 id-token: write 的 job 裡執行（GitHub 會給 ACTIONS_ID_TOKEN_REQUEST_URL 與 ACTIONS_ID_TOKEN_REQUEST_TOKEN）。
set -uo pipefail

die() { echo "oidc-claims.sh：$*" >&2; exit 1; }
[[ -n "${ACTIONS_ID_TOKEN_REQUEST_URL:-}" && -n "${ACTIONS_ID_TOKEN_REQUEST_TOKEN:-}" ]] ||
  die "沒有 OIDC 權杖的端點（這個 job 有 id-token: write 嗎？）"
resp=$(curl -sS --fail --max-time 10 -H "Authorization: bearer $ACTIONS_ID_TOKEN_REQUEST_TOKEN" \
  "$ACTIONS_ID_TOKEN_REQUEST_URL&audience=sts.amazonaws.com") || die "取不到 OIDC 權杖"
tok=$(jq -r '.value // empty' <<<"$resp" 2>/dev/null)
[[ -n "$tok" ]] || die "回應裡沒有權杖"
echo "::add-mask::$tok"

# JWT 的第二段是 base64url、沒有補齊：換回標準字母表、補 = 再解
payload=$(cut -d. -f2 <<<"$tok" | tr '_-' '/+')
while ((${#payload} % 4)); do payload+='='; done
claims=$(base64 -d <<<"$payload" 2>/dev/null) || die "權杖內容解不開"
jq -e '{sub, ref, job_workflow_ref}' <<<"$claims" || die "權杖內容不是 JSON"
