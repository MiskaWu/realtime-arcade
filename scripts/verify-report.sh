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
  base=$(git merge-base HEAD main 2>/dev/null || git rev-parse HEAD)
  changed=$({ git diff --name-only "$base" --; git ls-files --others --exclude-standard; } | sort -u)
  local l0=0 l1=0 l2=0 l3=0 l4=0
  while IFS= read -r f; do
    [[ -z "$f" ]] && continue
    case "$f" in docs/*|games/*/docs/*|platform/*.md) continue ;; esac
    l0=1
    case "$f" in
      platform/*|games/memory-rush/internal/sim/*|games/memory-rush/shared/*|proto/*) l1=1 l2=1 l3=1 l4=1 ;;
      games/memory-rush/internal/room/*|games/memory-rush/internal/match/*|games/memory-rush/cmd/*) l1=1 l3=1 l4=1 ;;
      games/memory-rush/internal/api/*|games/memory-rush/internal/store/*|games/memory-rush/db/*) l3=1 ;;
      games/memory-rush/web/src/state/*|games/memory-rush/web/src/net/*) l1=1 l4=1 ;;
      games/memory-rush/web/src/view/*|games/memory-rush/web/src/ui/*) l4=1 ;;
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

rows=() snippets=() failed=0
for l in "${layers[@]}"; do
  cmd=${CMD[$l]}
  start=$SECONDS
  out=$(bash -c "$cmd" 2>&1); code=$?
  dur=$((SECONDS - start))
  if ((code == 0)); then res="通過"; else res="失敗"; failed=$((failed + 1))
    snippets+=("#### $l 失敗輸出（最後 30 行）"$'\n\n```text\n'"$(tail -n 30 <<<"$out")"$'\n```\n')
  fi
  rows+=("| $l | \`$cmd\` | $res | $code | ${dur}s |")
done

if ((failed == 0)); then echo "### 驗證結果：全部通過"; else echo "### 驗證結果：$failed 項失敗"; fi
echo
echo "| 層 | 指令 | 結果 | 結束碼 | 耗時 |"
echo "|---|---|---|---|---|"
printf '%s\n' "${rows[@]}"
echo
for s in "${snippets[@]}"; do echo "$s"; done
commit=$(scripts/commit-id.sh 2>/dev/null || echo "無")
echo "commit：$commit"
((failed == 0))
