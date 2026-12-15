#!/usr/bin/env bash
# deploy/bundle/check.sh 的回歸測試：照範本產生的部署包要通過；每種違反平台約定的改動都要被擋下，而且說得出是哪一條。
# 用法：deploy/bundle/check.test.sh（從任何目錄都可以；只在暫存目錄裡動檔案）。
set -uo pipefail
here=$(cd "$(dirname "$0")" && pwd)
tmp=$(mktemp -d)
trap 'rm -rf "$tmp"' EXIT

project=arcade-next
image=registry.example.com/arcade-next:sha-0123456 # 部署用的標籤：sha- 加 commit 前 7 碼（deploy/ci/push-image.sh）
domain=arcade-next.example.com
fail=0

# 打包時替每個檔加上延伸屬性（macOS 上從 Finder 或別的程式碰過的檔都會有），macOS 的 tar 沒設 COPYFILE_DISABLE=1 時
# 就會把它們存成 ._<檔名>；沒有 xattr 指令的系統（Linux）原樣交給真的 tar。
real_tar=$(command -v tar)
mkdir -p "$tmp/bin"
cat >"$tmp/bin/tar" <<EOF
#!/usr/bin/env bash
if [[ " \$* " == *" -czf "* ]] && command -v xattr >/dev/null; then
  prev=
  for a in "\$@"; do [[ "\$prev" == -C ]] && find "\$a" -type f -exec xattr -w com.example.check-test 1 {} +; prev=\$a; done
fi
exec "$real_tar" "\$@"
EOF
chmod +x "$tmp/bin/tar"

if ! PATH="$tmp/bin:$PATH" "$here/build.sh" "$project" "$image" "$domain" "$tmp/good" memory-rush >"$tmp/build.log" 2>&1; then
  echo "失敗：範本產生不出部署包"; cat "$tmp/build.log"; exit 1
fi
# 三款都有伺服器時的部署包：百家樂、老虎機還沒宣告 server，這裡先用名字產生，兩條遊戲線一宣告就是這個樣子
if ! PATH="$tmp/bin:$PATH" "$here/build.sh" "$project" "$image" "$domain" "$tmp/multi" baccarat memory-rush slots >"$tmp/build.log" 2>&1; then
  echo "失敗：三款的部署包產生不出來"; cat "$tmp/build.log"; exit 1
fi
# 放了平台服務 GM 後台（deploy/services.json 的 gm）：多一個 GM 自己的範本單元；gmsolo 是百家樂暫停（預備環境的暫停清單）時；
# plat 是兩個平台服務（GM 後台與營運後台）都放
for b in "gm baccarat memory-rush slots gm" "gmsolo memory-rush gm" "plat baccarat memory-rush slots gm backoffice"; do
  read -r -a a <<<"$b"
  if ! PATH="$tmp/bin:$PATH" "$here/build.sh" "$project" "$image" "$domain" "$tmp/${a[0]}" "${a[@]:1}" >"$tmp/build.log" 2>&1; then
    echo "失敗：放了平台服務的部署包（${a[0]}）產生不出來"; cat "$tmp/build.log"; exit 1
  fi
done
[[ -f "$tmp/good/bundle.tar.gz" ]] || { echo "失敗：沒有 bundle.tar.gz"; exit 1; }
if tar -tzf "$tmp/good/bundle.tar.gz" | grep -q '__PROJECT__'; then echo "失敗：壓縮檔裡還有沒換掉的 __PROJECT__"; fail=1; fi
if grep -rqE '__[A-Z_]+__' "$tmp/good/$project" "$tmp/multi/$project" "$tmp/gm/$project" "$tmp/gmsolo/$project" "$tmp/plat/$project"; then echo "失敗：產生的檔案還有沒換掉的佔位"; fail=1; fi
# 預備環境照真正的宣告（deploy/services.json）放兩個後台：GM 後台的伺服器（GM 線：給訪客看的唯讀示範頁）合併後宣告 server，下一次 main 部署就上預備環境
if np=$("$here/../ci/services.sh" next platform 2>"$tmp/svc.err"); then
  for p in gm backoffice; do
    if [[ " $np " == *" $p "* ]]; then echo "通過：預備環境放平台服務 $p"; else echo "失敗：預備環境沒放平台服務 $p（services.sh next platform 是「$np」）"; fail=1; fi
  done
else
  echo "失敗：讀不到預備環境的平台服務："; sed "s/^/  /" "$tmp/svc.err"; fail=1
fi

# 壓縮檔的版面要合平台的 tenant-deploy（aws-infra 的 infra/host/platform/tenant-deploy、docs/host-platform.md「專案的約定」）：
# 根目錄只有 quadlet/、site.caddy、backup.sh（hourly.sh 選配，這裡沒有）；單元檔都在 quadlet/、以專案名稱開頭；沒有符號連結。
# layout <部署包> <除了資料庫、遷移、網路以外的單元檔…>
layout() {
  local x="$tmp/layout" got want b="$tmp/$1"
  shift
  rm -rf "$x"; mkdir -p "$x"
  tar -xzf "$b/bundle.tar.gz" -C "$x" || { echo "失敗：部署包解不開"; fail=1; return; }
  got=$(cd "$x" && find . -mindepth 1 -maxdepth 1 | sed 's#^\./##' | sort | tr '\n' ' ')
  want="backup.sh quadlet site.caddy "
  [[ "$got" == "$want" ]] || { echo "失敗：部署包根目錄要是「$want」，現在是「$got」"; fail=1; }
  got=$(cd "$x" && find quadlet -mindepth 1 2>/dev/null | sed 's#^quadlet/##' | sort | tr '\n' ' ')
  want=$(printf "%s\n" "$project-db.container" "$project-db.volume" "$project-migrate.container" "$project.network" "$@" | sort | tr "\n" " ")
  [[ "$got" == "$want" ]] || { echo "失敗：quadlet/ 要是「$want」，現在是「$got」"; fail=1; }
  [[ -x "$x/backup.sh" ]] || { echo "失敗：backup.sh 要可執行（平台以 root 直接執行它）"; fail=1; }
  [[ -z "$(find "$x" -type l)" ]] || { echo "失敗：部署包裡不能有符號連結"; fail=1; }
  # macOS 的 tar 列出內容時會把 ._ 項目藏起來（併回成延伸屬性），平台主機的 GNU tar 卻會把它解成檔案、整包拒收：直接掃壓縮檔裡的名稱。
  if gzip -dc "$b/bundle.tar.gz" | LC_ALL=C grep -aqE '(^|/)\._'; then
    echo "失敗：部署包夾帶 ._ 檔（macOS 打包要設 COPYFILE_DISABLE=1）"; fail=1
  fi
  ((fail)) || echo "通過：部署包的版面合平台的 tenant-deploy（quadlet/、site.caddy、backup.sh，沒有 ._ 檔；$# 款遊戲）"
}
layout good "$project-memory-rush@.container"
layout multi "$project-memory-rush@.container" "$project-x-baccarat@.container" "$project-x-slots@.container"
layout gm "$project-memory-rush@.container" "$project-x-baccarat@.container" "$project-x-slots@.container" "$project-x-gm@.container"
layout gmsolo "$project-memory-rush@.container" "$project-x-gm@.container"

for b in good multi gm gmsolo plat; do
  if "$here/check.sh" "$tmp/$b/$project" "$project" >"$tmp/good.log" 2>&1; then
    echo "通過：範本產生的部署包（$b）"
  else
    echo "失敗：範本產生的部署包（$b）沒通過"; cat "$tmp/good.log"; fail=1
  fi
done

