# syntax=docker/dockerfile:1
# Builds the AWS authentication test proxies. Context: repository root.
FROM golang:1.27-alpine AS build
WORKDIR /src
COPY go.mod go.sum ./
RUN --mount=type=cache,target=/go/pkg/mod go mod download
COPY test/awsmock ./test/awsmock
COPY internal ./internal
COPY pkg ./pkg
ENV CGO_ENABLED=0 GOFLAGS=-trimpath
RUN --mount=type=cache,target=/go/pkg/mod --mount=type=cache,target=/root/.cache/go-build \
    for c in docdbproxy valkeyproxy sigv4proxy; do go build -ldflags="-s -w" -o /out/$c ./test/awsmock/cmd/$c || exit 1; done

FROM alpine:3.22
COPY --from=build /out/ /usr/local/bin/
USER 65532:65532
