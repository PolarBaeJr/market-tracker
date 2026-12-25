# Both build stages run on the runner's native arch; only the final stage is
# built for the target (arm64 on the Pi).

# --- Stage 1: website (Vite + TS + React) ---
FROM --platform=$BUILDPLATFORM node:22-alpine AS web
WORKDIR /web
COPY package.json package-lock.json ./
COPY website/package.json website/
RUN npm ci
COPY website/ website/
RUN npm run build --workspace=website

# --- Stage 2: bot (pure Go, no cgo, so it cross-compiles) ---
FROM --platform=$BUILDPLATFORM golang:1.26-alpine AS bot
WORKDIR /src
COPY bot/go.mod bot/go.sum ./
RUN go mod download
COPY bot/ ./
ARG TARGETOS TARGETARCH
RUN CGO_ENABLED=0 GOOS=$TARGETOS GOARCH=$TARGETARCH \
    go build -trimpath -ldflags="-s -w" -o /out/market-tracker ./cmd/market-tracker

# --- Stage 3: runtime ---
FROM alpine:3.22
RUN apk add --no-cache ca-certificates sqlite
COPY --from=bot /out/market-tracker /usr/local/bin/market-tracker
COPY --from=web /web/website/dist/ /app/web/

ENV DATA_DIR=/var/lib/fx_monitor WEB_ROOT=/app/web LISTEN_ADDR=:80
VOLUME /var/lib/fx_monitor
EXPOSE 80
HEALTHCHECK --interval=60s --timeout=5s --start-period=10s \
  CMD wget -qO- http://127.0.0.1/healthz || exit 1
ENTRYPOINT ["market-tracker"]
CMD ["serve"]
