#!/usr/bin/env bash
# 範本檢查 deploy/bundle/lint.sh 的回歸測試（驗收 b-bundle-whole-tree BW2、BW6、BW7）：repo 裡的選法表與範本要通過；
# 每一條規則各改一處範本或依環境的表，都要被擋下、而且說得出是哪一條。只在暫存目錄裡動檔案。
# 用法：deploy/bundle/lint.test.sh（從任何目錄都可以）。
set -uo pipefail
here=$(cd "$(dirname "$0")" && pwd)
tmp=$(mktemp -d)
trap 'rm -rf "$tmp"' EXIT
fail=0

# 選法表、依環境的表與範本整份複製一份：每個案例從這份重新開始改
src=$tmp/src
mkdir -p "$src"
cp -Rp "$here/templates" "$here/game" "$here/services" "$src/" || { echo "失敗：複製不了範本"; exit 1; }
cp -p "$here/files.tsv" "$here/secrets.tsv" "$here/vars.tsv" "$src/" || { echo "失敗：複製不了選法表"; exit 1; }
t=$tmp/t
lint() { FILES_TABLE=$t/files.tsv SECRETS_TABLE=$t/secrets.tsv VARS_TABLE=$t/vars.tsv "$here/lint.sh" >"$tmp/lint.log" 2>&1; }

rm -rf "$t" && cp -Rp "$src" "$t"
if lint; then echo "通過：repo 的選法表與範本合範本檢查"; else echo "失敗：repo 的選法表與範本沒通過範本檢查："; sed 's/^/  /' "$tmp/lint.log"; fail=1; fi

# 範本本來就有的秘密寫在兩處（per-env.sh 的 tmpl_names 不讓表再給一次、lint.sh 的 tmpl_secrets 綁定哪個單元拿哪個），比對兩邊是同一組。
# 大括號要跳脫：GNU 的 sed、grep 把沒跳脫的 {P} 當成次數區間，BSD 卻照字面放過（L-1302）
tn_env=$(sed -n 's/^tmpl_names="\(.*\)"$/\1/p' "$here/per-env.sh" | tr ' ' '\n' | sort -u | tr '\n' ' ')
tn_lint=$(sed -n '/^declare -A tmpl_secrets=(/,/^)/p' "$here/lint.sh" | grep -oE '\$\{P\}_[a-z0-9_]+,' | sed -E 's/^\$\{P\}_//; s/,$//' | sort -u | tr '\n' ' ')
if [[ -z "$tn_env" || -z "$tn_lint" ]]; then
  echo "失敗：範本秘密的名稱有一邊抽不出來（per-env.sh：「$tn_env」、lint.sh：「$tn_lint」），先修抽取的寫法"; fail=1
elif [[ "$tn_env" == "$tn_lint" ]]; then
  echo "通過：範本秘密的名稱兩處一致（$tn_env）"
else
  echo "失敗：per-env.sh 的 tmpl_names（$tn_env）和 lint.sh 的 tmpl_secrets（$tn_lint）不是同一組"; fail=1
fi

# 範本（相對於選法表的目錄）
M='templates/quadlet/__PROJECT__-memory-rush@.container'
MIG='templates/quadlet/__PROJECT__-migrate.container'
DB='templates/quadlet/__PROJECT__-db.container'
NET='templates/quadlet/__PROJECT__.network'
DBV='templates/quadlet/__PROJECT__-db.volume'
G='game/quadlet/__PROJECT__-x-__GAME__@.container'
GM='services/gm/quadlet/__PROJECT__-x-gm@.container'
BO='services/backoffice/quadlet/__PROJECT__-x-backoffice@.container'
BOV='services/backoffice/quadlet/__PROJECT__-x-backoffice.volume'
GMV='services/gm/quadlet/__PROJECT__-x-gm.volume'
GMD='services/gm-demo/quadlet/__PROJECT__-x-gm-demo@.container'
export M MIG DB NET DBV G GM BO BOV GMV GMD
# add_to <段> <檔> <行>：把這一行加在那一段的開頭（段名那一行的下一行）
add_to() { S=$1 L=$3 perl -0pi -e 's/^\[\Q$ENV{S}\E\]\n/[$ENV{S}]\n$ENV{L}\n/m or die "沒有 [$ENV{S}]\n"' "$2"; }
# sub <檔> <perl 的取代>：逐行改
sub() { perl -pi -e "$2" "$1"; }
# row <表> <一列，欄位以 \t 分隔>：在表的最後加一列
row() { printf '%b\n' "$2" >>"$1"; }
export -f add_to sub row

