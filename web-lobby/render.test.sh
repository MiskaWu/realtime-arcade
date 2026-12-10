#!/usr/bin/env bash
# shellcheck disable=SC2015 # 「條件 && ok || no」：ok 只印一行、一定成功，不會兩個都跑
# web-lobby/render.sh 的回歸測試：大廳列出這個環境放的每一款、沒上架的標「預覽版」、每張卡的「開始」連到該款的網址；
# 後台（營運後台、GM 後台）只列這個環境部署了的，是「開啟」連到 /<後台>/；
# 目錄寫錯都擋下；目錄文字的大括號照 HTML 跳脫，樣板寫出 Caddy 會換掉的字樣（{file.…}、{path}、{$VAR}、\{）擋下。用法：web-lobby/render.test.sh（只在暫存目錄裡寫檔）。
set -uo pipefail
here=$(cd "$(dirname "$0")" && pwd)
tmp=$(mktemp -d)
trap 'rm -rf "$tmp"' EXIT
fail=0
ok() { echo "通過    $1"; }
no() { echo "未通過  $1"; fail=1; }

# render <輸出檔> <上架的遊戲> <遊戲…>：用 $catalog、$template（空的就是真的目錄與樣板）產生，結束碼原樣回傳
catalog='' template=''
render() {
  local to=$1
  shift
  LOBBY_CATALOG=${catalog:-$here/catalog.json} LOBBY_TEMPLATE=${template:-$here/lobby.html} "$here/render.sh" "$@" >"$to" 2>"$to.err"
}
# card <頁面> <款式 id>：印出那張卡（從 lobby-card-<id> 到 </article>）
card() { awk -v id="$2" 'index($0, "data-testid=\"lobby-card-" id "\"") { on = 1 } on { print } on && /<\/article>/ { exit }' "$1"; }
# tool <頁面> <後台 id>：印出那一格後台（從 lobby-tool-<id> 到 </li>）
tool() { awk -v id="$2" 'index($0, "data-testid=\"lobby-tool-" id "\"") { on = 1 } on { print } on && /<\/li>/ { exit }' "$1"; }
# start_href <頁面> <款式 id>：「開始」連到哪裡（L6 用同一個寫法讀）
start_href() { sed -nE "s/.*data-testid=\"lobby-start-$2\" href=\"([^\"]*)\".*/\\1/p" "$1"; }

# 1. 預備環境：三款都放、都還沒上架
if render "$tmp/next.html" "" baccarat memory-rush slots; then
  grep -q 'data-testid="lobby"' "$tmp/next.html" && ok "頁面有 data-testid=lobby" || no "頁面沒有 data-testid=lobby"
  grep -q '<html lang="zh-Hant">' "$tmp/next.html" && ok "頁面語言是 zh-Hant" || no "頁面沒有 lang=zh-Hant"
  grep -qF '純積分，無儲值、無兌換' "$tmp/next.html" && ok "頁面有純積分聲明（B13）" || no "頁面沒有「純積分，無儲值、無兌換」"
  for g in memory-rush baccarat slots; do
    c=$(card "$tmp/next.html" "$g")
    if [[ -z "$c" ]]; then no "沒有 $g 的卡"; continue; fi
    [[ "$(start_href "$tmp/next.html" "$g")" == "/$g/" ]] && ok "$g：「開始」連到 /$g/（遊戲網址照舊）" || no "$g：「開始」連到「$(start_href "$tmp/next.html" "$g")」"
    grep -q "data-testid=\"lobby-unlisted-$g\"" <<<"$c" && grep -q '預覽版' <<<"$c" && ok "$g：標預覽版" || no "$g：沒標預覽版"
    grep -q '<h2>' <<<"$c" && grep -q 'class="blurb"' <<<"$c" && ok "$g：有名稱與一句話介紹" || no "$g：缺名稱或介紹"
  done
  order=$(sed -nE 's/.*data-testid="lobby-card-([a-z0-9-]+)".*/\1/p' "$tmp/next.html" | tr '\n' ' ')
  [[ "$order" == "memory-rush baccarat slots " ]] && ok "照目錄的順序排（$order）" || no "卡的順序是「$order」，要照目錄 memory-rush baccarat slots"
  grep -q 'data-testid="lobby-unlisted-note"' "$tmp/next.html" && ok "有預覽版的說明" || no "有預覽版的卡，卻沒有說明"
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
  if grep -qE 'href="/(backoffice|gm)(/|")' "$tmp/next.html"; then no "沒部署的後台有連結"; else ok "沒部署的後台不連過去"; fi
  # 不能被 Caddy 換掉：站台設定把整頁寫在 respond 裡，{path} 這類字樣會被換成請求的值、{$VAR} 換成環境變數、\{ 的反斜線被吃掉
  if grep -nE '\{[^[:space:]]|\\[{}]' "$tmp/next.html"; then no "產生的頁面有會被 Caddy 換掉的字樣（上面幾行）"; else ok "產生的頁面沒有 Caddy 佔位的字樣"; fi
  if grep -nE '<(script|link|img|iframe|object|embed)[ >]' "$tmp/next.html"; then no "頁面載入了腳本或外部資源（上面幾行）"; else ok "頁面不用腳本、不載入外部樣式與圖片（CSP 是 default-src 'none'）"; fi
