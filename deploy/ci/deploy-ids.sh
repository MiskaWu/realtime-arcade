#!/usr/bin/env bash
# 部署 job 拿到 secrets 後的第一步：確認要用的 repo secrets 都設了，並遮蔽由它們衍生、GitHub 不會自動遮蔽的值。
# 部署識別碼（角色、倉庫、儲存桶、主機、租戶網址）放 repo secrets，步驟標頭顯示 ***（D-2026-12-08-B-02、lessons L-302）。
# GitHub 只遮蔽秘密的完整值：倉庫網址「/」前的登錄位址、TENANT_HEALTH_URLS 裡的單一網址要自己 add-mask。
# 用法：deploy-ids.sh <名稱…>。每個名稱同時是環境變數名與 repo secret 名，workflow 以 secrets.<名稱> 傳進同名的環境變數。
# 少了任何一個就列出全部缺的名稱、結束碼 1：沒設就部署，會在換身分或上傳時才失敗，訊息看不出缺哪一個。
set -uo pipefail
(($#)) || { echo "用法：$0 <secret 名稱…>" >&2; exit 2; }
missing=()
for n in "$@"; do
  [[ "$n" =~ ^[A-Z][A-Z0-9_]*$ ]] || { echo "名稱不合格：$n" >&2; exit 2; }
  v=${!n-}
  [[ -n "$v" ]] || { missing+=("$n"); continue; }
  case $n in
    *_REPOSITORY) echo "::add-mask::${v%%/*}" ;;
    TENANT_HEALTH_URLS)
      read -r -a urls <<<"$v"
      for u in "${urls[@]}"; do echo "::add-mask::$u"; done
      ;;
  esac
done
if ((${#missing[@]})); then
  for n in "${missing[@]}"; do echo "::error::沒設 repo secret $n（deploy/README.md「要先有的 repo secrets」）"; done
  exit 1
fi
echo "要用的 repo secrets 都設了：$*"
