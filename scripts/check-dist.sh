#!/usr/bin/env bash
# 正式建置不得含只給測試建置的東西：下表每個字樣在 dist 裡都必須 0 筆。新增一種測試掛勾 = 在表上加一列（scripts/check-dist.test.sh 一併加案例）。
set -uo pipefail
dist=${1:?用法：check-dist.sh <dist 目錄>}
[[ -d "$dist" ]] || { echo "找不到 $dist" >&2; exit 1; }

# 字樣|是什麼、出處
markers=(
  "__MR_TEST__|搶記憶體的測試鉤子（games/memory-rush/docs/spec/netcode.md §12）"
  "test_seed|老虎機讀網址固定玩家種子的參數（L4；games/slots/web/src/app/testSeed.ts，只在 VITE_TEST_HOOK=1 打包）"
  "__BACCARAT_TEST__|百家樂的測試鉤子（L4；games/baccarat/web/src/app/test-hook.ts，只在 VITE_TEST_HOOK=1 打包）"
)
bad=0
for m in "${markers[@]}"; do
  IFS='|' read -r word what <<<"$m"
  mapfile -t hits < <(grep -rlF -- "$word" "$dist")
  if ((${#hits[@]} > 0)); then
    echo "正式建置含 $word（$what）：${#hits[@]} 個檔案"
    printf '  %s\n' "${hits[@]}"
    bad=1
  fi
done
((bad)) && exit 1
echo "正式建置無測試掛勾（查了 ${#markers[@]} 種字樣，$(find "$dist" -type f | wc -l | tr -d ' ') 個檔案）"
