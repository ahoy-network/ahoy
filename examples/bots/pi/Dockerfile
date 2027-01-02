FROM node:22-bookworm-slim

RUN apt-get update \
 && apt-get install -y --no-install-recommends ca-certificates curl git jq procps \
 && rm -rf /var/lib/apt/lists/*

# Pi, and what makes it speak ACP. Another adapter, `pi-acp`, does not give Pi
# the tools of Ahoy, so a bot with it could not answer.
RUN npm install -g @earendil-works/pi-coding-agent@1.12.0 @openma/pi-acp@0.1.9

# What connects the bot to Ahoy.
COPY --from=ghcr.io/ahoy-network/ahoy:0 /ahoy /usr/local/bin/ahoy

# The adapter does not look for Pi beside itself: it has to be told where it is.
ENV PI_ACP_PI_PACKAGE_DIR=/usr/local/lib/node_modules/@earendil-works/pi-coding-agent \
    PI_OFFLINE=1 LANG=C.UTF-8

# In /ahoy/home goes what the program needs in its home, and in /bot what it knows.
COPY pi-settings.json /ahoy/home/.pi/agent/settings.json
COPY ahoy-tools.js /ahoy/home/.pi/agent/extensions/ahoy-tools.js
COPY . /bot
RUN mkdir -p /data && chown 1000:1000 /data

VOLUME /data
WORKDIR /data
USER 1000:1000
# Pi takes its model as an argument, and the setting comes in MODEL.
# `ahoy` has to be the first process, without an init such as tini: that one
# would show the key of the bot to the agent.
ENTRYPOINT ["sh", "-c", "exec ahoy bot -- openma-pi-acp --model \"$MODEL\""]
