#!/usr/bin/env bash
# make verify-fast：L0 快速子集 + 受影響套件的單元測試（docs/verification.md），目標 < 60 秒。
# 每一步自己檢查結束碼；全部通過時最後一行印「verify-fast：全部通過」。
# 走訪 games/*：每款遊戲的前端與 Python bot 各自判斷有沒有變更（GAME=<id> 縮小）。
set -uo pipefail
cd "$(dirname "$0")/.." || exit 1
source scripts/lib/games.sh
GOTOOL=(go tool -modfile=tools/go.mod)
# 陣列另取名字：寫成 read -a PNPM 會把環境變數 PNPM 變成陣列，bash 不匯出陣列，
# 下面再呼叫的 make（腳本測試）就拿不到使用者設的 PNPM，退回 corepack。
read -r -a pnpm_cmd <<<"${PNPM:-corepack pnpm}"
fail=0

step() {
  local name=$1; shift
  local start=$SECONDS out
  if out=$("$@" 2>&1); then
    # 略過要看得到原因（pr-check.sh 印「略過 <檢查>：<原因>」），不能和通過混在一起。
    local skipped
    skipped=$(grep -m1 '^略過 ' <<<"$out" || true)
    if [[ -n $skipped ]]; then
      echo "略過  $name：${skipped#*：}"
    else
      echo "通過  $name（$((SECONDS - start)) 秒）"
    fi
  else
    echo "失敗  $name（$((SECONDS - start)) 秒）"
    echo "$out" | tail -n 40
    fail=1
  fi
}

# 變更範圍：相對 origin/main 的提交 + 未提交 + 未追蹤（基準見 scripts/verify-base.sh）。
base=$(scripts/verify-base.sh)
changed=$({ git diff --name-only "$base" -- 2>/dev/null; git ls-files --others --exclude-standard; } | sort -u)
go_changed=$(grep -E '\.go$' <<<"$changed" | grep -vE '^(gen|games/[^/]+/internal/gen)/' || true)
sim_changed=$(grep -E '^(games/[^/]+/(internal/sim|shared)|platform/fairness)/' <<<"$changed" || true) # platform/fairness 被各款 sim import，純度同 sim
ci_changed=$(grep -E '^\.github/workflows/' <<<"$changed" || true)
scripts_changed=$(grep -E '^(scripts/|Makefile$)' <<<"$changed" || true)

existing_go=()
while IFS= read -r f; do [[ -n "$f" && -f "$f" ]] && existing_go+=("$f"); done <<<"$go_changed"

gofmt_check() { "${GOTOOL[@]}" golangci-lint fmt --diff "${existing_go[@]}"; }

# 受影響套件 = 有變更檔的套件，加上依賴它們的套件。
affected_pkgs() {
  local dirs pkgs s
  dirs=$(for f in "${existing_go[@]}"; do dirname "$f"; done | sort -u)
  for s in $(grep -oE '^games/[^/]+/internal/sim' <<<"$sim_changed" | sort -u); do dirs+=$'\n'"$s"; done
  pkgs=$(for d in $dirs; do [[ -d "$d" ]] && go list "./$d" 2>/dev/null; done | sort -u)
  [[ -z "$pkgs" ]] && return 0
  go list -f '{{.ImportPath}} {{join .Deps " "}}' ./... | awk -v want="$(tr '\n' ' ' <<<"$pkgs")" '
    BEGIN { n = split(want, w, " "); for (i = 1; i <= n; i++) if (w[i] != "") set[w[i]] = 1 }
    { hit = ($1 in set); for (i = 2; i <= NF && !hit; i++) if ($i in set) hit = 1; if (hit) print $1 }'
}

