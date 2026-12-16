# Multi-stage production Dockerfile for Plume.
# Builds the embedded UI + Go binary, then ships a minimal runtime image.

# ---- UI build stage ----
FROM node:26.15.0-bookworm AS ui-build

WORKDIR /src
COPY pnpm-workspace.yaml pnpm-lock.yaml ./
COPY ui/package.json ./ui/package.json
RUN npm install --global --no-audit --no-fund pnpm@12.29.0
COPY ui ./ui
RUN pnpm --dir ui install --frozen-lockfile \
    && pnpm --dir ui build

# ---- Go build stage ----
FROM golang:1.27.5-bookworm AS build

RUN apt-get update && apt-get install -y --no-install-recommends \
    git make ca-certificates \
    && rm -rf /var/lib/apt/lists/*

WORKDIR /src
COPY . .
COPY --from=ui-build /src/ui/dist ./ui/dist

# Build the full binary (UI embed + Go). The .git directory is excluded from
# the build context, so `git describe` cannot run; inject the version via a
# build arg instead (e.g. --build-arg GIT_VERSION="$(git describe --tags)").
ARG GIT_VERSION=dev
RUN go build -ldflags "-X ipmanlk/plume/internal/version.Version=${GIT_VERSION}" -o bin/plume ./cmd/server

# ---- Runtime stage ----
FROM debian:bookworm-slim

# sqlite3 is included for debugging; ca-certificates for outbound TLS (SMTP,
# web push, TURN). The binary embeds modernc.org/sqlite (pure Go, no CGO).
RUN apt-get update && apt-get install -y --no-install-recommends \
    ca-certificates sqlite3 wget \
    && rm -rf /var/lib/apt/lists/*

# The binary serves the embedded UI; it only needs the data dir for SQLite +
# uploads. /data is the volume mount point. Create it owned by the runtime
# user so a fresh named volume or bind mount is writable on first start.
RUN groupadd --system --gid 1001 plume \
    && useradd --system --uid 1001 --gid plume --no-create-home --home-dir /data plume \
    && mkdir -p /data \
    && chown -R plume:plume /data
WORKDIR /data
COPY --from=build /src/bin/plume /usr/local/bin/plume

ENV PORT=8080 \
    DB_PATH=/data/plume.db \
    UPLOAD_DIR=/data/uploads

HEALTHCHECK --interval=30s --timeout=5s --start-period=5s --retries=3 \
    CMD wget -qO- http://127.0.0.1:8080/healthz || exit 1

EXPOSE 8080
USER plume
VOLUME ["/data"]

ENTRYPOINT ["/usr/local/bin/plume"]