# 沒收的遊戲不能在部署包裡留下任何東西；多收兩款也不能動到搶記憶體、資料庫、遷移的單元檔（動到會多重啟一次）
if grep -rqiE "baccarat|slots/" "$tmp/good/$project"; then echo "失敗：只收搶記憶體的部署包出現了別款"; fail=1; else echo "通過：只收搶記憶體時沒有別款的東西"; fi
for f in "$tmp/good/$project"/quadlet/*; do
  cmp -s "$f" "$tmp/multi/$project/quadlet/${f##*/}" || { echo "失敗：多收兩款之後 ${f##*/} 不一樣了"; fail=1; }
done

# 平台服務 GM 後台（deploy/README.md「平台服務」）：只有自己的單元，不呼叫遊戲（D-2026-12-10-B-01 丙）
# has_line <名稱> <檔> <整行要等於>：檔裡要有這一行
has_line() {
  if [[ -f "$2" ]] && grep -qxF -- "$3" "$2"; then echo "通過：$1"; else echo "失敗：$1：${2#"$tmp/"} 沒有「$3」"; fail=1; fi
}
q=$tmp/gm/$project/quadlet
# GM 單元只帶伺服器真的讀的變數（這一版只讀 MR_ADDR）與對外服務都要的兩個：沒讀的變數會讓人以為保護已經做了（GM 合併分支的資安審查）。
# 關機期限照程式裡實際的 10 秒寫（platform/gm/cmd/server/main.go），check.sh 拿它比停止等待
gm_keys=$(sed -n 's/^Environment=\([^=]*\)=.*/\1/p' "$q/$project-x-gm@.container" | sort | tr '\n' ' ')
if [[ "$gm_keys" == "GOMEMLIMIT MR_ADDR MR_SHUTDOWN_TIMEOUT_MS MR_TRUSTED_PROXIES " ]]; then echo "通過：GM 單元只帶伺服器讀的與對外服務都要的變數"; else echo "失敗：GM 單元的變數應該只有 GOMEMLIMIT MR_ADDR MR_SHUTDOWN_TIMEOUT_MS MR_TRUSTED_PROXIES，現在是：$gm_keys"; fail=1; fi
has_line "GM 單元：關機期限照程式實際的 10 秒" "$q/$project-x-gm@.container" "Environment=MR_SHUTDOWN_TIMEOUT_MS=10000"
has_line "GM 單元：edge 網路上每個位子一個別名" "$q/$project-x-gm@.container" "Network=edge.network:alias=$project-gm-%i"
has_line "GM 單元：執行檔在 /app/gm/" "$q/$project-x-gm@.container" "Entrypoint=/app/gm/server"
if grep -q 'jwt_secret' "$q/$project-x-gm@.container"; then echo "失敗：GM 單元拿到遊戲的 JWT 密鑰"; fail=1; else echo "通過：GM 單元不拿遊戲的 JWT 密鑰"; fi
# 不呼叫遊戲：放了 GM 的部署包也沒有權杖、網址、網段、內部端點、私有網路與 drop-in（GM 顯示百家樂沒部署）
for b in gm gmsolo; do
  if grep -rqE 'gm_token|MR_GM_(TOKEN|BACCARAT_URL|PEER_NET|ADDR)|gm-net' "$tmp/$b/$project" || [[ -n "$(find "$tmp/$b/$project" -mindepth 2 -type d)" ]]; then
    echo "失敗：放了 GM 的部署包（$b）有權杖、網址、網段、私有網路或 drop-in"; fail=1
  else
    echo "通過：放了 GM 的部署包（$b）沒有權杖、網址、網段、私有網路與 drop-in"
  fi
done
# 放了 GM 也不動既有的單元檔（只多 GM 自己的單元；動到單元檔會多換一次位子）
for f in "$tmp/multi/$project"/quadlet/*; do
  cmp -s "$f" "$tmp/gm/$project/quadlet/${f##*/}" || { echo "失敗：放了 GM 之後 ${f##*/} 不一樣了"; fail=1; }
done
# 沒放 GM 就沒有權杖、私有網路與 drop-in
if grep -rqE 'gm_token|MR_GM|gm-net' "$tmp/multi/$project" || [[ -n "$(find "$tmp/multi/$project" -name '*.d')" ]]; then
  echo "失敗：沒放 GM 的部署包有 GM 的權杖、網路或 drop-in"; fail=1
else
  echo "通過：沒放 GM 時沒有它的權杖、私有網路與 drop-in"
fi
# 大廳：部署了的後台是「開啟」連到 /gm/、站台照遊戲一樣轉送；沒部署的營運後台不列、也不預留
s=$tmp/gm/$project/site.caddy
if grep -qE 'data-testid="lobby-open-gm" href="/gm/"' "$s"; then echo "通過：大廳的 GM 後台連到 /gm/"; else echo "失敗：大廳的 GM 後台沒連到 /gm/"; fail=1; fi
if grep -qE '^[[:space:]]*handle_path /gm/\*' "$s"; then echo "通過：/gm/ 轉送給 GM"; else echo "失敗：/gm/ 沒有轉送"; fail=1; fi
if grep -qE 'lobby-tool-backoffice|/backoffice/|建置中|@building-' "$s"; then echo "失敗：沒部署的營運後台還列在大廳或站台設定"; fail=1; else echo "通過：沒部署的營運後台不列、不預留"; fi
# 營運後台（deploy/services.json 的 backoffice）：放了就是大廳的「開啟」連到 /backoffice/、站台照遊戲一樣轉送；單元只有它自己的一個
s=$tmp/plat/$project/site.caddy
if grep -qE 'data-testid="lobby-open-backoffice" href="/backoffice/"' "$s"; then echo "通過：大廳的營運後台連到 /backoffice/"; else echo "失敗：大廳的營運後台沒連到 /backoffice/"; fail=1; fi
if grep -qE '^[[:space:]]*handle_path /backoffice/\*' "$s"; then echo "通過：/backoffice/ 轉送給營運後台"; else echo "失敗：/backoffice/ 沒有轉送"; fail=1; fi
bo_found=("$tmp/plat/$project/quadlet/"*backoffice*)
bo_units=0
for u in "${bo_found[@]}"; do [[ -e "$u" ]] && bo_units=$((bo_units + 1)); done
if [[ "$bo_units" == 1 && -f "$tmp/plat/$project/quadlet/$project-x-backoffice@.container" ]]; then
  echo "通過：營運後台只有自己的一個範本單元"
else
  echo "失敗：營運後台的單元應該恰好一個（$project-x-backoffice@.container），現在 $bo_units 個"; fail=1
fi
if grep -qE 'lobby-tools|lobby-tool-|建置中|@building-' "$tmp/multi/$project/site.caddy"; then echo "失敗：沒部署後台的部署包還有後台區或預留"; fail=1; else echo "通過：沒部署後台時大廳沒有後台區、站台沒有預留"; fi
# 正式環境放 GM 後台（envs 有 prod，裁決 D-2026-12-11-B-01）：這一版是唯讀示範頁，伺服器只收讀取、沒有任何寫入路徑（GM 線 GR5）。
# 正式包收得下它、check.sh 放行；單元恰好一個、帶 edge 的固定位址、不拿秘密與 GM 的變數，大廳的「開啟」連到 /gm/
if ! "$here/build.sh" arcade "$image" arcade.example.com "$tmp/prod-gm" baccarat memory-rush slots gm >"$tmp/prod-gm.log" 2>&1; then
  echo "失敗：正式環境放了 GM 後台的部署包產生不出來"; sed "s/^/  /" "$tmp/prod-gm.log"; fail=1
else
  pg="$tmp/prod-gm/arcade"
  if "$here/check.sh" "$pg" arcade >"$tmp/prod-gm.log" 2>&1; then echo "通過：check.sh 放行放了 GM 的正式包"; else echo "失敗：check.sh 擋下放了 GM 的正式包："; sed "s/^/  /" "$tmp/prod-gm.log"; fail=1; fi
  pu=("$pg/quadlet/"*-x-gm@*)
  if [[ ${#pu[@]} == 1 && -f "$pg/quadlet/arcade-x-gm@.container" ]]; then echo "通過：正式包有 GM 的單元，恰好一個"; else echo "失敗：正式包的 GM 單元應該恰好一個（arcade-x-gm@.container）：${pu[*]}"; fail=1; fi
  has_line "正式包的 GM 帶 edge 的固定位址" "$pg/quadlet/arcade-x-gm@.container" "Environment=MR_TRUSTED_PROXIES=172.30.0.2"
  if grep -q '^Secret=' "$pg/quadlet/arcade-x-gm@.container"; then echo "失敗：正式包的 GM 單元拿了秘密"; fail=1; else echo "通過：正式包的 GM 單元不拿秘密"; fi
  if grep -rqE 'gm_token|MR_GM' "$pg/quadlet"; then echo "失敗：正式包放了 GM 之後有 GM 的權杖或變數"; fail=1; else echo "通過：正式包放了 GM 也沒有 GM 的權杖與變數"; fi
  if grep -qE 'data-testid="lobby-open-gm" href="/gm/"' "$pg/site.caddy"; then echo "通過：正式大廳的 GM 後台連到 /gm/"; else echo "失敗：正式大廳的 GM 後台沒連到 /gm/"; fail=1; fi
fi
# 宣告沒列 prod 的平台服務照舊進不了正式包：換一份 gm 只有 next 的宣告（deploy/ci/services.sh 讀 DEPLOY_SERVICES），build.sh 與 check.sh 兩道都擋
jq '(.services[] | select(.id == "gm") | .envs) = ["next"]' "$here/../services.json" >"$tmp/next-only.json" || { echo "失敗：產生不出只放預備的宣告"; fail=1; }
if DEPLOY_SERVICES="$tmp/next-only.json" "$here/build.sh" arcade "$image" arcade.example.com "$tmp/prod-gm-next-only" memory-rush gm >"$tmp/bad.log" 2>&1; then
  echo "失敗：宣告只放預備的 GM 進了正式環境的部署包"; fail=1
elif ! grep -q 'envs' "$tmp/bad.log" || [[ -e "$tmp/prod-gm-next-only" ]]; then
  echo "失敗：正式環境收只放預備的服務，訊息要提到 envs、而且不留下輸出目錄："; sed "s/^/  /" "$tmp/bad.log"; fail=1
else
  echo "通過：build.sh 不把宣告只放預備的服務放進正式包"
fi
if [[ -d "$tmp/prod-gm/arcade" ]]; then
  cp -R "$tmp/prod-gm/arcade" "$tmp/case-gm-next-only"
  if DEPLOY_SERVICES="$tmp/next-only.json" "$here/check.sh" "$tmp/case-gm-next-only" arcade >"$tmp/bad.log" 2>&1; then
    echo "失敗：check.sh 放行了正式包裡宣告只放預備的 GM"; fail=1
  elif ! grep -q 'gm 不放進 prod 環境' "$tmp/bad.log"; then
    echo "失敗：check.sh 擋下了，但訊息沒提到「gm 不放進 prod 環境」："; sed "s/^/  /" "$tmp/bad.log"; fail=1
  else
    echo "通過：check.sh 擋下正式包裡宣告只放預備的服務"
  fi
fi
# 營運後台放正式環境（envs 有 prod；資安審查 2026-12-11 的條件：限流照來源算，D 線那顆先合併）：
# 正式包收得下它、單元只有一個、帶 edge 的固定位址（伺服器拿它認訪客來源），大廳的「開啟」連到 /backoffice/
if ! "$here/build.sh" arcade "$image" arcade.example.com "$tmp/prod-bo" baccarat memory-rush slots backoffice >"$tmp/bo.log" 2>&1; then
  echo "失敗：正式環境放了營運後台的部署包產生不出來"; sed "s/^/  /" "$tmp/bo.log"; fail=1
else
  pb="$tmp/prod-bo/arcade"
  pb_units=("$pb/quadlet/"*backoffice*)
  if [[ ${#pb_units[@]} == 1 && -f "$pb/quadlet/arcade-x-backoffice@.container" ]]; then echo "通過：正式包有營運後台的單元，恰好一個"; else echo "失敗：正式包的營運後台單元應該恰好一個（arcade-x-backoffice@.container）：${pb_units[*]}"; fail=1; fi
  if grep -qx 'Environment=MR_TRUSTED_PROXIES=172.30.0.2' "$pb/quadlet/arcade-x-backoffice@.container"; then echo "通過：正式包的營運後台帶 edge 的固定位址（限流照來源算）"; else echo "失敗：正式包的營運後台沒帶 MR_TRUSTED_PROXIES=172.30.0.2"; fail=1; fi
  if grep -qE 'data-testid="lobby-open-backoffice" href="/backoffice/"' "$pb/site.caddy"; then echo "通過：正式大廳的營運後台連到 /backoffice/"; else echo "失敗：正式大廳的營運後台沒連到 /backoffice/"; fail=1; fi
  if grep -qE 'lobby-(tool|open)-gm' "$pb/site.caddy"; then echo "失敗：正式大廳列了 GM 後台（這一包沒放 GM，大廳只列放了的後台）"; fail=1; else echo "通過：正式大廳只列放了的後台（沒有 GM）"; fi
  # 正式環境照舊示範資料（ADR-0006 決策 5：平台修好前沒有到遊戲的連線）
  has_line "正式包的營運後台：環境是 prod（示範資料）" "$pb/quadlet/arcade-x-backoffice@.container" "Environment=MR_STAGE=prod"
fi
# 環境與部署版本（驗收 d-backoffice-real BR7、裁決 D-2026-12-11-D-01）：預備站的營運後台跑正式模式，把部署版本當成唯一允許的版本；
# 遊戲的單元給同一個值（映像的標籤）。GM 不讀它，所以不給（上面的 GM 變數名單照舊）
tag=${image##*:}
qp=$tmp/plat/$project/quadlet
has_line "預備包的營運後台：環境是 next（正式模式）" "$qp/$project-x-backoffice@.container" "Environment=MR_STAGE=next"
for u in "$project-x-backoffice@.container" "$project-memory-rush@.container" "$project-x-slots@.container" "$project-x-baccarat@.container"; do
  has_line "${u%@.container} 的部署版本是映像的標籤" "$qp/$u" "Environment=MR_BUILD_VERSION=$tag"
done
if grep -q 'MR_STAGE' "$qp/$project-x-slots@.container" "$qp/$project-memory-rush@.container" "$qp/$project-x-gm@.container"; then
  echo "失敗：營運後台以外的單元帶了 MR_STAGE"; fail=1
else
  echo "通過：只有營運後台的單元帶 MR_STAGE"
fi
# 營運後台的統計連線（驗收 d-backoffice-real BR13、ADR-0006）：預備包裡 deploy/next-stats-games.txt 列的百家樂帶統計監聽的六行，
# 營運後台帶自己的內部連線憑證與百家樂的營運金鑰；沒列的遊戲與 GM 一行都沒有。正式包裡任何單元都沒有
for l in "Environment=MR_STATS_PORT=9100" "Environment=MR_EDGE_NET=172.30.0.0/24" "Environment=MR_PROJECT=$project" "Environment=MR_SLOT=%i" \
  "Secret=${project}_svc_baccarat,type=mount,target=/run/secrets/svc" "Secret=${project}_ops_key_baccarat,type=env,target=MR_OPS_KEY"; do
  has_line "預備包的百家樂接上統計：$l" "$qp/$project-x-baccarat@.container" "$l"
done
has_line "預備包的營運後台掛自己的內部連線憑證" "$qp/$project-x-backoffice@.container" "Secret=${project}_svc_backoffice,type=mount,target=/run/secrets/svc"
has_line "預備包的營運後台拿百家樂的營運金鑰" "$qp/$project-x-backoffice@.container" "Secret=${project}_ops_key_baccarat,type=env,target=MR_OPS_KEY_BACCARAT"
stats_re='^(Environment|Secret)=.*(MR_STATS_PORT|MR_EDGE_NET|MR_PROJECT|MR_SLOT|MR_OPS_KEY|_svc_|_ops_key_|type=mount)' # 只看設定行：範本的註解會提到這些名字
if grep -qE "$stats_re" "$qp/$project-x-slots@.container" "$qp/$project-memory-rush@.container" "$qp/$project-x-gm@.container"; then
  echo "失敗：沒列在清單的遊戲或 GM 帶了統計連線的行"; fail=1
else
  echo "通過：沒列在清單的遊戲與 GM 沒有統計連線的行"
fi
for b in prod-bo prod-gm; do
  if [[ -d "$tmp/$b/arcade" ]] && ! grep -rqE "$stats_re" "$tmp/$b/arcade/quadlet"; then
    echo "通過：正式包（$b）沒有統計連線的行與內部連線憑證（ADR-0006 決策 5）"
  else
    echo "失敗：正式包（$b）有統計連線的行，或沒產生出來"; fail=1
  fi
done
# 清單換一份（NEXT_STATS_GAMES，同 DEPLOY_SERVICES）：空的就誰都不接、後台不拿秘密；寫了不是遊戲的就不產生；
# 寫了搶記憶體（它自己的範本沒有統計連線的佔位）就被 check.sh 擋，不會默默少接
: >"$tmp/stats-none.txt"
if NEXT_STATS_GAMES="$tmp/stats-none.txt" "$here/build.sh" "$project" "$image" "$domain" "$tmp/stats-none" baccarat memory-rush slots gm backoffice >"$tmp/build.log" 2>&1 &&
  ! grep -rqE "$stats_re" "$tmp/stats-none/$project/quadlet"; then
  echo "通過：清單是空的時誰都不接，營運後台不拿秘密"
else
  echo "失敗：清單是空的時應該產生得出來、而且沒有統計連線的行："; sed 's/^/  /' "$tmp/build.log"; fail=1
fi
printf 'gm\n' >"$tmp/stats-gm.txt"
if NEXT_STATS_GAMES="$tmp/stats-gm.txt" "$here/build.sh" "$project" "$image" "$domain" "$tmp/stats-gm" baccarat memory-rush gm backoffice >"$tmp/bad.log" 2>&1; then
  echo "失敗：清單寫了不是遊戲的 gm 卻產生出來了"; fail=1
elif grep -q '它不是遊戲' "$tmp/bad.log"; then echo "通過：清單寫了不是遊戲的服務就不產生"; else echo "失敗：清單寫了 gm，訊息沒提到「它不是遊戲」："; sed 's/^/  /' "$tmp/bad.log"; fail=1; fi
printf 'baccarat\nmemory-rush\n' >"$tmp/stats-mr.txt"
if NEXT_STATS_GAMES="$tmp/stats-mr.txt" "$here/build.sh" "$project" "$image" "$domain" "$tmp/stats-mr" baccarat memory-rush backoffice >"$tmp/bad.log" 2>&1; then
  echo "失敗：清單寫了範本沒有佔位的搶記憶體卻產生出來了"; fail=1
elif grep -q 'memory-rush 列在 deploy/next-stats-games.txt，單元卻沒有統計連線的行' "$tmp/bad.log"; then echo "通過：清單上的遊戲沒接上就擋"; else echo "失敗：清單寫了搶記憶體，訊息不對："; sed 's/^/  /' "$tmp/bad.log"; fail=1; fi
# 部署版本取自標籤：只有摘要、沒有標籤的映像不收（不然遊戲回報的版本與後台允許的版本對不起來）
digest_only="${image%:*}@sha256:0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef"
if "$here/build.sh" "$project" "$digest_only" "$domain" "$tmp/digest-only" memory-rush >"$tmp/bad.log" 2>&1; then
  echo "失敗：只有摘要的映像產生了部署包（部署版本無從取得）"; fail=1
elif ! grep -q 'MR_BUILD_VERSION' "$tmp/bad.log"; then
  echo "失敗：只有摘要的映像被擋下了，但訊息沒提到 MR_BUILD_VERSION："; sed "s/^/  /" "$tmp/bad.log"; fail=1
else
  echo "通過：只有摘要、沒有標籤的映像不收"
fi
if "$here/build.sh" "$project" "${image%:*}:sha-1a2b3c4@sha256:0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef" "$domain" "$tmp/tag-digest" memory-rush backoffice >"$tmp/build.log" 2>&1; then
  has_line "標籤加摘要的映像：部署版本只取標籤" "$tmp/tag-digest/$project/quadlet/$project-x-backoffice@.container" "Environment=MR_BUILD_VERSION=sha-1a2b3c4"
else
  echo "失敗：標籤加摘要的映像產生不出部署包："; sed "s/^/  /" "$tmp/build.log"; fail=1
fi
# 預備環境的部署版本要是 sha- 加 7 位十六進位：營運後台的允許版本照這個格式，不合就不啟動（裁決 D-2026-12-11-D-01）。
# 打包時就擋，不等部署上去才發現後台起不來（B 顆快審）。正式環境的後台是示範資料、不讀它，不限格式
sha40=0123456789abcdef0123456789abcdef01234567
if "$here/build.sh" "$project" "${image%:*}:$sha40" "$domain" "$tmp/next-sha40" memory-rush backoffice >"$tmp/bad.log" 2>&1; then
  echo "失敗：預備環境的映像標籤是 40 位的提交編號，部署包照樣產生（營運後台會拒絕啟動）"; fail=1
elif ! grep -q "MR_BUILD_VERSION=$sha40.*sha-" "$tmp/bad.log"; then
  echo "失敗：預備環境 40 位的標籤被擋下了，但訊息沒講要 sha- 的格式："; sed "s/^/  /" "$tmp/bad.log"; fail=1
else
  echo "通過：預備環境的部署版本不是 sha- 加 7 位十六進位就不收"
fi
if "$here/build.sh" arcade "${image%:*}:$sha40" arcade.example.com "$tmp/prod-sha40" memory-rush backoffice >"$tmp/build.log" 2>&1; then
  has_line "正式環境的部署版本不限格式" "$tmp/prod-sha40/arcade/quadlet/arcade-x-backoffice@.container" "Environment=MR_BUILD_VERSION=$sha40"
else
  echo "失敗：正式環境 40 位的標籤產生不出部署包："; sed "s/^/  /" "$tmp/build.log"; fail=1
fi
# 標籤裡有兩個連續底線就不收：範本的佔位符都是 __名字__，標籤會原樣填進單元（B 顆快審）
if "$here/build.sh" arcade "${image%:*}:v1__PROJECT__" arcade.example.com "$tmp/dunder" memory-rush >"$tmp/bad.log" 2>&1; then
  echo "失敗：標籤含 __ 的映像產生了部署包"; fail=1
elif ! grep -q '__' "$tmp/bad.log"; then
  echo "失敗：標籤含 __ 被擋下了，但訊息沒講原因："; sed "s/^/  /" "$tmp/bad.log"; fail=1
else
  echo "通過：標籤含兩個連續底線（範本的佔位符）就不收"
fi
if ! "$here/build.sh" arcade "$image" arcade.example.com "$tmp/prod" baccarat memory-rush slots >"$tmp/build.log" 2>&1; then
  echo "失敗：正式環境的三款部署包產生不出來"; cat "$tmp/build.log"; fail=1
elif grep -rqE 'gm_token|MR_GM' "$tmp/prod/arcade"; then
  echo "失敗：正式環境的部署包有 GM 的權杖"; fail=1
else
  echo "通過：正式環境的部署包沒有 GM 的權杖"
fi
# 試營運（修憲 2026-12-10）：上架清單標 stage: trial 的，build.sh 經 services.sh trial 交給大廳，正式站那幾款標「試營運」、不標預覽版
printf '%s' '{"games":[{"id":"baccarat","stage":"trial"},{"id":"memory-rush","stage":"trial"},"slots"]}' >"$tmp/manifest-trial.json"
if ! RELEASE_MANIFEST=$tmp/manifest-trial.json "$here/build.sh" arcade "$image" arcade.example.com "$tmp/prod-trial" baccarat memory-rush slots >"$tmp/build.log" 2>&1; then
  echo "失敗：上架清單有試營運時，正式環境的部署包產生不出來"; cat "$tmp/build.log"; fail=1
else
  s=$tmp/prod-trial/arcade/site.caddy
  got=$(grep -oE 'data-testid="lobby-trial-[a-z0-9-]+"' "$s" | grep -vE 'lobby-trial-(bar-)?note"' | sort -u | tr '\n' ' ')
  if [[ "$got" == 'data-testid="lobby-trial-baccarat" data-testid="lobby-trial-memory-rush" ' ]] && ! grep -q '預覽版' "$s"; then
    echo "通過：上架清單標試營運的兩款，正式站大廳標「試營運」，正式上架的那款與預覽版都沒有"
  else
    echo "失敗：正式站大廳的試營運標籤要恰好是百家樂與搶記憶體、沒有預覽版（目前「$got」）"; fail=1
  fi
fi
# check.sh 自己擋：任何部署包、任何單元都不能帶平台服務的權杖、網址、網段或內部端點（服務清單照 deploy/services.json）
# leak_case <名稱> <部署包> <專案> <單元檔> <要加的行>
leak_case() {
  local d=$tmp/leak
  rm -rf "$d"; cp -R "$2" "$d"
  printf '[Container]\n%s\n' "$5" >>"$d/quadlet/$4"
  if "$here/check.sh" "$d" "$3" >"$tmp/leak.log" 2>&1; then
    echo "失敗：「$1」沒被擋下"; fail=1
  elif grep -q '不給平台服務 gm' "$tmp/leak.log"; then
    echo "通過：擋下「$1」"
  else
    echo "失敗：「$1」被擋下了，但訊息不對："; sed 's/^/  /' "$tmp/leak.log"; fail=1
  fi
}
leak_case "正式環境的部署包有 GM 的權杖與網址" "$tmp/prod/arcade" arcade "arcade-x-slots@.container" \
  $'Secret=arcade_gm_token,type=env,target=MR_GM_TOKEN\nEnvironment=MR_GM_BACCARAT_URL=http://arcade-baccarat-gm:9091'
leak_case "正式環境的部署包只有 GM 權杖的變數名" "$tmp/prod/arcade" arcade "arcade-x-slots@.container" \
  'Secret=arcade_jwt_secret,type=env,target=MR_GM_TOKEN'
leak_case "預備環境的 GM 拿了權杖與網址" "$tmp/gm/$project" "$project" "$project-x-gm@.container" \
  $'Secret='"$project"$'_gm_token,type=env,target=MR_GM_TOKEN\nEnvironment=MR_GM_BACCARAT_URL=http://'"$project"'-baccarat-gm:9091'
leak_case "百家樂暫停時 GM 拿了網段" "$tmp/gmsolo/$project" "$project" "$project-x-gm@.container" 'Environment=MR_GM_PEER_NET=10.250.1.0/24'
leak_case "正式環境的部署包一行兩個秘密" "$tmp/prod/arcade" arcade "arcade-x-slots@.container" \
  'Secret=arcade_jwt_secret,type=env,target=MR_X arcade_gm_token,type=env,target=MR_GM_TOKEN'

# 服務清單由呼叫端給（deploy/ci/services.sh）；寫錯就不產生
bad_games() { # bad_games <名稱> <訊息要含> <遊戲…>
  local name=$1 want=$2
  shift 2
  if "$here/build.sh" "$project" "$image" "$domain" "$tmp/bad" "$@" >"$tmp/bad.log" 2>&1; then
    echo "失敗：「$name」沒被擋下"; fail=1
  elif ! grep -q -- "$want" "$tmp/bad.log" || [[ -e "$tmp/bad" ]]; then
    echo "失敗：「$name」的訊息要含「$want」、而且不留下輸出目錄："; sed "s/^/  /" "$tmp/bad.log"; fail=1
  else
    echo "通過：擋下「$name」"
  fi
}
bad_games "沒給遊戲" "用法"
bad_games "沒有搶記憶體（資料庫是它的）" "memory-rush" baccarat slots
bad_games "遊戲名稱不合法" "遊戲名稱" memory-rush "../x"
bad_games "同一款給兩次" "兩次" memory-rush slots slots
bad_games "不認得的服務" "既不是" memory-rush nope
if "$here/build.sh" arcade-dev "$image" "$domain" "$tmp/bad" memory-rush >"$tmp/bad.log" 2>&1 || ! grep -q '專案' "$tmp/bad.log" || [[ -e "$tmp/bad" ]]; then
  echo "失敗：「專案不是預備也不是正式」要擋下、訊息提到專案、不留下輸出目錄："; sed "s/^/  /" "$tmp/bad.log"; fail=1
else
  echo "通過：擋下「專案不是預備也不是正式（不知道放哪個環境）」"
fi

# 案例：名稱｜要對產生出的目錄做的改動（在該目錄裡執行）｜擋下時輸出要包含的字
cases=(
  "少了記憶體上限|sed -i.bak '/^MemoryMax=/d' quadlet/$project-db.container|MemoryMax"
  "少了 CPU 上限|sed -i.bak '/^CPUQuota=/d' quadlet/$project-memory-rush@.container|CPUQuota"
  "對外發布埠|printf 'PublishPort=8080:8080\n' >>quadlet/$project-db.container|PublishPort"
  "映像用 latest|sed -i.bak 's#^Image=.*#Image=docker.io/library/postgres:latest#' quadlet/$project-db.container|latest"
  "映像沒有標籤|sed -i.bak 's#^Image=.*#Image=docker.io/library/postgres#' quadlet/$project-db.container|標籤"
  "quadlet/ 裡的檔名不是專案名稱開頭|mv quadlet/$project-db.volume quadlet/other-db.volume|開頭"
  "對外服務不是範本單元|mv quadlet/$project-memory-rush@.container quadlet/$project-memory-rush.container|範本"
  "對外服務沒有健康檢查|sed -i.bak '/^HealthCmd=/d' quadlet/$project-memory-rush@.container|HealthCmd"
  "對外服務沒有 Notify=healthy|sed -i.bak '/^Notify=/d' quadlet/$project-memory-rush@.container|Notify=healthy"
  "對外服務沒有 edge 網路的別名|sed -i.bak 's/^Network=edge.network:alias=.*/Network=edge.network/' quadlet/$project-memory-rush@.container|edge.network:alias="
  "對外服務的別名寫成 NetworkAlias（套在每一條網路上）|perl -pi -e 's/^Network=edge.network:alias=(.*)/Network=edge.network\nNetworkAlias=\$1/' quadlet/$project-memory-rush@.container|edge.network:alias="
  "管理埠綁到容器外|sed -i.bak 's/^Environment=MR_ADMIN_ADDR=.*/Environment=MR_ADMIN_ADDR=0.0.0.0:9090/' quadlet/$project-memory-rush@.container|MR_ADMIN_ADDR"
  "停止等待不比關機總期限長|sed -i.bak 's/^StopTimeout=.*/StopTimeout=60/' quadlet/$project-memory-rush@.container|StopTimeout"
  "systemd 的停止期限比容器的短|sed -i.bak 's/^TimeoutStopSec=.*/TimeoutStopSec=100/' quadlet/$project-memory-rush@.container|TimeoutStopSec"
  # 拿資料庫連線字串的容器只接受 SCRAM 驗證（#114 P-26）：伺服器另外寫死在程式裡，遷移工具只靠這個環境變數
  "遷移容器沒限制資料庫的驗證方式|sed -i.bak '/^Environment=PGREQUIREAUTH=/d' quadlet/$project-migrate.container|PGREQUIREAUTH"
  "伺服器的資料庫驗證方式放寬到明文密碼|sed -i.bak 's/^Environment=PGREQUIREAUTH=.*/Environment=PGREQUIREAUTH=password,scram-sha-256/' quadlet/$project-memory-rush@.container|PGREQUIREAUTH"
  "資料庫掛上對外網路|printf '[Container]\nNetwork=edge.network\n' >>quadlet/$project-db.container|edge.network"
  "信任的代理寫成名稱|sed -i.bak 's/^Environment=MR_TRUSTED_PROXIES=.*/Environment=MR_TRUSTED_PROXIES=edge-caddy/' quadlet/$project-memory-rush@.container|MR_TRUSTED_PROXIES"
  "沒設信任的代理|sed -i.bak '/^Environment=MR_TRUSTED_PROXIES=/d' quadlet/$project-memory-rush@.container|MR_TRUSTED_PROXIES"
  "開了測試模式|printf '[Container]\nEnvironment=MR_TEST_MODE=1\n' >>quadlet/$project-memory-rush@.container|MR_TEST_MODE"
  "本專案映像用 shell 形式的健康檢查|sed -i.bak 's#^HealthCmd=.*#HealthCmd=/app/bin/healthcheck#' quadlet/$project-memory-rush@.container|CMD /app/"
  "健康檢查寫成一個元素的 JSON 陣列（podman 當成 shell 形式）|sed -i.bak 's#^HealthCmd=.*#HealthCmd=[\"/app/bin/healthcheck\"]#' quadlet/$project-memory-rush@.container|CMD /app/"
  "健康檢查寫成 CMD 開頭的 JSON 陣列（podman 整串當成一個指令）|sed -i.bak 's#^HealthCmd=.*#HealthCmd=[\"CMD\",\"/app/bin/healthcheck\"]#' quadlet/$project-memory-rush@.container|CMD /app/"
  "站台設定沒帶 X-Real-IP|sed -i.bak '/X-Real-IP/d' site.caddy|X-Real-IP"
  "站台設定沒擋管理路徑|sed -i.bak '/@internal/d' site.caddy|/metrics"
  "前綴底下沒擋管理路徑|sed -i.bak 's#(memory-rush/+)?##' site.caddy|/memory-rush/metrics"
  "管理路徑分大小寫|sed -i.bak 's#internal (?i)#internal #' site.caddy|(?i)"
  "名稱後接其他字元的管理路徑沒擋|sed -i.bak 's#\[^a-z0-9_-]#/#' site.caddy|metrics;x"
  "管理路徑擋到遊戲自己的檔案|sed -i.bak 's#(\[^a-z0-9_-]#(.#' site.caddy|debugger.js"
  "WebSocket 那段的健康檢查改看 /readyz|sed -i.bak 's#health_uri /healthz#health_uri /readyz#' site.caddy|WebSocket 那段的健康檢查"
  "其餘請求那段的健康檢查改看 /healthz|sed -i.bak 's#health_uri /readyz#health_uri /healthz#' site.caddy|其餘請求那段的健康檢查"
  "WebSocket 那段沒帶 X-Real-IP|awk '/header_up X-Real-IP/ && !d { d = 1; next } 1' site.caddy >x.tmp && mv x.tmp site.caddy|WebSocket 那段沒帶"
  "一行寫法的 reverse_proxy 沒帶 X-Real-IP|awk '/^\thandle @lobby \{/ { print \"\thandle /extra {\"; print \"\t\treverse_proxy $project-memory-rush-a:8080\"; print \"\t}\" } 1' site.caddy >x.tmp && mv x.tmp site.caddy|reverse_proxy（other）沒帶"
  "X-Real-IP 的值不是 {client_ip}|sed -i.bak 's#header_up X-Real-IP {client_ip}#header_up X-Real-IP {http.request.header.X-Forwarded-For}#' site.caddy|恰好一行 header_up X-Real-IP {client_ip}"
  "X-Real-IP 用附加的寫法|sed -i.bak 's#header_up X-Real-IP#header_up +X-Real-IP#' site.caddy|+x-real-ip"
  "少了結尾斜線不轉址|sed -i.bak '/redir \/memory-rush /d' site.caddy|308"
  "補斜線時丟掉查詢字串|sed -i.bak 's#/memory-rush/{?query} 308#/memory-rush/ 308#' site.caddy|查詢字串"
  "前綴沒剝掉|sed -i.bak 's#handle_path /memory-rush/\*#handle /memory-rush/*#' site.caddy|handle_path"
  "根目錄又轉址到遊戲|awk '/^\thandle @lobby \{/ { print; print \"\t\tredir * /memory-rush/ 302\"; next } 1' site.caddy >x.tmp && mv x.tmp site.caddy|不再轉址"
  "大廳也收 POST|sed -i.bak 's/method GET HEAD/method GET HEAD POST/' site.caddy|@lobby 要恰好是"
  "大廳不限根目錄|sed -i.bak 's#^\([[:space:]]*\)path /\$#\1path /*#' site.caddy|@lobby 要恰好是"
  "根目錄沒有大廳|sed -i.bak 's/handle @lobby {/handle @lobbyx {/' site.caddy|handle @lobby"
  "大廳沒有 CSP|sed -i.bak '/Content-Security-Policy/d' site.caddy|CSP"
  "大廳的 CSP 放行同源的腳本|sed -i.bak \"s#default-src 'none';#default-src 'self';#\" site.caddy|CSP"
  "大廳的 CSP 放行外部網址的圖|sed -i.bak \"s#img-src data:;#img-src data: https:;#\" site.caddy|CSP"
  "大廳的 CSP 放行同源的圖|sed -i.bak \"s#img-src data:;#img-src 'self' data:;#\" site.caddy|CSP"
  "大廳的 CSP 放行腳本|sed -i.bak \"s#img-src data:;#img-src data:; script-src 'unsafe-inline';#\" site.caddy|CSP"
  "大廳頁引用外部網址的圖|sed -i.bak 's#<title>Realtime Arcade#<title>url(https://x.test/a.png)#' site.caddy|內嵌圖以外"
  "大廳沒標 HTML|sed -i.bak '/header Content-Type/d' site.caddy|Content-Type"
  "大廳的結尾標記有縮排|sed -i.bak 's/^LOBBY_HTML 200\$/    LOBBY_HTML 200/' site.caddy|行首"
  "大廳的 heredoc 沒有結尾|sed -i.bak '/^LOBBY_HTML 200\$/d' site.caddy|-unterminated-"
  "站台設定多一段 heredoc|awk '/^\thandle @lobby \{/ { print \"\thandle /x {\"; print \"\t\trespond <<OTHER\"; print \"hi\"; print \"OTHER 200\"; print \"\t}\" } 1' site.caddy >x.tmp && mv x.tmp site.caddy|只能有一段 heredoc"
  "大廳少了 data-testid=lobby|sed -i.bak 's/data-testid=\"lobby\"/data-testid=\"lobbyx\"/' site.caddy|data-testid"
  "大廳沒有純積分聲明|sed -i.bak 's/純積分，無儲值、無兌換/純積分/g' site.caddy|B13"
  "大廳頁有 Caddy 的佔位|sed -i.bak 's#<title>Realtime Arcade#<title>{path}#' site.caddy|佔位"
  "大廳頁有讀主機檔案的 Caddy 佔位|sed -i.bak 's#<title>Realtime Arcade#<title>{file./etc/hostname}#' site.caddy|佔位"
  "大廳頁有讀請求標頭的 Caddy 佔位|sed -i.bak 's#<title>Realtime Arcade#<title>{>X-Real-IP}#' site.caddy|佔位"
  "大廳沒列搶記憶體|sed -i.bak '/lobby-start-memory-rush/d' site.caddy|沒有連到 /memory-rush/"
  "大廳連到沒放的遊戲|sed -i.bak 's#href=\"/memory-rush/\"#href=\"/slots/\"#' site.caddy|只能連到"
  "改寫轉給上游的 Host|sed -i.bak 's#lb_try_duration 5s#header_up Host {upstream_hostport}#' site.caddy|Host"
  "站台上游對不上單元的別名|sed -i.bak 's/memory-rush-a:8080/memory-rash-a:8080/' site.caddy|上游"
  "內部網路沒設 Internal|sed -i.bak '/^Internal=/d' quadlet/$project.network|Internal"
  "秘密名稱用連字號（平台建的是 <專案>_<名稱>）|sed -i.bak 's/^Secret=${project}_db_password,/Secret=$project-db-password,/' quadlet/$project-db.container|podman secret"
  "秘密名稱不是這個專案的|sed -i.bak 's/^Secret=${project}_jwt_secret,/Secret=other_jwt_secret,/' quadlet/$project-memory-rush@.container|podman secret"
  "沒有備份腳本|rm backup.sh|backup.sh"
  "備份腳本不可執行|chmod -x backup.sh|backup.sh"
  "沒有 quadlet/|mkdir u && mv quadlet/* u/ && rmdir quadlet && mv u/* . && rmdir u|沒有 quadlet/"
  "單元檔放在根目錄|mv quadlet/$project-db.volume .|根目錄只能放"
  "quadlet/ 裡有 macOS 夾帶的 ._ 檔|cp quadlet/$project-db.volume quadlet/._$project-db.volume|隱藏檔"
  "部署包裡有符號連結|ln -s $project-db.volume quadlet/$project-db2.volume|符號連結"
)

# 三款的部署包才看得出來的案例
multi_cases=(
  "別款的單元檔排到搶記憶體前面|mv quadlet/$project-x-baccarat@.container quadlet/$project-baccarat@.container|排在 $project-memory-rush@.container 後面"
  "別款少了記憶體上限|sed -i.bak '/^MemoryMax=/d' quadlet/$project-x-slots@.container|MemoryMax"
  "別款沒帶 X-Real-IP|awk '/handle_path \/slots/ { s = 1 } s && /X-Real-IP/ { next } 1' site.caddy >x.tmp && mv x.tmp site.caddy|/slots/\\* 底下"
  "別款的前綴沒剝掉|sed -i.bak 's#handle_path /slots/#handle /slots/#' site.caddy|handle_path /slots/"
  "別款少了結尾斜線不轉址|sed -i.bak '/redir \/baccarat /d' site.caddy|/baccarat 要用 308"
  "別款的前綴底下沒擋管理路徑|sed -i.bak 's#slots/+#nope/+#' site.caddy|/slots/metrics"
  "大廳少列一款|sed -i.bak '/lobby-start-slots/d' site.caddy|沒有連到 /slots/"
  "站台轉到沒有單元的遊戲|rm quadlet/$project-x-slots@.container|上游"
  "兩款的位子用同一個 cookie|sed -i.bak 's#cookie slots_slot#cookie memory_rush_slot#' site.caddy|slots_slot"
  # 內容安全政策（#114 P-06）：每個 /<服務>/ 底下恰好一行、直接放在 handle_path 裡；指令與來源只收 check.sh 例外表列了的
  "別款的路由沒有內容安全政策|awk '/handle_path \/slots\// { s = 1 } s && /Content-Security-Policy/ { s = 0; next } 1' site.caddy >x.tmp && mv x.tmp site.caddy|/slots/ 底下要帶內容安全政策"
  "內容安全政策只放在裡面的 handle|awk '/handle_path \/slots\// { s = 1 } s && /Content-Security-Policy/ { c = \$0; next } s && /^\t\thandle \{/ { print; print \"\t\" c; s = 0; next } 1' site.caddy >x.tmp && mv x.tmp site.caddy|要直接放在 handle_path /slots/"
  "內容安全政策寫了兩行|awk '/handle_path \/memory-rush\// { s = 1 } s && /Content-Security-Policy/ { print; s = 0 } 1' site.caddy >x.tmp && mv x.tmp site.caddy|/memory-rush/ 底下的內容安全政策要恰好一行"
  "內容安全政策用延後或刪除的寫法|sed -i.bak -E 's#header (Content-Security-Policy(-Report-Only)?) (.default-src .self.)#header >\1 \3#' site.caddy|要寫成 header Content-Security-Policy"
  "內容安全政策放行 eval|sed -i.bak \"s#default-src 'self';#default-src 'self'; script-src 'self' 'unsafe-eval';#\" site.caddy|例外表沒有的指令 script-src"
  "內容安全政策放行外部字型網站|sed -i.bak \"s#img-src 'self' data:;#img-src 'self' data:; font-src https://fonts.gstatic.com;#\" site.caddy|例外表沒有的指令 font-src"
  "圖片放行任何 https 網站|sed -i.bak \"s#img-src 'self' data:;#img-src 'self' data: https:;#\" site.caddy|img-src 不能放行 https:"
  "default-src 放寬成任何來源|sed -i.bak \"s#default-src 'self';#default-src *;#\" site.caddy|default-src 不能放行 *"
  "內容安全政策少了 frame-ancestors|sed -i.bak \"s#; frame-ancestors 'none'##\" site.caddy|少了 frame-ancestors"
  "WebSocket 放行別的網域|sed -i.bak \"s#wss://$domain#wss://evil.example.com#\" site.caddy|connect-src 不能放行 wss://evil.example.com"
  "內容安全政策的指令重複|sed -i.bak \"s#object-src 'none';#object-src 'none'; object-src 'self';#\" site.caddy|object-src 重複"
  # 那一行以外動到這個標頭的寫法（#146 資安審查）：每一種都能讓部分回應沒有政策或多一份政策，check.sh 只收那一行
  "內層 handle 用區塊寫法刪掉政策|awk '/handle_path \/slots\// { s = 1 } s && /^\t\thandle \{/ { print; print \"\t\t\theader {\"; print \"\t\t\t\t-Content-Security-Policy\"; print \"\t\t\t}\"; s = 0; next } 1' site.caddy >x.tmp && mv x.tmp site.caddy|/slots/ 底下的內容安全政策要恰好一行"
  "帶比對器的標頭行刪掉部分路徑的政策|awk '/handle_path \/memory-rush\// { s = 1 } s && /Content-Security-Policy/ { print; print \"\t\theader /v1/* -Content-Security-Policy\"; s = 0; next } 1' site.caddy >x.tmp && mv x.tmp site.caddy|/memory-rush/ 底下的內容安全政策要恰好一行"
  "reverse_proxy 用 header_down 刪掉政策|awk '/handle_path \/baccarat\// { s = 1 } s && /header_up X-Real-IP/ { print; print \"\t\t\t\theader_down -Content-Security-Policy\"; s = 0; next } 1' site.caddy >x.tmp && mv x.tmp site.caddy|/baccarat/ 底下的內容安全政策要恰好一行"
  "用萬用字元刪掉標頭|awk '/handle_path \/slots\// { s = 1 } s && /^\t\thandle \{/ { print; print \"\t\t\theader -Content-*\"; s = 0; next } 1' site.caddy >x.tmp && mv x.tmp site.caddy|多出「header -Content-"
  "標頭名稱用變數|awk '/handle_path \/memory-rush\// { s = 1 } s && /^\t\thandle \{/ { print; print \"\t\t\theader {http.request.uri.query.h} x\"; s = 0; next } 1' site.caddy >x.tmp && mv x.tmp site.caddy|多出「header {http.request.uri.query.h}"
  "站台最外層刪掉政策|awk '/^\tencode zstd gzip\$/ { print; print \"\theader -Content-Security-Policy\"; next } 1' site.caddy >x.tmp && mv x.tmp site.caddy|只能寫在每款 handle_path 的第一層"
  "不是服務的 handle_path 動政策|awk '/^\tencode zstd gzip\$/ { print; print \"\thandle_path /zz/* {\"; print \"\t\theader -Content-Security-Policy\"; print \"\t}\"; next } 1' site.caddy >x.tmp && mv x.tmp site.caddy|只能寫在每款 handle_path 的第一層"
  "大廳多一行延後的政策|awk '/header Cache-Control/ { print; print \"\t\theader >Content-Security-Policy \\\"default-src *\\\"\"; next } 1' site.caddy >x.tmp && mv x.tmp site.caddy|handle @lobby 的內容安全政策要恰好一行"
  "用 import 引進設定|awk '/handle_path \/slots\// { s = 1 } s && /^\t\thandle \{/ { print; print \"\t\t\timport /etc/caddy/extra.caddy\"; s = 0; next } 1' site.caddy >x.tmp && mv x.tmp site.caddy|不用 import"
)

# 放了 GM 後台的部署包才看得出來的案例：平台服務不呼叫遊戲（D-2026-12-10-B-01 丙），沒有權杖、網址、網段、內部端點與 drop-in；
# 其餘是逐行契約的案例，改的是 GM 與百家樂的單元檔。
# add_to <段> <單元檔> <行>：把這一行加在那一段的開頭（段名那一行的下一行）
add_to() { S=$1 L=$3 perl -0pi -e 's/^\[\Q$ENV{S}\E\]\n/[$ENV{S}]\n$ENV{L}\n/m or die "沒有 [$ENV{S}]\n"' "$2"; }
u_gm="quadlet/$project-x-gm@.container" u_bac="quadlet/$project-x-baccarat@.container"
gm_cases=(
  "遊戲單元拿了 GM 的權杖|add_to Container $u_bac 'Secret=${project}_gm_token,type=env,target=MR_GM_TOKEN'|不給平台服務 gm 的權杖"
  "GM 拿了自己的權杖|add_to Container $u_gm 'Secret=${project}_gm_token,type=env,target=MR_GM_TOKEN'|不給平台服務 gm 的權杖"
  "GM 拿了百家樂的網址|add_to Container $u_gm 'Environment=MR_GM_BACCARAT_URL=http://$project-baccarat-gm:9091'|不給平台服務 gm 的變數"
  "GM 拿了網段|add_to Container $u_gm 'Environment=MR_GM_PEER_NET=10.250.1.0/24'|不給平台服務 gm 的變數"
  "百家樂開了 GM 的內部端點|add_to Container $u_bac 'Environment=MR_GM_ADDR=$project-baccarat-gm-%i:9091'|不開內部端點"
  "開了別的內部端點|add_to Container $u_bac 'Environment=MR_OPS_ADDR=0.0.0.0:9091'|不開內部端點"
  "加入部署包裡沒有的私有網路|add_to Container $u_gm 'Network=$project-gm-net.network'|Network=$project-gm-net.network"
  "多了私有網路的網路檔|printf '[Network]\nNetworkName=$project-gm-net\nInternal=true\n' >quadlet/$project-gm-net.network|單元檔名要照固定格式"
  "有 drop-in 資料夾|mkdir quadlet/$project-x-baccarat@.container.d && printf '[Container]\nEnvironment=MR_X=1\n' >quadlet/$project-x-baccarat@.container.d/$project-gm.conf|quadlet/ 裡不放資料夾"
  "空的 drop-in 資料夾|mkdir quadlet/$project-x-gm@.container.d|quadlet/ 裡不放資料夾"
  "資料庫網路檔的 drop-in|mkdir quadlet/$project.network.d && printf '[Network]\nInternal=true\n' >quadlet/$project.network.d/$project-gm.conf|quadlet/ 裡不放資料夾"
  "管理埠綁到容器名稱|sed -i.bak 's/^Environment=MR_ADMIN_ADDR=.*/Environment=MR_ADMIN_ADDR=$project-baccarat-%i:9090/' $u_bac|MR_ADMIN_ADDR"
  "NetworkAlias 和逐網路的別名並用|add_to Container $u_bac 'NetworkAlias=x'|NetworkAlias"
  "大廳沒連到放了的後台|sed -i.bak '/lobby-open-gm/d' site.caddy|沒有連到 /gm/"
  "大廳列了沒部署的後台|sed -i.bak 's/data-testid=\"lobby-tool-gm\"/data-testid=\"lobby-tool-backoffice\"/' site.caddy|沒部署的後台 backoffice"
  "大廳的後台連結指到沒部署的後台|sed -i.bak 's#data-testid=\"lobby-open-gm\" href=\"/gm/\"#data-testid=\"lobby-open-gm\" href=\"/backoffice/\"#' site.caddy|/backoffice/"
  "鍵名前後加空白的秘密|printf '[Container]\nSecret = other_gm_token,type=env,target=X\n' >>quadlet/$project-x-slots@.container|podman secret"
  "鍵名前後加空白的管理埠|add_to Container $u_bac 'Environment = MR_ADMIN_ADDR=0.0.0.0:6060'|MR_ADMIN_ADDR"
  "一行 Environment 設兩個變數|add_to Container $u_bac 'Environment=MR_X=1 MR_ADMIN_ADDR=0.0.0.0:6060'|一行一個"
  "Environment 帶引號|add_to Container $u_bac 'Environment=\"MR_ADMIN_ADDR=0.0.0.0:6060\"'|引號"
  "加了 PodmanArgs|add_to Container $u_bac 'PodmanArgs=--network=host'|PodmanArgs"
  "加了 Pod|add_to Container $u_bac 'Pod=other.pod'|Pod="
  "加了 EnvironmentFile|add_to Container $u_bac 'EnvironmentFile=/etc/passwd'|EnvironmentFile"
  "用主機的網路|add_to Container $u_bac 'Network=host'|Network=host"
  "共用別的容器的網路|add_to Container $u_bac 'Network=container:other'|Network=container:other"
  "共用別的網路命名空間|add_to Container $u_bac 'Network=ns:/proc/1/ns/net'|Network=ns:/proc/1/ns/net"
  "加入部署包以外的網路|add_to Container $u_bac 'Network=other-db.network'|other-db.network"
  "管理路徑沒擋 internal|sed -i.bak 's/internal)(/xinternalx)(/' site.caddy|/gm/internal"
  "掛主機路徑|add_to Container $u_bac 'Volume=/var/lib/containers/storage/secrets:/s:ro'|Volume="
  "掛部署包以外的具名卷|add_to Container $u_bac 'Volume=other-db.volume:/x'|Volume="
  "加了 GlobalArgs|add_to Container $u_bac 'GlobalArgs=--root=/x'|GlobalArgs="
  "加了 ContainersConfModule|add_to Container $u_bac 'ContainersConfModule=/etc/x.conf'|ContainersConfModule="
  "加了 ExecStartPre|add_to Service $u_bac 'ExecStartPre=/usr/bin/true'|ExecStartPre="
  "加了 AddHost|add_to Container $u_gm 'AddHost=x:192.0.2.9'|AddHost="
  "不認得的段|printf '[X-Evil]\nFoo=bar\n' >>$u_bac|X-Evil"
  "edge 上的別名用大寫|sed -i.bak 's#^Network=edge.network:alias=$project-slots-%i\$#Network=edge.network:alias=$project-slots-%i,alias=${project^^}-SLOTS-X#' quadlet/$project-x-slots@.container|別名只收"
  "edge 上的別名加尾端的點|sed -i.bak 's#^Network=edge.network:alias=$project-slots-%i\$#Network=edge.network:alias=$project-slots-%i,alias=$project-slots-x.#' quadlet/$project-x-slots@.container|別名只收"
  "NetworkName 不等於檔名|sed -i.bak 's/^NetworkName=.*/NetworkName=$project-other/' quadlet/$project.network|NetworkName="
  "VolumeName 不等於檔名|sed -i.bak 's/^VolumeName=.*/VolumeName=$project-other/' quadlet/$project-db.volume|VolumeName="
  "多了 .kube 單元|printf '[Kube]\nYaml=/x.yaml\n' >quadlet/$project-evil.kube|.kube"
  "段外的設定|perl -0pi -e 's/\A/Foo=bar\n/' $u_gm|段外的設定"
  "Secret= 一行兩個秘密|printf '[Container]\nSecret=${project}_jwt_secret,type=env,target=MR_X ${project}_gm_token,type=env,target=MR_GM_TOKEN\n' >>quadlet/$project-x-slots@.container|一行一個秘密"
  "以「-」結尾的單元檔名（截名）|cp quadlet/$project-migrate.container quadlet/$project-.container|截名"
  "以「-」結尾的 drop-in 資料夾名（截名）|cp quadlet/$project-migrate.container quadlet/$project-.container && mkdir quadlet/$project-.container.d && printf '[Container]\nEnvironment=X=1\n' >quadlet/$project-.container.d/z.conf|container.d：quadlet/ 裡不放資料夾"
  "別名用別的展開符號|sed -i.bak 's#^Network=edge.network:alias=$project-slots-%i\$#Network=edge.network:alias=$project-slots-%i,alias=$project-%j-x#' quadlet/$project-x-slots@.container|別名只收"
  "CRLF 換行|perl -pi -e 's/\n/\r\n/' quadlet/$project-x-slots@.container|CRLF"
  "容器名稱不以專案開頭|sed -i.bak 's#^ContainerName=.*#ContainerName=other-slots-%i#' quadlet/$project-x-slots@.container|ContainerName="
  "網路的選項不是 alias|sed -i.bak 's#^Network=edge.network:alias=$project-slots-%i\$#Network=edge.network:alias=$project-slots-%i,ip=192.0.2.9#' quadlet/$project-x-slots@.container|只收 alias"
  "網路檔的鍵寫兩次|printf 'NetworkName=$project\n' >>quadlet/$project.network|只能有一個"
  "Requires 拉主機上的單元|sed -i.bak 's#^Requires=.*#Requires=sshd.service#' quadlet/$project-migrate.container|Requires="
  # 只收範本產生的寫法（D-2026-12-10-B-01）：每個鍵的值有固定格式、一行一個值、只收範本用到的選項，檔名照固定格式
  "環境變數的值帶 % 展開|add_to Container $u_bac 'Environment=MR_X=%h'|不是範本產生的寫法"
  "同一個環境變數設兩次|add_to Container $u_bac 'Environment=MR_ADMIN_ADDR=127.0.0.1:9090'|只能設一次"
  "只能一個的鍵寫兩次|add_to Container $u_bac 'Image=registry.example.com/other:1'|只能有一個"
  "秘密帶範本沒用到的選項|sed -i.bak 's/,type=env,target=MR_JWT_SECRET/,type=mount,target=x/' quadlet/$project-x-slots@.container|不是範本產生的寫法"
  "唯讀根目錄關掉|sed -i.bak 's/^ReadOnly=true/ReadOnly=false/' quadlet/$project-x-slots@.container|ReadOnly=false"
  "只丟部分權限|sed -i.bak 's/^DropCapability=ALL/DropCapability=NET_RAW/' quadlet/$project-x-slots@.container|DropCapability=NET_RAW"
  "重啟策略換成範本沒用的|sed -i.bak 's/^Restart=on-failure/Restart=always/' quadlet/$project-x-slots@.container|Restart=always"
  "開機時掛到別的 target|sed -i.bak 's/^WantedBy=default.target/WantedBy=multi-user.target/' quadlet/$project-x-slots@.container|WantedBy=multi-user.target"
  "Requires 一行兩個單元|sed -i.bak 's#^Requires=.*#Requires=$project-db.service $project-db.service#' quadlet/$project-migrate.container|不是範本產生的寫法"
  "掛卷帶選項|sed -i.bak 's#^Volume=.*#&:U#' quadlet/$project-db.container|不是範本產生的寫法"
  "Exec 帶引號|sed -i.bak 's#^Exec=.*#Exec=-dir \"/app/memory-rush/migrations\" up#' quadlet/$project-migrate.container|不是範本產生的寫法"
  "說明帶 % 展開|sed -i.bak 's/^Description=.*/Description=x %h/' quadlet/$project-migrate.container|不是範本產生的寫法"
  "單元檔名有底線|sed 's/^VolumeName=.*/VolumeName=$project-db_x/' quadlet/$project-db.volume >quadlet/$project-db_x.volume|單元檔名要照固定格式"
  # 第四輪（D-2026-12-10-B-01 的收窄）：每一行的樣子、名稱照單元檔名、資料庫以外的容器都有三個加固設定
  "段名中間有空白|sed -i.bak 's/^\[Service\]\$/[ Service ]/' quadlet/$project-x-slots@.container|不是範本產生的樣子"
  "段名裡夾空白|sed -i.bak 's/^\[Container\]\$/[Con tainer]/' quadlet/$project-x-slots@.container|不是範本產生的樣子"
  "網路檔的段名中間有空白|sed -i.bak 's/^\[Network\]\$/[ Network ]/' quadlet/$project.network|不是範本產生的樣子"
  "段名後面接控制字元|perl -pi -e 's/^\[Service\]\$/[Service]\f/' quadlet/$project-x-slots@.container|不是範本產生的樣子"
  "鍵名前面有控制字元|perl -pi -e 's/^MemoryMax=/\x0bMemoryMax=/' quadlet/$project-x-slots@.container|不是範本產生的樣子"
  "設定行裡夾 NUL|perl -pi -e 's/^ReadOnly=true\$/ReadOnly=true\0junk/' quadlet/$project-x-slots@.container|控制字元"
  "同一個段在一個檔裡寫兩次|printf '[Container]\nEnvironment=MR_X=1\n' >>$u_bac|重複了"
  "拿掉 DropCapability|sed -i.bak '/^DropCapability=/d' quadlet/$project-x-slots@.container|要有 DropCapability=ALL"
  "拿掉 NoNewPrivileges|sed -i.bak '/^NoNewPrivileges=/d' quadlet/$project-migrate.container|要有 NoNewPrivileges=true"
  "拿掉 ReadOnly|sed -i.bak '/^ReadOnly=/d' $u_gm|要有 ReadOnly=true"
  "容器名稱用資料庫的名稱|sed -i.bak 's#^ContainerName=.*#ContainerName=$project-db#' quadlet/$project-x-slots@.container|ContainerName="
  "容器名稱用另一款的名稱|sed -i.bak 's#^ContainerName=.*#ContainerName=$project-memory-rush-%i#' quadlet/$project-x-slots@.container|ContainerName="
  "edge 上多掛另一款的名稱|sed -i.bak 's#^Network=edge.network:alias=$project-slots-%i\$#&,alias=$project-memory-rush-%i#' quadlet/$project-x-slots@.container|別名"
  "專案網路上掛資料庫的名稱|add_to Container $u_bac 'Network=$project.network:alias=$project-db'|別名"
  "同一條網路加入兩次|add_to Container $u_gm 'Network=edge.network'|寫了兩次"
  # 平台服務的變數一律擋，只放行明列的；秘密名稱不分大小寫。平台服務的單元只加入 edge、不收秘密、卷與相依、不帶網址、進入點照服務名稱
  "GM 拿了只有一段的網址變數|add_to Container $u_gm 'Environment=MR_GM_URL=http://$project-baccarat-a:8080'|不給平台服務 gm 的變數"
  "GM 拿了遊戲的網址|add_to Container $u_gm 'Environment=MR_BACCARAT_URL=http://$project-baccarat-a:8080'|平台服務的單元不帶網址"
  "GM 拿了自己名下的別的變數|add_to Container $u_gm 'Environment=MR_GM_SECRET=abc'|不給平台服務 gm 的變數"
  "GM 拿了遊戲的秘密|add_to Container $u_gm 'Secret=${project}_baccarat_admin,type=env,target=MR_BACCARAT_KEY'|平台服務的單元不收 Secret="
  "遊戲單元拿了大小寫不同的 GM 權杖|add_to Container $u_bac 'Secret=${project}_GM_token,type=env,target=MR_X'|不給平台服務 gm 的權杖"
  "遊戲單元寫了 GM 的環境|add_to Container $u_bac 'Environment=MR_GM_ENV=staging'|不給平台服務 gm 的變數"
  "GM 單元寫了 GM 的環境（伺服器沒讀，不留）|add_to Container $u_gm 'Environment=MR_GM_ENV=staging'|不給平台服務 gm 的變數"
  "GM 加入專案的網路|add_to Container $u_gm 'Network=$project.network'|平台服務的單元只加入 edge.network"
  "GM 掛資料庫的卷|add_to Container $u_gm 'Volume=$project-db.volume:/data'|平台服務的單元不收 Volume="
  "GM 拉資料庫|add_to Unit $u_gm 'Requires=$project-db.service'|平台服務的單元不收 Requires="
  "GM 排在資料庫後面|add_to Unit $u_gm 'After=$project-db.service'|平台服務的單元不收 After="
  "GM 換了進入點|sed -i.bak 's#^Entrypoint=.*#Entrypoint=/app/memory-rush/server#' $u_gm|Entrypoint=/app/memory-rush/server"
  # 平台服務的單元：環境變數只收範本的那幾個鍵（plat_env），映像和搶記憶體的一樣，不收 Exec=
  "GM 拿了不帶協定的遊戲位址|add_to Container $u_gm 'Environment=MR_BACCARAT_URL=$project-baccarat-a:8080'|只收範本的環境變數"
  "GM 拿了遊戲的主機名|add_to Container $u_gm 'Environment=MR_BACCARAT_HOST=$project-baccarat-a'|只收範本的環境變數"
  "GM 拿了資料庫的主機名|add_to Container $u_gm 'Environment=MR_DB_HOST=$project-db'|只收範本的環境變數"
  "GM 換了映像|sed -i.bak 's#^Image=.*#Image=registry.example.com/other:1#' $u_gm|Image=registry.example.com/other:1"
  "GM 加了 Exec|add_to Container $u_gm 'Exec=--flag'|平台服務的單元不收 Exec="
  "GM 後台的路由沒有內容安全政策|awk '/handle_path \/gm\// { s = 1 } s && /Content-Security-Policy/ { s = 0; next } 1' site.caddy >x.tmp && mv x.tmp site.caddy|/gm/ 底下要帶內容安全政策"
  "GM 的變數值開頭帶空白|add_to Container $u_gm 'Environment= MR_DB_HOST=$project-db'|只收範本的環境變數"
  "GM 的變數鍵是小寫|add_to Container $u_gm 'Environment=mr_db_host=$project-db'|只收範本的環境變數"
  "GM 的映像只換標籤|sed -i.bak 's#^Image=.*#Image=${image%:*}:other#' $u_gm|Image=${image%:*}:other"
  "GM 的映像接了摘要|sed -i.bak 's#^Image=.*#&@sha256:0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef#' $u_gm|Image=$image@sha256:"
  "GM 的 Exec 鍵名前後有空白|add_to Container $u_gm 'Exec = --flag'|平台服務的單元不收 Exec="
)

# 正式環境（專案 arcade）的部署包才看得出來的案例：預備環境的名稱（arcade-next-…）也以 arcade- 開頭
# 營運後台（第二個平台服務）：規則照 deploy/services.json 的清單逐一套用，名單是它自己的那一張（plat_env 的 backoffice）
u_bo="quadlet/$project-x-backoffice@.container"
bo_cases=(
  "營運後台拿了 GM 的變數|add_to Container $u_bo 'Environment=MR_GM_ENV=staging'|不給平台服務 gm 的變數"
  "營運後台多了範本沒有的變數|add_to Container $u_bo 'Environment=MR_WEB_DIR=/app/backoffice/web'|只收範本的環境變數"
  "營運後台拿了自己的權杖|add_to Container $u_bo 'Secret=${project}_backoffice_token,type=env,target=MR_BACKOFFICE_TOKEN'|不給平台服務 backoffice 的權杖"
  "營運後台拿了遊戲的秘密|add_to Container $u_bo 'Secret=${project}_jwt_secret,type=env,target=MR_JWT_SECRET'|的統計連線只收自己的內部連線憑證"
  "營運後台拿了統計端點的網址|add_to Container $u_bo 'Environment=MR_BACKOFFICE_STATS_URL=http://$project-memory-rush-a:9100'|不給平台服務 backoffice 的變數"
  "營運後台加入資料庫的網路|add_to Container $u_bo 'Network=$project.network'|平台服務的單元只加入 edge.network"
  "營運後台掛了卷|add_to Container $u_bo 'Volume=$project-db.volume:/var/lib/backoffice'|平台服務的單元不收 Volume="
  "營運後台帶了啟動參數|add_to Container $u_bo 'Exec=-listen 0.0.0.0:8090'|平台服務的單元不收 Exec="
  "營運後台換了進入點|sed -i.bak 's#^Entrypoint=.*#Entrypoint=/app/gm/server#' $u_bo|Entrypoint=/app/gm/server"
  "營運後台沒有信任代理的位址|sed -i.bak '/^Environment=MR_TRUSTED_PROXIES=/d' $u_bo|MR_TRUSTED_PROXIES 要是 edge-caddy 的固定位址"
  "營運後台的停止等待不夠|sed -i.bak 's/^StopTimeout=.*/StopTimeout=10/' $u_bo|StopTimeout（10）要大於伺服器的關機總期限 10 秒"
  # 環境與部署版本（驗收 d-backoffice-real BR7）：營運後台靠 MR_STAGE 選模式，遊戲與後台的 MR_BUILD_VERSION 都要等於映像的標籤
  "營運後台的環境寫成 prod（預備站一直是示範資料）|sed -i.bak 's/^Environment=MR_STAGE=.*/Environment=MR_STAGE=prod/' $u_bo|MR_STAGE=prod"
  "營運後台少了環境|sed -i.bak '/^Environment=MR_STAGE=/d' $u_bo|MR_STAGE=（沒設）"
  "營運後台的部署版本對不上映像|sed -i.bak 's/^Environment=MR_BUILD_VERSION=.*/Environment=MR_BUILD_VERSION=sha-0000000/' $u_bo|MR_BUILD_VERSION=sha-0000000"
  "遊戲的部署版本寫成 dev|sed -i.bak 's/^Environment=MR_BUILD_VERSION=.*/Environment=MR_BUILD_VERSION=dev/' quadlet/$project-x-slots@.container|MR_BUILD_VERSION=dev"
  "搶記憶體少了部署版本|sed -i.bak '/^Environment=MR_BUILD_VERSION=/d' quadlet/$project-memory-rush@.container|MR_BUILD_VERSION=（沒設）"
  "遊戲單元寫了營運後台的環境|add_to Container quadlet/$project-x-slots@.container 'Environment=MR_STAGE=next'|MR_STAGE=next：範本只給"
  "GM 帶了部署版本|add_to Container $u_gm 'Environment=MR_BUILD_VERSION=${image##*:}'|MR_BUILD_VERSION"
  "資料庫帶了部署版本|add_to Container quadlet/$project-db.container 'Environment=MR_BUILD_VERSION=${image##*:}'|MR_BUILD_VERSION"
  # 營運後台的統計連線（驗收 BR13）：接上的遊戲恰好六行、憑證與金鑰是自己的；營運後台只收自己的憑證與各款的金鑰；別的單元一行都沒有
  "百家樂的統計埠改了|sed -i.bak 's/^Environment=MR_STATS_PORT=9100\$/Environment=MR_STATS_PORT=9200/' $u_bac|恰好是這六行"
  "百家樂少了位子|sed -i.bak '/^Environment=MR_SLOT=/d' $u_bac|恰好是這六行"
  "百家樂的專案寫成正式環境|sed -i.bak 's/^Environment=MR_PROJECT=.*/Environment=MR_PROJECT=arcade/' $u_bac|恰好是這六行"
  "百家樂掛了老虎機的內部連線憑證|sed -i.bak 's/_svc_baccarat,/_svc_slots,/' $u_bac|恰好是這六行"
  "百家樂拿了營運後台的內部連線憑證|sed -i.bak 's/_svc_baccarat,/_svc_backoffice,/' $u_bac|恰好是這六行"
  "百家樂多拿一把別款的營運金鑰|add_to Container $u_bac 'Secret=${project}_ops_key_slots,type=env,target=MR_OPS_KEY_SLOTS'|恰好是這六行"
  "百家樂把憑證掛到別的路徑|sed -i.bak 's#,type=mount,target=/run/secrets/svc#,type=mount,target=/etc/svc#' $u_bac|Secret="
  "百家樂的憑證改成環境變數|sed -i.bak 's#_svc_baccarat,type=mount,target=/run/secrets/svc#_svc_baccarat,type=env,target=MR_SVC#' $u_bac|恰好是這六行"
  "沒列在清單的老虎機也接上|for l in 'Environment=MR_STATS_PORT=9100' 'Environment=MR_EDGE_NET=172.30.0.0/24' 'Environment=MR_PROJECT=$project' 'Environment=MR_SLOT=%i' 'Secret=${project}_svc_slots,type=mount,target=/run/secrets/svc' 'Secret=${project}_ops_key_slots,type=env,target=MR_OPS_KEY'; do add_to Container quadlet/$project-x-slots@.container \"\$l\"; done|slots 不在 deploy/next-stats-games.txt"
  "搶記憶體開了統計監聽|add_to Container quadlet/$project-memory-rush@.container 'Environment=MR_STATS_PORT=9100'|memory-rush 不在 deploy/next-stats-games.txt"
  "老虎機拿了百家樂的營運金鑰|add_to Container quadlet/$project-x-slots@.container 'Secret=${project}_ops_key_baccarat,type=env,target=MR_OPS_KEY'|slots 不在 deploy/next-stats-games.txt"
  "資料庫掛了內部連線憑證|add_to Container quadlet/$project-db.container 'Secret=${project}_svc_backoffice,type=mount,target=/run/secrets/svc'|統計連線的行只給接上的遊戲"
  "遷移拿了營運金鑰|add_to Container quadlet/$project-migrate.container 'Secret=${project}_ops_key_baccarat,type=env,target=MR_OPS_KEY'|統計連線的行只給接上的遊戲"
  "GM 掛了營運後台的內部連線憑證|add_to Container $u_gm 'Secret=${project}_svc_backoffice,type=mount,target=/run/secrets/svc'|平台服務的單元不收 Secret="
  "GM 拿了百家樂的營運金鑰|add_to Container $u_gm 'Secret=${project}_ops_key_baccarat,type=env,target=MR_OPS_KEY_BACCARAT'|平台服務的單元不收 Secret="
  "營運後台少了自己的內部連線憑證|sed -i.bak '/_svc_backoffice,/d' $u_bo|卻沒掛自己的內部連線憑證"
  "營運後台少了百家樂的營運金鑰|sed -i.bak '/_ops_key_baccarat,/d' $u_bo|baccarat 接上了統計，backoffice 卻沒有它的營運金鑰"
  "營運後台掛了百家樂的內部連線憑證|sed -i.bak 's/_svc_backoffice,/_svc_baccarat,/' $u_bo|的統計連線只收自己的內部連線憑證"
  "營運後台的金鑰變數對不上遊戲|sed -i.bak 's/target=MR_OPS_KEY_BACCARAT/target=MR_OPS_KEY_SLOTS/' $u_bo|的統計連線只收自己的內部連線憑證"
  "營運後台拿了不存在的遊戲的金鑰|add_to Container $u_bo 'Secret=${project}_ops_key_poker,type=env,target=MR_OPS_KEY_POKER'|營運金鑰的 poker 不是認得的遊戲"
  "營運後台開了統計監聽|add_to Container $u_bo 'Environment=MR_STATS_PORT=9100'|只收範本的環境變數"
)
prod_cases=(
  "正式包的容器名稱用預備環境的名稱|sed -i.bak 's#^ContainerName=.*#ContainerName=arcade-next-baccarat-%i#' quadlet/arcade-x-baccarat@.container|ContainerName="
  "正式包在 edge 多掛預備環境的名稱|sed -i.bak 's#^Network=edge.network:alias=arcade-slots-%i\$#&,alias=arcade-next-memory-rush-%i#' quadlet/arcade-x-slots@.container|別名"
  "正式包多一個預備環境名稱的單元檔|cp quadlet/arcade-migrate.container quadlet/arcade-next-zz.container|單元檔名要照固定格式"
  # 只回報在正式環境等於沒有政策（沒有 report-uri，也沒人看玩家的主控台），只准在預備環境試（#114 P-06、#146 資安審查）
  "正式包的內容安全政策只回報|sed -i.bak \"s/header Content-Security-Policy \\\"default-src 'self'/header Content-Security-Policy-Report-Only \\\"default-src 'self'/\" site.caddy|要用強制的 header Content-Security-Policy"
)
# 放了營運後台的正式包才看得出來的案例：正式環境寫成 next 就會在 ADR-0006 決策 5 之前去連遊戲
prod_bo_cases=(
  "正式包的營運後台跑預備的正式模式|sed -i.bak 's/^Environment=MR_STAGE=.*/Environment=MR_STAGE=next/' quadlet/arcade-x-backoffice@.container|MR_STAGE=next"
  # 正式環境沒有到遊戲的連線（ADR-0006 決策 5）：統計連線的行一行都不收
  "正式包的營運後台掛了內部連線憑證|add_to Container quadlet/arcade-x-backoffice@.container 'Secret=arcade_svc_backoffice,type=mount,target=/run/secrets/svc'|統計連線的行只在預備環境"
  "正式包的營運後台拿了營運金鑰|add_to Container quadlet/arcade-x-backoffice@.container 'Secret=arcade_ops_key_baccarat,type=env,target=MR_OPS_KEY_BACCARAT'|統計連線的行只在預備環境"
  "正式包的百家樂開了統計監聽|add_to Container quadlet/arcade-x-baccarat@.container 'Environment=MR_STATS_PORT=9100'|統計連線的行只在預備環境"
  "正式包的百家樂掛了內部連線憑證|add_to Container quadlet/arcade-x-baccarat@.container 'Secret=arcade_svc_baccarat,type=mount,target=/run/secrets/svc'|統計連線的行只在預備環境"
)

for c in "${cases[@]/#/good|}" "${multi_cases[@]/#/multi|}" "${gm_cases[@]/#/gm|}" "${bo_cases[@]/#/plat|}" "${prod_cases[@]/#/prod|}" "${prod_bo_cases[@]/#/prod-bo|}"; do
  IFS='|' read -r b name mutate want <<<"$c"
  p=$project
  [[ "$b" == prod* ]] && p=arcade
  dir="$tmp/case"
  rm -rf "$dir"; cp -R "$tmp/$b/$p" "$dir"
  (cd "$dir" && eval "$mutate" && find . -name "*.bak" -delete) || { echo "失敗：「$name」的改動本身沒成功"; fail=1; continue; }
  if "$here/check.sh" "$dir" "$p" >"$tmp/case.log" 2>&1; then
    echo "失敗：「$name」沒被擋下"; fail=1
  elif ! grep -q -- "$want" "$tmp/case.log"; then
    echo "失敗：「$name」被擋下了，但訊息沒提到「$want」："; sed 's/^/  /' "$tmp/case.log"; fail=1
  else
    echo "通過：擋下「$name」"
  fi
done

# 預備環境可以把內容安全政策改回只回報，試新的政策（#114 P-06；正式環境不行，見 prod_cases），照樣通過；
# 每個服務那段都要真的換到（大廳那行一直是強制，不算）
dir="$tmp/case"
rm -rf "$dir"; cp -R "$tmp/gm/$project" "$dir"
sed -i.bak "s/header Content-Security-Policy \"default-src 'self'/header Content-Security-Policy-Report-Only \"default-src 'self'/" "$dir/site.caddy" && rm -f "$dir/site.caddy.bak"
report_only=$(grep -cF "header Content-Security-Policy-Report-Only \"default-src 'self';" "$dir/site.caddy")
if [[ "$report_only" != 4 ]]; then
  echo "失敗：改回只回報後，四個服務（三款與 GM 後台）那段應該各有一行只回報的內容安全政策，現在 $report_only 行"; fail=1
elif "$here/check.sh" "$dir" "$project" >"$tmp/case.log" 2>&1; then
  echo "通過：預備環境的內容安全政策改回只回報照樣通過"
else
  echo "失敗：預備環境的內容安全政策改回只回報被擋下："; sed 's/^/  /' "$tmp/case.log"; fail=1
fi

((fail)) && { echo "check.test.sh：有失敗"; exit 1; }
echo "check.test.sh：全部通過"
