#!/usr/bin/env bash
# SessionStart：把目前分支、未提交變更與 roadmap 進度放進情境（stdout 會加入 Claude 的情境）。
set -uo pipefail
cd "${CLAUDE_PROJECT_DIR:-.}" || exit 0
echo "分支：$(git branch --show-current 2>/dev/null || echo '（無）')"
echo "未提交變更：$(git status --porcelain 2>/dev/null | wc -l) 個檔案"
echo "提醒：一個 session 一個交付項（games/<遊戲>/docs/roadmap.md）；一次只動一款遊戲或 platform/；收工前會自動跑 make verify-fast。"
