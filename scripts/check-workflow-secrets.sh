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
# 不具名地讀 vars（toJSON(vars)、vars[運算式]、vars.*）一樣擋：名稱是組出來的，比對不到。
# 比對的是 YAML 解析後的值（#114 P-20、lessons L-022）：註解由解析器去掉，多行區塊與引號裡的 # 照舊在；YAML 的跳脫（\x5F 這類）先還原；
# format() 的參數全是字面字串時，連同組出來的結果一起比對。長效金鑰的名稱另外掃原檔，註解裡寫到也擋。解析不了的檔不放行。
# 文字比對擋不住的寫法（workflow 呼叫的 .sh、從別的值組出名稱）見 lessons L-303 的「缺口」。
# CHECK_ROOT 可指定 repo 根目錄（腳本測試用）。
set -uo pipefail
here="$(cd "$(dirname "$0")" && pwd)"
root=${CHECK_ROOT:-$here/..}
cd "$root" || exit 1
# shellcheck source=scripts/lib/yq-json.sh
source "$here/lib/yq-json.sh" || exit 1 # yq_json：解析成 JSON，stderr 不混進輸出（lessons L-024）
deployed=(ARCADE_NEXT_PUSH_ROLE ARCADE_NEXT_DEPLOY_ROLE ARCADE_NEXT_REPOSITORY ARCADE_PUSH_ROLE ARCADE_DEPLOY_ROLE ARCADE_REPOSITORY
  DEPLOY_BUCKET DEPLOY_HOST_ID TENANT_HEALTH_URLS)
