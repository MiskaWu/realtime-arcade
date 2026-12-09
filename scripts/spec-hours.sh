#!/usr/bin/env bash
# 驗收 B17：每款遊戲「規格開始」到「第一個可玩版本合併」的時數，寫成結果檔 docs/results/spec-hours.json。
# 資料來源（只讀，不改任何東西）：
#   1. scripts/spec-hours.tsv：每款遊戲的規格路徑與「第一個可玩版本」的 commit（人工指定，附備註）；
#   2. git 歷史：起點 = 規格路徑上最早的 commit（跟著改名），終點 = 可玩 commit 的作者時間；
#   3. 有 gh 且能查到時：起點若是 PR 合併進來的（commit 標題結尾 (#N)），改用該 PR 的開啟時間（取兩者較早的）。
# 時數是作者時間的差，不是實際工作時間；squash 合併的 commit 時間是合併時間，所以有 gh 時起點更貼近實際。
# 用法：spec-hours.sh [--offline] [--check] [--out 檔案]
#   --offline 不呼叫 gh（只用 git，離線可重現）；--check 不寫檔，結果檔和重算不同就失敗。
# CHECK_ROOT 指定 repo 根目錄、SPEC_HOURS_TSV 指定清單（腳本測試用）。
set -uo pipefail
root=${CHECK_ROOT:-$(cd "$(dirname "$0")/.." && pwd)}
cd "$root" || exit 1
tsv=${SPEC_HOURS_TSV:-scripts/spec-hours.tsv}
out=docs/results/spec-hours.json
offline=0 check=0
while (($#)); do
  case $1 in
    --offline) offline=1 ;;
    --check) check=1 ;;
    --out) out=${2:?--out 要接檔案}; shift ;;
    *) echo "不認得的參數：$1" >&2; exit 2 ;;
  esac
  shift
done
[[ -f $tsv ]] || { echo "找不到清單 $tsv" >&2; exit 1; }
command -v jq >/dev/null || { echo "需要 jq" >&2; exit 1; }

iso() { jq -nr --argjson e "$1" '$e | todate'; }

games='[]'
while IFS=$'\t' read -r game paths playable note; do
  [[ -z $game ]] && continue
  [[ $playable == - ]] && playable='' # tab 分隔的空欄會被 read 吞掉，所以待定用 - 表示
  # 起點：每個規格路徑上最早的 commit，取全部路徑裡最早的
  start_epoch='' start_hash=''
  IFS=, read -ra plist <<<"$paths"
  for p in "${plist[@]}"; do
    line=$(git log --follow --format='%at %h' -- "$p" | tail -n 1)
    [[ -z $line ]] && continue
    e=${line%% *}
    if [[ -z $start_epoch || $e -lt $start_epoch ]]; then start_epoch=$e start_hash=${line##* }; fi
  done
  [[ -n $start_epoch ]] || { echo "$game：規格路徑 $paths 沒有歷史，無法算起點" >&2; exit 1; }
  start_source=commit start_ref=$start_hash
  subject=$(git log -1 --format=%s "$start_hash")
  if ((!offline)) && [[ $subject =~ \(#([0-9]+)\)$ ]] && command -v gh >/dev/null; then
    pr=${BASH_REMATCH[1]}
    if opened=$(gh pr view "$pr" --json createdAt --jq .createdAt 2>/dev/null) && [[ -n $opened ]]; then
      pe=$(jq -nr --arg t "$opened" '$t | fromdateiso8601' 2>/dev/null) || pe=''
      if [[ -n $pe && $pe -lt $start_epoch ]]; then start_epoch=$pe start_source=pr_opened start_ref="#$pr"; fi
    fi
  fi

  end_epoch='' end_ref='' status=pending hours=null
  if [[ -n $playable ]]; then
    end_epoch=$(git log -1 --format=%at "$playable^{commit}" 2>/dev/null) ||
      { echo "$game：可玩版 commit $playable 不在 git 歷史裡" >&2; exit 1; }
    ((end_epoch >= start_epoch)) ||
      { echo "$game：可玩版（$playable）的時間早於規格起點，commit 填錯了？" >&2; exit 1; }
    end_ref=$(git rev-parse --short "$playable^{commit}")
    status=measured
    hours=$(jq -nr --argjson a "$start_epoch" --argjson b "$end_epoch" '(($b - $a) / 360 | round) / 10')
  fi
  games=$(jq -c \
    --arg game "$game" --arg ss "$start_source" --arg sr "$start_ref" --arg sa "$(iso "$start_epoch")" \
    --arg pa "${end_epoch:+$(iso "$end_epoch")}" --arg pr "$end_ref" --arg st "$status" --arg note "$note" \
    --argjson hours "$hours" \
    '. + [{game: $game, status: $st, hours: $hours, start_at: $sa, start_source: $ss, start_ref: $sr,
           playable_at: (if $pa == "" then null else $pa end), playable_ref: (if $pr == "" then null else $pr end), note: $note}]' <<<"$games")
done < <(tail -n +2 "$tsv")

result=$(jq -n --argjson g "$games" '{
  schema: 1,
  what: "規格開始到第一個可玩版本合併的時數（驗收 B17）；時數是作者時間的差，不是工作時間",
  source: "scripts/spec-hours.tsv 與 git 歷史；start_source 為 pr_opened 時，起點用規格 PR 的開啟時間",
  games: $g}')

if ((check)); then
  [[ -f $out ]] || { echo "結果檔 $out 不存在" >&2; exit 1; }
  if [[ $(jq -S . "$out") == "$(jq -S . <<<"$result")" ]]; then echo "結果檔與重算一致"; exit 0; fi
  echo "結果檔 $out 與重算不同，請重跑 scripts/spec-hours.sh" >&2
  exit 1
fi
mkdir -p "$(dirname "$out")" && jq . <<<"$result" >"$out" || exit 1
jq -r '.games[] | "\(.game)\t\(.status)\t\(.hours)"' "$out"
