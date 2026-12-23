#!/usr/bin/env bash
# 在共用主機上執行這個專案的部署文件 TenantDeploy-<專案>（平台的 SSM 文件）並等到結束，把主機端的輸出存到檔案（部署後檢查要讀）。
# 用法：tenant-deploy.sh <專案> <主機 ID> <輸出檔>
# 前提：已取得部署角色的短效身分（aws CLI）。部署角色只能執行自己專案的那份文件與讀結果（docs/handoff/02「專案部署角色」）。
# 每個專案一份文件、專案名稱寫死在文件裡，所以不帶 --parameters（aws-infra 照 #41 資安 S1：部署角色不能拿別的專案名稱去部署）。
# 文件在部署後印出主機 /proc/meminfo 的 MemAvailable 那一行，以及資料碟 /srv 剩餘空間的 SrvAvailableMB 那一行（平台還沒推上時沒有）；部署失敗時文件回報失敗（deploy/README.md「部署文件」）。
# 等待上限 DEPLOY_WAIT_SECONDS（預設 1020 秒）：要比文件的主機端逾時長（aws-infra infra/ci-deploy.tf 的 timeoutSeconds = 900），
# 主機端逾時後狀態才變成 TimedOut；一樣長的話，接近逾時的部署會被誤報成「仍未結束」。多出的兩分鐘給狀態更新與輪詢間隔。
# 狀態不是 Success 時也印主機端的錯誤輸出：平台的 tenant-deploy 把失敗原因寫到 stderr。
# 主機端的輸出與 aws CLI 的錯誤都先經 redact.sh 遮蔽才印、才寫檔（#114 P-15）：公開 repo 的執行紀錄是公開的，
# 失敗單元的日誌可能帶連線字串或密碼。遮蔽失敗就不印原文。
set -uo pipefail

die() { echo "tenant-deploy.sh：$*" >&2; exit 1; }
(($# == 3)) || die "用法：tenant-deploy.sh <專案> <主機 ID> <輸出檔>"
project=$1 host=$2 out=$3
[[ "$project" =~ ^[a-z][a-z0-9-]*$ ]] || die "專案名稱只能是小寫英數與連字號：$project"
[[ -n "$host" ]] || die "沒有主機 ID（repo secret DEPLOY_HOST_ID）"
wait_max=${DEPLOY_WAIT_SECONDS:-1020}
interval=${DEPLOY_POLL_SECONDS:-10}
here=$(cd "$(dirname "$0")" && pwd) || die "找不到腳本所在目錄"
err=$(mktemp) || die "建不了暫存檔"
raw=$(mktemp) || { rm -f "$err"; die "建不了暫存檔"; }
trap 'rm -f "$err" "$raw"' EXIT
redact() { "$here/redact.sh"; }
doc=TenantDeploy-$project

cmd=$(aws ssm send-command --document-name "$doc" --instance-ids "$host" \
  --comment "realtime-arcade $project" \
  --query Command.CommandId --output text 2>"$err") || { redact <"$err" >&2; die "送出 $doc 失敗"; }
[[ "$cmd" =~ ^[0-9a-f-]{36}$ ]] || die "送出 $doc 沒拿到指令 ID：$(redact <<<"$cmd")"
echo "已送出 $doc（指令 $cmd），最多等 $wait_max 秒"

# 剛送出時主機端還沒登記這筆執行，查詢會回 InvocationDoesNotExist：當成還在等。其他錯誤（例如權限）立刻停。
status=
waited=0
while :; do
  if status=$(aws ssm get-command-invocation --command-id "$cmd" --instance-id "$host" \
    --query Status --output text 2>"$err"); then
    case $status in
      Pending | InProgress | Delayed) ;;
      *) break ;;
    esac
  elif grep -q InvocationDoesNotExist "$err"; then
    status=尚未登記
  else
    redact <"$err" >&2
    die "查不到 $doc 的狀態"
  fi
  ((waited >= wait_max)) && break
  sleep "$interval"
  waited=$((waited + (interval > 0 ? interval : 1))) # 間隔 0（測試用）也一定會走到上限
done

# 寫進輸出檔的也是遮蔽後的內容：部署後檢查只讀 MemAvailable 與 SrvAvailableMB 兩行，遮蔽不會動到它們；遮蔽失敗時檔案是空的，部署後檢查判未通過。
if aws ssm get-command-invocation --command-id "$cmd" --instance-id "$host" \
  --query StandardOutputContent --output text >"$raw" 2>"$err"; then
  echo "── 主機端輸出 ──"
  redact <"$raw" >"$out" || : >"$out"
  cat "$out"
else
  redact <"$err" >&2
  : >"$out"
  echo "讀不到主機端的輸出" >&2
fi

if [[ "$status" != Success ]]; then
  echo "── 主機端錯誤輸出 ──"
  if aws ssm get-command-invocation --command-id "$cmd" --instance-id "$host" \
    --query StandardErrorContent --output text >"$raw" 2>"$err"; then
    redact <"$raw"
  else
    redact <"$err" >&2
    echo "讀不到主機端的錯誤輸出" >&2
  fi
fi

case $status in
  Success) echo "$doc 成功（等了約 $waited 秒）" ;;
  Pending | InProgress | Delayed | 尚未登記) die "等了 $waited 秒仍未結束（狀態 $status），指令 $cmd 可能還在主機上跑" ;;
  *) die "$doc 結束狀態：$status" ;;
esac
