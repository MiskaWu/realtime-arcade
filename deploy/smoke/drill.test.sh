#!/usr/bin/env bash
# drill.sh 的回歸測試（驗收 d-backoffice-real BR14、BR19）：用替身 bot，不連網。
# 替身把收到的參數與 MR_DRILL_KEY 記下來，照 --count 印「一局結束」；FAKE_FAIL=1 時失敗。
set -uo pipefail
here=$(cd "$(dirname "$0")" && pwd)
tmp=$(mktemp -d)
trap 'rm -rf "$tmp"' EXIT
fail=0
key=k-$RANDOM$RANDOM-drill
# 兩個環境的網域各只定義在一處：預備站是 image.yml 的 env.NEXT_DOMAIN，正式站是 release.yml 的 env.PROD_DOMAIN；drill.sh 只對這兩個跑
next=$(sed -n 's/^  NEXT_DOMAIN: *\([^ #]*\).*/\1/p' "$here/../../.github/workflows/image.yml")
prod=$(sed -n 's/^  PROD_DOMAIN: *\([^ #]*\).*/\1/p' "$here/../../.github/workflows/release.yml")
[[ -n "$next" && -n "$prod" && "$next" != "$prod" ]] || { echo "失敗：讀不到 image.yml 的 NEXT_DOMAIN 或 release.yml 的 PROD_DOMAIN"; exit 1; }

mkdir -p "$tmp/bots/baccarat" "$tmp/bots/slots" "$tmp/bots/memory-rush"
for g in baccarat slots memory-rush; do
  cat >"$tmp/bots/$g/bot" <<EOF
#!/usr/bin/env bash
echo "$g \$*" >>"$tmp/calls"
printf '%s\n' "\${MR_DRILL_KEY-}" >>"$tmp/keys"
env | grep '^DRILL_KEY_' >>"$tmp/leak"
[[ "\${FAKE_FAIL-}" == 1 ]] && { echo "替身失敗" >&2; exit 1; }
n=1; prev=''; for a in "\$@"; do [[ "\$prev" == --count ]] && n=\$a; prev=\$a; done
for ((i = 0; i < n; i++)); do echo "一局結束"; done
EOF
  chmod +x "$tmp/bots/$g/bot"
done
# 替身 go：記下自己看到的 DRILL_KEY_* 與 MR_DRILL_KEY，把替身 bot 複製到 -o 指的地方（不給 DRILL_BOT_DIR 時 drill.sh 自己建 bot）
mkdir -p "$tmp/bin"
cat >"$tmp/bin/go" <<GO
#!/usr/bin/env bash
env | grep '^DRILL_KEY_\|^MR_DRILL_KEY' >>"$tmp/leak"
o=''; prev=''; for a in "\$@"; do [[ "\$prev" == -o ]] && o=\$a; prev=\$a; done
cp "$tmp/bots/baccarat/bot" "\$o"
GO
chmod +x "$tmp/bin/go"
# 表：照 repo 的表、演練憑證只留百家樂那列（repo 的表多給別款時這裡的案例不用跟著改）；
# 另一份多給老虎機一列（兩款都要跑）、一份多給搶記憶體一列（名稱有連字號）、一份拿掉演練憑證的列
awk -F'\t' '!($3 ~ /^drill_key_/ && $2 != "baccarat")' "$here/../bundle/secrets.tsv" >"$tmp/one.tsv"
grep -q $'^next\tbaccarat\tdrill_key_baccarat\t' "$tmp/one.tsv" || { echo "失敗：repo 的表沒有百家樂的演練憑證列，案例的前提不成立"; exit 1; }
{ cat "$tmp/one.tsv"; printf 'next\tslots\tdrill_key_slots\tenv\tMR_DRILL_KEY\t-\n'; } >"$tmp/two.tsv"
{ cat "$tmp/one.tsv"; printf 'next\tmemory-rush\tdrill_key_memory_rush\tenv\tMR_DRILL_KEY\t-\n'; } >"$tmp/mr.tsv"
grep -v drill_key_ "$here/../bundle/secrets.tsv" >"$tmp/none.tsv"
# 兩個環境給的遊戲不同：預備站只有百家樂，正式站只有老虎機
{ awk -F'\t' '!($3 ~ /^drill_key_/ && $1 == "prod")' "$tmp/one.tsv"; printf 'prod\tslots\tdrill_key_slots\tenv\tMR_DRILL_KEY\t-\n'; } >"$tmp/split.tsv"
# 正式站一款都沒給，預備站有百家樂
awk -F'\t' '!($3 ~ /^drill_key_/ && $1 == "prod")' "$tmp/one.tsv" >"$tmp/next-only.tsv"

