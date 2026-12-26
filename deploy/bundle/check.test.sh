#!/usr/bin/env bash
# deploy/bundle/build.sh 與 check.sh 的回歸測試（驗收 b-bundle-whole-tree BW1、BW3、BW4、BW5、BW8，以及依環境的表與各服務單元該有的行）：
#   - 範本產生的部署包合平台的版面、可重現；check.sh 用同一組參數重新產生比對，參數或封裝檔差一點都擋
#   - 選法表（files.tsv）、依環境的表（secrets.tsv、vars.tsv）寫錯或參數不合白名單就不產生
#   - 產生出的單元有各服務該有的行（依環境的設定、部署版本、環境）；正式環境的依環境設定恰好是營運後台的統計連線與演練憑證，別的都沒有
# 範本的規則在 lint.test.sh、站台設定的規則在 site-check.test.sh、封裝檔的格式在 go test ./deploy/bundle/pack/...
# 用法：deploy/bundle/check.test.sh（從任何目錄都可以；只在暫存目錄裡動檔案）。
set -uo pipefail
here=$(cd "$(dirname "$0")" && pwd)
tmp=$(mktemp -d)
trap 'rm -rf "$tmp"' EXIT

project=arcade-next
image=registry.example.com/arcade-next:sha-0123456 # 部署用的標籤：sha- 加 commit 前 7 碼（deploy/ci/push-image.sh）
domain=arcade-next.example.com
fail=0

# 先把常用的部署包平行產生好（每包 1～2 秒）：good 只有搶記憶體；multi 三款；gm 三款加 GM 後台；
# gmsolo 是百家樂暫停（預備環境的暫停清單）時；plat 兩個平台服務（GM 後台與營運後台）都放；demo 是 GM 的兩份（gm 與示範的 gm-demo）
declare -A svcs_of=(
  [good]="memory-rush"
  [multi]="baccarat memory-rush slots"
  [gm]="baccarat memory-rush slots gm"
  [gmsolo]="memory-rush gm"
  [plat]="baccarat memory-rush slots gm backoffice"
  [demo]="memory-rush gm gm-demo"
)
for b in "${!svcs_of[@]}"; do
  read -r -a a <<<"${svcs_of[$b]}"
  { "$here/build.sh" "$project" "$image" "$domain" "$tmp/$b" "${a[@]}" >"$tmp/$b.log" 2>&1 || touch "$tmp/$b.fail"; } &
done
wait
for b in "${!svcs_of[@]}"; do
  [[ ! -e "$tmp/$b.fail" ]] || { echo "失敗：範本產生不出部署包（$b）"; cat "$tmp/$b.log"; exit 1; }
done
if grep -rqE '__[A-Z_]+__' "$tmp/good/$project" "$tmp/multi/$project" "$tmp/gm/$project" "$tmp/gmsolo/$project" "$tmp/plat/$project" "$tmp/demo/$project"; then echo "失敗：產生的檔案還有沒換掉的佔位"; fail=1; fi
# 預備環境照真正的宣告（deploy/services.json）放兩個後台；GM 是兩份（示範那一份是 gm-demo，驗收 b-gm-demo-service DS4）
if np=$("$here/../ci/services.sh" next platform 2>"$tmp/svc.err"); then
  for p in gm gm-demo backoffice; do
    if [[ " $np " == *" $p "* ]]; then echo "通過：預備環境放平台服務 $p"; else echo "失敗：預備環境沒放平台服務 $p（services.sh next platform 是「$np」）"; fail=1; fi
  done
else
  echo "失敗：讀不到預備環境的平台服務："; sed "s/^/  /" "$tmp/svc.err"; fail=1
fi

# 壓縮檔的版面要合平台的 tenant-deploy（aws-infra 的 infra/host/platform/tenant-deploy、docs/host-platform.md「專案的約定」）：
# 根目錄只有 quadlet/、site.caddy、backup.sh（hourly.sh 選配，這裡沒有）；單元檔都在 quadlet/、以專案名稱開頭；沒有符號連結。
# layout <部署包> <除了資料庫、遷移、網路以外的單元檔…>
layout() {
  local x="$tmp/layout" got want b="$tmp/$1" bad=0
  shift
  rm -rf "$x"; mkdir -p "$x"
  tar -xzf "$b/bundle.tar.gz" -C "$x" || { echo "失敗：部署包解不開"; fail=1; return; }
  got=$(cd "$x" && find . -mindepth 1 -maxdepth 1 | sed 's#^\./##' | sort | tr '\n' ' ')
  want="backup.sh quadlet site.caddy "
  [[ "$got" == "$want" ]] || { echo "失敗：部署包根目錄要是「$want」，現在是「$got」"; bad=1; }
  got=$(cd "$x" && find quadlet -mindepth 1 | sed 's#^quadlet/##' | sort | tr '\n' ' ')
  want=$(printf "%s\n" "$project-db.container" "$project-db.volume" "$project-migrate.container" "$project.network" "$@" | sort | tr "\n" " ")
  [[ "$got" == "$want" ]] || { echo "失敗：quadlet/ 要是「$want」，現在是「$got」"; bad=1; }
  [[ -x "$x/backup.sh" ]] || { echo "失敗：backup.sh 要可執行（平台以 root 直接執行它）"; bad=1; }
  [[ -z "$(find "$x" -type l)" ]] || { echo "失敗：部署包裡不能有符號連結"; bad=1; }
  # macOS 的 tar 列出內容時會把 ._ 項目藏起來，平台主機的 GNU tar 卻會把它解成檔案、整包拒收：直接掃壓縮檔裡的名稱
  if gzip -dc "$b/bundle.tar.gz" | LC_ALL=C grep -aqE '(^|/)\._'; then echo "失敗：部署包夾帶 ._ 檔"; bad=1; fi
  # 部署包和產生出的目錄一致（用封裝工具自己比）
  go -C "$here/../.." run ./deploy/bundle/pack check "$b/bundle.tar.gz" "$b/$project" >"$tmp/pack.log" 2>&1 || { echo "失敗：部署包和產生出的目錄不一致："; sed 's/^/  /' "$tmp/pack.log"; bad=1; }
  if ((bad)); then fail=1; else echo "通過：部署包的版面合平台的 tenant-deploy（quadlet/、site.caddy、backup.sh，沒有 ._ 檔；$# 個服務單元）"; fi
}
layout good "$project-memory-rush@.container"
layout multi "$project-memory-rush@.container" "$project-x-baccarat@.container" "$project-x-slots@.container"
layout gm "$project-memory-rush@.container" "$project-x-baccarat@.container" "$project-x-slots@.container" "$project-x-gm@.container" "$project-x-gm.volume"
layout gmsolo "$project-memory-rush@.container" "$project-x-gm@.container" "$project-x-gm.volume"
layout plat "$project-memory-rush@.container" "$project-x-baccarat@.container" "$project-x-slots@.container" "$project-x-gm@.container" "$project-x-gm.volume" "$project-x-backoffice@.container" "$project-x-backoffice.volume"
layout demo "$project-memory-rush@.container" "$project-x-gm@.container" "$project-x-gm.volume" "$project-x-gm-demo@.container"

# 可重現（BW4）：同一組參數在不同的 umask、從另一份範本副本（檔案時間不同；macOS 上每個檔還帶延伸屬性，
# 系統的 tar 沒設 COPYFILE_DISABLE=1 時會存成 ._ 檔）產生，封裝檔逐位元組相同
copy=$tmp/tree
mkdir -p "$copy" && cp -R "$here/templates" "$here/game" "$here/services" "$copy/" && cp "$here/files.tsv" "$copy/" || { echo "失敗：複製不了範本"; exit 1; }
find "$copy" -type f -exec touch -t 200001010000 {} +
if command -v xattr >/dev/null; then find "$copy" -type f -exec xattr -w com.example.check-test 1 {} +; fi
if ! (umask 077 && FILES_TABLE=$copy/files.tsv "$here/build.sh" "$project" "$image" "$domain" "$tmp/again" memory-rush >"$tmp/again.log" 2>&1); then
  echo "失敗：從範本副本產生不出部署包："; sed 's/^/  /' "$tmp/again.log"; fail=1
elif cmp -s "$tmp/good/bundle.tar.gz" "$tmp/again/bundle.tar.gz"; then
  echo "通過：不同的 umask、檔案時間與延伸屬性，同一組參數產生的封裝檔逐位元組相同"
else
  echo "失敗：同一組參數產生兩次，封裝檔不一樣（不可重現，check.sh 就無從比對）"; fail=1
fi

# 部署包檢查（BW5）：用同一組參數重新產生、逐位元組比。要比的封裝檔先準備好，各案平行跑（每案要重新產生一次），最後照順序印
g=$tmp/multi/bundle.tar.gz
# 封裝檔本身被動過：解開、改一處、重新打包（用同一支工具，或用系統的 tar 打同樣的內容）
x=$tmp/edit
mkdir -p "$x" && tar -xzf "$g" -C "$x" || { echo "失敗：部署包解不開"; exit 1; }
printf 'Environment=MR_X=1\n' >>"$x/quadlet/$project-x-slots@.container"
go -C "$here/../.." run ./deploy/bundle/pack write "$x" "$tmp/edit.tar.gz" || { echo "失敗：重新打包失敗"; exit 1; }
rm -rf "$x" && mkdir -p "$x" && tar -xzf "$g" -C "$x"
printf '[Container]\n' >"$x/quadlet/$project-x-extra@.container"
go -C "$here/../.." run ./deploy/bundle/pack write "$x" "$tmp/extra.tar.gz" || { echo "失敗：重新打包失敗"; exit 1; }
rm -rf "$x" && mkdir -p "$x" && tar -xzf "$g" -C "$x"
COPYFILE_DISABLE=1 tar -czf "$tmp/systar.tar.gz" -C "$x" backup.sh quadlet site.caddy || { echo "失敗：系統的 tar 打包失敗"; exit 1; }
ln -s "$g" "$tmp/link.tar.gz"
# 比的是 repo 裡審過的表：用換表的環境變數（測試用）產生的封裝檔要擋下
printf '# 空表\n' >"$tmp/empty.tsv"
if ! SECRETS_TABLE=$tmp/empty.tsv VARS_TABLE=$tmp/empty.tsv "$here/build.sh" "$project" "$image" "$domain" "$tmp/notable" baccarat memory-rush slots >"$tmp/build.log" 2>&1; then
  echo "失敗：兩張表都是空的時候產生不出部署包："; sed 's/^/  /' "$tmp/build.log"; exit 1
fi

