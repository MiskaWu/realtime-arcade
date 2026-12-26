#!/usr/bin/env bash
# PR 標題（憲法第 11 條）：squash 合併時 PR 標題就是 main 上那顆 commit 的第一行，所以標題本身要過提交訊息的規則。
# 用法：PR_TITLE=<標題> PR_BODY=<說明> check-pr-title.sh（pr-text.yml 經 env 傳，不直接展開在指令裡）。
# 規則只有一份：標題當第一行、說明裡行首的「Lesson: 」行當內文，組成 squash 之後的樣子交給 check-commit-msg.sh。
# 所以 fix 的 PR 要在說明裡寫 Lesson 行：合併的人把它抄進 squash 訊息，推上 main 時 ci.yml 的閘門會再查一次。
set -uo pipefail
title=${PR_TITLE-}
if [[ -z $title ]]; then
  echo "check-pr-title：PR_TITLE 是空的（pr-text.yml 這一步要經 env 傳 PR 標題）" >&2
  exit 1
fi
tmp=$(mktemp) || exit 1
trap 'rm -f "$tmp"' EXIT
{
  printf '%s\n\n' "$title"
  tr -d '\r' <<<"${PR_BODY-}" | grep -E '^Lesson: ' || true # GitHub 存的說明是 CRLF
} >"$tmp" || exit 1
if ! "$(dirname "$0")/check-commit-msg.sh" "$tmp"; then
  echo "（檢查的是 PR 標題；fix 的 PR 要在說明裡寫一行 Lesson，合併時抄進 squash 訊息）" >&2
  exit 1
fi
echo "PR 標題：通過"