# run <表> [環境變數…] -- <參數…>：跑 drill.sh，輸出在 $tmp/out，結束碼在 $rc
run() {
  local t=$1; shift
  local envs=()
  while [[ "$1" != -- ]]; do envs+=("$1"); shift; done
  shift
  rm -f "$tmp/calls" "$tmp/keys" "$tmp/leak"
  rc=0
  env SECRETS_TABLE="$t" DRILL_BOT_DIR="$tmp/bots" DRILL_ROUNDS=2 DRILL_BOTS=3 "${envs[@]}" "$here/drill.sh" "$@" >"$tmp/out" 2>&1 || rc=$?
}
ok() { echo "通過：$1"; }
bad() { echo "失敗：$1"; sed 's/^/  /' "$tmp/out"; fail=1; }

run "$tmp/one.tsv" DRILL_KEY_BACCARAT="$key" -- "$next" ci-12-1
if ((rc != 0)); then bad "表上有百家樂、憑證也給了，卻沒跑完"
elif [[ "$(cat "$tmp/calls")" != "baccarat play --base https://$next/baccarat --count 3 --name drill --timeout 180s --drill-id ci-12-1 --cohort a
baccarat play --base https://$next/baccarat --count 3 --name drill --timeout 180s --drill-id ci-12-1 --cohort b" ]]; then
  bad "百家樂要跑兩輪、族群 a、b 輪流、打 https 的 /baccarat：$(cat "$tmp/calls")"
else ok "表上給了百家樂演練憑證：跑兩輪，族群 a、b 輪流，打 https://<網域>/baccarat"; fi
if [[ "$(sort -u "$tmp/keys")" == "$key" ]]; then ok "bot 從 MR_DRILL_KEY 拿到憑證"; else bad "bot 沒拿到憑證"; fi
if grep -qF -- "$key" "$tmp/out" "$tmp/calls"; then bad "憑證出現在輸出或命令列"; else ok "憑證不在輸出與命令列"; fi
if grep -q '第 2 輪（族群 b）：3 個 bot 打完' "$tmp/out"; then ok "每輪印出幾個 bot 打完"; else bad "沒印出每輪的結果"; fi
if [[ ! -s "$tmp/leak" ]]; then ok "bot 的環境裡沒有 DRILL_KEY_*（只有 MR_DRILL_KEY）"; else bad "bot 看得到 DRILL_KEY_*：$(cut -d= -f1 "$tmp/leak" | sort -u | tr '\n' ' ')"; fi

# 不給 DRILL_BOT_DIR：drill.sh 自己建 bot；建 bot 的子行程看不到憑證（呼叫端給的 MR_DRILL_KEY 也拿掉）
run "$tmp/one.tsv" DRILL_KEY_BACCARAT="$key" MR_DRILL_KEY=stale DRILL_BOT_DIR= PATH="$tmp/bin:$PATH" -- "$next" ci-12-1
if ((rc == 0)) && [[ "$(sort -u "$tmp/keys")" == "$key" ]] && [[ ! -s "$tmp/leak" ]]; then ok "建 bot 的子行程看不到憑證，bot 只從 MR_DRILL_KEY 拿到"
else bad "建 bot 的子行程看得到憑證，或 bot 沒拿到：$(cut -d= -f1 "$tmp/leak" 2>/dev/null | sort -u | tr '\n' ' ')"; fi

run "$tmp/two.tsv" DRILL_KEY_BACCARAT="$key" DRILL_KEY_SLOTS="$key" -- "$next" ci-12-1
if ((rc == 0)) && [[ "$(cut -d' ' -f1 "$tmp/calls" | sort | uniq -c | tr -s ' ')" == " 2 baccarat
 2 slots" ]]; then ok "表上給了兩款：兩款都跑"; else bad "表上給了兩款，應該兩款各跑兩輪：$(cat "$tmp/calls" 2>/dev/null)"; fi

# 名稱有連字號的一款：環境變數是 DRILL_KEY_MEMORY_RUSH（連字號換底線），網址是 /memory-rush
mkey=k-$RANDOM$RANDOM-mr
run "$tmp/mr.tsv" DRILL_KEY_BACCARAT="$key" DRILL_KEY_MEMORY_RUSH="$mkey" -- "$next" ci-12-1
if ((rc == 0)) && grep -qx "memory-rush play --base https://$next/memory-rush --count 3 --name drill --timeout 180s --drill-id ci-12-1 --cohort b" "$tmp/calls" \
  && grep -qxF -- "$mkey" "$tmp/keys" && [[ ! -s "$tmp/leak" ]]; then ok "搶記憶體：從 DRILL_KEY_MEMORY_RUSH 拿憑證、打 https://<網域>/memory-rush"
else bad "搶記憶體應該從 DRILL_KEY_MEMORY_RUSH 拿憑證、打 /memory-rush：$(cat "$tmp/calls" 2>/dev/null)"; fi
run "$tmp/mr.tsv" DRILL_KEY_BACCARAT="$key" -- "$next" ci-12-1
if ((rc != 0)) && grep -q 'DRILL_KEY_MEMORY_RUSH' "$tmp/out" && [[ ! -e "$tmp/calls" ]]; then ok "搶記憶體沒給憑證：整個不跑、說的是 DRILL_KEY_MEMORY_RUSH"
else bad "表上有搶記憶體、沒給 DRILL_KEY_MEMORY_RUSH，應該一輪都不跑就失敗、說出這個名稱"; fi

run "$tmp/two.tsv" DRILL_KEY_BACCARAT="$key" -- "$next" ci-12-1
if ((rc != 0)) && grep -q 'DRILL_KEY_SLOTS' "$tmp/out" && [[ ! -e "$tmp/calls" ]]; then ok "表上有的一款沒給憑證：整個不跑、說是哪個環境變數"
else bad "表上有老虎機、沒給 DRILL_KEY_SLOTS，應該一輪都不跑就失敗"; fi

run "$tmp/none.tsv" -- "$next" ci-12-1
if ((rc == 0)) && [[ ! -e "$tmp/calls" ]] && grep -q '不跑演練' "$tmp/out"; then ok "表上沒給演練憑證：不跑、不算失敗"; else bad "表上沒有演練憑證的列時應該不跑、結束碼 0"; fi

run "$tmp/one.tsv" DRILL_KEY_BACCARAT="$key" FAKE_FAIL=1 -- "$next" ci-12-1
if ((rc != 0)) && grep -q '第 1 輪（族群 a）失敗' "$tmp/out"; then ok "bot 失敗時結束碼不是 0"; else bad "bot 失敗卻沒報失敗"; fi

# 正式站（驗收 BR19）：照網域選環境，只跑那個環境的列、打正式站的網址；別的環境多給的那款不跑、也不要它的憑證
run "$tmp/split.tsv" DRILL_KEY_SLOTS="$key" -- "$prod" ci-12-1
if ((rc == 0)) && [[ "$(cat "$tmp/calls")" == "slots play --base https://$prod/slots --count 3 --name drill --timeout 180s --drill-id ci-12-1 --cohort a
slots play --base https://$prod/slots --count 3 --name drill --timeout 180s --drill-id ci-12-1 --cohort b" ]]; then ok "正式站網域：只跑正式環境給的那款，打 https://<正式站>/slots"
else bad "正式站網域應該只跑正式環境給的老虎機：$(cat "$tmp/calls" 2>/dev/null)"; fi
run "$tmp/split.tsv" DRILL_KEY_BACCARAT="$key" -- "$next" ci-12-1
if ((rc == 0)) && [[ "$(cut -d' ' -f1 "$tmp/calls" | sort -u)" == baccarat ]]; then ok "預備站網域：只跑預備環境給的那款"
else bad "預備站網域應該只跑預備環境給的百家樂：$(cat "$tmp/calls" 2>/dev/null)"; fi
run "$tmp/split.tsv" DRILL_KEY_BACCARAT="$key" -- "$prod" ci-12-1
if ((rc != 0)) && grep -q 'DRILL_KEY_SLOTS' "$tmp/out" && [[ ! -e "$tmp/calls" ]]; then ok "正式站少了那款的憑證：整個不跑、說是哪個環境變數"
else bad "正式環境給了老虎機、沒給 DRILL_KEY_SLOTS，應該一輪都不跑就失敗"; fi
run "$tmp/next-only.tsv" DRILL_KEY_BACCARAT="$key" -- "$prod" ci-12-1
if ((rc == 0)) && [[ ! -e "$tmp/calls" ]] && grep -q '不跑演練' "$tmp/out"; then ok "正式環境一款都沒給：不跑、不算失敗，也不拿預備環境的列來跑"
else bad "正式環境沒給演練憑證時應該不跑、結束碼 0：$(cat "$tmp/calls" 2>/dev/null)"; fi

# repo 的表與 workflow 對得上：表上給了演練憑證的每一款，那個環境的 workflow 都接了那把秘密（漏接的話部署後的演練一輪都不跑就失敗，
# 正式站要等發布完才看得到，所以在這裡先擋）
while IFS=$'\t' read -r env g; do
  v=DRILL_KEY_${g^^} v=${v//-/_}
  if [[ "$env" == next ]]; then f=image.yml s=ARCADE_NEXT_$v; else f=release.yml s=ARCADE_$v; fi
  if grep -qxE " +$v: \\$\\{\\{ secrets\\.$s \\}\\}" "$here/../../.github/workflows/$f"; then ok "$env 的 $g：$f 把 $s 接給演練"
  else : >"$tmp/out"; bad "$env 給了 $g 演練憑證，$f 沒有把 secrets.$s 接成 $v"; fi
done < <(awk -F'\t' '$3 ~ /^drill_key_/ { print $1 "\t" $2 }' "$here/../bundle/secrets.tsv")

# 網域只收這兩個：別的網域（長得像的、子網域）一輪都不跑，憑證不會送到別處
for c in "正式站的網址帶 https://|https://$prod|ci-1" "正式站的網域帶路徑|$prod/x|ci-1" "正式站網域後面接別的網域|$prod.example.com|ci-1" "正式站的子網域|x.$prod|ci-1" \
  "網址帶 https://|https://$next|ci-1" "網域帶路徑|$next/x|ci-1" "網域大寫|${next^^}|ci-1" \
  "兩個環境以外的網域|next.example.com|ci-1" "空的網域||ci-1" "預備站網域後面接別的網域|$next.example.com|ci-1" "預備站的子網域|x.$next|ci-1" \
  "演練編號大寫|$next|CI-1" "演練編號有底線|$next|ci_1" "演練編號太長|$next|$(printf 'a%.0s' {1..41})"; do
  IFS='|' read -r name d id <<<"$c"
  run "$tmp/one.tsv" DRILL_KEY_BACCARAT="$key" -- "$d" "$id"
  if ((rc != 0)) && [[ ! -e "$tmp/calls" ]]; then ok "擋下「$name」"; else bad "「$name」應該一輪都不跑就失敗"; fi
done
run "$tmp/one.tsv" DRILL_KEY_BACCARAT="$key" DRILL_ROUNDS=0 -- "$next" ci-1
if ((rc != 0)) && [[ ! -e "$tmp/calls" ]]; then ok "擋下「輪數是 0」"; else bad "「輪數是 0」應該失敗"; fi

((fail)) && { echo "drill.test.sh：有失敗"; exit 1; }
echo "drill.test.sh：全部通過"
