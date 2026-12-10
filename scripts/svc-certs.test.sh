#!/usr/bin/env bash
# svc-certs.sh 的回歸測試：產出的憑證形狀（ADR-0006 決策 10、驗收 SL13）、參數檢查、乾跑的權限、
# 寫進 Parameter Store 時私鑰不出現在指令參數（替身 aws 記下參數）、跑完沒有留下 CA 私鑰；
# 名稱不和暫存檔撞名、先全部簽完才寫、寫到一半失敗時說清楚、系統的 openssl 設定不影響產出。
# Go 的載入程式收不收得下產出，由 platform/svclink 的 TestLoadScriptBundles 用同一支腳本實跑。
# 由 make test-scripts（scripts/run-script-tests.sh）在誘餌 repo 裡執行。用法：svc-certs.test.sh
source "$(dirname "$0")/lib/script-test.sh" || exit 1
command -v openssl >/dev/null || {
  echo "失敗：找不到 openssl（這支測試要用；docs/references.md 有登記）"
  exit 1
}
s=$here/svc-certs.sh
out=$work/out tmp=$work/tmp bin=$work/bin
mkdir -p "$out" "$tmp" "$bin" || exit 1

# 參數不合規則：什麼都不產。
expect 1 "沒有名稱" "$s" --out "$out" arcade-next
expect_out 1 "專案名稱有大寫" "專案名稱" "$s" --out "$out" Arcade baccarat
expect_out 1 "名稱帶點" "名稱「a.b」" "$s" --out "$out" arcade-next a.b
expect_out 1 "名稱太長" "名稱" "$s" --out "$out" arcade-next "$(printf 'a%.0s' {1..41})"
expect_out 1 "直接要 internal" "internal 只能用" "$s" --out "$out" arcade-next internal
expect_out 1 "名稱重複" "重複" "$s" --out "$out" arcade-next gm baccarat gm
expect_out 1 "--out 目錄不存在" "不存在" "$s" --out "$work/nope" arcade-next gm
expect 1 "不認得的選項" "$s" --previous-ca x arcade-next gm
expect_out 1 "不是乾跑又沒有 aws" "找不到 aws" env PATH="$bin:/usr/bin:/bin" "$s" arcade-next gm
[[ -z $(ls -A "$out") ]] || {
  echo "失敗  參數不合規則時 --out 目錄要是空的：$(ls -A "$out")"
  fail=1
}

# 乾跑：每個名稱一份，權限 0600，目錄裡只有這幾份。
expect 0 "乾跑" env TMPDIR="$tmp" "$s" --out "$out" --with-internal arcade-next baccarat backoffice gm
expect 0 "沒帶 --with-internal 不產 internal" env TMPDIR="$tmp" "$s" --out "$work" arcade-next slots
[[ ! -e $work/svc_internal.pem && -e $work/svc_slots.pem ]] || {
  echo "失敗  沒帶 --with-internal 時只產指名的那幾份"
  fail=1
}
listing=$(cd "$out" && ls -A | tr '\n' ' ')
[[ $listing == "svc_baccarat.pem svc_backoffice.pem svc_gm.pem svc_internal.pem " ]] || {
  echo "失敗  乾跑的目錄裡只該有四份憑據：$listing"
  fail=1
}
[[ -z $(ls -A "$tmp") ]] || {
  echo "失敗  暫存目錄沒清乾淨（可能留下 CA 私鑰）：$(ls -A "$tmp")"
  fail=1
}

# nth <檔> <第幾個 CERTIFICATE>：印出那一塊。
nth() { awk -v want="$2" '/-----BEGIN CERTIFICATE-----/{n++} n==want{print} /-----END CERTIFICATE-----/{if(n==want) exit}' "$1"; }
check() { # check <名稱> <EKU 的文字>
  local f=$out/svc_$1.pem id=$1.arcade-next.internal leaf ca
  n=$((n + 1))
  leaf=$(nth "$f" 1 | openssl x509 -noout -ext subjectAltName,extendedKeyUsage,basicConstraints -subject 2>&1)
  ca=$(nth "$f" 2 | openssl x509 -noout -ext basicConstraints,keyUsage 2>&1)
  local perm keys certs sans
  perm=$(ls -l "$f" | cut -c1-10)
  keys=$(grep -c -- '-----BEGIN PRIVATE KEY-----' "$f")
  certs=$(grep -c -- '-----BEGIN CERTIFICATE-----' "$f")
  sans=$(grep -o 'DNS:[^,]*\|IP Address:[^,]*\|URI:[^,]*\|email:[^,]*' <<<"$leaf" | tr '\n' ' ')
  eku=$(awk '/Extended Key Usage/{getline; sub(/^ +/, ""); print}' <<<"$leaf")
  if [[ $perm == "-rw-------" && $keys == 1 && $certs == 2 && $sans == "DNS:$id " && $eku == "$2" &&
    $leaf == *"CA:FALSE"* && $ca == *"CA:TRUE"* && $ca == *"pathlen:0"* && $ca == *"Certificate Sign"* ]] &&
    nth "$f" 1 | openssl x509 -noout -checkend $((89 * 86400)) >/dev/null &&
    ! nth "$f" 1 | openssl x509 -noout -checkend $((91 * 86400)) >/dev/null &&
    openssl pkey -in "$f" -noout -text 2>/dev/null | grep -q 'P-256\|prime256v1'; then
    echo "通過  $1 的憑據形狀"
  else
    echo "失敗  $1 的憑據形狀：權限 $perm、私鑰 $keys 把、憑證 $certs 張、SAN「$sans」"
    sed 's/^/      /' <<<"$leaf"$'\n'"$ca"
    fail=1
  fi
}
check baccarat "TLS Web Server Authentication"
check backoffice "TLS Web Client Authentication"
check gm "TLS Web Client Authentication"
check internal "TLS Web Client Authentication"
# 同一次產出的每一份帶同一把 CA；兩次產出的 CA 不同。
n=$((n + 1))
if [[ $(nth "$out/svc_baccarat.pem" 2) == "$(nth "$out/svc_gm.pem" 2)" && $(nth "$out/svc_baccarat.pem" 2) != "$(nth "$work/svc_slots.pem" 2)" ]]; then
  echo "通過  一次一把新的 CA"
