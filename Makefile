# 指令說明見 AGENTS.md；驗證層見 docs/verification.md。
# 工具全部鎖在 repo：Go 工具在 tools/go.mod（go tool -modfile），前端用 corepack 的 pnpm（packageManager 鎖雜湊）
# 加 devEngines 的 Node，Python 用 uv，資料庫用 podman。這台電腦不需要全域安裝任何工具。
SHELL := bash
.SHELLFLAGS := -eu -o pipefail -c
.DEFAULT_GOAL := help

GO        ?= go
GOTOOL    := $(GO) tool -modfile=tools/go.mod
# actionlint 的 YAML 依賴與 tools/go.mod 其他工具衝突（編不過），獨立一個模組鎖版本。
ACTIONLINT := $(GO) tool -modfile=tools/actionlint/go.mod actionlint -shellcheck=scripts/shellcheck.sh
# gitleaks 同理獨立一個模組，升級不牽動其他工具（docs/references.md §4）。
GITLEAKS  := $(GO) tool -modfile=tools/gitleaks/go.mod gitleaks
PNPM      ?= corepack pnpm
UV        ?= uv
PODMAN    ?= podman
# 遊戲 = games/ 底下的目錄。沒指定 GAME：單款遊戲的目標用預設值，L0–L4 走訪全部遊戲；
# 指定 GAME=<id>：全部目標都只對那一款（也會傳給腳本）。每款遊戲的設定在 games/<id>/game.mk。
ifeq ($(origin GAME),undefined)
GAME      := memory-rush
GAMES     := $(patsubst games/%/,%,$(sort $(wildcard games/*/)))
else
GAMES     := $(GAME)
GAME_SET  := yes
export GAME
endif
GAME_DIR  := games/$(GAME)
WEB       := $(GAME_DIR)/web
PY_BOT    := $(GAME_DIR)/bots/python
# 本機服務與測試的埠號 = 各自的基準 + PORT_OFFSET；同時跑多份（多個 worktree）時各給不同位移。
PORT_OFFSET ?= 0
export PORT_OFFSET
include $(wildcard games/*/game.mk)
GO_PKGS   := ./...
FUZZTIME  ?= 30s
N         ?= 3
PKG       ?= ./$(GAME_DIR)/internal/sim

PG_IMAGE  := docker.io/library/postgres:18.7
PG_NAME   := memoryrush-pg$(if $(filter-out 0,$(PORT_OFFSET)),-$(PORT_OFFSET))
PG_PORT   ?= $(shell echo $$((55432 + $(PORT_OFFSET))))
export MR_DATABASE_URL ?= postgres://memoryrush:memoryrush@127.0.0.1:$(PG_PORT)/memoryrush?sslmode=disable
# CI（GitHub Actions 會設 CI=true）由 postgres 服務容器提供資料庫並自帶 MR_DATABASE_URL，不起 podman。
DB_DEPS   := $(if $(CI),,db-up)

##@ 一般
help: ## 列出所有目標
	@awk 'BEGIN{FS=":.*##"} /^##@/{printf "\n%s\n",substr($$0,5)} /^[a-zA-Z0-9_-]+:.*##/{printf "  %-18s %s\n",$$1,$$2}' $(MAKEFILE_LIST)

setup: ## 安裝工具鏈與依賴（版本見 docs/references.md）
	$(GO) mod download
	$(GO) mod download -modfile=tools/go.mod
	$(PNPM) install
	$(PNPM) -C $(WEB) exec playwright install chromium
	cd $(PY_BOT) && $(UV) sync
	$(GOTOOL) lefthook install

setup-ci: ## CI 用：安裝依賴（不裝 git hooks）
	$(GO) mod download
	$(GO) mod download -modfile=tools/go.mod
	$(GO) mod download -modfile=tools/actionlint/go.mod
	$(GO) mod download -modfile=tools/yq/go.mod # 檢查途中不下載；下載訊息也不會混進解析（lessons L-024）
	$(PNPM) install --frozen-lockfile

dev: db-up migrate ## 本機啟動 postgres + server + web（測試模式的預設密鑰；Vite 代理保留 Host，同源檢查會過）
	MR_TEST_MODE=1 $(GO) run ./$(GAME_DIR)/cmd/server & $(PNPM) -C $(WEB) dev; wait

bots: ## 開 N 個無頭 bot 進同一房（make bots N=3）
	$(GO) run ./$(GAME_DIR)/cmd/bot play --count $(N)

##@ 產生碼
gen-tables: gen-tables-$(GAME) ## 重產三角函數表與路徑檔（受保護檔，規則改變時才跑；內容在 games/<id>/game.mk）

# 根目錄的 buf.gen.yaml 產生全部協定的 Go；games/<id>/buf.gen.yaml 各自產生該款的 TS 與 Python。
proto: ## buf lint + 產生 Go，再逐款產生 TS/Python
	$(GOTOOL) buf lint
	$(GOTOOL) buf generate
	@for g in $(GAMES); do \
	  if [ -f games/$$g/buf.gen.yaml ]; then $(GOTOOL) buf generate --template games/$$g/buf.gen.yaml; fi; \
	done

sqlc: ## 產生資料庫查詢碼（有 sqlc.yaml 的遊戲）
	@for g in $(GAMES); do \
	  if [ -f games/$$g/sqlc.yaml ]; then $(GOTOOL) sqlc generate -f games/$$g/sqlc.yaml; fi; \
	done

gen-check: proto sqlc ## 產生碼漂移檢查
	git diff --exit-code -- gen/ 'games/*/internal/gen/' 'games/*/web/src/gen/' 'games/*/bots/python/gen/'

gen-lint: ## 依 games/* 重產 .golangci.yml 的逐款 depguard 規則
	scripts/gen-golangci.sh

# buf breaking 的基準（憲法第 4 條）：一律是 origin/main，不是本地 main。CI 的 checkout 沒有本地 main，
# 舊寫法找不到就略過，等於 CI 從來沒比過。CI 上找不到 origin/main 直接失敗；本機沒有就提示先 git fetch。
PROTO_BASE ?= refs/remotes/origin/main
proto-check: ## buf lint / format / breaking（基準 origin/main）
	$(GOTOOL) buf lint
	$(GOTOOL) buf format -d --exit-code
	@if ! git rev-parse --verify -q $(PROTO_BASE) >/dev/null; then \
	  if [ "$${CI:-}" = true ]; then echo "找不到 $(PROTO_BASE)，buf breaking 無法比對（checkout 要 fetch-depth: 0）"; exit 1; fi; \
	  echo "本機沒有 $(PROTO_BASE)，略過 buf breaking；先 git fetch origin"; \
	elif ! git cat-file -e $(PROTO_BASE):proto 2>/dev/null; then echo "$(PROTO_BASE) 上還沒有 proto，略過 buf breaking"; \
	else $(GOTOOL) buf breaking --against '.git#ref=$(PROTO_BASE)'; fi

##@ 格式與靜態檢查（L0）
# Go 的格式化走 golangci-lint fmt，套用 .golangci.yml 的 gofumpt（含 extra 規則）與 gci，各處結果一致。
fmt: ## 格式化全部
	$(GOTOOL) golangci-lint fmt ./...
	@for g in $(GAMES); do \
	  if [ -f games/$$g/web/package.json ]; then $(PNPM) -C games/$$g/web exec prettier --write .; fi; \
	done
	$(GOTOOL) buf format -w

fmt-check: ## 格式檢查（不改檔）
	$(GOTOOL) golangci-lint fmt --diff ./...
	@for g in $(GAMES); do \
	  if [ -f games/$$g/web/package.json ]; then $(PNPM) -C games/$$g/web exec prettier --check .; fi; \
	done

lint-go: ## golangci-lint
	$(GOTOOL) golangci-lint run $(GO_PKGS)

lint-sim: ## sim 純度補充檢查
	scripts/check-sim-purity.sh

staticcheck: ## staticcheck 全檢查集
	$(GOTOOL) staticcheck -checks all,-ST1000,-ST1003 $(GO_PKGS)

vuln: ## govulncheck
	$(GOTOOL) govulncheck $(GO_PKGS)

lint-games: ## 逐款 depguard 規則與 games/* 同步（改了 games/ 的目錄要先 make gen-lint）
	scripts/gen-golangci.sh --check

lint-web: ## tsc + eslint + dependency-cruiser + knip（有前端的遊戲）
	@for g in $(GAMES); do \
	  if [ -f games/$$g/web/package.json ]; then \
	    $(PNPM) -C games/$$g/web typecheck && $(PNPM) -C games/$$g/web lint && \
	    $(PNPM) -C games/$$g/web depcheck && $(PNPM) -C games/$$g/web knip; \
	  fi; \
	done

lint-py: ## ruff（有 Python bot 的遊戲）
	@for g in $(GAMES); do \
	  if [ -f games/$$g/bots/python/pyproject.toml ]; then \
	    (cd games/$$g/bots/python && $(UV) run ruff check . && $(UV) run ruff format --check .); \
	  fi; \
	done

lint-ci: ## actionlint 與 workflow 的 shell 規則（GitHub Actions 工作流程）
	$(ACTIONLINT)
	scripts/check-workflow-shell.sh

check-versions: ## 釘選版本與 docs/references.md 一致
	scripts/check-versions.sh

check-no-payment: ## 憲法第 12 條：依賴與鎖檔不得出現金流或廣告變現 SDK
	scripts/check-no-payment.sh

test-scripts: ## repo 層腳本的回歸測試：scripts/*.test.sh 全部跑（新增的自動納入），每支在誘餌 repo 裡跑，確認不碰工作中的 repo
# 執行器自己的測試先在執行器外直接跑：執行器把失敗吞掉時，經由它跑的結果也會一起被吞（lessons L-020）。
# 兩支都跑完才判定，執行器的測試紅了，其他腳本測試的結果也要看得到（lessons L-014）；
# 配方在 bash -e 底下跑，所以用 `|| 變數=$$?` 接住失敗，不能寫成 `指令; 變數=$$?`。
	a=0; scripts/run-script-tests.test.sh || a=$$?; b=0; scripts/run-script-tests.sh || b=$$?; exit $$((a || b))

check-docs: ## 文件與程式一致：lessons 的強制手段、指標表、文件提到的測試名
	scripts/check-lessons.sh
	scripts/check-metrics-table.sh
	scripts/check-doc-tests.sh

check-governance: ## 憲法第 12、14 條與自主決策：每款遊戲的門檻、不碰現金、裁決紀錄格式
	scripts/check-game-conformance.sh
	scripts/check-no-cashout.sh
	scripts/check-decisions.sh

check-public: ## 憲法第 15 條：識別資訊樣式掃描、workflow 不用長效金鑰；第 10 條：review-passed 只能由審查 workflow 產生
	scripts/check-public-patterns.sh
	scripts/check-workflow-secrets.sh
	scripts/check-review-check.sh

check-secrets-history: ## 憲法第 15 條：gitleaks 掃全部 git 歷史（設定 .gitleaks.toml）
	$(GITLEAKS) git --log-opts="--all" --redact --no-banner --exit-code 1 -c .gitleaks.toml .

web-build-check: ## 正式建置：不含 test hook、首次載入 JS 不超過預算（有前端的遊戲）
	@for g in $(GAMES); do \
	  if [ -f games/$$g/web/package.json ]; then \
	    $(PNPM) -C games/$$g/web build && scripts/check-dist.sh games/$$g/web/dist && \
	    $(PNPM) -C games/$$g/web exec node ../../../scripts/check-bundle-size.mjs dist; \
	  fi; \
	done

##@ 驗證金字塔（L0–L4 對 games/* 全部執行；GAME=<id> 縮小到一款）
verify-fast: ## L0 子集 + 受影響套件單元測試（< 60 秒，收工前必跑）
	scripts/verify-fast.sh

verify-l0: fmt-check lint-go lint-games lint-sim vuln lint-web lint-py lint-ci proto-check check-versions check-no-payment check-docs test-scripts check-governance check-public check-secrets-history web-build-check ## 全部靜態檢查

verify-l1: test-py ## sim 單元與性質測試（-race）+ 前端與 Python bot 單元測試
	@for g in $(GAMES); do \
	  echo "== L1 $$g"; \
	  if [ -d games/$$g/internal/sim ]; then \
	    $(GO) test -race -count=1 ./games/$$g/internal/sim/... && \
	    $(GO) test -race -count=20 -run 'TestDeterminism' ./games/$$g/internal/sim/; \
	  fi; \
	  if [ -d games/$$g/internal/botai ]; then $(GO) test -race -count=1 ./games/$$g/internal/botai/...; fi; \
	  if [ -f games/$$g/web/package.json ]; then $(PNPM) -C games/$$g/web exec vitest run; fi; \
	done

test-py: ## Python bot 單元測試（有 Python bot 的遊戲）
	@for g in $(GAMES); do \
	  if [ -f games/$$g/bots/python/pyproject.toml ]; then (cd games/$$g/bots/python && $(UV) run pytest -q); fi; \
	done

fuzz: fuzz-$(GAME) ## fuzz（FUZZTIME=30s；內容在 games/<id>/game.mk）

verify-l2: ## 黃金重播（有黃金檔的遊戲；新遊戲用 make golden-init GAME=<id> 建立）
	@for g in $(GAMES); do \
	  if ls games/$$g/testdata/golden/*.replay.pb >/dev/null 2>&1; then \
	    $(GO) run ./games/$$g/cmd/replay verify games/$$g/testdata/golden/*.replay.pb; \
	  else echo "$$g：沒有黃金重播，略過 L2"; fi; \
	done

verify-l3: $(DB_DEPS) ## 進程內整合（-race、synctest、洩漏；本機用 podman 的 postgres）
	$(GO) test -race -count=1 -tags=integration $(GO_PKGS)

verify-l4: ## Playwright 四瀏覽器同房（自己起 server；記憶體儲存；有 playwright.config.ts 的遊戲）
	@for g in $(GAMES); do \
	  if [ -f games/$$g/web/playwright.config.ts ]; then \
	    $(GO) build -o bin/server ./games/$$g/cmd/server && \
	    VITE_TEST_HOOK=1 $(PNPM) -C games/$$g/web build --outDir dist-test && \
	    MR_DATABASE_URL= $(PNPM) -C games/$$g/web exec playwright test; \
	  else echo "$$g：沒有 Playwright 設定，略過 L4"; fi; \
	done

verify: verify-l0 verify-l1 verify-l2 verify-l3 verify-l4 ## L0–L4（合併門檻）

verify-l5: $(DB_DEPS) migrate ## 壓測與 profile，輸出 games/memory-rush/perf/results/*.json（DURATION、STEP_ROOMS、STEP_EVERY 可調）
	scripts/loadtest.sh

verify-l6: ## 部署後冒煙（保留，部署後啟用）
	@echo "L6 尚未啟用：見 docs/verification.md §L6" && exit 1

bot-py: ## Python bot 跨語言冒煙（自己起 server，兩個 Python bot 打完一局）
	PY_BOT_MODULE=$(PY_MODULE_$(GAME)) scripts/bot-py-smoke.sh

##@ 效能
bench: ## benchmark + profile（PKG=./games/memory-rush/internal/sim）
	mkdir -p $(GAME_DIR)/perf/profiles
	$(GO) test -run='^$$' -bench=. -benchmem -cpuprofile $(GAME_DIR)/perf/profiles/cpu.out -memprofile $(GAME_DIR)/perf/profiles/mem.out $(PKG)

readme-shots: ## 四個瀏覽器打一局，截 README 用的遊戲中與驗牌畫面到 games/memory-rush/docs/images/
	$(GO) build -o bin/server ./$(GAME_DIR)/cmd/server
	VITE_TEST_HOOK=1 $(PNPM) -C $(WEB) build --outDir dist-test
	MR_DATABASE_URL= $(PNPM) -C $(WEB) exec playwright test -c playwright.readme.config.ts

bench-report: ## sim.Step 耗時與配置、首次載入 JS 大小，存 games/memory-rush/perf/results/bench-*.json（COUNT 可調）
	scripts/bench-report.sh

perf-report: ## 由 games/memory-rush/perf/results 更新 README 指標表
	scripts/perf-report.sh

explain: db-up ## 假資料上的 EXPLAIN (ANALYZE, BUFFERS)，存 games/memory-rush/perf/explain/（DAYS、MATCHES_PER_DAY、PLAYERS 可調）
	scripts/explain.sh

##@ 資料庫（podman）
db-up: ## 啟動本機 postgres 容器（已在跑就略過）
	@if ! $(PODMAN) container exists $(PG_NAME); then \
	  $(PODMAN) run -d --name $(PG_NAME) -p 127.0.0.1:$(PG_PORT):5432 \
	    -e POSTGRES_USER=memoryrush -e POSTGRES_PASSWORD=memoryrush -e POSTGRES_DB=memoryrush \
	    $(PG_IMAGE) >/dev/null; \
	elif [[ "$$($(PODMAN) inspect -f '{{.State.Running}}' $(PG_NAME))" != true ]]; then \
	  $(PODMAN) start $(PG_NAME) >/dev/null; \
	fi
	@for i in $$(seq 1 60); do \
	  if $(PODMAN) exec $(PG_NAME) pg_isready -U memoryrush -d memoryrush -q; then exit 0; fi; sleep 0.5; \
	done; echo "postgres 30 秒內沒有就緒"; exit 1

db-down: ## 停掉並移除本機 postgres 容器
	-$(PODMAN) rm -f $(PG_NAME)

migrate: ## goose up
	$(GOTOOL) goose -dir $(GAME_DIR)/db/migrations postgres "$$MR_DATABASE_URL" up

migrate-check: ## up → down-to 0 → up 可重複
	$(GOTOOL) goose -dir $(GAME_DIR)/db/migrations postgres "$$MR_DATABASE_URL" up
	$(GOTOOL) goose -dir $(GAME_DIR)/db/migrations postgres "$$MR_DATABASE_URL" down-to 0
	$(GOTOOL) goose -dir $(GAME_DIR)/db/migrations postgres "$$MR_DATABASE_URL" up

##@ 黃金重播
golden-update: ## 重產黃金重播（規則改變時才用，PR 需說明）
	$(GO) run ./$(GAME_DIR)/cmd/replay record --out $(GAME_DIR)/testdata/golden

golden-init: ## 第一次建立黃金重播（GAME=<id>；已有黃金檔就拒絕，覆寫要用 golden-update）
	scripts/golden-init.sh "$(if $(GAME_SET),$(GAME))"

##@ 新增遊戲
test-scaffold: ## 腳手架自測（暫時產生空遊戲，確認 lint 會擋違規 import，結束後清除）
	scripts/test-scaffold.sh

new-game: ## 產生空遊戲骨架（make new-game ID=<id> KIND=<realtime|request|table>）
	scripts/new-game.sh "$(ID)" "$(KIND)"

.PHONY: $(shell awk -F: '/^[a-zA-Z0-9_-]+:/{print $$1}' $(MAKEFILE_LIST))
