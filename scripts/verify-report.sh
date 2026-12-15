#!/usr/bin/env bash
# 產生「指令＋結果」證據表（docs/verification.md「證據表」）。用法：scripts/verify-report.sh [fast|L0…L5|all]
set -uo pipefail
cd "$(dirname "$0")/.." || exit 1

declare -A CMD=(
  [fast]="make verify-fast" [L0]="make verify-l0" [L1]="make verify-l1" [L2]="make verify-l2"
  [L3]="make verify-l3" [L4]="make verify-l4" [L5]="make verify-l5"
)

layers_for_changes() {
  local base changed
  base=$(scripts/verify-base.sh)
  changed=$({ git diff --name-only "$base" --; git ls-files --others --exclude-standard; } | sort -u)
  local l0=0 l1=0 l2=0 l3=0 l4=0
  while IFS= read -r f; do
    [[ -z "$f" ]] && continue
    case "$f" in docs/*|games/*/docs/*|platform/*.md) continue ;; esac
    l0=1
    case "$f" in
      platform/*|games/*/internal/sim/*|games/*/shared/*|proto/*) l1=1 l2=1 l3=1 l4=1 ;;
      games/*/internal/room/*|games/*/internal/match/*|games/*/cmd/*) l1=1 l3=1 l4=1 ;;
      games/*/internal/api/*|games/*/internal/store/*|games/*/db/*) l3=1 ;;
      games/*/web/src/state/*|games/*/web/src/net/*) l1=1 l4=1 ;;
      games/*/web/src/view/*|games/*/web/src/ui/*) l4=1 ;;
    esac
  done <<<"$changed"
  local out=()
  ((l0)) && out+=(L0); ((l1)) && out+=(L1); ((l2)) && out+=(L2); ((l3)) && out+=(L3); ((l4)) && out+=(L4)
  ((${#out[@]})) || out=(fast)
  echo "${out[@]}"
}

case "${1:-}" in
  "") read -ra layers <<<"$(layers_for_changes)" ;;
  all) layers=(L0 L1 L2 L3 L4) ;;
  fast|L0|L1|L2|L3|L4|L5) layers=("$1") ;;
  *) echo "用法：$0 [fast|L0|L1|L2|L3|L4|L5|all]" >&2; exit 2 ;;
esac

# 失敗的層把完整輸出存成檔（驗收 z-verify-report-full）：偶發紅一過就重現不了，最後 30 行又常常沒有失敗的測試名
# （go test 的 --- FAIL 在前面，最後只剩一串 ok 和 FAIL）。預設放 repo 根目錄的 verify-logs/（git 忽略），
# 報告裡寫相對路徑；腳本測試用 VERIFY_LOG_DIR 指到暫存目錄，不寫進真的 repo。
logdir=${VERIFY_LOG_DIR:-verify-logs}
run_id=$(scripts/commit-id.sh 2>/dev/null || echo "無")
# 認得的失敗行：Go（--- FAIL、FAIL <套件>、panic、測試檔的錯誤行）、Playwright（N) [瀏覽器]、✘）、vitest（FAIL、×）、
# scripts/*.test.sh（失敗）、make（***）
fail_re='^[[:space:]]*--- FAIL|^[[:space:]]*(FAIL|×)([[:space:]]|$)|^panic:|^[[:space:]]+[^[:space:]]+_test\.go:[0-9]+:|^[[:space:]]+[0-9]+\) \[|✘|^失敗|^make(\[[0-9]+\])?: \*\*\*'
max_fail_lines=40

# save_log <層> <輸出>：存成 <目錄>/<層>-<commit>-<時間>-<亂數>.log，印出路徑；存不成回非 0
save_log() {
  local tmp f
  mkdir -p "$logdir" 2>/dev/null || return 1
  tmp=$(mktemp "$logdir/$1-$run_id-$(date +%Y%m%d-%H%M%S)-XXXXXX" 2>/dev/null) || return 1
  f="$tmp.log"
  mv "$tmp" "$f" 2>/dev/null && printf '%s\n' "$2" >"$f" 2>/dev/null || { rm -f "$tmp" "$f"; return 1; }
  echo "$f"
}

# fail_snippet <層> <輸出>：失敗層的片段：完整輸出存在哪、摘出的失敗行（帶完整輸出裡的行號）、最後 30 行
fail_snippet() {
  local l=$1 out=$2 log where fails nf shown
  if log=$(save_log "$l" "$out"); then
    where="完整輸出：\`$log\`（$(wc -l <"$log" | tr -d ' ') 行）"
  else
    where="完整輸出沒存成（\`$logdir\` 建不了或寫不進去），只有下面的片段"
  fi
  fails=$(grep -n -E "$fail_re" <<<"$out")
  nf=$(grep -c . <<<"$fails")
  if ((nf == 0)); then
    shown="完整輸出裡沒找到認得的失敗行（Go、Playwright、vitest、腳本測試、make 的格式），看完整輸出。"$'\n'
  else
    local title="失敗的行（行號是完整輸出裡的）："
    ((nf > max_fail_lines)) && title="失敗的行（行號是完整輸出裡的，共 $nf 行，只列前 $max_fail_lines 行）："
    shown="$title"$'\n\n```text\n'"$(head -n "$max_fail_lines" <<<"$fails")"$'\n```\n'
  fi
  printf '%s' "#### $l 失敗輸出"$'\n\n'"$where"$'\n\n'"$shown"$'\n'"最後 30 行："$'\n\n```text\n'"$(tail -n 30 <<<"$out")"$'\n```\n'
}

rows=() snippets=() failed=0
for l in "${layers[@]}"; do
  cmd=${CMD[$l]}
  start=$SECONDS
  out=$(bash -c "$cmd" 2>&1); code=$?
  dur=$((SECONDS - start))
  if ((code == 0)); then res="通過"; else res="失敗"; failed=$((failed + 1))
    snippets+=("$(fail_snippet "$l" "$out")")
  fi
  rows+=("| $l | \`$cmd\` | $res | $code | ${dur}s |")
done

if ((failed == 0)); then echo "### 驗證結果：全部通過"; else echo "### 驗證結果：$failed 項失敗"; fi
echo
echo "| 層 | 指令 | 結果 | 結束碼 | 耗時 |"
echo "|---|---|---|---|---|"
printf '%s\n' "${rows[@]}"
echo
for s in "${snippets[@]}"; do printf '%s\n\n' "$s"; done
commit=$(scripts/commit-id.sh 2>/dev/null || echo "無")
echo "commit：$commit"
((failed == 0))
