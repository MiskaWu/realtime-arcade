#!/usr/bin/env bash
# 憲法第 9 條：設定檔裡釘選的版本必須等於 docs/references.md 登記的版本。
# 每一列：references 的列名（表格第一欄開頭）｜取第幾個版本號｜實際版本的來源。
set -uo pipefail
cd "$(dirname "$0")/.." || exit 1
source scripts/lib/games.sh
# 工具鏈釘選是全 repo 共用的：以預設遊戲的 web 套件為準，不隨 GAME 變動。
G=$DEFAULT_GAME
REF=${MR_REFERENCES:-docs/references.md}
# 部署映像與映像 workflow（測試用副本蓋過去：scripts/check-versions.test.sh）
DOCKERFILE=${MR_DOCKERFILE:-Dockerfile}
IMAGE_WF=${MR_IMAGE_WORKFLOW:-.github/workflows/image.yml}
RELEASE_WF=${MR_RELEASE_WORKFLOW:-.github/workflows/release.yml}
bad=0 n=0

expected() { # $1 = 列名開頭，$2 = 第幾個版本號（1 起算）
  local row
  row=$(grep -F "| $1" "$REF" | head -n1 | cut -d'|' -f3)
  grep -oE '[0-9]+\.[0-9]+(\.[0-9]+)?' <<<"$row" | sed -n "${2}p"
}
gomod() { awk -v m="$2" '$1 == m && $2 ~ /^v/ { sub(/^v/, "", $2); print $2; exit }' "$1"; }
npm_ver() { jq -r --arg p "$1" '(.dependencies[$p] // .devDependencies[$p] // "") | sub("^npm:[^@]+@"; "") | sub("^npm:@[^@]+@"; "")' games/$G/web/package.json; }
pyproj() { [[ -f games/$G/bots/python/pyproject.toml ]] && grep -oE "\"$1==[0-9.]+" games/$G/bots/python/pyproject.toml | sed -E 's/.*==//'; }
# 檔案在就一定要讀得到：改了寫法讀不到時給「讀不到」，不落進「設定檔還沒有」的略過
need() { [[ -f "$1" ]] || return 0; if [[ -n "$2" ]]; then echo "$2"; else echo "讀不到（$1）"; fi; }
# Dockerfile 的基底映像 ARG：取映像名稱後面 tag 的版本號；後面接 -slim 或 @sha256: 摘要都不影響
image_ver() { need "$DOCKERFILE" "$(sed -nE "s#^ARG $1=[^ ]*/$2:([0-9]+(\.[0-9]+)*).*#\1#p" "$DOCKERFILE" | head -n1)"; }
wf_env() { need "$IMAGE_WF" "$(grep -oE "^  $1: \"[0-9.]+\"" "$IMAGE_WF" | grep -oE '[0-9.]+')"; }

check() { # $1 列名 $2 第幾個 $3 說明 $4 實際值
  local want got=$4
  want=$(expected "$1" "$2")
  n=$((n + 1))
  if [[ -z "$want" ]]; then echo "references.md 找不到「$1」的版本"; bad=1; return; fi
  if [[ -z "$got" ]]; then
    echo "略過  $3：設定檔還沒有（references $want）"; return
  fi
  if [[ "$want" != "$got" ]]; then echo "不一致  $3：設定檔 $got，references $want"; bad=1; fi
}

check "Go |" 1 "go.mod 的 go" "$(awk '$1=="go"{print $2; exit}' go.mod)"
check "Go |" 1 "tools/go.mod 的 go" "$(awk '$1=="go"{print $2; exit}' tools/go.mod)"
check "Go |" 1 "CI GO_VERSION" "$(grep -oE 'GO_VERSION: "[0-9.]+"' .github/workflows/ci.yml | grep -oE '[0-9.]+')"
check "golangci-lint |" 1 "golangci-lint" "$(gomod tools/go.mod github.com/golangci/golangci-lint/v2)"
check "sqlc |" 1 "sqlc" "$(gomod tools/go.mod github.com/sqlc-dev/sqlc)"
check "goose" 1 "goose" "$(gomod tools/go.mod github.com/pressly/goose/v3)"
check "gofumpt |" 1 "gofumpt" "$(gomod tools/go.mod mvdan.cc/gofumpt)"
check "staticcheck" 1 "staticcheck" "$(gomod tools/go.mod honnef.co/go/tools)"
check "govulncheck" 1 "govulncheck" "$(gomod tools/go.mod golang.org/x/vuln)"
check "lefthook |" 1 "lefthook" "$(gomod tools/go.mod github.com/evilmartians/lefthook/v2)"
check "buf CLI |" 1 "buf" "$(gomod tools/go.mod github.com/bufbuild/buf)"
check "github.com/coder/websocket |" 1 "coder/websocket" "$(gomod go.mod github.com/coder/websocket)"
check "github.com/jackc/pgx/v5 |" 1 "pgx" "$(gomod go.mod github.com/jackc/pgx/v5)"
check "github.com/jackc/pgx/v5 |" 1 "tools/go.mod 的 pgx（遷移工具 goose 的驅動）" "$(gomod tools/go.mod github.com/jackc/pgx/v5)"
check "github.com/prometheus/client_golang |" 1 "client_golang" "$(gomod go.mod github.com/prometheus/client_golang)"
check "go.yaml.in/yaml/v3 |" 1 "yaml（老虎機的款式資料）" "$(gomod go.mod go.yaml.in/yaml/v3)"
check "google.golang.org/protobuf |" 1 "Go protobuf 執行期" "$(gomod go.mod google.golang.org/protobuf)"
check "PostgreSQL |" 1 "postgres 映像" "$(grep -oE 'postgres:[0-9.]+' Makefile | head -n1 | cut -d: -f2)"
check "Node.js |" 1 "devEngines.runtime" "$(jq -r '.devEngines.runtime.version' games/$G/web/package.json)"
check "Node.js |" 1 "CI NODE_VERSION" "$(grep -oE 'NODE_VERSION: "[0-9.]+"' .github/workflows/ci.yml | grep -oE '[0-9.]+')"
check "Go |" 1 "Dockerfile 的 golang 映像" "$(image_ver GO_IMAGE golang)"
check "Node.js |" 1 "Dockerfile 的 node 映像" "$(image_ver NODE_IMAGE node)"
check "Go |" 1 "image.yml GO_VERSION" "$(wf_env GO_VERSION)"
check "Node.js |" 1 "image.yml NODE_VERSION" "$(wf_env NODE_VERSION)"
check "actionlint |" 1 "actionlint" "$(gomod tools/actionlint/go.mod github.com/rhysd/actionlint)"
check "Go |" 1 "tools/actionlint/go.mod 的 go" "$(awk '$1=="go"{print $2; exit}' tools/actionlint/go.mod)"
check "shellcheck |" 1 "shellcheck（actionlint 用）" "$(grep -oE '^SHELLCHECK_PY=[0-9.]+' scripts/shellcheck.sh | cut -d= -f2 | cut -d. -f1-3)"
check "yq |" 1 "yq（workflow 檢查用）" "$(gomod tools/yq/go.mod github.com/mikefarah/yq/v4)"
check "Go |" 1 "tools/yq/go.mod 的 go" "$(awk '$1=="go"{print $2; exit}' tools/yq/go.mod)"
check "gitleaks |" 1 "gitleaks" "$(gomod tools/gitleaks/go.mod github.com/zricethezav/gitleaks/v8)"
check "Go |" 1 "tools/gitleaks/go.mod 的 go" "$(awk '$1=="go"{print $2; exit}' tools/gitleaks/go.mod)"
check "Helm |" 1 "helm（deploy/helm 用）" "$(gomod tools/k8s/go.mod helm.sh/helm/v4)"
check "kind |" 1 "kind（deploy/helm 本機演練用）" "$(gomod tools/k8s/go.mod sigs.k8s.io/kind)"
check "Go |" 1 "tools/k8s/go.mod 的 go" "$(awk '$1=="go"{print $2; exit}' tools/k8s/go.mod)"
check "pnpm |" 1 "packageManager" "$(jq -r '.packageManager' package.json | sed -E 's/^pnpm@([0-9.]+).*/\1/')"
check "TypeScript（原生版" 1 "typescript-native" "$(npm_ver typescript-native)"
check "TypeScript（JS 版" 2 "typescript（6.x）" "$(npm_ver typescript)"
check "typescript-eslint |" 1 "typescript-eslint" "$(npm_ver typescript-eslint)"
check "ESLint |" 1 "eslint" "$(npm_ver eslint)"
check "@eslint/js |" 1 "@eslint/js" "$(npm_ver @eslint/js)"
check "@eslint-community/eslint-plugin-eslint-comments |" 1 "eslint-comments" "$(npm_ver @eslint-community/eslint-plugin-eslint-comments)"
check "Prettier |" 1 "prettier" "$(npm_ver prettier)"
check "Vite |" 1 "vite" "$(npm_ver vite)"
check "PixiJS |" 1 "pixi.js" "$(npm_ver pixi.js)"
check "@bufbuild/protobuf" 1 "@bufbuild/protobuf" "$(npm_ver @bufbuild/protobuf)"
check "@bufbuild/protobuf" 1 "protoc-gen-es" "$(npm_ver @bufbuild/protoc-gen-es)"
check "Vitest |" 1 "vitest" "$(npm_ver vitest)"
check "@playwright/test |" 1 "@playwright/test" "$(npm_ver @playwright/test)"
check "dependency-cruiser |" 1 "dependency-cruiser" "$(npm_ver dependency-cruiser)"
check "fast-check |" 1 "fast-check" "$(npm_ver fast-check)"
check "knip |" 1 "knip" "$(npm_ver knip)"
check "@noble/hashes |" 1 "@noble/hashes" "$(npm_ver @noble/hashes)"
check "Python bot：protobuf" 1 "Python protobuf" "$(pyproj protobuf)"
check "Python bot：protobuf" 2 "Python websockets" "$(pyproj websockets)"
check "ruff / pytest" 1 "ruff" "$(pyproj ruff)"
check "ruff / pytest" 2 "pytest" "$(pyproj pytest)"

# 第三方 action 一律釘完整 commit SHA，後面註明 tag（engineering-defaults）。
unpinned=$(grep -nE '^\s*(- )?uses: ' .github/workflows/*.yml | grep -vE '@[0-9a-f]{40} # v[0-9]')
n=$((n + 1))
if [[ -n "$unpinned" ]]; then echo "沒釘 SHA 的 action："; echo "$unpinned"; bad=1; fi
# 每個釘住的 SHA 都要登記在 references（憲法第 9 條）：換版本時兩邊一起改。
while read -r sha; do
  n=$((n + 1))
  grep -qF "$sha" "$REF" || { echo "references.md 沒登記 action 的 SHA $sha"; bad=1; }
done < <(grep -ohE '@[0-9a-f]{40}' .github/workflows/*.yml | tr -d @ | sort -u)

# 部署用的映像一律釘摘要，摘要要登記在 references（憲法第 9 條；換版時兩邊一起改）。
# 範圍：Dockerfile 的基底映像，與部署線的 workflow（image.yml、release.yml）直接拉的映像；ci.yml 的服務映像不在這次範圍。
deploy_wfs=("$IMAGE_WF")
[[ -f "$RELEASE_WF" ]] && deploy_wfs+=("$RELEASE_WF")
if [[ -f "$DOCKERFILE" ]]; then
  n=$((n + 1))
  unpinned=$(grep -nE '^ARG [A-Z_]+_IMAGE=' "$DOCKERFILE" | grep -vE '@sha256:[0-9a-f]{64}$')
  if [[ -n "$unpinned" ]]; then echo "Dockerfile 的基底映像沒釘摘要："; echo "$unpinned"; bad=1; fi
fi
n=$((n + 1))
unpinned=$(grep -nE '(docker\.io|gcr\.io|ghcr\.io|quay\.io)/' "${deploy_wfs[@]}" 2>/dev/null |
  grep -vE '(docker\.io|gcr\.io|ghcr\.io|quay\.io)/[^[:space:]@]+@sha256:[0-9a-f]{64}')
if [[ -n "$unpinned" ]]; then echo "部署 workflow 裡沒釘摘要的映像："; echo "$unpinned"; bad=1; fi
while read -r digest; do
  n=$((n + 1))
  grep -qF "$digest" "$REF" || { echo "references.md 沒登記映像摘要 $digest"; bad=1; }
done < <(cat "$DOCKERFILE" "${deploy_wfs[@]}" 2>/dev/null | grep -oE 'sha256:[0-9a-f]{64}' | sort -u)

((bad)) && exit 1
echo "版本一致：檢查 $n 項"
