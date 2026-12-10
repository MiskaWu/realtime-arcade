# 全部服務共用一份映像：每個服務（遊戲與平台服務，例如 GM 後台）一個伺服器執行檔，前端靜態檔由該服務的伺服器提供（MR_WEB_DIR）。
# 前端與 Go 都在建置機的架構上跑（Go 交叉編譯），最後一層只複製檔案、沒有 RUN，
# 所以建 linux/arm64 不需要模擬器。執行層是 distroless static：非 root（65532）、沒有 shell。
#
# 本機：make -C deploy up（podman；見 deploy/README.md）。CI：.github/workflows/image.yml（buildx）。
# 版本來源：Go 與 Node 同 .github/workflows/ci.yml 的 GO_VERSION、NODE_VERSION（docs/references.md）。
# 基底映像都釘多平台索引的摘要（tag 只給人看）。換版時這裡與 references 的對應列一起改，check-versions 會比對兩邊。
#
# 映像內的版面（收哪些服務由建置參數 SERVER_DIRS、WEB_DIRS 給，見下；新遊戲、新的平台服務都不用改這個檔）：
#   /app/<id>/server       伺服器（<id> 是原始碼目錄的最後一段：games/<id>、platform/<id>）
#   /app/<id>/web/         前端（vite build 的 dist）
#   /app/<id>/migrations/  goose 遷移檔（有 db/migrations 的服務；遷移檔是資料不是能力，有就帶）
#   /app/bin/healthcheck   容器健康檢查（Quadlet 的 HealthCmd）
#   /app/bin/goose         資料庫遷移（部署時先跑 goose up 再起伺服器）

ARG GO_IMAGE=docker.io/library/golang:1.27.4@sha256:6c84d962396dfb090cedb41e7ec9e9f979888641bb159a317a2bcb11c4f99bd5
ARG NODE_IMAGE=docker.io/library/node:24.23.0-slim@sha256:f3690d9da7fcdea20facb2f14f08cbd0f6e442164d8b4bae44f11e850597b48f
ARG RUNTIME_IMAGE=gcr.io/distroless/static-debian13:nonroot@sha256:8ce6dd87e9823c5b48dcfb2c8604714ccb351ce59607327bcc4957448da279b5
# 收哪些服務讀宣告（遊戲：games/<id>/game.mk；平台服務：deploy/services.json），不在這裡走訪目錄猜；由 deploy/Makefile 傳入原始碼目錄：
#   SERVER_DIRS = deploy/ci/services.sh dirs server       建伺服器（<目錄>/cmd/server）。server 是「有可部署的伺服器」，不是「要上架」。
#   WEB_DIRS    = deploy/ci/services.sh dirs server web   建前端（<目錄>/web）。前端由該服務的伺服器提供，沒有伺服器的前端進映像也沒有人送。
# bot 不進映像：L6 在跑冒煙的機器上從原始碼建（deploy/smoke/l6.sh）。
ARG SERVER_DIRS=
ARG WEB_DIRS=

# ---- 前端 ----
FROM --platform=$BUILDPLATFORM ${NODE_IMAGE} AS web
ENV CI=true COREPACK_ENABLE_DOWNLOAD_PROMPT=0
WORKDIR /src
COPY package.json pnpm-lock.yaml pnpm-workspace.yaml ./
# pnpm 由 Node 內建的 corepack 照 package.json 的 packageManager 下載，並核對裡面的 sha512，不另用 npm 裝。
RUN corepack enable pnpm && corepack install
# pnpm 的工作區成員（安裝要每個成員的 package.json）在 games/*/web 與平台服務的 platform/<id>/web，建置又會讀本遊戲的 shared/*.json，
# 所以複製整個 games/ 與 platform/；用不到的 perf、testdata、bots 由 .dockerignore 排除。
COPY games/ games/
COPY platform/ platform/
RUN --mount=type=cache,id=arcade-pnpm,target=/pnpm-store \
    pnpm install --frozen-lockfile --store-dir /pnpm-store
ARG WEB_DIRS
RUN set -eu; \
    mkdir -p /out; \
    for dir in $WEB_DIRS; do \
      id="${dir##*/}"; \
      pnpm -C "$dir/web" build; \
      mkdir -p "/out/$id"; cp -R "$dir/web/dist" "/out/$id/web"; \
    done

# ---- Go ----
FROM --platform=$BUILDPLATFORM ${GO_IMAGE} AS go
ENV CGO_ENABLED=0 GOFLAGS=-trimpath
WORKDIR /src
COPY go.mod go.sum ./
COPY tools/go.mod tools/go.sum tools/
RUN --mount=type=cache,id=arcade-gomod,target=/go/pkg/mod go mod download
COPY gen/ gen/
COPY platform/ platform/
COPY games/ games/
COPY deploy/cmd/ deploy/cmd/
ARG TARGETOS TARGETARCH
ARG SERVER_DIRS
# goose 只留 postgres 驅動（其餘驅動用官方的 no_* 建置標籤拿掉，執行檔小很多）。
RUN --mount=type=cache,id=arcade-gomod,target=/go/pkg/mod \
    --mount=type=cache,id=arcade-gobuild,target=/root/.cache/go-build \
    set -eu; \
    export GOOS="$TARGETOS" GOARCH="$TARGETARCH"; \
    test -n "$SERVER_DIRS" || { echo "沒有給 SERVER_DIRS（deploy/ci/services.sh dirs server）" >&2; exit 1; }; \
    for dir in $SERVER_DIRS; do \
      id="${dir##*/}"; \
      test ! -e "/out/$id" || { echo "兩個服務都叫 $id：/app/$id 會互相蓋掉" >&2; exit 1; }; \
      go build -ldflags='-s -w' -o "/out/$id/server" "./$dir/cmd/server"; \
      if [ -d "$dir/db/migrations" ]; then cp -R "$dir/db/migrations" "/out/$id/migrations"; fi; \
    done; \
    go build -ldflags='-s -w' -o /out/bin/healthcheck ./deploy/cmd/healthcheck; \
    go build -modfile=tools/go.mod -ldflags='-s -w' \
      -tags 'no_clickhouse no_libsql no_mssql no_mysql no_sqlite3 no_vertica no_ydb' \
      -o /out/bin/goose github.com/pressly/goose/v3/cmd/goose

# ---- 執行 ----
FROM ${RUNTIME_IMAGE}
# 版本標籤 org.opencontainers.image.revision 由建置指令的 --label 給（deploy/Makefile、image.yml），不用 ARG：
# podman（buildah）判斷 LABEL 這一步的快取時不看 ARG 的值（RUN 會看），寫成 LABEL 會在本機沿用上一次建置的 commit。
LABEL org.opencontainers.image.source="https://github.com/MiskaWu/realtime-arcade" \
      org.opencontainers.image.description="realtime-arcade 的伺服器（每個服務一個執行檔，前端由伺服器提供）"
COPY --from=go /out/ /app/
COPY --from=web /out/ /app/
# 預設跑搶記憶體（目前唯一可玩的一款）；部署時每款遊戲的容器各自指定 Entrypoint 與環境變數。
# 公開埠綁全部介面（容器網路內）；管理埠（/metrics、/debug/pprof）只綁容器內的本機，不對外。
ENV MR_ADDR=0.0.0.0:8080 \
    MR_ADMIN_ADDR=127.0.0.1:9090 \
    MR_WEB_DIR=/app/memory-rush/web
USER 65532:65532
EXPOSE 8080
ENTRYPOINT ["/app/memory-rush/server"]
