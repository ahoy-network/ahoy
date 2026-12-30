#!/bin/sh
# Starts the application, and then the bot.
set -eu
mkdir -p /data/app /data/work
ln -sfn /bot/mcp.json /data/work/.mcp.json

# It is opened again if it closes. It does not get the keys of the bot.
while :; do
  env -u AHOY_TOKEN -u ANTHROPIC_API_KEY node --disable-warning=ExperimentalWarning /bot/app.mjs || true
  sleep 1
done &

# The agent looks for its tools when it starts.
for _ in $(seq 50); do
  curl -s -o /dev/null http://127.0.0.1:3000/ && break
  sleep 0.1
done

exec "$@"
