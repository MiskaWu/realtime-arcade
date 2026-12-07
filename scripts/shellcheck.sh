#!/usr/bin/env bash
# actionlint 用的 shellcheck：本機與 CI 用同一個釘版的版本（lessons L-019）。
# 不靠 PATH 上有沒有 shellcheck：沒有的話 actionlint 會安靜略過，本機就比 CI 寬。
# uv tool run 只下載到快取、不落地安裝；版本與 docs/references.md 一致，由 check-versions 檢查。
set -uo pipefail
SHELLCHECK_PY=0.11.0.1
exec "${UV:-uv}" tool run -q --from "shellcheck-py==$SHELLCHECK_PY" shellcheck "$@"
