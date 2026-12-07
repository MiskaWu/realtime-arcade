#!/usr/bin/env bash
# 憲法第 12 條：只有遊戲內積分。協定、伺服器、前端、bot 的原始碼不得出現儲值、兌換、提領，或玩家之間轉移積分的功能。
# 依賴層面的金流 SDK 由 check-no-payment.sh 檢查；這支看的是自己寫的程式（裁決 docs/decisions/2026-12-08-G0-01.md）。
# 掃：proto/、games/*/（internal、cmd、web/src、bots）、platform/；不掃文件、產生碼、node_modules。
# 遊戲內帳本的用語（payout、派彩、escrow、bet、押注、settle）不是關鍵字。
# 誤判：在 scripts/no-cashout-allow.txt 逐條寫「路徑<TAB>原因」，該路徑整檔略過；不准用萬用字元。
# CHECK_ROOT 可指定 repo 根目錄（selftest 用）。
set -uo pipefail
root=${CHECK_ROOT:-$(cd "$(dirname "$0")/.." && pwd)}
cd "$root" || exit 1
allow=scripts/no-cashout-allow.txt

en='(^|[^a-z0-9])(cash_?out|withdraw(al)?s?|redeem|redemption|top_?ups?|recharge|deposit(s|ed|ing)?|payment|purchase|transfer_?(chips|coins|credits|points|balance)|gift_?(chips|coins|credits|points))([^a-z0-9]|$)'
zh='儲值|充值|兌換|提領|提現|出金|入金|轉帳|轉點|贈點|購買點數'

mapfile -t files < <(
  for d in proto platform games/*/internal games/*/cmd games/*/web/src games/*/bots; do [[ -d $d ]] && echo "$d"; done |
    xargs -r -I{} find {} -type f \( -name '*.proto' -o -name '*.go' -o -name '*.ts' -o -name '*.tsx' -o -name '*.py' \) \
      -not -path '*/gen/*' -not -path '*/node_modules/*' -not -path '*/.venv/*' | sort
)
skip=()
if [[ -f $allow ]]; then
  while IFS=$'\t' read -r p why; do
    [[ -z "$p" || "$p" == \#* ]] && continue
    [[ -n "${why:-}" ]] || { echo "$allow：$p 沒寫原因"; exit 1; }
    skip+=("$p")
  done <"$allow"
fi

bad=0 n=0
for f in "${files[@]}"; do
  for s in "${skip[@]}"; do [[ "$f" == "$s" ]] && continue 2; done
  n=$((n + 1))
  # 駝峰拆開再比對：transferChips → transfer_Chips。
  if hits=$(perl -ne 'my $l = $_; s/([a-z0-9])([A-Z])/$1_$2/g; print "$.: $l" if lc($_) =~ /'"$en"'/ || $_ =~ /'"$zh"'/' "$f") && [[ -n "$hits" ]]; then
    echo "$f："; sed 's/^/  /' <<<"$hits"; bad=1
  fi
done

if ((bad)); then
  echo "上面的程式出現儲值、兌換、提領或積分轉移的字樣（憲法第 12 條）。真的是誤判就登記到 $allow 並寫原因。"
  exit 1
fi
echo "只有遊戲內積分：$n 個原始碼檔沒有儲值、兌換、提領或積分轉移"
