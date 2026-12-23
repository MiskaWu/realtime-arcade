#!/usr/bin/env bash
# 老虎機的閃光量測（game-rules §12.3「閃光」）：建置伺服器與測試版前端，在預備站的設定下逐幀錄一局，再量三種算法。
# 用法：tools/flash/run.sh [desktop] [portrait] [landscape]（不給就三種都錄）
# 環境變數：FLASH_TITLE（款式，預設 neon-geode）、FLASH_SEED（玩家種子，預設第三款的頂級那一局）、FLASH_TAG（資料夾前綴，預設 top）、
# FLASH_MS（按下旋轉後錄多久，預設 17000）、FLASH_DIR（輸出資料夾，預設 bin/flash/<時間>）、PORT_OFFSET（同時跑多份時錯開埠號）。
# 每一步自己檢查結束碼。每一段都不超標時最後一行印「閃光量測：全部通過（…）」並回 0；有超標印「閃光量測：有超標（…）」回 1。
set -uo pipefail
cd "$(dirname "$0")/../.." || exit 1

sizes=("$@")
((${#sizes[@]})) || sizes=(desktop portrait landscape)
# 約視野 10 度的區塊（px）：桌機 1280×720、直拿 Pixel 7、橫放 Pixel 7（playwright.config.ts 的預備站三種尺寸）
declare -A box=([desktop]="341 256" [portrait]="137 305" [landscape]="288 120")
for v in "${sizes[@]}"; do
  [[ -n ${box[$v]:-} ]] || { echo "不認得的尺寸 $v（desktop、portrait、landscape）"; exit 2; }
done
stamp=$(date -u +%Y%m%dT%H%M%SZ) || exit 1
out=${FLASH_DIR:-bin/flash/$stamp}
mkdir -p "$out" || exit 1
out=$(cd "$out" && pwd) || exit 1

echo "建置伺服器與測試版前端"
go build -o bin/server ./games/slots/cmd/server || { echo "伺服器建置失敗"; exit 1; }
(cd games/slots/web && VITE_TEST_HOOK=1 pnpm build --outDir dist-test >"$out/build.txt" 2>&1) ||
  { echo "前端建置失敗，記錄在 $out/build.txt"; exit 1; }

projects=()
for v in "${sizes[@]}"; do projects+=("--project=staging-$v"); done
echo "錄影（${sizes[*]}）到 $out"
(cd games/slots/web && FLASH_DIR=$out MR_DATABASE_URL='' pnpm exec playwright test e2e/staging/flash-record.spec.ts \
  "${projects[@]}" --reporter=line >"$out/record.txt" 2>&1) || { echo "錄影失敗，記錄在 $out/record.txt"; exit 1; }

failed=0
for v in "${sizes[@]}"; do
  read -r w h <<<"${box[$v]}"
  dir=$out/${FLASH_TAG:-top}-$v
  [[ -f $dir/marks.json ]] || { echo "$dir 沒有錄到（沒有 marks.json），記錄在 $out/record.txt"; exit 1; }
  uv run -q --project tools/flash python -I tools/flash/flash.py "$dir" "$w" "$h"
  rc=$?
  case $rc in
    0) ;;
    1) failed=$((failed + 1)) ;;
    *) echo "量測失敗（$dir，結束碼 $rc）"; exit 1 ;;
  esac
done
if ((failed)); then
  echo "閃光量測：有超標（${failed}/${#sizes[@]} 種尺寸；幀在 $out）"
  exit 1
fi
echo "閃光量測：全部通過（${#sizes[@]} 種尺寸；幀在 $out）"
