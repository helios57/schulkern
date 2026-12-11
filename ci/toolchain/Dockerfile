# The one toolchain image: every gate, build and test runs in it (ci/gates.sh), on a developer
# machine and in CI alike. Host requirements: Docker and a POSIX shell.
# Base images are pinned by tag and digest; bump tag and digest together.
FROM golang:1.27.5-bookworm@sha256:d4287285014a0f2664e06158c254c19ac707abbdc2120e66cf6a5b6b6d29ed8f AS go
FROM node:24.22.3-bookworm-slim@sha256:873f586f3794f52281bd039bf02c048a0be08fde619338f9941bad1eb6b34530 AS node

# Playwright's official image carries the browsers that match the pinned @playwright/test version.
FROM mcr.microsoft.com/playwright:v1.65.2-noble@sha256:d25b33f3d4d72b7cdc149823ebe8ced8df5d9cd2ceb543cfc92e1bfac071d2e5

# gcc is needed only for `go test -race` (cgo); release builds use CGO_ENABLED=0. The base image points
# apt at a mirror that drops requests now and then (two of three cold builds failed on it), so use the
# main archive and retry.
RUN sed -i "s|azure.archive.ubuntu.com|archive.ubuntu.com|g" /etc/apt/sources.list.d/ubuntu.sources \
 && apt-get -o Acquire::Retries=5 update \
 && apt-get -o Acquire::Retries=5 install -y --no-install-recommends gcc libc6-dev \
 && rm -rf /var/lib/apt/lists/*

# pg_dump and pg_restore 18 for the Go tests of `schulkern backup` / `restore` (slice K8); in the
# cluster they come from the PostgreSQL image itself. Ubuntu's own client is older than the server,
# so the client comes from the PostgreSQL project's archive (PGDG), set up with its own script.
RUN apt-get -o Acquire::Retries=5 update \
 && apt-get -o Acquire::Retries=5 install -y --no-install-recommends postgresql-common \
 && /usr/share/postgresql-common/pgdg/apt.postgresql.org.sh -y \
 && apt-get -o Acquire::Retries=5 install -y --no-install-recommends postgresql-client-18 \
 && rm -rf /var/lib/apt/lists/*
ENV PATH=/usr/lib/postgresql/18/bin:$PATH

# Go 1.27 (the go.mod toolchain line must match; GOTOOLCHAIN=local forbids silent downloads).
COPY --from=go /usr/local/go /usr/local/go
# Node 24 for Angular 22 (the Playwright image ships a newer Node that Angular does not support).
COPY --from=node /usr/local/bin/node /usr/local/bin/node
COPY --from=node /usr/local/lib/node_modules /usr/local/lib/node_modules
RUN ln -sf ../lib/node_modules/npm/bin/npm-cli.js /usr/local/bin/npm \
 && ln -sf ../lib/node_modules/npm/bin/npx-cli.js /usr/local/bin/npx

ENV PATH=/usr/local/go/bin:/usr/local/bin:$PATH \
    GOTOOLCHAIN=local \
    GOPATH=/go \
    GOCACHE=/cache/go-build \
    GOFLAGS=-buildvcs=false \
    npm_config_cache=/cache/npm \
    npm_config_update_notifier=false \
    CI=1

RUN git config --system --add safe.directory '*'
WORKDIR /work
