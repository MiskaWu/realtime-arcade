#!/usr/bin/env bash
# CI 的串接：必要檢查的工作把它依賴的工作的結果帶進自己。用法：ci-need.sh <工作名> <needs.<工作>.result>
# 為什麼需要：依賴的工作失敗時，後面的工作會被略過，而 GitHub 把略過的工作當成通過、不擋合併，
# 就算它是必要檢查也一樣（docs/references.md「GitHub Actions：略過的工作」）。
# 所以 l0-static（必要檢查）最後一步讀憲法閘門（gate）的結果：閘門沒過，l0-static 就紅。
set -uo pipefail
job=${1:?用法：ci-need.sh <工作名> <結果>}
result=${2-}
if [[ $result == success ]]; then
  echo "$job：通過"
  exit 0
fi
echo "$job 沒有通過（結果：${result:-空的}），看 $job 那個工作的輸出" >&2
exit 1
