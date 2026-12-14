FROM --platform=$BUILDPLATFORM node:24-bookworm-slim AS frontend
WORKDIR /source/src/NestHub.Web
COPY src/NestHub.Web/package*.json ./
RUN npm ci
COPY src/NestHub.Web/ ./
RUN npm run build

FROM --platform=$BUILDPLATFORM golang:1.26-bookworm AS build
ARG TARGETOS=linux
ARG TARGETARCH
WORKDIR /source/src/NestHub.Server
RUN apt-get update && apt-get install -y --no-install-recommends zip \
    && rm -rf /var/lib/apt/lists/*
COPY src/NestHub.Server/go.mod src/NestHub.Server/go.sum ./
RUN go mod download
COPY src/NestHub.Server/ ./
RUN CGO_ENABLED=0 GOOS=$TARGETOS GOARCH=$TARGETARCH go build -trimpath -ldflags="-s -w" -o /out/nesthub-server ./cmd/nesthub
COPY --from=frontend /source/src/NestHub.Web/dist/ /out/wwwroot/
RUN go run ./cmd/precompress /out/wwwroot
COPY extensions/nesthub/ /tmp/ext/
RUN mkdir -p /out/wwwroot/downloads && cd /tmp/ext && zip -qr /out/wwwroot/downloads/nesthub-extension.zip .

FROM alpine:3.21 AS runtime
WORKDIR /app
RUN apk add --no-cache bash ca-certificates curl jq tzdata \
    && addgroup -g 1654 -S app \
    && adduser -u 1654 -S -G app app
ENV ASPNETCORE_URLS=http://+:8080 \
    ASPNETCORE_ENVIRONMENT=Production \
    TZ=Asia/Shanghai
COPY --from=build /out/ /app/base/
COPY scripts/app-launcher.sh /app/app-launcher.sh
RUN mkdir -p /app/AppData && ln -s /app/AppData /app/base/AppData \
    && chmod 755 /app/app-launcher.sh /app/base/nesthub-server \
    && chown -R app:app /app/AppData
USER app
ARG APP_REVISION=local
ENV NESTHUB_BUILD_REVISION=$APP_REVISION
EXPOSE 8080
HEALTHCHECK --interval=10s --timeout=5s --start-period=30s --retries=5 \
    CMD curl --fail --silent http://127.0.0.1:8080/health || exit 1
ENTRYPOINT ["/bin/bash", "/app/app-launcher.sh"]
