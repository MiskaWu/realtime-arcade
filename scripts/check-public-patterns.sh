#!/usr/bin/env bash
# 憲法第 15 條的樣式掃描：公開 repo 的檔案樹不得出現雲端帳號識別碼、信箱、私有網域。
# 金鑰本身由 gitleaks 掃全歷史（make check-secrets-history）；這支補 gitleaks 不管的「識別資訊」。
# 範圍：git 追蹤的檔案（鎖檔除外）。歷史裡的舊內容不改寫（改寫歷史要擁有者決定，docs/handoff/12）。
# 允許：noreply@anthropic.com、*@users.noreply.github.com、noreply@github.com（GitHub 網頁操作的提交者）、git@github.com、example.com／.org／.net。
# 誤判或測試資料：在 scripts/public-patterns-allow.txt 逐條寫「路徑<TAB>原因」，該檔整檔略過。
# CHECK_ROOT 可指定 repo 根目錄（selftest 用）。
set -uo pipefail
root=${CHECK_ROOT:-$(cd "$(dirname "$0")/.." && pwd)}
cd "$root" || exit 1
allow=scripts/public-patterns-allow.txt

account='arn:aws[a-z-]*:[a-z0-9-]*:[a-z0-9-]*:[0-9]{12}:|[0-9]{12}\.dkr\.ecr\.|(account[_ -]?id|AccountId|aws_account)["'"'"' :=]+[0-9]{12}([^0-9]|$)'
email='[A-Za-z0-9._%+-]+@[A-Za-z0-9-]+(\.[A-Za-z0-9-]+)*\.[A-Za-z]{2,}'
email_ok='noreply@anthropic\.com|^noreply@github\.com$|@users\.noreply\.github\.com|^git@github\.com|@example\.(com|org|net)$'
# 私有網域：.corp、.intranet、.lan 出現在哪都算；.internal、.local 在程式裡常是識別字（s.internal(…)、
# google.protobuf.internal），只在網址、信箱或「host: …」這類位置才算。
private_any='(^|[^A-Za-z0-9_.-])[a-z0-9-]+(\.[a-z0-9-]+)*\.(corp|intranet|lan)([^A-Za-z0-9_(-]|$)'
private_host='(://|@|(host|hostname|server|endpoint|url|addr|domain)[" :=]+)[a-z0-9-]+(\.[a-z0-9-]+)*\.(internal|local)([^A-Za-z0-9_-]|$)'
private="$private_any|$private_host"

skip=()
if [[ -f $allow ]]; then
  while IFS=$'\t' read -r p why; do
    [[ -z "$p" || "$p" == \#* ]] && continue
    [[ -n "${why:-}" ]] || { echo "$allow：$p 沒寫原因"; exit 1; }
    skip+=("$p")
  done <"$allow"
fi

bad=0 n=0
while IFS= read -r -d '' f; do
  [[ -f "$f" ]] || continue
  case "$f" in pnpm-lock.yaml | */pnpm-lock.yaml | go.sum | */go.sum | uv.lock | */uv.lock) continue ;; esac
  for s in "${skip[@]}"; do [[ "$f" == "$s" ]] && continue 2; done
  grep -Iq . "$f" 2>/dev/null || continue # 二進位檔
  n=$((n + 1))
  if hits=$(grep -nE "$account" "$f"); then echo "$f：疑似雲端帳號識別碼"; sed 's/^/  /' <<<"$hits"; bad=1; fi
  if hits=$(grep -noE "$email" "$f" | awk -v ok="$email_ok" '{ m = $0; sub(/^[0-9]+:/, "", m); if (m !~ ok) print }') && [[ -n "$hits" ]]; then
    echo "$f：信箱"; sed 's/^/  /' <<<"$hits"; bad=1
  fi
  if hits=$(grep -nE "$private" "$f"); then echo "$f：私有網域"; sed 's/^/  /' <<<"$hits"; bad=1; fi
done < <(git ls-files -z)

if ((bad)); then
  echo "上面的檔案含識別資訊（憲法第 15 條）。是測試資料或誤判就登記到 $allow 並寫原因。"
  exit 1
fi
echo "樣式掃描：$n 個追蹤中的檔案沒有雲端帳號識別碼、信箱或私有網域"
