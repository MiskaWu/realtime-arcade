#!/usr/bin/env bash
# check-no-payment.sh 的回歸測試：不得引入金流、儲值或廣告變現的 SDK（憲法第 12 條）。
# 預設掃的依賴檔要涵蓋每一個 Go 模組，包括 tools/ 底下的工具模組：清單寫死時 tools/k8s 等四個模組都漏掉過（#94 資安審查）。
# 由 make test-scripts（scripts/run-script-tests.sh）在誘餌 repo 裡執行；一組一定過、幾組一定不過（lessons L-014）。
# 資料在暫存目錄現做，不放進 repo。用法：check-no-payment.test.sh
source "$(dirname "$0")/lib/script-test.sh" || exit 1

d=$work/pay && mkdir -p "$d/tools/k8s"
printf 'module example.com/demo\n' >"$d/go.mod"
printf 'module tools\n' >"$d/tools/go.mod"
printf 'module k8s\n\nrequire helm.sh/helm/v4 v4.3.3\n' >"$d/tools/k8s/go.mod"
expect_out 0 "no-payment：沒有金流套件" "依賴檔都沒有" env CHECK_ROOT="$d" "$here/check-no-payment.sh"
printf 'github.com/stripe/stripe-go/v82 v82.0.0 h1:x\n' >"$d/tools/k8s/go.sum"
expect_out 1 "no-payment：工具模組的鎖檔出現金流套件" "tools/k8s/go.sum" env CHECK_ROOT="$d" "$here/check-no-payment.sh"
rm "$d/tools/k8s/go.sum"
printf 'require github.com/stripe/stripe-go/v82 v82.0.0 // indirect\n' >>"$d/tools/k8s/go.mod"
expect_out 1 "no-payment：工具模組的宣告出現金流套件" "tools/k8s/go.mod" env CHECK_ROOT="$d" "$here/check-no-payment.sh"
printf 'module tools\n\nrequire github.com/stripe/stripe-go/v82 v82.0.0 // indirect\n' >"$d/tools/go.mod"
printf 'module k8s\n' >"$d/tools/k8s/go.mod"
expect_out 1 "no-payment：tools/go.mod 出現金流套件" "tools/go.mod" env CHECK_ROOT="$d" "$here/check-no-payment.sh"

# 讀不到檔不能算乾淨：grep 讀檔失敗和「沒找到」原本都被吞掉，指定一個不存在的檔也回報「都沒有」（#111 資安審查）。
printf 'module tools\n' >"$d/tools/go.mod"
expect_out 1 "no-payment：指定的檔讀不到就失敗" "讀不到" env CHECK_ROOT="$d" "$here/check-no-payment.sh" go.mod no-such.mod
e=$work/pay-empty && mkdir -p "$e"
expect_out 1 "no-payment：根目錄一個依賴檔都沒有就失敗" "找不到任何依賴檔" env CHECK_ROOT="$e" "$here/check-no-payment.sh"

finish check-no-payment
