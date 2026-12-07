#!/usr/bin/env bash
# check-review-check.sh 的回歸測試：review-passed 只能由審查 workflow 產生（憲法第 10 條）
# 由 make test-scripts（scripts/run-script-tests.sh）在誘餌 repo 裡執行；每支至少一組「一定過」與一組「一定不過」的資料，
# 證明檢查真的會擋（lessons L-014）。資料在暫存目錄現做，不放進 repo。用法：check-review-check.test.sh
source "$(dirname "$0")/lib/script-test.sh" || exit 1

d=$work/rc && mkdir -p "$d/.github/workflows"
printf 'on:\n  pull_request_target:\n    branches: [main]\njobs:\n  review-passed:\n    runs-on: x\n' >"$d/.github/workflows/review.yml"
printf 'on: [pull_request]\njobs:\n  l0:\n    name: l0-static\n    permissions: { contents: read }\n    steps:\n      - name: ${{ matrix.x }}\n        run: echo review 通過與否不在這裡決定 # review-passed 只在註解\n' >"$d/.github/workflows/ci.yml"
expect 0 "審查檢查：只有 review.yml 產生 review-passed" "$here/check-review-check.sh" "$d"
printf 'on: [pull_request]\njobs:\n  review-passed:\n    runs-on: x\n' >"$d/.github/workflows/fake.yml"
expect 1 "審查檢查：別的 workflow 用 review-passed 當 job" "$here/check-review-check.sh" "$d"
printf 'on: [pull_request]\njobs:\n  a:\n    permissions: { checks: write }\n' >"$d/.github/workflows/fake.yml"
expect 1 "審查檢查：別的 workflow 要 checks: write" "$here/check-review-check.sh" "$d"
printf 'on: [pull_request]\njobs:\n  a:\n    name: ${{ format(\x27review-{0}\x27, \x27passed\x27) }}\n' >"$d/.github/workflows/fake.yml"
expect 1 "審查檢查：job 名稱用運算式拼字" "$here/check-review-check.sh" "$d"
# 字面比對繞得過、解析後才看得到的寫法（審查 M3，lessons L-022）
printf 'on: [pull_request]\njobs:\n  "review-p\\x61ssed":\n    runs-on: x\n' >"$d/.github/workflows/fake.yml"
expect 1 "審查檢查：job id 用跳脫字元拼出 review-passed" "$here/check-review-check.sh" "$d"
printf 'on: [pull_request]\njobs:\n  a:\n    name: "review-p\\x61ssed"\n' >"$d/.github/workflows/fake.yml"
expect 1 "審查檢查：job 名稱用跳脫字元拼出 review-passed" "$here/check-review-check.sh" "$d"
printf 'on: [pull_request]\njobs:\n a:\n  name: ${{ format(\x27review-{0}\x27, \x27passed\x27) }}\n' >"$d/.github/workflows/fake.yml"
expect 1 "審查檢查：兩格縮排的 job 名稱用運算式拼字" "$here/check-review-check.sh" "$d"
printf 'on: [pull_request]\njobs:\n  a:\n    permissions: { "ch\\x65cks": write }\n' >"$d/.github/workflows/fake.yml"
expect 1 "審查檢查：權限名稱用跳脫字元" "$here/check-review-check.sh" "$d"
printf 'on: [pull_request\njobs: {}\n' >"$d/.github/workflows/fake.yml"
expect 1 "審查檢查：解析不了的 workflow 不放行" "$here/check-review-check.sh" "$d"
rm "$d/.github/workflows/fake.yml"
printf 'on:\n  pull_request_target:\n  pull_request:\njobs:\n  review-passed:\n    runs-on: x\n' >"$d/.github/workflows/review.yml"
expect 1 "審查檢查：review.yml 加上 pull_request 觸發" "$here/check-review-check.sh" "$d"
printf 'on: [pull_request_target, pull_request]\njobs:\n  review-passed:\n    runs-on: x\n' >"$d/.github/workflows/review.yml"
expect 1 "審查檢查：review.yml 用行內寫法加觸發" "$here/check-review-check.sh" "$d"
printf 'on: { pull_request_target: {}, pull_request: {} }\njobs:\n  review-passed:\n    runs-on: x\n' >"$d/.github/workflows/review.yml"
expect 1 "審查檢查：review.yml 用行內物件加觸發" "$here/check-review-check.sh" "$d"
printf 'on:\n  pull_request_target:\n  "pull_requ\\x65st":\njobs:\n  review-passed:\n    runs-on: x\n' >"$d/.github/workflows/review.yml"
expect 1 "審查檢查：review.yml 用跳脫字元加觸發" "$here/check-review-check.sh" "$d"

finish check-review-check
