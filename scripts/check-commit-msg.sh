#!/usr/bin/env bash
# commit-msg：Conventional Commits；fix 必須帶 Lesson 行（憲法第 11 條）。用法：check-commit-msg.sh <訊息檔>
set -uo pipefail
msg_file=${1:?用法：check-commit-msg.sh <訊息檔>}
subject=$(grep -vE '^\s*#' "$msg_file" | sed -n '1p')
re='^(feat|fix|refactor|docs|test|chore|perf|build|ci|revert)(\([a-z0-9._/-]+\))?!?: .+'
if [[ ! "$subject" =~ $re ]]; then
  echo "提交訊息不符 Conventional Commits：$subject" >&2
  echo "格式：<type>(<scope>): <訊息>，type 為 feat/fix/refactor/docs/test/chore/perf/build/ci/revert" >&2
  exit 1
fi
if [[ "$subject" =~ ^fix ]] && ! grep -qE '^Lesson: (L-[0-9]{3}|none（.+）)' "$msg_file"; then
  echo "fix 提交必須有一行「Lesson: L-xxx」或「Lesson: none（理由）」（憲法第 11 條）" >&2
  exit 1
fi
