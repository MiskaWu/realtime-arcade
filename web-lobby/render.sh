#!/usr/bin/env bash
# 產生大廳頁：web-lobby/render.sh <上架的遊戲> <試營運的遊戲> <服務…>
#   <上架的遊戲>  release/manifest.json 列了的遊戲，以空白分隔，可以是空字串（deploy/ci/services.sh released）
#   <試營運的遊戲> 上架清單裡標 stage: trial 的遊戲，同上（deploy/ci/services.sh trial）；一定也在上架的遊戲裡。
#                 三段都要給：少給這一段時，服務會被當成試營運的遊戲而擋下，不會默默少標
#   <服務…>       這個環境放哪些服務（deploy/ci/services.sh <環境> list）：遊戲列進選單，平台服務（後台）那一格變成連結
# 印出整頁 HTML。大廳是遊戲選單（lobby-link.md「大廳端」、art-direction.md §9）：清單每一格是一個選項（radio）加標籤，
# 同一格裡放那款的大展示（主視覺、名稱、介紹、「開始」）；選哪款、預設哪款、從遊戲回來亮哪款全由樣板的 CSS 決定，不用腳本。
# lobby.html 的佔位：__LOBBY_STYLE__ 換成內嵌的圖與每款的 CSS 變數、__LOBBY_ITEMS__ 換成清單（第一款的圖框裡帶進場的轉盤，兩款以上才有）、
# __LOBBY_NOTE__ 與 __LOBBY_BAR_NOTE__ 換成「預覽版」的說明（標題區與頂列各一）、__LOBBY_TOOLS__ 換成後台區。
# 清單照 catalog.json 的 games（LOBBY_CATALOG 可換成別的檔，測試用）的順序：只列這個環境放了的遊戲；同一款可以有好幾筆（老虎機的各款式），
# 每款至少一筆。不在上架清單裡的遊戲標「預覽版」（還沒正式推出、可以先玩），正式環境（只放上架的）不會出現這個標記；
# 以試營運上架的遊戲標「試營運」（data-testid="lobby-trial-<款式 id>"，修憲 2026-12-10：第 14 條待補清單上的遊戲只能以試營運上架，
# scripts/check-game-conformance.sh 認這個前綴），試營運也是上架，所以同一款不會兩個都標。
# 圖（主視覺、道具小圖）是 web-lobby/img/（LOBBY_IMAGES 可換，測試用）底下的 WebP，內嵌成 data: 網址放在 <head> 的 <style> 裡：
# 每張 ≤ 40,000 B、內嵌的合計 ≤ 200,000 B（只算放了的那幾款，同一張只算一次；art-direction.md §9）。站台的 CSP 只多放行 img-src data:。
# 部署時整頁寫進站台設定、由 Caddy 原樣送出（deploy/bundle/build.sh），所以：
#   - 文字欄位照 HTML 跳脫；不能有換行、tab、反斜線（Caddy 會吃掉 \{ 的反斜線）
#   - 文字欄位的 { } 跳脫成 &#123; &#125;；整頁不能出現「{ 後面緊接非空白」：Caddy 會當成佔位（{path} 換成請求的值、{file./路徑} 讀主機上的檔、{$VAR} 讀環境變數）
#   - 「開始」「開啟」的連結和 data-testid 寫在同一行、順序固定（L6、check.sh 與 site.test.sh 用 sed 讀）
set -uo pipefail
here=$(cd "$(dirname "$0")" && pwd)
catalog=${LOBBY_CATALOG:-$here/catalog.json}
template=${LOBBY_TEMPLATE:-$here/lobby.html}
imgdir=${LOBBY_IMAGES:-$here/img}
max_img=40000 max_img_total=200000
die() { echo "render.sh：$*" >&2; exit 1; }

