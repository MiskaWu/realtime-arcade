#!/usr/bin/env bash
# zones-check.mjs 與 contrast-check.mjs 的自我測試：確認兩支檢查不會假綠。
# 用法：bash games/memory-rush/docs/design/selftest.sh
# 每一個情況都在暫存目錄的複本上跑，不動 repo 裡的檔案；最後一行是「全部通過」才算過。
set -uo pipefail

HERE=$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd) || exit 9
T=$(mktemp -d) || exit 9
trap 'rm -rf -- "$T"' EXIT
mkdir -p "$T/sp ace" || exit 9
cp "$HERE/zones-check.mjs" "$HERE/contrast-check.mjs" "$HERE/theme-proposal.md" "$T/sp ace/" || exit 9
ln -s "$T/sp ace" "$T/link" || exit 9
# 預載模組：只在檢查腳本自己呼叫 fs.realpathSync 時丟例外（模擬判斷不了路徑的環境）；
# Node 載入模組時的呼叫照常，否則腳本根本跑不起來，測不到要測的那一段。
cat > "$T/throw-realpath.mjs" <<'EOF'
import fs from 'node:fs';
import { syncBuiltinESMExports } from 'node:module';
const orig = fs.realpathSync;
fs.realpathSync = function (...args) {
  if (/-check\.mjs/.test(new Error().stack)) throw new Error('模擬 realpath 失敗');
  return orig.apply(this, args);
};
fs.realpathSync.native = orig.native;
syncBuiltinESMExports();
EOF

fail=0
n=0
# expect <名稱> <預期結束碼> <輸出要包含的字（可空）> -- <指令…>
expect() {
  local name=$1 want=$2 needle=$3; shift 4
  local out rc
  n=$((n + 1))
  out=$("$@" 2>&1); rc=$?
  if [[ $rc -eq $want && ( -z $needle || $out == *"$needle"* ) ]]; then
    echo "通過  $name（結束碼 $rc）"
  else
    echo "失敗  $name：預期結束碼 $want${needle:+、輸出含「$needle」}，實際 $rc"
    printf '%s\n' "$out" | tail -5 | sed 's/^/      /'
    fail=1
  fi
}

Z="$T/sp ace/zones-check.mjs"
C="$T/sp ace/contrast-check.mjs"

expect '分區檢查：含空白的路徑' 0 '已檢查 56 組' -- node "$Z"
expect '分區檢查：經符號連結的路徑' 0 '已檢查 56 組' -- node "$T/link/zones-check.mjs"
for c in outer-plates short-panel tight-gap; do
  expect "分區檢查：只跑對照組 $c" 1 '有問題' -- node "$Z" "--control=$c"
done

sed 's/const x = control === .outer-plates. ? outward : inward;/const x = inward;/' "$Z" > "$T/sp ace/sab-control.mjs"
grep -q 'const x = inward;' "$T/sp ace/sab-control.mjs" || { echo "失敗  破壞對照組的替換沒套上"; fail=1; }
expect '分區檢查：對照組失效時失敗' 1 '沒有被抓到' -- node "$T/sp ace/sab-control.mjs"

perl -0pe 's/export const VIEWPORTS = \[.*?\];/export const VIEWPORTS = [];/s' "$Z" > "$T/sp ace/sab-empty.mjs"
grep -q 'VIEWPORTS = \[\];' "$T/sp ace/sab-empty.mjs" || { echo "失敗  清空視窗的替換沒套上"; fail=1; }
expect '分區檢查：檢查 0 組時失敗' 1 '已檢查 0 組' -- node "$T/sp ace/sab-empty.mjs"

expect '分區檢查：判斷不了是否直接執行時失敗' 1 '無法判斷' -- node --import "$T/throw-realpath.mjs" "$Z"
expect '對比檢查：判斷不了是否直接執行時失敗' 1 '無法判斷' -- node --import "$T/throw-realpath.mjs" "$C"

expect '對比檢查：含空白的路徑' 0 '全部通過' -- node "$C"
cp "$T/sp ace/theme-proposal.md" "$T/theme.bak" || exit 9
sed 's/"hudPanel": "#082427"/"hudPanel": "rgba(8,36,39,0.85)"/' "$T/theme.bak" > "$T/sp ace/theme-proposal.md"
grep -q '"hudPanel": "rgba(8,36,39,0.85)"' "$T/sp ace/theme-proposal.md" || { echo "失敗  底板改回半透明的替換沒套上"; fail=1; }
expect '對比檢查：底板改回半透明時失敗' 1 '不足' -- node "$C"
cp "$T/theme.bak" "$T/sp ace/theme-proposal.md" || exit 9

echo "共 $n 個情況"
if [[ $fail -eq 0 && $n -gt 0 ]]; then
  echo "全部通過"
  exit 0
fi
echo "有情況不如預期"
exit 1
