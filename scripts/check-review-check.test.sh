#!/usr/bin/env bash
# check-review-check.sh 的回歸測試：review-passed 只能由審查 workflow 產生（憲法第 10 條）
# 由 make test-scripts（scripts/run-script-tests.sh）在誘餌 repo 裡執行；每支至少一組「一定過」與一組「一定不過」的資料，
# 證明檢查真的會擋（lessons L-014）。資料在暫存目錄現做，不放進 repo。用法：check-review-check.test.sh
source "$(dirname "$0")/lib/script-test.sh" || exit 1

d=$work/rc && mkdir -p "$d/.github/workflows"
printf 'on:\n  pull_request_target:\n    branches: [main]\njobs:\n  review-passed:\n    runs-on: x\n' >"$d/.github/workflows/review.yml"
printf 'on: [pull_request]\njobs:\n  l0:\n    name: l0-static\n    permissions: { contents: read }\n    steps:\n      - name: ${{ matrix.x }}\n        run: echo review 通過與否不在這裡決定 # review-passed 只在註解\n' >"$d/.github/workflows/ci.yml"
expect 0 "審查檢查：只有 review.yml 產生 review-passed" "$here/check-review-check.sh" "$d"
# 解析器的替身（lessons L-024）：乾淨機器第一次跑 go tool 會在 stderr 印下載訊息，不能混進要解析的 JSON；
# stdout 不是 JSON、解析器失敗都不能放行。
noisy=$work/yq-noisy && printf '#!/usr/bin/env bash\necho "go: downloading github.com/mikefarah/yq/v4 v4.54.3" >&2\nexec go -C %q tool yq "$@"\n' "$here/../tools/yq" >"$noisy" && chmod +x "$noisy" || exit 1
notjson=$work/yq-notjson && printf '#!/usr/bin/env bash\necho "這不是 JSON"\n' >"$notjson" && chmod +x "$notjson" || exit 1
broken=$work/yq-broken && printf '#!/usr/bin/env bash\necho "解析器壞了" >&2\nexit 3\n' >"$broken" && chmod +x "$broken" || exit 1
expect 0 "審查檢查：解析器在 stderr 印下載訊息，stdout 是正確的 JSON" env YQ="$noisy" "$here/check-review-check.sh" "$d"
expect_out 1 "審查檢查：解析器的輸出不是 JSON" "輸出不是 JSON" env YQ="$notjson" "$here/check-review-check.sh" "$d"
expect_out 1 "審查檢查：解析器失敗" "yq 結束碼 3：解析器壞了" env YQ="$broken" "$here/check-review-check.sh" "$d"
printf 'on: [pull_request]\njobs:\n  review-passed:\n    runs-on: x\n' >"$d/.github/workflows/fake.yml"
expect_out 1 "審查檢查：別的 workflow 用 review-passed 當 job" "fake.yml 出現 review-passed（只有 review.yml" "$here/check-review-check.sh" "$d"
printf 'on: [pull_request]\njobs:\n  a:\n    permissions: { checks: write }\n' >"$d/.github/workflows/fake.yml"
expect_out 1 "審查檢查：別的 workflow 要 checks: write" "fake.yml 要求可建立檢查結果的權限" "$here/check-review-check.sh" "$d"
printf 'on: [pull_request]\njobs:\n  a:\n    name: ${{ format(\x27review-{0}\x27, \x27passed\x27) }}\n' >"$d/.github/workflows/fake.yml"
expect_out 1 "審查檢查：job 名稱用運算式拼字" "fake.yml 的 job 名稱用了運算式" "$here/check-review-check.sh" "$d"
# 字面比對繞得過、解析後才看得到的寫法（審查 M3，lessons L-022）
printf 'on: [pull_request]\njobs:\n  "review-p\\x61ssed":\n    runs-on: x\n' >"$d/.github/workflows/fake.yml"
expect_out 1 "審查檢查：job id 用跳脫字元拼出 review-passed" "fake.yml 出現 review-passed（只有 review.yml" "$here/check-review-check.sh" "$d"
printf 'on: [pull_request]\njobs:\n  a:\n    name: "review-p\\x61ssed"\n' >"$d/.github/workflows/fake.yml"
expect_out 1 "審查檢查：job 名稱用跳脫字元拼出 review-passed" "fake.yml 出現 review-passed（只有 review.yml" "$here/check-review-check.sh" "$d"
printf 'on: [pull_request]\njobs:\n a:\n  name: ${{ format(\x27review-{0}\x27, \x27passed\x27) }}\n' >"$d/.github/workflows/fake.yml"
expect_out 1 "審查檢查：兩格縮排的 job 名稱用運算式拼字" "fake.yml 的 job 名稱用了運算式" "$here/check-review-check.sh" "$d"
printf 'on: [pull_request]\njobs:\n  a:\n    permissions: { "ch\\x65cks": write }\n' >"$d/.github/workflows/fake.yml"
expect_out 1 "審查檢查：權限名稱用跳脫字元" "fake.yml 要求可建立檢查結果的權限" "$here/check-review-check.sh" "$d"
printf 'on: [pull_request\njobs: {}\n' >"$d/.github/workflows/fake.yml"
expect_out 1 "審查檢查：解析不了的 workflow 不放行" "yq 結束碼" "$here/check-review-check.sh" "$d"
rm "$d/.github/workflows/fake.yml"
# 副檔名大小寫不同也要掃：glob 預設區分大小寫，`.YML` 會整個漏掉
printf 'on: [pull_request]\njobs:\n  review-passed:\n    runs-on: x\n' >"$d/.github/workflows/upper.YML"
expect_out 1 "審查檢查：副檔名是大寫的 workflow 也要掃" "upper.YML 出現 review-passed（只有 review.yml" "$here/check-review-check.sh" "$d"
rm "$d/.github/workflows/upper.YML"
printf 'on:\n  pull_request_target:\n  pull_request:\njobs:\n  review-passed:\n    runs-on: x\n' >"$d/.github/workflows/review.yml"
expect_out 1 "審查檢查：review.yml 加上 pull_request 觸發" "觸發條件只能是 pull_request_target（目前：pull_request pull_request_target" "$here/check-review-check.sh" "$d"
printf 'on: [pull_request_target, pull_request]\njobs:\n  review-passed:\n    runs-on: x\n' >"$d/.github/workflows/review.yml"
expect_out 1 "審查檢查：review.yml 用行內寫法加觸發" "觸發條件只能是 pull_request_target（目前：pull_request pull_request_target" "$here/check-review-check.sh" "$d"
printf 'on: { pull_request_target: {}, pull_request: {} }\njobs:\n  review-passed:\n    runs-on: x\n' >"$d/.github/workflows/review.yml"
expect_out 1 "審查檢查：review.yml 用行內物件加觸發" "觸發條件只能是 pull_request_target（目前：pull_request pull_request_target" "$here/check-review-check.sh" "$d"
printf 'on:\n  pull_request_target:\n  "pull_requ\\x65st":\njobs:\n  review-passed:\n    runs-on: x\n' >"$d/.github/workflows/review.yml"
expect_out 1 "審查檢查：review.yml 用跳脫字元加觸發" "觸發條件只能是 pull_request_target（目前：pull_request pull_request_target" "$here/check-review-check.sh" "$d"

finish check-review-check
