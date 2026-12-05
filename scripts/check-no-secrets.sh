#!/usr/bin/env bash
# pre-commit：擋下 .env 與常見的金鑰格式。用法：check-no-secrets.sh <檔案…>
set -uo pipefail
bad=0
for f in "$@"; do
  [[ -f "$f" ]] || continue
  case "$f" in
    .env|.env.*|*/.env|*/.env.*) echo "不得提交 $f"; bad=1; continue ;;
  esac
  if grep -nE -- '-----BEGIN [A-Z ]*PRIVATE KEY-----|AKIA[0-9A-Z]{16}|gh[pousr]_[A-Za-z0-9]{36}|xox[baprs]-[A-Za-z0-9-]{10,}|sk-ant-[A-Za-z0-9_-]{20,}' "$f"; then
    echo "疑似金鑰：$f"; bad=1
  fi
done
exit $bad
