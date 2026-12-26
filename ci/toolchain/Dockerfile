# The one toolchain image: every gate, build and test runs in it (ci/gates.sh), on a developer
# machine and in CI alike. Host requirements: Docker and a POSIX shell.
# Base images are pinned by tag and digest; bump tag and digest together.
FROM golang:1.27.5-bookworm@sha256:d4287285014a0f2664e06158c254c19ac707abbdc2120e66cf6a5b6b6d29ed8f AS go
FROM node:24.22.3-bookworm-slim@sha256:873f586f3794f52281bd039bf02c048a0be08fde619338f9941bad1eb6b34530 AS node

# Playwright's official image carries the browsers that match the pinned @playwright/test version. Only its headless Chromium and the
# recorder of the videos are taken over: every project of e2e/playwright.config.ts runs in it, and Firefox, WebKit and their libraries
# are more than half of the 3.6 GB that every job of the CI would fetch and unpack.
FROM mcr.microsoft.com/playwright:v1.65.2-noble@sha256:d25b33f3d4d72b7cdc149823ebe8ced8df5d9cd2ceb543cfc92e1bfac071d2e5 AS playwright

# The base of Playwright's image.
FROM ubuntu:noble@sha256:541f4bc68ba6724c7bbf055e3f8e9fd1be134f690a5521a22e7904249ed82f09
ENV LANG=C.UTF-8 LC_ALL=C.UTF-8 PLAYWRIGHT_BROWSERS_PATH=/ms-playwright

# The first two lines: what the gates call (git, wget for the rehearsal). gcc is needed only for `go test -race` (cgo); release builds
# use CGO_ENABLED=0. Then what Chromium needs, the list of Playwright for this version (`nativeDeps.ts`: tools and chromium of
# ubuntu24.04), with the same fonts, so the screenshots stay the same.
RUN apt-get -o Acquire::Retries=5 update \
 && DEBIAN_FRONTEND=noninteractive apt-get -o Acquire::Retries=5 install -y --no-install-recommends \
      ca-certificates curl git openssh-client tzdata wget zstd \
      gcc libc6-dev \
      xvfb fonts-noto-color-emoji fonts-unifont libfontconfig1 libfreetype6 xfonts-cyrillic xfonts-scalable fonts-liberation \
      fonts-ipafont-gothic fonts-wqy-zenhei fonts-tlwg-loma-otf fonts-freefont-ttf \
      libasound2t64 libatk-bridge2.0-0t64 libatk1.0-0t64 libatspi2.0-0t64 libcairo2 libcups2t64 libdbus-1-3 libdrm2 libgbm1 \
      libglib2.0-0t64 libnspr4 libnss3 libpango-1.0-0 libx11-6 libxcb1 libxcomposite1 libxdamage1 libxext6 libxfixes3 libxkbcommon0 \
      libxrandr2 \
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

# The numbers belong to Playwright's version (its browsers.json); a wrong one fails here.
COPY --from=playwright /ms-playwright/chromium_headless_shell-1255 /ms-playwright/chromium_headless_shell-1255
COPY --from=playwright /ms-playwright/ffmpeg-1013 /ms-playwright/ffmpeg-1013

RUN git config --system --add safe.directory '*'
WORKDIR /work
