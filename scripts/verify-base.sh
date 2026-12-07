#!/usr/bin/env bash
# 印出「變更範圍」的基準 commit：HEAD 與 origin/main 的分岔點。
# 沒有 origin/main（尚未 fetch、離線的新 clone）時退回本地 main，再不行就是 HEAD（只看未 commit 的變更）。
# 收工檢查（.claude/hooks/stop-verify.sh）、make verify-fast 與 scripts/verify-report.sh 共用，範圍才一致。
set -uo pipefail
for ref in refs/remotes/origin/main refs/heads/main; do
  if base=$(git merge-base HEAD "$ref" 2>/dev/null); then
    echo "$base"
    exit 0
  fi
done
git rev-parse HEAD