else
  no "三款產生不出來：$(cat "$tmp/next.html.err")"
fi

# 2. 上架了的那款不標預覽版
if render "$tmp/mixed.html" "memory-rush" baccarat memory-rush slots; then
  if card "$tmp/mixed.html" memory-rush | grep -q '預覽版'; then no "上架了的 memory-rush 還標預覽版"; else ok "上架了的不標預覽版"; fi
  card "$tmp/mixed.html" slots | grep -q '預覽版' && ok "沒上架的照樣標" || no "沒上架的 slots 沒標"
else
  no "上架一款時產生不出來：$(cat "$tmp/mixed.html.err")"
fi

# 3. 正式環境：只放上架的，不出現預覽版與別款
if render "$tmp/prod.html" "memory-rush" memory-rush; then
  if grep -qE '預覽版|lobby-card-(baccarat|slots)' "$tmp/prod.html"; then no "正式環境出現預覽版或沒放的遊戲"; else ok "正式環境只有上架的、沒有預覽版"; fi
  [[ "$(start_href "$tmp/prod.html" memory-rush)" == /memory-rush/ ]] && ok "正式環境的搶記憶體連到 /memory-rush/" || no "正式環境的搶記憶體連結不對"
  grep -q 'data-testid="lobby-tools"' "$tmp/prod.html" && no "正式環境沒部署後台，卻有後台區" || ok "正式環境沒部署後台時不列後台"
else
  no "只放搶記憶體時產生不出來：$(cat "$tmp/prod.html.err")"
fi

