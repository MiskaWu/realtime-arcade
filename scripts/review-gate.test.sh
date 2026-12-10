#!/usr/bin/env bash
# review-gate.sh 的回歸測試：「必須修」為 0 才讓 review-passed 成功；每條必須修都要標三類之一（D-2026-12-11-Z-01）
# 由 make test-scripts（scripts/run-script-tests.sh）在誘餌 repo 裡執行；每支至少一組「一定過」與一組「一定不過」的資料，
# 證明檢查真的會擋（lessons L-014）。資料在暫存目錄現做，不放進 repo。用法：review-gate.test.sh
source "$(dirname "$0")/lib/script-test.sh" || exit 1

g=$work/gate && mkdir -p "$g/reviewer-security"
r=$g/reviewer-security/result.json
echo '{"verdict":"通過","must_fix":0,"must_fix_kinds":[],"body":"## 審查結論：通過"}' >"$r"
expect 0 "審查閘門：通過、必須修 0" "$here/review-gate.sh" "$g" reviewer-security
expect_out 0 "審查閘門：摘要表有類別欄" "| 類別 |" "$here/review-gate.sh" "$g" reviewer-security
expect 1 "審查閘門：少一份結論" "$here/review-gate.sh" "$g" "reviewer-security reviewer"
# 名單只有空白時迴圈一圈都不跑，不能因此印「通過」
expect_out 1 "審查閘門：審查者名單是空白" "名單是空的" "$here/review-gate.sh" "$g" " "
echo '{"verdict":"不通過","must_fix":2,"must_fix_kinds":["資安","積分或機率"],"body":"## 審查結論：不通過"}' >"$r"
expect_out 1 "審查閘門：有必須修就擋，摘要列出類別" "資安、積分或機率" "$here/review-gate.sh" "$g" reviewer-security
echo '{"verdict":"不通過","must_fix":1,"must_fix_kinds":["不能玩"],"body":"x"}' >"$r"
expect 1 "審查閘門：不能玩也擋" "$here/review-gate.sh" "$g" reviewer-security
echo '{"verdict":"通過","must_fix":1,"must_fix_kinds":["資安"],"body":"x"}' >"$r"
expect 1 "審查閘門：結論說通過但必須修不是 0" "$here/review-gate.sh" "$g" reviewer-security
# 三類以外的必須修不收：格式錯，視為不通過（審查者要改列建議）
echo '{"verdict":"不通過","must_fix":1,"must_fix_kinds":["文件前後矛盾"],"body":"x"}' >"$r"
expect_out 1 "審查閘門：必須修的類別不是三類之一" "格式不對" "$here/review-gate.sh" "$g" reviewer-security
echo '{"verdict":"不通過","must_fix":2,"must_fix_kinds":["資安"],"body":"x"}' >"$r"
expect_out 1 "審查閘門：類別的條數和必須修對不上" "格式不對" "$here/review-gate.sh" "$g" reviewer-security
echo '{"verdict":"通過","must_fix":0,"body":"x"}' >"$r"
expect_out 1 "審查閘門：沒有類別欄" "格式不對" "$here/review-gate.sh" "$g" reviewer-security
echo 'not json' >"$r"
expect 1 "審查閘門：結論不是 JSON" "$here/review-gate.sh" "$g" reviewer-security

finish review-gate
