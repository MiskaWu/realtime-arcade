#!/usr/bin/env bash
# PostToolUse（Edit|Write）：格式化剛改的檔案；.ts 另做型別檢查，只回報該檔的錯誤。
# exit 2 = 把 stderr 回饋給 Claude（docs/references.md §5 Hooks）。
set -uo pipefail
cd "${CLAUDE_PROJECT_DIR:-.}"

file=$(python3 -c 'import json,sys; print(json.load(sys.stdin).get("tool_input",{}).get("file_path",""))')
[[ -z "$file" || ! -f "$file" ]] && exit 0
rel=${file#"$PWD"/}

case "$rel" in
  gen/*|web/src/gen/*|bots/python/gen/*) exit 0 ;;   # 產生碼不格式化（本來就禁止編輯）
esac

case "$rel" in
  *.go)
    command -v gofumpt >/dev/null && gofumpt -w "$rel"
    if ! out=$(go vet "./$(dirname "$rel")" 2>&1); then
      echo "go vet 失敗（$rel）：" >&2; echo "$out" >&2; exit 2
    fi ;;
  web/*.ts|web/*.js|web/*.json|web/*.css|web/*.html)
    [[ -d web/node_modules ]] || exit 0
    pnpm -C web exec prettier --write "${rel#web/}" >/dev/null 2>&1
    if [[ "$rel" == *.ts ]]; then
      out=$(pnpm -C web exec tsc --noEmit -p . 2>&1 | grep -F "${rel#web/}" || true)
      if [[ -n "$out" ]]; then echo "tsc 型別錯誤（$rel）：" >&2; echo "$out" >&2; exit 2; fi
    fi ;;
  *.proto)
    command -v buf >/dev/null && buf format -w "$rel" ;;
  *.py)
    command -v ruff >/dev/null && ruff format -q "$rel" && ruff check -q --fix "$rel" ;;
esac
exit 0
