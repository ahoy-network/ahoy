# syntax=docker/dockerfile:1

# ---- Build stage ----
FROM golang:1.26-alpine AS build

WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download

COPY . .
ARG VERSION=dev
RUN CGO_ENABLED=0 go build -trimpath \
    -ldflags="-s -w -X github.com/ahoy-network/ahoy/server/internal/bootstrap.Version=${VERSION}" \
    -o /ahoy-server ./cmd/ahoy-server

# ---- The runner of the bots: `--target runner` ----
FROM build AS build-ahoy
RUN CGO_ENABLED=0 go build -trimpath \
    -ldflags="-s -w -X github.com/ahoy-network/ahoy/server/internal/cli.Version=${VERSION}" \
    -o /ahoy ./cmd/ahoy

FROM docker:28-cli AS runner
COPY --from=build-ahoy /ahoy /usr/local/bin/ahoy
# How the localhost of the machine is called here.
ENV AHOY_RUNNER_LOCALHOST=host.docker.internal
ENTRYPOINT ["ahoy", "runner"]

# ---- Runtime stage ----
FROM alpine:3.21

RUN apk add --no-cache ca-certificates tzdata \
    && addgroup -S ahoy && adduser -S ahoy -G ahoy \
    && install -d -o ahoy -g ahoy /var/lib/ahoy/files

COPY --from=build /ahoy-server /usr/local/bin/ahoy-server

# Mount a volume here: it holds the files people and agents send.
ENV AHOY_FILES_DIR=/var/lib/ahoy/files

USER ahoy
EXPOSE 8080

# 127.0.0.1, not localhost: busybox wget does not fall back from ::1.
HEALTHCHECK --interval=10s --timeout=3s --start-period=10s --retries=3 \
    CMD ["wget", "-qO-", "http://127.0.0.1:8080/healthz"]

ENTRYPOINT ["ahoy-server"]
CMD ["serve"]
