#!/usr/bin/env bash
# shellcheck disable=SC2015 # 「條件 && ok || no」：ok 只印一行、一定成功，不會兩個都跑
# web-lobby/render.sh 的回歸測試。大廳是遊戲選單（清單選一款，選中的那款是大主視覺，lobby-link.md、art-direction.md §9）：
# 列出這個環境放的每一款、沒上架的標「預覽版」、每款的「開始」連到該款的網址；後台（營運後台、GM 後台）只列這個環境部署了的，是「開啟」連到 /<後台>/；
# 每款的錨點 id 是款式 id（遊戲回大廳的 /#<遊戲 id> 對得到）；主視覺與道具小圖內嵌成 WebP（data:），不是 WebP、超過上限、頁面引用別的網址都擋下；
# 選取、整個大展示都點得到、手機橫拿頁尾不蓋住「開始」、進場表演從遊戲回來與減少動態時不播，這幾條從樣板的 CSS 檢查（瀏覽器裡的行為另有截圖驗證）；
# 目錄寫錯都擋下；目錄文字的大括號照 HTML 跳脫，樣板寫出 Caddy 會換掉的字樣（{file.…}、{path}、{$VAR}、\{）擋下。用法：web-lobby/render.test.sh（只在暫存目錄裡寫檔）。
set -uo pipefail
here=$(cd "$(dirname "$0")" && pwd)
tmp=$(mktemp -d)
trap 'rm -rf "$tmp"' EXIT
fail=0
ok() { echo "通過    $1"; }
no() { echo "未通過  $1"; fail=1; }

# render <輸出檔> <上架的遊戲> <遊戲…>：用 $catalog、$template（空的就是真的目錄與樣板）產生，結束碼原樣回傳。
# 真的目錄用真的圖（web-lobby/img/），測試用的目錄用 $tmp/img 的測試圖
catalog='' template=''
render() {
  local to=$1 imgs=$here/img
  shift
  [[ -z "$catalog" ]] || imgs=$tmp/img
  LOBBY_CATALOG=${catalog:-$here/catalog.json} LOBBY_TEMPLATE=${template:-$here/lobby.html} LOBBY_IMAGES=$imgs "$here/render.sh" "$@" >"$to" 2>"$to.err"
}
# 測試用的圖：w.webp、t.webp 是真的主視覺，p.webp、q.webp 是真的道具小圖；fake.webp 不是 WebP；
# mid<N>.webp 剛好是每張的上限 40,000 B（湊合計上限用，檔名不同才各算一次）、big.webp 多 1 B
mkdir -p "$tmp/img"
cp "$here/img/key-memory-rush-wide.webp" "$tmp/img/w.webp"
cp "$here/img/key-memory-rush-tall.webp" "$tmp/img/t.webp"
cp "$here/img/prop-chip.webp" "$tmp/img/p.webp"
cp "$here/img/prop-star.webp" "$tmp/img/q.webp"
printf 'not an image' >"$tmp/img/fake.webp"
for i in 1 2 3 4 5 6; do { printf 'RIFF\0\0\0\0WEBP'; head -c 39988 /dev/zero; } >"$tmp/img/mid$i.webp"; done
{ printf 'RIFF\0\0\0\0WEBP'; head -c 39989 /dev/zero; } >"$tmp/img/big.webp"
# card <頁面> <款式 id>：印出那款的大展示（從 lobby-card-<id> 到 </article>）
card() { awk -v id="$2" 'index($0, "data-testid=\"lobby-card-" id "\"") { on = 1 } on { print } on && /<\/article>/ { exit }' "$1"; }
# item <頁面> <款式 id>：印出清單裡那一款的整格（從它的選項 pick-<id> 到 </li>）
item() { awk -v id="$2" 'index($0, "id=\"pick-" id "\"") { on = 1 } on { print } on && /<\/li>/ { exit }' "$1"; }
# tool <頁面> <後台 id>：印出那一格後台（從 lobby-tool-<id> 到 </li>）
tool() { awk -v id="$2" 'index($0, "data-testid=\"lobby-tool-" id "\"") { on = 1 } on { print } on && /<\/li>/ { exit }' "$1"; }
# start_href <頁面> <款式 id>：「開始」連到哪裡（L6 用同一個寫法讀）
start_href() { sed -nE "s/.*data-testid=\"lobby-start-$2\" href=\"([^\"]*)\".*/\\1/p" "$1"; }
# css_rules <檔>：每條 CSS 規則印成一行「選擇器<tab>宣告」（@media 裡的也拆出來；@keyframes 的各段落也會印，選擇器是 0%、to…）
css_rules() {
  awk 'BEGIN { RS = "}" } {
    i = 0; for (j = length($0); j > 0; j--) if (substr($0, j, 1) == "{") { i = j; break }
    if (!i) next
    sel = substr($0, 1, i - 1); body = substr($0, i + 1)
    k = 0; for (j = length(sel); j > 0; j--) if (substr(sel, j, 1) == "{") { k = j; break }
    if (k) sel = substr(sel, k + 1)
    sub(/.*\*\//, "", sel)
    gsub(/[\t\n]+/, " ", sel); gsub(/[\t\n]+/, " ", body); gsub(/^ +| +$/, "", sel)
    print sel "\t" body
  }' "$1"
}
# media <檔> <@media 開頭那行>：印出那一段 @media（樣板裡 @media 的結尾大括號自成一行、在行首）
media() { awk -v m="$2" 'index($0, m) == 1 { on = 1 } on { print } on && /^\}$/ { exit }' "$1"; }

