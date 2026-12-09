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
# 先進到前端目錄，不用 pnpm 的 -C：corepack 從目前目錄往上找 packageManager 決定 pnpm 版本，找不到就用最新版（lessons L-705）。
run() { (cd "$root/games/memory-rush/web" && "${pnpm[@]}" exec node "$root/scripts/check-bundle-size.mjs" "$@"); }

# 假的 pnpm 照 corepack 的方式往上找：從 repo 外面呼叫 run，也要找到 repo 的 package.json。
cat >"$tmp/fake-pnpm" <<'SH'
#!/usr/bin/env bash
d=$PWD
until grep -qs '"packageManager"' "$d/package.json"; do [[ -n $d ]] || exit 1; d=${d%/*}; done
echo "$d/package.json"
SH
chmod +x "$tmp/fake-pnpm" || exit 1
found=$(cd "$tmp" && pnpm=("$tmp/fake-pnpm") && run) || fail "從 repo 外面呼叫時，往上找不到鎖 pnpm 版本的 package.json"
[[ $found -ef $root/package.json ]] || fail "pnpm 的版本要照 repo 的 package.json，實際找到 $found"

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
