#!/usr/bin/env bash
# shellcheck.sh 的回歸測試：actionlint 用釘版 shellcheck，不因 PATH 上沒有就安靜略過（lessons L-021）
# 由 make test-scripts（scripts/run-script-tests.sh）在誘餌 repo 裡執行；每支至少一組「一定過」與一組「一定不過」的資料，
# 證明檢查真的會擋（lessons L-014）。資料在暫存目錄現做，不放進 repo。用法：shellcheck.test.sh
source "$(dirname "$0")/lib/script-test.sh" || exit 1

# 用 Makefile 同一個寫法（-shellcheck=scripts/shellcheck.sh），不靠 PATH；
# 「會擋」那案比對輸出裡的規則編號，不只看結束碼，免得因為別的原因失敗也算過。
d=$work/actionlint && mkdir -p "$d"
printf 'on: push\njobs:\n  a:\n    runs-on: ubuntu-24.04\n    steps:\n      - run: echo ok >f.txt\n' >"$d/ok.yml"
printf 'on: push\njobs:\n  a:\n    runs-on: ubuntu-24.04\n    steps:\n      - run: sed -n p f.txt >>f.txt\n' >"$d/bad.yml"
al() { (cd "$here/.." && go tool -modfile=tools/actionlint/go.mod actionlint -shellcheck=scripts/shellcheck.sh "$@"); }
expect 0 "actionlint：乾淨的 workflow 通過" al "$d/ok.yml"
expect 0 "actionlint：shellcheck 抓到同一指令讀寫同一檔（SC2094）" bash -c "$(declare -f al); here='$here'; al '$d/bad.yml' 2>&1 | grep -q SC2094"

finish shellcheck
