# syntax=docker/dockerfile:1
# The images of bots, built from the root of the repository:
#   docker build -f images/bots/Dockerfile --target rness -t ahoy-bot-rness .
#   docker build -f images/bots/Dockerfile --target claude-code -t ahoy-bot-claude-code .
#
# What a bot adds goes in /bot: AGENTS.md and skills/. All it keeps is in /data.
# What its program needs in its home is in /ahoy/home, and is copied there on
# every start. No image has a key.

# rness publishes no releases: it is built at a commit that was tried.
ARG RNESS_REF=b814c84e85ea169a8a5489249a2d16d618e5c12e
ARG CLAUDE_ACP_VERSION=0.120.1

FROM golang:1.26-bookworm AS ahoy
WORKDIR /src
COPY server/go.mod server/go.sum ./
RUN --mount=type=cache,target=/go/pkg/mod go mod download
COPY server/ ./
ARG VERSION=dev
RUN --mount=type=cache,target=/go/pkg/mod --mount=type=cache,target=/root/.cache/go-build \
    CGO_ENABLED=0 go build -trimpath \
      -ldflags "-s -w -X github.com/ahoy-network/ahoy/server/internal/cli.Version=${VERSION}" \
      -o /out/ahoy ./cmd/ahoy

FROM rust:1.101.0-bookworm AS rness-build
ARG RNESS_REF
# The compiler of the image, instead of the "stable" its repository asks for,
# which would be downloaded on every build.
ENV RUSTUP_TOOLCHAIN=1.101.0
RUN git init -q /src \
 && git -C /src fetch -q --depth 1 https://github.com/Abraxas-365/rness.git "${RNESS_REF}" \
 && git -C /src checkout -q FETCH_HEAD
WORKDIR /src
RUN --mount=type=cache,target=/usr/local/cargo/registry --mount=type=cache,target=/src/target \
    cargo build --release --locked -p rness-cli \
 && mkdir -p /out/home/.rness \
 && cp target/release/rness /out/rness \
 && cp -R flavors/default/. /out/home/.rness/

FROM debian:bookworm-slim AS claude-download
ARG CLAUDE_ACP_VERSION
ARG TARGETARCH
RUN apt-get update && apt-get install -y --no-install-recommends ca-certificates curl \
 && rm -rf /var/lib/apt/lists/*
# The sums are the ones of the public registry of ACP for this version.
COPY images/bots/claude-acp.sha256 /tmp/sums
RUN set -eu; \
    case "${TARGETARCH}" in amd64) arch=x64 ;; arm64) arch=arm64 ;; *) echo "no build for ${TARGETARCH}" >&2; exit 1 ;; esac; \
    file="claude-agent-acp-linux-${arch}.tar.gz"; cd /tmp; \
    curl -fsSLO "https://github.com/agentclientprotocol/claude-agent-acp/releases/download/v${CLAUDE_ACP_VERSION}/${file}"; \
    grep " ${file}\$" sums | sha256sum -c -; \
    mkdir -p /out && tar --no-same-owner -xzf "${file}" -C /out && chmod 755 /out/*

FROM debian:bookworm-slim AS base
RUN apt-get update \
 && apt-get install -y --no-install-recommends ca-certificates curl git jq less procps \
 && rm -rf /var/lib/apt/lists/* \
 && useradd --create-home --uid 1000 --user-group --shell /bin/bash bot \
 && mkdir -p /bot /data /ahoy/home \
 && chown 1000:1000 /data
COPY --from=ahoy /out/ahoy /usr/local/bin/ahoy
ENV LANG=C.UTF-8
VOLUME /data
WORKDIR /data
USER 1000:1000

# Which model it uses is said in CMD: CMD ["-m", "anthropic/claude-sonnet-5-5"].
FROM base AS rness
COPY --from=rness-build /out/rness /usr/local/bin/rness
COPY --from=rness-build /out/home/ /ahoy/home/
ENTRYPOINT ["ahoy", "bot", "--", "rness", "--acp"]

# Which model it uses is said in ANTHROPIC_MODEL.
FROM base AS claude-code
COPY --from=claude-download /out/ /usr/local/bin/
COPY images/bots/claude-settings.json /ahoy/home/.claude/settings.json
ENV DISABLE_AUTOUPDATER=1
ENTRYPOINT ["ahoy", "bot", "--", "claude-agent-acp"]
