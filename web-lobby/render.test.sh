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

# render <輸出檔> <上架的遊戲> <遊戲…>：用 $catalog、$template（空的就是真的目錄與樣板）與 $trial（試營運的遊戲，空的就是沒有）產生，
# 結束碼原樣回傳。真的目錄用真的圖（web-lobby/img/），測試用的目錄用 $tmp/img 的測試圖
catalog='' template='' trial=''
render() {
  local to=$1 rel=$2 imgs=$here/img
  shift 2
  [[ -z "$catalog" ]] || imgs=$tmp/img
  LOBBY_CATALOG=${catalog:-$here/catalog.json} LOBBY_TEMPLATE=${template:-$here/lobby.html} LOBBY_IMAGES=$imgs "$here/render.sh" "$rel" "$trial" "$@" >"$to" 2>"$to.err"
}
# 測試用的圖：w.webp、t.webp 是真的主視覺，p.webp、q.webp 是真的道具小圖；fake.webp 不是 WebP；
# mid<N>.webp 剛好是每張的上限 40,000 B（湊合計上限用，檔名不同才各算一次）、big.webp 多 1 B
mkdir -p "$tmp/img"
cp "$here/img/key-memory-rush-wide.webp" "$tmp/img/w.webp"
cp "$here/img/key-memory-rush-tall.webp" "$tmp/img/t.webp"
cp "$here/img/prop-chip.webp" "$tmp/img/p.webp"
cp "$here/img/prop-star.webp" "$tmp/img/q.webp"
printf 'not an image' >"$tmp/img/fake.webp"
for i in $(seq 11); do { printf 'RIFF\0\0\0\0WEBP'; head -c 39988 /dev/zero; } >"$tmp/img/mid$i.webp"; done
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

# 1. 預備環境：三款遊戲都放、都還沒上架（老虎機的五款各一筆，目錄共七筆）
# 玩家端驗算還在待補清單（百家樂 verify-panel、老虎機 history）時，大廳的任何一句介紹都不宣稱玩家可以自己驗算
# （百家樂規章狀態行「補齊前不對玩家宣稱可驗算」；協調線 2026-12-11）。兩列都刪掉之後這條自動不查
if grep -qE $'^(baccarat\tverify-panel|slots\thistory)\t' "$here/../scripts/conformance-pending.tsv"; then
  claims=$(jq -r '.. | strings' "$here/catalog.json" | grep -nE '驗算|重算|驗證|公平|挑選結果|不能挑') || true
  if [[ -n "$claims" ]]; then no "大廳目錄宣稱玩家可以驗算（驗算面板還在待補清單）：$claims"; else ok "大廳目錄沒有驗算、重算、公平這類宣稱（驗算面板還在待補清單）"; fi
