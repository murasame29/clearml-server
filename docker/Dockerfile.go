# syntax=docker/dockerfile:1
ARG GO_VERSION=1.27
ARG WEB_IMAGE=clearml/server:latest

FROM golang:${GO_VERSION}-alpine AS build
WORKDIR /src
COPY go.mod go.sum ./
RUN --mount=type=cache,target=/go/pkg/mod go mod download
COPY . .
ENV CGO_ENABLED=0 GOFLAGS=-trimpath
RUN --mount=type=cache,target=/go/pkg/mod --mount=type=cache,target=/root/.cache/go-build \
    for c in apiserver fileserver webserver async-delete; do \
      go build -ldflags="-s -w" -o /out/$c ./cmd/$c || exit 1; \
    done

# Web assets come from the existing Python-stack image.
FROM ${WEB_IMAGE} AS web_assets

FROM alpine:3.22 AS base
RUN apk add --no-cache ca-certificates tzdata \
    && addgroup -g 10001 -S clearml && adduser -u 10001 -S -G clearml clearml \
    && mkdir -p /mnt/fileserver /var/log/clearml /opt/clearml/config \
    && chown -R clearml:clearml /mnt/fileserver /var/log/clearml /opt/clearml
USER 10001:10001

FROM base AS apiserver
COPY --from=build /out/apiserver /usr/local/bin/apiserver
EXPOSE 8008
ENTRYPOINT ["/usr/local/bin/apiserver"]

FROM base AS fileserver
COPY --from=build /out/fileserver /usr/local/bin/fileserver
EXPOSE 8081
VOLUME ["/mnt/fileserver"]
ENTRYPOINT ["/usr/local/bin/fileserver"]

FROM base AS webserver
COPY --from=build /out/webserver /usr/local/bin/webserver
COPY --from=web_assets --chown=10001:10001 /usr/share/nginx/html /usr/share/clearml/web
COPY --from=web_assets --chown=10001:10001 /usr/share/nginx/widgets /usr/share/clearml/widgets
ENV CLEARML_WEB_LISTEN_ADDRESS=0.0.0.0:8080
EXPOSE 8080
ENTRYPOINT ["/usr/local/bin/webserver"]

FROM base AS async-delete
COPY --from=build /out/async-delete /usr/local/bin/async-delete
ENTRYPOINT ["/usr/local/bin/async-delete"]
