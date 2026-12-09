#!/usr/bin/env bash
# 雲端演練的收尾（驗收 H4）：兩個演練群組設回 0，等到群組裡一台機器都不剩。gameday.yml 的 cleanup job 不論成敗都跑。
# 前提：已取得演練角色的短效身分（aws CLI）。群組名稱從環境變數 SERVER_GROUP、LOAD_GROUP 讀（gameday.yml 寫死）。
# 等待上限 TEARDOWN_WAIT_SECONDS（預設 900 秒）；到了還有機器就失敗，摘要列出還在的機器狀態，擁有者要手動處理。
# 印 Markdown 表（接到 workflow 摘要）。
set -uo pipefail
die() { echo "teardown.sh：$*" >&2; exit 1; }
groups=("${SERVER_GROUP:?}" "${LOAD_GROUP:?}")
wait_max=${TEARDOWN_WAIT_SECONDS:-900}
interval=${TEARDOWN_POLL_SECONDS:-15}
fail=0
for g in "${groups[@]}"; do
  [[ $g =~ ^[a-z][a-z0-9-]*$ ]] || die "群組名稱不合格：$g"
  # 設 0 失敗也繼續處理另一個群組：一個沒關不該讓另一個也沒關
  aws autoscaling set-desired-capacity --auto-scaling-group-name "$g" --desired-capacity 0 >/dev/null ||
    { echo "::error::$g 設回 0 失敗"; fail=1; }
done
waited=0
left=
while :; do
  left=$(aws autoscaling describe-auto-scaling-groups --auto-scaling-group-names "${groups[@]}" \
    --query 'AutoScalingGroups[].Instances[].[AutoScalingGroupName,LifecycleState]' --output text) ||
    die "查不到群組狀態"
  [[ -z $left ]] && break
  ((waited >= wait_max)) && break
  sleep "$interval"
  waited=$((waited + (interval > 0 ? interval : 1)))
done
echo "| 收尾 | 結果 | 說明 |"
echo "|---|---|---|"
if [[ -z $left ]]; then
  echo "| 臨時機器 | 通過 | 兩個群組都是 0 台（等了 $waited 秒） |"
else
  n=$(wc -l <<<"$left" | tr -d ' ')
  echo "| 臨時機器 | 未通過 | 等了 $waited 秒還有 $n 台：$(tr '\t\n' ' ;' <<<"$left") |"
  fail=1
fi
exit "$fail"
