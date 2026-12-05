#!/usr/bin/env bash
# 正式建置不得含測試鉤子（netcode §12）：dist 內 __MR_TEST__ 必須 0 筆。
set -uo pipefail
dist=${1:?用法：check-dist.sh <dist 目錄>}
[[ -d "$dist" ]] || { echo "找不到 $dist" >&2; exit 1; }
n=$(grep -rl "__MR_TEST__" "$dist" | wc -l)
if ((n > 0)); then echo "正式建置含測試鉤子：$n 個檔案"; grep -rl "__MR_TEST__" "$dist"; exit 1; fi
echo "正式建置無測試鉤子（$(find "$dist" -type f | wc -l) 個檔案）"
