#!/usr/bin/env bash
# check-commit-msgs.sh 的回歸測試（lessons L-018）。
# PR 的 CI 跑在 GitHub 合成的合併節點上（HEAD = 「Merge <PR 頭> into <基準>」），
# 這個節點不是 PR 的 commit，不能算進要檢查的訊息；PR 自己不合格的 commit 仍然要擋。
# 用法：check-commit-msgs.test.sh
set -uo pipefail
script="$(cd "$(dirname "$0")" && pwd)/check-commit-msgs.sh"
tmp=$(mktemp -d) || exit 1
trap 'rm -rf "$tmp"' EXIT
fail=0

g() { git -C "$tmp" -c user.name=test -c user.email=test -c commit.gpgsign=false "$@" >/dev/null || exit 1; }
merge_ref() { # 模擬 GitHub 的 refs/pull/N/merge：在基準上用 --no-ff 合入 PR 頭
  g switch -q --detach main
  g merge -q --no-ff pr -m "Merge $(git -C "$tmp" rev-parse pr) into $base"
}

g init -q -b main
g commit -q --allow-empty -m 'chore: 基準'
base=$(git -C "$tmp" rev-parse HEAD)
g switch -q -c pr
g commit -q --allow-empty -m 'docs: PR 的 commit'
merge_ref

out=$(cd "$tmp" && "$script" "$base" 2>&1)
rc=$?
if ((rc != 0)) || [[ $out != *"1 個 commit 通過"* ]]; then
  echo "失敗：合成的合併節點被當成要檢查的 commit（結束碼 $rc）：$out"
  fail=1
fi

g switch -q pr
g commit -q --allow-empty -m '沒有類型的訊息'
merge_ref

out=$(cd "$tmp" && "$script" "$base" 2>&1)
rc=$?
if ((rc == 0)); then
  echo "失敗：PR 裡不合格的 commit 沒有被擋下：$out"
  fail=1
fi

((fail)) && exit 1
echo "check-commit-msgs 測試：2 個情況通過"
