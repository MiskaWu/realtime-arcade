#!/usr/bin/env bash
# 產生一個專案的內部連線憑證（ADR-0006 決策 10），擁有者在自己的電腦上跑。
#
# 用法：scripts/svc-certs.sh [選項] <專案> <名稱>...
#   <專案>   arcade-next 或 arcade（Parameter Store 的路徑 /<專案>/svc_<名稱>，名稱的連字號換成底線，例如 svc_memory_rush）
#   <名稱>   遊戲的 id（伺服器憑證），或 backoffice、gm（用戶端憑證）；internal 只能用 --with-internal 產生
# 選項：
#   --with-internal   另外產生 internal 身分（用戶端）。平時不發，只在要查真人統計彙總的那一次用（SPEC §11）
#   --out <目錄>       乾跑：不寫 Parameter Store，把每一份寫成 <目錄>/svc_<名稱>.pem（權限 0600）
#
# 每次都產生一個新的 CA（P-256、pathlen:0、90 天），用它簽每個名稱的葉憑證（P-256、90 天、恰好一個 DNS SAN
# <名稱>.<專案>.internal、EKU 依角色），產完就刪掉 CA 私鑰。換 CA 與撤銷是同一件事：整組重跑、同一次部署全部換。
# 每一份是一段 PEM：私鑰（PKCS#8）、葉憑證、CA 憑證，platform/svclink 的 LoadBundle 讀這個格式。
# 先把每一份都簽完、驗過、刪掉 CA 私鑰，才開始寫：簽章失敗時一份都不寫出去。寫進 Parameter Store 用 file://，私鑰不出現在
# 指令參數；寫到一半失敗時列出已經寫了哪些，那一組新舊混在一起，要整組重跑。終端機不印私鑰；暫存目錄 umask 077，結束時一定刪。
# OPENSSL_CONF 設成空的：openssl 只讀這支腳本自己寫的設定檔（-config、-extfile），系統的 openssl.cnf 不影響產出。
set -euo pipefail
umask 077
export OPENSSL_CONF=/dev/null

usage() {
  sed -n '2,10p' "$0" | sed 's/^# \{0,1\}//' >&2
  exit 2
}
die() {
  echo "svc-certs：$*" >&2
  exit 1
}

with_internal=0 out=''
while (($#)); do
  case $1 in
    --with-internal)
      with_internal=1
      shift
      ;;
    --out)
      [[ $# -ge 2 ]] || usage
      out=$2
      shift 2
      ;;
    --)
      shift
      break
      ;;
    -*) usage ;;
    *) break ;;
  esac
done
(($# >= 2)) || usage
project=$1
shift
label='^[a-z0-9]([a-z0-9-]{0,38}[a-z0-9])?$'
[[ $project =~ $label ]] || die "專案名稱「$project」要是 1 到 40 個小寫英數或連字號"

names=() seen=' ' # 不用 "${names[*]}" 查重複：macOS 內建的 bash 3.2 在 set -u 下把空陣列當成沒設
for n in "$@"; do
  [[ $n =~ $label ]] || die "名稱「$n」要是 1 到 40 個小寫英數或連字號"
  [[ $n != internal ]] || die "internal 只能用 --with-internal 產生"
  [[ $seen != *" $n "* ]] || die "名稱「$n」重複"
  names+=("$n")
  seen+="$n "
done
((with_internal)) && names+=(internal)

role() {
  case $1 in
    backoffice | gm | internal) echo clientAuth ;;
    *) echo serverAuth ;;
  esac
}

if [[ -n $out ]]; then
  [[ -d $out ]] || die "--out 的目錄 $out 不存在"
else
  command -v aws >/dev/null || die "找不到 aws；乾跑用 --out"
fi
command -v openssl >/dev/null || die "找不到 openssl"

work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT
mkdir "$work/ca" "$work/leaf" "$work/out" # 每個名稱的檔放在 leaf/<名稱>/，跟 CA 的檔不會撞名

