#!/usr/bin/env bash
# scripts/check-dist.sh 的回歸測試：正式建置裡出現任何一個只給測試建置的字樣都要失敗，並說出是哪一個；乾淨的建置通過。
# 用法：scripts/check-dist.test.sh（只在暫存目錄裡動檔案）。
set -uo pipefail
here=$(cd "$(dirname "$0")" && pwd)
tmp=$(mktemp -d) || exit 1
trap 'rm -r "$tmp"' EXIT
fail=0

# 名稱|放進 dist 的內容|輸出要提到的字樣（空的代表要通過）
cases=(
  "乾淨的建置|const a = 1;|"
  "搶記憶體的測試鉤子（netcode §12）|window.__MR_TEST__ = {};|__MR_TEST__"
  "老虎機的固定玩家種子（L4，src/app/testSeed.ts）|new URLSearchParams(location.search).get('test_seed');|test_seed"
  "百家樂的測試鉤子（L4，src/app/test-hook.ts）|Object.defineProperty(window, '__BACCARAT_TEST__', {});|__BACCARAT_TEST__"
)
for c in "${cases[@]}"; do
  IFS='|' read -r name body want <<<"$c"
  dist="$tmp/dist"
  rm -rf "$dist"; mkdir -p "$dist/assets"
  printf '%s\n' "$body" >"$dist/assets/index.js"
  printf '<!doctype html>\n' >"$dist/index.html"
  if "$here/check-dist.sh" "$dist" >"$tmp/out" 2>&1; then
    if [[ -z $want ]]; then echo "通過：$name 通過檢查"; else echo "失敗：$name 沒被擋下"; fail=1; fi
  elif [[ -z $want ]]; then
    echo "失敗：$name 不該被擋下："; sed 's/^/  /' "$tmp/out"; fail=1
  elif grep -qF -- "$want" "$tmp/out" && grep -qF -- "assets/index.js" "$tmp/out"; then
    echo "通過：擋下 $name"
  else
    echo "失敗：$name 被擋下了，但訊息沒提到「$want」和檔名："; sed 's/^/  /' "$tmp/out"; fail=1
  fi
done

# 沒給目錄、目錄不存在都要失敗
"$here/check-dist.sh" >/dev/null 2>&1 && { echo "失敗：沒給目錄卻通過"; fail=1; }
"$here/check-dist.sh" "$tmp/none" >/dev/null 2>&1 && { echo "失敗：目錄不存在卻通過"; fail=1; }

((fail)) && { echo "check-dist 測試：有失敗"; exit 1; }
echo "check-dist 測試：${#cases[@]} 個情況與兩個參數錯誤都通過"
