#!/usr/bin/env bash
# depguard 的規則真的套得到檔案（#186）。depguard 的檔案樣式用 gobwas/glob：`**/<目錄>/**/*.go` 的 `**` 要求中間至少一層目錄，
# 所以只寫這一條的規則，對 <目錄> 頂層的檔完全沒有作用，lint 照樣 0 筆。兩段：
#   1. 樣式（預設）：同一條規則裡有 "<前綴>/**/<檔名樣式>"，就要有 "<前綴>/<檔名樣式>"（排除樣式 "!…" 也一樣）。不跑 lint，很快。
#   2. 探針（--probe）：對每條 deny 規則涵蓋、而且存在的目錄，在頂層與一個子目錄各放一個 import 被禁套件的測試檔，
#      跑 golangci-lint 的 depguard，每個探針都要被擋下。depguard 一個 import 只報第一條符合的規則（平台的探針常由
#      games-isolation 先報），所以只要求被 depguard 擋下，不要求是哪一條；看的是實際效果。探針放在 repo 的暫存副本裡，不碰工作中的檔。
# 樣式解析只認 .golangci.yml 現在的縮排（rules 底下 8 格是規則名、10 格是 files／deny、12 格是清單項目）；
# 讀不到任何規則就失敗，不會因為格式變了而默默通過。
# CHECK_ROOT 指定 repo 根目錄（腳本測試用）；GOLANGCI 指定 lint 指令（預設 go tool -modfile=tools/go.mod golangci-lint）。
set -uo pipefail
here=$(cd "$(dirname "$0")" && pwd) || exit 1
root=${CHECK_ROOT:-$(cd "$here/.." && pwd)}
cd "$root" || exit 1
cfg=.golangci.yml
mod=github.com/MiskaWu/realtime-arcade
[[ -f $cfg ]] || { echo "找不到 $cfg" >&2; exit 1; }

