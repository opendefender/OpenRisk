# backend/Dockerfile
# Multi-stage build pour des images finales légères (Qualité Industrielle)
#
# Build context: the REPOSITORY ROOT (`docker build -f backend/Dockerfile .`),
# not backend/. The SQL migrations live in /migrations at the root and the image
# must carry them: with DATABASE_URL set, the server runs them at boot and
# refuses to start when it cannot find them (#1001). backend/Dockerfile.dockerignore
# keeps the context down to backend/ and migrations/.
#
# 1. Build stage
# Float to the latest 1.26.x patch so the built binary's stdlib picks up Go
# security fixes (Trivy flags stdlib CVEs pinned to an exact patch, e.g. the
# crypto/tls + net/url advisories fixed across 1.25.5–1.25.11).
FROM golang:1.26-alpine AS builder
WORKDIR /app
COPY backend/go.mod backend/go.sum ./
RUN go mod download
COPY backend/ .
# The images workflow passes the VERSION file and the full commit SHA, which
# /health reports (#1245). The defaults are the ones main.go falls back to.
ARG OPENRISK_VERSION=dev
ARG OPENRISK_COMMIT=none
# Compile le binaire unique statiquement
RUN CGO_ENABLED=0 go build \
    -ldflags="-s -w -X main.Version=${OPENRISK_VERSION} -X main.Commit=${OPENRISK_COMMIT}" \
    -o /openrisk ./cmd/server

# 2. Final stage
# Pinned to the same Alpine release as the root Dockerfile, so every build of
# this image starts from a known base and the CI scan covers the base the
# customer runs (#1573). Dependabot (.github/dependabot.yml) proposes the bump.
FROM alpine:3.24
WORKDIR /app
# Upgrade the base packages first: a base image tag can lag behind a security
# fix that is already in the alpine repository (busybox 1.37.0-r31 -> r32,
# CVE-2026-140044, #1570). The root Dockerfile does the same.
# Installe les certificats pour les appels HTTPS (si besoin)
RUN apk upgrade --no-cache && apk --no-cache add ca-certificates openssl
COPY --from=builder /openrisk /usr/local/bin/openrisk
COPY backend/docker-entrypoint.sh /usr/local/bin/docker-entrypoint.sh
RUN chmod +x /usr/local/bin/docker-entrypoint.sh
# The SQL migration layer. MIGRATIONS_DIR is absolute so the lookup does not
# depend on the working directory the container is started in.
COPY migrations/ /app/migrations/
ENV MIGRATIONS_DIR=/app/migrations
EXPOSE 8080
# The entrypoint generates and reuses an RS256 keypair for JWT signing.
ENTRYPOINT ["/usr/local/bin/docker-entrypoint.sh"]
