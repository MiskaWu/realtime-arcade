#!/usr/bin/env bash
# check-workflow-triggers.sh 的回歸測試：在 main 情境執行的觸發、能拿 OIDC 權杖的 workflow 的觸發、正式環境身分要掛 prod 環境（#114 P-19）。
# 由 make test-scripts（scripts/run-script-tests.sh）在誘餌 repo 裡執行；每條規則都有「一定過」與「一定不過」的資料（lessons L-014），
# 寫法涵蓋字串、清單、行內與區塊字典、引號、跳脫字元、錨點、大小寫。資料在暫存目錄現做，不放進 repo。用法：check-workflow-triggers.test.sh
source "$(dirname "$0")/lib/script-test.sh" || exit 1

d=$work/wt && wf=$d/.github/workflows && mkdir -p "$wf"
chk="$here/check-workflow-triggers.sh"
w() { cat >"$wf/$1"; } # 用法：w <檔名> <<'EOF' … EOF

# 現在這個 repo 的形狀（縮小版）：審查用 pull_request_target、不換雲端身分；預備環境由 push 觸發、不掛環境；
# 正式環境只由 push 觸發、換身分的 job 掛 prod；CI 有排程與手動觸發，但不拿 OIDC 權杖。
base() {
  rm -f "$wf"/*
  w review.yml <<'EOF'
on:
  pull_request_target:
    types: [opened]
permissions: {}
jobs:
  review:
    permissions: { contents: read, id-token: write }
    steps:
      - uses: anthropics/claude-code-action@x
        with: { claude_code_oauth_token: "${{ secrets.CLAUDE_CODE_OAUTH_TOKEN }}" }
EOF
  w image.yml <<'EOF'
on:
  pull_request:
    paths: [deploy/**]
  push:
    branches: [main]
jobs:
  deploy-next:
    permissions:
      id-token: write
    steps:
      - uses: aws-actions/configure-aws-credentials@x
        with:
          role-to-assume: ${{ secrets.ARCADE_NEXT_DEPLOY_ROLE }}
      - uses: aws-actions/configure-aws-credentials@x
        with: { role-to-assume: "${{secrets.ARCADE_NEXT_PUSH_ROLE}}" }
EOF
  w release.yml <<'EOF'
on:
  push:
    branches: [main]
    paths: [release/manifest.json]
permissions: {}
jobs:
  deploy-prod:
    environment: prod
    permissions: { contents: read, id-token: write }
    steps:
      - name: 確認識別碼
        env:
          ARCADE_PUSH_ROLE: ${{ secrets.ARCADE_PUSH_ROLE }}
        run: deploy/ci/deploy-ids.sh ARCADE_PUSH_ROLE
      - uses: aws-actions/configure-aws-credentials@x
        with:
          role-to-assume: ${{ secrets.ARCADE_DEPLOY_ROLE }}
  tag:
    permissions: { contents: write }
    steps:
      - run: git push origin "refs/tags/v1.0.0"
EOF
  w ci.yml <<'EOF'
on:
  pull_request:
  push:
    branches: [main]
  schedule:
    - cron: "17 19 * * *"
  workflow_dispatch:
permissions:
  contents: read
jobs:
  l0:
    steps:
      - run: make verify-l0 # 註解裡寫 workflow_run、pull_request_target、secrets.ARCADE_DEPLOY_ROLE 不算
EOF
}

base
expect 0 "觸發：現在的形狀（審查用 pull_request_target、預備 push、正式掛 prod、CI 有排程）" "$chk" "$d"
w release.yml <<'EOF'
on: { push: { branches: [main] } }
jobs:
  deploy-prod:
    environment:
      name: prod
      url: https://example.com/
    permissions: { id-token: write }
    steps:
      - uses: aws-actions/configure-aws-credentials@x
        with: { role-to-assume: "${{ secrets.ARCADE_PUSH_ROLE }}" }
EOF
expect 0 "觸發：environment 寫成字典（name: prod）也認得" "$chk" "$d"

# 規則一：任何 workflow 出現 pull_request_target、workflow_run 就失敗（審查 workflow 的 pull_request_target 例外）
base
printf 'on: workflow_run\njobs: { a: { steps: [ { run: "true" } ] } }\n' >"$wf/release.yml"
expect_out 1 "觸發：字串寫法 on: workflow_run" "release.yml 的觸發有 workflow_run" "$chk" "$d"
base
printf 'on: [push, pull_request_target]\njobs: {}\n' >"$wf/ci.yml"
expect_out 1 "觸發：清單寫法，沒拿權杖的 workflow 也擋" "ci.yml 的觸發有 pull_request_target" "$chk" "$d"
base
printf 'on:\n  push:\n  workflow_run:\n    workflows: [ci]\n    types: [completed]\njobs: {}\n' >"$wf/ci.yml"
expect_out 1 "觸發：區塊字典寫法" "ci.yml 的觸發有 workflow_run" "$chk" "$d"
base
printf 'on: { push: {}, workflow_run: { workflows: [ci] } }\njobs: {}\n' >"$wf/ci.yml"
expect_out 1 "觸發：行內字典寫法" "ci.yml 的觸發有 workflow_run" "$chk" "$d"
base
printf '"on":\n  "workflow_\\x72un":\n    workflows: [ci]\njobs: {}\n' >"$wf/ci.yml"
expect_out 1 "觸發：鍵加引號、名稱用跳脫字元拼" "ci.yml 的觸發有 workflow_run" "$chk" "$d"
base
printf 'x-trig: &t pull_request_target\non: [push, *t]\njobs: {}\n' >"$wf/ci.yml"
expect_out 1 "觸發：用錨點帶進來" "ci.yml 的觸發有 pull_request_target" "$chk" "$d"
base
printf 'on: [Pull_Request_Target]\njobs: {}\n' >"$wf/ci.yml"
expect_out 1 "觸發：大小寫不同" "ci.yml 的觸發有 pull_request_target" "$chk" "$d"
base
printf 'on:\n  pull_request_target:\njobs: {}\n' >"$wf/other.yml"
expect_out 1 "觸發：例外只給審查 workflow，別的檔不行" "other.yml 的觸發有 pull_request_target" "$chk" "$d"
base
printf 'on:\n  pull_request_target:\n  workflow_run:\n    workflows: [ci]\njobs: {}\n' >"$wf/review.yml"
expect_out 1 "觸發：審查 workflow 也不能有 workflow_run" "review.yml 的觸發有 workflow_run" "$chk" "$d"
base
printf 'on: [pull_request_target]\njobs:\n  review:\n    environment: prod\n    steps: [ { run: "true" } ]\n' >"$wf/review.yml"
expect_out 1 "觸發：審查 workflow 掛 environment" "review.yml 用 pull_request_target，不得掛 environment" "$chk" "$d"
base
printf 'on: [pull_request_target]\njobs:\n  review:\n    permissions: { id-token: write }\n    steps:\n      - uses: aws-actions/configure-aws-credentials@x\n        with: { role-to-assume: "${{ secrets.ARCADE_NEXT_PUSH_ROLE }}" }\n' >"$wf/review.yml"
expect_out 1 "觸發：審查 workflow 換雲端身分" "review.yml 用 pull_request_target，不得換雲端身分" "$chk" "$d"
# 資安快審第一輪（#124）：例外只看審查 workflow 自己的步驟，可重用 workflow 與多出來的觸發都繞得過
base
printf 'on: [pull_request_target, schedule]\npermissions: { id-token: write }\njobs:\n  r: { runs-on: x, steps: [ { run: "true" } ] }\n' >"$wf/review.yml"
expect_out 1 "觸發：審查 workflow 只能有這一個觸發（不靠 check-review-check.sh）" "review.yml 用 pull_request_target，不得有別的觸發（多了 schedule）" "$chk" "$d"
base
w review.yml <<'EOF'
on: pull_request_target
permissions: { id-token: write, contents: read }
jobs:
  r:
    uses: ./.github/workflows/rel.yml
    secrets: inherit
EOF
w rel.yml <<'EOF'
on: [push, workflow_call]
jobs:
  d:
    runs-on: ubuntu-latest
    environment: prod
    steps:
      - uses: aws-actions/configure-aws-credentials@v4
        with: { role-to-assume: "${{ secrets.ARCADE_DEPLOY_ROLE }}", aws-region: x }
EOF
expect_out 1 "觸發：審查 workflow 呼叫可重用 workflow" "review.yml 用 pull_request_target，不得呼叫可重用 workflow" "$chk" "$d"
expect_out 1 "權杖：被呼叫的 workflow 沒寫 permissions（繼承呼叫端的權杖）" "rel.yml 能拿 OIDC 權杖，觸發只能是 push、pull_request（多了 workflow_call）" "$chk" "$d"
base
printf 'on: [pull_request_target]\njobs:\n  review:\n    env: { ALL: "${{ toJSON(secrets) }}" }\n    steps: [ { run: "true" } ]\n' >"$wf/review.yml"
expect_out 1 "觸發：審查 workflow 拿整包秘密" "review.yml 用 pull_request_target，不得引用正式環境的角色或整包秘密" "$chk" "$d"
# 資安快審第二輪（#124）：本地 action 的 action.yml 不在 workflows 底下，這支掃不到它裡面換不換身分
base
printf 'on: [pull_request_target]\njobs:\n  review:\n    permissions: { id-token: write }\n    steps:\n      - uses: ./.github/actions/review-setup\n' >"$wf/review.yml"
expect_out 1 "觸發：審查 workflow 用本地 action" "review.yml 用 pull_request_target，不得用本地 action" "$chk" "$d"
base
printf 'on: [pull_request_target]\njobs:\n  review:\n    steps:\n      - { name: x, "uses": " ../x/.github/actions/a" }\n' >"$wf/review.yml"
expect_out 1 "觸發：審查 workflow 用本地 action（行內字典、前面有空白、../）" "review.yml 用 pull_request_target，不得用本地 action" "$chk" "$d"

# 規則二：能拿 OIDC 權杖的 workflow 只能由 push、pull_request 觸發
base
printf 'on: { push: { branches: [main] }, workflow_dispatch: {} }\njobs:\n  a:\n    permissions: { id-token: write }\n    steps: [ { run: "true" } ]\n' >"$wf/image.yml"
expect_out 1 "權杖：手動觸發" "image.yml 能拿 OIDC 權杖，觸發只能是 push、pull_request（多了 workflow_dispatch）" "$chk" "$d"
base
printf 'on:\n  push:\n  schedule:\n    - cron: "0 0 * * *"\njobs:\n  a:\n    permissions:\n      id-token: write\n    steps: [ { run: "true" } ]\n' >"$wf/image.yml"
expect_out 1 "權杖：排程（在 main 情境執行）" "多了 schedule" "$chk" "$d"
base
printf 'on: [push, workflow_call]\njobs:\n  a:\n    permissions: { id-token: write }\n    steps: [ { run: "true" } ]\n' >"$wf/release.yml"
expect_out 1 "權杖：可被別的 workflow 呼叫" "多了 workflow_call" "$chk" "$d"
base
printf 'on: [push, schedule]\npermissions:\n  id-token: write\njobs:\n  a:\n    steps: [ { run: "true" } ]\n' >"$wf/ci.yml"
expect_out 1 "權杖：workflow 層給 id-token" "ci.yml 能拿 OIDC 權杖" "$chk" "$d"
base
printf 'on: [push, issue_comment]\npermissions: write-all\njobs:\n  a:\n    steps: [ { run: "true" } ]\n' >"$wf/ci.yml"
expect_out 1 "權杖：write-all 也算" "ci.yml 能拿 OIDC 權杖" "$chk" "$d"
base
printf 'on: [push, schedule]\njobs:\n  a:\n    permissions: { "id-tok\\x65n": write }\n    steps: [ { run: "true" } ]\n' >"$wf/ci.yml"
expect_out 1 "權杖：權限名稱用跳脫字元" "ci.yml 能拿 OIDC 權杖" "$chk" "$d"
# 看有沒有在用，不只看權限宣告（資安快審第一輪）
base
printf 'on: workflow_call\njobs:\n  d:\n    runs-on: x\n    steps:\n      - uses: aws-actions/configure-aws-credentials@v4\n        with: { role-to-assume: "${{ secrets.ARCADE_NEXT_PUSH_ROLE }}" }\n' >"$wf/img.yml"
expect_out 1 "權杖：只有 workflow_call、沒寫 permissions、換預備身分" "img.yml 能拿 OIDC 權杖，觸發只能是 push、pull_request（多了 workflow_call）" "$chk" "$d"
base
printf 'on: workflow_call\njobs:\n  d: { runs-on: x, steps: [ { run: "true" } ] }\n' >"$wf/lib.yml"
expect_out 1 "權杖：可被呼叫的 workflow 一律當成拿得到權杖" "lib.yml 能拿 OIDC 權杖" "$chk" "$d"
base
printf 'on: [push, schedule]\njobs:\n  a:\n    steps:\n      - uses: aws-actions/configure-aws-credentials@x\n        with: { role-to-assume: "${{ secrets.ARCADE_NEXT_PUSH_ROLE }}" }\n' >"$wf/image.yml"
expect_out 1 "權杖：沒寫 id-token，但有換身分的步驟" "image.yml 能拿 OIDC 權杖，觸發只能是 push、pull_request（多了 schedule）" "$chk" "$d"

# 規則三：正式環境的身分一定要經 prod 環境（擁有者核准）
base
printf 'on: [push]\njobs:\n  sneak:\n    permissions: { id-token: write }\n    steps:\n      - uses: aws-actions/configure-aws-credentials@x\n        with: { role-to-assume: "${{ secrets.ARCADE_DEPLOY_ROLE }}" }\n' >"$wf/release.yml"
expect_out 1 "身分：正式環境角色沒掛 environment" "release.yml 的 job sneak 用了正式環境的身分，要掛 environment: prod（目前：沒掛）" "$chk" "$d"
base
printf 'on: [push]\njobs:\n  a:\n    environment: staging\n    env: { R: "${{ secrets.arcade_push_role }}" }\n    steps: [ { run: "true" } ]\n' >"$wf/release.yml"
expect_out 1 "身分：掛別的環境、秘密名稱小寫" "job a 用了正式環境的身分，要掛 environment: prod（目前：staging）" "$chk" "$d"
base
printf 'on: [push]\njobs:\n  a:\n    environment: ${{ github.ref_name }}\n    steps:\n      - uses: aws-actions/configure-aws-credentials@x\n        with: { role-to-assume: "${{ secrets.ARCADE_PUSH_ROLE }}" }\n' >"$wf/release.yml"
expect_out 1 "身分：環境名稱用運算式" "要掛 environment: prod" "$chk" "$d"
base
printf 'on: [push]\njobs:\n  a:\n    permissions: { id-token: write }\n    steps:\n      - uses: aws-actions/configure-aws-credentials@x\n        with: { role-to-assume: "${{ env.ROLE }}" }\n' >"$wf/image.yml"
expect_out 1 "身分：換到看不出是哪個的角色，當成正式環境" "image.yml 的 job a 用了正式環境的身分" "$chk" "$d"
base
printf 'on: [push]\nenv:\n  ROLE: ${{ secrets.ARCADE_DEPLOY_ROLE }}\njobs:\n  a:\n    environment: prod\n    steps: [ { run: "true" } ]\n' >"$wf/release.yml"
expect_out 1 "身分：workflow 層的 env 引用正式環境角色" "release.yml 的 workflow 層 env 引用了正式環境的角色" "$chk" "$d"
base
printf 'on: [push]\njobs:\n  a:\n    permissions: { id-token: write }\n    steps:\n      - run: aws sts assume-role-with-web-identity --role-arn "$R" --web-identity-token "$T"\n' >"$wf/image.yml"
expect_out 1 "身分：在 workflow 裡直接用 CLI 換身分" "image.yml 的 job a 自己拿權杖或換身分" "$chk" "$d"
# 資安快審第一輪的建議：拿得到全部秘密的寫法當成正式身分；自己拿 OIDC 權杖、用 SDK 的環境變數換身分也擋
base
printf 'on: [push]\njobs:\n  d:\n    env: { ALL: "${{ toJSON( secrets ) }}" }\n    steps: [ { run: "true" } ]\n' >"$wf/x.yml"
expect_out 1 "身分：toJSON(secrets) 拿全部秘密" "x.yml 的 job d 用了正式環境的身分" "$chk" "$d"
base
printf 'on: [push]\njobs:\n  d:\n    steps:\n      - uses: aws-actions/configure-aws-credentials@x\n        with: { role-to-assume: "${{ secrets[format(%s, %s)] }}" }\n' "'ARCADE_{0}'" "'DEPLOY_ROLE'" >"$wf/x.yml"
expect_out 1 "身分：secrets[運算式] 動態取秘密" "x.yml 的 job d 用了正式環境的身分" "$chk" "$d"
base
printf 'on: [push]\njobs:\n  d:\n    uses: example/wf/.github/workflows/deploy.yml@0123456789abcdef0123456789abcdef01234567\n    secrets: inherit\n' >"$wf/x.yml"
expect_out 1 "身分：把全部秘密交給可重用 workflow（secrets: inherit）" "x.yml 的 job d 用了正式環境的身分" "$chk" "$d"
base
printf 'on: [push]\njobs:\n  d:\n    permissions: { id-token: write }\n    steps:\n      - run: |\n          curl -sH "Authorization: bearer $ACTIONS_ID_TOKEN_REQUEST_TOKEN" "$ACTIONS_ID_TOKEN_REQUEST_URL" > /tmp/t\n' >"$wf/x.yml"
expect_out 1 "身分：自己向 OIDC 權杖網址要權杖" "x.yml 的 job d 自己拿權杖或換身分" "$chk" "$d"
base
printf 'on: [push]\njobs:\n  d:\n    env: { AWS_WEB_IDENTITY_TOKEN_FILE: /tmp/t, AWS_ROLE_ARN: x }\n    steps: [ { run: aws sts get-caller-identity } ]\n' >"$wf/x.yml"
expect_out 1 "身分：用 SDK 的環境變數換身分（寫在鍵名）" "x.yml 的 job d 自己拿權杖或換身分" "$chk" "$d"
base
printf 'on: [push]\njobs:\n  d:\n    permissions: { id-token: write }\n    steps:\n      - uses: aws-actions/configure-aws-credentials@x\n        with: { role-to-assume: "${{ secrets[%s] }}" }\n' "'ARCADE_NEXT_PUSH_ROLE'" >"$wf/image.yml"
expect 1 "身分：secrets['名稱'] 寫法的預備角色，role-to-assume 比對不到就當正式（不掛 prod 擋下）" "$chk" "$d"

# 判斷不了的檔不放行
base
printf 'on: [push]\non: [workflow_run]\njobs: {}\n' >"$wf/ci.yml"
expect_out 1 "解析：重複的鍵（解析後只留一個，看不到另一個）" "ci.yml 有重複的鍵" "$chk" "$d"
base
printf 'jobs:\n  a:\n    steps: [ { run: "true" } ]\n' >"$wf/ci.yml"
expect_out 1 "解析：找不到觸發條件" "ci.yml 找不到觸發條件" "$chk" "$d"
base
printf 'on: [push\n' >"$wf/ci.yml"
expect_out 1 "解析：解析不了" "yq 結束碼" "$chk" "$d"
base
printf 'on: [workflow_run]\njobs: {}\n' >"$wf/extra.YML"
expect_out 1 "解析：副檔名大寫也掃" "extra.YML 的觸發有 workflow_run" "$chk" "$d"

# 審查 workflow 的 review-passed 用基準分支的 check-review-check.sh 掃 PR：它要連這支一起跑，PR 才改不掉這道檢查
base
expect 0 "審查閘門：現在的形狀通過" "$here/check-review-check.sh" "$d"
printf 'on: [push, workflow_run]\njobs: {}\n' >"$wf/release.yml"
expect_out 1 "審查閘門：也擋 workflow_run" "release.yml 的觸發有 workflow_run" "$here/check-review-check.sh" "$d"

finish check-workflow-triggers
