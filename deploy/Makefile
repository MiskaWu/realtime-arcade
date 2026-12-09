# 部署線的本機目標（驗收 E6：同一份映像可在本機一行指令啟動）。從 repo 根目錄執行：
#   make -C deploy up               建映像並在前景跑一款（預設搶記憶體；UP_GAME=<id> 換），開 http://127.0.0.1:8080
#   make -C deploy up PODMAN=docker 沒有 podman 時用 Docker
#   make -C deploy run IMAGE=<倉庫>:sha-<7>  不建映像，直接跑倉庫上已發佈的那一份（先登入倉庫；deploy/README.md）
#   make -C deploy smoke-local      建映像、每款有伺服器的遊戲各起一個容器、跑 L6 冒煙（deploy/smoke/l6.sh）、停容器
#   make -C deploy print            印出這次映像收哪些服務、本機各用哪個埠
PODMAN ?= podman
IMAGE  ?= localhost/realtime-arcade:dev
BIND   ?= 127.0.0.1
PORT   ?= 8080
NAME   ?= arcade-local
ROOT   := $(abspath $(CURDIR)/..)
OUT    ?= $(ROOT)/deploy/smoke/out
REV    := $(shell git -C $(ROOT) rev-parse HEAD 2>/dev/null || echo unknown)
# 映像收哪些服務問 deploy/ci/services.sh（遊戲的能力宣告加上 deploy/services.json 的平台服務，和部署包同一個來源），給原始碼目錄。
# 本機容器與 L6 只跑遊戲（平台服務沒有 bot）：讀根 Makefile 的能力宣告（和 l6.sh 同一個來源）；不讓 GAME 與命令列變數把清單縮小
SERVER_DIRS  := $(shell $(ROOT)/deploy/ci/services.sh dirs server)
WEB_DIRS     := $(shell $(ROOT)/deploy/ci/services.sh dirs server web)
SERVER_GAMES := $(shell env -u GAME -u MAKEFLAGS $(MAKE) -s --no-print-directory -C $(ROOT) print-games CAPS=server)
UP_GAME      ?= memory-rush
# 每款一個容器：名稱 $(NAME)-<id>，對外埠照 SERVER_GAMES 的順序從 PORT 往上排（<id>:<埠>）
SLOTS        := $(shell p=$(PORT); for g in $(SERVER_GAMES); do echo $$g:$$p; p=$$((p + 1)); done)
slot_id      = $(firstword $(subst :, ,$(1)))
slot_port    = $(lastword $(subst :, ,$(1)))
# 本機容器的限制照部署包的單元（唯讀、沒有權能、同樣的記憶體上限），會讓它在主機上起不來的問題在這裡就看得到。
# 記憶體上限用 shell 判斷：start 傳進來的遊戲名稱是迴圈變數，make 展開時還不知道是哪一款。
# 環境變數名稱每款相同（MR_*，deploy/README.md「新遊戲的伺服器要配合什麼」）。
run_flags    = --name $(NAME)-$(1) -p $(BIND):$(2):8080 --cpus 1 --read-only --tmpfs /tmp --cap-drop ALL --security-opt no-new-privileges \
	$$(if [ "$(1)" = memory-rush ]; then echo --memory 256m; else echo --memory 128m -e GOMEMLIMIT=96MiB; fi) \
	--entrypoint /app/$(1)/server -e MR_WEB_DIR=/app/$(1)/web -e MR_JWT_SECRET="$$(openssl rand -hex 32)"

.PHONY: help print image up run start wait stop smoke smoke-local
help: ## 列出目標
	@grep -E '^[a-z-]+:.*## ' $(MAKEFILE_LIST) | awk -F':.*## ' '{ printf "  %-12s %s\n", $$1, $$2 }'

print: ## 印出映像收哪些服務、本機各用哪個埠
	@echo "伺服器進映像：$(SERVER_DIRS)"; echo "前端進映像：$(WEB_DIRS)"; echo "本機容器與 L6 的遊戲：$(SERVER_GAMES)"; echo "本機容器的埠：$(SLOTS)"

image: ## 建映像：收宣告了 server 的服務（遊戲與平台服務），前端只建也宣告了 web 的（Dockerfile 在 repo 根目錄）
	$(if $(SERVER_DIRS),,$(error 沒有任何服務宣告 server（deploy/ci/services.sh dirs server 是空的或失敗）))
	$(PODMAN) build --label org.opencontainers.image.revision=$(REV) \
	  --build-arg SERVER_DIRS="$(SERVER_DIRS)" --build-arg WEB_DIRS="$(WEB_DIRS)" \
	  -t $(IMAGE) -f $(ROOT)/Dockerfile $(ROOT)

up: image ## 一行啟動：建映像後前景跑 UP_GAME，Ctrl-C 結束（容器會被移除）
	@$(MAKE) --no-print-directory run

run: ## 不建映像，前景跑 IMAGE 的 UP_GAME（例如倉庫上已發佈的 IMAGE=<倉庫>:sha-<7>；本機沒有就先拉）
	$(if $(filter $(UP_GAME),$(SERVER_GAMES)),,$(error UP_GAME=$(UP_GAME) 沒有宣告 server（有：$(SERVER_GAMES)）))
	$(PODMAN) run --rm --pull=missing $(call run_flags,$(UP_GAME),$(PORT)) $(IMAGE)

start: image ## 背景啟動每款有伺服器的遊戲（各一個容器），等到全部健康；任何一款失敗就全部停掉
	@# 先確認沒有同名容器：失敗時的收尾會停掉全部 $(NAME)-<id>，不能停到不是這一次起的
	@for id in $(SERVER_GAMES); do if $(PODMAN) container inspect $(NAME)-$$id >/dev/null 2>&1; then \
	  echo "已有容器 $(NAME)-$$id（上一次沒收乾淨，或別處也在跑）；確認後用 make -C deploy stop 或 $(PODMAN) stop 收掉再來" >&2; exit 1; fi; \
	done
	@for s in $(SLOTS); do id=$${s%%:*} port=$${s##*:}; \
	  $(PODMAN) run -d --rm $(call run_flags,$$id,$$port) $(IMAGE) || { $(MAKE) stop; exit 1; }; \
	done
	$(MAKE) wait || { $(MAKE) stop; exit 1; }

wait: ## 等每個容器的 /readyz 回 200（各最多 30 秒）
	@for id in $(SERVER_GAMES); do n=$(NAME)-$$id ok=0; \
	  for i in $$(seq 1 30); do $(PODMAN) exec $$n /app/bin/healthcheck >/dev/null 2>&1 && { ok=1; break; }; sleep 1; done; \
	  if [ $$ok = 1 ]; then echo "$$n 就緒"; else echo "$$n 30 秒內沒有就緒"; $(PODMAN) logs $$n; exit 1; fi; \
	done

stop: ## 停容器（停止等待比伺服器的關機總期限 120 秒長）
	-$(PODMAN) stop -t 150 $(addprefix $(NAME)-,$(SERVER_GAMES))

smoke: ## 對已經在跑的本機容器跑 L6（每款打自己的埠）
	cd $(ROOT) && L6_OUT=$(OUT) deploy/smoke/l6.sh $(foreach s,$(SLOTS),$(call slot_id,$(s))=http://$(BIND):$(call slot_port,$(s)))

smoke-local: start ## 建映像、每款各起一個容器、跑 L6、停容器
	rc=0; $(MAKE) smoke || rc=$$?; $(MAKE) stop; exit $$rc