# 印出 depguard 規則的內容，一行一筆：F<TAB>規則<TAB>檔案樣式、D<TAB>規則<TAB>禁用套件。
rules_tsv() {
  awk '
    /^      rules:[[:space:]]*$/ { inrules = 1; next }
    !inrules { next }
    /^[[:space:]]*#/ || /^[[:space:]]*$/ { next }
    /^ {0,7}[^ ]/ { inrules = 0; next }                      # 縮排少於 8 格：離開 rules
    /^        [A-Za-z0-9_@.-]+:[[:space:]]*$/ { rule = $1; sub(/:$/, "", rule); mode = ""; next }
    /^          files:/ { mode = "F"; next }
    /^          deny:/ { mode = "D"; next }
    /^          [a-z-]+:/ { mode = ""; next }
    mode == "F" && /^            - / {
      v = $0; sub(/^            - /, "", v); sub(/[[:space:]]+#.*$/, "", v); gsub(/^"|"$/, "", v)
      print "F\t" rule "\t" v; next }
    mode == "D" && /^            - pkg:/ {
      v = $0; sub(/^            - pkg:[[:space:]]*/, "", v); sub(/[[:space:]]+#.*$/, "", v); gsub(/^"|"$/, "", v)
      print "D\t" rule "\t" v; next }
  ' "$cfg"
}

tsv=$(rules_tsv)
[[ -n $(grep -c '^F' <<<"$tsv") && $(grep -c '^F' <<<"$tsv") -gt 0 ]] || { echo "$cfg 讀不到任何 depguard 規則的檔案樣式（格式變了？）" >&2; exit 1; }

bad=0
# ---- 1. 樣式 ----
while IFS=$'\t' read -r kind rule glob; do
  [[ $kind == F ]] || continue
  [[ $glob =~ ^(.*)/\*\*/(\*[^/]*\.go)$ ]] || continue
  want="${BASH_REMATCH[1]}/${BASH_REMATCH[2]}"
  if ! grep -qxF "F"$'\t'"$rule"$'\t'"$want" <<<"$tsv"; then
    echo "depguard 規則 $rule：有「$glob」卻沒有「$want」，對不到該目錄頂層的檔（#186）"
    bad=1
  fi
done <<<"$tsv"
nrules=$(cut -f2 <<<"$tsv" | sort -u | wc -l | tr -d ' ')
((bad)) || echo "depguard 樣式：$nrules 條規則，子目錄樣式都配了頂層樣式"
[[ ${1:-} == --probe ]] || exit "$bad"

# ---- 2. 探針 ----
# importer 能不能 import cand（Go 的 internal 規則：…/x/internal/… 只給 …/x 底下 import）。
visible() {
  local importer=$1 cand=$2 parent
  [[ /$cand/ == */internal/* ]] || return 0
  parent=${cand%%/internal/*}; [[ $cand == internal/* ]] && parent=""
  [[ -z $parent || $importer == "$parent" || $importer == "$parent"/* ]]
}
# 被禁套件 $1 → 探針目錄 $2 能 import 的套件目錄（相對路徑；找不到就不印）。結尾 $ 是精確比對；
# 結尾 / 或沒有結尾符號是前綴，取底下（含自己）第一個不是 main、而且看得到的套件。
pkg_dir() {
  local p=$1 importer=$2 rel f d
  [[ $p == "$mod"* ]] || return 0
  if [[ $p == *'$' ]]; then
    rel=${p%'$'}; rel=${rel#"$mod"}; rel=${rel#/}
    [[ -n $rel ]] && compgen -G "$rel/*.go" >/dev/null && visible "$importer" "$rel" && echo "$rel"
    return 0
  fi
  rel=${p#"$mod"}; rel=${rel#/}; rel=${rel%/}
  [[ -n $rel && -d $rel ]] || return 0
  while IFS= read -r f; do
    d=$(dirname "$f")
    grep -qE '^package main$' "$f" && continue
    visible "$importer" "$d" || continue
    echo "$d"; return 0
  done < <(find "$rel" -name '*.go' ! -name '*_test.go' | sort)
}

tmp=$(mktemp -d) || exit 1
trap 'rm -rf "$tmp"' EXIT
# 暫存副本：版控裡的檔與還沒追蹤、沒被忽略的檔（本機未 commit 的改動也算進去）。
git ls-files -co --exclude-standard -z | (cd "$root" && tar --null -T - -cf -) | (cd "$tmp" && tar -xf -) || { echo "建立暫存副本失敗" >&2; exit 1; }

probes=() expects=() targets=()
n=0 skipped=()
while IFS= read -r rule; do
  # 規則涵蓋的目錄（只看正向、路徑形式的樣式）
  while IFS= read -r dir; do
    [[ -d $dir ]] || continue
    imp=""
    while IFS=$'\t' read -r _ _ p; do
      d=$(pkg_dir "$p" "$dir"); [[ -n $d ]] && { imp="$mod/$d"; break; }
    done < <(awk -F'\t' -v r="$rule" '$1 == "D" && $2 == r' <<<"$tsv")
    [[ -n $imp ]] || { skipped+=("$rule 在 $dir（禁用的套件沒有這裡看得到的目錄）"); continue; }
    n=$((n + 1))
    # 頂層：外部測試套件（<套件>_test），不會和被禁套件形成循環
    pkg=$(grep -hm1 -E '^package [a-z0-9_]+$' "$dir"/*.go 2>/dev/null | head -n1 | awk '{print $2}')
    pkg=${pkg%_test}; [[ -n $pkg ]] && top="${pkg}_test" || top=zzdepguardprobe
    printf 'package %s\n\nimport _ "%s"\n' "$top" "$imp" >"$tmp/$dir/zz_depguard_probe${n}_test.go"
    probes+=("$dir/zz_depguard_probe${n}_test.go"); expects+=("$rule"); targets+=("./$dir")
    mkdir -p "$tmp/$dir/zzdepguardprobe$n"
    printf 'package zzdepguardprobe%s\n\nimport _ "%s"\n' "$n" "$imp" >"$tmp/$dir/zzdepguardprobe$n/probe_test.go"
    probes+=("$dir/zzdepguardprobe$n/probe_test.go"); expects+=("$rule"); targets+=("./$dir/zzdepguardprobe$n")
  done < <(awk -F'\t' -v r="$rule" '$1 == "F" && $2 == r { print $3 }' <<<"$tsv" |
    grep -E '^\*\*/[^*!$]+/(\*\*/)?\*(_test)?\.go$' | sed -E 's#^\*\*/##; s#/(\*\*/)?\*(_test)?\.go$##' | sort -u)
done < <(awk -F'\t' '$1 == "D" { print $2 }' <<<"$tsv" | sort -u)

((${#probes[@]})) || { echo "沒有任何可以放探針的規則（設定或目錄變了？）" >&2; exit 1; }
mapfile -t uniq_targets < <(printf '%s\n' "${targets[@]}" | sort -u)
lint=${GOLANGCI:-go tool -modfile=tools/go.mod golangci-lint}
out=$(cd "$tmp" && $lint run --enable-only depguard --max-issues-per-linter=0 --max-same-issues=0 "${uniq_targets[@]}" 2>&1)
for i in "${!probes[@]}"; do
  f=${probes[$i]} r=${expects[$i]}
  if ! grep -F "$f:" <<<"$out" | grep -q "(depguard)"; then
    echo "depguard 規則 $r 涵蓋的探針 $f 沒被任何 depguard 規則擋下"
    bad=1
  fi
done
for s in "${skipped[@]}"; do echo "略過：$s"; done
if ((bad)); then
  echo "lint 的輸出（前 40 行）："; head -n 40 <<<"$out"
  exit 1
fi
echo "depguard 探針：${#probes[@]} 個探針（$n 個目錄，頂層與子目錄各一）都被 depguard 擋下"