# 案例：名稱｜要對範本做的改動（在選法表的目錄裡執行）｜擋下時輸出要包含的字
cases=(
  # 逐行白名單：每一行只收一種寫法
  'CRLF 換行|sub "$G" "s/\n/\r\n/"|控制字元'
  '鍵名前面有控制字元|sub "$G" "s/^MemoryMax=/\x0bMemoryMax=/"|控制字元'
  '設定行裡夾 NUL|sub "$G" "s/^ReadOnly=true\$/ReadOnly=true\0junk/"|控制字元'
  '值裡夾 tab|add_to Container "$G" "Environment=MR_X=a	b"|控制字元'
  '行尾反斜線續行|sub "$G" "s/^(Environment=GOMEMLIMIT=96MiB)\$/\$1 \\\\\n  MR_X=1/"|反斜線'
  '等號兩旁有空白|add_to Container "$G" "Environment = MR_ADMIN_ADDR=0.0.0.0:6060"|不是範本收的寫法'
  '值開頭有空白|add_to Container "$G" "Environment= MR_X=1"|前後不加空白'
  '值帶引號|add_to Container "$G" "Environment=\"MR_ADMIN_ADDR=0.0.0.0:6060\""|引號'
  '段名中間有空白|sub "$G" "s/^\[Service\]\$/[ Service ]/"|不是範本收的寫法'
  '分號開頭的註解|add_to Container "$G" "; Environment=MR_X=1"|不是範本收的寫法'
  '不認得的段|printf "[X-Evil]\nFoo=bar\n" >>"$G"|[X-Evil] 這一段'
  '同一段寫兩次|printf "[Container]\nEnvironment=MR_X=1\n" >>"$G"|[Container] 重複了'
  '段外的設定|perl -0pi -e "s/\A/Foo=bar\n/" "$GM"|段外的設定'
  '最後一行沒有換行|perl -0pi -e "s/\n\z//" "$G"|最後一行要以換行結尾'
  # 鍵白名單
  '加了 PodmanArgs|add_to Container "$G" "PodmanArgs=--network=host"|PodmanArgs= 不在'
  '加了 GlobalArgs|add_to Container "$G" "GlobalArgs=--root=/x"|GlobalArgs= 不在'
  '加了 ContainersConfModule|add_to Container "$G" "ContainersConfModule=/etc/x.conf"|ContainersConfModule= 不在'
  '加了 EnvironmentFile|add_to Container "$G" "EnvironmentFile=/etc/passwd"|EnvironmentFile= 不在'
  '加了 AddHost|add_to Container "$GM" "AddHost=x:192.0.2.9"|AddHost= 不在'
  '加了 Pod|add_to Container "$G" "Pod=other.pod"|Pod= 不在'
  '加了 ExecStartPre|add_to Service "$G" "ExecStartPre=/usr/bin/true"|ExecStartPre= 不在'
  '對外發布埠|add_to Container "$DB" "PublishPort=5432:5432"|PublishPort'
  '鍵放錯段|add_to Container "$G" "MemoryMax=1G"|MemoryMax= 不在 .container 的 [Container]'
  # 值的格式
  '映像用 latest|sub "$DB" "s#^Image=.*#Image=docker.io/library/postgres:latest#"|Image=docker.io/library/postgres:latest：不是範本收的值'
  '映像沒有標籤|sub "$DB" "s#^Image=.*#Image=docker.io/library/postgres#"|不是範本收的值'
  '映像不在 docker.io/library|sub "$DB" "s#^Image=.*#Image=registry.example.com/pg:18#"|不是範本收的值'
  '用主機的網路|add_to Container "$G" "Network=host"|Network=host：不是範本收的值'
  '共用別的容器的網路|add_to Container "$G" "Network=container:other"|不是範本收的值'
  '共用別的網路命名空間|add_to Container "$G" "Network=ns:/proc/1/ns/net"|不是範本收的值'
  '加入專案以外的網路|add_to Container "$G" "Network=other-db.network"|不是範本收的值'
  'edge 上的別名用大寫|sub "$G" "s#^Network=edge.network:alias=.*#Network=edge.network:alias=__PROJECT__-X-%i#"|不是範本收的值'
  '網路的選項不是 alias|sub "$G" "s#^(Network=edge.network:alias=.*)#\$1,ip=192.0.2.9#"|不是範本收的值'
  '秘密帶範本沒用到的選項|sub "$G" "s/,type=env,target=MR_JWT_SECRET/,type=mount,target=jwt,mode=0444/"|不是範本收的值'
  '一行兩個秘密|sub "$G" "s/^(Secret=.*jwt_secret.*)\$/\$1 __PROJECT___gm_token,type=env,target=MR_GM_TOKEN/"|不是範本收的值'
  '秘密名稱用大寫|add_to Container "$G" "Secret=__PROJECT___GM_token,type=env,target=MR_X"|不是範本收的值'
  '掛主機路徑|add_to Container "$G" "Volume=/var/lib/containers/storage/secrets:/s:ro"|不是範本收的值'
  '掛卷帶選項|sub "$DB" "s#^(Volume=.*)#\$1:U#"|不是範本收的值'
  'Requires 一行兩個單元|sub "$MIG" "s#^Requires=.*#Requires=__PROJECT__-db.service __PROJECT__-db.service#"|不是範本收的值'
  'Requires 拉主機上的單元|sub "$MIG" "s#^Requires=.*#Requires=sshd.service#"|不是範本收的值'
  '說明帶 % 展開|sub "$MIG" "s/^Description=.*/Description=x %h/"|不是範本收的值'
  '環境變數的值帶 % 展開|add_to Container "$G" "Environment=MR_X=%h"|不是範本收的值'
  '環境變數的值帶 \$|add_to Container "$G" "Environment=MR_X=\$HOME"|不是範本收的值'
  '環境變數的鍵是小寫|add_to Container "$GM" "Environment=mr_db_host=x"|不是範本收的值'
  '唯讀根目錄關掉|sub "$G" "s/^ReadOnly=true/ReadOnly=false/"|ReadOnly=false：不是範本收的值'
  '只丟部分權限|sub "$G" "s/^DropCapability=ALL/DropCapability=NET_RAW/"|DropCapability=NET_RAW'
  '重啟策略換成範本沒用的|sub "$G" "s/^Restart=on-failure/Restart=always/"|Restart=always'
  '開機時掛到別的 target|sub "$G" "s/^WantedBy=default.target/WantedBy=multi-user.target/"|WantedBy=multi-user.target'
  '健康檢查寫成 JSON 陣列|sub "$G" "s#^HealthCmd=.*#HealthCmd=[CMD,/app/bin/healthcheck]#"|不是範本收的值'
  # 只能寫一次
  '只能一個的鍵寫兩次|add_to Container "$G" "Image=__IMAGE__"|Image= 只能寫一次'
  '同一個環境變數設兩次|add_to Container "$G" "Environment=MR_ADMIN_ADDR=127.0.0.1:9090"|MR_ADMIN_ADDR 寫了兩次'
  '網路檔的鍵寫兩次|printf "NetworkName=__PROJECT__\n" >>"$NET"|NetworkName= 只能寫一次'
  '__PER_ENV__ 寫兩行|add_to Container "$G" "__PER_ENV__"|__PER_ENV__ 只寫一行'
  '__PER_ENV__ 放在 [Service]|add_to Service "$G" "__PER_ENV__"|只放在單元範本的 [Container]'
  '__PER_ENV__ 放在網路檔|printf "__PER_ENV__\n" >>"$NET"|只放在單元範本的 [Container]'
  # 上限與加固
  '少了記憶體上限|sub "$DB" "s/^MemoryMax=.*\n//"|要有 MemoryMax'
  '少了 CPU 上限|sub "$M" "s/^CPUQuota=.*\n//"|要有 CPUQuota'
  '拿掉 DropCapability|sub "$G" "s/^DropCapability=.*\n//"|要有 DropCapability=ALL'
  '拿掉 NoNewPrivileges|sub "$MIG" "s/^NoNewPrivileges=.*\n//"|要有 NoNewPrivileges=true'
  '拿掉 ReadOnly|sub "$GM" "s/^ReadOnly=.*\n//"|要有 ReadOnly=true'
  # 名稱照檔名
  '容器名稱用資料庫的名稱|sub "$G" "s#^ContainerName=.*#ContainerName=__PROJECT__-db#"|ContainerName 要是 __PROJECT__-baccarat-%i'
  '容器名稱用另一款的名稱|sub "$G" "s#^ContainerName=.*#ContainerName=__PROJECT__-memory-rush-%i#"|ContainerName 要是 __PROJECT__-slots-%i'
  'edge 上的別名用另一款的名稱|sub "$G" "s#^Network=edge.network:alias=.*#Network=edge.network:alias=__PROJECT__-memory-rush-%i#"|照單元檔名是 __PROJECT__-baccarat-%i'
  '範本單元寫 NetworkAlias|add_to Container "$G" "NetworkAlias=__PROJECT__-baccarat"|只有非範本單元能寫'
  '資料庫的別名換名稱|sub "$DB" "s#^NetworkAlias=.*#NetworkAlias=__PROJECT__-other#"|NetworkAlias=__PROJECT__-other'
  # 網路與指到的單元、卷
  '資料庫掛上對外網路|add_to Container "$DB" "Network=edge.network"|要用範本單元'
  '遊戲加入專案自己的網路|add_to Container "$G" "Network=__PROJECT__.network"|專案自己的網路（資料庫在上面）只給搶記憶體'
  '同一條網路加入兩次|add_to Container "$GM" "Network=edge.network"|同一條網路只加入一次'
  '指到別的服務的單元|add_to Unit "$M" "Requires=__PROJECT__-x-gm.service"|只收 memory-rush 在 next 放的單元'
  '遊戲掛營運後台的卷|add_to Container "$G" "Volume=__PROJECT__-x-backoffice.volume:/data"|平台服務 backoffice 的卷只給它自己'
  '遊戲掛 GM 的卷|add_to Container "$G" "Volume=__PROJECT__-x-gm.volume:/data"|平台服務 gm 的卷只給它自己'
  '遊戲掛資料庫的卷|add_to Container "$G" "Volume=__PROJECT__-db.volume:/data"|只掛 baccarat 在 next 放的卷'
  # 秘密：恰好是角色本來就有的（L-1301）
  '遊戲拿資料庫連線字串|add_to Container "$G" "Secret=__PROJECT___database_url,type=env,target=MR_DATABASE_URL"|秘密要恰好是 game 本來就有的'
  '資料庫多拿一個秘密|add_to Container "$DB" "Secret=__PROJECT___x,type=env,target=MR_X"|秘密要恰好是 db 本來就有的'
  '遷移拿了 JWT 秘密|add_to Container "$MIG" "Secret=__PROJECT___jwt_secret,type=env,target=MR_JWT_SECRET"|秘密要恰好是 migrate 本來就有的'
  '範本的秘密換了目標|sub "$G" "s/target=MR_JWT_SECRET/target=MR_X/"|秘密要恰好是 game 本來就有的'
  '遊戲少了 JWT 秘密|sub "$G" "s/^Secret=.*jwt_secret.*\n//"|秘密要恰好是 game 本來就有的'
  'GM 範本拿了秘密|add_to Container "$GM" "Secret=__PROJECT___gm_accounts,type=mount,target=gm_accounts"|秘密要恰好是 none 本來就有的'
  '範本直接寫內部連線憑據|add_to Container "$G" "Secret=__PROJECT___svc_baccarat,type=mount,target=svc"|秘密要恰好是 game 本來就有的'
  '範本直接寫營運金鑰|add_to Container "$BO" "Secret=__PROJECT___ops_key_baccarat,type=env,target=MR_OPS_KEY_BACCARAT"|秘密要恰好是 none 本來就有的'
  '秘密的目標重複|add_to Container "$M" "Secret=__PROJECT___jwt_secret,type=env,target=MR_DATABASE_URL"|target 重複'
  '平台服務的權杖|add_to Container "$G" "Secret=__PROJECT___gm_token,type=env,target=MR_GM_TOKEN"|不給平台服務 gm 的權杖'
  # 環境變數
  '管理埠綁到容器外|sub "$G" "s/^Environment=MR_ADMIN_ADDR=.*/Environment=MR_ADMIN_ADDR=0.0.0.0:9090/"|只綁 127.0.0.1'
  '開了別的內部端點|add_to Container "$G" "Environment=MR_OPS_ADDR=0.0.0.0:9091"|不開內部端點'
  '範本寫內部監聽的埠|add_to Container "$G" "Environment=MR_STATS_PORT=9100"|_PORT 結尾'
  # 搶記憶體的 GM 監聽（唯讀的局紀錄查詢，驗收 g-mr-gm-lookup ML16）：開不開、連哪個埠只看 vars.tsv，範本寫哪一邊都擋
  '搶記憶體的範本開 GM 監聽|add_to Container "$M" "Environment=MR_GM_PORT=9200"|_PORT 結尾'
  '資料庫的範本開 GM 監聽|add_to Container "$DB" "Environment=MR_GM_PORT=9200"|_PORT 結尾'
  'GM 的範本連搶記憶體|add_to Container "$GM" "Environment=MR_GM_MEMORY_RUSH_PORT=9200"|_PORT 結尾'
  '範本寫 edge 網段|add_to Container "$G" "Environment=MR_EDGE_NET=172.30.0.0/24"|MR_EDGE_NET：內部連線的設定只來自 vars.tsv'
  '範本寫位子|add_to Container "$M" "Environment=MR_SLOT=%i"|MR_SLOT：內部連線的設定只來自 vars.tsv'
  '範本寫專案名|add_to Container "$G" "Environment=MR_PROJECT=__PROJECT__"|MR_PROJECT：內部連線的設定只來自 vars.tsv'
  '營運金鑰寫成明文變數|add_to Container "$M" "Environment=MR_OPS_KEY=abc"|不寫成 Environment='
  '演練憑證寫成明文變數|add_to Container "$G" "Environment=MR_DRILL_KEY=abc"|不寫成 Environment='
  '開了測試模式|add_to Container "$M" "Environment=MR_TEST_MODE=1"|不開測試模式'
  '帶了固定伺服器種子|add_to Container "$G" "Environment=MR_TEST_SERVER_SEED=5e5e"|不開測試模式'
  '平台服務的變數|add_to Container "$G" "Environment=MR_GM_BACCARAT_URL=http://x:9091"|MR_GM_…'
  '遷移沒限制資料庫的驗證方式|sub "$MIG" "s/^Environment=PGREQUIREAUTH=.*\n//"|PGREQUIREAUTH'
  '資料庫驗證放寬到明文密碼|sub "$M" "s/^Environment=PGREQUIREAUTH=.*/Environment=PGREQUIREAUTH=password,scram-sha-256/"|PGREQUIREAUTH'
  # internal 監聽（決策 3）
  '範本有 internal 的變數|add_to Container "$G" "Environment=MR_INTERNAL_CA=/run/secrets/x"|ADR-0006 決策 3'
  '範本有 internal 的秘密|add_to Container "$G" "Secret=__PROJECT___internal_ca,type=mount,target=internal_ca"|internal 的秘密'
  # 部署版本與環境
  '遊戲少了部署版本|sub "$G" "s/^Environment=MR_BUILD_VERSION=.*\n//"|MR_BUILD_VERSION=__BUILD__'
  '遊戲的部署版本寫死|sub "$G" "s/^Environment=MR_BUILD_VERSION=.*/Environment=MR_BUILD_VERSION=dev/"|MR_BUILD_VERSION=__BUILD__'
  'GM 帶了部署版本|add_to Container "$GM" "Environment=MR_BUILD_VERSION=__BUILD__"|MR_BUILD_VERSION 只給'
  '資料庫帶了部署版本|add_to Container "$DB" "Environment=MR_BUILD_VERSION=__BUILD__"|MR_BUILD_VERSION 只給'
  '遊戲範本寫了環境|add_to Container "$G" "Environment=MR_STAGE=next"|範本的 MR_STAGE 只給'
  '搶記憶體的範本寫了環境（預備會開 GM 監聽，正式也會）|add_to Container "$M" "Environment=MR_STAGE=next"|範本的 MR_STAGE 只給'
  '資料庫的範本寫了環境|add_to Container "$DB" "Environment=MR_STAGE=next"|範本的 MR_STAGE 只給'
  'GM 少了環境|sub "$GM" "s/^Environment=MR_STAGE=.*\n//"|MR_STAGE=__STAGE__'
  'GM 的環境寫死成 next（正式站會收下正式帳號與接遊戲的設定）|sub "$GM" "s/^Environment=MR_STAGE=.*/Environment=MR_STAGE=next/"|MR_STAGE=__STAGE__'
  '營運後台的環境寫死|sub "$BO" "s/^Environment=MR_STAGE=.*/Environment=MR_STAGE=prod/"|MR_STAGE=__STAGE__'
  # 對外服務
  '對外服務沒有健康檢查|sub "$G" "s/^HealthCmd=.*\n//"|要有 HealthCmd'
  '本專案映像用 shell 形式的健康檢查|sub "$G" "s#^HealthCmd=.*#HealthCmd=/app/bin/healthcheck#"|CMD /app/'
  '對外服務沒有 Notify=healthy|sub "$M" "s/^Notify=.*\n//"|Notify=healthy'
  '信任的代理寫成名稱|sub "$G" "s/^Environment=MR_TRUSTED_PROXIES=.*/Environment=MR_TRUSTED_PROXIES=edge-caddy/"|MR_TRUSTED_PROXIES'
  '沒設信任的代理|sub "$BO" "s/^Environment=MR_TRUSTED_PROXIES=.*\n//"|MR_TRUSTED_PROXIES'
  '停止等待不比關機總期限長|sub "$M" "s/^StopTimeout=.*/StopTimeout=60/"|StopTimeout（60）要大於伺服器的關機總期限 120 秒'
  'systemd 的停止期限比容器的短|sub "$G" "s/^TimeoutStopSec=.*/TimeoutStopSec=40/"|TimeoutStopSec（40）要大於 StopTimeout（45）'
  '對外服務換了映像|sub "$GM" "s#^Image=.*#Image=docker.io/library/nginx:1.27#"|對外服務用專案的映像'
  '對外服務換了進入點|sub "$G" "s#^Entrypoint=.*#Entrypoint=/app/memory-rush/server#"|Entrypoint 要是 /app/baccarat/server'
  # 平台服務
  'GM 加入專案的網路|add_to Container "$GM" "Network=__PROJECT__.network"|平台服務的單元只加入 edge.network'
  'GM 掛資料庫的卷|add_to Container "$GM" "Volume=__PROJECT__-db.volume:/data"|只掛自己的卷'
  'GM 拉資料庫|add_to Unit "$GM" "Requires=__PROJECT__-db.service"|不收 Requires='
  'GM 排在資料庫後面|add_to Unit "$GM" "After=__PROJECT__-db.service"|不收 After='
  'GM 加了 Exec|add_to Container "$GM" "Exec=--flag"|不收 Exec='
  'GM 拿了資料庫的主機名|add_to Container "$GM" "Environment=MR_DB_HOST=__PROJECT__-db"|只收範本的變數'
  'GM 的變數帶網址|sub "$GM" "s#^Environment=MR_ADDR=.*#Environment=MR_ADDR=http://0.0.0.0:8080#"|不帶網址'
  '營運後台把卷掛到別的路徑|sub "$BO" "s#^Volume=.*#Volume=__PROJECT__-x-backoffice.volume:/data#"|只掛自己的卷'
  '營運後台沒掛卷|sub "$BO" "s/^Volume=.*\n//"|只掛自己的卷'
  '營運後台的狀態資料夾不在卷上|sub "$BO" "s#^Environment=MR_STATE_DIR=.*#Environment=MR_STATE_DIR=/tmp#"|MR_STATE_DIR=/var/lib/backoffice'
  # GM 的稽核紀錄卷（驗收 b-gm-audit-volume AV1）：照營運後台的規則
  'GM 把卷掛到別的路徑|sub "$GM" "s#^Volume=.*#Volume=__PROJECT__-x-gm.volume:/data#"|只掛自己的卷'
  'GM 沒掛卷|sub "$GM" "s/^Volume=.*\n//"|只掛自己的卷'
  'GM 的狀態資料夾不在卷上|sub "$GM" "s#^Environment=MR_STATE_DIR=.*#Environment=MR_STATE_DIR=/tmp#"|MR_STATE_DIR=/var/lib/gm'
  'GM 掛營運後台的卷|sub "$GM" "s#^Volume=.*#Volume=__PROJECT__-x-backoffice.volume:/var/lib/gm#"|平台服務 backoffice 的卷只給它自己'
  '營運後台掛 GM 的卷|add_to Container "$BO" "Volume=__PROJECT__-x-gm.volume:/var/lib/gm"|平台服務 gm 的卷只給它自己'
  # GM 的示範那一份（服務 gm-demo，驗收 b-gm-demo-service DS5、DS6）：手上不放任何鑰匙，兩張依環境的表都不給它列
  'gm-demo 在秘密表有列|row secrets.tsv "next\tgm-demo\tgm_accounts\tmount\tgm_accounts\tMR_GM_ACCOUNTS"|不給 gm-demo 任何一列'
  'gm-demo 在變數表有列|row vars.tsv "next\tgm-demo\tMR_PROJECT\t__PROJECT__"|不給 gm-demo 任何一列'
  'gm-demo 的範本留了 __PER_ENV__|add_to Container "$GMD" "__PER_ENV__"|範本不留 __PER_ENV__'
  'gm-demo 的範本帶秘密|add_to Container "$GMD" "Secret=__PROJECT___gm_accounts,type=mount,target=gm_accounts"|秘密要恰好是'
  'gm-demo 的範本設成只正式|add_to Container "$GMD" "Environment=MR_GM_MODE=official"|MR_GM_…'
  'gm-demo 掛 GM 的卷|add_to Container "$GMD" "Volume=__PROJECT__-x-gm.volume:/var/lib/gm"|平台服務 gm 的卷只給它自己'
  'gm-demo 帶狀態資料夾|add_to Container "$GMD" "Environment=MR_STATE_DIR=/var/lib/gm"|只收範本的變數'
  'gm-demo 換成 GM 的進入點|sub "$GMD" "s#^Entrypoint=.*#Entrypoint=/app/gm/server#"|Entrypoint 要是 /app/gm-demo/server'
  'gm-demo 少了環境|sub "$GMD" "s/^Environment=MR_STAGE=.*\n//"|MR_STAGE=__STAGE__'
  # 網路檔與卷檔
  '內部網路沒設 Internal|sub "$NET" "s/^Internal=.*\n//"|Internal=true'
  'NetworkName 不等於檔名|sub "$NET" "s/^NetworkName=.*/NetworkName=__PROJECT__-other/"|NetworkName 要等於檔名'
  'VolumeName 不等於檔名|sub "$BOV" "s/^VolumeName=.*/VolumeName=__PROJECT__-other/"|VolumeName 要等於檔名'
  'GM 的 VolumeName 不等於檔名|sub "$GMV" "s/^VolumeName=.*/VolumeName=__PROJECT__-other/"|VolumeName 要等於檔名'
  # 執行位元與佔位
  '備份腳本不可執行|chmod -x templates/backup.sh|backup.sh 的範本要可執行'
  '單元範本可執行|chmod +x "$DBV"|只有 backup.sh 的範本可執行'
  '單元範本有不認得的佔位|add_to Container "$G" "Environment=MR_X=__DOMAIN__"|不認得的佔位'
  '站台區塊有不認得的佔位|printf "# __IMAGE__\n" >>game/site.caddy|不認得的佔位'
  '單元檔名不是範本產生的那幾種|sub files.tsv "s#quadlet/__PROJECT__-memory-rush\@\.container#quadlet/__PROJECT__-memory-rush.container#"|單元檔名只收範本產生的那幾種'
  # 範本與依環境的表合起來（BW2）
  '表上有列的服務的範本沒有 __PER_ENV__|sub "$G" "s/^__PER_ENV__\n//"|沒有單獨一行的 __PER_ENV__'
  '同一個服務兩份範本有 __PER_ENV__|add_to Container "$MIG" "__PER_ENV__"|只能有一份範本有 __PER_ENV__'
  '表給的變數和範本的重複|row vars.tsv "next\tslots\tMR_TRUSTED_PROXIES\t172.30.0.2"|MR_TRUSTED_PROXIES 和範本'
  '表給的秘密目標和範本的變數重複|row secrets.tsv "next\tslots\tx_key\tenv\tMR_JWT_SECRET\t-"|MR_JWT_SECRET 和範本'
  '表給測試模式|row vars.tsv "next\tslots\tMR_TEST_MODE\t1"|不開測試模式'
  '表給 _ADDR 變數|row vars.tsv "next\tslots\tMR_OPS_ADDR\t0.0.0.0"|_ADDR 結尾'
  '表給 internal 的變數|row vars.tsv "next\tslots\tMR_INTERNAL_X\t1"|ADR-0006 決策 3'
  '表給 internal 的秘密|row secrets.tsv "next\tslots\tinternal_ca\tmount\tinternal_ca\t-"|ADR-0006 決策 3'
)

