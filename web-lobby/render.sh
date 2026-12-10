#!/usr/bin/env bash
# 產生大廳頁：web-lobby/render.sh <上架的遊戲> <服務…>
#   <上架的遊戲>  release/manifest.json 列了的遊戲，以空白分隔，可以是空字串（deploy/ci/services.sh released）
#   <服務…>       這個環境放哪些服務（deploy/ci/services.sh <環境> list）：遊戲列成卡，平台服務（後台）那一格變成連結
# 印出整頁 HTML：lobby.html 的 __LOBBY_CARDS__ 換成遊戲卡、__LOBBY_NOTE__ 與 __LOBBY_BAR_NOTE__ 換成「預覽版」的說明（標題區與頂列各一）、__LOBBY_TOOLS__ 換成後台區。
# 卡片照 catalog.json 的 games（LOBBY_CATALOG 可換成別的檔，測試用）的順序：只列這個環境放了的遊戲；同一款可以有好幾張（老虎機的各款式），
# 每款至少一張。不在上架清單裡的遊戲標「預覽版」（還沒正式推出、可以先玩），正式環境（只放上架的）不會出現這個標記。
# 部署時整頁寫進站台設定、由 Caddy 原樣送出（deploy/bundle/build.sh），所以：
#   - 文字欄位照 HTML 跳脫；不能有換行、tab、反斜線（Caddy 會吃掉 \{ 的反斜線）
#   - 文字欄位的 { } 跳脫成 &#123; &#125;；整頁不能出現「{ 後面緊接非空白」：Caddy 會當成佔位（{path} 換成請求的值、{file./路徑} 讀主機上的檔、{$VAR} 讀環境變數）
#   - 「開始」「開啟」的連結和 data-testid 寫在同一行、順序固定（L6、check.sh 與 site.test.sh 用 sed 讀）
set -uo pipefail
here=$(cd "$(dirname "$0")" && pwd)
catalog=${LOBBY_CATALOG:-$here/catalog.json}
template=${LOBBY_TEMPLATE:-$here/lobby.html}
die() { echo "render.sh：$*" >&2; exit 1; }

