#!/usr/bin/env bash
# scripts/lib/date.sh 的 valid_ymd：真的檢查日期，不只比對樣式（2026-13-45 這種要擋下）。
source "$(dirname "$0")/lib/script-test.sh" || exit 1
source "$here/lib/date.sh" || exit 1
for ok in 2026-12-08 2026-01-31 2024-02-29 2000-02-29 2026-04-30 2026-12-31; do
  expect 0 "合法日期 $ok" valid_ymd "$ok"
done
for bad in 2026-13-45 2026-00-10 2026-12-00 2026-02-29 1900-02-29 2026-04-31 2026-06-31 2026-9-1 20261208 2026-12-08x "" abcd-ef-gh; do
  expect 1 "非法日期「$bad」" valid_ymd "$bad"
done
finish date.test