(($# >= 3)) || die "用法：render.sh <上架的遊戲（以空白分隔，可以是空字串）> <試營運的遊戲（同上）> <服務…>"
read -r -a released <<<"$1"
read -r -a trial <<<"$2"
shift 2
games=("$@")
name_re='^[a-z][a-z0-9-]*$'
file_re='^[a-z0-9][a-z0-9-]*\.webp$'
for g in "${games[@]}" "${released[@]}" "${trial[@]}"; do [[ "$g" =~ $name_re ]] || die "遊戲名稱只能是小寫英數與連字號：$g"; done
has() { local x=$1 y; shift; for y in "$@"; do [[ "$x" == "$y" ]] && return 0; done; return 1; }
for g in "${trial[@]}"; do
  has "$g" "${released[@]}" || die "試營運的 $g 不在上架清單裡（試營運也是上架：release/manifest.json 寫 {\"id\": \"$g\", \"stage\": \"trial\"}）"
done
esc() { # HTML 跳脫，結果放在 $escaped。取代字串要加引號：bash 5.2 起沒加引號的 & 代表比對到的那段
  escaped=${1//&/"&amp;"}
  escaped=${escaped//</"&lt;"}
  escaped=${escaped//>/"&gt;"}
  escaped=${escaped//\"/"&quot;"}
  escaped=${escaped//\'/"&#39;"}
  escaped=${escaped//\{/"&#123;"} # Caddy 把 {…} 當佔位：{file./路徑} 讀主機上的檔、{$VAR} 讀環境變數
  escaped=${escaped//\}/"&#125;"}
}
# check_img <這是哪個欄位> <檔名>：web-lobby/img/<檔名> 要是 WebP、不超過每張的上限
check_img() {
  local what=$1 file=$2 f size
  [[ "$file" =~ $file_re ]] || die "$catalog：$what「$file」要是 web-lobby/img/ 底下的 .webp 檔名（小寫英數與連字號）"
  f="$imgdir/$file"
  [[ -f "$f" ]] || die "$catalog：$what「$file」不存在（$f）"
  [[ "$(head -c 4 "$f")" == RIFF && "$(head -c 12 "$f" | tail -c 4)" == WEBP ]] || die "$catalog：$what「$file」不是 WebP"
  size=$(($(wc -c <"$f")))
  ((size <= max_img)) || die "$catalog：$what「$file」$size B，超過每張 $max_img B（整頁內嵌、不快取，art-direction.md §9）"
}
# 內嵌的圖：每個檔一個 CSS 變數 --img-<檔名>，同一張給好幾筆用只內嵌一次
img_css='' img_total=0 embedded=' '
embed() {
  local file=$1
  [[ "$embedded" != *" $file "* ]] || return 0
  embedded+="$file "
  img_total=$((img_total + $(wc -c <"$imgdir/$file")))
  ((img_total <= max_img_total)) || die "內嵌的圖合計超過 $max_img_total B（到「$file」為止 $img_total B；art-direction.md §9）"
  img_css+="--img-${file%.webp}: url(\"data:image/webp;base64,$(base64 <"$imgdir/$file" | tr -d '\n')\");
"
}

[[ -f "$template" ]] || die "找不到 $template"
# 每筆目錄印成一行 tab 分隔：id、遊戲、網址、名稱、類型、介紹、主題色、寬圖、直圖、道具小圖（以空白分隔）。欄位不對就由 jq 報錯（訊息帶那一筆）。
rows=$(jq -r '
  if (.games | type) != "array" or (.games | length) == 0 then error("games 要是不空的陣列") else .games[] end
  | . as $e
  | if type != "object" then error("每一筆要是物件：\($e | tojson)") else . end
  | if ([("id", "name", "kind", "blurb", "accent", "wide", "tall") as $k | $e[$k] | type == "string" and length > 0] | all) | not
    then error("每一筆都要有 id、name、kind、blurb、accent、wide、tall（非空字串）：\($e | tojson)") else . end
  | if ((has("game") and (.game | type) != "string") or (has("path") and (.path | type) != "string"))
    then error("game、path 要是字串：\($e | tojson)") else . end
  | if (.accent | test("^#[0-9A-Fa-f]{6}$") | not) then error("accent 要是 #RRGGBB：\($e | tojson)") else . end
  | if (has("props") and ((.props | type) != "array" or (.props | length) > 2 or any(.props[]; type != "string")))
    then error("props 要是最多兩個檔名的陣列：\($e | tojson)") else . end
  | [.id, (.game // .id), (.path // "/\(.game // .id)/"), .name, .kind, .blurb, (.accent | ascii_upcase), .wide, .tall, ((.props // []) | join(" "))]
  | if any(.[]; test("[\t\n\r]")) then error("欄位不能有 tab 或換行：\($e | tojson)") else . end
  | if any(.[]; test("\\\\")) then error("欄位不能有反斜線（Caddy 會吃掉 \\{ 的反斜線）：\($e | tojson)") else . end
  | @tsv
' "$catalog" 2>&1) || die "讀不懂 $catalog：$rows"

items='' vars='' reel='' first='' n=0 ids=' ' covered=' ' catgames=' ' unlisted=0 trialing=0
while IFS=$'\t' read -r id game path name kind blurb accent wide tall props; do
  [[ "$id" =~ $name_re ]] || die "$catalog：款式 id 只能是小寫英數與連字號：$id"
  [[ "$game" =~ $name_re ]] || die "$catalog：$id 的遊戲名稱只能是小寫英數與連字號：$game"
  [[ "$ids" != *" $id "* ]] || die "$catalog：款式 id $id 出現兩次（data-testid 會重複）"
  ids+="$id "
  path_re="^/$game/[A-Za-z0-9._~/?=&%-]*\$"
  [[ "$path" =~ $path_re ]] || die "$catalog：$id 的網址要在 /$game/ 底下、只用網址安全的字元：$path"
  read -r -a prop_files <<<"$props"
  check_img "$id 的 wide" "$wide"
  check_img "$id 的 tall" "$tall"
  for f in "${prop_files[@]}"; do check_img "$id 的 props" "$f"; done
  catgames+="$game "
  has "$game" "${games[@]}" || continue
  covered+="$game "
  tag=''
  if ! has "$game" "${released[@]}"; then
    tag="<span class=\"tag\" data-testid=\"lobby-unlisted-$id\">預覽版</span>"
    unlisted=1
  elif has "$game" "${trial[@]}"; then
    tag="<span class=\"tag\" data-testid=\"lobby-trial-$id\">試營運</span>"
    trialing=$((trialing + 1))
  fi
  esc "$name"; nm=$escaped
  esc "$kind"; k=$escaped
  esc "$blurb"; b=$escaped
  esc "$path"; p=$escaped
  embed "$wide"
  embed "$tall"
  rule=".g-$id { --wide: var(--img-${wide%.webp}); --tall: var(--img-${tall%.webp});"
  prop_html='' i=0
  for f in "${prop_files[@]}"; do
    embed "$f"
    i=$((i + 1))
    rule+=" --p$i: var(--img-${f%.webp});"
    prop_html+="<i class=\"prop p$i\" aria-hidden=\"true\"></i>
"
  done
  vars+="$rule --accent: $accent; }
"
  # 進場的轉盤放在第一款的圖框裡（最後換成 __LOBBY_REEL__）：疊在圖上、字與「開始」底下，轉動時看到的名稱就是點下去會進的那款
  slot=''
  ((n == 0)) && slot=__LOBBY_REEL__
  items+="<li>
<input class=\"pick\" type=\"radio\" name=\"pick\" id=\"pick-$id\">
<label class=\"tile g-$id in\" for=\"pick-$id\" data-testid=\"lobby-pick-$id\" style=\"--i:$n\"><i class=\"thumb\" aria-hidden=\"true\"></i><span class=\"tile-text\"><b>$nm</b><span class=\"tile-kind\">$k</span></span><span class=\"just\">剛剛玩的</span></label>
<article class=\"show g-$id\" id=\"$id\" data-testid=\"lobby-card-$id\" aria-labelledby=\"name-$id\">
<div class=\"frame\" aria-hidden=\"true\"><div class=\"art\"></div>$slot</div>
$prop_html<div class=\"info\">
<div class=\"badges\"><span class=\"kind\">$k</span>$tag<span class=\"just\">剛剛玩的</span></div>
<h2 id=\"name-$id\">$nm</h2>
<p class=\"blurb\">$b</p>
</div>
<a class=\"btn\" data-testid=\"lobby-start-$id\" href=\"$p\" aria-label=\"開始玩$nm\">開始</a>
</article>
</li>
"
  [[ -n "$first" ]] || first=$id
  reel+="<i class=\"g-$id\"></i>"
  n=$((n + 1))
done <<<"$rows"

# 後台（營運後台、GM 後台）：目錄的 backoffice 是名稱與介紹；只列這個環境部署了的（平台服務，deploy/services.json 的 envs 與 server），
# 列在遊戲清單後面，那一格是「開啟」連到 /<id>/，站台設定照遊戲一樣轉送過去（build.sh）。沒部署的整格不列（協調線 2026-12-09 拍板）。
# id 就是網址的前綴，不能和任何遊戲同名。
tool_rows=$(jq -r '
  (.backoffice // []) | if type != "array" then error("backoffice 要是陣列") else .[] end
  | . as $e
  | if type != "object" then error("後台每一筆要是物件：\($e | tojson)") else . end
  | if ([("id", "name", "kind", "blurb") as $k | $e[$k] | type == "string" and length > 0] | all) | not
    then error("後台每一筆都要有 id、name、kind、blurb（非空字串）：\($e | tojson)") else . end
  | [.id, .name, .kind, .blurb]
  | if any(.[]; test("[\t\n\r]")) then error("欄位不能有 tab 或換行：\($e | tojson)") else . end
  | if any(.[]; test("\\\\")) then error("欄位不能有反斜線（Caddy 會吃掉 \\{ 的反斜線）：\($e | tojson)") else . end
  | @tsv
' "$catalog" 2>&1) || die "讀不懂 $catalog：$tool_rows"
tools='' tool_ids=' '
while IFS=$'\t' read -r id name kind blurb; do
  [[ -n "$id" ]] || continue
  [[ "$id" =~ $name_re ]] || die "$catalog：後台 id 只能是小寫英數與連字號（它就是網址 /<id>/）：$id"
  [[ "$tool_ids" != *" $id "* ]] || die "$catalog：後台 id $id 出現兩次"
  if [[ "$ids" == *" $id "* || "$catgames" == *" $id "* ]]; then
    die "$catalog：後台 $id 和遊戲同名：兩邊都要 /$id/ 這個網址"
  fi
  tool_ids+="$id "
  has "$id" "${games[@]}" || continue
  covered+="$id "
  esc "$name"; nm=$escaped
  esc "$kind"; k=$escaped
  esc "$blurb"; b=$escaped
  # 讀屏唸「開啟營運後台」；名稱是英文開頭時中間空一格（「開啟 GM 後台」）
  sp=''
  [[ "$nm" == [A-Za-z0-9]* ]] && sp=' '
  tools+="<li class=\"tool\" data-testid=\"lobby-tool-$id\">
<div class=\"tool-text\"><div class=\"tool-head\"><h3>$nm</h3><span class=\"kind\">$k</span></div><p>$b</p></div>
<a class=\"btn\" data-testid=\"lobby-open-$id\" href=\"/$id/\" aria-label=\"開啟$sp$nm\">開啟</a>
</li>
"
done <<<"$tool_rows"
for g in "${games[@]}"; do
  [[ "$covered" == *" $g "* ]] || die "$catalog 沒有 $g：這個環境放了它，大廳要列出來（遊戲在 catalog.json 的 games 加一筆，平台服務在 backoffice 加一筆）"
done
section=''
if [[ -n "$tools" ]]; then
  section="<section class=\"tools\" aria-labelledby=\"tools-h\" data-testid=\"lobby-tools\">
<h2 id=\"tools-h\" class=\"sec\">後台</h2>
<ul class=\"tool-list\">
${tools%$'\n'}
</ul>
</section>"
fi

# 進場表演：第一款的主視覺像轉盤，從第一款轉過每一款、停回第一款（每款都露臉，一看就知道有幾款可選）；只有一款時不轉
reel_html=''
if ((n >= 2)); then
  reel_html="<div class=\"reel in\" aria-hidden=\"true\" style=\"--n:$n\"><div class=\"strip\">$reel<i class=\"g-$first\"></i></div></div>"
fi
note='' bar_note=''
if ((unlisted)); then
  # 強調用「」不用粗體：讀屏聽不出粗體（試營運標籤 ux 審查）
  note='<p class="note" data-testid="lobby-unlisted-note">標「預覽版」的還沒正式推出，可以先玩。</p>'
  # 手機橫向時標題區只留給讀屏，說明改在頂列右側看得到；讀屏已經讀過上面那句，這份不重複。
  # <wbr> 是換行提示：頂列只在標點後換行（樣式 keep-all），三句並排時不會剩孤字
  bar_note='<span class="bar-note" data-testid="lobby-unlisted-bar-note" aria-hidden="true">預覽版：<wbr>還沒正式推出，<wbr>可以先玩</span>'
fi
if ((trialing)); then
  # 試營運：已經上架、玩家可以玩，但第 14 條的門檻還沒補齊。對玩家講影響（已開放、正式營運前可能調整），
  # 不講營運方內部的檢查（試營運標籤 ux 審查）；每一款都試營運時「標試營運的」分不出誰，改成全站一句
  [[ -z "$note" ]] || note+=$'\n'
  [[ -z "$bar_note" ]] || bar_note+=$'\n'
  if ((trialing == n)); then
    note+='<p class="note" data-testid="lobby-trial-note">每一款都在試營運：已開放遊玩，正式營運前可能還會調整。</p>'
  else
    note+='<p class="note" data-testid="lobby-trial-note">標「試營運」的已開放遊玩，正式營運前可能還會調整。</p>'
  fi
  bar_note+='<span class="bar-note" data-testid="lobby-trial-bar-note" aria-hidden="true">試營運：<wbr>已開放，<wbr>正式營運前可能調整</span>'
fi
page=$(<"$template")
# 圖與每款的變數放在 <head> 的一段 <style>：清單與大展示的 HTML 不帶幾萬字的 base64，site.test.sh、L6 讀的那幾行照舊
page=${page//__LOBBY_STYLE__/"<style>
:root {
${img_css%$'\n'}
}
${vars%$'\n'}
</style>"}
page=${page//__LOBBY_NOTE__/"$note"}
page=${page//__LOBBY_BAR_NOTE__/"$bar_note"}
page=${page//__LOBBY_ITEMS__/"${items%$'\n'}"}
page=${page//__LOBBY_REEL__/"$reel_html"}
page=${page//__LOBBY_TOOLS__/"$section"}
if left=$(grep -nE '__LOBBY_[A-Z_]+__' <<<"$page"); then die "lobby.html 有 render.sh 不認得的佔位：$left"; fi
# 會被 Caddy 換掉的字樣：{ 後面緊接非空白（{path}、{file./路徑}、{$VAR}、{>標頭}…）、\{ \}。
# 目錄的文字已經跳脫成 &#123; &#125;，會對上的只剩樣板自己寫的；CSS 規則一律寫成「{ 空白」或「{」放行尾
if bad=$(grep -nE '\{[^[:space:]]|\\[{}]' <<<"$page"); then
  die "頁面有會被 Caddy 當成佔位換掉的字樣（站台設定把整頁寫在 respond 裡）：$bad"
fi
# 款式 id 就是錨點：和頁面上別的 id 撞名（例如後台區標題的 tools-h），錨點會對到錯的元素
if dup=$(grep -oE ' id="[^"]*"' <<<"$page" | sort | uniq -d | grep .); then
  die "頁面有重複的 id（款式 id 不能和頁面上別的 id 同名）：$dup"
fi
# 圖只能是內嵌的 WebP：CSP 只放行 img-src data:，樣板寫了別的網址，瀏覽器會擋下、畫面少一塊
if bad=$(grep -noE 'url\([^)]{0,40}' <<<"$page" | grep -vE ':url\("data:image/webp;base64,'); then
  die "頁面引用了內嵌圖以外的網址（CSP 只放行 data: 的圖；圖要走目錄的 wide、tall、props）：$bad"
fi
printf '%s\n' "$page"
