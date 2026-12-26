#!/usr/bin/env bash
# svc-cert-expiry.sh 的回歸測試（驗收 d-cert-expiry CE3–CE7）：內部連線憑據的到期提醒。
# 由 make test-scripts（scripts/run-script-tests.sh）在誘餌 repo 裡執行。網路與 GitHub 都換成假的 curl、gh（放在 PATH 最前面），
# 假的 repo 根目錄（秘密表與兩個部署 workflow 只留腳本讀的幾行）在暫存目錄現做；最後幾條讀真的 repo 檔，不寫。
# 用法：svc-cert-expiry.test.sh
source "$(dirname "$0")/lib/script-test.sh" || exit 1
# shellcheck source=scripts/lib/yq-json.sh
source "$here/lib/yq-json.sh" || exit 1
script=$here/svc-cert-expiry.sh
real=$(cd "$here/.." && pwd) || exit 1

fx=$work/root
mkdir -p "$fx/deploy/bundle" "$fx/.github/workflows" || exit 1
printf '  NEXT_PROJECT: arcade-next\n  NEXT_DOMAIN: next.example.test # 預備\n' >"$fx/.github/workflows/image.yml"
printf '  PROD_PROJECT: arcade\n  PROD_DOMAIN: prod.example.test\n' >"$fx/.github/workflows/release.yml"
next_rows=$'# 註解\nnext\tgm\tsvc_gm\tmount\tsvc\t-\nnext\tbaccarat\tsvc_baccarat\tmount\tsvc\t-\nnext\tbaccarat\tops_key_baccarat\tenv\tMR_OPS_KEY\t-\nnext\tbackoffice\tsvc_backoffice\tmount\tsvc\t-\n'
prod_rows=$'prod\tslots\tsvc_slots\tmount\tsvc\t-\nprod\tbackoffice\tsvc_backoffice\tmount\tsvc\t-\n'
printf '%s' "$next_rows" >"$fx/deploy/bundle/secrets.tsv"

bin=$work/bin FAKE=$work/fake
mkdir -p "$bin" || exit 1
cat >"$bin/curl" <<'EOF'
#!/usr/bin/env bash
# 假的 curl：只認 -D <檔> 與網址。回應從 $FAKE/curl/<主機> 讀：第一行是狀態碼（照 -w '%{http_code}' 印出），其餘是標頭；
# 沒有那個檔就當連不上（結束碼 7）。每次呼叫的網址記進 $FAKE/curl.log。
hdr='' url=''
while (($#)); do
  case $1 in
    -D) hdr=$2; shift 2 ;;
    https://*) url=$1; shift ;;
    *) shift ;;
  esac
