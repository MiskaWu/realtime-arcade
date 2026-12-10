#!/usr/bin/env bash
# 文件提到的 Go 測試名（Test…、Fuzz…、Benchmark…）必須真的存在（lessons L-011）。
# 驗證層對照表與規格裡的「強制」標記常寫成測試名；名字寫了、測試卻沒寫，等於宣稱有一道不存在的防線。
# 用法：check-doc-tests.sh [要掃的檔案…]（預設 docs/**/*.md、games/*/docs/**/*.md、platform/*.md、AGENTS.md、CONSTITUTION.md、README.md）
set -uo pipefail
cd "$(dirname "$0")/.." || exit 1
if (($#)); then
  docs=("$@")
else
  mapfile -t docs < <(find docs games/*/docs platform -name '*.md' | sort)
  docs+=(AGENTS.md CONSTITUTION.md README.md)
fi
# 範例用的佔位名，不是指某一支測試。
allow=' TestName '
mapfile -t names < <(grep -ohE '\b(Test|Fuzz|Benchmark)[A-Z][A-Za-z0-9_]*' "${docs[@]}" | sort -u)
((${#names[@]})) || { echo "文件裡找不到任何測試名，檢查本身可能壞了" >&2; exit 1; }
# 文件掃到 platform/ 的 README 與驗收條件，測試也要找 platform/：兩邊範圍不一致時，文件一提到平台模組的測試就誤報。
mapfile -t tests < <(find games/*/internal games/*/cmd platform -name '*_test.go' | sort)
((${#tests[@]})) || { echo "找不到任何 Go 測試檔" >&2; exit 1; }
bad=0 n=0
for name in "${names[@]}"; do
  [[ $allow == *" $name "* ]] && continue
  n=$((n + 1))
  if ! grep -qE "^func ${name}\(" "${tests[@]}"; then
    echo "文件提到 ${name}，但沒有這支測試：$(grep -lE "\b${name}\b" "${docs[@]}" | tr '\n' ' ')"
    bad=1
  fi
done
((bad)) && exit 1
echo "文件中的測試名：${n} 個都存在"
