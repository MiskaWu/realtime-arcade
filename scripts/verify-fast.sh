#!/usr/bin/env bash
# make verify-fast：L0 快速子集 + 受影響套件的單元測試（docs/verification.md），目標 < 60 秒。
# 每一步自己檢查結束碼；全部通過時最後一行印「verify-fast：全部通過」。
set -uo pipefail
cd "$(dirname "$0")/.." || exit 1
GOTOOL=(go tool -modfile=tools/go.mod)
PNPM=(corepack pnpm)
fail=0

step() {
  local name=$1; shift
  local start=$SECONDS out
  if out=$("$@" 2>&1); then
    echo "通過  $name（$((SECONDS - start)) 秒）"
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
web_changed=$(grep -E '^(package\.json|pnpm-(lock|workspace)\.yaml)$|^games/memory-rush/web/' <<<"$changed" | grep -vE '^games/memory-rush/web/src/gen/' || true)
sim_changed=$(grep -E '^(games/memory-rush/internal/sim|games/memory-rush/shared)/' <<<"$changed" || true)
py_changed=$(grep -E '^games/memory-rush/bots/python/' <<<"$changed" | grep -vE '^games/memory-rush/bots/python/gen/' || true)
ci_changed=$(grep -E '^\.github/workflows/' <<<"$changed" || true)
scripts_changed=$(grep -E '^(scripts/|Makefile$)' <<<"$changed" || true)

existing_go=()
while IFS= read -r f; do [[ -n "$f" && -f "$f" ]] && existing_go+=("$f"); done <<<"$go_changed"

gofmt_check() { "${GOTOOL[@]}" golangci-lint fmt --diff "${existing_go[@]}"; }

# 受影響套件 = 有變更檔的套件，加上依賴它們的套件。
affected_pkgs() {
  local dirs pkgs
  dirs=$(for f in "${existing_go[@]}"; do dirname "$f"; done | sort -u)
  [[ -n "$sim_changed" ]] && dirs+=$'\n'games/memory-rush/internal/sim
  pkgs=$(for d in $dirs; do go list "./$d" 2>/dev/null; done | sort -u)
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

if [[ -n "$web_changed" && -d games/memory-rush/web/node_modules ]]; then
  step "tsc --noEmit" "${PNPM[@]}" -C games/memory-rush/web typecheck
  mapfile -t rel < <(grep -E '\.ts$' <<<"$web_changed" | sed 's|^games/memory-rush/web/||' | while read -r f; do [[ -f "games/memory-rush/web/$f" ]] && echo "$f"; done)
  if ((${#rel[@]})); then
    step "vitest related（${#rel[@]} 個變更檔）" "${PNPM[@]}" -C games/memory-rush/web exec vitest related --run --passWithNoTests "${rel[@]}"
  fi
fi

if [[ -n "$py_changed" ]] && command -v uv >/dev/null; then
  step "ruff（Python bot）" bash -c 'cd games/memory-rush/bots/python && uv run ruff check . && uv run ruff format --check .'
  step "pytest（Python bot）" bash -c 'cd games/memory-rush/bots/python && uv run pytest -q'
fi

if [[ -n "$ci_changed" ]]; then
  step "actionlint" go tool -modfile=tools/actionlint/go.mod actionlint -shellcheck=scripts/shellcheck.sh
  step "workflow shell（帶 pipefail 的 bash）" scripts/check-workflow-shell.sh
fi

if [[ -n "$scripts_changed" ]]; then
  step "腳本測試" "${MAKE:-make}" -s test-scripts
fi

if ((fail)); then
  echo "verify-fast：有失敗"
  exit 1
fi
echo "verify-fast：全部通過"
