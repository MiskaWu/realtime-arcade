#!/usr/bin/env bash
# check-workflow-secrets.sh 的回歸測試：workflow 不用長效金鑰、不整包取用秘密（憲法第 15 條）
# 由 make test-scripts（scripts/run-script-tests.sh）在誘餌 repo 裡執行；每支至少一組「一定過」與一組「一定不過」的資料，
# 證明檢查真的會擋（lessons L-014）。資料在暫存目錄現做，不放進 repo。用法：check-workflow-secrets.test.sh
source "$(dirname "$0")/lib/script-test.sh" || exit 1

d=$work/wf && mkdir -p "$d/.github/workflows"
printf 'jobs:\n  a:\n    steps:\n      - run: echo ${{ secrets.GITHUB_TOKEN }}\n      - uses: x\n        with: { claude_code_oauth_token: "${{ secrets.CLAUDE_CODE_OAUTH_TOKEN }}" }\n' >"$d/.github/workflows/ok.yml"
expect 0 "workflow 金鑰：只用短效與允許的秘密" env CHECK_ROOT="$d" "$here/check-workflow-secrets.sh"
printf 'jobs:\n  a:\n    steps:\n      - uses: aws-actions/configure-aws-credentials@x\n        with: { aws-access-key-id: "${{ secrets.AWS_ACCESS_KEY_ID }}" }\n' >"$d/.github/workflows/bad.yml"
expect 1 "workflow 金鑰：長效雲端金鑰" env CHECK_ROOT="$d" "$here/check-workflow-secrets.sh"
printf 'jobs:\n  a:\n    steps:\n      - run: echo ${{ secrets.DEPLOY_PASSWORD }}\n' >"$d/.github/workflows/bad.yml"
expect 1 "workflow 金鑰：不在允許清單的秘密" env CHECK_ROOT="$d" "$here/check-workflow-secrets.sh"
printf 'jobs:\n  a:\n    env: { ALL: "${{ toJSON(secrets) }}" }\n' >"$d/.github/workflows/bad.yml"
expect 1 "workflow 金鑰：toJSON(secrets) 一次取出全部秘密" env CHECK_ROOT="$d" "$here/check-workflow-secrets.sh"
printf 'jobs:\n  a:\n    uses: ./.github/workflows/x.yml\n    secrets: inherit\n' >"$d/.github/workflows/bad.yml"
expect 1 "workflow 金鑰：secrets: inherit" env CHECK_ROOT="$d" "$here/check-workflow-secrets.sh"
printf 'jobs:\n  a:\n    uses: ./.github/workflows/x.yml\n    secrets:\n      token: ${{ secrets.GITHUB_TOKEN }}\n    steps:\n      - run: make check-secrets-history # secrets 只在註解\n' >"$d/.github/workflows/bad.yml"
expect 0 "workflow 金鑰：具名傳遞與指令名稱裡的 secrets 不算" env CHECK_ROOT="$d" "$here/check-workflow-secrets.sh"