# 3b. 這個環境部署了的後台（平台服務，例如 GM 後台）：那一格是「開啟」連到 /<後台>/，排在遊戲卡後面；沒部署的整格不列
# open_href <頁面> <後台 id>：「開啟」連到哪裡（check.sh 用同一個寫法讀）
open_href() { sed -nE "s/.*data-testid=\"lobby-open-$2\" href=\"([^\"]*)\".*/\\1/p" "$1"; }
if render "$tmp/live.html" "" baccarat memory-rush slots gm; then
  tl=$(tool "$tmp/live.html" gm)
  [[ "$(open_href "$tmp/live.html" gm)" == /gm/ ]] && ok "部署了的後台 gm：「開啟」連到 /gm/" || no "部署了的後台 gm：「開啟」連到「$(open_href "$tmp/live.html" gm)」"
  grep -q '<h3>' <<<"$tl" && grep -q '<p>' <<<"$tl" && ok "後台 gm：有名稱與一句話介紹" || no "後台 gm：缺名稱或介紹"
  grep -q 'aria-label="開啟GM 後台"' <<<"$tl" && ok "「開啟」帶後台名稱給讀屏" || no "「開啟」沒帶後台名稱"
  if grep -qE '建置中|lobby-building-' "$tmp/live.html"; then no "頁面還有「建置中」"; else ok "沒有「建置中」"; fi
  [[ -z "$(tool "$tmp/live.html" backoffice)" ]] && ok "沒部署的營運後台整格不列" || no "沒部署的營運後台還列著"
  if grep -qE 'href="/backoffice(/|")' "$tmp/live.html"; then no "沒部署的後台 backoffice 有連結"; else ok "沒部署的後台不連過去"; fi
  grep -q 'lobby-card-gm' "$tmp/live.html" && no "後台被當成遊戲卡" || ok "後台不出現在遊戲卡"
  tools_at=$(grep -n 'data-testid="lobby-tools"' "$tmp/live.html" | cut -d: -f1)
  last_card=$(grep -n 'data-testid="lobby-card-' "$tmp/live.html" | tail -n 1 | cut -d: -f1)
  [[ -n "$tools_at" && -n "$last_card" ]] && ((tools_at > last_card)) && ok "後台排在遊戲卡後面" || no "後台區（第 ${tools_at:-?} 行）要在最後一張遊戲卡（第 ${last_card:-?} 行）後面"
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
# e <id> [名稱] [介紹] [其他欄位]：一筆目錄
e() { printf '{"id":"%s","name":"%s","kind":"類型","blurb":"%s","art":"circuit"%s}' "$1" "${2:-名稱}" "${3:-一句話}" "${4-}"; }
bad "沒給遊戲" "用法" "{\"games\":[$(e memory-rush)]}" ""
bad "放了目錄裡沒有的遊戲" "slots" "{\"games\":[$(e memory-rush)]}" "" memory-rush slots
bad "遊戲名稱不合法" "遊戲名稱" "{\"games\":[$(e memory-rush)]}" "" "../x"
bad "上架清單的名稱不合法" "遊戲名稱" "{\"games\":[$(e memory-rush)]}" "a;b" memory-rush
bad "目錄不是 JSON" "讀不懂" "{" "" memory-rush
bad "games 不是陣列" "陣列" '{"games":{}}' "" memory-rush
bad "少了介紹" "blurb" '{"games":[{"id":"memory-rush","name":"x","kind":"y","art":"circuit"}]}' "" memory-rush
bad "款式 id 重複" "兩次" "{\"games\":[$(e memory-rush),$(e memory-rush)]}" "" memory-rush
bad "網址不在遊戲底下" "/memory-rush/" "{\"games\":[$(e memory-rush x y ',"path":"/slots/"')]}" "" memory-rush
bad "網址帶引號" "/memory-rush/" "{\"games\":[$(e memory-rush x y ',"path":"/memory-rush/\"x"')]}" "" memory-rush
bad "沒有的縮圖" "art" '{"games":[{"id":"memory-rush","name":"x","kind":"y","blurb":"z","art":"nope"}]}' "" memory-rush
bad "文字有反斜線" "反斜線" "{\"games\":[$(e memory-rush x 'a\\\\{b')]}" "" memory-rush
bad "文字有換行" "換行" "{\"games\":[$(e memory-rush x 'a\nb')]}" "" memory-rush
# t <id> [名稱] [介紹]：一筆後台
t() { printf '{"id":"%s","name":"%s","kind":"類型","blurb":"%s"}' "$1" "${2:-後台}" "${3:-一句話}"; }
bad "backoffice 不是陣列" "backoffice 要是陣列" "{\"games\":[$(e memory-rush)],\"backoffice\":{}}" "" memory-rush
bad "後台少了介紹" "blurb" "{\"games\":[$(e memory-rush)],\"backoffice\":[{\"id\":\"ops\",\"name\":\"x\",\"kind\":\"y\"}]}" "" memory-rush
bad "後台 id 不合法" "後台 id" "{\"games\":[$(e memory-rush)],\"backoffice\":[$(t Ops)]}" "" memory-rush
bad "後台 id 重複" "兩次" "{\"games\":[$(e memory-rush)],\"backoffice\":[$(t ops),$(t ops)]}" "" memory-rush
bad "後台和遊戲同名" "同名" "{\"games\":[$(e memory-rush)],\"backoffice\":[$(t memory-rush)]}" "" memory-rush
bad "後台和第二張卡的遊戲同名" "同名" "{\"games\":[$(e memory-rush),$(e neon-quarry x y ',"game":"slots"')],\"backoffice\":[$(t slots)]}" "" memory-rush

