#!/usr/bin/env bash
# 雲端身分的信任條件擋不到的那一段，用靜態檢查擋（#114 P-19、#41 已知限制、交接 docs/handoff/02「realtime-arcade 這邊要配合的 workflow 改動」）。
# 角色的信任條件看 OIDC 權杖的 sub、job_workflow_ref、ref：預備環境的角色綁 image.yml@main 且 sub 為 ref:refs/heads/main；
# 正式環境的角色綁 release.yml@main、sub 為 environment:prod、ref 為 refs/heads/main。pull_request_target、workflow_run、
# schedule 這類觸發在 main 的情境執行，ref 也是 main【推論，交接 02】，信任條件分不出來；workflow_call 會讓別的分支以被呼叫檔的身分拿到權杖。
# 所以：
#   1. 任何 workflow 不得用 pull_request_target、workflow_run 觸發。例外只有 review.yml 的 pull_request_target（審查要在基準分支的
#      情境跑，見檔頭），而且它不得換雲端身分、不得掛 environment；check-review-check.sh 另外限定它只能有這一個觸發。
#   2. 能拿 OIDC 權杖的 workflow（任何一層 permissions 有 id-token: write，或 write-all）只能由 push、pull_request 觸發。
#      用允許清單而不是禁止清單：GitHub 之後新增的觸發，預設不放行。
#   3. 用到正式環境身分的 job 一定要掛 environment: prod（擁有者是必要審核者，核准前 job 不會開始）。正式環境身分是：
#      job 裡引用 ARCADE_PUSH_ROLE、ARCADE_DEPLOY_ROLE（不分大小寫），或 role-to-assume 不是預備環境的兩個角色之一（看不出是誰就當成正式）。
#      workflow 層的 env 不得引用正式環境角色（掛不了環境）；不得在 workflow 裡直接用 CLI 換身分（看不出換哪個角色）。
# 判斷看 YAML 解析後的值（字串、清單、字典、引號、跳脫字元、錨點都由解析器還原，lessons L-022）；有重複鍵、找不到觸發、解析不了都不放行。
# 限制：只看 workflow 檔本身；workflow 呼叫的腳本裡自己去拿權杖（例如 deploy/ci/oidc-claims.sh 只印 claim）看不到，靠審查與信任條件。
# 兩處執行：make lint-ci（PR 自己的樹）；審查 workflow 的 review-passed 經 check-review-check.sh 以基準分支的這支掃 PR 的檔（pr-head/），
# 後者 PR 改不掉。用法：check-workflow-triggers.sh [repo 根目錄]（預設本 repo；CHECK_ROOT 亦可）。
set -uo pipefail
here="$(cd "$(dirname "$0")" && pwd)"
root=${1:-${CHECK_ROOT:-$here/..}}
cd "$root" || exit 1
shopt -s nullglob nocaseglob # 副檔名不分大小寫：.YML、.Yaml 也要掃
# shellcheck source=scripts/lib/yq-json.sh
source "$here/lib/yq-json.sh" || exit 1 # yq_json：解析成 JSON，stderr 不混進輸出（lessons L-024）

forbidden=(pull_request_target workflow_run)
exempt_file=review.yml exempt_trigger=pull_request_target # 唯一的例外（規則 1）
oidc_triggers=(push pull_request)                         # 能拿權杖的 workflow 只收這兩種（規則 2）
oidc_list=$(printf "%s、" "${oidc_triggers[@]}") && oidc_list=${oidc_list%、} # 訊息用；不靠 IFS 接字（多位元組的 IFS 看語系）
prod_roles='arcade_push_role|arcade_deploy_role'          # 正式環境的角色（repo secrets；check-workflow-secrets.sh 的 deployed）
next_roles='arcade_next_push_role|arcade_next_deploy_role'
prod_ref="secrets(\\.($prod_roles)\\b|\\[[[:space:]]*['\"]($prod_roles)['\"][[:space:]]*\\])"

bad=0 n=0
report() { echo "$1"; [[ -n ${2:-} ]] && sed 's/^/  /' <<<"$2"; bad=1; }
in_list() { local x=$1 y; shift; for y in "$@"; do [[ $x == "$y" ]] && return 0; done; return 1; }

