#!/usr/bin/env bash
# PostToolUse（Edit|Write）：格式化剛改的檔案；.ts 另做型別檢查，只回報該檔的錯誤。
# exit 2 = 把 stderr 回饋給 Claude（docs/references.md §5 Hooks）。工具一律用 repo 鎖定的版本。
set -uo pipefail
cd "${CLAUDE_PROJECT_DIR:-.}" || exit 0

file=$(jq -r '.tool_input.file_path // ""')
[[ -z "$file" || ! -f "$file" ]] && exit 0
rel=${file#"$PWD"/}

case "$rel" in
  gen/*|web/src/gen/*|bots/python/gen/*) exit 0 ;;   # 產生碼不格式化（本來就禁止編輯）
esac

case "$rel" in
  *.go)
    go tool -modfile=tools/go.mod golangci-lint fmt "$rel"
    if ! out=$(go vet "./$(dirname "$rel")" 2>&1); then
      echo "go vet 失敗（$rel）：" >&2; echo "$out" >&2; exit 2
    fi ;;
  web/*.ts|web/*.js|web/*.json|web/*.css|web/*.html)
    [[ -d web/node_modules ]] || exit 0
    corepack pnpm -C web exec prettier --write "${rel#web/}" >/dev/null 2>&1
    if [[ "$rel" == *.ts ]]; then
      out=$(corepack pnpm -C web exec tsc --noEmit -p . 2>&1 | grep -F "${rel#web/}" || true)
      if [[ -n "$out" ]]; then echo "tsc 型別錯誤（$rel）：" >&2; echo "$out" >&2; exit 2; fi
    fi ;;
  *.proto)
    go tool -modfile=tools/go.mod buf format -w "$rel" ;;
  bots/python/*.py)
    [[ -d bots/python/.venv ]] || exit 0
    (cd bots/python && uv run ruff format -q "${rel#bots/python/}" && uv run ruff check -q --fix "${rel#bots/python/}") ;;
esac
exit 0