# 5. 文字照 HTML 跳脫；同一款可以有第二張卡（老虎機第二款），沒放的遊戲的卡不出現
catalog=$tmp/esc.json
printf '%s' "{\"games\":[$(e memory-rush '<b>搶</b>' 'A & B \"C\"'),$(e slots '霓虹果園'),$(e neon-quarry '霓虹礦坑' x ',"game":"slots","path":"/slots/?title=neon-quarry&x=1"')]}" >"$catalog"
if render "$tmp/esc.html" "" memory-rush slots; then
  grep -qF '&lt;b&gt;搶&lt;/b&gt;' "$tmp/esc.html" && ! grep -qF '<b>搶' "$tmp/esc.html" && ok "名稱照 HTML 跳脫" || no "名稱沒跳脫"
  grep -qF 'A &amp; B &quot;C&quot;' "$tmp/esc.html" && ok "介紹照 HTML 跳脫" || no "介紹沒跳脫"
  [[ "$(start_href "$tmp/esc.html" neon-quarry)" == '/slots/?title=neon-quarry&amp;x=1' ]] && ok "同一款的第二張卡有自己的網址" || no "第二張卡的網址是「$(start_href "$tmp/esc.html" neon-quarry)」"
  card "$tmp/esc.html" neon-quarry | grep -q 'lobby-unlisted-neon-quarry' && ok "第二張卡跟著它的遊戲標預覽版" || no "第二張卡沒標預覽版"
else
  no "跳脫與第二張卡的目錄產生不出來：$(cat "$tmp/esc.html.err")"
fi
if render "$tmp/solo.html" "" memory-rush; then
  grep -qE 'lobby-card-(slots|neon-quarry)' "$tmp/solo.html" && no "沒放的老虎機出現在大廳" || ok "沒放的遊戲的卡不出現"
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
# bad_tpl <名稱> <要塞進 <title> 的字>
bad_tpl() {
  sed "s#<title>Realtime Arcade#<title>$2#" "$here/lobby.html" >"$tmp/tpl.html"
  if template=$tmp/tpl.html render "$tmp/tpl.out" "" memory-rush; then
    no "樣板有「$1」沒被擋下"
  elif grep -qF '佔位' "$tmp/tpl.out.err"; then
    ok "樣板有「$1」擋下"
  else
    no "樣板有「$1」的訊息要提到佔位：$(cat "$tmp/tpl.out.err")"
  fi
}
bad_tpl '{file.…}（讀主機上的檔）' '{file./etc/hostname}'
bad_tpl '{http.request.uri}' '{http.request.uri}'
bad_tpl '{>標頭}' '{>X-Real-IP}'
# shellcheck disable=SC2016 # 要的就是字面的 {$HOME}
bad_tpl '{$VAR}' '{$HOME}'
bad_tpl '{path}' '{path}'
bad_tpl '反斜線加大括號' 'a\\{b'

if ((fail)); then echo "render.test.sh：有失敗"; exit 1; fi
echo "render.test.sh：全部通過"
