# Makefile 草案。指令說明見 AGENTS.md；驗證層見 docs/verification.md。
# 「規劃中」：多數目標所依賴的程式與腳本會在 docs/roadmap.md 的 D1–D5 補上。
SHELL := bash
.SHELLFLAGS := -eu -o pipefail -c
.DEFAULT_GOAL := help

GO        ?= go
PNPM      ?= pnpm
WEB       := web
GO_PKGS   := ./...
FUZZTIME  ?= 30s
N         ?= 3
PKG       ?= ./internal/sim

##@ 一般
help: ## 列出所有目標
	@awk 'BEGIN{FS=":.*##"} /^##@/{printf "\n%s\n",substr($$0,5)} /^[a-zA-Z0-9_-]+:.*##/{printf "  %-18s %s\n",$$1,$$2}' $(MAKEFILE_LIST)

setup: ## 安裝工具鏈與依賴（版本見 docs/references.md）
	$(GO) mod download
	$(PNPM) -C $(WEB) install
	lefthook install

setup-ci: ## CI 用：安裝依賴（不裝 git hooks）
	$(GO) mod download
	$(PNPM) -C $(WEB) install --frozen-lockfile

dev: ## 本機啟動 postgres + server + web
	docker compose up -d postgres
	$(GO) run ./cmd/server & $(PNPM) -C $(WEB) dev; wait

bots: ## 開 N 個無頭 bot 進同一房（make bots N=3）
	$(GO) run ./cmd/bot play --count $(N)

##@ 產生碼
proto: ## buf lint + 產生 Go/TS/Python
	buf lint
	buf generate

sqlc: ## 產生資料庫查詢碼
	sqlc generate

gen-check: proto sqlc ## 產生碼漂移檢查
	git diff --exit-code -- gen/ $(WEB)/src/gen/ bots/python/gen/

proto-check: ## buf lint / format / breaking
	buf lint
	buf format -d --exit-code
	buf breaking --against '.git#branch=main'

##@ 格式與靜態檢查（L0）
fmt: ## 格式化全部
	gofumpt -w $$(git ls-files '*.go' | grep -v '^gen/')
	$(PNPM) -C $(WEB) exec prettier --write .
	buf format -w

fmt-check: ## 格式檢查（不改檔）
	test -z "$$(gofumpt -l $$(git ls-files '*.go' | grep -v '^gen/'))"
	$(PNPM) -C $(WEB) exec prettier --check .

lint-go: ## golangci-lint
	golangci-lint run $(GO_PKGS)

lint-sim: ## sim 純度補充檢查
	scripts/check-sim-purity.sh

staticcheck: ## staticcheck 全檢查集
	staticcheck -checks all $(GO_PKGS)

vuln: ## govulncheck
	govulncheck $(GO_PKGS)

lint-web: ## tsc + eslint + dependency-cruiser + knip
	$(PNPM) -C $(WEB) typecheck
	$(PNPM) -C $(WEB) lint
	$(PNPM) -C $(WEB) depcheck
	$(PNPM) -C $(WEB) knip

lint-py: ## ruff
	ruff check bots/python

check-versions: ## 釘選版本與 docs/references.md 一致
	scripts/check-versions.sh

web-build-check: ## 正式建置且不含 test hook
	$(PNPM) -C $(WEB) build
	scripts/check-dist.sh $(WEB)/dist

##@ 驗證金字塔
verify-fast: ## L0 子集 + 受影響套件單元測試（< 60 秒，收工前必跑）
	scripts/verify-fast.sh

verify-l0: fmt-check lint-go lint-sim vuln lint-web proto-check check-versions ## 全部靜態檢查

verify-l1: ## sim 單元與性質測試（-race）+ 前端單元測試
	$(GO) test -race -count=1 ./internal/sim/... ./internal/botai/...
	$(GO) test -race -count=20 -run 'TestDeterminism' ./internal/sim/...
	$(PNPM) -C $(WEB) exec vitest run

fuzz: ## fuzz（FUZZTIME=30s）
	$(GO) test -run='^$$' -fuzz=FuzzStep -fuzztime=$(FUZZTIME) ./internal/sim
	$(GO) test -run='^$$' -fuzz=FuzzDecodeClientMessage -fuzztime=$(FUZZTIME) ./internal/room

verify-l2: ## 黃金重播
	$(GO) run ./cmd/replay verify testdata/golden/*.replay.pb

verify-l3: ## 進程內整合（-race、synctest、洩漏）
	$(GO) test -race -count=1 -tags=integration ./internal/... ./cmd/...

verify-l4: ## Playwright 四瀏覽器同房
	VITE_TEST_HOOK=1 $(PNPM) -C $(WEB) build
	$(PNPM) -C $(WEB) exec playwright test

verify: verify-l0 verify-l1 verify-l2 verify-l3 verify-l4 ## L0–L4（合併門檻）

verify-l5: ## 壓測與 profile，輸出 perf/results/*.json
	$(GO) run ./cmd/bot loadtest --ramp --duration 5m --out perf/results

verify-l6: ## 部署後冒煙（保留，部署後啟用）
	@echo "L6 尚未啟用：見 docs/verification.md §L6" && exit 1

bot-py: ## Python bot 跨語言冒煙
	cd bots/python && python -m memoryrush_bot --assert-commit

##@ 效能
bench: ## benchmark + profile（PKG=./internal/sim）
	mkdir -p perf/profiles
	$(GO) test -run='^$$' -bench=. -benchmem -cpuprofile perf/profiles/cpu.out -memprofile perf/profiles/mem.out $(PKG)

perf-report: ## 由 perf/results 更新 README 指標表
	scripts/perf-report.sh

##@ 資料庫
migrate: ## goose up
	goose -dir db/migrations postgres "$$MR_DATABASE_URL" up

migrate-check: ## up → down-to 0 → up 可重複
	goose -dir db/migrations postgres "$$MR_DATABASE_URL" up
	goose -dir db/migrations postgres "$$MR_DATABASE_URL" down-to 0
	goose -dir db/migrations postgres "$$MR_DATABASE_URL" up

##@ 受保護（Claude Code 會先詢問）
golden-update: ## 重產黃金重播（規則改變時才用，PR 需說明）
	$(GO) run ./cmd/replay record --out testdata/golden

.PHONY: $(shell awk -F: '/^[a-zA-Z0-9_-]+:/{print $$1}' $(MAKEFILE_LIST))
