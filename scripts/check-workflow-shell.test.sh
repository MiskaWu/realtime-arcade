#!/usr/bin/env bash
# check-workflow-shell.sh 的回歸測試：每個 workflow 的 run 步驟都要用帶 pipefail 的 bash（lessons L-023）
# 由 make test-scripts（scripts/run-script-tests.sh）在誘餌 repo 裡執行；每支至少一組「一定過」與一組「一定不過」的資料，
# 證明檢查真的會擋（lessons L-014）。資料在暫存目錄現做，不放進 repo。用法：check-workflow-shell.test.sh
source "$(dirname "$0")/lib/script-test.sh" || exit 1

d=$work/ws && mkdir -p "$d/.github/workflows"
w=$d/.github/workflows/ci.yml
printf 'on: [pull_request]\ndefaults:\n  run:\n    shell: bash\njobs:\n  a:\n    runs-on: x\n    steps:\n      - run: false | tee out\n      - shell: bash\n        run: true\n  b:\n    uses: ./.github/workflows/other.yml\n' >"$w"
expect 0 "workflow shell：頂層預設 bash，步驟沒覆寫或寫 bash" "$here/check-workflow-shell.sh" "$d"
# 解析器的替身（lessons L-024）：乾淨機器第一次跑 go tool 會在 stderr 印下載訊息，不能混進要解析的 JSON；
# stdout 不是 JSON、解析器失敗都不能放行。
noisy=$work/yq-noisy && printf '#!/usr/bin/env bash\necho "go: downloading github.com/mikefarah/yq/v4 v4.54.3" >&2\nexec go -C %q tool yq "$@"\n' "$here/../tools/yq" >"$noisy" && chmod +x "$noisy" || exit 1
notjson=$work/yq-notjson && printf '#!/usr/bin/env bash\necho "這不是 JSON"\n' >"$notjson" && chmod +x "$notjson" || exit 1
broken=$work/yq-broken && printf '#!/usr/bin/env bash\necho "解析器壞了" >&2\nexit 3\n' >"$broken" && chmod +x "$broken" || exit 1
expect 0 "workflow shell：解析器在 stderr 印下載訊息，stdout 是正確的 JSON" env YQ="$noisy" "$here/check-workflow-shell.sh" "$d"
expect_out 1 "workflow shell：解析器的輸出不是 JSON" "輸出不是 JSON" env YQ="$notjson" "$here/check-workflow-shell.sh" "$d"
expect_out 1 "workflow shell：解析器失敗" "yq 結束碼 3：解析器壞了" env YQ="$broken" "$here/check-workflow-shell.sh" "$d"
printf 'on: [pull_request]\njobs:\n  a:\n    runs-on: x\n    steps:\n      - run: false | tee out\n' >"$w"
expect_out 1 "workflow shell：沒寫頂層預設（GitHub 會用不帶 pipefail 的 bash -e）" "頂層要寫 defaults: run: shell: bash（目前：沒寫）" "$here/check-workflow-shell.sh" "$d"
printf 'on: [pull_request]\ndefaults:\n  run:\n    shell: sh\njobs:\n  a:\n    runs-on: x\n    steps:\n      - run: true\n' >"$w"
expect_out 1 "workflow shell：頂層預設不是 bash" "頂層要寫 defaults: run: shell: bash（目前：sh）" "$here/check-workflow-shell.sh" "$d"
printf 'on: [pull_request]\ndefaults:\n  run:\n    shell: bash\njobs:\n  a:\n    runs-on: x\n    defaults:\n      run:\n        shell: sh\n    steps:\n      - run: true\n' >"$w"
expect_out 1 "workflow shell：job 的 defaults 覆寫成 sh" "job a 的 defaults 把 shell 改成 sh" "$here/check-workflow-shell.sh" "$d"
printf 'on: [pull_request]\ndefaults:\n  run:\n    shell: bash\njobs:\n  a:\n    runs-on: x\n    steps:\n      - shell: bash -e {0}\n        run: false | tee out\n' >"$w"
expect_out 1 "workflow shell：步驟自己指定不帶 pipefail 的 shell" "job a 第 1 步（run）的 shell 是 bash -e {0}" "$here/check-workflow-shell.sh" "$d"
printf 'on: [pull_request\n' >"$w"
expect_out 1 "workflow shell：解析不了的 workflow 不放行" "yq 結束碼" "$here/check-workflow-shell.sh" "$d"

# 副檔名大小寫不同也要掃：glob 預設區分大小寫，`.YML` 會整個漏掉
printf 'on: [pull_request]\ndefaults:\n  run:\n    shell: bash\njobs:\n  a:\n    runs-on: x\n' >"$w"
printf 'on: [pull_request]\njobs:\n  a:\n    runs-on: x\n    steps:\n      - run: false | tee out\n' >"$d/.github/workflows/extra.YML"
expect_out 1 "workflow shell：副檔名是大寫的 workflow 也要掃" "extra.YML 有步驟不是用帶 pipefail 的 bash 跑" "$here/check-workflow-shell.sh" "$d"

finish check-workflow-shell