if [[ -f go.mod ]]; then
  if ((${#existing_go[@]})); then step "格式（變更檔）" gofmt_check; fi
  # 帶 integration tag：L3 的整合測試檔（//go:build integration）也要編得過；不帶 tag 的檔案照樣包含在內。
  step "go vet -tags=integration ./..." go vet -tags=integration ./...
  if ((${#existing_go[@]})) || [[ -n "$sim_changed" ]]; then
    mapfile -t pkgs < <(affected_pkgs)
    if ((${#pkgs[@]})); then
      # golangci-lint 收的是目錄，不是匯入路徑（github.com/MiskaWu/realtime-arcade/x → ./x），否則每個套件都報「directory not found」。
      mod=$(go list -m)
      dirs=("${pkgs[@]/#"$mod"\//./}")
      for i in "${!dirs[@]}"; do [[ "${dirs[$i]}" == "$mod" ]] && dirs[i]=.; done
      step "golangci-lint --fast-only（受影響套件）" "${GOTOOL[@]}" golangci-lint run --fast-only "${dirs[@]}"
      step "go test -short（${#pkgs[@]} 個受影響套件）" go test -short -count=1 "${pkgs[@]}"
    fi
  fi
  if [[ -n "$sim_changed" ]]; then step "sim 純度" scripts/check-sim-purity.sh; fi
fi

ids_out=$(list_games) || exit 1
mapfile -t ids <<<"$ids_out"
for id in "${ids[@]}"; do
  web="games/$id/web"
  web_changed=$(grep -E "^(package\.json|pnpm-(lock|workspace)\.yaml)\$|^$web/" <<<"$changed" | grep -vE "^$web/src/gen/" || true)
  if [[ -n "$web_changed" && -d "$web/node_modules" ]]; then
    step "$id：tsc --noEmit" "${pnpm_cmd[@]}" -C "$web" typecheck
    mapfile -t rel < <(grep -E '\.ts$' <<<"$web_changed" | sed "s|^$web/||" | while read -r f; do [[ -f "$web/$f" ]] && echo "$f"; done)
    if ((${#rel[@]})); then
      step "$id：vitest related（${#rel[@]} 個變更檔）" "${pnpm_cmd[@]}" -C "$web" exec vitest related --run --passWithNoTests "${rel[@]}"
    fi
  fi
  py="games/$id/bots/python"
  py_changed=$(grep -E "^$py/" <<<"$changed" | grep -vE "^$py/gen/" || true)
  if [[ -n "$py_changed" ]] && command -v uv >/dev/null; then
    step "$id：ruff（Python bot）" bash -c "cd $py && uv run ruff check . && uv run ruff format --check ."
    step "$id：pytest（Python bot）" bash -c "cd $py && uv run pytest -q"
  fi
done

# 共用的前端測試工具（tools/<名稱>/package.json：netsim、uicheck）：有變更就跑型別檢查與單元測試（瀏覽器自測在 L4）
for pkg in tools/*/package.json; do
  [[ -f "$pkg" ]] || continue
  dir=${pkg%/package.json}
  tool_changed=$(grep -E "^(package\.json|pnpm-(lock|workspace)\.yaml)\$|^$dir/" <<<"$changed" || true)
  if [[ -n "$tool_changed" && -d "$dir/node_modules" ]]; then
    step "$dir：tsc --noEmit" "${pnpm_cmd[@]}" -C "$dir" typecheck
    step "$dir：vitest" "${pnpm_cmd[@]}" -C "$dir" exec vitest run
  fi
done

if [[ -n "$ci_changed" ]]; then
  step "actionlint" go tool -modfile=tools/actionlint/go.mod actionlint -shellcheck=scripts/shellcheck.sh
  step "workflow shell（帶 pipefail 的 bash）" scripts/check-workflow-shell.sh
  step "workflow 觸發與雲端身分" scripts/check-workflow-triggers.sh
fi

if [[ -n "$scripts_changed" ]]; then
  step "腳本測試" "${MAKE:-make}" -s test-scripts
fi

# CI 只在 PR 跑、只需要 git 的兩項（lessons L-028）：和 verify-l0、CI 同一個 make 目標，每次都跑（各不到一秒）。
# 在 main 上、沒有 origin/main、或分支還沒有 commit（只有提交訊息）時略過並印原因。
step "憲法第 5 條：動到 sim 要附測試" "${MAKE:-make}" -s check-sim-tests
step "憲法第 11、15 條：提交訊息與作者信箱" "${MAKE:-make}" -s check-commit-msgs

if ((fail)); then
  echo "verify-fast：有失敗"
  exit 1
fi
echo "verify-fast：全部通過"
