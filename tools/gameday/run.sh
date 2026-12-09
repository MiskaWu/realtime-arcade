#!/usr/bin/env bash
# make gameday：多款遊戲同時照劇本跑演練，結束時每個 bot 自己記的總帳和各伺服器的帳逐筆對帳。格式與欄位見 README.md。
#
# TARGET=local：劇本裡每款遊戲起一個測試模式的伺服器（埠號照 PORT_OFFSET 錯開），bot 從本機連。
# 搶記憶體連 make 起的 PostgreSQL（MR_DATABASE_URL）並和 match_players 逐列對；百家樂與老虎機的帳在伺服器記憶體裡，
# 對帳靠協定的每一筆回報與它們的 JSON 日誌。
# 三段：prepare.sh（建置、展開計畫檔、驅動先檢查）→ execute.sh（起伺服器、跑驅動）→ merge.sh（合併、判定）。
# 雲端演練（gameday.yml）用同樣三段：prepare 在 CI 交叉編譯，execute 在臨時機器上，merge 回到 CI。
# 輸出 bin/gameday/<時間>/：劇本、計畫檔、伺服器與 bot 的日誌、每款遊戲的結果、合併的 result.json。
# 本機的數字只用來對帳，不進 README 的指標表（憲法第 8 條；env.instance_type 是空的，check-metrics-table 會擋）。
#
# 每一步自己檢查結束碼。對帳通過時最後一行印「gameday：對帳通過（…）」並回 0；沒過印「gameday：對帳沒過（…）」並回 1。
set -uo pipefail
cd "$(dirname "$0")/../.." || exit 1

TARGET=${TARGET:-local}
[[ $TARGET == local ]] || { echo "TARGET=$TARGET：這個指令只跑本機；雲端演練走 gameday.yml workflow（tools/gameday/README.md「雲端」）"; exit 2; }
[[ -n ${MR_DATABASE_URL:-} ]] || { echo "沒有 MR_DATABASE_URL：請用 make gameday（會先起資料庫並遷移）"; exit 1; }

stamp=$(date -u +%Y%m%dT%H%M%SZ) || exit 1
out=bin/gameday/$stamp
# 包每次重建（執行檔不跟著每一輪複製一份）；這一輪用的劇本與計畫檔另存到輸出目錄
rm -rf bin/gameday/bundle
tools/gameday/prepare.sh bin/gameday/bundle || exit 1
mkdir -p "$out" || exit 1
cp -R bin/gameday/bundle/plans bin/gameday/bundle/scenario.yaml "$out/" || exit 1
tools/gameday/execute.sh bin/gameday/bundle "$out" || exit 1
TARGET=local tools/gameday/merge.sh bin/gameday/bundle "$out"
