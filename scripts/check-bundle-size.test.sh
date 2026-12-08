#!/usr/bin/env bash
# check-bundle-size.mjs 的測試：首頁的資產路徑要相對於頁面（protocol.md §4「網址的基準」：每款遊戲掛在 /<遊戲 id>/ 底下）。
# 相對路徑的 module script 與 modulepreload 都算進首次載入；以 / 開頭的資產路徑要擋下並說明原因。
# 封閉：假的 dist 放在 mktemp 的暫存目錄，不碰工作中的 repo。
set -uo pipefail
fail() { echo "check-bundle-size.test 失敗：$1"; exit 1; }
root=$(cd "$(dirname "$0")/.." && pwd) || exit 1
tmp=$(mktemp -d) || exit 1
trap 'rm -r "$tmp"' EXIT
# 和 Makefile 的 web-build-check 一樣，用前端套件宣告的 Node 版本執行。
read -ra pnpm <<<"${PNPM:-corepack pnpm}"
run() { "${pnpm[@]}" -C "$root/games/memory-rush/web" exec node "$root/scripts/check-bundle-size.mjs" "$@"; }

for d in rel abs; do
  mkdir -p "$tmp/$d/assets"
  echo 'export const a = 1;' >"$tmp/$d/assets/a.js"
  echo 'export const b = 2;' >"$tmp/$d/assets/b.js"
done
cat >"$tmp/rel/index.html" <<'HTML'
<script type="module" crossorigin src="./assets/a.js"></script>
<link rel="modulepreload" crossorigin href="./assets/b.js">
HTML
cat >"$tmp/abs/index.html" <<'HTML'
<script type="module" crossorigin src="/assets/a.js"></script>
<link rel="modulepreload" crossorigin href="/assets/b.js">
HTML
mkdir -p "$tmp/none" && echo '<p>沒有腳本</p>' >"$tmp/none/index.html"

out=$(run "$tmp/rel" --json 2>&1) || fail "相對路徑的首頁應該量得出來：$out"
[[ $out == *'"file":"assets/a.js"'* && $out == *'"file":"assets/b.js"'* ]] ||
  fail "module script 與 modulepreload 都要算進首次載入：$out"
out=$(run "$tmp/rel" 2>&1) || fail "相對路徑、小於預算時應該通過：$out"

out=$(run "$tmp/abs" 2>&1) && fail "以 / 開頭的資產路徑應該失敗：$out"
[[ $out == *"以 / 開頭"* ]] || fail "失敗訊息要說明是以 / 開頭的資產路徑：$out"
out=$(run "$tmp/abs" --json 2>&1) && fail "--json 也要擋以 / 開頭的資產路徑：$out"

out=$(run "$tmp/none" 2>&1) && fail "沒有 module script 應該失敗：$out"
echo "check-bundle-size.test：通過"
