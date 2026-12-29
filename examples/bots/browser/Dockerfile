FROM node:22-bookworm-slim

# Chrome, a virtual screen and what shows it in a page.
RUN apt-get update \
 && apt-get install -y --no-install-recommends \
      ca-certificates curl git jq procps tini \
      chromium xvfb x11vnc novnc websockify \
      fonts-liberation fonts-noto-color-emoji \
 && rm -rf /var/lib/apt/lists/*

# Claude Code, what makes it speak ACP, and the tools for Chrome.
RUN npm install -g \
      @anthropic-ai/claude-code@2.1.355 \
      @agentclientprotocol/claude-agent-acp@0.120.1 \
      chrome-devtools-mcp@1.17.0

# What connects the bot to Ahoy.
COPY --from=ghcr.io/ahoy-network/ahoy:0 /ahoy /usr/local/bin/ahoy

# The model is fixed: it is not in bot.yaml.
ENV ANTHROPIC_MODEL=claude-sonnet-5-5 DISABLE_AUTOUPDATER=1 LANG=C.UTF-8

# Chrome opens neither the files of the container nor what listens inside of it.
COPY chrome-policy.json /etc/chromium/policies/managed/bot.json
COPY claude-settings.json /ahoy/home/.claude/settings.json
COPY . /bot
RUN mkdir -p /data && chown 1000:1000 /data && chmod 755 /bot/start.sh

VOLUME /data
WORKDIR /data
USER 1000:1000
ENTRYPOINT ["tini", "--", "/bot/start.sh"]
CMD ["ahoy", "bot", "--", "claude-agent-acp"]
