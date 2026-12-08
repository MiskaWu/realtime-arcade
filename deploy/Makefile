# 部署線的本機目標（驗收 E6：同一份映像可在本機一行指令啟動）。從 repo 根目錄執行：
#   make -C deploy up             建映像並在前景跑搶記憶體（記憶體儲存、每次隨機的密鑰），開 http://127.0.0.1:8080
#   make -C deploy up PODMAN=docker   沒有 podman 時用 Docker
#   make -C deploy smoke-local    建映像、背景起容器、對搶記憶體跑 L6 冒煙（deploy/smoke/l6.sh memory-rush=<網址>）、停容器
# 根 Makefile 屬協調線；要接成 make verify-l6 由協調線處理（deploy/README.md「請協調線處理」）。
PODMAN ?= podman
IMAGE  ?= localhost/realtime-arcade:dev
BIND   ?= 127.0.0.1
PORT   ?= 8080
NAME   ?= arcade-local
OUT    ?= $(ROOT)/deploy/smoke/out
ROOT   := $(abspath $(CURDIR)/..)
REV    := $(shell git -C $(ROOT) rev-parse HEAD 2>/dev/null || echo unknown)
# 本機容器也設資源上限，記憶體用量的問題在本機就看得到
RUN_FLAGS = --name $(NAME) -p $(BIND):$(PORT):8080 --memory 256m --cpus 1 \
	-e MR_JWT_SECRET="$$(openssl rand -hex 32)"

.PHONY: help image up start wait stop smoke smoke-local
help: ## 列出目標
	@grep -E '^[a-z-]+:.*## ' $(MAKEFILE_LIST) | awk -F':.*## ' '{ printf "  %-12s %s\n", $$1, $$2 }'

image: ## 建映像（Dockerfile 在 repo 根目錄）
	$(PODMAN) build --label org.opencontainers.image.revision=$(REV) -t $(IMAGE) -f $(ROOT)/Dockerfile $(ROOT)

up: image ## 一行啟動：前景跑，Ctrl-C 結束（容器會被移除）
	$(PODMAN) run --rm $(RUN_FLAGS) $(IMAGE)

start: image ## 背景啟動，等到健康；等不到就停掉容器，不留在背景佔住名稱
	$(PODMAN) run -d --rm $(RUN_FLAGS) $(IMAGE)
	$(MAKE) wait || { $(MAKE) stop; exit 1; }

wait: ## 等容器的 /readyz 回 200（最多 30 秒）
	@for i in $$(seq 1 30); do \
	  $(PODMAN) exec $(NAME) /app/bin/healthcheck >/dev/null 2>&1 && { echo "$(NAME) 就緒"; exit 0; }; sleep 1; \
	done; echo "$(NAME) 30 秒內沒有就緒"; $(PODMAN) logs $(NAME); exit 1

stop: ## 停容器（停止等待比伺服器的關機總期限 120 秒長）
	-$(PODMAN) stop -t 150 $(NAME)

smoke: ## 對已經在跑的本機容器跑 L6（映像預設跑搶記憶體，所以清單只有這一款）
	cd $(ROOT) && L6_OUT=$(OUT) deploy/smoke/l6.sh memory-rush=http://$(BIND):$(PORT)

smoke-local: start ## 建映像、背景起容器、跑 L6、停容器
	rc=0; $(MAKE) smoke || rc=$$?; $(MAKE) stop; exit $$rc