# 案例：名稱｜要擋下就寫訊息要含的字、要放行寫「-」｜給 check.sh 前面加的環境變數（沒有寫 -）｜check.sh 的參數（以空白分隔）
ms="baccarat memory-rush slots"
check_cases=(
  "範本產生的部署包（good）|-|-|$tmp/good/bundle.tar.gz $project $image $domain ${svcs_of[good]}"
  "範本產生的部署包（multi）|-|-|$g $project $image $domain ${svcs_of[multi]}"
  "範本產生的部署包（gm）|-|-|$tmp/gm/bundle.tar.gz $project $image $domain ${svcs_of[gm]}"
  "範本產生的部署包（gmsolo）|-|-|$tmp/gmsolo/bundle.tar.gz $project $image $domain ${svcs_of[gmsolo]}"
  "範本產生的部署包（plat）|-|-|$tmp/plat/bundle.tar.gz $project $image $domain ${svcs_of[plat]}"
  "範本產生的部署包（demo）|-|-|$tmp/demo/bundle.tar.gz $project $image $domain ${svcs_of[demo]}"
  "設了換表的環境變數也比 repo 裡的表|-|SECRETS_TABLE=$tmp/empty.tsv VARS_TABLE=$tmp/empty.tsv FILES_TABLE=$copy/files.tsv|$g $project $image $domain $ms"
  "參數少了|用法|-|$g $project $image $domain"
  "專案換了（預備包拿去當正式包）|不一樣|-|$g arcade $image $domain $ms"
  "映像換了|不一樣|-|$g $project ${image%:*}:sha-7654321 $domain $ms"
  "網域換了|不一樣|-|$g $project $image other.example.com $ms"
  "服務少一個|不一樣|-|$g $project $image $domain memory-rush slots"
  "服務多一個|不一樣|-|$g $project $image $domain $ms gm"
  "服務的順序換了|不一樣|-|$g $project $image $domain slots memory-rush baccarat"
  "不認得的專案|產生不出部署包|-|$g arcade-dev $image $domain $ms"
  "封裝檔不存在|不是一般檔|-|$tmp/nope.tar.gz $project $image $domain $ms"
  "封裝檔是符號連結|不是一般檔|-|$tmp/link.tar.gz $project $image $domain $ms"
  "單元檔多一行|$project-x-slots@.container|-|$tmp/edit.tar.gz $project $image $domain $ms"
  "多一個單元檔|封裝檔多了|-|$tmp/extra.tar.gz $project $image $domain $ms"
  "內容一樣、用系統的 tar 打包|不一樣|-|$tmp/systar.tar.gz $project $image $domain $ms"
  "用換過的依環境表產生的封裝檔|不一樣|-|$tmp/notable/bundle.tar.gz $project $image $domain $ms"
)
# check_case <編號> <名稱> <要含的字或 -> <環境變數或 -> <參數…>：結果寫到 $tmp/k<編號>
check_case() {
  local i=$1 name=$2 want=$3 envs=$4 e=()
  shift 4
  [[ "$envs" == - ]] || read -r -a e <<<"$envs"
  if env "${e[@]}" "$here/check.sh" "$@" >"$tmp/k$i.log" 2>&1; then
    if [[ "$want" == - ]]; then echo "通過：check.sh 放行「$name」"; else echo "失敗：check.sh 放行了「$name」"; fi
  elif [[ "$want" == - ]]; then
    echo "失敗：check.sh 擋下「$name」："; sed 's/^/  /' "$tmp/k$i.log"
  elif ! grep -qF -- "$want" "$tmp/k$i.log"; then
    echo "失敗：check.sh 擋下「$name」，但訊息沒提到「$want」："; sed 's/^/  /' "$tmp/k$i.log"
  else
    echo "通過：check.sh 擋下「$name」"
  fi >"$tmp/k$i"
}
jobs_max=$(getconf _NPROCESSORS_ONLN) || jobs_max=4
n=0
for c in "${check_cases[@]}"; do
  IFS='|' read -r name want envs args <<<"$c"
  read -r -a a <<<"$args"
  n=$((n + 1))
  check_case "$n" "$name" "$want" "$envs" "${a[@]}" &
  while (($(jobs -rp | wc -l) >= jobs_max)); do wait -n; done
done
wait
for ((i = 1; i <= n; i++)); do
  if [[ -f "$tmp/k$i" ]]; then cat "$tmp/k$i"; else echo "失敗：check.sh 第 $i 案沒有結果"; fail=1; fi
  ! grep -q '^失敗' "$tmp/k$i" || fail=1
done

# 參數（BW3）：每個一條錨定的正向白名單，含換行、%、空白都不產生、不留下輸出目錄
# bad_param <名稱> <訊息要含> <build.sh 的參數…（輸出目錄固定是 $tmp/bad）>
bad_param() {
  local name=$1 want=$2
  shift 2
  if "$here/build.sh" "$1" "$2" "$3" "$tmp/bad" "${@:4}" >"$tmp/bad.log" 2>&1; then
    echo "失敗：參數「$name」沒被擋下"; fail=1; rm -rf "$tmp/bad"
  elif ! grep -qF -- "$want" "$tmp/bad.log" || [[ -e "$tmp/bad" ]]; then
    echo "失敗：參數「$name」的訊息要含「$want」、而且不留下輸出目錄："; sed 's/^/  /' "$tmp/bad.log"; fail=1
  else
    echo "通過：參數擋下「$name」"
  fi
}
nl=$'\n'
bad_param "專案含換行" "專案名稱" "$project${nl}x" "$image" "$domain" memory-rush
bad_param "專案含 %" "專案名稱" "arcade%next" "$image" "$domain" memory-rush
bad_param "專案含空白" "專案名稱" "arcade next" "$image" "$domain" memory-rush
bad_param "映像含換行" "映像名稱" "$project" "$image${nl}x" "$domain" memory-rush
bad_param "映像含 %" "映像名稱" "$project" "${image%:*}:sha-01%3456" "$domain" memory-rush
bad_param "映像含空白" "映像名稱" "$project" "registry.example.com/arcade next:sha-0123456" "$domain" memory-rush
bad_param "網域含換行" "網域" "$project" "$image" "$domain${nl}x" memory-rush
bad_param "網域含 %" "網域" "$project" "$image" "arcade%next.example.com" memory-rush
bad_param "網域含空白" "網域" "$project" "$image" "arcade next.example.com" memory-rush
bad_param "服務含換行" "服務名稱" "$project" "$image" "$domain" memory-rush "slots${nl}x"
bad_param "服務含 %" "服務名稱" "$project" "$image" "$domain" memory-rush "slo%ts"
bad_param "服務含空白" "服務名稱" "$project" "$image" "$domain" memory-rush "slo ts"

