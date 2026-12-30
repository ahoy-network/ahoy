# docker build -t ahoy-whatsapp connectors/whatsapp
FROM --platform=$BUILDPLATFORM golang:1.26-alpine AS build
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY *.go ./
ARG TARGETOS TARGETARCH
RUN CGO_ENABLED=0 GOOS=$TARGETOS GOARCH=$TARGETARCH go build -trimpath -ldflags "-s -w" -o /whatsapp . && mkdir /data

FROM alpine:3.22
RUN apk add --no-cache ca-certificates && adduser -D -u 10001 connector
COPY --from=build /whatsapp /usr/local/bin/whatsapp
COPY --from=build --chown=connector /data /data
USER connector
VOLUME /data
ENTRYPOINT ["whatsapp"]
