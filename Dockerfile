# 烽火台纯 Go 服务镜像：多阶段静态编译，不带任何密钥/环境文件。
# 构建上下文为仓库根目录（需要同时拷贝 extension/content 与 tools 供 executor 现取脚本）：
#   docker build -t beacon-go:latest .
# 或经根目录 docker-compose.yml 的 go 服务构建。
FROM golang:1.26-alpine AS builder
WORKDIR /src
# 依赖已 go mod vendor 提交进仓库（服务器构建不联网拉模块，避免 proxy.golang.org 超时）。
COPY backend-go/ ./
# 静态编译：CGO 关闭，裁剪路径与调试信息。构建 5 个 Go 二进制。
RUN CGO_ENABLED=0 GOOS=linux go build -mod=vendor -trimpath -ldflags="-s -w" -o /out/beacon-go ./cmd/server \
 && CGO_ENABLED=0 GOOS=linux go build -mod=vendor -trimpath -ldflags="-s -w" -o /out/beacon-worker ./cmd/worker \
 && CGO_ENABLED=0 GOOS=linux go build -mod=vendor -trimpath -ldflags="-s -w" -o /out/beacon-mcp ./cmd/mcp \
 && CGO_ENABLED=0 GOOS=linux go build -mod=vendor -trimpath -ldflags="-s -w" -o /out/beacon-connector ./cmd/connector \
 && CGO_ENABLED=0 GOOS=linux go build -mod=vendor -trimpath -ldflags="-s -w" -o /out/beacon-publisher ./cmd/publisher

FROM alpine:3.20 AS runner
RUN apk add --no-cache ca-certificates tzdata \
 && addgroup -S beacon && adduser -S beacon -G beacon
WORKDIR /app
COPY --from=builder /out/beacon-go /app/beacon-go
COPY --from=builder /out/beacon-worker /app/beacon-worker
COPY --from=builder /out/beacon-mcp /app/beacon-mcp
COPY --from=builder /out/beacon-connector /app/beacon-connector
COPY --from=builder /out/beacon-publisher /app/beacon-publisher
# executor/parser 现取脚本（只带 content 与 tools）。
COPY extension/content /app/extension/content
COPY extension/tools /app/extension/tools
# ingest/version 下载清单。
COPY public/downloads/downloads.manifest.json /app/public/downloads/downloads.manifest.json
ENV BEACON_GO_PORT=3071 \
    BEACON_GO_EXTENSION_DIR=/app/extension \
    BEACON_GO_DOWNLOADS_DIR=/app/public/downloads
USER beacon
EXPOSE 3071
HEALTHCHECK --interval=10s --timeout=3s --retries=5 CMD ["/app/beacon-go", "healthcheck"]
CMD ["/app/beacon-go", "serve"]
