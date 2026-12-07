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

finish check-workflow-secrets