# 1. 預備環境：三款都放、都還沒上架
if render "$tmp/next.html" "" baccarat memory-rush slots; then
  grep -q 'data-testid="lobby"' "$tmp/next.html" && ok "頁面有 data-testid=lobby" || no "頁面沒有 data-testid=lobby"
  grep -q '<html lang="zh-Hant">' "$tmp/next.html" && ok "頁面語言是 zh-Hant" || no "頁面沒有 lang=zh-Hant"
  grep -qF '純積分，無儲值、無兌換' "$tmp/next.html" && ok "頁面有純積分聲明（B13）" || no "頁面沒有「純積分，無儲值、無兌換」"
  for g in memory-rush baccarat slots; do
    c=$(card "$tmp/next.html" "$g")
    if [[ -z "$c" ]]; then no "沒有 $g 的大展示"; continue; fi
    [[ "$(start_href "$tmp/next.html" "$g")" == "/$g/" ]] && ok "$g：「開始」連到 /$g/（遊戲網址照舊）" || no "$g：「開始」連到「$(start_href "$tmp/next.html" "$g")」"
    grep -q "data-testid=\"lobby-unlisted-$g\"" <<<"$c" && grep -q '預覽版' <<<"$c" && ok "$g：標預覽版" || no "$g：沒標預覽版"
    grep -q "<h2 id=\"name-$g\">" <<<"$c" && grep -q 'class="blurb"' <<<"$c" && ok "$g：有名稱與一句話介紹" || no "$g：缺名稱或介紹"
    # 選單：清單那一格是選項（radio）加標籤，選項、標籤、大展示同在一格裡，CSS 才能不靠逐款的規則就切換（lobby-link.md 大廳端）
    it=$(item "$tmp/next.html" "$g")
    grep -qF "<input class=\"pick\" type=\"radio\" name=\"pick\" id=\"pick-$g\">" <<<"$it" && ok "$g：清單有選項 pick-$g（沒預先勾選：伺服器不知道網址的 #款式）" || no "$g：清單沒有選項 pick-$g，或預先勾選了"
    grep -qF "for=\"pick-$g\" data-testid=\"lobby-pick-$g\"" <<<"$it" && ok "$g：標籤點得到選項（lobby-pick-$g）" || no "$g：沒有標籤 lobby-pick-$g"
    grep -qF "<article class=\"show g-$g\" id=\"$g\" data-testid=\"lobby-card-$g\"" <<<"$it" && ok "$g：大展示在同一格、id 是 $g（遊戲的「‹ 大廳」連到 /#$g 對得到）" || no "$g：大展示不在選項那一格，或 id 不是 $g"
    grep -qF 'class="just"' <<<"$it" && grep -qF '剛剛玩的' <<<"$it" && ok "$g：有「剛剛玩的」角標（只在 /#$g 回來時顯示）" || no "$g：沒有「剛剛玩的」角標"
    # 主視覺：每款一組 CSS 變數，圖都內嵌成 WebP
    rule=$(grep -E "^\.g-$g \{ " "$tmp/next.html")
    wide=$(sed -nE 's/.*--wide: var\(--img-([a-z0-9-]+)\);.*/\1/p' <<<"$rule")
    tall=$(sed -nE 's/.*--tall: var\(--img-([a-z0-9-]+)\);.*/\1/p' <<<"$rule")
    [[ -n "$wide" && -n "$tall" ]] && grep -qE -- "--accent: #[0-9A-F]{6};" <<<"$rule" && ok "$g：有寬、直兩張主視覺與主題色" || no "$g：.g-$g 缺 --wide、--tall 或 --accent（目前「$rule」）"
    for f in "$wide" "$tall"; do
      [[ -n "$f" ]] || continue
      grep -qF -- "--img-$f: url(\"data:image/webp;base64,UklGR" "$tmp/next.html" && ok "$g：$f 內嵌成 WebP" || no "$g：$f 沒有內嵌成 WebP"
    done
  done
  order=$(sed -nE 's/.*data-testid="lobby-card-([a-z0-9-]+)".*/\1/p' "$tmp/next.html" | tr '\n' ' ')
  [[ "$order" == "memory-rush baccarat slots " ]] && ok "照目錄的順序排（$order）" || no "順序是「$order」，要照目錄 memory-rush baccarat slots"
  if grep -nE '<input[^>]* checked' "$tmp/next.html"; then no "有預先勾選的選項（上面幾行）：預設那款由 CSS 決定（網址 #款式 那款，沒有就第一款）"; else ok "沒有預先勾選的選項"; fi
  # 進場表演：主視覺像轉盤輪一圈停在第一款（每款都露臉），只在有兩款以上時有
  reel=$(grep -E 'class="reel in"' "$tmp/next.html")
  panels=$(grep -oE 'class="g-[a-z0-9-]+"' <<<"$reel" | sed -E 's/class="g-(.*)"/\1/' | tr '\n' ' ')
  [[ "$panels" == "memory-rush baccarat slots memory-rush " ]] && grep -qF 'style="--n:3"' <<<"$reel" && ok "進場轉一圈：每款露臉、停在第一款（$panels）" || no "進場的轉盤要是第一款、其他各款、再回第一款，轉 3 格（目前「$panels」「$reel」）"
  # 轉盤在第一款的圖框裡（字與「開始」底下）：轉動時看到的名稱與按鈕就是點下去會進的那款（ux 審查 2026-12-10：轉盤蓋住整塊時點到的不是看到的）
  [[ "$(grep -c 'class="reel' "$tmp/next.html")" == 1 ]] && item "$tmp/next.html" memory-rush | grep -qE '<div class="frame" aria-hidden="true"><div class="art"></div><div class="reel in"' &&
    ok "轉盤只有一個，在第一款的圖框裡" || no "轉盤要只有一個、放在第一款大展示的圖框裡（.art 後面）"
  [[ "$(grep -c 'class="tile g-[a-z0-9-]* in"' "$tmp/next.html")" == 3 ]] && ok "清單三格都依序滑入（class in）" || no "清單的格子沒有都帶 in（依序滑入）"
  grep -q 'data-testid="lobby-unlisted-note"' "$tmp/next.html" && ok "有預覽版的說明" || no "有預覽版的大展示，卻沒有說明"
  grep -q 'data-testid="lobby-unlisted-bar-note"' "$tmp/next.html" && ok "頂列也有預覽版的說明（手機橫向標題區收起時看得到）" || no "頂列沒有預覽版的說明"
  # 說明講的是「還沒正式推出、可以先玩」（擁有者 2026-12-09 定的用字），不是環境的名字
  for t in note bar-note; do
    s=$(grep -oE "data-testid=\"lobby-unlisted-$t\"[^<]*(<b>[^<]*</b>[^<]*)?" "$tmp/next.html")
    grep -q '預覽版' <<<"$s" && grep -q '還沒正式推出' <<<"$s" && grep -q '可以先玩' <<<"$s" &&
      ok "$t 說明預覽版是還沒正式推出、可以先玩" || no "$t 的說明要講預覽版是還沒正式推出、可以先玩（目前「$s」）"
  done
  if grep -n '__LOBBY_' "$tmp/next.html"; then no "頁面留下沒換掉的佔位（上面幾行）"; else ok "範本的佔位都換掉了"; fi
  # 後台只列這個環境真的部署了的（協調線 2026-12-09 拍板）：三款都沒有平台服務，後台區整個不出現、也沒有「建置中」
  if grep -qE 'data-testid="lobby-(tools|tool-[a-z0-9-]+)"' "$tmp/next.html"; then no "沒部署任何後台，頁面卻有後台區或後台格"; else ok "沒部署後台時不出現後台區"; fi
  if grep -qE '建置中|lobby-building-' "$tmp/next.html"; then no "頁面還有「建置中」（沒部署的後台不列）"; else ok "沒有「建置中」"; fi
  if grep -qE 'href="/(ops|gm)(/|")' "$tmp/next.html"; then no "沒部署的後台有連結"; else ok "沒部署的後台不連過去"; fi
  # 不能被 Caddy 換掉：站台設定把整頁寫在 respond 裡，{path} 這類字樣會被換成請求的值、{$VAR} 換成環境變數、\{ 的反斜線被吃掉
  if grep -nE '\{[^[:space:]]|\\[{}]' "$tmp/next.html"; then no "產生的頁面有會被 Caddy 換掉的字樣（上面幾行）"; else ok "產生的頁面沒有 Caddy 佔位的字樣"; fi
  if grep -nE '<(script|link|img|iframe|object|embed)[ >]' "$tmp/next.html"; then no "頁面載入了腳本或外部資源（上面幾行）"; else ok "頁面不用腳本、不載入外部樣式與圖片元素（CSP 是 default-src 'none'）"; fi
  # CSP 只放行 img-src data:：頁面上每個 url( 都要是內嵌的 WebP
  if grep -oE 'url\([^)]{0,30}' "$tmp/next.html" | grep -vF 'url("data:image/webp;base64,'; then no "頁面有內嵌圖以外的網址（上面幾行）"; else ok "頁面上的圖都是內嵌的 WebP（CSP img-src data:）"; fi
  size=$(($(wc -c <"$tmp/next.html")))
  ((size <= 320000)) && ok "整頁 $size B ≤ 320,000 B（圖合計上限 200,000 B 的 base64 加上頁面本身）" || no "整頁 $size B，超過 320,000 B"
else
  no "三款產生不出來：$(cat "$tmp/next.html.err")"
fi

# 1b. 樣板的版面不變量（ux 審查擋過的兩件與進場表演的條件），寫成可以 grep 的形狀
tpl=$here/lobby.html
css_rules "$tpl" >"$tmp/rules.tsv"
# 選取：點了的那款；沒點過時是網址 #款式 那款（從遊戲回來）；都沒有時是第一款。其他的不顯示
for want in '.show	 display: none;' '.pick:checked ~ .show	' '.menu:not(:has(.pick:checked)) .show:target' '.menu:not(:has(.pick:checked, .show:target)) li:first-child .show'; do
  grep -qF -- "$want" "$tmp/rules.tsv" && ok "選取規則有「${want%%	*}」" || no "樣板缺選取規則「${want%%	*}」"
done
# 整個大展示都點得到：「開始」的 ::after 蓋滿大展示，所以「開始」本身不能有 transform、filter 這類會讓它自己變成定位容器的屬性
# （手指按下時 :active 套上 translateY，蓋板縮成按鈕大小、放開時落在別的元素上，點封面就不會進遊戲：ux 審查 2026-12-10）
cb='(^|[; ])(transform|translate|scale|rotate|filter|backdrop-filter|perspective|contain|will-change|position|container-type) *:'
bad_btn=$(awk -F '\t' -v cb="$cb" '{ n = split($1, s, ","); for (i = 1; i <= n; i++) if (s[i] ~ /\.btn(:[a-z-]+)*[ ]*$/ && $2 ~ cb) { print $1; break } }' "$tmp/rules.tsv")
[[ -z "$bad_btn" ]] && ok "「開始」與「開啟」本身沒有會改變定位容器的屬性（整格都點得到）" || no "「開始」或「開啟」的規則有 transform／filter／position 這類屬性：$bad_btn"
grep -qE '^\.btn::after	.*position: absolute; inset: 0;' "$tmp/rules.tsv" && ok "「開始」的點擊範圍（::after）蓋滿整格" || no "「開始」沒有蓋滿整格的 ::after"
n_anim=0
while read -r k; do
  n_anim=$((n_anim + 1))
  kf=$(grep -E "^@keyframes $k " "$tpl")
  [[ -n "$kf" ]] && ! grep -qE "(transform|translate|scale|rotate|filter) *:" <<<"$kf" && ok "「開始」的動畫 $k 只動陰影與顏色" || no "「開始」的動畫 $k 要寫成一行、不能動 transform／filter（目前「$kf」）"
done < <(awk -F '\t' '$1 ~ /\.btn/ { while (match($2, /animation: [a-z-]+/)) { print substr($2, RSTART + 11, RLENGTH - 11); $2 = substr($2, RSTART + RLENGTH) } }' "$tmp/rules.tsv" | sort -u)
((n_anim)) && ok "找到「開始」的動畫 $n_anim 個（上面逐一檢查）" || no "找不到「開始」的動畫：檢查的寫法失效，上面的動畫檢查等於沒跑"
# 視窗矮（高 ≤ 600）時頁尾不固定在視窗底，不分版面（固定時蓋住大展示右下的「開始」：ux 審查 2026-12-10，手機橫拿與電腦版高 481–512 各擋過一次）
media "$tpl" '@media (max-height: 600px) {' | grep -qE '^ *footer \{[^}]*position: (static|relative);' && ok "視窗高 ≤ 600 時頁尾跟著頁面捲，不蓋住「開始」" || no "要有一段 @media (max-height: 600px) 把 footer 改成 position: relative"
# 焦點框一律用 outline：選中的光暈、「開始」的呼吸光都在 box-shadow，焦點框也寫在 box-shadow 時會被動畫或更優先的規則蓋掉（ux 審查 2026-12-10 擋交付）
n_focus=0 bad_focus=''
while IFS=$'\t' read -r sel body; do
  n_focus=$((n_focus + 1))
  grep -qE '(^|[; ])outline(-offset)?: ' <<<"$body" && ! grep -qE 'outline: *(none|0)' <<<"$body" || bad_focus+="$sel；"
  ! grep -qE '(^|[; ])box-shadow:' <<<"$body" || bad_focus+="$sel（用了 box-shadow）；"
done < <(awk -F '\t' '$1 ~ /:focus-visible/' "$tmp/rules.tsv")
((n_focus >= 3)) && [[ -z "$bad_focus" ]] && ok "焦點框都用 outline（$n_focus 條規則），不和光暈、呼吸光搶 box-shadow" || no "焦點框要用 outline、不能用 box-shadow 或 outline: none（找到 $n_focus 條；不合：$bad_focus）"
# 進場表演：從遊戲回來（網址帶 #款式）不播；減少動態時一律不播（只看到終態）
grep -qF 'body:has(:target) .in	 animation: none;' "$tmp/rules.tsv" && ok "從遊戲回來（/#款式）不播進場表演" || no "缺「body:has(:target) .in { animation: none; }」"
# 轉盤在第一款的大展示裡，大展示被切走再切回時動畫會重播：點過任何一款後轉盤就拿掉
grep -qF '.menu:has(.pick:checked) .reel	 display: none;' "$tmp/rules.tsv" && ok "點過任何一款後轉盤不再播（切回第一款不重播）" || no "缺「.menu:has(.pick:checked) .reel { display: none; }」：切回第一款時轉盤會重播"
media "$tpl" '@media (prefers-reduced-motion: reduce)' | grep -qF 'animation: none !important;' && ok "減少動態時所有動畫關掉" || no "prefers-reduced-motion 的 @media 要把動畫全關"
# 進場的轉盤平常是看不見的（動畫用 backwards 只在播的時候露出），所以不播、播完、減少動態都直接是終態，也不擋點擊
grep -qE '^\.reel	.*pointer-events: none;.*visibility: hidden;' "$tmp/rules.tsv" && ok "轉盤平常隱藏、不擋點擊" || no ".reel 要 pointer-events: none 且平常 visibility: hidden"
# 每款的圖與主題色（--wide、--tall、--p1、--p2、--accent）只在帶 g-款式 的那一層（清單格、大展示、轉盤的一格）才有值。
# 拿它們組新變數（--art: var(--tall)）要宣告在那一層或更裡面：宣告在上層（.menu、:root）時那裡還沒有值，新變數整個失效、大圖不見（2026-12-10 截圖抓到）
per='--[a-z0-9-]+: *var[(]--(wide|tall|p1|p2|accent)[)]'  # [(] 而不是 \(：awk -v 會吃掉反斜線
bad_var=$(awk -F '\t' -v per="$per" '$2 ~ per { n = split($1, s, ","); for (i = 1; i <= n; i++) { sub(/^ +/, "", s[i]); if (s[i] !~ /(\.(show|tile|thumb|prop|p[12]|art|frame|info)|\.strip i)(:[a-z-]+(\([^)]*\))?)*$/) { print $1; break } } }' "$tmp/rules.tsv")
n_per=$(awk -F '\t' -v per="$per" '$2 ~ per' "$tmp/rules.tsv" | wc -l)
((n_per > 0)) && ok "找到用每款變數組圖的規則 $((n_per)) 條（上面逐一檢查）" || no "找不到用每款變數組圖的規則：檢查的寫法失效（awk -v 會吃掉反斜線），上面那條等於沒跑"
[[ -z "$bad_var" ]] && ok "用到每款圖與主題色的變數都宣告在帶 g-款式 的那一層以內" || no "這些規則在上層拿每款的變數組新變數（那一層還沒有值，整個變數失效）：$bad_var"

# 2. 上架了的那款不標預覽版
if render "$tmp/mixed.html" "memory-rush" baccarat memory-rush slots; then
  if card "$tmp/mixed.html" memory-rush | grep -q '預覽版'; then no "上架了的 memory-rush 還標預覽版"; else ok "上架了的不標預覽版"; fi
  card "$tmp/mixed.html" slots | grep -q '預覽版' && ok "沒上架的照樣標" || no "沒上架的 slots 沒標"
else
  no "上架一款時產生不出來：$(cat "$tmp/mixed.html.err")"
fi

# 3. 正式環境：只放上架的，不出現預覽版與別款；只有一款時沒有進場的轉盤
if render "$tmp/prod.html" "memory-rush" memory-rush; then
  if grep -qE '預覽版|lobby-card-(baccarat|slots)' "$tmp/prod.html"; then no "正式環境出現預覽版或沒放的遊戲"; else ok "正式環境只有上架的、沒有預覽版"; fi
  [[ "$(start_href "$tmp/prod.html" memory-rush)" == /memory-rush/ ]] && ok "正式環境的搶記憶體連到 /memory-rush/" || no "正式環境的搶記憶體連結不對"
  grep -q 'data-testid="lobby-tools"' "$tmp/prod.html" && no "正式環境沒部署後台，卻有後台區" || ok "正式環境沒部署後台時不列後台"
  grep -q 'class="reel' "$tmp/prod.html" && no "只有一款卻有進場的轉盤" || ok "只有一款時不轉"
  grep -qF -- '--img-key-baccarat-wide:' "$tmp/prod.html" && no "沒放的百家樂的圖也內嵌了" || ok "只內嵌放了的那款的圖"
else
  no "只放搶記憶體時產生不出來：$(cat "$tmp/prod.html.err")"
fi

# 3b. 這個環境部署了的後台（平台服務，例如 GM 後台）：那一格是「開啟」連到 /<後台>/，排在遊戲清單後面；沒部署的整格不列
# open_href <頁面> <後台 id>：「開啟」連到哪裡（check.sh 用同一個寫法讀）
open_href() { sed -nE "s/.*data-testid=\"lobby-open-$2\" href=\"([^\"]*)\".*/\\1/p" "$1"; }
if render "$tmp/live.html" "" baccarat memory-rush slots gm; then
  tl=$(tool "$tmp/live.html" gm)
  [[ "$(open_href "$tmp/live.html" gm)" == /gm/ ]] && ok "部署了的後台 gm：「開啟」連到 /gm/" || no "部署了的後台 gm：「開啟」連到「$(open_href "$tmp/live.html" gm)」"
  grep -q '<h3>' <<<"$tl" && grep -q '<p>' <<<"$tl" && ok "後台 gm：有名稱與一句話介紹" || no "後台 gm：缺名稱或介紹"
  grep -q 'aria-label="開啟GM 後台"' <<<"$tl" && ok "「開啟」帶後台名稱給讀屏" || no "「開啟」沒帶後台名稱"
  if grep -qE '建置中|lobby-building-' "$tmp/live.html"; then no "頁面還有「建置中」"; else ok "沒有「建置中」"; fi
  [[ -z "$(tool "$tmp/live.html" ops)" ]] && ok "沒部署的營運後台整格不列" || no "沒部署的營運後台還列著"
  if grep -qE 'href="/ops(/|")' "$tmp/live.html"; then no "沒部署的後台 ops 有連結"; else ok "沒部署的後台不連過去"; fi
  grep -qE 'lobby-(card|pick)-gm' "$tmp/live.html" && no "後台被當成遊戲" || ok "後台不出現在遊戲清單"
  tools_at=$(grep -n 'data-testid="lobby-tools"' "$tmp/live.html" | cut -d: -f1)
  last_card=$(grep -n 'data-testid="lobby-card-' "$tmp/live.html" | tail -n 1 | cut -d: -f1)
  [[ -n "$tools_at" && -n "$last_card" ]] && ((tools_at > last_card)) && ok "後台排在遊戲清單後面" || no "後台區（第 ${tools_at:-?} 行）要在最後一款（第 ${last_card:-?} 行）後面"
else
  no "部署了 GM 後台時產生不出來：$(cat "$tmp/live.html.err")"
fi

# 4. 目錄寫錯的各種情況：擋下、訊息說得出原因
# bad <名稱> <訊息要含> <目錄 JSON> <render.sh 參數…>
bad() {
  local name=$1 want=$2
  printf '%s' "$3" >"$tmp/bad.json"
  shift 3
  if catalog=$tmp/bad.json render "$tmp/bad.html" "$@"; then
    no "「$name」沒被擋下"
  elif grep -qF -- "$want" "$tmp/bad.html.err"; then
    ok "擋下「$name」"
  else
    no "「$name」的訊息要含「$want」：$(cat "$tmp/bad.html.err")"
  fi
}
# e <id> [名稱] [介紹] [其他欄位]：一筆目錄。其他欄位可以再給一次 wide、tall、accent 蓋掉預設（jq 取同名鍵的最後一個）
e() { printf '{"id":"%s","name":"%s","kind":"類型","blurb":"%s","accent":"#3B9EFF","wide":"w.webp","tall":"t.webp"%s}' "$1" "${2:-名稱}" "${3:-一句話}" "${4-}"; }
bad "沒給遊戲" "用法" "{\"games\":[$(e memory-rush)]}" ""
bad "放了目錄裡沒有的遊戲" "slots" "{\"games\":[$(e memory-rush)]}" "" memory-rush slots
bad "遊戲名稱不合法" "遊戲名稱" "{\"games\":[$(e memory-rush)]}" "" "../x"
bad "上架清單的名稱不合法" "遊戲名稱" "{\"games\":[$(e memory-rush)]}" "a;b" memory-rush
bad "目錄不是 JSON" "讀不懂" "{" "" memory-rush
bad "games 不是陣列" "陣列" '{"games":{}}' "" memory-rush
bad "少了介紹" "blurb" '{"games":[{"id":"memory-rush","name":"x","kind":"y","accent":"#3B9EFF","wide":"w.webp","tall":"t.webp"}]}' "" memory-rush
bad "款式 id 重複" "兩次" "{\"games\":[$(e memory-rush),$(e memory-rush)]}" "" memory-rush
bad "網址不在遊戲底下" "/memory-rush/" "{\"games\":[$(e memory-rush x y ',"path":"/slots/"')]}" "" memory-rush
bad "網址帶引號" "/memory-rush/" "{\"games\":[$(e memory-rush x y ',"path":"/memory-rush/\"x"')]}" "" memory-rush
bad "少了寬的主視覺" "wide" '{"games":[{"id":"memory-rush","name":"x","kind":"y","blurb":"z","accent":"#3B9EFF","tall":"t.webp"}]}' "" memory-rush
bad "少了直的主視覺" "tall" '{"games":[{"id":"memory-rush","name":"x","kind":"y","blurb":"z","accent":"#3B9EFF","wide":"w.webp"}]}' "" memory-rush
bad "主題色不是 #RRGGBB" "accent" "{\"games\":[$(e memory-rush x y ',"accent":"red; background: url(x)"')]}" "" memory-rush
bad "沒有的主視覺檔" "不存在" "{\"games\":[$(e memory-rush x y ',"wide":"nope.webp"')]}" "" memory-rush
bad "主視覺不是 .webp 檔名" "要是 web-lobby/img/ 底下的 .webp" "{\"games\":[$(e memory-rush x y ',"tall":"t.png"')]}" "" memory-rush
bad "主視覺檔名往上層走" "要是 web-lobby/img/ 底下的 .webp" "{\"games\":[$(e memory-rush x y ',"wide":"../catalog.webp"')]}" "" memory-rush
bad "主視覺內容不是 WebP" "不是 WebP" "{\"games\":[$(e memory-rush x y ',"wide":"fake.webp"')]}" "" memory-rush
bad "主視覺超過每張上限" "超過每張" "{\"games\":[$(e memory-rush x y ',"tall":"big.webp"')]}" "" memory-rush
m() { e "$1" x y ",\"game\":\"memory-rush\",\"wide\":\"mid$2.webp\""; }
bad "內嵌的圖合計超過上限" "合計超過" "{\"games\":[$(m memory-rush 1),$(m mr2 2),$(m mr3 3),$(m mr4 4),$(m mr5 5),$(m mr6 6)]}" "" memory-rush
bad "道具小圖不是陣列" "props" "{\"games\":[$(e memory-rush x y ',"props":"p.webp"')]}" "" memory-rush
bad "道具小圖超過兩張" "props" "{\"games\":[$(e memory-rush x y ',"props":["p.webp","q.webp","p.webp"]')]}" "" memory-rush
bad "道具小圖檔不存在" "不存在" "{\"games\":[$(e memory-rush x y ',"props":["nope.webp"]')]}" "" memory-rush
bad "文字有反斜線" "反斜線" "{\"games\":[$(e memory-rush x 'a\\\\{b')]}" "" memory-rush
bad "文字有換行" "換行" "{\"games\":[$(e memory-rush x 'a\nb')]}" "" memory-rush
# t <id> [名稱] [介紹]：一筆後台
t() { printf '{"id":"%s","name":"%s","kind":"類型","blurb":"%s"}' "$1" "${2:-後台}" "${3:-一句話}"; }
bad "backoffice 不是陣列" "backoffice 要是陣列" "{\"games\":[$(e memory-rush)],\"backoffice\":{}}" "" memory-rush
bad "後台少了介紹" "blurb" "{\"games\":[$(e memory-rush)],\"backoffice\":[{\"id\":\"ops\",\"name\":\"x\",\"kind\":\"y\"}]}" "" memory-rush
bad "後台 id 不合法" "後台 id" "{\"games\":[$(e memory-rush)],\"backoffice\":[$(t Ops)]}" "" memory-rush
bad "後台 id 重複" "兩次" "{\"games\":[$(e memory-rush)],\"backoffice\":[$(t ops),$(t ops)]}" "" memory-rush
bad "後台和遊戲同名" "同名" "{\"games\":[$(e memory-rush)],\"backoffice\":[$(t memory-rush)]}" "" memory-rush
bad "後台和第二款的遊戲同名" "同名" "{\"games\":[$(e memory-rush),$(e neon-quarry x y ',"game":"slots"')],\"backoffice\":[$(t slots)]}" "" memory-rush
bad "款式 id 和後台區標題的 id 同名" "重複的 id" "{\"games\":[$(e tools-h x y ',"game":"memory-rush"')],\"backoffice\":[$(t ops)]}" "" memory-rush ops

# 5. 文字照 HTML 跳脫；同一款可以有第二筆（老虎機第二款），沒放的遊戲不出現；同一張圖給兩筆用只內嵌一次；道具小圖照目錄放
catalog=$tmp/esc.json
printf '%s' "{\"games\":[$(e memory-rush '<b>搶</b>' 'A & B \"C\"' ',"props":["p.webp","q.webp"]'),$(e slots '霓虹果園'),$(e neon-quarry '霓虹礦坑' x ',"game":"slots","path":"/slots/?title=neon-quarry&x=1"')]}" >"$catalog"
if render "$tmp/esc.html" "" memory-rush slots; then
  grep -qF '&lt;b&gt;搶&lt;/b&gt;' "$tmp/esc.html" && ! grep -qF '<b>搶' "$tmp/esc.html" && ok "名稱照 HTML 跳脫" || no "名稱沒跳脫"
  grep -qF 'A &amp; B &quot;C&quot;' "$tmp/esc.html" && ok "介紹照 HTML 跳脫" || no "介紹沒跳脫"
  [[ "$(start_href "$tmp/esc.html" neon-quarry)" == '/slots/?title=neon-quarry&amp;x=1' ]] && ok "同一款的第二筆有自己的網址" || no "第二筆的網址是「$(start_href "$tmp/esc.html" neon-quarry)」"
  card "$tmp/esc.html" neon-quarry | grep -q 'lobby-unlisted-neon-quarry' && ok "第二筆跟著它的遊戲標預覽版" || no "第二筆沒標預覽版"
  [[ "$(grep -c -- '--img-w: url(' "$tmp/esc.html")" == 1 ]] && ok "三筆共用的主視覺只內嵌一次" || no "共用的主視覺內嵌了 $(grep -c -- '--img-w: url(' "$tmp/esc.html") 次"
  grep -qE -- '^\.g-memory-rush \{ .*--p1: var\(--img-p\); --p2: var\(--img-q\);' "$tmp/esc.html" && [[ "$(card "$tmp/esc.html" memory-rush | grep -c 'class="prop p[12]"')" == 2 ]] &&
    ok "道具小圖照目錄放兩張" || no "搶記憶體的兩張道具小圖沒放上去"
  card "$tmp/esc.html" slots | grep -q 'class="prop' && no "目錄沒給道具小圖，卻有道具" || ok "目錄沒給道具小圖時不放"
else
  no "跳脫與第二筆的目錄產生不出來：$(cat "$tmp/esc.html.err")"
fi
if render "$tmp/solo.html" "" memory-rush; then
  grep -qE 'lobby-card-(slots|neon-quarry)' "$tmp/solo.html" && no "沒放的老虎機出現在大廳" || ok "沒放的遊戲不出現"
  grep -q 'data-testid="lobby-tools"' "$tmp/solo.html" && no "目錄沒有後台，頁面卻有後台區" || ok "目錄沒有後台時不出現後台區"
else
  no "只放搶記憶體時產生不出來：$(cat "$tmp/solo.html.err")"
fi
catalog=''

# 5b. 大括號：Caddy 把 respond 內文裡的 {…} 當佔位，{file./路徑} 會讀主機上的檔、{$VAR} 讀環境變數。
#     目錄的文字一律把 { } 跳脫成 &#123; &#125;（瀏覽器照樣顯示大括號）；整頁再擋「{ 後面緊接非空白」與「\{ \}」。
catalog=$tmp/brace.json
# shellcheck disable=SC2016 # 要的就是字面的 {$HOME}（Caddy 的環境變數寫法），不展開
printf '%s' "{\"games\":[$(e memory-rush '{path}' '{file./etc/hostname} 與 {$HOME}'),$(e slots '{http.request.uri}' '{>X-Real-IP}')],\"backoffice\":[$(t gm '{path}' '{file./etc/hostname}')]}" >"$catalog"
if render "$tmp/brace.html" "" memory-rush slots gm; then # gm 部署了：後台那一格的文字也要跳脫
  if grep -nE '\{[^[:space:]]|\\[{}]' "$tmp/brace.html"; then no "目錄文字的大括號沒跳脫（上面幾行）"; else ok "目錄文字的大括號都跳脫了，頁面沒有 Caddy 會換掉的字樣"; fi
  grep -qF '&#123;file./etc/hostname&#125;' "$tmp/brace.html" && ok "{file.…} 照字面顯示（&#123; &#125;）" || no "{file.…} 沒照字面顯示"
  # shellcheck disable=SC2016 # 字面的 $HOME
  grep -qF '&#123;$HOME&#125;' "$tmp/brace.html" && ok "{\$HOME} 照字面顯示" || no "{\$HOME} 沒照字面顯示"
else
  no "文字帶大括號的目錄產生不出來：$(cat "$tmp/brace.html.err")"
fi
catalog=''
# 樣板自己寫出佔位（例如之後改 lobby.html 時手滑）：整頁的檢查要擋下
# bad_tpl <名稱> <要塞進 <title> 的字> [訊息要含，預設「佔位」]
bad_tpl() {
  local want=${3:-佔位}
  sed "s#<title>Realtime Arcade#<title>$2#" "$here/lobby.html" >"$tmp/tpl.html"
  if template=$tmp/tpl.html render "$tmp/tpl.out" "" memory-rush; then
    no "樣板有「$1」沒被擋下"
  elif grep -qF "$want" "$tmp/tpl.out.err"; then
    ok "樣板有「$1」擋下"
  else
    no "樣板有「$1」的訊息要提到$want：$(cat "$tmp/tpl.out.err")"
  fi
}
bad_tpl '{file.…}（讀主機上的檔）' '{file./etc/hostname}'
bad_tpl '{http.request.uri}' '{http.request.uri}'
bad_tpl '{>標頭}' '{>X-Real-IP}'
# shellcheck disable=SC2016 # 要的就是字面的 {$HOME}
bad_tpl '{$VAR}' '{$HOME}'
bad_tpl '{path}' '{path}'
bad_tpl '反斜線加大括號' 'a\\{b'
# 樣板引用別的網址的圖：CSP 只放行 data:，瀏覽器會擋下，產生時就要擋
bad_tpl '外部網址的圖' 'url(https://example.com/x.png)' '內嵌圖以外'
bad_tpl '同源網址的圖' 'url(/x.png)' '內嵌圖以外'
bad_tpl '內嵌但不是 WebP 的圖' 'url("data:image/svg+xml,x")' '內嵌圖以外'

if ((fail)); then echo "render.test.sh：有失敗"; exit 1; fi
echo "render.test.sh：全部通過"
