#!/usr/bin/env bash
# 憲法第 15 條：部署不用長效金鑰。workflow 只能引用允許清單裡的秘密；雲端一律走 OIDC 的短效身分。
# 允許：GITHUB_TOKEN（每次執行自動產生、執行完失效）、CLAUDE_CODE_OAUTH_TOKEN（審查 workflow 用的訂閱憑證，
#       docs/handoff/11「審查的執行方式與憑證」）。要加新的秘密，先改這份清單並在 PR 說明理由（會加資安審查）。
#       部署識別碼（deployed 清單）：OIDC 要換的角色、映像倉庫、部署包儲存桶、主機、租戶健康檢查網址。它們不是憑證，
#       拿到也換不到身分（角色的信任條件只收本 repo 的 OIDC），但含帳號編號與其他租戶的網址，不能進公開的執行紀錄
#       （第 15 條）。用 vars 傳時，步驟標頭在 add-mask 之前就把值原樣印出；secrets 在標頭顯示 ***（D-2026-12-08-B-02）。
# 另外直接擋下長效雲端金鑰的常見名稱與輸入（即使不是經 secrets. 傳入），以及 API 金鑰（11：預設不設定）。
# 反過來，允許清單裡的名稱與看起來像部署識別碼的名稱（結尾 _ROLE、_REPOSITORY、_BUCKET、_HOST_ID、_HEALTH_URLS）
# 不准用 vars 讀：同一個名稱只能是秘密（lessons L-302）。
# CHECK_ROOT 可指定 repo 根目錄（腳本測試用）。
set -uo pipefail
root=${CHECK_ROOT:-$(cd "$(dirname "$0")/.." && pwd)}
cd "$root" || exit 1
deployed=(ARCADE_NEXT_PUSH_ROLE ARCADE_NEXT_DEPLOY_ROLE ARCADE_NEXT_REPOSITORY ARCADE_PUSH_ROLE ARCADE_DEPLOY_ROLE ARCADE_REPOSITORY
  DEPLOY_BUCKET DEPLOY_HOST_ID TENANT_HEALTH_URLS)
allowed=(GITHUB_TOKEN CLAUDE_CODE_OAUTH_TOKEN "${deployed[@]}")
secret_like="$(IFS='|'; echo "${allowed[*]}")|[A-Za-z0-9_]*(_ROLE|_REPOSITORY|_BUCKET|_HOST_ID|_HEALTH_URLS)"
banned='AWS_ACCESS_KEY_ID|AWS_SECRET_ACCESS_KEY|AWS_SESSION_TOKEN|aws-access-key-id|aws-secret-access-key|aws-session-token|GOOGLE_APPLICATION_CREDENTIALS|GOOGLE_CREDENTIALS|GCP_SA_KEY|credentials_json|AZURE_CREDENTIALS|AZURE_CLIENT_SECRET|ANTHROPIC_API_KEY|anthropic_api_key'

shopt -s nullglob globstar
files=(.github/workflows/*.yml .github/workflows/*.yaml .github/actions/**/*.yml .github/actions/**/*.yaml)
bad=0
for f in "${files[@]}"; do
  if hits=$(grep -nE "$banned" "$f"); then
    echo "$f 用了長效金鑰（雲端一律走 OIDC；Claude 用訂閱憑證）："; sed 's/^/  /' <<<"$hits"; bad=1
  fi
  while IFS= read -r name; do
    ok=0; for a in "${allowed[@]}"; do [[ "$name" == "$a" ]] && ok=1; done
    ((ok)) || { echo "$f 引用了不在允許清單的秘密 secrets.$name"; bad=1; }
  done < <(grep -oE 'secrets\.[A-Za-z0-9_]+' "$f" | sed 's/^secrets\.//' | sort -u)
  # 不具名的取用（toJSON(secrets)、secrets[…]、secrets: inherit）會繞過允許清單：去掉註解、具名引用與「secrets:」對映鍵後，
  # 只要還看得到 secrets 這個字就擋。
  if hits=$(sed -E 's/(^|[[:space:]])#.*$//' "$f" | sed -E 's/secrets\.[A-Za-z0-9_]+//g; /^[[:space:]]*secrets:[[:space:]]*$/d' | grep -nE '(^|[^A-Za-z0-9_-])secrets([^A-Za-z0-9_.-]|$)'); then
    echo "$f 不具名地取用秘密（toJSON(secrets)、secrets[…]、secrets: inherit 都無法檢查）："; sed 's/^/  /' <<<"$hits"; bad=1
  fi
  if hits=$(sed -E 's/(^|[[:space:]])#.*$//' "$f" | grep -nE "vars(\.|\[[[:space:]]*['\"])($secret_like)([^A-Za-z0-9_]|$)"); then
    echo "$f 用 vars 讀秘密或部署識別碼（步驟標頭會在 add-mask 之前印出原值，要改成 secrets.<名稱>）："; sed 's/^/  /' <<<"$hits"; bad=1
  fi
done
((bad)) && exit 1
echo "workflow 秘密：${#files[@]} 個檔只引用 ${allowed[*]}，沒有長效金鑰，部署識別碼都不經 vars"