# 部署識別碼（角色、倉庫、儲存桶、主機、租戶網址）只能放 secrets：用 vars 傳時，步驟標頭在 add-mask 之前就把值原樣印出（lessons L-302）
printf 'jobs:\n  a:\n    if: vars.ARCADE_NEXT_DEPLOY_ENABLED == %s\n    steps:\n      - uses: aws-actions/configure-aws-credentials@x\n        with: { role-to-assume: "${{ secrets.ARCADE_NEXT_DEPLOY_ROLE }}", aws-region: "${{ vars.AWS_REGION }}" }\n      - env: { URLS: "${{ secrets.TENANT_HEALTH_URLS }}", BUCKET: "${{ secrets.DEPLOY_BUCKET }}" }\n        run: true\n' "\"'true'\"" >"$d/.github/workflows/bad.yml"
expect 0 "workflow 金鑰：部署識別碼從 secrets 讀，區域與開關從 vars 讀" env CHECK_ROOT="$d" "$here/check-workflow-secrets.sh"
printf 'jobs:\n  a:\n    steps:\n      - env: { ROLE: "${{ vars.ARCADE_NEXT_PUSH_ROLE }}" }\n        run: echo "::add-mask::$ROLE"\n' >"$d/.github/workflows/bad.yml"
expect_out 1 "workflow 金鑰：部署識別碼從 vars 讀" "vars.ARCADE_NEXT_PUSH_ROLE" env CHECK_ROOT="$d" "$here/check-workflow-secrets.sh"
printf 'jobs:\n  a:\n    if: vars.TENANT_HEALTH_URLS != %s\n' "\"''\"" >"$d/.github/workflows/bad.yml"
expect 1 "workflow 金鑰：job 開關讀秘密名稱的 vars" env CHECK_ROOT="$d" "$here/check-workflow-secrets.sh"
printf 'jobs:\n  a:\n    steps:\n      - env: { B: "${{ vars[%s] }}" }\n        run: true\n' "'DEPLOY_BUCKET'" >"$d/.github/workflows/bad.yml"
expect 1 "workflow 金鑰：vars[…] 讀部署識別碼" env CHECK_ROOT="$d" "$here/check-workflow-secrets.sh"
printf 'jobs:\n  a:\n    steps:\n      - env: { ROLE: "${{ vars.STAGING_DEPLOY_ROLE }}" }\n        run: true\n' >"$d/.github/workflows/bad.yml"
expect 1 "workflow 金鑰：新的角色或倉庫名稱也不能放 vars" env CHECK_ROOT="$d" "$here/check-workflow-secrets.sh"
# 允許清單放寬後，長效金鑰可以借允許的名稱傳進來：金鑰的寫法要不分大小寫地擋（#62 第二輪 M-2，lessons L-303）
printf 'jobs:\n  a:\n    steps:\n      - run: aws configure set aws_access_key_id "${{ secrets.DEPLOY_BUCKET }}"\n' >"$d/.github/workflows/bad.yml"
expect_out 1 "workflow 金鑰：借允許的秘密名稱傳長效金鑰（小寫的 aws configure 寫法）" "aws_access_key_id" env CHECK_ROOT="$d" "$here/check-workflow-secrets.sh"
printf 'jobs:\n  a:\n    steps:\n      - env: { K: "${{ secrets.DEPLOY_HOST_ID }}" }\n        run: aws configure set Aws_Secret_Access_Key "$K"\n' >"$d/.github/workflows/bad.yml"
expect 1 "workflow 金鑰：金鑰名稱大小寫混寫" env CHECK_ROOT="$d" "$here/check-workflow-secrets.sh"
printf 'jobs:\n  a:\n    steps:\n      - env: { ROLE: "${{ vars.arcade_next_push_role }}" }\n        run: true\n' >"$d/.github/workflows/bad.yml"
expect_out 1 "workflow 金鑰：小寫的 vars 名稱（運算式的屬性名不分大小寫）" "vars.arcade_next_push_role" env CHECK_ROOT="$d" "$here/check-workflow-secrets.sh"
printf 'jobs:\n  a:\n    steps:\n      - run: echo ${{ SECRETS.DEPLOY_PASSWORD }}\n' >"$d/.github/workflows/bad.yml"
expect_out 1 "workflow 金鑰：大寫的 SECRETS 取用不在允許清單的秘密" "DEPLOY_PASSWORD" env CHECK_ROOT="$d" "$here/check-workflow-secrets.sh"
printf 'jobs:\n  a:\n    env: { ALL: "${{ toJSON(Secrets) }}" }\n' >"$d/.github/workflows/bad.yml"
expect 1 "workflow 金鑰：toJSON(Secrets) 大小寫混寫" env CHECK_ROOT="$d" "$here/check-workflow-secrets.sh"