drill=(ARCADE_NEXT_DRILL_KEY_BACCARAT ARCADE_NEXT_DRILL_KEY_SLOTS ARCADE_NEXT_DRILL_KEY_MEMORY_RUSH ARCADE_DRILL_KEY_BACCARAT ARCADE_DRILL_KEY_SLOTS ARCADE_DRILL_KEY_MEMORY_RUSH)
# drill_file <名稱>：唯一准引用這把演練憑證的 workflow
drill_file() { if [[ "$1" == ARCADE_NEXT_* ]]; then echo .github/workflows/image.yml; else echo .github/workflows/release.yml; fi; }
allowed=(GITHUB_TOKEN CLAUDE_CODE_OAUTH_TOKEN "${deployed[@]}" "${drill[@]}")
secret_like="$(IFS='|'; echo "${allowed[*]}")|[A-Za-z0-9_]*(_ROLE|_REPOSITORY|_BUCKET|_HOST_ID|_HEALTH_URLS)"
banned='AWS_ACCESS_KEY_ID|AWS_SECRET_ACCESS_KEY|AWS_SESSION_TOKEN|aws-access-key-id|aws-secret-access-key|aws-session-token|GOOGLE_APPLICATION_CREDENTIALS|GOOGLE_CREDENTIALS|GCP_SA_KEY|credentials_json|AZURE_CREDENTIALS|AZURE_CLIENT_SECRET|ANTHROPIC_API_KEY|\.aws/credentials|AWS_SHARED_CREDENTIALS_FILE|credential_process|configure[[:space:]]+import' # 比對時不分大小寫
# 解析後的文字：每個鍵、每個純量值各自成行（多行的值照原樣分行），再附上 format() 用字面參數組出來的結果。
# 運算式的函式名不分大小寫；字面字串是單引號，參數 {0}、{1}… 照位置代入。
defs='
  def lit: "'"'"'([^'"'"']*)'"'"'";
  def render: [scan("(?i)format\\(\\s*" + lit + "((?:\\s*,\\s*" + lit + ")*)\\s*\\)")] | .[]
    | . as [$fmt, $rest] | [$rest | scan(lit) | .[0]] as $a
    | reduce range($a | length) as $i ($fmt; gsub("\\{\($i)\\}"; $a[$i]));'
flat="$defs"' (paths | .[-1] | strings), (.. | scalars | tostring), ((paths | .[-1] | strings), (.. | strings) | render)'
# 只有值（不含鍵），給不具名取用的檢查；鍵 secrets 底下直接是值（secrets: inherit）另外印成一行「secrets: <值>」
values="$defs"' (.. | scalars | tostring), (.. | strings | render),
  (paths(scalars) as $p | select(($p[-1] | strings | ascii_downcase) == "secrets") | "secrets: \(getpath($p))")'

shopt -s nullglob globstar
files=(.github/workflows/*.yml .github/workflows/*.yaml .github/actions/**/*.yml .github/actions/**/*.yaml)
bad=0
for f in "${files[@]}"; do
  if ! yq_json "$f"; then echo "$f 無法解析成單一份 YAML 文件，無從檢查（解析不了的檔不放行）："; sed 's/^/  /' <<<"$json_err"; bad=1; continue; fi
  if ! parsed=$(jq -r "$flat" <<<"$json") || ! vals=$(jq -r "$values" <<<"$json"); then
    echo "$f 解析後的值取不出來，無從檢查"; bad=1; continue
  fi
  if hits=$(grep -inE "$banned" "$f"); then
    echo "$f 用了長效金鑰（雲端一律走 OIDC；Claude 用訂閱憑證）："; sed 's/^/  /' <<<"$hits"; bad=1
  elif hits=$(grep -iE "$banned" <<<"$parsed"); then
    echo "$f 用了長效金鑰（解析後才看得到：YAML 的跳脫或 format() 組出來的名稱；雲端一律走 OIDC）："; sed 's/^/  /' <<<"$hits"; bad=1
  fi
  while IFS= read -r name; do
    ok=0; for a in "${allowed[@]}"; do [[ "$name" == "$a" ]] && ok=1; done
    ((ok)) || { echo "$f 引用了不在允許清單的秘密 secrets.$name"; bad=1; }
    for a in "${drill[@]}"; do
      [[ "$name" != "$a" || "$f" == "$(drill_file "$a")" ]] || { echo "$f 引用了演練憑證 secrets.$name：這把只能在 $(drill_file "$a") 引用"; bad=1; }
    done
  done < <({ grep -oiE 'secrets\.[A-Za-z0-9_]+' "$f"; grep -oiE 'secrets\.[A-Za-z0-9_]+' <<<"$parsed"; } | sed -E 's/^[^.]*\.//' | sort -u)
  # 不具名的取用（toJSON(secrets)、secrets[…]、secrets.*、secrets: inherit）會繞過允許清單：解析後的值去掉具名引用後，
  # 只要還看得到 secrets 這個字就擋（鍵不算：對映鍵 secrets: 底下的具名傳遞照常，直接是值的另外印成「secrets: <值>」）。
  # 運算式的 context 名稱不分大小寫（SECRETS.X、toJSON(Secrets) 一樣讀得到），先轉小寫再比；
  # 上面具名的取用也不分大小寫地抓，名稱大小寫和允許清單不同就當成不在清單。
  lower=$(tr '[:upper:]' '[:lower:]' <<<"$vals")
  if hits=$(sed -E 's/secrets\.[a-z0-9_]+//g' <<<"$lower" | grep -E '(^|[^a-z0-9_-])secrets([^a-z0-9_-]|$)'); then
    echo "$f 不具名地取用秘密（toJSON(secrets)、secrets[…]、secrets.*、secrets: inherit 都無法檢查；只是文字寫到 secrets，例如步驟名稱，也會擋，換個說法即可）："
    sed 's/^/  /' <<<"$hits"; bad=1
  fi
  if hits=$(grep -iE "vars(\.|\[[[:space:]]*['\"])($secret_like)([^A-Za-z0-9_]|$)" <<<"$vals"); then
    echo "$f 用 vars 讀秘密或部署識別碼（步驟標頭會在 add-mask 之前印出原值，要改成 secrets.<名稱>）："; sed 's/^/  /' <<<"$hits"; bad=1
  fi
  if hits=$(sed -E "s/vars\.[a-z0-9_]+//g; s/vars\[[[:space:]]*'[a-z0-9_]+'[[:space:]]*\]//g" <<<"$lower" | grep -E '(^|[^a-z0-9_-])vars([^a-z0-9_-]|$)'); then
    echo "$f 不具名地讀 vars（toJSON(vars)、vars[運算式]、vars.* 組出的名稱無法檢查；只是文字寫到 vars 也會擋，換個說法即可）："
    sed 's/^/  /' <<<"$hits"; bad=1
  fi
done
((bad)) && exit 1
echo "workflow 秘密：${#files[@]} 個檔只引用 ${allowed[*]}，沒有長效金鑰，部署識別碼都不經 vars"
