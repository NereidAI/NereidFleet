# Copyright (C) 2026 NereidAI
# SPDX-License-Identifier: Apache-2.0

# syntax=docker/dockerfile:1

# NereidFleet API image. Published as ghcr.io/nereidai/nereidfleet-backend.
# Build context MUST be the repository root:
#   docker buildx build -f deploy/images/backend/Dockerfile --load -t nereidfleet-backend:0.0.0-dev .
# Base images default to public coordinates; registry mirrors may be
# injected via build args, never committed.

ARG GOLANG_BASE=golang:1.27.3-alpine3.24
ARG RUNTIME_BASE=alpine:3.24.4

FROM --platform=$BUILDPLATFORM ${GOLANG_BASE} AS build
ARG GOPROXY=""
ENV GOPROXY=${GOPROXY}
WORKDIR /src
RUN apk add --no-cache ca-certificates
COPY go.mod go.sum* ./
RUN go mod download
COPY . .
ARG VERSION=0.0.0-dev
ARG GIT_SHA=unknown
ARG TARGETOS=linux
ARG TARGETARCH
RUN CGO_ENABLED=0 GOOS=${TARGETOS} GOARCH=${TARGETARCH:-$(go env GOARCH)} go build -trimpath \
    -ldflags "-s -w -X github.com/nereidai/nereidfleet/internal/version.Version=${VERSION} -X github.com/nereidai/nereidfleet/internal/version.GitSHA=${GIT_SHA}" \
    -o /out/nereidfleet-api ./cmd/nereidfleet-api

FROM ${RUNTIME_BASE}
ARG VERSION=0.0.0-dev
ARG GIT_SHA=unknown
ARG BUILD_DATE=""
LABEL org.opencontainers.image.title="nereidfleet-backend" \
      org.opencontainers.image.description="NereidFleet robot fleet management API" \
      org.opencontainers.image.version="${VERSION}" \
      org.opencontainers.image.revision="${GIT_SHA}" \
      org.opencontainers.image.created="${BUILD_DATE}" \
      org.opencontainers.image.licenses="Apache-2.0" \
      org.opencontainers.image.source="https://github.com/NereidAI/NereidFleet"
COPY --from=build /etc/ssl/certs/ca-certificates.crt /etc/ssl/certs/ca-certificates.crt
COPY --from=build /out/nereidfleet-api /usr/local/bin/nereidfleet-api
COPY LICENSE NOTICE /licenses/
ENV SSL_CERT_FILE=/etc/ssl/certs/ca-certificates.crt
USER 65532:65532
EXPOSE 8090
ENTRYPOINT ["/usr/local/bin/nereidfleet-api"]