for f in .github/workflows/*.yml .github/workflows/*.yaml; do
  n=$((n + 1))
  name=${f##*/}
  if ! yq_json "$f"; then report "$f 無法解析成單一份 YAML 文件：" "$json_err"; continue; fi
  # 重複的鍵：jq 解析時只留最後一個，看不到前一個（例如兩個 on:）。串流模式會吐出每一個，數量不同就是有重複
  if [[ $(jq -c --stream . <<<"$json" | wc -l) != $(jq -c . <<<"$json" | jq -c --stream . | wc -l) ]]; then
    report "$f 有重複的鍵：解析後只留一個，檢查看不到另一個"; continue
  fi
  # 觸發名稱：on 是字串、清單或字典（含空字典、null）；用串流讀，每一種寫法都拿得到名稱
  triggers=$(jq -r --stream '
    select(length == 2 and .[0][0] == "on") | .[0] as $p
    | if ($p | length) == 1 then (.[1] | strings)
      elif ($p[1] | type) == "number" then (if ($p | length) == 2 then (.[1] | tostring) else empty end)
      else $p[1] end' <<<"$json" | tr '[:upper:]' '[:lower:]' | sort -u)
  if [[ -z $triggers ]]; then report "$f 找不到觸發條件（on）：判斷不了的檔不放行"; continue; fi
  mapfile -t trig <<<"$triggers"

  exempt=0
  for t in "${trig[@]}"; do
    in_list "$t" "${forbidden[@]}" || continue
    if [[ $name == "$exempt_file" && $t == "$exempt_trigger" ]]; then exempt=1; continue; fi
    report "$f 的觸發有 $t：它在 main 的情境執行，雲端身分的信任條件分不出來（只有 $exempt_file 可以用 $exempt_trigger）"
  done

  lower=$(jq -c . <<<"$json" | tr '[:upper:]' '[:lower:]')
  if ((exempt)); then
    if jq -e '[(.jobs // {})[] | objects | has("environment")] | any' <<<"$json" >/dev/null; then
      report "$f 用 $exempt_trigger，不得掛 environment"
    fi
    if grep -qE 'role-to-assume|configure-aws-credentials|assume-role-with-web-identity|assumerolewithwebidentity' <<<"$lower"; then
      report "$f 用 $exempt_trigger，不得換雲端身分"
    fi
    continue # 其餘規則管的是部署 workflow；審查 workflow 的權杖只給 claude-code-action 驗證用
  fi

  # 規則 2：能拿 OIDC 權杖的 workflow 只收 push、pull_request
  oidc=$(jq -r '[.permissions, ((.jobs // {})[] | objects | .permissions)]
    | map(select(. != null) | if type == "string" then ascii_downcase == "write-all"
          elif type == "object" then (with_entries(.key |= ascii_downcase) | .["id-token"] | tostring | ascii_downcase) == "write"
          else false end) | any' <<<"$json")
  if [[ $oidc == true ]]; then
    extra=()
    for t in "${trig[@]}"; do in_list "$t" "${oidc_triggers[@]}" || extra+=("$t"); done
    if ((${#extra[@]})); then
      report "$f 能拿 OIDC 權杖，觸發只能是 $oidc_list（多了 ${extra[*]}）"
    fi
  fi

  # 規則 3：正式環境的身分要經 prod 環境
  if jq -c '.env // {}' <<<"$json" | tr '[:upper:]' '[:lower:]' | grep -qE "$prod_ref"; then
    report "$f 的 workflow 層 env 引用了正式環境的角色：只能寫在掛 environment: prod 的 job 裡"
  fi
  while IFS=$'\x1f' read -r job env_name text roles; do # 用 0x1F 分欄：tab 是空白字元，空欄位會被併掉
    [[ -n $job ]] || continue
    if grep -qE 'assume-role-with-web-identity|assumerolewithwebidentity' <<<"$text"; then
      report "$f 的 job $job 直接用 CLI 換身分：一律用 configure-aws-credentials 的 role-to-assume，檢查才看得到換哪個角色"
    fi
    prod=0
    grep -qE "$prod_ref" <<<"$text" && prod=1
    for r in $roles; do # 去掉空白後的 role-to-assume 值，一個一個比；不是預備環境的兩個角色就當成正式
      [[ $r =~ ^\$\{\{secrets\.($next_roles)\}\}$ ]] || prod=1
    done
    if ((prod)) && [[ $env_name != prod ]]; then
      report "$f 的 job $job 用了正式環境的身分，要掛 environment: prod（目前：${env_name:-沒掛}）"
    fi
  done < <(jq -r '(.jobs // {}) | to_entries[] | select(.value | type == "object") | .key as $k | .value
    | [$k,
       (.environment | if type == "object" then (.name // "" | tostring) elif . == null then "" else tostring end),
       ([.. | strings] | join(" ") | ascii_downcase | gsub("[\t\n\r]"; " ")),
       ([.. | objects | .["role-to-assume"]? // empty | tostring | ascii_downcase | gsub("\\s"; "")] | join(" "))]
    | map(gsub("[\n\r\u001f]"; " ")) | join("\u001f")' <<<"$json")
done
((bad)) && exit 1
echo "workflow 觸發與身分：$n 個 workflow 檔，沒有在 main 情境執行的觸發（$exempt_file 的 $exempt_trigger 除外），拿權杖的只由 $oidc_list 觸發，正式環境身分都掛 prod"
