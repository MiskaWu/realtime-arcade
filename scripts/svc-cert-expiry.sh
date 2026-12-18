#!/usr/bin/env bash
# 內部連線憑據的到期提醒（ADR-0006 決策 10，驗收 d-cert-expiry）。排程 .github/workflows/svc-cert-expiry.yml 每天跑一次。
#
# 用法：svc-cert-expiry.sh          讀每個環境的到期日，剩 14 天以內或讀不到就開 issue（同一個標題開著就不開）
#       svc-cert-expiry.sh --plan   只列出要查的環境、網域、專案與換發名單，不連網、不碰 GitHub
#
# 到期日從正在用的憑據讀，不靠人另外記：營運後台載入自己的憑據時，把它的到期日（葉憑證與 CA 較早的那個，UTC 的日期）
# 放在健康回應的標頭（platform/backoffice 的 HeaderLinkNotAfter）。同一次 scripts/svc-certs.sh 產的整組到期日相同，
# 所以營運後台這份就代表那一組。
# 查哪些環境、換發名單列誰，都照依環境的秘密表 deploy/bundle/secrets.tsv：有 backoffice 的 svc_backoffice 的環境才查，
# 名單是那個環境每一個 svc_ 的服務（svc-certs.sh 每次都換新的 CA，名單要列齊）。網域與專案從部署 workflow 讀
# （image.yml 的 NEXT_*、release.yml 的 PROD_*），讀不到就失敗，不猜。
# 讀不到到期日（連不上、不是 200、沒有標頭或不只一個、不是日期）也開一張，寫明原因，不安靜跳過。
# 列 issue、開 issue 失敗時結束碼 1（排程紅）。開了 issue 不算失敗：issue 本身就是提醒。
#
# 環境變數：CHECK_ROOT（repo 根目錄，測試用）、SVC_CERT_TODAY（今天的 UTC 日期 YYYY-MM-DD，測試用；預設 date -u）。
# 需要 curl、jq；開 issue 用 gh（workflow 給 GH_TOKEN、GH_REPO）。
set -uo pipefail
root=${CHECK_ROOT:-$(cd "$(dirname "$0")/.." && pwd)}
die() { echo "svc-cert-expiry：$*" >&2; exit 1; }
header=svclink-not-after # 營運後台送的標頭，比對時轉小寫（TestExpiryScriptReadsTheHeaderWeSend 綁住兩邊）
threshold=14             # 剩幾天以內開 issue
title_prefix='內部連線憑證到期提醒：'

declare -A label=([next]=預備站 [prod]=正式站)
declare -A workflow=([next]=.github/workflows/image.yml [prod]=.github/workflows/release.yml)
declare -A var=([next]=NEXT [prod]=PROD)
declare -A redeploy=(
  [next]='重新部署預備站：到 GitHub Actions 重跑最近一次 main 的 `image` workflow（`deploy-next` 那一段），或推一顆 commit 到 main。'
  [prod]='重新部署正式站：30 天內發布過，就重跑那次 `release` workflow 的 `deploy-prod`（秘密變了，平台會換位子）；超過 30 天 GitHub 不給重跑，要發一版。'
)

plan=0
case ${1-} in
  '') ;;
  --plan) plan=1 ;;
  *) die "用法：svc-cert-expiry.sh [--plan]" ;;
esac

# date_ok <字串>：是真的日期（YYYY-MM-DD，2 月 30 日這種不算）
date_ok() {
  [[ $1 =~ ^[0-9]{4}-[0-9]{2}-[0-9]{2}$ ]] &&
    [[ $(jq -nr --arg d "$1" 'try (($d + "T00:00:00Z") | fromdateiso8601 | todate[0:10]) catch ""') == "$1" ]]
}
# days_between <從> <到>：兩個日期相差幾天（到 − 從）
days_between() {
  jq -nr --arg a "$1" --arg b "$2" '((($b + "T00:00:00Z") | fromdateiso8601) - (($a + "T00:00:00Z") | fromdateiso8601)) / 86400 | floor'
}
# wf_value <檔> <鍵>：workflow 頂層 env 的值（兩格縮排的「鍵: 值」，值後可有註解）
wf_value() { sed -n "s/^  $2: *\\([^ #]*\\).*/\\1/p" "$root/$1"; }

