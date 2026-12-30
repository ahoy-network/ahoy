FROM golang:1.26-alpine AS build
WORKDIR /src
COPY go.mod main.go ./
RUN CGO_ENABLED=0 go build -o /tiny .

FROM alpine:3.22
COPY --from=build /tiny /usr/local/bin/tiny

# What connects the bot to Ahoy.
COPY --from=ghcr.io/ahoy-network/ahoy:0 /ahoy /usr/local/bin/ahoy

COPY . /bot
RUN mkdir -p /data && chown 1000:1000 /data

VOLUME /data
WORKDIR /data
USER 1000:1000
# `ahoy` is the first process, without an init such as tini: that one would show
# the key of the bot to the agent.
ENTRYPOINT ["ahoy", "bot", "--", "tiny"]
