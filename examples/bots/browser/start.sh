#!/bin/sh
# Starts the screen and Chrome, and then the bot.
set -eu
export DISPLAY=:1
mkdir -p /data/chrome /data/files /data/work
mkdir -p /tmp/.X11-unix && chmod 1777 /tmp/.X11-unix
ln -sfn /bot/mcp.json /data/work/.mcp.json
ln -sfn /data/files /data/work/files
rm -f /data/chrome/profile/Singleton* # left by a sudden stop

Xvfb :1 -screen 0 1280x800x24 -nolisten tcp >/tmp/xvfb.log 2>&1 &
for _ in $(seq 50); do [ -S /tmp/.X11-unix/X1 ] && break; sleep 0.1; done

# Chrome is opened again if it closes. The container is its sandbox.
while :; do
  HOME=/data/chrome chromium --no-sandbox --disable-dev-shm-usage --disable-gpu --no-first-run --hide-crash-restore-bubble --test-type \
    --user-data-dir=/data/chrome/profile --window-size=1280,800 --window-position=0,0 \
    --remote-debugging-address=127.0.0.1 --remote-debugging-port=9222 \
    about:blank >/tmp/chrome.log 2>&1 || true
  sleep 1
done &

# The screen only listens inside of the container: Ahoy reaches it there.
x11vnc -display :1 -localhost -rfbport 5900 -forever -shared -nopw -quiet >/tmp/vnc.log 2>&1 &
websockify --web /usr/share/novnc 127.0.0.1:6080 127.0.0.1:5900 >/tmp/novnc.log 2>&1 &

# The links of one use: the tool of the agent and the page they open.
while :; do node /bot/links.mjs >/tmp/links.log 2>&1 || true; sleep 1; done &

exec "$@"
