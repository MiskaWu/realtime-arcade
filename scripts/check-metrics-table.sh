#!/usr/bin/env bash
# 憲法第 8 條：效能數字必附量測環境，README 的數字只來自專案租用的雲端機器。
# 1. 每份結果檔（games/<id>/perf/results/*.json）的 env 要有 instance_type（雲端機型）、os、go、commit、command 與時間；
#    commit 不得是 -dirty，且要存在於 git 歷史。
# 2. README 每款遊戲的指標表（<!-- metrics:<id>:begin/end --> 之間）「實測」欄只能是 TBD，或出現在該遊戲某份結果檔裡的數字；
#    有數字的列，「環境」欄要寫出那份結果檔的 instance_type。
# 用法：check-metrics-table.sh [README 路徑]；CHECK_ROOT 可指定 repo 根目錄（selftest 用）。
set -uo pipefail
root=${CHECK_ROOT:-$(cd "$(dirname "$0")/.." && pwd)}
cd "$root" || exit 1
readme=${1:-README.md}
bad=0 files=0 rows=0

shopt -s nullglob
for f in games/*/perf/results/*.json; do
  files=$((files + 1))
  missing=$(jq -r '.env as $e | ["instance_type", "os", "go", "commit", "command"] | map(select(($e[.] // "") == "")) | join("、")' "$f" 2>/dev/null) ||
    { echo "$f 不是合法的 JSON"; bad=1; continue; }
  has_time=$(jq -r '.env | (.started_at // .at // "") != ""' "$f")
  [[ -n "$missing" ]] && { echo "$f 的 env 缺：$missing（量測要在專案租用的雲端機器上跑，並記下機型）"; bad=1; }
  [[ "$has_time" == true ]] || { echo "$f 的 env 缺量測時間（started_at 或 at）"; bad=1; }
  commit=$(jq -r '.env.commit // ""' "$f")
  if [[ "$commit" == *-dirty ]]; then
    echo "$f 量的是未 commit 的程式（$commit），無法重現"; bad=1
  elif [[ -n "$commit" ]] && ! git cat-file -e "$commit^{commit}" 2>/dev/null; then
    echo "$f 的 commit $commit 不在 git 歷史裡"; bad=1
  fi
done

for id in $(grep -oE '^<!-- metrics:[a-z0-9-]+:begin -->$' "$readme" 2>/dev/null | sed -E 's/<!-- metrics:(.*):begin -->/\1/'); do
  table=$(awk -v b="<!-- metrics:$id:begin -->" -v e="<!-- metrics:$id:end -->" '$0 == e {exit} on && /^\|/ {print} $0 == b {on = 1}' "$readme")
  [[ -n "$table" ]] || { echo "$readme 的 $id 指標表是空的"; bad=1; continue; }
  results=(games/"$id"/perf/results/*.json)
  while IFS='|' read -r _ name _target measured env _; do
    rows=$((rows + 1))
    name=$(xargs <<<"$name"); measured=$(xargs <<<"$measured"); env=$(xargs <<<"$env")
    [[ "$measured" == "TBD" ]] && continue
    num=$(grep -oE '[0-9]+(\.[0-9]+)?' <<<"$measured" | head -n1)
    src=""
    if [[ -n "$num" ]]; then
      for f in "${results[@]}"; do grep -qF "$num" "$f" && { src=$f; break; }; done
    fi
    if [[ -z "$src" ]]; then
      echo "[$id] 指標「$name」的實測值 $measured 不在 games/$id/perf/results 的結果檔裡"; bad=1; continue
    fi
    it=$(jq -r '.env.instance_type // ""' "$src")
    if [[ -z "$it" || "$env" != *"$it"* ]]; then
      echo "[$id] 指標「$name」的環境欄要寫出結果檔 $src 的雲端機型（${it:-結果檔沒有}），目前是：${env:-空白}"; bad=1
    fi
  done < <(tail -n +3 <<<"$table")
done

((bad)) && exit 1
echo "效能數字：$files 份結果檔都有雲端機型與可重現的 commit；指標表 $rows 列，數字都有結果檔"
