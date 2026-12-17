#!/usr/bin/env bash
# 部署後的演練流量（驗收 d-backoffice-real BR14、BR19）：預備站與正式站每次部署後，對表上給了演練憑證的每一款跑一段演練 bot，
# 營運後台才有這一版的數字（記憶體儲存的遊戲換版歸零，所以每一版都要有自己的一段）。
# 不影響真人：演練 bot 以演練憑證登入，伺服器只讓它們進演練桌、演練房（老虎機是單人，沒有共用的桌；三款 RULES.md「演練與真人不同房」），用自己的帳戶。
# 用法：drill.sh <網域> <演練編號>
#   - 環境由網域決定，網域只收兩個：預備站是 .github/workflows/image.yml 的 env.NEXT_DOMAIN，正式站是 release.yml 的 env.PROD_DOMAIN
#     （網域只定義在那兩處）。憑證因此不會送到別的網域；https 由這裡補，bot 也只把憑證送到 https。
#   - 哪幾款：deploy/bundle/secrets.tsv 裡那個環境、名稱 drill_key_<遊戲> 的列（表就是開關，先經 per-env.sh check 驗表）。
#   - 憑證：環境變數 DRILL_KEY_<遊戲，大寫、連字號換底線>。一開始就收進這支腳本自己的變數、從環境拿掉（MR_DRILL_KEY 也拿掉），
#     之後的子行程（驗表、建 bot、awk）都看不到；只在呼叫 bot 時放進它的 MR_DRILL_KEY，不印、不寫檔、不放命令列。
#     表上有列、環境變數卻沒給就失敗（workflow 漏接一款，或擁有者還沒放）。
#   - 每款 DRILL_ROUNDS 輪（預設 6），每輪 DRILL_BOTS 個 bot（預設 4）一起上桌、各打一局，族群 a、b 輪流；
#     每個 bot 打完一局的期限是 DRILL_TIMEOUT 秒（預設 180）。
#   - bot：games/<遊戲>/cmd/bot 建成執行檔；DRILL_BOT_DIR 給了就用 <目錄>/<遊戲>/bot（測試用）。
#   - 演練編號照遊戲的格式（小寫英數與連字號，1～40 字）。
# 任何一款、任何一輪失敗，結束碼就不是 0。表可用 SECRETS_TABLE 換成別的檔（測試用，同 per-env.sh）。
set -uo pipefail
here=$(cd "$(dirname "$0")" && pwd)
root=$(cd "$here/../.." && pwd)
die() { echo "drill.sh：$*" >&2; exit 1; }

# 憑證先收進這支腳本自己的變數（不匯出）、從環境拿掉，在任何子行程之前：compgen 是內建指令，不會帶著環境去執行別的程式
declare -A keys=()
mapfile -t names < <(compgen -e)
for v in "${names[@]}"; do
  [[ "$v" =~ ^DRILL_KEY_ ]] && keys[$v]=${!v}
  [[ "$v" =~ ^(DRILL_KEY_|MR_DRILL_KEY$) ]] && unset "$v"
done

(($# == 2)) || die "用法：drill.sh <網域> <演練編號>"
domain=$1 drill=$2
next=$(sed -n 's/^  NEXT_DOMAIN: *\([^ #]*\).*/\1/p' "$root/.github/workflows/image.yml")
prod=$(sed -n 's/^  PROD_DOMAIN: *\([^ #]*\).*/\1/p' "$root/.github/workflows/release.yml")
[[ -n "$next" ]] || die "讀不到預備站網域（.github/workflows/image.yml 的 env.NEXT_DOMAIN）"
[[ -n "$prod" ]] || die "讀不到正式站網域（.github/workflows/release.yml 的 env.PROD_DOMAIN）"
case $domain in
  "$next") env=next ;;
  "$prod") env=prod ;;
  *) die "演練只對預備站（$next）與正式站（$prod）跑，不是：$domain" ;;
esac
[[ "$drill" =~ ^[a-z0-9-]{1,40}$ ]] || die "演練編號只能是小寫英數與連字號、1～40 字：$drill"
rounds=${DRILL_ROUNDS:-6} bots=${DRILL_BOTS:-4} limit=${DRILL_TIMEOUT:-180}
for n in "$rounds" "$bots" "$limit"; do [[ "$n" =~ ^[1-9][0-9]{0,3}$ ]] || die "DRILL_ROUNDS、DRILL_BOTS、DRILL_TIMEOUT 要是正整數：$n"; done

table=${SECRETS_TABLE:-$root/deploy/bundle/secrets.tsv}
"$root/deploy/bundle/per-env.sh" check || die "秘密表沒過 per-env.sh check"
mapfile -t games < <(awk -F'\t' -v env="$env" '$1 == env && $3 ~ /^drill_key_/ { print $2 }' "$table" | sort -u)
if ((${#games[@]} == 0)); then
  echo "drill.sh：表上沒有給 $env 環境任何一款演練憑證，不跑演練"
  exit 0
fi

# 先確認每款都有憑證，再開始跑：缺一款就整個不跑，免得只跑一半看起來像通過
for g in "${games[@]}"; do
  v=DRILL_KEY_${g^^}
  v=${v//-/_}
  [[ -n "${keys[$v]-}" ]] || die "表上給了 $g 在 $env 環境的演練憑證，環境變數 $v 卻是空的（workflow 要把 GitHub 的秘密接進來，或擁有者還沒放）"
done

out=$(mktemp -d) || die "開不了暫存目錄"
trap 'rm -rf "$out"' EXIT
fail=0
for g in "${games[@]}"; do
  v=DRILL_KEY_${g^^}
  v=${v//-/_}
  if [[ -n "${DRILL_BOT_DIR-}" ]]; then
    bot=$DRILL_BOT_DIR/$g/bot
  else
    bot=$out/$g-bot
    if ! go build -o "$bot" "$root/games/$g/cmd/bot" >"$out/$g-build.log" 2>&1; then
      echo "drill.sh：建不出 $g 的 bot："; sed 's/^/  /' "$out/$g-build.log"; fail=1; continue
    fi
  fi
  for ((r = 1; r <= rounds; r++)); do
    cohort=a
    ((r % 2 == 0)) && cohort=b
    log=$out/$g-$r.log
    if MR_DRILL_KEY=${keys[$v]} "$bot" play --base "https://$domain/$g" --count "$bots" --name drill --timeout "${limit}s" \
      --drill-id "$drill" --cohort "$cohort" >"$log" 2>&1; then
      echo "$g 第 $r 輪（族群 $cohort）：$(grep -c 一局結束 "$log") 個 bot 打完"
    else
      echo "$g 第 $r 輪（族群 $cohort）失敗："; tail -n 5 "$log" | sed 's/^/  /'; fail=1
    fi
  done
done
((fail)) && { echo "drill.sh：演練 $drill 有失敗"; exit 1; }
echo "drill.sh：演練 $drill 跑完（${games[*]}，每款 $rounds 輪、每輪 $bots 個 bot）"