else
  echo "失敗  同一次產出要同一把 CA、每次產出要新的 CA"
  fail=1
fi

# 寫進 Parameter Store：替身 aws 記下參數，並在被呼叫的當下讀出 file:// 的內容。
cat >"$bin/aws" <<'EOF'
#!/usr/bin/env bash
printf '%s\n' "$@" >>"$AWS_ARGS"
for a; do
  case $a in file://*) cat "${a#file://}" >>"$AWS_VALUES" ;; esac
done
EOF
chmod +x "$bin/aws"
expect 0 "寫進 Parameter Store" env PATH="$bin:$PATH" TMPDIR="$tmp" AWS_ARGS="$work/aws-args" AWS_VALUES="$work/aws-values" "$s" arcade-next baccarat gm
n=$((n + 1))
args=$(cat "$work/aws-args" 2>/dev/null)
if [[ $(grep -c '^put-parameter$' <<<"$args") == 2 && $args == *"/arcade-next/svc_baccarat"* && $args == *"/arcade-next/svc_gm"* &&
  $(grep -c '^SecureString$' <<<"$args") == 2 && $args != *"PRIVATE KEY"* && $args != *"BEGIN"* &&
  $(grep -c '^file://' <<<"$args") == 2 && $(grep -c -- '-----BEGIN PRIVATE KEY-----' "$work/aws-values") == 2 ]]; then
  echo "通過  私鑰只經檔案交給 aws，不在指令參數"
else
  echo "失敗  寫進 Parameter Store 的參數不對："
  sed 's/^/      /' <<<"$args"
  fail=1
fi
[[ -z $(ls -A "$tmp") ]] || {
  echo "失敗  寫完 Parameter Store 之後暫存目錄沒清乾淨：$(ls -A "$tmp")"
  fail=1
}

# 名稱和暫存檔不會撞名：名稱叫 ca 也照常產出，而且三份帶同一把 CA。
mkdir -p "$work/ca-name" || exit 1
expect 0 "名稱叫 ca" env TMPDIR="$tmp" "$s" --out "$work/ca-name" arcade-next backoffice ca baccarat
n=$((n + 1))
if [[ -s $work/ca-name/svc_ca.pem && $(nth "$work/ca-name/svc_ca.pem" 2) == "$(nth "$work/ca-name/svc_backoffice.pem" 2)" &&
  $(nth "$work/ca-name/svc_ca.pem" 2) == "$(nth "$work/ca-name/svc_baccarat.pem" 2)" ]]; then
  echo "通過  名稱叫 ca 時三份同一把 CA"
else
  echo "失敗  名稱叫 ca 時三份要同一把 CA：$(ls -A "$work/ca-name" | tr '\n' ' ')"
  fail=1
fi

# 先全部簽完才寫：簽到第二張失敗時，一份都不寫出去，而且印出 openssl 的錯誤。
real_openssl=$(command -v openssl)
mkdir -p "$work/bin-sign" "$work/sign-out" || exit 1
cat >"$work/bin-sign/openssl" <<EOF
#!/usr/bin/env bash
if [[ \$1 == x509 && " \$* " == *" -req "* ]]; then
  n=\$(( \$(cat "$work/sign-count" 2>/dev/null || echo 0) + 1 ))
  echo "\$n" >"$work/sign-count"
  ((n < 2)) || { echo "替身 openssl：簽章失敗" >&2; exit 1; }
fi
exec "$real_openssl" "\$@"
EOF
chmod +x "$work/bin-sign/openssl"
n=$((n + 1))
sign=$(env PATH="$work/bin-sign:$PATH" TMPDIR="$tmp" "$s" --out "$work/sign-out" arcade-next baccarat gm backoffice 2>&1)
code=$?
if ((code != 0)) && [[ $sign == *"替身 openssl：簽章失敗"* && $sign == *"失敗；什麼都還沒寫出去"* && -z $(ls -A "$work/sign-out") ]]; then
  echo "通過  簽到一半失敗"
