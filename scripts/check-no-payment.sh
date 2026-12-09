#!/usr/bin/env bash
# 憲法第 12 條：不得引入金流、儲值或廣告變現的 SDK。掃所有依賴宣告與鎖檔（含間接依賴），比對已知名單。
# 名單是絆線，不是完備清單：新增依賴時仍要人看（憲法第 9 條的 references.md 登記）。
# 用法：check-no-payment.sh [要掃的檔案…]（預設 go.mod、go.sum、每個工具模組的 go.mod 與 go.sum（tools/go.mod、tools/*/go.mod，自動找）、
# 根目錄的 package.json 與 pnpm-lock.yaml，以及每款遊戲的 web/package.json、bots/python 的宣告與鎖檔）。
# 工具模組不寫成清單：清單寫死時新加的工具模組都漏掉過（#94 資安審查）。CHECK_ROOT 可指定 repo 根目錄（腳本測試用）。
set -uo pipefail
cd "${CHECK_ROOT:-$(dirname "$0")/..}" || exit 1
if (($#)); then
  files=("$@")
else
  files=()
  for f in go.mod go.sum tools/go.mod tools/go.sum tools/*/go.mod tools/*/go.sum package.json pnpm-lock.yaml games/*/web/package.json games/*/bots/python/pyproject.toml games/*/bots/python/uv.lock; do
    [[ -f $f ]] && files+=("$f")
  done
fi
((${#files[@]})) || { echo "找不到任何依賴檔" >&2; exit 1; }
# 金流：國際（stripe、paypal、braintree、adyen、square、razorpay、mollie、klarna、checkout.com、paddle、lemonsqueezy）、
# 台灣（綠界 ecpay、藍新 newebpay、TapPay、LINE Pay、街口 jkopay）、應用程式內購（iap、revenuecat、purchases）、
# 廣告變現（admob、adsense、google publisher tag、applovin、unity ads、ironsource）。
pattern='(^|[^a-z0-9])(stripe|paypal|braintree|adyen|squareup|square-web-payments|razorpay|mollie|klarna|checkout-sdk|paddle|lemonsqueezy|ecpay|newebpay|tappay|linepay|line-pay|jkopay|react-native-iap|cordova-plugin-purchase|revenuecat|purchases-js|admob|adsense|google-publisher-tag|googletag|applovin|unity-ads|ironsource)([^a-z0-9]|$)'
# grep 的結束碼：0 有命中、1 沒命中、2 以上是讀檔失敗。讀不到的檔不能算乾淨（#111 資安審查）。
hits=$(grep -inE "$pattern" "${files[@]}")
rc=$?
if ((rc > 1)); then
  echo "讀不到依賴檔，無從判定（grep 結束碼 $rc）" >&2
  exit 2
fi
if [[ -n $hits ]]; then
  echo "依賴裡出現金流或廣告變現的 SDK（憲法第 12 條）："
  echo "$hits"
  exit 1
fi
echo "金流／廣告 SDK：${#files[@]} 個依賴檔都沒有"
