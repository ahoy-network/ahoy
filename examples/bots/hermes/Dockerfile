# The image of Hermes, with everything it brings. It is large: about 3.5 GB.
FROM nousresearch/hermes-agent:v1.1.3

# Hermes takes tools over HTTP and forgets to say so, and without that a bot
# cannot answer: https://github.com/NousResearch/hermes-agent/issues/124910
# Once a version says it, this finds nothing to change, the build stops, and it
# can go.
RUN cd /opt/hermes/acp_adapter \
 && sed -i 's/agent_capabilities=AgentCapabilities(load_session=True,/&\n                mcp_capabilities={"http": True},/' gateway_server.py \
 && test "$(grep -c mcp_capabilities gateway_server.py)" = 1

# What connects the bot to Ahoy.
COPY --from=ghcr.io/ahoy-network/ahoy:0 /ahoy /usr/local/bin/ahoy

# Its home goes in /data, which is what a bot keeps. It asks for no permission:
# the container is what limits it.
ENV HERMES_HOME=/data/home/.hermes HERMES_WRITE_SAFE_ROOT=/data HERMES_YOLO_MODE=1 LANG=C.UTF-8

# In /ahoy/home goes what the program needs in its home, and in /bot what it knows.
COPY hermes-config.yaml /ahoy/home/.hermes/config.yaml
COPY . /bot
RUN mkdir -p /data && chown 1000:1000 /data

VOLUME /data
WORKDIR /data
USER 1000:1000
# `ahoy` is the first process, in place of the init of that image: that one would
# show the key of the bot to the agent. In any other mode Hermes asks before it
# writes a file, and nobody is there to say yes.
ENTRYPOINT ["ahoy", "bot", "--mode", "dont_ask", "--", "hermes", "acp"]
