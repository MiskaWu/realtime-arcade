#!/usr/bin/env bash
# 量測與報告檔用的版本標記：HEAD 前 12 碼；工作樹與 HEAD 不同就加 -dirty（loadtest、bench-report、explain、verify-report 共用）。
# 未追蹤的原始檔也算（新檔沒 add 也會進建置）；games/memory-rush/perf/ 與 games/memory-rush/docs/images/ 是量測與截圖的輸出，不算，否則上一次的結果檔會讓下一次永遠是 -dirty。
set -uo pipefail
cd "$(dirname "$0")/.." || exit 1
id=$(git rev-parse --short=12 HEAD) || exit 1
changes=$(git status --porcelain -- . ':!games/memory-rush/perf' ':!games/memory-rush/docs/images') || exit 1
[[ -n "$changes" ]] && id+="-dirty"
echo "$id"
