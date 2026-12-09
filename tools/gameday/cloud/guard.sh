#!/usr/bin/env bash
# 臨時機器開跑前確認自關保險（交接 05：臨時機器最晚 4 小時內自動終止，寫死在 workflow 與機器的保險裡）。
# 機器那一半由 aws-infra 的 cloud-init 裝：gameday-expire.timer 在開機 OnBootSec=<gameday_max_hours>h 後，
# 每 10 分鐘把所屬群組設回 0。這裡確認計時器在跑、OnBootSec 是 1～<上限> 小時，而且開機到現在還沒超過它。
# 不合格回 1：drill.sh 就不跑演練、直接交給收尾。
# 用法：guard.sh <上限小時>；GAMEDAY_TIMER_UNIT 可換掉單元檔路徑、GAMEDAY_UPTIME 可換掉 /proc/uptime（測試用）。
set -uo pipefail
max=${1:?上限小時}
[[ $max =~ ^[1-9][0-9]*$ ]] || { echo "上限要是正整數小時：$max"; exit 2; }
unit=${GAMEDAY_TIMER_UNIT:-/etc/systemd/system/gameday-expire.timer}
[[ -f $unit ]] || { echo "沒有自關計時器（$unit）"; exit 1; }
systemctl is-active --quiet gameday-expire.timer || { echo "自關計時器沒在跑"; exit 1; }
h=$(sed -n 's/^OnBootSec=\([0-9][0-9]*\)h$/\1/p' "$unit")
if [[ -z $h ]] || ((h < 1 || h > max)); then
  echo "自關時間不是 1～$max 小時：$(grep -m1 '^OnBootSec=' "$unit" || echo 沒寫 OnBootSec)"
  exit 1
fi
read -r up _ <"${GAMEDAY_UPTIME:-/proc/uptime}" || { echo "讀不到開機時間"; exit 1; }
up=${up%.*}
((up < h * 3600)) || { echo "開機已 $((up / 60)) 分鐘，超過自關時間 $h 小時：這台應該正在被收掉"; exit 1; }
echo "開機 $h 小時後自關（上限 $max 小時），還剩 $(((h * 3600 - up) / 60)) 分鐘"
