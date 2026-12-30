FROM node:22-bookworm-slim

RUN apt-get update \
 && apt-get install -y --no-install-recommends ca-certificates curl git jq procps \
 && rm -rf /var/lib/apt/lists/*

# What makes Codex speak ACP. It brings the Codex that it was tried with.
RUN npm install -g @agentclientprotocol/codex-acp@2.18.0

# What connects the bot to Ahoy.
COPY --from=ghcr.io/ahoy-network/ahoy:0 /ahoy /usr/local/bin/ahoy

# It signs in with the key of the settings, and asks for no permission: the
# container is what limits it.
ENV DEFAULT_AUTH_REQUEST='{"methodId":"api-key"}' INITIAL_AGENT_MODE=agent-full-access NO_BROWSER=1 LANG=C.UTF-8

# In /ahoy/home goes what the program needs in its home, and in /bot what it knows.
COPY codex-config.toml /ahoy/home/.codex/config.toml
COPY . /bot
RUN mkdir -p /data && chown 1000:1000 /data

VOLUME /data
WORKDIR /data
USER 1000:1000
# Codex takes its model from its configuration, and the setting comes in MODEL.
# `ahoy` has to be the first process, without an init such as tini: that one
# would show the key of the bot to the agent.
ENTRYPOINT ["sh", "-c", "CODEX_CONFIG=$(jq -nc '{model: env.MODEL}') exec ahoy bot -- codex-acp"]