(($# >= 2)) || die "用法：render.sh <上架的遊戲（以空白分隔，可以是空字串）> <服務…>"
read -r -a released <<<"$1"
shift
games=("$@")
name_re='^[a-z][a-z0-9-]*$'
for g in "${games[@]}" "${released[@]}"; do [[ "$g" =~ $name_re ]] || die "遊戲名稱只能是小寫英數與連字號：$g"; done
has() { local x=$1 y; shift; for y in "$@"; do [[ "$x" == "$y" ]] && return 0; done; return 1; }
esc() { # HTML 跳脫，結果放在 $escaped。取代字串要加引號：bash 5.2 起沒加引號的 & 代表比對到的那段
  escaped=${1//&/"&amp;"}
  escaped=${escaped//</"&lt;"}
  escaped=${escaped//>/"&gt;"}
  escaped=${escaped//\"/"&quot;"}
  escaped=${escaped//\'/"&#39;"}
  escaped=${escaped//\{/"&#123;"} # Caddy 把 {…} 當佔位：{file./路徑} 讀主機上的檔、{$VAR} 讀環境變數
  escaped=${escaped//\}/"&#125;"}
}

[[ -f "$template" ]] || die "找不到 $template"
# 每筆目錄印成一行 tab 分隔：id、遊戲、網址、名稱、類型、介紹、縮圖。欄位不對就由 jq 報錯（訊息帶那一筆）。
rows=$(jq -r '
  if (.games | type) != "array" or (.games | length) == 0 then error("games 要是不空的陣列") else .games[] end
  | . as $e
  | if type != "object" then error("每一筆要是物件：\($e | tojson)") else . end
  | if ([("id", "name", "kind", "blurb", "art") as $k | $e[$k] | type == "string" and length > 0] | all) | not
    then error("每一筆都要有 id、name、kind、blurb、art（非空字串）：\($e | tojson)") else . end
  | if ((has("game") and (.game | type) != "string") or (has("path") and (.path | type) != "string"))
    then error("game、path 要是字串：\($e | tojson)") else . end
  | [.id, (.game // .id), (.path // "/\(.game // .id)/"), .name, .kind, .blurb, .art]
  | if any(.[]; test("[\t\n\r]")) then error("欄位不能有 tab 或換行：\($e | tojson)") else . end
  | if any(.[]; test("\\\\")) then error("欄位不能有反斜線（Caddy 會吃掉 \\{ 的反斜線）：\($e | tojson)") else . end
  | @tsv
' "$catalog" 2>&1) || die "讀不懂 $catalog：$rows"

cards='' ids=' ' covered=' ' catgames=' ' unlisted=0
while IFS=$'\t' read -r id game path name kind blurb art; do
  [[ "$id" =~ $name_re ]] || die "$catalog：款式 id 只能是小寫英數與連字號：$id"
  [[ "$game" =~ $name_re ]] || die "$catalog：$id 的遊戲名稱只能是小寫英數與連字號：$game"
  [[ "$ids" != *" $id "* ]] || die "$catalog：款式 id $id 出現兩次（data-testid 會重複）"
  ids+="$id "
  path_re="^/$game/[A-Za-z0-9._~/?=&%-]*\$"
  [[ "$path" =~ $path_re ]] || die "$catalog：$id 的網址要在 /$game/ 底下、只用網址安全的字元：$path"
  if [[ ! "$art" =~ $name_re ]] || ! grep -qF "id=\"art-$art\"" "$template"; then
    die "$catalog：$id 的 art「$art」在 lobby.html 沒有對應的縮圖（id=\"art-$art\"）"
  fi
  catgames+="$game "
  has "$game" "${games[@]}" || continue
  covered+="$game "
  tag=''
  if ! has "$game" "${released[@]}"; then
    tag="<span class=\"tag\" data-testid=\"lobby-unlisted-$id\">預覽版</span>"
    unlisted=1
  fi
  esc "$name"; n=$escaped
  esc "$kind"; k=$escaped
  esc "$blurb"; b=$escaped
  esc "$path"; p=$escaped
  cards+="<li><article class=\"card\" data-testid=\"lobby-card-$id\">
<div class=\"thumb\"><svg viewBox=\"0 0 160 90\" preserveAspectRatio=\"xMidYMid slice\" aria-hidden=\"true\"><use href=\"#art-$art\"/></svg><span class=\"ph\" aria-hidden=\"true\">占位縮圖</span></div>
<div class=\"body\">
<div class=\"head\"><h2>$n</h2><span class=\"kind\">$k</span></div>
<p class=\"blurb\">$b</p>
<div class=\"foot\">$tag<a class=\"btn\" data-testid=\"lobby-start-$id\" href=\"$p\" aria-label=\"開始玩$n\">開始</a></div>
</div>
</article></li>
"
done <<<"$rows"

# 後台（營運後台、GM 後台）：目錄的 backoffice 是名稱與介紹；只列這個環境部署了的（平台服務，deploy/services.json 的 envs 與 server），
# 列在遊戲卡後面，那一格是「開啟」連到 /<id>/，站台設定照遊戲一樣轉送過去（build.sh）。沒部署的整格不列（協調線 2026-12-09 拍板）。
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
  esc "$name"; n=$escaped
  esc "$kind"; k=$escaped
  esc "$blurb"; b=$escaped
  tools+="<li class=\"tool\" data-testid=\"lobby-tool-$id\">
<div class=\"tool-text\"><div class=\"tool-head\"><h3>$n</h3><span class=\"kind\">$k</span></div><p>$b</p></div>
<a class=\"btn\" data-testid=\"lobby-open-$id\" href=\"/$id/\" aria-label=\"開啟$n\">開啟</a>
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

note='' bar_note=''
if ((unlisted)); then
  note='<p class="note" data-testid="lobby-unlisted-note">標<b>預覽版</b>的還沒正式推出，可以先玩。</p>'
  # 手機橫向時標題區只留給讀屏，說明改在頂列右側看得到；讀屏已經讀過上面那句，這份不重複
  bar_note='<span class="bar-note" data-testid="lobby-unlisted-bar-note" aria-hidden="true">預覽版：還沒正式推出，可以先玩</span>'
fi
page=$(<"$template")
page=${page//__LOBBY_NOTE__/"$note"}
page=${page//__LOBBY_BAR_NOTE__/"$bar_note"}
page=${page//__LOBBY_CARDS__/"${cards%$'\n'}"}
page=${page//__LOBBY_TOOLS__/"$section"}
if left=$(grep -nE '__LOBBY_[A-Z_]+__' <<<"$page"); then die "lobby.html 有 render.sh 不認得的佔位：$left"; fi
# 會被 Caddy 換掉的字樣：{ 後面緊接非空白（{path}、{file./路徑}、{$VAR}、{>標頭}…）、\{ \}。
# 目錄的文字已經跳脫成 &#123; &#125;，會對上的只剩樣板自己寫的；CSS 規則一律寫成「{ 空白」或「{」放行尾
if bad=$(grep -nE '\{[^[:space:]]|\\[{}]' <<<"$page"); then
  die "頁面有會被 Caddy 當成佔位換掉的字樣（站台設定把整頁寫在 respond 裡）：$bad"
fi
printf '%s\n' "$page"