fi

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
  # 三款遊戲都放時目錄的每一筆都列：順序、格數、轉盤都照目錄算，加一筆不用改這裡
  want=$(jq -r '.games[].id' "$here/catalog.json" | tr '\n' ' ')
  rows=$(jq '.games | length' "$here/catalog.json")
  order=$(sed -nE 's/.*data-testid="lobby-card-([a-z0-9-]+)".*/\1/p' "$tmp/next.html" | tr '\n' ' ')
  [[ "$order" == "$want" ]] && ok "照目錄的順序排（$order）" || no "順序是「$order」，要照目錄 $want"
  if grep -nE '<input[^>]* checked' "$tmp/next.html"; then no "有預先勾選的選項（上面幾行）：預設那款由 CSS 決定（網址 #款式 那款，沒有就第一款）"; else ok "沒有預先勾選的選項"; fi
  # 進場表演：主視覺像轉盤輪一圈停在第一款（每款都露臉），只在有兩款以上時有
  reel=$(grep -E 'class="reel in"' "$tmp/next.html")
  panels=$(grep -oE 'class="g-[a-z0-9-]+"' <<<"$reel" | sed -E 's/class="g-(.*)"/\1/' | tr '\n' ' ')
  [[ "$panels" == "${want}memory-rush " ]] && grep -qF "style=\"--n:$rows\"" <<<"$reel" && ok "進場轉一圈：每款露臉、停在第一款（$panels）" || no "進場的轉盤要是第一款、其他各款、再回第一款，轉 $rows 格（目前「$panels」「$reel」）"
  # 轉盤在第一款的圖框裡（字與「開始」底下）：轉動時看到的名稱與按鈕就是點下去會進的那款（ux 審查 2026-12-10：轉盤蓋住整塊時點到的不是看到的）
  [[ "$(grep -c 'class="reel' "$tmp/next.html")" == 1 ]] && item "$tmp/next.html" memory-rush | grep -qE '<div class="frame" aria-hidden="true"><div class="art"></div><div class="reel in"' &&
    ok "轉盤只有一個，在第一款的圖框裡" || no "轉盤要只有一個、放在第一款大展示的圖框裡（.art 後面）"
  [[ "$(grep -c 'class="tile g-[a-z0-9-]* in"' "$tmp/next.html")" == "$rows" ]] && ok "清單 $rows 格都依序滑入（class in）" || no "清單的格子沒有都帶 in（依序滑入）"
  grep -q 'data-testid="lobby-unlisted-note"' "$tmp/next.html" && ok "有預覽版的說明" || no "有預覽版的大展示，卻沒有說明"
  grep -q 'data-testid="lobby-unlisted-bar-note"' "$tmp/next.html" && ok "頂列也有預覽版的說明（手機橫向標題區收起時看得到）" || no "頂列沒有預覽版的說明"
  # 說明講的是「還沒正式推出、可以先玩」（擁有者 2026-12-09 定的用字），不是環境的名字
  for t in note bar-note; do
    s=$(sed 's/<wbr>//g' "$tmp/next.html" | grep -oE "data-testid=\"lobby-unlisted-$t\"[^<]*")
    grep -q '預覽版' <<<"$s" && grep -q '還沒正式推出' <<<"$s" && grep -q '可以先玩' <<<"$s" &&
      ok "$t 說明預覽版是還沒正式推出、可以先玩" || no "$t 的說明要講預覽版是還沒正式推出、可以先玩（目前「$s」）"
  done
  if grep -n '__LOBBY_' "$tmp/next.html"; then no "頁面留下沒換掉的佔位（上面幾行）"; else ok "範本的佔位都換掉了"; fi
  # 後台只列這個環境真的部署了的（協調線 2026-12-09 拍板）：三款都沒有平台服務，後台區整個不出現、也沒有「建置中」
  if grep -qE 'data-testid="lobby-(tools|tool-[a-z0-9-]+)"' "$tmp/next.html"; then no "沒部署任何後台，頁面卻有後台區或後台格"; else ok "沒部署後台時不出現後台區"; fi
  if grep -qE '建置中|lobby-building-' "$tmp/next.html"; then no "頁面還有「建置中」（沒部署的後台不列）"; else ok "沒有「建置中」"; fi
  if grep -qE 'href="/(backoffice|gm)(/|")' "$tmp/next.html"; then no "沒部署的後台有連結"; else ok "沒部署的後台不連過去"; fi
  # 不能被 Caddy 換掉：站台設定把整頁寫在 respond 裡，{path} 這類字樣會被換成請求的值、{$VAR} 換成環境變數、\{ 的反斜線被吃掉
  if grep -nE '\{[^[:space:]]|\\[{}]' "$tmp/next.html"; then no "產生的頁面有會被 Caddy 換掉的字樣（上面幾行）"; else ok "產生的頁面沒有 Caddy 佔位的字樣"; fi
  if grep -nE '<(script|link|img|iframe|object|embed)[ >]' "$tmp/next.html"; then no "頁面載入了腳本或外部資源（上面幾行）"; else ok "頁面不用腳本、不載入外部樣式與圖片元素（CSP 是 default-src 'none'）"; fi
  # CSP 只放行 img-src data:：頁面上每個 url( 都要是內嵌的 WebP
  if grep -oE 'url\([^)]{0,30}' "$tmp/next.html" | grep -vF 'url("data:image/webp;base64,'; then no "頁面有內嵌圖以外的網址（上面幾行）"; else ok "頁面上的圖都是內嵌的 WebP（CSP img-src data:）"; fi
  size=$(($(wc -c <"$tmp/next.html")))
  ((size <= 620000)) && ok "整頁 $size B ≤ 620,000 B（圖合計上限 420,000 B 的 base64 是 560,000 B，加上頁面本身）" || no "整頁 $size B，超過 620,000 B"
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
# 頁尾固定在底部時，鍵盤焦點捲進畫面要扣掉頁尾的高度，不然「開啟」會停在頁尾後面（ux 審查第二輪：1280×720 的 GM 後台整顆被蓋住）；
# 視窗矮、頁尾跟著頁面捲時不用扣
grep -qE '^html	.*scroll-padding-bottom: calc\([1-9][0-9]px' "$tmp/rules.tsv" && ok "頁尾固定時，捲動留白扣掉頁尾高度（焦點不會停在頁尾後面）" || no "html 沒有 scroll-padding-bottom：焦點會被固定的頁尾蓋住"
media "$tpl" '@media (max-height: 600px) {' | grep -qF 'scroll-padding-bottom: 0' && ok "頁尾跟著頁面捲時不扣留白" || no "視窗矮（頁尾不固定）時還在扣捲動留白"
# 手機橫拿的版面要夠寬才用：電腦放大 400% 時視窗等於 320×256，套到橫拿會擠成名稱一字一行、「開始」掉出大展示（WCAG 1.4.10，ux 審查第二輪）
land=$(grep -cE '^ *@media \(max-height: 480px\)' "$tpl")
land_ok=$(grep -cE '^ *@media \(max-height: 480px\) and \(min-width: 560px\) \{$' "$tpl")
((land > 0 && land == land_ok)) && ok "橫拿版面都要求寬 ≥ 560（$land 處）" || no "橫拿版面有 $land 處，只有 $land_ok 處要求寬 ≥ 560"
# 電腦版視窗矮（高 481–600）：大展示頂端在 88px，最矮 420 會被截掉 3–27px（LB7，ux 審查第二輪在 900×481、1024×500 量到），改成跟著視窗高度縮
media "$tpl" '@media (min-width: 900px) and (min-height: 481px) and (max-height: 600px) {' | grep -qF -- '--stage-h: min(420px, calc(100svh - 100px));' && ok "電腦版視窗矮時大展示跟著視窗縮（不被截掉）" || no "電腦版視窗高 481–600 時大展示最矮 420，會被截掉"
# 電腦版 900–1199 寬時「開始」自成一列、文字區比較高：左邊道具放在上緣，才不壓到標籤與名稱（改之前高 601–721 都壓到）；視窗再矮時沒位置，藏起來（同手機橫拿）
# 電腦版清單五格以上（老虎機五款都上大廳，目錄七筆）時格子改矮：原本的格子 88px 高，1280×720 第五格以後被固定的頁尾蓋住，選了也看不到
media "$tpl" '@media (min-width: 900px) and (min-height: 481px) {' | grep -qF '.list:has(> li:nth-child(5)) .thumb { flex: 0 0 76px; height: 42px; }' && ok "電腦版清單五格以上時格子改矮（1280×720 七格都在頁尾上面）" || no "電腦版清單五格以上時格子沒改矮，1280×720 第五格以後被頁尾蓋住"
# 電腦版清單五格以上時清單緊接在標題下、說明句移到清單下面（同手機直拿）、間距 8：只縮格子時 1280×720 剛好放得下，
# 視窗高 601–689 最後一格被固定的頁尾蓋住，說明句多一句也會把清單往下推（ux 審查 2026-12-16）
desk=$(media "$tpl" '@media (min-width: 900px) and (min-height: 481px) {')
if grep -qF '.menu:has(.list > li:nth-child(5)) { display: flex; flex-direction: column; }' <<<"$desk" &&
  grep -qF '.list:has(> li:nth-child(5)) { gap: 8px;' <<<"$desk" &&
  grep -qE '^\.list	.* order: 1;' "$tmp/rules.tsv" && grep -qE '^\.lead	.* order: 2;' "$tmp/rules.tsv"; then
  ok "電腦版清單五格以上時清單緊接標題、說明句在清單下面、間距 8（視窗高 601 以上七格都在頁尾上面）"
else
  no "電腦版清單五格以上時說明句還在清單上面或間距不是 8：視窗高 601–689 最後一格被固定的頁尾蓋住"
fi
# 手機直拿清單五格以上：一排四格、大展示多讓 60px，390×844 七格都在頁尾上面（ux 審查 2026-12-16：一排三格時第二排整排在固定的頁尾後面）；
# 這段不能套到手機橫拿（寬 560–599、高 ≤ 480 也是橫拿版面）
por=$(media "$tpl" '@media (max-width: 559px), (max-width: 599px) and (min-height: 481px) {')
if grep -qF '.list:has(> li:nth-child(5)) { grid-template-columns: repeat(4, minmax(0, 1fr));' <<<"$por" && grep -qF 'calc(100svh - 360px)' <<<"$por"; then
  ok "手機直拿清單五格以上時一排四格、大展示讓出第二排（390×844 七格都在頁尾上面）"
else
  no "手機直拿清單五格以上時沒有改成一排四格、讓出第二排：第二排整排在固定的頁尾後面"
fi
# 手機橫拿：類型標示 14px（ux 審查 2026-12-16：12px 偏小）；清單五格以上時格子 44 高（觸控下限）、間距 4，844×390 七格都在第一屏
landcss=$(media "$tpl" '@media (max-height: 480px) and (min-width: 560px) {')
grep -qF '.tile-kind { font-size: var(--small); }' <<<"$landcss" && ok "手機橫拿清單的類型標示 14px" || no "手機橫拿清單的類型標示還是 12px"
if grep -qF '.list:has(> li:nth-child(5)) { grid-template-columns: 1fr; gap: 4px; }' <<<"$landcss" &&
  grep -qF '.list:has(> li:nth-child(5)) .thumb { flex: 0 0 54px; height: 34px; }' <<<"$landcss"; then
  ok "手機橫拿清單五格以上時格子 44 高、間距 4（844×390 七格都在第一屏）"
else
  no "手機橫拿清單五格以上時格子沒改矮：844×390 第六、七格在視窗外"
fi
# 選項停在自己那一格（不給 top、left）：點標籤或按方向鍵時瀏覽器把焦點捲到選項，選項釘在選單左上角時，
# 手機直拿點第四格以後頁面跳回頂端、剛點的那格反而看不到（2026-12-16 用瀏覽器逐格點量到）
pick=$(grep -E '^\.pick	' "$tmp/rules.tsv")
if [[ -n "$pick" ]] && ! grep -qE ' (top|left|inset):' <<<"$pick" && grep -qE ' scroll-margin-bottom: [1-9]' <<<"$pick"; then
  ok "選項停在自己那一格（點下面的格子頁面不會跳回頂端）"
else
  no "選項有 top／left 或沒有 scroll-margin-bottom：點下面的格子時頁面會捲到選項所在的地方，不是那一格：$pick"
fi
media "$tpl" '@media (min-width: 900px) and (max-width: 1199px) and (min-height: 481px) {' | grep -qF '.p2 { top: 10%; }' && ok "電腦版中寬時左邊道具放在上緣" || no "電腦版 900–1199 寬時左邊道具會壓到名稱"
media "$tpl" '@media (min-width: 900px) and (max-width: 1199px) and (min-height: 481px) and (max-height: 600px) {' | grep -qF '.p2 { display: none; }' && ok "電腦版中寬又矮時不放左邊道具" || no "電腦版 900–1199 寬、高 ≤ 600 時左邊道具會壓到名稱"
# 「剛剛玩的」在手機上只貼在清單格（試營運標籤 ux 審查）：手機的大展示窄，類型、試營運、剛剛玩的三個標籤會折成兩行，
# 直拿時往上撞到道具（S1）、橫拿 568 寬也折；清單格在大展示正下方或旁邊。手機橫拿的清單窄，貼紙原本在格子右上蓋住名稱
# （B1，568×320 只剩「搶記」），改貼在縮圖上
media "$tpl" '@media (max-width: 599px), (max-height: 480px) {' | grep -qF '.show:target .just { display: none; }' && ok "手機上大展示不放「剛剛玩的」（標籤列不折行）" || no "手機上大展示的標籤列會折成兩行"
media "$tpl" '@media (max-height: 480px) and (min-width: 560px) {' | grep -qF '.tile .just { left: 6px; top: 50%; margin-top: -11px; }' && ok "手機橫拿時清單格的「剛剛玩的」貼在縮圖上（不蓋名稱）" || no "手機橫拿時清單格的「剛剛玩的」不在縮圖上，會蓋住名稱"
grep -qE '^\.bar-note, \.bar-disc	.*word-break: keep-all;.*text-wrap: balance;' "$tmp/rules.tsv" && ok "頂列句子只在換行提示處換行、兩行長度平均" || no "頂列句子會在字中間換行、剩孤字"
grep -qE '^\.bar-note	.*text-align: right' "$tmp/rules.tsv" && no "頂列說明右對齊，和靠左的純積分並排時左右參差" || ok "頂列說明都靠左"
# 清單選中時的三角形是裝飾，讀屏不唸（給空的替代文字；不支援的瀏覽器留前一條宣告）
grep -qE '^\.tile::before	.*content: "▶"; content: "▶" / "";' "$tmp/rules.tsv" && ok "清單的三角形給空的替代文字（讀屏不唸）" || no "清單的三角形會被讀屏唸出來"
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

# 2b. 試營運（修憲 2026-12-10：第 14 條待補清單上的遊戲只能以試營運上架，上架清單寫 stage: trial；services.sh trial）：
#     那款的大展示（lobby-card）在類型旁標「試營運」，data-testid 是 lobby-trial-<款式 id>（符合性檢查認這個前綴）；
#     試營運也是上架，所以不再標預覽版，同一張不會兩個都標；有試營運的才有說明（標題區與頂列各一）
if trial="memory-rush" render "$tmp/trial.html" "memory-rush slots" baccarat memory-rush slots; then
  c=$(card "$tmp/trial.html" memory-rush)
  grep -qF '<span class="tag" data-testid="lobby-trial-memory-rush">試營運</span>' <<<"$c" && ok "試營運的那款標「試營運」" || no "試營運的 memory-rush 沒標「試營運」（data-testid=lobby-trial-memory-rush）"
  grep -q '預覽版' <<<"$c" && no "試營運的那款也標了預覽版" || ok "試營運的那款不標預覽版"
  c=$(card "$tmp/trial.html" slots)
  grep -qE '試營運|預覽版' <<<"$c" && no "正式上架（不是試營運）的 slots 標了「$(grep -oE '試營運|預覽版' <<<"$c" | head -n 1)」" || ok "正式上架的不標試營運也不標預覽版"
  c=$(card "$tmp/trial.html" baccarat)
  grep -q 'lobby-unlisted-baccarat' <<<"$c" && ! grep -q '試營運' <<<"$c" && ok "沒上架的照樣標預覽版、不標試營運" || no "沒上架的 baccarat 要只標預覽版"
  both=''
  for g in baccarat memory-rush slots; do c=$(card "$tmp/trial.html" "$g"); grep -q 'lobby-trial-' <<<"$c" && grep -q 'lobby-unlisted-' <<<"$c" && both+="$g "; done
  [[ -z "$both" ]] && ok "沒有一張同時標預覽版與試營運" || no "同時標預覽版與試營運：$both"
  # 說明對玩家講影響（已開放、正式營運前可能調整），不講營運方內部的「檢查」（試營運標籤 ux 審查 S3）
  for t in note bar-note; do
    s=$(sed 's/<wbr>//g' "$tmp/trial.html" | grep -oE "data-testid=\"lobby-trial-$t\"[^<]*")
    if grep -q '試營運' <<<"$s" && grep -q '已開放' <<<"$s" && grep -qE '可能(還會)?調整' <<<"$s" && ! grep -q '檢查' <<<"$s"; then ok "有試營運的 $t 說明（已開放、正式營運前可能調整）"
    else no "試營運的 $t 說明要對玩家講已開放、正式營運前可能調整，不講內部的檢查（目前「$s」）"; fi
  done
  grep -qF '標「試營運」的' "$tmp/trial.html" && ok "混著別款時，說明講「標「試營運」的」" || no "混著別款時，試營運的說明要講標「試營運」的那幾款"
  # 強調用「」不用粗體：讀屏聽不出粗體，和上一句「開始」的標法一致（試營運標籤 ux 審查 P1）
  grep -qE 'class="note"[^>]*>[^<]*<b>' "$tmp/trial.html" && no "說明句還用粗體強調" || ok "說明句用「」強調，不用粗體"
  # 頂列的句子只在標點後換行（keep-all 加 <wbr>）：手機橫拿三句並排時才不會剩孤字、把「兌換」拆開（試營運標籤 ux 審查 S2）
  bars=$(grep -oE 'class="bar-(note|disc)"[^>]*>[^<]*(<wbr>[^<]*)*' "$tmp/trial.html")
  nb=$(grep -c . <<<"$bars"); nw=$(grep -c '：<wbr>\|，<wbr>' <<<"$bars")
  ((nb == 3 && nw == 3)) && ok "頂列三句都在標點後放了換行提示" || no "頂列有 $nb 句，只有 $nw 句在標點後放了 <wbr>：$bars"
  grep -q 'data-testid="lobby-unlisted-note"' "$tmp/trial.html" && ok "同一頁還有預覽版時，預覽版的說明照樣在" || no "有預覽版的 baccarat，預覽版的說明卻不見了"
else
  no "有試營運時產生不出來：$(cat "$tmp/trial.html.err")"
fi
if render "$tmp/notrial.html" "memory-rush slots" baccarat memory-rush slots; then
  grep -q 'lobby-trial-' "$tmp/notrial.html" && no "沒有試營運的遊戲，頁面卻有試營運的標籤或說明" || ok "沒有試營運時不出現試營運的標籤與說明"
else
  no "沒有試營運時產生不出來：$(cat "$tmp/notrial.html.err")"
fi
# 正式環境（只放上架的）三款都是試營運：三款都標、沒有預覽版
if trial="baccarat memory-rush slots" render "$tmp/trial-prod.html" "baccarat memory-rush slots" baccarat memory-rush slots; then
  n_trial=$(grep -oE 'data-testid="lobby-trial-(baccarat|memory-rush|slots)"' "$tmp/trial-prod.html" | sort -u | wc -l)
  ((n_trial == 3)) && ok "正式環境三款都試營運：三款都標" || no "正式環境三款都試營運，只標了 $((n_trial)) 款"
  grep -q '預覽版' "$tmp/trial-prod.html" && no "正式環境三款都上架，卻出現預覽版" || ok "正式環境三款都試營運時沒有預覽版"
  # 每一款都試營運時，「標試營運的……」分不出誰，改成一句全站的說明（試營運標籤 ux 審查 P3）
  grep -qF '每一款都在試營運' "$tmp/trial-prod.html" && ! grep -qF '標「試營運」的' "$tmp/trial-prod.html" && ok "每一款都試營運時，說明改成全站一句" || no "每一款都試營運時，說明還在講「標「試營運」的」"
else
  no "三款都試營運時產生不出來：$(cat "$tmp/trial-prod.html.err")"
fi
# 試營運的遊戲一定在上架清單裡（試營運是上架的一種）；名稱照樣驗；舊的兩段參數寫法（少了試營運那一段）不能默默產生
if trial="slots" render "$tmp/x.html" "memory-rush" memory-rush slots; then no "試營運的 slots 不在上架清單，卻產生了"
elif grep -qF '上架清單' "$tmp/x.html.err"; then ok "擋下「試營運的遊戲不在上架清單」"
else no "「試營運的遊戲不在上架清單」的訊息要含「上架清單」：$(cat "$tmp/x.html.err")"; fi
if trial="../x" render "$tmp/x.html" "memory-rush" memory-rush; then no "試營運的名稱不合法卻產生了"
elif grep -qF '遊戲名稱' "$tmp/x.html.err"; then ok "擋下「試營運的名稱不合法」"
else no "「試營運的名稱不合法」的訊息要含「遊戲名稱」：$(cat "$tmp/x.html.err")"; fi
if "$here/render.sh" "memory-rush" memory-rush >"$tmp/x.html" 2>"$tmp/x.html.err"; then no "少給試營運那一段參數（舊寫法）卻產生了"
elif grep -qF '用法' "$tmp/x.html.err"; then ok "擋下少給試營運那一段參數的舊寫法"
else no "少給試營運那一段參數的訊息要含「用法」：$(cat "$tmp/x.html.err")"; fi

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
  grep -q 'aria-label="開啟 GM 正式後台"' <<<"$tl" && ok "「開啟」帶後台名稱給讀屏（英文開頭的名稱前面空一格）" || no "「開啟」沒帶後台名稱，或英文開頭的名稱前面沒空格"
  if grep -qE '建置中|lobby-building-' "$tmp/live.html"; then no "頁面還有「建置中」"; else ok "沒有「建置中」"; fi
  [[ -z "$(tool "$tmp/live.html" backoffice)" ]] && ok "沒部署的營運後台整格不列" || no "沒部署的營運後台還列著"
  if grep -qE 'href="/backoffice(/|")' "$tmp/live.html"; then no "沒部署的後台 backoffice 有連結"; else ok "沒部署的後台不連過去"; fi
  grep -qE 'lobby-(card|pick)-gm' "$tmp/live.html" && no "後台被當成遊戲" || ok "後台不出現在遊戲清單"
  tools_at=$(grep -n 'data-testid="lobby-tools"' "$tmp/live.html" | cut -d: -f1)
  last_card=$(grep -n 'data-testid="lobby-card-' "$tmp/live.html" | tail -n 1 | cut -d: -f1)
  [[ -n "$tools_at" && -n "$last_card" ]] && ((tools_at > last_card)) && ok "後台排在遊戲清單後面" || no "後台區（第 ${tools_at:-?} 行）要在最後一款（第 ${last_card:-?} 行）後面"
else
  no "部署了 GM 後台時產生不出來：$(cat "$tmp/live.html.err")"
fi

# 3c. GM 分成兩份（ADR-0007 第 4 題乙；驗收 b-gm-demo-service DS9）：「GM 後台」那一格是示範那一份（免登入、連到 /gm-demo/），
# 排在正式那一格（要帳號、連到 /gm/）前面；兩格都在，部署了的服務每一個都在大廳上
if render "$tmp/two.html" "" memory-rush gm gm-demo; then
  [[ "$(open_href "$tmp/two.html" gm-demo)" == /gm-demo/ ]] && ok "示範那一格連到 /gm-demo/" || no "示範那一格連到「$(open_href "$tmp/two.html" gm-demo)」"
  [[ "$(open_href "$tmp/two.html" gm)" == /gm/ ]] && ok "正式那一格連到 /gm/" || no "正式那一格連到「$(open_href "$tmp/two.html" gm)」"
  td=$(tool "$tmp/two.html" gm-demo) tg=$(tool "$tmp/two.html" gm)
  grep -q '<h3>GM 後台</h3>' <<<"$td" && grep -q '<span class="kind">免登入</span>' <<<"$td" && ok "示範那一格叫「GM 後台」、免登入" || no "示範那一格的名稱或種類不對：$td"
  grep -q '<span class="kind">要帳號</span>' <<<"$tg" && ok "正式那一格寫要帳號" || no "正式那一格沒寫要帳號：$tg"
  at_d=$(grep -n 'data-testid="lobby-tool-gm-demo"' "$tmp/two.html" | cut -d: -f1) at_g=$(grep -n 'data-testid="lobby-tool-gm"' "$tmp/two.html" | cut -d: -f1)
  [[ -n "$at_d" && -n "$at_g" ]] && ((at_d < at_g)) && ok "示範那一格排在正式那一格前面" || no "示範那一格（第 ${at_d:-?} 行）要在正式那一格（第 ${at_g:-?} 行）前面"
else
  no "部署了 GM 兩份時產生不出來：$(cat "$tmp/two.html.err")"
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
bad "內嵌的圖合計超過上限" "合計超過" "{\"games\":[$(m memory-rush 1)$(for i in $(seq 2 11); do printf ',%s' "$(m "mr$i" "$i")"; done)]}" "" memory-rush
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