# run <說明> <指令…>：跑 openssl，失敗時印出它的輸出再停；成功時不印（openssl 3 會在 stderr 印簽章的進度）。
run() {
  local what=$1
  shift
  "$@" >"$work/log" 2>&1 || {
    sed 's/^/  /' "$work/log" >&2
    die "${what}失敗；什麼都還沒寫出去"
  }
}

# cnf <CN> <擴充欄位…>：只給這一張用的 openssl 設定，擴充欄位放在 [ext] 段。
cnf() {
  printf '[req]\nprompt = no\ndistinguished_name = dn\n[dn]\nCN = %s\n[ext]\n' "$1"
  shift
  printf '%s\n' "$@"
}

# 第一階段：產 CA、簽每一份、驗過，刪掉 CA 私鑰。這一階段任何一步失敗，什麼都沒寫出去。
c=$work/ca
cnf "$project svclink CA" 'basicConstraints = critical,CA:TRUE,pathlen:0' 'keyUsage = critical,keyCertSign,cRLSign' \
  'subjectKeyIdentifier = hash' >"$c/ca.cnf"
run "產生 CA 私鑰" openssl genpkey -algorithm EC -pkeyopt ec_paramgen_curve:P-256 -out "$c/ca.key"
serial=$(openssl rand -hex 16)
run "產生 CA 憑證" openssl req -x509 -new -config "$c/ca.cnf" -extensions ext -key "$c/ca.key" -sha256 -days 90 \
  -set_serial "0x$serial" -out "$c/ca.pem"

for n in "${names[@]}"; do
  id="$n.$project.internal" d=$work/leaf/$n
  mkdir "$d"
  cnf "$id" 'basicConstraints = critical,CA:FALSE' 'keyUsage = critical,digitalSignature' \
    "extendedKeyUsage = $(role "$n")" "subjectAltName = DNS:$id" 'subjectKeyIdentifier = hash' \
    'authorityKeyIdentifier = keyid' >"$d/leaf.cnf"
  run "產生 $id 的私鑰" openssl genpkey -algorithm EC -pkeyopt ec_paramgen_curve:P-256 -out "$d/leaf.key"
  run "產生 $id 的憑證請求" openssl req -new -config "$d/leaf.cnf" -key "$d/leaf.key" -out "$d/leaf.csr"
  serial=$(openssl rand -hex 16)
  run "簽 $id" openssl x509 -req -in "$d/leaf.csr" -CA "$c/ca.pem" -CAkey "$c/ca.key" -sha256 -days 90 \
    -set_serial "0x$serial" -extfile "$d/leaf.cnf" -extensions ext -out "$d/leaf.pem"
  run "驗 $id 的憑證鏈" openssl verify -CAfile "$c/ca.pem" "$d/leaf.pem"
  cat "$d/leaf.key" "$d/leaf.pem" "$c/ca.pem" >"$work/out/svc_${n//-/_}.pem"
  rm -rf "$d"
done
rm -f "$c/ca.key"

# 第二階段：寫出去。寫到一半失敗時，前面的已經是新的 CA、後面的還是舊的，兩邊互相連不上，要整組重跑。
written=''
for n in "${names[@]}"; do
  # 參數與檔名只有英數與底線（平台同步秘密時名稱不合，整次部署失敗）：連字號換底線；身分照舊帶連字號。
  key=svc_${n//-/_} id="$n.$project.internal" f=$work/out/svc_${n//-/_}.pem
  if [[ -n $out ]]; then
    dest=$out/$key.pem
    install -m 0600 "$f" "$dest" || dest=''
  else
    dest=/$project/$key
    aws ssm put-parameter --name "$dest" --type SecureString --overwrite --value "file://$f" >/dev/null || dest=''
  fi
  [[ -n $dest ]] || die "寫 $key 失敗。已經寫了：${written:-（沒有）}；這一組新舊 CA 混在一起，請整組重跑（同樣的名稱）。"
  written+="$dest "
  echo "已寫 $dest（$id，$(role "$n")）"
done
echo "CA 私鑰已刪；這一組到 $(openssl x509 -in "$c/ca.pem" -noout -enddate | cut -d= -f2) 到期，之前要整組重跑並重新部署。"
