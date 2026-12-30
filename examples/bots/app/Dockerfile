FROM node:24-bookworm-slim

RUN apt-get update \
 && apt-get install -y --no-install-recommends ca-certificates curl git jq procps \
 && rm -rf /var/lib/apt/lists/*

# Claude Code, and what makes it speak ACP.
RUN npm install -g @anthropic-ai/claude-code@2.1.355 @agentclientprotocol/claude-agent-acp@0.120.1

# What connects the bot to Ahoy.
COPY --from=ghcr.io/ahoy-network/ahoy:0 /ahoy /usr/local/bin/ahoy

ENV DISABLE_AUTOUPDATER=1 LANG=C.UTF-8

# The hook is in the settings of Claude Code. The application is in /bot.
COPY claude-settings.json /ahoy/home/.claude/settings.json
COPY . /bot
RUN mkdir -p /data && chown 1000:1000 /data && chmod 755 /bot/start.sh /bot/services.sh

VOLUME /data
WORKDIR /data
USER 1000:1000
ENTRYPOINT ["/bot/start.sh"]
CMD ["ahoy", "bot", "--", "claude-agent-acp"]