else
  echo "失敗  簽到一半失敗：要停下、印出 openssl 的錯誤、一份都不寫（結束碼 $code，寫出 $(ls -A "$work/sign-out")）"
  sed 's/^/      /' <<<"$sign" | tail -n 15
  fail=1
fi

# 寫進 Parameter Store 寫到一半失敗：說清楚哪些已經寫了、要整組重跑。
mkdir -p "$work/bin-flaky" || exit 1
cat >"$work/bin-flaky/aws" <<'EOF'
#!/usr/bin/env bash
n=$(( $(cat "$AWS_COUNT" 2>/dev/null || echo 0) + 1 ))
echo "$n" >"$AWS_COUNT"
((n < 2)) || { echo "替身 aws：連線中斷" >&2; exit 255; }
EOF
chmod +x "$work/bin-flaky/aws"
expect_out 1 "寫到一半失敗" "整組重跑" env PATH="$work/bin-flaky:$PATH" TMPDIR="$tmp" AWS_COUNT="$work/aws-count" "$s" arcade-next baccarat gm backoffice
expect_out 1 "寫到一半失敗時列出已寫的" "/arcade-next/svc_baccarat" env PATH="$work/bin-flaky:$PATH" TMPDIR="$tmp" AWS_COUNT="$work/aws-count2" "$s" arcade-next baccarat gm backoffice
# 乾跑寫到一半失敗也一樣說明。
real_install=$(command -v install)
mkdir -p "$work/bin-install" "$work/inst-out" || exit 1
cat >"$work/bin-install/install" <<EOF
#!/usr/bin/env bash
n=\$(( \$(cat "$work/install-count" 2>/dev/null || echo 0) + 1 ))
echo "\$n" >"$work/install-count"
((n < 2)) || { echo "替身 install：磁碟滿了" >&2; exit 1; }
exec "$real_install" "\$@"
EOF
chmod +x "$work/bin-install/install"
expect_out 1 "乾跑寫到一半失敗" "已經寫了：$work/inst-out/svc_baccarat.pem" env PATH="$work/bin-install:$PATH" TMPDIR="$tmp" "$s" --out "$work/inst-out" arcade-next baccarat gm backoffice


# 寫進 Parameter Store 的名稱只有英數與底線：平台同步秘密時名稱不合，整次部署失敗（驗收 d-backoffice-real BR6）。
# 名稱裡的連字號換成底線（/arcade-next/svc_memory_rush）；乾跑的檔名跟著一樣。憑證裡的身分照舊帶連字號。
mkdir -p "$work/bin-record" "$work/hyphen-out" || exit 1
cat >"$work/bin-record/aws" <<'EOF2'
#!/usr/bin/env bash
for ((i = 1; i <= $#; i++)); do [[ ${!i} == --name ]] && { j=$((i + 1)); echo "${!j}" >>"$AWS_NAMES"; }; done
exit 0
EOF2
chmod +x "$work/bin-record/aws"
expect 0 "名稱帶連字號" env PATH="$work/bin-record:$PATH" TMPDIR="$tmp" AWS_NAMES="$work/aws-names" "$s" arcade-next memory-rush backoffice
names=$(tr '\n' ' ' <"$work/aws-names" 2>/dev/null)
n=$((n + 1))
if [[ $names == "/arcade-next/svc_memory_rush /arcade-next/svc_backoffice " ]]; then
  echo "通過  參數名稱只有英數與底線"
else
  echo "失敗  參數名稱要把連字號換成底線：$names"
  fail=1
fi
expect 0 "乾跑名稱帶連字號" env TMPDIR="$tmp" "$s" --out "$work/hyphen-out" arcade-next memory-rush
n=$((n + 1))
if [[ -e $work/hyphen-out/svc_memory_rush.pem ]] && nth "$work/hyphen-out/svc_memory_rush.pem" 1 | openssl x509 -noout -ext subjectAltName 2>&1 | grep -q 'DNS:memory-rush.arcade-next.internal'; then
  echo "通過  乾跑檔名換底線、身分照舊"
else
  echo "失敗  乾跑要寫 svc_memory_rush.pem，憑證身分是 memory-rush.arcade-next.internal：$(ls -A "$work/hyphen-out")"
  fail=1
fi

# 系統的 openssl 設定不影響產出：OPENSSL_CONF 指到一份會讓 openssl 失敗的設定也照常產出。
mkdir -p "$work/conf-out" || exit 1
printf 'openssl_conf = boom\n[boom]\nproviders = prov\n[prov]\nnosuch = nosuch_section\n[nosuch_section]\nactivate = 1\n' >"$work/bad.cnf"
expect 0 "OPENSSL_CONF 不影響產出" env OPENSSL_CONF="$work/bad.cnf" TMPDIR="$tmp" "$s" --out "$work/conf-out" arcade-next gm
[[ -z $(ls -A "$tmp") ]] || {
  echo "失敗  失敗的情況之後暫存目錄沒清乾淨：$(ls -A "$tmp")"
  fail=1
}

finish svc-certs