# run_case <編號> <名稱> <改動> <要含的字>：在自己的副本裡改、跑範本檢查，結果寫到 $tmp/r<編號>（各案平行跑，最後照順序印）
run_case() {
  local d=$tmp/c$1
  cp -Rp "$src" "$d" || { echo "失敗：「$2」複製不了範本" >"$tmp/r$1"; return; }
  if ! (cd "$d" && eval "$3"); then
    echo "失敗：「$2」的改動本身沒成功"
  elif FILES_TABLE=$d/files.tsv SECRETS_TABLE=$d/secrets.tsv VARS_TABLE=$d/vars.tsv "$here/lint.sh" >"$d.log" 2>&1; then
    echo "失敗：「$2」沒被擋下"
  elif ! grep -qF -- "$4" "$d.log"; then
    echo "失敗：「$2」被擋下了，但訊息沒提到「$4」："; sed 's/^/  /' "$d.log"
  else
    echo "通過：擋下「$2」"
  fi >"$tmp/r$1"
}
jobs_max=$(getconf _NPROCESSORS_ONLN) || jobs_max=4
n=0
for c in "${cases[@]}"; do
  IFS='|' read -r name mutate want <<<"$c"
  n=$((n + 1))
  run_case "$n" "$name" "$mutate" "$want" &
  while (($(jobs -rp | wc -l) >= jobs_max)); do wait -n; done
done
wait
for ((i = 1; i <= n; i++)); do
  if [[ -f "$tmp/r$i" ]]; then cat "$tmp/r$i"; else echo "失敗：第 $i 案沒有結果"; fail=1; fi
  ! grep -q '^失敗' "$tmp/r$i" || fail=1
done

((fail)) && { echo "lint.test.sh：有失敗"; exit 1; }
echo "lint.test.sh：全部通過（${#cases[@]} 個改動案例）"