# 演練憑證（驗收 d-backoffice-real BR14）：遊戲的演練登入憑證，不是雲端金鑰；每款一個確切的名稱，不用樣式放行，
# 而且預備站的只准出現在 image.yml（跑演練的 drill-next 在那裡）：別的 workflow 或 action 拿得到，就多一個會碰到它的地方
rm -f "$d/.github/workflows/bad.yml"
printf 'jobs:\n  a:\n    steps:\n      - env: { DRILL_KEY_BACCARAT: "${{ secrets.ARCADE_NEXT_DRILL_KEY_BACCARAT }}" }\n        run: deploy/smoke/drill.sh\n' >"$d/.github/workflows/image.yml"
expect 0 "workflow 金鑰：百家樂的演練憑證在允許清單（image.yml）" env CHECK_ROOT="$d" "$here/check-workflow-secrets.sh"
printf 'jobs:\n  a:\n    steps:\n      - env:\n          DRILL_KEY_BACCARAT: "${{ secrets.ARCADE_NEXT_DRILL_KEY_BACCARAT }}"\n          DRILL_KEY_MEMORY_RUSH: "${{ secrets.ARCADE_NEXT_DRILL_KEY_MEMORY_RUSH }}"\n          DRILL_KEY_SLOTS: "${{ secrets.ARCADE_NEXT_DRILL_KEY_SLOTS }}"\n        run: deploy/smoke/drill.sh\n' >"$d/.github/workflows/image.yml"
expect 0 "workflow 金鑰：搶記憶體與老虎機的演練憑證在允許清單（image.yml）" env CHECK_ROOT="$d" "$here/check-workflow-secrets.sh"
printf 'jobs:\n  a:\n    steps:\n      - env: { K: "${{ secrets.ARCADE_NEXT_DRILL_KEY_BACCARAT }}" }\n        run: true\n' >"$d/.github/workflows/bad.yml"
expect_out 1 "workflow 金鑰：演練憑證寫在 image.yml 以外的 workflow" "只能在 .github/workflows/image.yml" env CHECK_ROOT="$d" "$here/check-workflow-secrets.sh"
mkdir -p "$d/.github/actions/x" && mv "$d/.github/workflows/bad.yml" "$d/.github/actions/x/action.yml"
expect_out 1 "workflow 金鑰：演練憑證寫在自訂 action" "只能在 .github/workflows/image.yml" env CHECK_ROOT="$d" "$here/check-workflow-secrets.sh"
rm -r "$d/.github/actions"
# 正式站的演練憑證（驗收 BR19）只准出現在 release.yml；兩個環境的不能混用
rm -f "$d/.github/workflows/bad.yml"
printf 'jobs:\n  a:\n    steps:\n      - env:\n          DRILL_KEY_BACCARAT: "${{ secrets.ARCADE_DRILL_KEY_BACCARAT }}"\n          DRILL_KEY_SLOTS: "${{ secrets.ARCADE_DRILL_KEY_SLOTS }}"\n          DRILL_KEY_MEMORY_RUSH: "${{ secrets.ARCADE_DRILL_KEY_MEMORY_RUSH }}"\n        run: deploy/smoke/drill.sh\n' >"$d/.github/workflows/release.yml"
expect 0 "workflow 金鑰：正式站的演練憑證在允許清單（release.yml）" env CHECK_ROOT="$d" "$here/check-workflow-secrets.sh"
printf 'jobs:\n  a:\n    steps:\n      - env: { K: "${{ secrets.ARCADE_NEXT_DRILL_KEY_BACCARAT }}" }\n        run: true\n' >"$d/.github/workflows/release.yml"
expect_out 1 "workflow 金鑰：預備站的演練憑證寫在 release.yml" "只能在 .github/workflows/image.yml" env CHECK_ROOT="$d" "$here/check-workflow-secrets.sh"
rm -f "$d/.github/workflows/release.yml"
printf 'jobs:\n  a:\n    steps:\n      - env: { K: "${{ secrets.ARCADE_DRILL_KEY_BACCARAT }}" }\n        run: true\n' >"$d/.github/workflows/image.yml"
expect_out 1 "workflow 金鑰：正式站的演練憑證寫在 image.yml" "只能在 .github/workflows/release.yml" env CHECK_ROOT="$d" "$here/check-workflow-secrets.sh"
rm -f "$d/.github/workflows/image.yml"
printf 'jobs:\n  a:\n    steps:\n      - env: { DRILL_KEY_ROULETTE: "${{ secrets.ARCADE_NEXT_DRILL_KEY_ROULETTE }}" }\n        run: deploy/smoke/drill.sh\n' >"$d/.github/workflows/bad.yml"
expect_out 1 "workflow 金鑰：沒列的一款的演練憑證" "ARCADE_NEXT_DRILL_KEY_ROULETTE" env CHECK_ROOT="$d" "$here/check-workflow-secrets.sh"
printf 'jobs:\n  a:\n    steps:\n      - env: { DRILL_KEY_BACCARAT: "${{ vars.ARCADE_NEXT_DRILL_KEY_BACCARAT }}" }\n        run: true\n' >"$d/.github/workflows/bad.yml"
expect_out 1 "workflow 金鑰：演練憑證從 vars 讀" "vars.ARCADE_NEXT_DRILL_KEY_BACCARAT" env CHECK_ROOT="$d" "$here/check-workflow-secrets.sh"

finish check-workflow-secrets
