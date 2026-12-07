#!/usr/bin/env bash
# review-gate.sh 的回歸測試：「必須修」為 0 才讓 review-passed 成功
# 由 make test-scripts（scripts/run-script-tests.sh）在誘餌 repo 裡執行；每支至少一組「一定過」與一組「一定不過」的資料，
# 證明檢查真的會擋（lessons L-014）。資料在暫存目錄現做，不放進 repo。用法：review-gate.test.sh
source "$(dirname "$0")/lib/script-test.sh" || exit 1

g=$work/gate && mkdir -p "$g/code-reviewer" "$g/architecture-reviewer"
echo '{"verdict":"通過","must_fix":0,"body":"## 審查結論：通過"}' >"$g/code-reviewer/result.json"
echo '{"verdict":"通過","must_fix":0,"body":"## 架構審查結論：通過"}' >"$g/architecture-reviewer/result.json"
expect 0 "審查閘門：全部通過" "$here/review-gate.sh" "$g" "code-reviewer architecture-reviewer"
expect 1 "審查閘門：少一份結論" "$here/review-gate.sh" "$g" "code-reviewer architecture-reviewer security-reviewer"
echo '{"verdict":"不通過","must_fix":2,"body":"## 審查結論：不通過"}' >"$g/architecture-reviewer/result.json"
expect 1 "審查閘門：有必須修" "$here/review-gate.sh" "$g" "code-reviewer architecture-reviewer"
echo '{"verdict":"通過","must_fix":1,"body":"x"}' >"$g/architecture-reviewer/result.json"
expect 1 "審查閘門：結論說通過但必須修不是 0" "$here/review-gate.sh" "$g" "code-reviewer architecture-reviewer"
echo 'not json' >"$g/architecture-reviewer/result.json"
expect 1 "審查閘門：結論不是 JSON" "$here/review-gate.sh" "$g" "code-reviewer architecture-reviewer"

finish review-gate
