# rness publishes no releases: it is built here, which takes a while the first
# time, at a commit that was tried.
FROM rust:1.101.0-bookworm AS build
ENV RUSTUP_TOOLCHAIN=1.101.0
RUN git init -q /src \
 && git -C /src fetch -q --depth 1 https://github.com/Abraxas-365/rness.git b814c84e85ea169a8a5489249a2d16d618e5c12e \
 && git -C /src checkout -q FETCH_HEAD
WORKDIR /src
RUN --mount=type=cache,target=/usr/local/cargo/registry --mount=type=cache,target=/src/target \
    cargo build --release --locked -p rness-cli && cp target/release/rness /rness

FROM debian:bookworm-slim
RUN apt-get update \
 && apt-get install -y --no-install-recommends ca-certificates curl git jq procps \
 && rm -rf /var/lib/apt/lists/*
COPY --from=build /rness /usr/local/bin/rness
COPY --from=build /src/flavors/default/ /ahoy/home/.rness/

# What connects the bot to Ahoy.
COPY --from=ghcr.io/ahoy-network/ahoy:0 /ahoy /usr/local/bin/ahoy

ENV LANG=C.UTF-8
COPY . /bot
RUN mkdir -p /data && chown 1000:1000 /data

VOLUME /data
WORKDIR /data
USER 1000:1000
# rness takes its model as an argument, and the setting comes in MODEL.
# `ahoy` has to be the first process, without an init such as tini: that one
# would show the key of the bot to the agent.
ENTRYPOINT ["sh", "-c", "exec ahoy bot -- rness --acp -m \"$MODEL\""]
