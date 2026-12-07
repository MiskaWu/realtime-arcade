#!/usr/bin/env bash
# 每個 workflow 的 run 步驟都要用帶 pipefail 的 bash（lessons L-023）。
# GitHub 在沒寫 shell 時跑的是 `bash -e {0}`，不帶 pipefail：`指令 | tee …` 的失敗會被 tee 的 0 蓋掉，
# 該紅的步驟變綠。寫明 `shell: bash` 才會跑 `bash --noprofile --norc -eo pipefail {0}`（docs/references.md §4）。
# 規則：workflow 頂層 defaults.run.shell 是 bash；job 的 defaults 與步驟的 shell 不寫，或寫 bash。
# 解析用釘版的 yq（tools/yq），解析不了的檔不放行。用法：check-workflow-shell.sh [repo 根目錄]（預設本 repo；CHECK_ROOT 亦可）。
set -uo pipefail
here="$(cd "$(dirname "$0")" && pwd)"
root=${1:-${CHECK_ROOT:-$here/..}}
cd "$root" || exit 1
shopt -s nullglob
bad=0 n=0
parse() { go -C "$here/../tools/yq" tool yq --yaml-fix-merge-anchor-to-spec -o=json -I=0 'explode(.)' - <"$1"; }
for f in .github/workflows/*.yml .github/workflows/*.yaml; do
  n=$((n + 1))
  if ! json=$(parse "$f" 2>&1) || [[ $(jq -s length <<<"$json" 2>/dev/null) != 1 ]]; then
    echo "$f 無法解析成單一份 YAML 文件："; sed 's/^/  /' <<<"$json"; bad=1; continue
  fi
  hits=$(jq -r '
    (if .defaults.run.shell? == "bash" then empty else "頂層要寫 defaults: run: shell: bash（目前：\(.defaults.run.shell? // "沒寫")）" end),
    ((.jobs // {}) | to_entries[] | .key as $j | .value |
      (if (.defaults.run.shell? // "bash") == "bash" then empty else "job \($j) 的 defaults 把 shell 改成 \(.defaults.run.shell)" end),
      ((.steps // []) | to_entries[] | select((.value.shell? // "bash") != "bash") |
        "job \($j) 第 \(.key + 1) 步（\(.value.name? // .value.uses? // "run")）的 shell 是 \(.value.shell)"))
  ' <<<"$json")
  if [[ -n $hits ]]; then echo "$f 有步驟不是用帶 pipefail 的 bash 跑："; sed 's/^/  /' <<<"$hits"; bad=1; fi
done
((bad)) && exit 1
echo "workflow shell：$n 個 workflow 檔的 run 步驟都用帶 pipefail 的 bash"
