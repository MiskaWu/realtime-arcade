#!/usr/bin/env bash
# 臨時機器上的腳本共用（server.sh、ladder.sh、guard.sh 以 source 載入）。機器由 aws-infra 的 cloud-init 準備：
# /etc/gameday.env 有 REGION、DEPLOY_BUCKET、GAMEDAY_PREFIX、RESULTS_PREFIX、GAMEDAY_GROUP；aws CLI 是 snap 裝的。
# 機器上沒有 jq、沒有 Go：這裡的腳本只用 bash、coreutils、curl、podman、systemd 與 aws CLI。
# GAMEDAY_ENV、GAMEDAY_STATE、GAMEDAY_SNAP_BIN 可換掉 /etc/gameday.env、/var/lib/gameday 與 /snap/bin（scripts/gameday-cloud.test.sh 用）。

# shellcheck source=/dev/null
. "${GAMEDAY_ENV:-/etc/gameday.env}" || { echo "讀不到 ${GAMEDAY_ENV:-/etc/gameday.env}：這台不是演練機器？"; exit 1; }
export PATH=${GAMEDAY_SNAP_BIN:-/snap/bin}:$PATH HOME=${HOME:-/root} # aws CLI 是 snap 裝的；SSM 執行時沒有 HOME，aws CLI 要它
state=${GAMEDAY_STATE:-/var/lib/gameday}
bundle=$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd) # 演練包的根目錄（cloud/ 的上一層）

valid_run() { [[ $1 =~ ^[0-9A-Za-z][0-9A-Za-z._-]*$ ]] || { echo "run id 只能用英數與 ._-：$1"; exit 2; }; }

# IMDSv2 查這台機器的中繼資料（機型等）。查不到回 1。
imds() {
  local t
  t=$(curl -sf --max-time 2 -X PUT http://169.254.169.254/latest/api/token -H 'X-aws-ec2-metadata-token-ttl-seconds: 60') || return 1
  curl -sf --max-time 2 -H "X-aws-ec2-metadata-token: $t" "http://169.254.169.254/latest/meta-data/$1"
}

# 這台機器的機型與區域，給結果檔（README 指標表只收有機型的結果）。
machine_env() {
  local it
  it=$(imds instance-type) || it=
  printf 'INSTANCE_TYPE=%q\nREGION=%q\n' "$it" "${REGION:-}"
}

# 把一個目錄上傳到 results/<run>/<子目錄>/（機器角色只能寫 results/）。
upload() { # <本機目錄> <run> <子目錄>
  aws s3 cp --only-show-errors --recursive "$1" "s3://$DEPLOY_BUCKET/${RESULTS_PREFIX}$2/$3/" || { echo "上傳 $3 結果失敗"; return 1; }
}
