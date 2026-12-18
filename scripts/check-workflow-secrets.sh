#!/usr/bin/env bash
# 憲法第 15 條：部署不用長效金鑰。workflow 只能引用允許清單裡的秘密；雲端一律走 OIDC 的短效身分。
# 允許：GITHUB_TOKEN（每次執行自動產生、執行完失效）、CLAUDE_CODE_OAUTH_TOKEN（審查 workflow 用的訂閱憑證，
#       docs/handoff/11「審查的執行方式與憑證」）。要加新的秘密，先改這份清單並在 PR 說明理由（會加資安審查）。
#       部署識別碼（deployed 清單）：OIDC 要換的角色、映像倉庫、部署包儲存桶、主機、租戶健康檢查網址。它們不是憑證，
#       拿到也換不到身分（角色的信任條件只收本 repo 的 OIDC），但含帳號編號與其他租戶的網址，不能進公開的執行紀錄
#       （第 15 條）。用 vars 傳時，步驟標頭在 add-mask 之前就把值原樣印出；secrets 在標頭顯示 ***（D-2026-12-08-B-02）。
#       演練憑證（drill_file，驗收 d-backoffice-real BR14、BR19）：遊戲開演練登入用的憑證，部署後的演練拿它跑演練 bot：
#       預備站是 image.yml 的 drill-next、正式站是 release.yml 的 drill-prod，兩個環境的值不同。
#       它是遊戲自己的登入憑證、不是雲端金鑰，拿到只能在那一站以演練 bot 登入（演練桌、不碰真人），換不到任何身分；
#       每款一個確切的名稱，不用樣式放行，多接一款就要改這裡、PR 看得到；每一把只准出現在它的那個 workflow，
#       別的 workflow 或自訂 action 拿得到，就多一個會碰到它的地方。
# 另外直接擋下長效雲端金鑰的常見名稱與輸入（即使不是經 secrets. 傳入），以及 API 金鑰（11：預設不設定）。不分大小寫：
#   允許清單放寬後，金鑰可以借允許的名稱傳進來（aws configure set aws_access_key_id "${{ secrets.<允許的名稱> }}"），
#   只靠「名稱不在允許清單」兜底的寫法就漏了（#62 第二輪 M-2，lessons L-303）。
# 反過來，允許清單裡的名稱與看起來像部署識別碼的名稱（結尾 _ROLE、_REPOSITORY、_BUCKET、_HOST_ID、_HEALTH_URLS）
# 不准用 vars 讀：同一個名稱只能是秘密（lessons L-302）。名稱一樣不分大小寫：運算式的屬性名不分大小寫，vars.arcade_next_push_role 也讀得到。
# CHECK_ROOT 可指定 repo 根目錄（腳本測試用）。
set -uo pipefail
root=${CHECK_ROOT:-$(cd "$(dirname "$0")/.." && pwd)}
cd "$root" || exit 1
deployed=(ARCADE_NEXT_PUSH_ROLE ARCADE_NEXT_DEPLOY_ROLE ARCADE_NEXT_REPOSITORY ARCADE_PUSH_ROLE ARCADE_DEPLOY_ROLE ARCADE_REPOSITORY
  DEPLOY_BUCKET DEPLOY_HOST_ID TENANT_HEALTH_URLS)
drill=(ARCADE_NEXT_DRILL_KEY_BACCARAT ARCADE_NEXT_DRILL_KEY_SLOTS ARCADE_NEXT_DRILL_KEY_MEMORY_RUSH ARCADE_DRILL_KEY_BACCARAT ARCADE_DRILL_KEY_SLOTS ARCADE_DRILL_KEY_MEMORY_RUSH)
# drill_file <名稱>：唯一准引用這把演練憑證的 workflow
drill_file() { if [[ "$1" == ARCADE_NEXT_* ]]; then echo .github/workflows/image.yml; else echo .github/workflows/release.yml; fi; }
allowed=(GITHUB_TOKEN CLAUDE_CODE_OAUTH_TOKEN "${deployed[@]}" "${drill[@]}")
secret_like="$(IFS='|'; echo "${allowed[*]}")|[A-Za-z0-9_]*(_ROLE|_REPOSITORY|_BUCKET|_HOST_ID|_HEALTH_URLS)"
banned='AWS_ACCESS_KEY_ID|AWS_SECRET_ACCESS_KEY|AWS_SESSION_TOKEN|aws-access-key-id|aws-secret-access-key|aws-session-token|GOOGLE_APPLICATION_CREDENTIALS|GOOGLE_CREDENTIALS|GCP_SA_KEY|credentials_json|AZURE_CREDENTIALS|AZURE_CLIENT_SECRET|ANTHROPIC_API_KEY' # 比對時不分大小寫

shopt -s nullglob globstar
files=(.github/workflows/*.yml .github/workflows/*.yaml .github/actions/**/*.yml .github/actions/**/*.yaml)
bad=0
for f in "${files[@]}"; do
  if hits=$(grep -inE "$banned" "$f"); then
    echo "$f 用了長效金鑰（雲端一律走 OIDC；Claude 用訂閱憑證）："; sed 's/^/  /' <<<"$hits"; bad=1
  fi
  while IFS= read -r name; do
    ok=0; for a in "${allowed[@]}"; do [[ "$name" == "$a" ]] && ok=1; done
    ((ok)) || { echo "$f 引用了不在允許清單的秘密 secrets.$name"; bad=1; }
    for a in "${drill[@]}"; do
      [[ "$name" != "$a" || "$f" == "$(drill_file "$a")" ]] || { echo "$f 引用了演練憑證 secrets.$name：這把只能在 $(drill_file "$a") 引用"; bad=1; }
    done
  done < <(grep -oiE 'secrets\.[A-Za-z0-9_]+' "$f" | sed -E 's/^[^.]*\.//' | sort -u)
  # 不具名的取用（toJSON(secrets)、secrets[…]、secrets: inherit）會繞過允許清單：去掉註解、具名引用與「secrets:」對映鍵後，
  # 只要還看得到 secrets 這個字就擋。運算式的 context 名稱不分大小寫（SECRETS.X、toJSON(Secrets) 一樣讀得到），先轉小寫再比；
  # 上面具名的取用也不分大小寫地抓，名稱大小寫和允許清單不同就當成不在清單。
  if hits=$(sed -E 's/(^|[[:space:]])#.*$//' "$f" | tr '[:upper:]' '[:lower:]' | sed -E 's/secrets\.[a-z0-9_]+//g; /^[[:space:]]*secrets:[[:space:]]*$/d' | grep -nE '(^|[^A-Za-z0-9_-])secrets([^A-Za-z0-9_.-]|$)'); then
    echo "$f 不具名地取用秘密（toJSON(secrets)、secrets[…]、secrets: inherit 都無法檢查）："; sed 's/^/  /' <<<"$hits"; bad=1
  fi
  if hits=$(sed -E 's/(^|[[:space:]])#.*$//' "$f" | grep -inE "vars(\.|\[[[:space:]]*['\"])($secret_like)([^A-Za-z0-9_]|$)"); then
    echo "$f 用 vars 讀秘密或部署識別碼（步驟標頭會在 add-mask 之前印出原值，要改成 secrets.<名稱>）："; sed 's/^/  /' <<<"$hits"; bad=1
  fi
done
((bad)) && exit 1
echo "workflow 秘密：${#files[@]} 個檔只引用 ${allowed[*]}，沒有長效金鑰，部署識別碼都不經 vars"