table=$root/deploy/bundle/secrets.tsv
[[ -f $table ]] || die "找不到 deploy/bundle/secrets.tsv"
rows=$(grep -v '^#' "$table" | grep -v '^[[:space:]]*$') || die "deploy/bundle/secrets.tsv 沒有任何一列"
mapfile -t envs < <(awk -F'\t' '$2 == "backoffice" && $3 == "svc_backoffice" { print $1 }' <<<"$rows" | sort -u)
((${#envs[@]})) || die "deploy/bundle/secrets.tsv 沒有任何環境掛 backoffice 的 svc_backoffice：沒有可以讀的到期日"
for e in "${envs[@]}"; do [[ -n ${label[$e]-} ]] || die "deploy/bundle/secrets.tsv 有不認得的環境「$e」（只認 next、prod）"; done
ordered=() && for e in next prod; do [[ " ${envs[*]} " == *" $e "* ]] && ordered+=("$e"); done

declare -A domain project names
for e in "${ordered[@]}"; do
  f=${workflow[$e]} v=${var[$e]}
  [[ -f $root/$f ]] || die "找不到 $f"
  domain[$e]=$(wf_value "$f" "${v}_DOMAIN")
  project[$e]=$(wf_value "$f" "${v}_PROJECT")
  [[ ${domain[$e]} =~ ^[a-z0-9]([a-z0-9.-]*[a-z0-9])?$ ]] || die "讀不到 ${label[$e]}的網域（$f 的 env.${v}_DOMAIN）"
  [[ ${project[$e]} =~ ^[a-z0-9]([a-z0-9-]*[a-z0-9])?$ ]] || die "讀不到 ${label[$e]}的專案（$f 的 env.${v}_PROJECT）"
  names[$e]=$(awk -F'\t' -v e="$e" '$1 == e && $3 ~ /^svc_/ { print $2 }' <<<"$rows" | paste -sd' ' -)
done

if ((plan)); then
  for e in "${ordered[@]}"; do printf '%s\t%s\t%s\t%s\n' "$e" "${domain[$e]}" "${project[$e]}" "${names[$e]}"; done
  exit 0
fi

today=${SVC_CERT_TODAY-$(date -u +%F)}
date_ok "$today" || die "今天的日期「$today」不是 YYYY-MM-DD"
command -v curl >/dev/null || die "找不到 curl"

tmp=$(mktemp -d) || die "建不了暫存目錄"
trap 'rm -rf "$tmp"' EXIT

open_titles='' listed=0
# already_open <標題>：同一個標題的 issue 開著。第一次用到才列（不用開 issue 時不碰 GitHub）；列不出來就失敗，不盲開。
already_open() {
  if ((!listed)); then
    open_titles=$(gh issue list --state open --limit 1000 --json title) || die "列不出開著的 issue"
    jq -e 'type == "array"' <<<"$open_titles" >/dev/null || die "gh issue list 的輸出不是清單"
    listed=1
  fi
  jq -e --arg t "$1" 'any(.[]; .title == $t)' <<<"$open_titles" >/dev/null
}
# open_issue <環境> <標題> <狀態句>
open_issue() {
  local e=$1 title=$2 state=$3 body=$tmp/body.md url
  if already_open "$title"; then
    echo "- $state。同一張 issue 已開著，不再開。"
    return
  fi
  {
    printf '%s\n\n' "$state"
    printf '到期日讀自營運後台的健康回應：`https://%s/backoffice/healthz` 的 `Svclink-Not-After` 標頭，是它正在用的內部連線憑據的到期日（UTC；葉憑證與 CA 較早的那個）。同一次產生的整組到期日相同。\n\n' "${domain[$e]}"
    printf '換發（整組一起換，順序不能換）：\n\n'
    printf '1. 在自己的電腦上跑。每次都換一把新的 CA，名單要列齊這個環境每一個掛內部連線憑據的服務（`deploy/bundle/secrets.tsv` 上的 `svc_`），少列一個就和別人連不上：\n\n'
    printf '   ```bash\n   scripts/svc-certs.sh %s %s\n   ```\n\n' "${project[$e]}" "${names[$e]}"
    printf '2. %s\n' "${redeploy[$e]}"
    printf '3. 隔天這個排程讀到新的日期，就可以關掉這張。\n\n'
    printf '說明在 `deploy/README.md`「內部連線憑據的到期提醒」。這張由排程 `svc-cert-expiry` 開；同一個標題開著時不會再開，關掉後條件還成立，隔天會再開一張。\n'
  } >"$body"
  url=$(gh issue create --title "$title" --body-file "$body") || die "開不了 issue「$title」"
  echo "- $state。已開 issue：$url"
}

for e in "${ordered[@]}"; do
  url="https://${domain[$e]}/backoffice/healthz"
  hdr=$tmp/headers reason='' value=''
  : >"$hdr"
  code=$(curl -sS --max-time 15 --retry 3 --retry-delay 10 --retry-all-errors -o /dev/null -D "$hdr" -w '%{http_code}' "$url" 2>"$tmp/curl.err")
  rc=$?
  if ((rc != 0)); then
    reason="連不上 $url（curl 結束碼 $rc：$(head -c 300 "$tmp/curl.err" | tr '\n' ' ')）"
  elif [[ $code != 200 ]]; then
    reason="$url 回應狀態 $code，不是 200"
  else
    mapfile -t vals < <(tr -d '\r' <"$hdr" | awk -v h="$header" '{ i = index($0, ":"); if (i > 1 && tolower(substr($0, 1, i - 1)) == h) { v = substr($0, i + 1); gsub(/^[ \t]+|[ \t]+$/, "", v); print v } }')
    if ((${#vals[@]} == 0)); then
      reason="$url 的回應沒有 Svclink-Not-After 標頭（營運後台沒載入憑據：示範模式、一款都沒打開，或版本比這個功能舊）"
    elif ((${#vals[@]} > 1)); then
      reason="$url 的 Svclink-Not-After 標頭有 ${#vals[@]} 個，只能有一個"
    elif ! date_ok "${vals[0]}"; then
      reason="$url 的 Svclink-Not-After 的值「${vals[0]}」不是日期（要 YYYY-MM-DD）"
    else
      value=${vals[0]}
    fi
  fi

  if [[ -n $reason ]]; then
    open_issue "$e" "$title_prefix${label[$e]}讀不到到期日" "讀不到${label[$e]}的內部連線憑據到期日：$reason。先確認營運後台在跑、載入了憑據；確認不了到期日時，照下面換發一次最保險"
    continue
  fi
  left=$(days_between "$today" "$value") || die "算不出 $today 到 $value 的天數"
  if ((left > threshold)); then
    echo "- ${label[$e]}：$value 到期，剩 $left 天，不用開 issue。"
    continue
  fi
  if ((left > 0)); then
    state="${label[$e]}的內部連線憑據 $value（UTC）到期，剩 $left 天"
  elif ((left == 0)); then
    state="${label[$e]}的內部連線憑據今天到期（$value，UTC）"
  else
    state="${label[$e]}的內部連線憑據已過期 $((-left)) 天（$value，UTC），內部連線已經連不上"
  fi
  open_issue "$e" "$title_prefix${label[$e]} $value 到期" "$state"
done