# 選法表（BW1）：files.tsv 寫錯就不產生、不留下輸出目錄。每案從一份範本副本改表或範本
# bad_files <名稱> <訊息要含> <在副本目錄裡執行的改動> [服務…，預設 memory-rush slots]
bad_files() {
  local name=$1 want=$2 mutate=$3 ft=$tmp/ft
  shift 3
  (($#)) || set -- memory-rush slots
  rm -rf "$ft" && mkdir -p "$ft" && cp -Rp "$here/templates" "$here/game" "$here/services" "$here/files.tsv" "$ft/" || { echo "失敗：複製不了範本"; fail=1; return; }
  (cd "$ft" && eval "$mutate") || { echo "失敗：選法表「$name」的改動本身沒成功"; fail=1; return; }
  if FILES_TABLE=$ft/files.tsv "$here/build.sh" "$project" "$image" "$domain" "$tmp/bad" "$@" >"$tmp/bad.log" 2>&1; then
    echo "失敗：選法表「$name」沒被擋下"; fail=1; rm -rf "$tmp/bad"
  elif ! grep -qF -- "$want" "$tmp/bad.log" || [[ -e "$tmp/bad" ]]; then
    echo "失敗：選法表「$name」的訊息要含「$want」、而且不留下輸出目錄："; sed 's/^/  /' "$tmp/bad.log"; fail=1
  else
    echo "通過：選法表擋下「$name」"
  fi
}
bad_files "少一欄" "恰好 4 欄" "printf 'next\tslots\tquadlet/__PROJECT__-x-y.volume\n' >>files.tsv"
bad_files "多一欄" "恰好 4 欄" "printf 'next\tslots\tquadlet/__PROJECT__-x-y.volume\ttemplates/backup.sh\tx\n' >>files.tsv"
bad_files "環境不是 next、prod 或 *" "環境只能是" "printf 'staging\tslots\tquadlet/__PROJECT__-x-y.volume\tservices/backoffice/quadlet/__PROJECT__-x-backoffice.volume\n' >>files.tsv"
bad_files "不認得的服務" "既不是" "printf 'next\tnope\tquadlet/__PROJECT__-x-y.volume\tservices/backoffice/quadlet/__PROJECT__-x-backoffice.volume\n' >>files.tsv"
bad_files "範本不存在" "不存在" "printf 'next\tslots\tquadlet/__PROJECT__-x-y.volume\tgame/quadlet/nope.volume\n' >>files.tsv"
bad_files "範本在表所在的目錄以外" "相對路徑" "printf 'next\tslots\tquadlet/__PROJECT__-x-y.volume\ttemplates/../../files.tsv\n' >>files.tsv"
bad_files "範本是絕對路徑" "相對路徑" "printf 'next\tslots\tquadlet/__PROJECT__-x-y.volume\t/etc/passwd\n' >>files.tsv"
bad_files "範本是隱藏檔" "相對路徑" "cp templates/backup.sh templates/.x && printf 'next\tslots\tquadlet/__PROJECT__-x-y.volume\ttemplates/.x\n' >>files.tsv"
bad_files "範本是符號連結" "不是一般檔" "ln -s backup.sh templates/link.sh && printf 'next\tslots\tquadlet/__PROJECT__-x-y.volume\ttemplates/link.sh\n' >>files.tsv"
bad_files "範本的資料夾是符號連結" "經過符號連結" "ln -s templates tl && printf 'next\tslots\tquadlet/__PROJECT__-x-y.volume\ttl/backup.sh\n' >>files.tsv"
bad_files "部署包裡的檔不合平台的版面（多一支排程腳本）" "只收平台的版面" "printf 'next\tslots\thourly.sh\ttemplates/backup.sh\n' >>files.tsv"
bad_files "單元檔名不以專案開頭" "只收平台的版面" "printf 'next\tslots\tquadlet/other.container\tgame/quadlet/__PROJECT__-x-__GAME__@.container\n' >>files.tsv"
bad_files "不是 .container、.volume、.network 的單元" "只收平台的版面" "printf 'next\tslots\tquadlet/__PROJECT__-x.kube\ttemplates/backup.sh\n' >>files.tsv"
bad_files "路徑有 .." "只收平台的版面" "printf 'next\tslots\tquadlet/../x.volume\tservices/backoffice/quadlet/__PROJECT__-x-backoffice.volume\n' >>files.tsv"
bad_files "同一個環境一個檔對到兩列（* 與指定環境重疊）" "已經由" "printf 'next\tslots\tbackup.sh\ttemplates/backup.sh\n' >>files.tsv"
bad_files "清單上的服務沒有列" "沒有 slots 在 next 的列" "perl -ni -e 'print unless /^\*\tslots\t/' files.tsv"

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
# GM 單元只帶伺服器真的讀的變數：沒讀的變數會讓人以為保護已經做了（GM 合併分支的資安審查）。預備包另有環境（MR_STAGE，選跑法），
# 以及依環境的設定（deploy/bundle/secrets.tsv、vars.tsv）給的正式帳號設定檔的路徑、接百家樂、老虎機與搶記憶體的專案名、edge 網段與埠。關機總期限照實寫 15 秒，範本檢查 lint.sh 拿它比停止等待
gm_keys=$(sed -n 's/^Environment=\([^=]*\)=.*/\1/p' "$q/$project-x-gm@.container" | sort | tr '\n' ' ')
want_keys="GOMEMLIMIT MR_ADDR MR_EDGE_NET MR_GM_ACCOUNTS MR_GM_BACCARAT_PORT MR_GM_MEMORY_RUSH_PORT MR_GM_SLOTS_PORT MR_PROJECT MR_SHUTDOWN_TIMEOUT_MS MR_STAGE MR_STATE_DIR MR_TRUSTED_PROXIES "
if [[ "$gm_keys" == "$want_keys" ]]; then echo "通過：預備包的 GM 單元只帶伺服器讀的變數"; else echo "失敗：預備包的 GM 單元的變數應該是 $want_keys，現在是：$gm_keys"; fail=1; fi
# 依環境的設定（deploy/bundle/secrets.tsv、vars.tsv，build.sh 換掉範本的佔位行）：預備站的 GM 掛正式帳號的設定檔、把路徑告訴伺服器；
# 經 svclink 呼叫百家樂與老虎機的 GM 監聽（ADR-0006）：每一邊各掛自己的內部連線憑據，GM 連的埠就是那款開的那個
has_line "預備包的 GM：環境是 next（GM 服務：寫入、示範登入、正式帳號）" "$q/$project-x-gm@.container" "Environment=MR_STAGE=next"
has_line "預備包的 GM 掛正式帳號的設定檔" "$q/$project-x-gm@.container" "Secret=${project}_gm_accounts,type=mount,uid=65532,gid=65532,mode=0400,target=gm_accounts"
has_line "預備包的 GM 知道帳號檔在哪" "$q/$project-x-gm@.container" "Environment=MR_GM_ACCOUNTS=/run/secrets/gm_accounts"
# 正式帳號的稽核紀錄（驗收 b-gm-audit-volume AV1）：放在 GM 自己的卷，重新部署還在
has_line "預備包的 GM 把稽核紀錄放在自己的卷" "$q/$project-x-gm@.container" "Volume=$project-x-gm.volume:/var/lib/gm"
has_line "預備包的 GM 知道狀態資料夾在卷上" "$q/$project-x-gm@.container" "Environment=MR_STATE_DIR=/var/lib/gm"
has_line "預備包的 GM 卷名等於檔名" "$q/$project-x-gm.volume" "VolumeName=$project-x-gm"
has_line "預備包的 GM 掛自己的內部連線憑據" "$q/$project-x-gm@.container" "Secret=${project}_svc_gm,type=mount,uid=65532,gid=65532,mode=0400,target=svc"
if [[ "$(grep -c '^Secret=' "$q/$project-x-gm@.container")" == 2 ]]; then echo "通過：預備包的 GM 只掛帳號檔與內部連線憑據兩個秘密"; else echo "失敗：預備包的 GM 應該只掛帳號檔與內部連線憑據兩個秘密"; fail=1; fi
has_line "預備包的 GM 知道專案名（憑據的身分 gm.<專案>.internal、百家樂的位子別名）" "$q/$project-x-gm@.container" "Environment=MR_PROJECT=$project"
has_line "預備包的 GM 只連 edge 網段裡的位址" "$q/$project-x-gm@.container" "Environment=MR_EDGE_NET=172.30.0.0/24"
has_line "預備包的 GM 連百家樂的 GM 監聽" "$q/$project-x-gm@.container" "Environment=MR_GM_BACCARAT_PORT=9200"
has_line "預備包的 GM 連老虎機的 GM 監聽" "$q/$project-x-gm@.container" "Environment=MR_GM_SLOTS_PORT=9200"
has_line "預備包的 GM 連搶記憶體的 GM 監聽（唯讀的局紀錄查詢）" "$q/$project-x-gm@.container" "Environment=MR_GM_MEMORY_RUSH_PORT=9200"
qb="$q/$project-x-baccarat@.container"
has_line "預備包的百家樂掛自己的內部連線憑據" "$qb" "Secret=${project}_svc_baccarat,type=mount,uid=65532,gid=65532,mode=0400,target=svc"
has_line "預備包的百家樂：環境是 next（才開 GM 監聽）" "$qb" "Environment=MR_STAGE=next"
has_line "預備包的百家樂開 GM 監聽，埠和 GM 連的同一個" "$qb" "Environment=MR_GM_PORT=9200"
has_line "預備包的百家樂知道專案名（憑據的身分）" "$qb" "Environment=MR_PROJECT=$project"
has_line "預備包的百家樂的監聽綁在 edge 網段" "$qb" "Environment=MR_EDGE_NET=172.30.0.0/24"
has_line "預備包的百家樂知道自己是哪個位子" "$qb" "Environment=MR_SLOT=%i"
# 老虎機的 GM 監聽（games/slots/docs/spec/game-rules.md §18）：和百家樂同一個做法，三款共用一個監聽、款式在路徑裡
qsl="$q/$project-x-slots@.container"
has_line "預備包的老虎機掛自己的內部連線憑據" "$qsl" "Secret=${project}_svc_slots,type=mount,uid=65532,gid=65532,mode=0400,target=svc"
has_line "預備包的老虎機開 GM 監聽，埠和 GM 連的同一個" "$qsl" "Environment=MR_GM_PORT=9200"
has_line "預備包的老虎機知道專案名（憑據的身分）" "$qsl" "Environment=MR_PROJECT=$project"
has_line "預備包的老虎機的監聽綁在 edge 網段" "$qsl" "Environment=MR_EDGE_NET=172.30.0.0/24"
has_line "預備包的老虎機知道自己是哪個位子" "$qsl" "Environment=MR_SLOT=%i"
# 上限照 ADR-0006 決策 6：用伺服器的預設（每個位子各算一份），部署不放大
if grep -qE '^Environment=MR_GM_CAP_' "$qsl" "$qb"; then echo "失敗：預備包的遊戲單元改了 GM 調整的上限"; fail=1; else echo "通過：預備包的遊戲單元不改 GM 調整的上限（用伺服器的預設）"; fi
has_line "GM 單元：停止寬限 15 秒（GM 服務收到停止訊號後等進行中的請求最多這麼久）" "$q/$project-x-gm@.container" "Environment=MR_SHUTDOWN_TIMEOUT_MS=15000"
has_line "GM 單元：edge 網路上每個位子一個別名" "$q/$project-x-gm@.container" "Network=edge.network:alias=$project-gm-%i"
has_line "GM 單元：執行檔在 /app/gm/" "$q/$project-x-gm@.container" "Entrypoint=/app/gm/server"
if grep -q 'jwt_secret' "$q/$project-x-gm@.container"; then echo "失敗：GM 單元拿到遊戲的 JWT 密鑰"; fail=1; else echo "通過：GM 單元不拿遊戲的 JWT 密鑰"; fi
# 舊的接法（權杖、網址、私有網路的網段、內部端點、私有網路與 drop-in）都不在：GM 經 svclink 接百家樂（ADR-0006 決策 1、2）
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
# 沒放 GM 就沒有它的權杖、帳號檔、憑據、私有網路與 drop-in；百家樂的 GM 監聽照依環境的設定開（設定只看環境，不看放了哪些服務）
if grep -rqE 'gm_token|MR_GM_(TOKEN|ACCOUNTS|BACCARAT)|svc_gm|gm-net' "$tmp/multi/$project" || [[ -n "$(find "$tmp/multi/$project" -name '*.d')" ]]; then
  echo "失敗：沒放 GM 的部署包有 GM 的權杖、帳號檔、憑據、網路或 drop-in"; fail=1
else
  echo "通過：沒放 GM 時沒有它的權杖、帳號檔、憑據、私有網路與 drop-in"
fi
# 大廳：部署了的後台是「開啟」連到 /gm/、站台照遊戲一樣轉送；沒部署的營運後台不列、也不預留
s=$tmp/gm/$project/site.caddy
if grep -qE 'data-testid="lobby-open-gm" href="/gm/"' "$s"; then echo "通過：大廳的 GM 後台連到 /gm/"; else echo "失敗：大廳的 GM 後台沒連到 /gm/"; fail=1; fi
if grep -qE '^[[:space:]]*handle_path /gm/\*' "$s"; then echo "通過：/gm/ 轉送給 GM"; else echo "失敗：/gm/ 沒有轉送"; fail=1; fi
if grep -qE 'lobby-tool-backoffice|/backoffice/|建置中|@building-' "$s"; then echo "失敗：沒部署的營運後台還列在大廳或站台設定"; fail=1; else echo "通過：沒部署的營運後台不列、不預留"; fi
# GM 的示範那一份（服務 gm-demo，驗收 b-gm-demo-service DS5、DS7、DS9）：手上沒有任何鑰匙。單元只有範本的五個變數，
# 沒有秘密、沒有卷、沒有依環境的設定；執行檔是自己的進入點。放了它，GM 的單元一個位元組都不變（模式沒設就是只正式，單元不寫模式）。
# 大廳的「GM 後台」（免登入）連到 /gm-demo/、排在正式那一格前面；站台照遊戲一樣轉送 /gm-demo/
dq=$tmp/demo/$project/quadlet/$project-x-gm-demo@.container
dkeys=$(sed -n 's/^Environment=\([^=]*\)=.*/\1/p' "$dq" 2>/dev/null | sort | tr '\n' ' ')
if [[ "$dkeys" == "GOMEMLIMIT MR_ADDR MR_SHUTDOWN_TIMEOUT_MS MR_STAGE MR_TRUSTED_PROXIES " ]]; then echo "通過：示範那一份的單元只帶範本的五個變數"; else echo "失敗：示範那一份的單元的變數應該是範本的五個，現在是：${dkeys:-（沒有單元）}"; fail=1; fi
has_line "示範那一份：執行檔是自己的進入點" "$dq" "Entrypoint=/app/gm-demo/server"
has_line "示範那一份：環境照專案（預備）" "$dq" "Environment=MR_STAGE=next"
has_line "示範那一份：edge 網路上每個位子一個別名" "$dq" "Network=edge.network:alias=$project-gm-demo-%i"
has_line "示範那一份：容器名稱照服務" "$dq" "ContainerName=$project-gm-demo-%i"
if [[ -f "$dq" ]] && ! grep -qE '^(Secret|Volume)=' "$dq"; then echo "通過：示範那一份的單元沒有秘密、沒有卷"; else echo "失敗：示範那一份的單元有秘密或卷（或沒有單元）"; fail=1; fi
if cmp -s "$tmp/gmsolo/$project/quadlet/$project-x-gm@.container" "$tmp/demo/$project/quadlet/$project-x-gm@.container"; then echo "通過：放了示範那一份，GM 的單元一個位元組都不變"; else echo "失敗：放了示範那一份之後 GM 的單元不一樣了"; fail=1; fi
s=$tmp/demo/$project/site.caddy
if grep -qE '^[[:space:]]*handle_path /gm-demo/\*' "$s"; then echo "通過：/gm-demo/ 轉送給示範那一份"; else echo "失敗：/gm-demo/ 沒有轉送"; fail=1; fi
if grep -qE "reverse_proxy $project-gm-demo-a:8080 $project-gm-demo-b:8080" "$s"; then echo "通過：/gm-demo/ 轉到示範那一份的兩個位子"; else echo "失敗：/gm-demo/ 沒轉到示範那一份的位子"; fail=1; fi
dat=$(grep -n 'data-testid="lobby-open-gm-demo" href="/gm-demo/"' "$s" | head -1 | cut -d: -f1)
gat=$(grep -n 'data-testid="lobby-open-gm" href="/gm/"' "$s" | head -1 | cut -d: -f1)
if [[ -n "$dat" && -n "$gat" ]] && ((dat < gat)); then echo "通過：大廳的示範那一格連到 /gm-demo/、排在正式那一格前面"; else echo "失敗：大廳要有連到 /gm-demo/ 與 /gm/ 的兩格、示範在前（第 ${dat:-?}、${gat:-?} 行）"; fail=1; fi
# 營運後台（deploy/services.json 的 backoffice）：放了就是大廳的「開啟」連到 /backoffice/、站台照遊戲一樣轉送；單元只有它自己的範本單元與狀態卷（BR12）
s=$tmp/plat/$project/site.caddy
if grep -qE 'data-testid="lobby-open-backoffice" href="/backoffice/"' "$s"; then echo "通過：大廳的營運後台連到 /backoffice/"; else echo "失敗：大廳的營運後台沒連到 /backoffice/"; fail=1; fi
if grep -qE '^[[:space:]]*handle_path /backoffice/\*' "$s"; then echo "通過：/backoffice/ 轉送給營運後台"; else echo "失敗：/backoffice/ 沒有轉送"; fail=1; fi
bo_found=("$tmp/plat/$project/quadlet/"*backoffice*)
bo_units=0
for u in "${bo_found[@]}"; do [[ -e "$u" ]] && bo_units=$((bo_units + 1)); done
if [[ "$bo_units" == 2 && -f "$tmp/plat/$project/quadlet/$project-x-backoffice@.container" && -f "$tmp/plat/$project/quadlet/$project-x-backoffice.volume" ]]; then
  echo "通過：營運後台只有自己的範本單元與狀態卷"
else
  echo "失敗：營運後台的單元應該恰好兩個（$project-x-backoffice@.container 與 $project-x-backoffice.volume），現在 $bo_units 個"; fail=1
fi
if grep -qE 'lobby-tools|lobby-tool-|建置中|@building-' "$tmp/multi/$project/site.caddy"; then echo "失敗：沒部署後台的部署包還有後台區或預留"; fail=1; else echo "通過：沒部署後台時大廳沒有後台區、站台沒有預留"; fi
# 正式環境放 GM 後台（envs 有 prod，裁決 D-2026-12-11-B-01）：只有示範身分、只記在後台自己的帳本（ADR-0005 決策 5，2026-12-15 改）。
# 正式包收得下它、check.sh 放行；單元恰好一個、帶 edge 的固定位址、不拿秘密與 GM 的變數，大廳的「開啟」連到 /gm/
if ! "$here/build.sh" arcade "$image" arcade.example.com "$tmp/prod-gm" baccarat memory-rush slots gm >"$tmp/prod-gm.log" 2>&1; then
  echo "失敗：正式環境放了 GM 後台的部署包產生不出來"; sed "s/^/  /" "$tmp/prod-gm.log"; fail=1
else
  pg="$tmp/prod-gm/arcade"
  if "$here/check.sh" "$tmp/prod-gm/bundle.tar.gz" arcade "$image" arcade.example.com baccarat memory-rush slots gm >"$tmp/prod-gm.log" 2>&1; then echo "通過：check.sh 放行放了 GM 的正式包"; else echo "失敗：check.sh 擋下放了 GM 的正式包："; sed "s/^/  /" "$tmp/prod-gm.log"; fail=1; fi
  pu=("$pg/quadlet/"*-x-gm@*)
  if [[ ${#pu[@]} == 1 && -f "$pg/quadlet/arcade-x-gm@.container" ]]; then echo "通過：正式包有 GM 的單元，恰好一個"; else echo "失敗：正式包的 GM 單元應該恰好一個（arcade-x-gm@.container）：${pu[*]}"; fail=1; fi
  has_line "正式包的 GM 帶 edge 的固定位址" "$pg/quadlet/arcade-x-gm@.container" "Environment=MR_TRUSTED_PROXIES=172.30.0.2"
  has_line "正式包的 GM：環境是 prod（只有示範身分）" "$pg/quadlet/arcade-x-gm@.container" "Environment=MR_STAGE=prod"
  # 範本兩個環境共用（AV2）：正式包也有 GM 的卷，只有示範身分，所以卷裡只會有一個空的稽核紀錄檔
  has_line "正式包的 GM 也掛自己的卷" "$pg/quadlet/arcade-x-gm@.container" "Volume=arcade-x-gm.volume:/var/lib/gm"
  has_line "正式包的 GM 卷名等於檔名" "$pg/quadlet/arcade-x-gm.volume" "VolumeName=arcade-x-gm"
  if grep -q '^Secret=' "$pg/quadlet/arcade-x-gm@.container"; then echo "失敗：正式包的 GM 單元拿了秘密"; fail=1; else echo "通過：正式包的 GM 單元不拿秘密"; fi
  if grep -rqE 'gm_token|gm_accounts|svc_gm|MR_GM' "$pg/quadlet"; then echo "失敗：正式包放了 GM 之後有 GM 的權杖、帳號、憑據或變數"; fail=1; else echo "通過：正式包放了 GM 也沒有 GM 的權杖、帳號、憑據與變數"; fi
  # ADR-0006 決策 5：正式環境的 GM 不接遊戲，單元沒有內部連線的憑據、埠、edge 網段、位子與專案名
  if grep -qE 'svc_|ops_key|drill_key|_PORT=|MR_EDGE_NET|MR_SLOT|MR_PROJECT' "$pg/quadlet/arcade-x-gm@.container"; then
    echo "失敗：正式包的 GM 單元有內部連線的憑據或設定："; grep -nE 'svc_|ops_key|drill_key|_PORT=|MR_EDGE_NET|MR_SLOT|MR_PROJECT' "$pg/quadlet/arcade-x-gm@.container" | sed "s/^/  /"; fail=1
  else
    echo "通過：正式包的 GM 單元沒有內部連線的憑據、埠、edge 網段與位子"
  fi
  for u in arcade-x-baccarat arcade-x-slots arcade-memory-rush; do
    if grep -q 'MR_STAGE' "$pg/quadlet/$u@.container"; then echo "失敗：正式包的 $u 帶了環境（表上只給預備；老虎機沒設就是正式環境，只載入正式站開放的款式；三款沒設就不開 GM 監聽）"; fail=1; else echo "通過：正式包的 $u 不帶環境"; fi
  done
  if grep -qE 'data-testid="lobby-open-gm" href="/gm/"' "$pg/site.caddy"; then echo "通過：正式大廳的 GM 後台連到 /gm/"; else echo "失敗：正式大廳的 GM 後台沒連到 /gm/"; fail=1; fi
fi
# 正式環境放示範那一份（gm-demo，envs 有 prod；驗收 b-gm-demo-service DS4、DS5）：check.sh 放行；單元帶 prod、沒有秘密與卷，大廳的示範那一格連到 /gm-demo/
if ! "$here/build.sh" arcade "$image" arcade.example.com "$tmp/prod-demo" memory-rush gm gm-demo >"$tmp/prod-demo.log" 2>&1; then
  echo "失敗：正式環境放了示範那一份的部署包產生不出來"; sed "s/^/  /" "$tmp/prod-demo.log"; fail=1
else
  pd="$tmp/prod-demo/arcade"
  if "$here/check.sh" "$tmp/prod-demo/bundle.tar.gz" arcade "$image" arcade.example.com memory-rush gm gm-demo >"$tmp/prod-demo.log" 2>&1; then echo "通過：check.sh 放行放了示範那一份的正式包"; else echo "失敗：check.sh 擋下放了示範那一份的正式包："; sed "s/^/  /" "$tmp/prod-demo.log"; fail=1; fi
  has_line "正式包的示範那一份：環境是 prod" "$pd/quadlet/arcade-x-gm-demo@.container" "Environment=MR_STAGE=prod"
  if grep -qE '^(Secret|Volume)=|MR_GM' "$pd/quadlet/arcade-x-gm-demo@.container"; then echo "失敗：正式包的示範那一份有秘密、卷或 GM 的變數"; fail=1; else echo "通過：正式包的示範那一份沒有秘密、卷與 GM 的變數"; fi
  if grep -qE 'data-testid="lobby-open-gm-demo" href="/gm-demo/"' "$pd/site.caddy"; then echo "通過：正式大廳的示範那一格連到 /gm-demo/"; else echo "失敗：正式大廳的示範那一格沒連到 /gm-demo/"; fail=1; fi
fi
# 宣告沒列 prod 的平台服務照舊進不了正式包：換一份 gm 只有 next 的宣告（deploy/ci/services.sh 讀 DEPLOY_SERVICES），build.sh 擋（check.sh 用同一組參數重新產生，一樣擋）
jq '(.services[] | select(.id == "gm") | .envs) = ["next"]' "$here/../services.json" >"$tmp/next-only.json" || { echo "失敗：產生不出只放預備的宣告"; fail=1; }
if DEPLOY_SERVICES="$tmp/next-only.json" "$here/build.sh" arcade "$image" arcade.example.com "$tmp/prod-gm-next-only" memory-rush gm >"$tmp/bad.log" 2>&1; then
  echo "失敗：宣告只放預備的 GM 進了正式環境的部署包"; fail=1
elif ! grep -q 'envs' "$tmp/bad.log" || [[ -e "$tmp/prod-gm-next-only" ]]; then
  echo "失敗：正式環境收只放預備的服務，訊息要提到 envs、而且不留下輸出目錄："; sed "s/^/  /" "$tmp/bad.log"; fail=1
else
  echo "通過：build.sh 不把宣告只放預備的服務放進正式包"
fi
# 營運後台放正式環境（envs 有 prod；資安審查 2026-12-11 的條件：限流照來源算，D 線那顆先合併）：
# 正式包收得下它、單元只有一個、帶 edge 的固定位址（伺服器拿它認訪客來源），大廳的「開啟」連到 /backoffice/
if ! "$here/build.sh" arcade "$image" arcade.example.com "$tmp/prod-bo" baccarat memory-rush slots backoffice >"$tmp/bo.log" 2>&1; then
  echo "失敗：正式環境放了營運後台的部署包產生不出來"; sed "s/^/  /" "$tmp/bo.log"; fail=1
else
  pb="$tmp/prod-bo/arcade"
  pb_units=("$pb/quadlet/"*backoffice*)
  if [[ ${#pb_units[@]} == 2 && -f "$pb/quadlet/arcade-x-backoffice@.container" && -f "$pb/quadlet/arcade-x-backoffice.volume" ]]; then echo "通過：正式包有營運後台的範本單元與狀態卷"; else echo "失敗：正式包的營運後台應該恰好有範本單元與狀態卷（arcade-x-backoffice@.container、arcade-x-backoffice.volume）：${pb_units[*]}"; fail=1; fi
  if grep -qx 'Environment=MR_TRUSTED_PROXIES=172.30.0.2' "$pb/quadlet/arcade-x-backoffice@.container"; then echo "通過：正式包的營運後台帶 edge 的固定位址（限流照來源算）"; else echo "失敗：正式包的營運後台沒帶 MR_TRUSTED_PROXIES=172.30.0.2"; fail=1; fi
  if grep -qE 'data-testid="lobby-open-backoffice" href="/backoffice/"' "$pb/site.caddy"; then echo "通過：正式大廳的營運後台連到 /backoffice/"; else echo "失敗：正式大廳的營運後台沒連到 /backoffice/"; fail=1; fi
  if grep -qE 'lobby-(tool|open)-gm' "$pb/site.caddy"; then echo "失敗：正式大廳列了 GM 後台（這一包沒放 GM，大廳只列放了的後台）"; fail=1; else echo "通過：正式大廳只列放了的後台（沒有 GM）"; fi
  # 正式環境也跑正式模式、讀真的統計（ADR-0006 決策 5、裁決 D-2026-12-18-D-01）：環境是 prod，唯一允許的版本是這次部署的版本
  has_line "正式包的營運後台：環境是 prod（讀 sites/prod.yaml）" "$pb/quadlet/arcade-x-backoffice@.container" "Environment=MR_STAGE=prod"
  has_line "正式包的營運後台：部署版本是映像的標籤" "$pb/quadlet/arcade-x-backoffice@.container" "Environment=MR_BUILD_VERSION=${image##*:}"
fi
# 環境與部署版本（驗收 d-backoffice-real BR7、裁決 D-2026-12-11-D-01）：預備站的營運後台跑正式模式，把部署版本當成唯一允許的版本；
# 遊戲的單元給同一個值（映像的標籤）。GM 不讀部署版本，所以不給（上面的 GM 變數名單）；環境兩個後台都讀（GM 靠它選跑法）
tag=${image##*:}
qp=$tmp/plat/$project/quadlet
has_line "預備包的營運後台：環境是 next（正式模式）" "$qp/$project-x-backoffice@.container" "Environment=MR_STAGE=next"
has_line "兩個後台都放時 GM 的環境也是 next" "$qp/$project-x-gm@.container" "Environment=MR_STAGE=next"
# 營運後台的統計連線（驗收 d-backoffice-real BR13、BR15、BR16，裁決 D-2026-12-15-D-01）：表上的列就是這幾行；正式包的行在下面「正式包的依環境設定」
has_line "預備包的百家樂開統計監聽" "$qp/$project-x-baccarat@.container" "Environment=MR_STATS_PORT=9100"
has_line "預備包的百家樂掛自己的營運金鑰" "$qp/$project-x-baccarat@.container" "Secret=${project}_ops_key_baccarat,type=env,target=MR_OPS_KEY"
has_line "預備包的老虎機開統計監聽" "$qp/$project-x-slots@.container" "Environment=MR_STATS_PORT=9100"
has_line "預備包的老虎機掛自己的營運金鑰" "$qp/$project-x-slots@.container" "Secret=${project}_ops_key_slots,type=env,target=MR_OPS_KEY"
has_line "預備包的營運後台掛自己的內部連線憑據" "$qp/$project-x-backoffice@.container" "Secret=${project}_svc_backoffice,type=mount,uid=65532,gid=65532,mode=0400,target=svc"
has_line "預備包的營運後台掛百家樂的營運金鑰" "$qp/$project-x-backoffice@.container" "Secret=${project}_ops_key_baccarat,type=env,target=MR_OPS_KEY_BACCARAT"
has_line "預備包的營運後台掛老虎機的營運金鑰" "$qp/$project-x-backoffice@.container" "Secret=${project}_ops_key_slots,type=env,target=MR_OPS_KEY_SLOTS"
# 搶記憶體沒有 GM 監聽：統計監聽用的專案名、edge 網段、位子由它自己的列給（BR16）
has_line "預備包的搶記憶體開統計監聽" "$qp/$project-memory-rush@.container" "Environment=MR_STATS_PORT=9100"
has_line "預備包的搶記憶體帶專案名（監聽只收 <專案>.internal 的憑據）" "$qp/$project-memory-rush@.container" "Environment=MR_PROJECT=$project"
has_line "預備包的搶記憶體帶 edge 網段（監聽綁在自己在 edge 裡的位址）" "$qp/$project-memory-rush@.container" "Environment=MR_EDGE_NET=172.30.0.0/24"
has_line "預備包的搶記憶體帶位子" "$qp/$project-memory-rush@.container" "Environment=MR_SLOT=%i"
has_line "預備包的搶記憶體掛自己的內部連線憑據" "$qp/$project-memory-rush@.container" "Secret=${project}_svc_memory_rush,type=mount,uid=65532,gid=65532,mode=0400,target=svc"
has_line "預備包的搶記憶體掛自己的營運金鑰" "$qp/$project-memory-rush@.container" "Secret=${project}_ops_key_memory_rush,type=env,target=MR_OPS_KEY"
has_line "預備包的營運後台掛搶記憶體的營運金鑰" "$qp/$project-x-backoffice@.container" "Secret=${project}_ops_key_memory_rush,type=env,target=MR_OPS_KEY_MEMORY_RUSH"
# 演練憑證（驗收 d-backoffice-real BR14、BR16，d-slots-drill SD1）：表上給三款各自的一行；平台服務沒有
has_line "預備包的百家樂掛自己的演練憑證" "$qp/$project-x-baccarat@.container" "Secret=${project}_drill_key_baccarat,type=env,target=MR_DRILL_KEY"
has_line "預備包的老虎機掛自己的演練憑證" "$qp/$project-x-slots@.container" "Secret=${project}_drill_key_slots,type=env,target=MR_DRILL_KEY"
has_line "預備包的搶記憶體掛自己的演練憑證" "$qp/$project-memory-rush@.container" "Secret=${project}_drill_key_memory_rush,type=env,target=MR_DRILL_KEY"
if grep -qiE '^(Secret=.*drill|Environment=MR_DRILL)' "$qp/$project-x-gm@.container" "$qp/$project-x-backoffice@.container"; then
  echo "失敗：平台服務帶了演練憑證的行"; fail=1
else
  echo "通過：平台服務（兩個後台）沒有演練憑證的行"
fi
for u in "$project-x-backoffice@.container" "$project-memory-rush@.container" "$project-x-slots@.container" "$project-x-baccarat@.container"; do
  has_line "${u%@.container} 的部署版本是映像的標籤" "$qp/$u" "Environment=MR_BUILD_VERSION=$tag"
done
# 百家樂與搶記憶體靠它開 GM 監聽；老虎機靠它載入只開預備環境的款式（games/slots/docs/spec/engine.md §3.2 的 stages）。
# 範本只給兩個後台 MR_STAGE，遊戲只帶依環境的設定給的那一個（驗收 g-mr-gm-lookup ML16：搶記憶體預備有、正式沒有，正式那一側在上面）
for u in "$project-x-baccarat" "$project-x-slots" "$project-memory-rush"; do
  if [[ "$(grep -c '^Environment=MR_STAGE=next$' "$qp/$u@.container")" == 1 && "$(grep -c '^Environment=MR_STAGE=' "$qp/$u@.container")" == 1 ]]; then
    echo "通過：預備包的 $u 只帶依環境的設定給的一個 MR_STAGE=next"
  else
    echo "失敗：預備包的 $u 應該恰好一個 MR_STAGE，值是 next（依環境的設定給的）"; fail=1
  fi
done
has_line "預備包的搶記憶體開 GM 監聽，埠和 GM 連的同一個" "$qp/$project-memory-rush@.container" "Environment=MR_GM_PORT=9200"
# 依環境的設定是通用的查表（deploy/bundle/secrets.tsv、vars.tsv）：一款接上統計就只是多幾列。兩張表拿掉搶記憶體的列（per-env.sh 讀 SECRETS_TABLE、VARS_TABLE），
# 搶記憶體就沒有統計連線與演練的行、別款一個位元組都不差
grep -vE $'^(next|prod)\tmemory-rush\t|ops_key_memory_rush' "$here/secrets.tsv" >"$tmp/secrets-nomr.tsv"
grep -vE $'^(next|prod)\tmemory-rush\t|\tMR_GM_MEMORY_RUSH_PORT\t' "$here/vars.tsv" >"$tmp/vars-nomr.tsv"
if SECRETS_TABLE=$tmp/secrets-nomr.tsv VARS_TABLE=$tmp/vars-nomr.tsv "$here/build.sh" "$project" "$image" "$domain" "$tmp/sec-nomr" baccarat memory-rush slots gm >"$tmp/build.log" 2>&1; then
  qs=$tmp/sec-nomr/$project/quadlet
  if grep -qiE '^(Secret=.*(_svc_|ops_key|drill)|Environment=MR_(STATS_PORT|OPS_KEY|DRILL|PROJECT|EDGE_NET|SLOT|STAGE|GM_PORT))' "$qs/$project-memory-rush@.container"; then
    echo "失敗：表上拿掉搶記憶體的列，它還帶著統計連線、GM 監聽或演練的行"; fail=1
  else
    echo "通過：表上拿掉搶記憶體的列，它就沒有統計連線、GM 監聽與演練的行"
  fi
  has_line "表上拿掉搶記憶體的列：GM 照舊掛自己的帳號檔" "$qs/$project-x-gm@.container" "Secret=${project}_gm_accounts,type=mount,uid=65532,gid=65532,mode=0400,target=gm_accounts"
  for u in "$project-x-baccarat@.container" "$project-x-slots@.container"; do
    if cmp -s "$qs/$u" "$tmp/gm/$project/quadlet/$u"; then echo "通過：表上只少搶記憶體的列，${u%@.container} 一個位元組都不差"; else echo "失敗：表上只少搶記憶體的列，$u 卻變了"; fail=1; fi
  done
  # GM 只少連搶記憶體的那一行（那一列跟著搶記憶體的列一起拿掉，per-env.sh 要求成對）
  if diff <(grep -vxF 'Environment=MR_GM_MEMORY_RUSH_PORT=9200' "$tmp/gm/$project/quadlet/$project-x-gm@.container") "$qs/$project-x-gm@.container" >/dev/null; then
    echo "通過：表上只少搶記憶體的列，GM 只少連搶記憶體的那一行"
  else
    echo "失敗：表上只少搶記憶體的列，GM 除了連搶記憶體的那一行還有別的不同"; fail=1
  fi
else
  echo "失敗：表上拿掉搶記憶體的列時，預備包產生不出來："; sed "s/^/  /" "$tmp/build.log"; fail=1
fi
# 正式包的依環境設定（驗收 d-backoffice-real BR17）：和兩張表都是空的時候產生的正式包比，每個單元多出來的行恰好是下面寫的這幾行。
# 預期寫死在這裡、不從表推：表上多一列、少一列或寫錯，這裡就紅。GM 的兩份都一行都沒有
printf '# 空表\n' >"$tmp/empty.tsv"
prod_svcs=(baccarat memory-rush slots gm gm-demo backoffice)
# prod_game <代號（底線）>：一款遊戲在正式環境多的行
prod_game() {
  printf '%s\n' "Secret=arcade_svc_$1,type=mount,uid=65532,gid=65532,mode=0400,target=svc" "Secret=arcade_ops_key_$1,type=env,target=MR_OPS_KEY" \
    "Secret=arcade_drill_key_$1,type=env,target=MR_DRILL_KEY" \
    Environment=MR_STATS_PORT=9100 Environment=MR_PROJECT=arcade Environment=MR_EDGE_NET=172.30.0.0/24 Environment=MR_SLOT=%i
}
prod_want() {
  case $1 in
    baccarat) prod_game baccarat ;;
    memory-rush) prod_game memory_rush ;;
    slots) prod_game slots ;;
    backoffice) printf '%s\n' Secret=arcade_svc_backoffice,type=mount,uid=65532,gid=65532,mode=0400,target=svc \
      Secret=arcade_ops_key_baccarat,type=env,target=MR_OPS_KEY_BACCARAT Secret=arcade_ops_key_slots,type=env,target=MR_OPS_KEY_SLOTS \
      Secret=arcade_ops_key_memory_rush,type=env,target=MR_OPS_KEY_MEMORY_RUSH ;;
    gm | gm-demo) ;;
  esac
}
if "$here/build.sh" arcade "$image" arcade.example.com "$tmp/prod-all" "${prod_svcs[@]}" >"$tmp/build.log" 2>&1 &&
  SECRETS_TABLE=$tmp/empty.tsv VARS_TABLE=$tmp/empty.tsv "$here/build.sh" arcade "$image" arcade.example.com "$tmp/prod-bare" "${prod_svcs[@]}" >"$tmp/build.log" 2>&1; then
  for id in "${prod_svcs[@]}"; do
    u="arcade-x-$id@.container"; [[ "$id" == memory-rush ]] && u="arcade-memory-rush@.container"
    # diff 的 < 是少掉的行、> 是多出來的行；少掉任何一行也算不同
    if diff <(diff "$tmp/prod-bare/arcade/quadlet/$u" "$tmp/prod-all/arcade/quadlet/$u" | grep '^[<>]' | LC_ALL=C sort) <(prod_want "$id" | sed 's/^/> /' | LC_ALL=C sort) >"$tmp/prod-diff.log"; then
      echo "通過：正式包的依環境設定：$id 多出來的恰好是預期的 $(prod_want "$id" | grep -c .) 行"
    else
      echo "失敗：正式包的依環境設定：$id 和預期不同（< 是多的、> 是少的）："; sed 's/^/  /' "$tmp/prod-diff.log"; fail=1
    fi
  done
  if diff -rq "$tmp/prod-bare/arcade" "$tmp/prod-all/arcade" | grep -vE 'quadlet/arcade-(memory-rush|x-(baccarat|slots|backoffice))@\.container' >"$tmp/prod-diff.log"; then
    echo "失敗：正式包的依環境設定改到了別的檔："; sed 's/^/  /' "$tmp/prod-diff.log"; fail=1
  else
    echo "通過：正式包的依環境設定只動到三款與營運後台的單元"
  fi
else
  echo "失敗：正式包產生不出來："; sed "s/^/  /" "$tmp/build.log"; fail=1
fi
# 沒有列的服務，範本的佔位那一行整行拿掉、不留痕跡：兩張表都換成只有說明的空表產生一次，表上沒有列的單元和用真的表產生的一個位元組都不差；
# 表上有列的搶記憶體、百家樂、老虎機、GM 與營運後台拿掉表上的行之後也一樣（範本裡除了佔位那一行，沒有別的依環境的東西）
if SECRETS_TABLE=$tmp/empty.tsv VARS_TABLE=$tmp/empty.tsv "$here/build.sh" "$project" "$image" "$domain" "$tmp/no-table" baccarat memory-rush slots gm backoffice >"$tmp/build.log" 2>&1; then
  for id in memory-rush baccarat slots gm backoffice; do
    u="$project-x-$id@.container"; [[ "$id" == memory-rush ]] && u="$project-memory-rush@.container"
    if extra=$("$here/per-env.sh" lines next "$id" "$project" 2>&1) && diff <(grep -vxF -f <(printf '%s\n' "$extra") "$tmp/plat/$project/quadlet/$u") "$tmp/no-table/$project/quadlet/$u" >/dev/null; then
      echo "通過：$id 的單元拿掉表上的行，和沒有表時一樣"
    else
      echo "失敗：$id 的單元除了表上的行還有別的差異"; diff <(grep -vxF -f <(printf '%s\n' "$extra") "$tmp/plat/$project/quadlet/$u") "$tmp/no-table/$project/quadlet/$u" | sed 's/^/  /'; fail=1
    fi
  done
else
  echo "失敗：兩張表都是空的時候，預備包產生不出來："; sed "s/^/  /" "$tmp/build.log"; fail=1
fi
# 表本身寫錯就不產生（per-env.sh 先驗兩張表，任何一列不合就失敗，不猜），也不留下輸出目錄
# bad_table <名稱> <訊息要含> <多加的一列（欄位以 \t 分隔，可以空）> [先拿掉含這段字的列]
bad_table() {
  { if [[ -n "${4-}" ]]; then grep -vF -- "$4" "$here/secrets.tsv"; else cat "$here/secrets.tsv"; fi; printf '%b\n' "$3"; } >"$tmp/secrets-bad.tsv"
  if SECRETS_TABLE=$tmp/secrets-bad.tsv "$here/build.sh" "$project" "$image" "$domain" "$tmp/bad" memory-rush gm >"$tmp/bad.log" 2>&1; then
    echo "失敗：秘密表「$1」沒被擋下"; fail=1
    rm -rf "$tmp/bad" # 後面的案例要靠「不留下輸出目錄」判斷
  elif ! grep -q -- "$2" "$tmp/bad.log" || [[ -e "$tmp/bad" ]]; then
    echo "失敗：秘密表「$1」的訊息要含「$2」、而且不留下輸出目錄："; sed "s/^/  /" "$tmp/bad.log"; fail=1
  else
    echo "通過：秘密表擋下「$1」"
  fi
}
bad_table "環境不是 next 或 prod" "環境只能是" 'staging\tgm\tx_key\tenv\tMR_X\t-'
bad_table "不認得的服務" "既不是" 'next\tnope\tx_key\tenv\tMR_X\t-'
bad_table "秘密名稱有連字號（平台建的是 <專案>_<名稱>）" "秘密名稱" 'next\tgm\tx-key\tenv\tMR_X\t-'
bad_table "秘密名稱有兩個連續底線（範本的佔位符）" "秘密名稱" 'next\tgm\tx__key\tenv\tMR_X\t-'
bad_table "掛法不是 env 或 mount" "掛法" 'next\tgm\tx_key\tfile\tx_key\t-'
bad_table "env 的目標不是變數名" "目標" 'next\tgm\tx_key\tenv\tmr_x\t-'
bad_table "mount 的目標是路徑" "目標" 'next\tgm\tx_key\tmount\t/etc/x\t-'
bad_table "env 也給路徑變數" "路徑變數" 'next\tgm\tx_key\tenv\tMR_X\tMR_X_FILE'
bad_table "路徑變數不是 MR_ 開頭" "路徑變數" 'next\tgm\tx_key\tmount\tx_key\tPATH'
bad_table "同一列寫兩次" "兩次" 'next\tgm\tgm_accounts\tmount\tgm_accounts\tMR_GM_ACCOUNTS'
bad_table "兩個秘密掛到同一個檔" "目標" 'next\tgm\tother_accounts\tmount\tgm_accounts\t-'
bad_table "兩個秘密給同一個變數" "變數" 'next\tgm\tother_accounts\tmount\tother_accounts\tMR_GM_ACCOUNTS'
bad_table "少一欄" "欄" 'next\tgm\tx_key\tenv\tMR_X'
bad_table "欄位有空白" "秘密名稱" 'next\tgm\tx key\tenv\tMR_X\t-'
# 內部連線憑據（ADR-0006 決策 5、10）：只在預備、每個服務只掛自己那一份、掛成檔案
bad_table "掛了別的服務的內部連線憑據" "只掛自己那一份" 'next\tgm\tsvc_baccarat\tmount\tsvc_b\t-'
bad_table "內部連線憑據放進環境變數" "掛成檔案" 'next\tmemory-rush\tsvc_memory_rush\tenv\tMR_SVC\t-' 'svc_memory_rush'
bad_table "搶記憶體少了內部連線憑據卻開統計監聽" "內部連線憑據 svc_memory_rush" '' 'svc_memory_rush'
bad_table "百家樂少了內部連線憑據卻開 GM 監聽" "內部連線憑據 svc_baccarat" '' 'svc_baccarat'
bad_table "老虎機少了內部連線憑據卻開 GM 監聽" "內部連線憑據 svc_slots" '' 'svc_slots'
# 營運後台的統計連線（裁決 D-2026-12-15-D-01）：營運金鑰與統計監聽成對、名稱與變數名逐字綁定，改名、掛成檔案、給別的服務都擋
bad_table "營運金鑰掛成檔案" "放進環境變數" 'next\tmemory-rush\tops_key_memory_rush\tmount\tops_key\t-' "$(printf 'memory-rush\tops_key_memory_rush')"
bad_table "自己的營運金鑰換了變數名" "放進 MR_OPS_KEY" 'next\tmemory-rush\tops_key_memory_rush\tenv\tMR_KEY\t-' "$(printf 'memory-rush\tops_key_memory_rush')"
bad_table "營運金鑰改名" "只收 ops_key_" 'next\tmemory-rush\tmemory_rush_admin\tenv\tMR_OPS_KEY\t-' "$(printf 'memory-rush\tops_key_memory_rush')"
bad_table "營運金鑰的變數拿來放別的秘密" "只收 ops_key_" 'next\tbackoffice\tjwt_secret\tenv\tMR_OPS_KEY_BACCARAT\t-' 'MR_OPS_KEY_BACCARAT'
bad_table "GM 拿了百家樂的營運金鑰" "只給統計的用戶端" 'next\tgm\tops_key_baccarat\tenv\tMR_OPS_KEY_BACCARAT\t-'
bad_table "營運後台的金鑰變數名和遊戲對不上" "變數名和遊戲對得上" 'next\tbackoffice\tops_key_baccarat\tenv\tMR_OPS_KEY_MEMORY_RUSH\t-' "$(printf 'backoffice\tops_key_')"
# 三款都接上了：拿掉搶記憶體自己的列與變數（沒開統計監聽），營運後台留著它的金鑰
VARS_TABLE=$tmp/vars-nomr.tsv bad_table "營運後台拿了沒開統計監聽的遊戲的金鑰" "沒有開統計監聽" '' "$(printf '\tmemory-rush\t')"
bad_table "營運後台少了搶記憶體的營運金鑰" "要掛它的營運金鑰 ops_key_memory_rush" '' 'MR_OPS_KEY_MEMORY_RUSH'
bad_table "搶記憶體開了統計監聽卻沒掛自己的營運金鑰" "掛自己的營運金鑰 ops_key_memory_rush" '' "$(printf 'memory-rush\tops_key_memory_rush')"
bad_table "營運後台少了老虎機的營運金鑰" "要掛它的營運金鑰 ops_key_slots" '' 'MR_OPS_KEY_SLOTS'
bad_table "老虎機開了統計監聽卻沒掛自己的營運金鑰" "掛自己的營運金鑰 ops_key_slots" '' "$(printf 'slots\tops_key_slots')"
# 範本本來就有的秘密不進表（per-env.sh 的 tmpl_names；名稱和範本檢查 lint.sh 的 tmpl_secrets 一致，由 lint.test.sh 比對兩邊）
bad_table "表上給了範本的 JWT 秘密" "範本本來就有" 'next\tslots\tjwt_secret\tenv\tMR_X\t-'
bad_table "表上給了範本的資料庫連線字串" "範本本來就有" 'next\tgm\tdatabase_url\tenv\tMR_DB\t-'
bad_table "表上給了範本的資料庫密碼" "範本本來就有" 'next\tbaccarat\tdb_password\tmount\tdb\t-'
# 演練憑證（驗收 d-backoffice-real BR14）：drill_key_<遊戲> 只給那款遊戲自己、放進 MR_DRILL_KEY；改名、掛成檔案、給別的服務都擋
bad_table "演練憑證掛成檔案" "放進環境變數" 'next\tbaccarat\tdrill_key_baccarat\tmount\tdrill_key\t-' 'drill_key_baccarat'
bad_table "演練憑證換了變數名" "放進 MR_DRILL_KEY" 'next\tbaccarat\tdrill_key_baccarat\tenv\tMR_KEY\t-' 'drill_key_baccarat'
bad_table "演練憑證改名" "只收 drill_key_" 'next\tslots\tslots_admin\tenv\tMR_DRILL_KEY\t-' 'drill_key_slots'
bad_table "演練憑證的變數拿來放別的秘密" "只收 drill_key_" 'next\tbaccarat\tadmin_token\tenv\tMR_DRILL_KEY_PREVIOUS\t-'
bad_table "遊戲掛了別款的演練憑證" "只給那款遊戲自己" 'next\tbaccarat\tdrill_key_slots\tenv\tMR_DRILL_KEY\t-' 'drill_key_baccarat'
bad_table "營運後台拿了百家樂的演練憑證" "只給遊戲（backoffice 不是遊戲" 'next\tbackoffice\tdrill_key_baccarat\tenv\tMR_DRILL_KEY_BACCARAT\t-'
bad_table "GM 拿了自己名字的演練憑證" "只給遊戲" 'next\tgm\tdrill_key_gm\tenv\tMR_DRILL_KEY\t-'
bad_table "營運後台少了自己的內部連線憑據" "內部連線憑據 svc_backoffice" '' 'svc_backoffice'
bad_table "營運後台少了百家樂的營運金鑰" "要掛它的營運金鑰 ops_key_baccarat" '' 'MR_OPS_KEY_BACCARAT'
bad_table "百家樂開了統計監聽卻沒掛自己的營運金鑰" "掛自己的營運金鑰 ops_key_baccarat" '' "$(printf 'baccarat\tops_key_baccarat')"
# 跨列的規則對正式環境的列一樣成立（驗收 BR17）：每次只拿掉正式環境的一列
bad_table "正式環境的百家樂少了內部連線憑據卻開統計監聽" "baccarat 在 prod 有 MR_STATS_PORT" '' "$(printf 'prod\tbaccarat\tsvc_')"
bad_table "正式環境的搶記憶體沒掛自己的營運金鑰" "memory-rush 在 prod 開了統計監聽" '' "$(printf 'prod\tmemory-rush\tops_key_')"
bad_table "正式環境的營運後台少了老虎機的營運金鑰" "slots 在 prod 開了統計監聽，backoffice 要掛" '' "$(printf 'prod\tbackoffice\tops_key_slots')"
bad_table "正式環境的營運後台少了自己的內部連線憑據" "backoffice 在 prod 掛了營運金鑰" '' "$(printf 'prod\tbackoffice\tsvc_')"
bad_table "正式環境的遊戲拿了別款的演練憑證" "正式環境不收" 'prod\tslots\tdrill_key_baccarat\tenv\tMR_DRILL_KEY\t-'
# bad_vars <名稱> <訊息要含> <多加的一列（欄位以 \t 分隔）> [先拿掉含這段字的列]：依環境的變數表（vars.tsv）寫錯也不產生
bad_vars() {
  { if [[ -n "${4-}" ]]; then grep -vF -- "$4" "$here/vars.tsv"; else cat "$here/vars.tsv"; fi; printf '%b\n' "$3"; } >"$tmp/vars-bad.tsv"
  if VARS_TABLE=$tmp/vars-bad.tsv "$here/build.sh" "$project" "$image" "$domain" "$tmp/bad" memory-rush gm >"$tmp/bad.log" 2>&1; then
    echo "失敗：變數表「$1」沒被擋下"; fail=1
    rm -rf "$tmp/bad"
  elif ! grep -q -- "$2" "$tmp/bad.log" || [[ -e "$tmp/bad" ]]; then
    echo "失敗：變數表「$1」的訊息要含「$2」、而且不留下輸出目錄："; sed "s/^/  /" "$tmp/bad.log"; fail=1
  else
    echo "通過：變數表擋下「$1」"
  fi
}
bad_vars "少一欄" "欄" 'next\tgm\tMR_X'
bad_vars "環境不是 next 或 prod" "環境只能是" 'staging\tgm\tMR_X\t1'
bad_vars "不認得的服務" "既不是" 'next\tnope\tMR_X\t1'
bad_vars "變數不是 MR_ 開頭" "變數名" 'next\tgm\tPATH\t/bin'
bad_vars "值是網址" "值只收" 'next\tgm\tMR_X\thttp://x'
bad_vars "值有空白" "值只收" 'next\tgm\tMR_X\ta b'
bad_vars "值帶 \$" "值只收" 'next\tgm\tMR_X\t$HOME'
bad_vars "值用 %i 以外的展開符號" "值只收" 'next\tgm\tMR_X\t%h'
bad_vars "同一個變數寫兩次" "兩個來源" 'next\tgm\tMR_PROJECT\tother'
bad_vars "變數和秘密的路徑變數撞名" "兩個來源" 'next\tgm\tMR_GM_ACCOUNTS\t/tmp/x'
bad_vars "GM 連一款沒開 GM 監聽的遊戲" "要等於 memory-rush 的 GM 監聽" '' $'memory-rush\tMR_GM_PORT'
bad_vars "GM 連搶記憶體的埠和搶記憶體開的不一樣" "GM 要用同一個埠連它" 'next\tgm\tMR_GM_MEMORY_RUSH_PORT\t9300' 'MR_GM_MEMORY_RUSH_PORT'
bad_vars "搶記憶體開了 GM 監聽，GM 卻沒連它" "GM 要用同一個埠連它" '' 'MR_GM_MEMORY_RUSH_PORT'
bad_vars "GM 連老虎機的埠和老虎機開的不一樣" "GM 要用同一個埠連它" 'next\tgm\tMR_GM_SLOTS_PORT\t9300' 'MR_GM_SLOTS_PORT'
bad_vars "老虎機開了 GM 監聽，GM 卻沒連它" "GM 要用同一個埠連它" '' 'MR_GM_SLOTS_PORT'
bad_vars "GM 連百家樂的埠和百家樂開的不一樣" "GM 要用同一個埠連它" 'next\tgm\tMR_GM_BACCARAT_PORT\t9300' 'MR_GM_BACCARAT_PORT'
bad_vars "營運金鑰寫進變數表" "不寫成變數" 'next\tgm\tMR_OPS_KEY\tabc'
bad_vars "別款的營運金鑰寫進變數表" "不寫成變數" 'next\tgm\tMR_OPS_KEY_BACCARAT\tabc'
# 三款都有演練憑證了：先拿掉老虎機那一列，不然先撞到「兩個來源」，驗不到這條規則
grep -vF 'drill_key_slots' "$here/secrets.tsv" >"$tmp/secrets-nodrill.tsv"
SECRETS_TABLE=$tmp/secrets-nodrill.tsv bad_vars "演練憑證寫進變數表" "演練憑證" 'next\tslots\tMR_DRILL_KEY\tabc'
bad_vars "平台服務開統計監聽" "只給遊戲" 'next\tbackoffice\tMR_STATS_PORT\t9100'
# 服務名稱與埠變數的換法（驗收 g-mr-gm-lookup ML4）：和 GM 的 portVar 讀同一份例子（platform/gm/testdata/port_vars.tsv）。
# 每一筆把 GM 連那個服務的埠設成對不上的值，per-env.sh 的成對檢查要用同一組名稱與變數報出來：遊戲那一列先查到時
# 由服務名稱換出變數（「gm 的 <變數>=」），GM 那一列先查到時由變數換回服務名稱（「連 <服務> 的埠（<變數>=」）。
pv=0
while IFS=$'\t' read -r svc var; do
  [[ -z "$svc" || "$svc" == \#* ]] && continue
  pv=$((pv + 1))
  { grep -vF -- "$var" "$here/vars.tsv"; printf 'next\tgm\t%s\t9999\n' "$var"; } >"$tmp/vars-pv.tsv"
  if VARS_TABLE=$tmp/vars-pv.tsv "$here/build.sh" "$project" "$image" "$domain" "$tmp/pv" memory-rush gm >"$tmp/pv.log" 2>&1; then
    echo "失敗：GM 連 $svc 的埠（$var）對不上卻沒被擋下"; fail=1
    rm -rf "$tmp/pv"
  elif grep -qF -- "連 $svc 的埠（$var=9999）" "$tmp/pv.log" ||
    { grep -qF -- "$svc 在 next 開了 GM 監聽" "$tmp/pv.log" && grep -qF -- "gm 的 $var=9999）" "$tmp/pv.log"; }; then
    echo "通過：服務 $svc 的埠變數是 $var，和 GM 的換法相同"
  else
    echo "失敗：服務 $svc 與埠變數 $var 的換法和 GM 不同："; sed "s/^/  /" "$tmp/pv.log"; fail=1
  fi
done <"$here/../../platform/gm/testdata/port_vars.tsv"
((pv >= 3)) || { echo "失敗：埠變數的例子只讀到 $pv 筆（platform/gm/testdata/port_vars.tsv）"; fail=1; }
# 正式環境的列只收統計連線與演練的那幾種，逐字相同才收（ADR-0006 決策 5、驗收 BR17；per-env.sh 的 prod_rows）。原本只擋 svc_ 開頭的秘密與
# _PORT 結尾的變數，改名、掛到同一個檔或給別的變數就繞過去，正式單元真的帶上（g/gm-deploy-next 資安快審）。每一列單獨加進表、產生正式包，都要擋下、不留輸出目錄
prod_rows=(
  # GM 的每一列：憑據、帳號、連遊戲的設定、遊戲那邊的 GM 監聽
  'secrets|prod\tgm\tsvc_gm\tmount\tsvc\t-'
  'secrets|prod\tgm\tgm_accounts\tmount\tgm_accounts\tMR_GM_ACCOUNTS'
  'secrets|prod\tgm\tlink_cert\tmount\tsvc\t-'
  'secrets|prod\tgm\tops_key_baccarat\tenv\tMR_OPS_KEY_BACCARAT\t-'
  'vars|prod\tgm\tMR_PROJECT\t__PROJECT__'
  'vars|prod\tgm\tMR_EDGE_NET\t172.30.0.0/24'
  'vars|prod\tgm\tMR_GM_BACCARAT_PORT\t9200'
  'vars|prod\tbaccarat\tMR_GM_PORT\t9200'
  'vars|prod\tslots\tMR_GM_PORT\t9200'
  # 收的那幾種換一種寫法：改名、換掛法、換目標、多給路徑變數
  'secrets|prod\tbaccarat\tgm_link\tmount\tsvc\t-'
  'secrets|prod\tbaccarat\tsvc_baccarat\tmount\tsvc_b\t-'
  'secrets|prod\tbaccarat\tsvc_baccarat\tmount\tsvc\tMR_SVC_BUNDLE'
  'secrets|prod\tslots\tops_key_slots\tenv\tMR_OPS_KEY_SLOTS\t-'
  'secrets|prod\tslots\tops_key_slots\tmount\tops_key\t-'
  'secrets|prod\tbackoffice\tops_key_slots\tenv\tMR_OPS_KEY\t-'
  'secrets|prod\tbackoffice\tops_key_slots\tenv\tMR_OPS_KEY_BACCARAT\t-'
  # 給錯服務
  'secrets|prod\tbaccarat\tsvc_slots\tmount\tsvc\t-'
  'secrets|prod\tbaccarat\tops_key_slots\tenv\tMR_OPS_KEY\t-'
  'secrets|prod\tbackoffice\tdrill_key_baccarat\tenv\tMR_DRILL_KEY\t-'
  'vars|prod\tbackoffice\tMR_STATS_PORT\t9100'
  'vars|prod\tbackoffice\tMR_PROJECT\t__PROJECT__'
  # 值不同：換埠、換網段、寫死位子、寫成預備的專案；環境與別的變數
  'vars|prod\tbaccarat\tMR_STATS_PORT\t9200'
  'vars|prod\tbaccarat\tMR_EDGE_NET\t0.0.0.0/0'
  'vars|prod\tbaccarat\tMR_SLOT\ta'
  'vars|prod\tbaccarat\tMR_PROJECT\tarcade-next'
  'vars|prod\tbaccarat\tMR_STAGE\tnext'
  'vars|prod\tslots\tMR_STAGE\tprod'
  'vars|prod\tmemory-rush\tMR_TEST_SEED\t1'
)
for c in "${prod_rows[@]}"; do
  kind=${c%%|*} row=${c#*|}
  if [[ "$kind" == secrets ]]; then
    { cat "$here/secrets.tsv"; printf '%b\n' "$row"; } >"$tmp/prod-secrets.tsv"
    tables=(SECRETS_TABLE="$tmp/prod-secrets.tsv")
  else
    { cat "$here/vars.tsv"; printf '%b\n' "$row"; } >"$tmp/prod-vars.tsv"
    tables=(VARS_TABLE="$tmp/prod-vars.tsv")
  fi
  show=$(printf '%b' "$row" | tr '\t' ' ')
  rm -rf "$tmp/bad-prod"
  if env "${tables[@]}" "$here/build.sh" arcade "$image" arcade.example.com "$tmp/bad-prod" baccarat memory-rush slots gm backoffice >"$tmp/bad.log" 2>&1; then
    echo "失敗：正式環境的列「$show」沒被擋下"; fail=1
  elif ! grep -q -- "正式環境不收這一列" "$tmp/bad.log" || [[ -e "$tmp/bad-prod" ]]; then
    echo "失敗：正式環境的列「$show」的訊息要含「正式環境不收」、而且不留下輸出目錄："; sed "s/^/  /" "$tmp/bad.log"; fail=1
  else
    echo "通過：正式環境的列「$show」擋下"
  fi
done
# 不認得的專案：不知道是哪個環境，依環境的檢查（部署版本的格式、MR_STAGE、依環境的設定）無從核對，要擋下而不是略過（B 顆快審）
if "$here/build.sh" arcade-dev "$image" "$domain" "$tmp/bad" memory-rush >"$tmp/bad.log" 2>&1 || ! grep -q '不知道專案 arcade-dev 是哪個環境' "$tmp/bad.log" || [[ -e "$tmp/bad" ]]; then
  echo "失敗：不認得的專案（不知道是哪個環境）要擋下、訊息要講不知道是哪個環境、不留下輸出目錄："; sed 's/^/  /' "$tmp/bad.log"; fail=1
else
  echo "通過：不認得的專案（不知道是哪個環境）擋下，不略過依環境的檢查"
fi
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
# 部署版本要是 sha- 加 7 位十六進位，兩個環境都一樣：營運後台的允許版本照這個格式，不合就不啟動（裁決 D-2026-12-11-D-01、D-2026-12-18-D-01）。
# 打包時就擋，不等部署上去才發現後台起不來（B 顆快審）
bad_tag() { # bad_tag <名稱> <專案> <標籤>
  if "$here/build.sh" "$2" "${image%:*}:$3" "$domain" "$tmp/bad-tag" memory-rush backoffice >"$tmp/bad.log" 2>&1; then
    echo "失敗：$1，部署包照樣產生（營運後台會拒絕啟動）"; fail=1; rm -rf "$tmp/bad-tag"
  elif ! grep -qF "sha- 加 7 位十六進位：$3" "$tmp/bad.log" || [[ -e "$tmp/bad-tag" ]]; then
    echo "失敗：$1被擋下了，但訊息沒講要 sha- 的格式，或留下了輸出目錄："; sed "s/^/  /" "$tmp/bad.log"; fail=1
  else
    echo "通過：$1就不收"
  fi
}
for p in "$project" arcade; do
  bad_tag "$p 的映像標籤是 40 位的提交編號" "$p" 0123456789abcdef0123456789abcdef01234567
  bad_tag "$p 的映像標籤是版本號" "$p" v1.2.3
  bad_tag "$p 的映像標籤少一位" "$p" sha-012345
done
# 標籤含範本的佔位符（__名字__）也是被這條擋下：標籤會原樣填進單元
bad_tag "標籤含範本的佔位符" arcade sha-1__PROJECT__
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
bad_games "服務名稱不合法" "服務名稱" memory-rush "../x"
bad_games "同一款給兩次" "兩次" memory-rush slots slots
bad_games "不認得的服務" "既不是" memory-rush nope

# 掛成檔案的秘密只給服務的使用者讀（#206）：podman 預設 0444，容器裡任何程序都讀得到。上面每一包產生得出來的部署包，
# 每一行掛成檔案的秘密都要帶 uid、gid（映像的 USER，Dockerfile）與 mode=0400
app_user=$(sed -nE 's/^USER ([0-9]+):([0-9]+)$/\1:\2/p' "$here/../../Dockerfile")
if [[ "$app_user" != 65532:65532 ]]; then
  echo "失敗：Dockerfile 的 USER 是「$app_user」，和 per-env.sh 給掛成檔案的秘密的 uid、gid（65532）不同"; fail=1
fi
mounts=$(find "$tmp" -path "$tmp/bad*" -prune -o -name '*.container' -print0 | xargs -0 grep -h '^Secret=.*type=mount' | sort -u)
if [[ -z "$mounts" ]]; then
  echo "失敗：產生的部署包裡沒有掛成檔案的秘密，無從檢查"; fail=1
elif loose=$(grep -vE '^Secret=[a-z0-9-]+_[a-z0-9_]+,type=mount,uid=65532,gid=65532,mode=0400,target=[a-z0-9_]+$' <<<"$mounts"); then
  echo "失敗：掛成檔案的秘密要帶 uid=65532,gid=65532,mode=0400："; sed 's/^/  /' <<<"$loose"; fail=1
else
  echo "通過：產生的部署包裡 $(wc -l <<<"$mounts" | tr -d ' ') 種掛成檔案的秘密都只給服務的使用者讀（0400）"
fi


((fail)) && { echo "check.test.sh：有失敗"; exit 1; }
echo "check.test.sh：全部通過"
