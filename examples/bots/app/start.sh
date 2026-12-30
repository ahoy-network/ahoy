#!/bin/sh
# Starts the application, and becomes the bot. `ahoy` has to be the first
# process: it hides its key from the agent, and an init such as tini, or a loop
# left here, would show it.
set -eu
mkdir -p /data/app /data/work
ln -sfn /bot/mcp.json /data/work/.mcp.json
env -u AHOY_TOKEN -u ANTHROPIC_API_KEY /bot/services.sh &

# The agent looks for its tools when it starts.
for _ in $(seq 50); do
  curl -s -o /dev/null http://127.0.0.1:3000/ && break
  sleep 0.1
done

exec "$@"