done
echo "$url" >>"$FAKE/curl.log"
host=${url#https://} && host=${host%%/*}
f=$FAKE/curl/$host
[[ -f $f ]] || { echo "curl: (7) Failed to connect to $host" >&2; exit 7; }
[[ -n $hdr ]] || exit 2
tail -n +2 "$f" >"$hdr"
head -n 1 "$f" | tr -d '\n'
EOF
cat >"$bin/gh" <<'EOF'
#!/usr/bin/env bash
# 假的 gh：issue list 印 $FAKE/open.json；issue create 把標題記進 $FAKE/created.txt、內文存成 $FAKE/body-<序號>.md。
# $FAKE/list-fail、$FAKE/create-fail 存在時對應的指令失敗。
[[ $1 == issue ]] || exit 9
case $2 in
  list)
    [[ -e $FAKE/list-fail ]] && { echo "gh：列 issue 失敗" >&2; exit 1; }
    cat "$FAKE/open.json" ;;
  create)
    [[ -e $FAKE/create-fail ]] && { echo "gh：開 issue 失敗" >&2; exit 1; }
    title='' body=''
    shift 2
    while (($#)); do case $1 in --title) title=$2; shift 2 ;; --body-file) body=$2; shift 2 ;; *) shift ;; esac; done
    [[ -n $title && -f $body ]] || exit 9
    echo "$title" >>"$FAKE/created.txt"
    k=$(wc -l <"$FAKE/created.txt" | tr -d ' ')
    cp "$body" "$FAKE/body-$k.md"
    echo "https://github.com/o/r/issues/$k" ;;
  *) exit 9 ;;
esac
EOF
chmod +x "$bin/curl" "$bin/gh" || exit 1

reset() { rm -rf "$FAKE" && mkdir -p "$FAKE/curl" && echo '[]' >"$FAKE/open.json" && : >"$FAKE/created.txt"; }
respond() { local h=$1; shift; printf '%s\n' "$@" >"$FAKE/curl/$h"; } # respond <主機> <狀態碼> [標頭行…]
run() { out=$(PATH="$bin:$PATH" FAKE=$FAKE CHECK_ROOT=$fx SVC_CERT_TODAY=$1 "$script" "${@:2}" 2>&1); rc=$?; }
created() { cat "$FAKE/created.txt"; }
body() { cat "$FAKE/body-$1.md" 2>/dev/null; }
ok() {
  local name=$1
  shift
  n=$((n + 1))
  if "$@"; then echo "通過  $name"; else
    echo "失敗  $name（結束碼 $rc）"
    sed 's/^/      /' <<<"$out" | tail -n 15
    fail=1
  fi
}
has() { [[ $1 == *"$2"* ]]; }
T=$'\t'
soon='內部連線憑證到期提醒：預備站'
unread="$soon讀不到到期日"

# 門檻（CE4）：今天 2027-01-01（UTC）
reset && respond next.example.test 200 'Svclink-Not-After: 2027-01-16' && run 2027-01-01
ok "門檻：剩 15 天不開" eval '((rc == 0)) && [[ ! -s $FAKE/created.txt ]] && has "$out" "剩 15 天"'
reset && respond next.example.test 200 'Svclink-Not-After: 2027-01-15' && run 2027-01-01
ok "門檻：剩 14 天開一張，標題寫環境與到期日" eval '((rc == 0)) && [[ $(created) == "$soon 2027-01-15 到期" ]]'
ok "門檻：內文寫剩幾天、讀哪個網址與換發的那一行（名單是秘密表上每一個 svc_ 的服務）" eval \
  'b=$(body 1) && has "$b" "剩 14 天" && has "$b" "https://next.example.test/backoffice/healthz" && has "$b" "scripts/svc-certs.sh arcade-next gm baccarat backoffice" && has "$b" "image"'
reset && respond next.example.test 200 'Svclink-Not-After: 2027-01-01' && run 2027-01-01
ok "門檻：今天到期（剩 0 天）開一張" eval '((rc == 0)) && [[ $(created) == "$soon 2027-01-01 到期" ]] && has "$(body 1)" "今天到期"'
reset && respond next.example.test 200 'Svclink-Not-After: 2026-12-30' && run 2027-01-01
ok "門檻：已過期也開，內文寫過期幾天" eval '((rc == 0)) && [[ $(created) == "$soon 2026-12-30 到期" ]] && has "$(body 1)" "已過期 2 天"'
reset && respond next.example.test 200 $'SVCLINK-NOT-AFTER:  2027-01-10\r' 'Content-Type: text/plain' && run 2027-01-01
ok "門檻：標頭名稱不分大小寫、值前的空白與行尾的 CR 不算" eval '((rc == 0)) && [[ $(created) == "$soon 2027-01-10 到期" ]]'
reset && respond next.example.test 200 'Svclink-Not-After: 2027-03-31' && run 2027-03-17
ok "門檻：跨月照日曆算（3/17 到 3/31 是 14 天）" eval '((rc == 0)) && [[ $(created) == "$soon 2027-03-31 到期" ]]'

# 讀不到（CE5）：每一種都開「讀不到到期日」那張，內文寫原因
reset && run 2027-01-01
ok "讀不到：連不上" eval '((rc == 0)) && [[ $(created) == "$unread" ]] && has "$(body 1)" "連不上"'
reset && respond next.example.test 502 'Content-Type: text/plain' && run 2027-01-01
ok "讀不到：不是 200" eval '((rc == 0)) && [[ $(created) == "$unread" ]] && has "$(body 1)" "502"'
reset && respond next.example.test 200 'Content-Type: text/plain' && run 2027-01-01
ok "讀不到：沒有標頭（示範模式或舊版本）" eval '((rc == 0)) && [[ $(created) == "$unread" ]] && has "$(body 1)" "沒有 Svclink-Not-After"'
reset && respond next.example.test 200 'Svclink-Not-After: 2027-01-16' 'svclink-not-after: 2027-01-17' && run 2027-01-01
ok "讀不到：標頭不只一個" eval '((rc == 0)) && [[ $(created) == "$unread" ]] && has "$(body 1)" "2 個"'
for bad in 2027-02-30 2027-1-5 soon 2027-01-16T00:00:00Z ''; do
  reset && respond next.example.test 200 "Svclink-Not-After: $bad" && run 2027-01-01
  ok "讀不到：日期「$bad」" eval '((rc == 0)) && [[ $(created) == "$unread" ]] && has "$(body 1)" "不是日期"'
done

# 不重開（CE6）
reset && respond next.example.test 200 'Svclink-Not-After: 2027-01-15' && jq -n --arg t "$soon 2027-01-15 到期" '[{title: "別的"}, {title: $t}]' >"$FAKE/open.json" && run 2027-01-01
ok "不重開：同一個標題開著就不開" eval '((rc == 0)) && [[ ! -s $FAKE/created.txt ]] && has "$out" "已開著"'
reset && respond next.example.test 200 'Svclink-Not-After: 2027-01-15' && jq -n '[{title: "內部連線憑證到期提醒：正式站 2027-01-15 到期"}, {title: "內部連線憑證到期提醒：預備站 2026-10-17 到期"}]' >"$FAKE/open.json" && run 2027-01-01
ok "不重開：別的環境、別的到期日開著，這張照開" eval '((rc == 0)) && [[ $(created) == "$soon 2027-01-15 到期" ]]'
reset && jq -n --arg t "$unread" '[{title: $t}]' >"$FAKE/open.json" && run 2027-01-01
ok "不重開：讀不到那張開著就不開" eval '((rc == 0)) && [[ ! -s $FAKE/created.txt ]]'

# 開不成（CE6）：要紅，不當成沒事
reset && respond next.example.test 200 'Svclink-Not-After: 2027-01-15' && touch "$FAKE/create-fail" && run 2027-01-01
ok "開不成：開 issue 失敗時結束碼不是 0" eval '((rc != 0))'
reset && respond next.example.test 200 'Svclink-Not-After: 2027-01-15' && touch "$FAKE/list-fail" && run 2027-01-01
ok "開不成：列 issue 失敗時結束碼不是 0，也不盲開" eval '((rc != 0)) && [[ ! -s $FAKE/created.txt ]]'
reset && respond next.example.test 200 'Svclink-Not-After: 2027-02-15' && touch "$FAKE/list-fail" && run 2027-01-01
ok "開不成：不用開時不列 issue" eval '((rc == 0))'

# 環境與名單（CE3）
reset && respond next.example.test 200 'Svclink-Not-After: 2027-02-15' && run 2027-01-01
ok "環境與名單：秘密表只有預備站的 svc_backoffice 時只查預備站" eval '[[ $(cat "$FAKE/curl.log") == https://next.example.test/backoffice/healthz ]]'
printf '%s%s' "$next_rows" "$prod_rows" >"$fx/deploy/bundle/secrets.tsv"
reset && respond next.example.test 200 'Svclink-Not-After: 2027-02-15' && respond prod.example.test 200 'Svclink-Not-After: 2027-01-15' && run 2027-01-01
ok "環境與名單：正式站那一列合併之後也查正式站，用正式站的專案與名單" eval \
  '((rc == 0)) && [[ $(wc -l <"$FAKE/curl.log" | tr -d " ") == 2 && $(created) == "內部連線憑證到期提醒：正式站 2027-01-15 到期" ]] && b=$(body 1) && has "$b" "scripts/svc-certs.sh arcade slots backoffice" && has "$b" "deploy-prod" && has "$b" "https://prod.example.test/backoffice/healthz"'
both_unread="$unread"$'\n'"內部連線憑證到期提醒：正式站讀不到到期日"
reset && run 2027-01-01
ok "環境與名單：兩站都讀不到就各開一張" eval '((rc == 0)) && [[ $(created) == "$both_unread" ]]'
plan_want="next${T}next.example.test${T}arcade-next${T}gm baccarat backoffice"$'\n'"prod${T}prod.example.test${T}arcade${T}slots backoffice"
reset && run 2027-01-01 --plan
ok "環境與名單：--plan 列出環境、網域、專案與名單，不連網" eval '((rc == 0)) && [[ $out == "$plan_want" && ! -e $FAKE/curl.log ]]'
printf '%s%s' "$next_rows" $'dev\tbackoffice\tsvc_backoffice\tmount\tsvc\t-\n' >"$fx/deploy/bundle/secrets.tsv"
reset && run 2027-01-01
ok "環境與名單：秘密表有不認得的環境就失敗" eval '((rc != 0)) && has "$out" "dev"'
printf '%s' "$next_rows" >"$fx/deploy/bundle/secrets.tsv"
printf '  NEXT_PROJECT: arcade-next\n' >"$fx/.github/workflows/image.yml"
reset && run 2027-01-01
ok "環境與名單：workflow 讀不到網域就失敗，不猜" eval '((rc != 0)) && has "$out" "NEXT_DOMAIN" && [[ ! -s $FAKE/created.txt ]]'
printf '  NEXT_PROJECT: arcade-next\n  NEXT_DOMAIN: next.example.test\n' >"$fx/.github/workflows/image.yml"
for today in 2027-1-1 '' 2027-13-01; do
  reset && respond next.example.test 200 'Svclink-Not-After: 2027-01-15' && run "$today"
  ok "環境與名單：今天的日期「$today」不對就失敗" eval '((rc != 0)) && [[ ! -s $FAKE/created.txt ]]'
done
out=$(CHECK_ROOT=$real "$script" --plan 2>&1) rc=$?
for e in next prod; do
  ok "環境與名單：真的 repo 讀得到 $e 的網域、專案與名單（含 backoffice）" eval \
    '((rc == 0)) && grep -qE "^$e${T}[a-z0-9.-]+\.[a-z]+${T}[a-z0-9-]+${T}([a-z0-9-]+ )*backoffice( |$)" <<<"$out"'
done

# workflow（CE7）：讀真的檔
wf=$real/.github/workflows/svc-cert-expiry.yml
out=''
if [[ -f $wf ]] && yq_json "$wf"; then
  rc=0
  ok "workflow：觸發只有每天一次的排程與手動" eval \
    '[[ $(jq -c "(.on | keys | sort), (.on.schedule | length)" <<<"$json" | paste -sd" " -) == "[\"schedule\",\"workflow_dispatch\"] 1" ]]'
  ok "workflow：頂層 permissions 是空的" eval '[[ $(jq -c ".permissions" <<<"$json") == "{}" ]]'
  ok "workflow：每個 job 只有 contents: read 與 issues: write" eval \
    '[[ $(jq -c "[.jobs[] | .permissions] | unique" <<<"$json") == "[{\"contents\":\"read\",\"issues\":\"write\"}]" ]]'
  ok "workflow：action 都釘完整 SHA，checkout 不留憑證" eval \
    '[[ $(jq -r "[.. | objects | select(has(\"uses\")) | .uses | test(\"@[0-9a-f]{40}$\")] | all" <<<"$json") == true && $(jq -r "[.. | objects | select(.uses? // \"\" | startswith(\"actions/checkout@\")) | .with[\"persist-credentials\"]] | . == [false]" <<<"$json") == true ]]'
  ok "workflow：不引用任何秘密（運算式裡沒有 secrets）" eval '! grep -qiE "\\$\\{\\{[^}]*secrets" "$wf"'
  ok "workflow：跑的是這支腳本" eval '[[ $(jq -r "[.. | objects | .run? // empty | strings | select(contains(\"scripts/svc-cert-expiry.sh\"))] | length" <<<"$json") == 1 ]]'
else
  rc=1 && out=${json_err:-找不到 $wf}
  ok "workflow：$wf 存在而且解析得了" false
fi

finish svc-cert-expiry
