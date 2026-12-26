# The release image (OPERATIONS-AND-DEPLOYMENT §4.1, ADR-20, ADR-25): FROM scratch with the static
# release binary (time/tzdata linked in, the frontend embedded), the CA bundle and a numeric
# non-root user. Plain HTTP on one port; TLS terminates in front. Never schulkern-e2e (gate
# "image" in ci/gates.sh).
#
#   docker build -f deploy/Dockerfile --build-arg BUILD_ID=$(git rev-parse --short=7 HEAD) -t schulkern:<sha> .
#
# Ported from lernja-gateway/Dockerfile: digest-pinned stages, cache mounts, -trimpath -ldflags="-s -w".
# The build stages are the toolchain's (ci/toolchain/Dockerfile): bump tag and digest together.

# 1. The frontend (Angular), embedded by the Go build below through backend/web/dist.
FROM node:24.22.3-bookworm-slim@sha256:873f586f3794f52281bd039bf02c048a0be08fde619338f9941bad1eb6b34530 AS web
WORKDIR /src
ENV PLAYWRIGHT_SKIP_BROWSER_DOWNLOAD=1 npm_config_update_notifier=false npm_config_fund=false npm_config_audit=false
COPY package.json package-lock.json ./
COPY frontend/package.json frontend/
COPY e2e/package.json e2e/
RUN --mount=type=cache,target=/root/.npm,id=schulkern-npm npm ci --workspace frontend --ignore-scripts
COPY frontend/ frontend/
COPY backend/web/ backend/web/
RUN npm run build -w frontend

# 2. The release binary: static, no cgo, stripped, the build ID stamped at link time (WhoAmI `build`).
# gzip puts the packed API documents in the place of the text (backend/internal/apidocs): 3 MB of the binary.
# The migrations are packed too, with a list of their checksums, so that a start need not read them (backend/internal/migrate, Packed).
# grpcnotrace leaves golang.org/x/net/trace out of gRPC (its debug pages, which nothing here serves). It is the last package that brings
# text/template, and with that the linker keeps every exported method: 5 MB of the binary.
FROM golang:1.27.5-bookworm@sha256:d4287285014a0f2664e06158c254c19ac707abbdc2120e66cf6a5b6b6d29ed8f AS go
ARG BUILD_ID=dev
WORKDIR /src/backend
ENV GOTOOLCHAIN=local GOFLAGS=-mod=readonly GOMODCACHE=/go/pkg/mod GOCACHE=/root/.cache/go-build
COPY backend/go.mod backend/go.sum ./
RUN --mount=type=cache,target=/go/pkg/mod,id=schulkern-gomod go mod download
COPY backend/ ./
COPY --from=web /src/backend/web/dist/ web/dist/
RUN --mount=type=cache,target=/go/pkg/mod,id=schulkern-gomod \
    --mount=type=cache,target=/root/.cache/go-build,id=schulkern-gobuild \
    case "$BUILD_ID" in *[!0-9a-z+.-]*|'') echo "BUILD_ID must be a short commit SHA" >&2; exit 1 ;; esac \
 && gzip -9n internal/apidocs/*.json internal/apidocs/*.txt internal/apidocs/*.md \
 && sh migrations/pack.sh migrations && rm migrations/*.sql \
 && SEED_STAMP=$(sh internal/seed/stamp.sh) \
 && CGO_ENABLED=0 GOOS=linux go build -trimpath -tags grpcnotrace \
      -ldflags="-s -w -X github.com/helios57/schulkern/backend/internal/app.buildStamp=$BUILD_ID -X github.com/helios57/schulkern/backend/internal/app.seedStamp=$SEED_STAMP" \
      -o /out/schulkern ./cmd/schulkern \
 && test -s web/dist/index.html \
 && mkdir -p /out/tmp && chmod 1777 /out/tmp

# 3. The image: nothing but the binary, the CA bundle (SMTP TLS, OAuth, JWKS) and /tmp's mount point.
FROM scratch
COPY --from=go /etc/ssl/certs/ca-certificates.crt /etc/ssl/certs/ca-certificates.crt
COPY --from=go /out/schulkern /schulkern
COPY --from=go /out/tmp /tmp
USER 65532:65532
EXPOSE 8080
ENV SCHULKERN_LISTEN_ADDR=:8080
ENTRYPOINT ["/schulkern"]
CMD ["serve"]
