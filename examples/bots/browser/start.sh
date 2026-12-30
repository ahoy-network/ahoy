#!/bin/sh
# Starts the screen and Chrome, and becomes the bot. `ahoy` has to be the first
# process: it hides its key from the agent, and an init such as tini, or a loop
# left here, would show it.
set -eu
mkdir -p /data/chrome /data/files /data/work
ln -sfn /bot/mcp.json /data/work/.mcp.json
ln -sfn /data/files /data/work/files
env -u AHOY_TOKEN -u ANTHROPIC_API_KEY /bot/services.sh &

# The agent looks for its tools when it starts, and one of them is in Chrome.
for _ in $(seq 100); do
  curl -s -o /dev/null http://127.0.0.1:9222/json/version && curl -s -o /dev/null http://127.0.0.1:8000/ && break
  sleep 0.1
done

exec "$@"
