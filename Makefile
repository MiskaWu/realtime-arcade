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
# 遊戲 = games/ 底下的目錄。沒指定 GAME：單款遊戲的目標（dev、bots、fuzz…）用預設值，逐款的層走訪全部遊戲；
# 指定 GAME=<id>：單款目標與逐款的層都只對那一款（也會傳給腳本）。verify-l3、lint-go、vuln 跑 ./...，不受 GAME 影響。
# 每款遊戲的設定與能力宣告在 games/<id>/game.mk。
ifeq ($(origin GAME),undefined)
GAME      := memory-rush
GAMES     := $(patsubst games/%/,%,$(sort $(wildcard games/*/)))
else
$(if $(strip $(GAME)),,$(error GAME 不能是空值：要縮小到一款就寫 GAME=<id>，要全部就不要設 GAME；空值會讓每一層什麼都不跑卻回 0))
$(if $(wildcard games/$(GAME)/),,$(error 找不到遊戲 games/$(GAME)))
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
# 能力宣告：games/<id>/game.mk 的 CAPS_<id> 列出該款有哪些層：sim botai web py golden e2e sqlc buf server。
# server 不是驗證層，表示這款有可部署的伺服器（cmd/server/main.go）；映像與部署線依它選遊戲。
# 各層的遊戲清單由宣告算出，不用目錄是否存在去猜；沒有 game.mk 的遊戲（例如只有規格）沒有任何能力，各層都不走訪它。
# 下面這段用 override 賦值，蓋過 game.mk 對同名變數的 override。
override games_with = $(foreach g,$(GAMES),$(if $(filter $(1),$(CAPS_$(g))),$(g)))
override GAMES_sim    := $(call games_with,sim)
override GAMES_botai  := $(call games_with,botai)
override GAMES_web    := $(call games_with,web)
override GAMES_py     := $(call games_with,py)
override GAMES_golden := $(call games_with,golden)
override GAMES_e2e    := $(call games_with,e2e)
override GAMES_sqlc   := $(call games_with,sqlc)
override GAMES_buf    := $(call games_with,buf)
override GAMES_server := $(call games_with,server)
# 共用的前端測試工具（tools/<名稱>/package.json：netsim、uicheck）。不是遊戲，不受 GAME 影響；格式、lint、L1、L4 都會跑它們自己的檢查與測試。
override TOOLS_web    := $(patsubst tools/%/package.json,%,$(sort $(wildcard tools/*/package.json)))
# tools/ 底下的 Python 工具（有 pyproject.toml 的目錄）：ruff 與 pytest 經 lint-py、test-py 跑，不用逐一登記。
override TOOLS_py     := $(patsubst tools/%/pyproject.toml,%,$(sort $(wildcard tools/*/pyproject.toml)))
# 平台模組頁面的瀏覽器測試（platform/<模組>/e2e/package.json：gm）。不受 GAME 影響；格式、lint、L4 會跑它們，L4 先建該模組的服務（bin/<模組>-server）。
override PLATFORM_e2e := $(patsubst platform/%/e2e/package.json,%,$(sort $(wildcard platform/*/e2e/package.json)))
# 能力宣告的守門（追蹤單 #51；lessons L-031、L-035）：宣告要和目錄樹對得上，兩個方向都擋。
# 守門在每一次 make 解析時都跑，用的就是各層即將走訪的 GAMES_<能力>，不是另外模擬一次 include：
# 有標誌檔卻沒宣告，該層會被略過；宣告了卻沒有標誌檔，該層對空氣跑。看的是求值結果，不看 game.mk 的字面；擋不到的寫法見 lessons L-035。
# 認得的能力名稱（守門與 print-games 共用這一份）
override KNOWN_CAPS      := sim botai web py golden e2e sqlc buf server
# 同時宣告了清單裡每一項能力的遊戲（print-games 用）：要的能力扣掉該款宣告的，有剩就不算
override games_with_all = $(foreach g,$(GAMES),$(if $(filter-out $(CAPS_$(g)),$(1)),,$(g)))
override CAP_MARK_sim    := internal/sim
override CAP_MARK_botai  := internal/botai
override CAP_MARK_web    := web/package.json
override CAP_MARK_py     := bots/python/pyproject.toml
override CAP_MARK_golden := testdata/golden/*.replay.pb
override CAP_MARK_e2e    := web/playwright.config.ts
override CAP_MARK_sqlc   := sqlc.yaml
override CAP_MARK_buf    := buf.gen.yaml
override CAP_MARK_server := cmd/server/main.go
# 要核對的清單：GAME 來自命令列或環境變數時是那一款，否則是全部 games/*/。GAMES 和它不同就失敗；
# 沒指定 GAME 時，game.mk 只改或匯出 GAME、不動 GAMES，這裡看不出來（lessons L-035 的缺口）。
override caps_games := $(if $(filter command line environment,$(origin GAME)),$(GAME),$(patsubst games/%/,%,$(sort $(wildcard games/*/))))
override caps_problems := \
  $(if $(filter-out $(caps_games),$(GAMES))$(filter-out $(GAMES),$(caps_games)),GAMES 被 game.mk 改過（現在是「$(GAMES)」，應該是「$(caps_games)」）；) \
  $(foreach g,$(caps_games), \
    $(if $(wildcard games/$(g)/game.mk), \
      $(if $(filter undefined,$(origin CAPS_$(g))),[$(g)] games/$(g)/game.mk 沒有 CAPS_$(g) 這一行（沒有任何能力也要寫成空的）；) \
      $(foreach c,$(filter-out $(KNOWN_CAPS),$(CAPS_$(g))),[$(g)] CAPS_$(g) 有不認得的能力「$(c)」（可用：$(KNOWN_CAPS)）；), \
      $(if $(filter-out undefined,$(origin CAPS_$(g))),[$(g)] 沒有 games/$(g)/game.mk，但別款的 game.mk 設了 CAPS_$(g)（跨檔設定別款的能力）；)) \
    $(foreach c,$(KNOWN_CAPS), \
      $(if $(wildcard games/$(g)/$(CAP_MARK_$(c))), \
        $(if $(filter $(g),$(GAMES_$(c))),,[$(g)] 有 games/$(g)/$(CAP_MARK_$(c))，但 CAPS_$(g) 沒宣告 $(c)，該層會被略過、結束碼卻是 0（games/$(g)/game.mk 補上 $(c)）；), \
        $(if $(filter $(g),$(GAMES_$(c))),[$(g)] CAPS_$(g) 宣告了 $(c)，但找不到 games/$(g)/$(CAP_MARK_$(c))，該層會對空氣跑；))))
$(if $(strip $(caps_problems)),$(error 能力宣告不一致：$(caps_problems)))
.PHONY: caps-check
caps-check: # scripts/check-game-caps.sh 用：解析時守門已經跑過，走到這裡就是一致
	@echo "遊戲能力宣告：$(words $(caps_games)) 款都和目錄樹一致"
GO_PKGS   := ./...
# 工具模組（tools/go.mod 與 tools/*/go.mod）自動找，不靠清單：清單寫死時新加的工具模組都漏掉過（#94 資安審查）。
GO_TOOL_MODS := $(patsubst %/go.mod,%,$(sort $(wildcard tools/go.mod tools/*/go.mod)))
FUZZTIME  ?= 30s
N         ?= 3
PKG       ?= ./$(GAME_DIR)/internal/sim

PG_IMAGE  := docker.io/library/postgres:18.7
PG_NAME   := memoryrush-pg$(if $(filter-out 0,$(PORT_OFFSET)),-$(PORT_OFFSET))
export PG_NAME
PG_PORT   ?= $(shell echo $$((55432 + $(PORT_OFFSET))))
export MR_DATABASE_URL ?= postgres://memoryrush:memoryrush@127.0.0.1:$(PG_PORT)/memoryrush?sslmode=disable
# CI（GitHub Actions 會設 CI=true）由 postgres 服務容器提供資料庫並自帶 MR_DATABASE_URL，不起 podman。
DB_DEPS   := $(if $(CI),,db-up)

##@ 一般
help: ## 列出所有目標
	@awk 'BEGIN{FS=":.*##"} /^##@/{printf "\n%s\n",substr($$0,5)} /^[a-zA-Z0-9_-]+:.*##/{printf "  %-18s %s\n",$$1,$$2}' $(MAKEFILE_LIST)

print-games: ## 印出同時宣告了 CAPS 每一項能力的遊戲（空白分隔），例如 make -s print-games CAPS="server web"；映像與部署線依它選遊戲
	$(if $(strip $(CAPS)),,$(error 要給 CAPS，例如 make -s print-games CAPS=server))
	$(if $(filter-out $(KNOWN_CAPS),$(CAPS)),$(error 不認得的能力：$(filter-out $(KNOWN_CAPS),$(CAPS))（認得的：$(KNOWN_CAPS)）))
	@echo $(call games_with_all,$(CAPS))

setup: ## 安裝工具鏈與依賴（版本見 docs/references.md）
	$(GO) mod download
	$(GO) mod download -modfile=tools/go.mod
	$(PNPM) install
	$(PNPM) -C $(WEB) exec playwright install chromium
	cd $(PY_BOT) && $(UV) sync
	$(GOTOOL) lefthook install

setup-ci: setup-gate ## CI 用：安裝依賴（不裝 git hooks）
	$(GO) mod download
	$(GO) mod download -modfile=tools/go.mod
	$(GO) mod download -modfile=tools/actionlint/go.mod
	$(PNPM) install --frozen-lockfile

# 憲法閘門（ci.yml 的 gate）在任何 PR 的程式之前跑，所以只下載它要的兩個工具模組（go mod download 不執行模組的程式），
# 不裝 node 套件：pnpm install 會跑套件的安裝腳本（#114 P-21）。檢查途中不下載，下載訊息也不會混進解析（lessons L-024）。
setup-gate: ## CI 憲法閘門用：只下載 yq 與 gitleaks 的工具模組
	$(GO) mod download -modfile=tools/yq/go.mod
	$(GO) mod download -modfile=tools/gitleaks/go.mod

dev: db-up migrate ## 本機啟動 postgres + server + web（測試模式的預設密鑰；Vite 代理保留 Host，同源檢查會過）
	MR_TEST_MODE=1 $(GO) run ./$(GAME_DIR)/cmd/server & $(PNPM) -C $(WEB) dev; wait

bots: ## 開 N 個無頭 bot 進同一房（make bots N=3）
	$(GO) run ./$(GAME_DIR)/cmd/bot play --count $(N)

##@ 產生碼
gen-tables: gen-tables-$(GAME) ## 重產三角函數表與路徑檔（受保護檔，規則改變時才跑；內容在 games/<id>/game.mk）

# 根目錄的 buf.gen.yaml 產生全部協定的 Go；games/<id>/buf.gen.yaml 各自產生該款的 TS 與 Python。
proto: proto-go $(addprefix proto-gen-,$(GAMES_buf)) ## buf lint + 產生 Go，再逐款產生 TS/Python

proto-go:
	$(GOTOOL) buf lint
	$(GOTOOL) buf generate

proto-gen-%:
	$(GOTOOL) buf generate --template games/$*/buf.gen.yaml

sqlc: $(addprefix sqlc-,$(GAMES_sqlc)) ## 產生資料庫查詢碼（宣告了 sqlc 的遊戲）

sqlc-%:
	$(GOTOOL) sqlc generate -f games/$*/sqlc.yaml

# 用 git status 而不是 git diff：忘了 git add 的新產生檔也要抓到。
gen-check: proto sqlc ## 產生碼漂移檢查
	scripts/check-gen-clean.sh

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
fmt: fmt-go $(addprefix fmt-web-,$(GAMES_web)) $(addprefix fmt-tool-,$(TOOLS_web)) $(addprefix fmt-platform-,$(PLATFORM_e2e)) ## 格式化全部
	$(GOTOOL) buf format -w

fmt-go:
	$(GOTOOL) golangci-lint fmt ./...

fmt-web-%:
	$(PNPM) -C games/$*/web exec prettier --write .

fmt-tool-%:
	$(PNPM) -C tools/$* exec prettier --write .

fmt-platform-%:
	$(PNPM) -C platform/$*/e2e exec prettier --write .

fmt-check: fmt-check-go $(addprefix fmt-check-web-,$(GAMES_web)) $(addprefix fmt-check-tool-,$(TOOLS_web)) $(addprefix fmt-check-platform-,$(PLATFORM_e2e)) ## 格式檢查（不改檔）

fmt-check-go:
	$(GOTOOL) golangci-lint fmt --diff ./...

fmt-check-web-%:
	$(PNPM) -C games/$*/web exec prettier --check .

fmt-check-tool-%:
	$(PNPM) -C tools/$* exec prettier --check .

fmt-check-platform-%:
	$(PNPM) -C platform/$*/e2e exec prettier --check .

lint-go: lint-games lint-depguard ## golangci-lint（先確認逐款規則與 games/* 同步、每條分層規則真的擋得到，CI 的 lint-go 因此也會檢查）
	$(GOTOOL) golangci-lint run $(GO_PKGS)

lint-sim: ## sim 純度補充檢查
	scripts/check-sim-purity.sh

staticcheck: ## staticcheck 全檢查集
	$(GOTOOL) staticcheck -checks all,-ST1000,-ST1003 $(GO_PKGS)

vuln: ## govulncheck：主模組，與每個工具模組宣告的工具（tools/go.mod、tools/*/go.mod，自動找）
# 工具模組自己沒有套件，掃它的 tool 指示（go list 的 tool 樣式）。全部掃完才判定，一個模組紅了其他的結果也看得到（lessons L-014）。
	@rc=0; \
	echo "$(GOTOOL) govulncheck $(GO_PKGS)"; $(GOTOOL) govulncheck $(GO_PKGS) || rc=1; \
	for m in $(GO_TOOL_MODS); do echo "$(GOTOOL) govulncheck -C $$m tool"; $(GOTOOL) govulncheck -C $$m tool || rc=1; done; \
	exit $$rc

lint-games: ## 逐款 depguard 規則與 games/* 同步（改了 games/ 的目錄要先 make gen-lint）
	scripts/gen-golangci.sh --check

lint-depguard: ## depguard 每條分層規則對頂層與子目錄的檔都擋得到：樣式檢查加探針（lessons L-605）
	scripts/check-depguard.sh --probe

lint-web: $(addprefix lint-web-,$(GAMES_web)) $(addprefix lint-tool-,$(TOOLS_web)) $(addprefix lint-platform-,$(PLATFORM_e2e)) ## tsc + eslint + dependency-cruiser + knip（宣告了 web 的遊戲）；tools/*、platform/*/e2e 的 tsc + eslint

lint-web-%:
	$(PNPM) -C games/$*/web typecheck
	$(PNPM) -C games/$*/web lint
	$(PNPM) -C games/$*/web depcheck
	$(PNPM) -C games/$*/web knip

lint-tool-%:
	$(PNPM) -C tools/$* typecheck
	$(PNPM) -C tools/$* lint

lint-platform-%:
	$(PNPM) -C platform/$*/e2e typecheck
	$(PNPM) -C platform/$*/e2e lint

lint-py: $(addprefix lint-py-,$(GAMES_py)) $(addprefix lint-pytool-,$(TOOLS_py)) ## ruff（宣告了 py 的遊戲；tools/ 底下的 Python 工具）

lint-pytool-%:
	cd tools/$* && $(UV) run ruff check .
	cd tools/$* && $(UV) run ruff format --check .

lint-py-%:
	cd games/$*/bots/python && $(UV) run ruff check .
	cd games/$*/bots/python && $(UV) run ruff format --check .

lint-ci: ## actionlint、workflow 的 shell 規則、觸發與雲端身分的規則（GitHub Actions 工作流程）
	$(ACTIONLINT)
	scripts/check-workflow-shell.sh
	scripts/check-workflow-triggers.sh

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

# CI 只在 PR 跑、只需要 git 的兩項（lessons L-028）：本機 verify-l0 與 verify-fast 跑同一個目標。基準由 pr-check.sh 決定：
# CI 傳 PR_BASE=origin/<基準分支>（CI=true 而沒傳就失敗）；本機是 HEAD 與 origin/main 的分岔點，在 main 上或沒有 origin/main 時略過並印原因。
check-sim-tests: ## 憲法第 5 條：分支動到 sim 要附同一款遊戲的測試（含未 commit 的變更；基準見上方註解）
	scripts/pr-check.sh scripts/check-sim-tests.sh

check-commit-msgs: ## 憲法第 11、15 條：分支上每顆 commit 的訊息格式、Lesson 行與 noreply 信箱（分支還沒有 commit 時略過）
	scripts/pr-check.sh --needs-commits scripts/check-commit-msgs.sh

check-governance: ## 憲法第 12、14 條與自主決策：每款遊戲的門檻、不碰現金、裁決紀錄格式；GM 的遊戲清單對上老虎機的款式
	scripts/check-game-conformance.sh
	scripts/check-game-caps.sh
	scripts/check-no-cashout.sh
	scripts/check-decisions.sh
	scripts/check-gm-titles.sh

check-public: ## 憲法第 15 條：識別資訊樣式掃描、workflow 不用長效金鑰；第 10 條：review-passed 只能由審查 workflow 產生
	scripts/check-public-patterns.sh
	scripts/check-workflow-secrets.sh
	scripts/check-review-check.sh

check-secrets-history: ## 憲法第 15 條：gitleaks 掃全部 git 歷史（設定 .gitleaks.toml）
	$(GITLEAKS) git --log-opts="--all" --redact --no-banner --exit-code 1 -c .gitleaks.toml .

web-build-check: $(addprefix web-build-check-,$(GAMES_web)) ## 正式建置：不含 test hook、首次載入 JS 不超過預算（宣告了 web 的遊戲）

web-build-check-%:
	$(PNPM) -C games/$*/web build
	scripts/check-dist.sh games/$*/web/dist
	$(PNPM) -C games/$*/web exec node ../../../scripts/check-bundle-size.mjs dist

##@ 驗證金字塔（L0–L4 對 games/* 全部執行；GAME=<id> 縮小到一款）
verify-fast: ## L0 子集 + 受影響套件單元測試（< 60 秒，收工前必跑）
	scripts/verify-fast.sh

verify-l0: check-sim-tests check-commit-msgs fmt-check lint-go lint-games lint-depguard lint-sim staticcheck vuln lint-web lint-py lint-ci proto-check gen-check check-versions check-no-payment check-docs test-scripts check-governance check-public check-secrets-history web-build-check ## 全部靜態檢查

# 每層只走訪宣告了對應能力的遊戲（GAMES_<能力>）；一個指令一行，失敗由 make 停下並回非 0。
verify-l1: test-py $(addprefix l1-sim-,$(GAMES_sim)) $(addprefix l1-botai-,$(GAMES_botai)) $(addprefix l1-web-,$(GAMES_web)) $(addprefix l1-tool-,$(TOOLS_web)) ## sim 單元與性質測試（-race）+ 前端與 Python bot 單元測試 + tools/* 的單元測試

l1-sim-%:
	$(GO) test -race -count=1 ./games/$*/internal/sim/...
	$(GO) test -race -count=20 -run 'TestDeterminism' ./games/$*/internal/sim/

l1-botai-%:
	$(GO) test -race -count=1 ./games/$*/internal/botai/...

l1-web-%:
	$(PNPM) -C games/$*/web exec vitest run

l1-tool-%:
	$(PNPM) -C tools/$* exec vitest run

test-py: $(addprefix test-py-,$(GAMES_py)) $(addprefix test-pytool-,$(TOOLS_py)) ## Python 單元測試（宣告了 py 的遊戲；tools/ 底下的 Python 工具，例如閃光量測的自我測試）

test-pytool-%:
	cd tools/$* && $(UV) run pytest -q -p no:cacheprovider

test-py-%:
	cd games/$*/bots/python && $(UV) run pytest -q

fuzz: fuzz-$(GAME) ## fuzz（FUZZTIME=30s；內容在 games/<id>/game.mk）

verify-l2: $(addprefix l2-golden-,$(GAMES_golden)) ## 黃金重播（宣告了 golden 的遊戲；新遊戲用 make golden-init GAME=<id> 建立）

l2-golden-%:
	$(GO) run ./games/$*/cmd/replay verify games/$*/testdata/golden/*.replay.pb

verify-l3: $(DB_DEPS) ## 進程內整合（-race、synctest、洩漏；本機用 podman 的 postgres）
	$(GO) test -race -count=1 -tags=integration $(GO_PKGS)

verify-l4: $(addprefix l4-e2e-,$(GAMES_e2e)) $(addprefix l4-tool-,$(TOOLS_web)) $(addprefix l4-platform-,$(PLATFORM_e2e)) ## Playwright 四瀏覽器同房（自己起 server；記憶體儲存；宣告了 e2e 的遊戲）＋ tools/* 在瀏覽器裡的自測 ＋ platform/*/e2e 的頁面

l4-e2e-%:
	$(GO) build -o bin/server ./games/$*/cmd/server
	VITE_TEST_HOOK=1 $(PNPM) -C games/$*/web build --outDir dist-test
	MR_DATABASE_URL= $(PNPM) -C games/$*/web exec playwright test

# 工具的自測不起伺服器（頁面與另一端都在測試行程內假造）；瀏覽器與遊戲的 L4 共用同一版 Playwright 下載的那一份。
l4-tool-%:
	$(PNPM) -C tools/$* exec playwright test

# 平台模組的頁面：每個測試自己起 bin/<模組>-server（記憶體替身、測試帳號的金鑰現場產生，見 platform/gm/e2e/specs/gm.ts）。
l4-platform-%:
	$(GO) build -o bin/$*-server ./platform/$*/cmd/server
	$(PNPM) -C platform/$*/e2e exec playwright test

gm-shots: ## 重截 GM 主控台的圖到 platform/gm/screens/（不屬於 L4；改了頁面的版面就跑）
	$(GO) build -o bin/gm-server ./platform/gm/cmd/server
	$(PNPM) -C platform/gm/e2e exec playwright test -c playwright.shots.config.ts

verify: verify-l0 verify-l1 verify-l2 verify-l3 verify-l4 ## L0–L4（合併門檻）

verify-l5: $(DB_DEPS) migrate ## 壓測與 profile，輸出 games/memory-rush/perf/results/*.json（DURATION、STEP_ROOMS、STEP_EVERY 可調）
	scripts/loadtest.sh

verify-l6: ## 部署後冒煙：URLS="<遊戲>=<網址> …"，每款宣告了 server 的遊戲都要給（deploy/README.md「L6」）
	deploy/smoke/l6.sh $(URLS)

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

##@ 演練
# 本機演練要搶記憶體的資料庫（對帳讀 match_players）；其他 TARGET 由 run.sh 回絕，不先起資料庫。
TARGET   ?= local
SCENARIO ?= tools/gameday/scenarios/default.yaml
gameday: $(if $(filter local,$(TARGET)),$(DB_DEPS) migrate) ## 劇本裡的遊戲同時跑，bot 總帳和伺服器的帳逐筆對帳（TARGET=local；SCENARIO 換劇本；tools/gameday/README.md）
	TARGET=$(TARGET) SCENARIO=$(SCENARIO) tools/gameday/run.sh

flash: ## 老虎機慶祝的閃光錄影與量測（FLASH_SIZES=desktop portrait landscape；其他參數見 tools/flash/README.md）
	tools/flash/run.sh $(FLASH_SIZES)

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
test-scaffold: ## 腳手架自測：在暫存副本產生空遊戲，確認 depguard 真的擋下 sim 的違規 import（封閉，不改工作樹）
	scripts/scaffold.test.sh

new-game: ## 產生空遊戲骨架（make new-game ID=<id> KIND=<realtime|request|table>）
	scripts/new-game.sh "$(ID)" "$(KIND)"

.PHONY: $(shell awk -F: '/^[a-zA-Z0-9_-]+:/{print $$1}' $(MAKEFILE_LIST))
