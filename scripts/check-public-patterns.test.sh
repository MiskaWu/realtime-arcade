#!/usr/bin/env bash
# check-public-patterns.sh 的回歸測試：識別資訊樣式掃描（憲法第 15 條）
# 由 make test-scripts（scripts/run-script-tests.sh）在誘餌 repo 裡執行；每支至少一組「一定過」與一組「一定不過」的資料，
# 證明檢查真的會擋（lessons L-014）。資料在暫存目錄現做，不放進 repo。用法：check-public-patterns.test.sh
source "$(dirname "$0")/lib/script-test.sh" || exit 1

d=$(newrepo pub) || exit 1
printf 'Co-Authored-By: Claude <noreply@anthropic.com>\nssh: git@github.com:o/r.git\nhttps://arcade.miskawu.com\n' >"$d/ok.md"; commit_all "$d"
expect 0 "樣式掃描：允許的信箱與公開網域" env CHECK_ROOT="$d" "$here/check-public-patterns.sh"
printf 'role: arn:aws:iam::123456789012:role/deploy\n' >"$d/bad.md"; commit_all "$d"
expect 1 "樣式掃描：雲端帳號識別碼" env CHECK_ROOT="$d" "$here/check-public-patterns.sh"
printf 'contact: someone@company.example.tw\n' >"$d/bad.md"; commit_all "$d"
expect 1 "樣式掃描：信箱" env CHECK_ROOT="$d" "$here/check-public-patterns.sh"
printf 'db: pg01.corp\n' >"$d/bad.md"; commit_all "$d"
expect 1 "樣式掃描：私有網域" env CHECK_ROOT="$d" "$here/check-public-patterns.sh"
printf 'url: https://db.prod.internal:5432\n' >"$d/bad.md"; commit_all "$d"
expect 1 "樣式掃描：網址裡的 .internal" env CHECK_ROOT="$d" "$here/check-public-patterns.sh"
printf 'from google.protobuf.internal import x\ns.internal(w, r)\n' >"$d/bad.md"; commit_all "$d"
expect 0 "樣式掃描：程式識別字裡的 .internal 不算" env CHECK_ROOT="$d" "$here/check-public-patterns.sh"
printf 'arn:aws:iam::123456789012:role/x\n' >"$d/bad.md" && printf 'bad.md\t測試資料\n' >"$d/allow.txt" && mkdir -p "$d/scripts" && mv "$d/allow.txt" "$d/scripts/public-patterns-allow.txt"; commit_all "$d"
expect 0 "樣式掃描：登記在略過清單的測試資料" env CHECK_ROOT="$d" "$here/check-public-patterns.sh"

finish check-public-patterns
