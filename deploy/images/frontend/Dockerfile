# Copyright (C) 2026 NereidAI
# SPDX-License-Identifier: Apache-2.0

# syntax=docker/dockerfile:1

# Static NereidFleet web console image. Published as
# ghcr.io/nereidai/nereidfleet-frontend. Build context MUST be the repo root:
#   docker buildx build -f deploy/images/frontend/Dockerfile --load -t nereidfleet-frontend:0.0.0-dev .

ARG NODE_BASE=node:24-alpine
ARG NGINX_BASE=nginx:alpine

FROM --platform=$BUILDPLATFORM ${NODE_BASE} AS build
ARG VERSION=0.0.0-dev
ARG GIT_SHA=unknown
ARG NPM_REGISTRY=""
WORKDIR /src/web
COPY web/package.json web/package-lock.json* ./
RUN if [ -n "$NPM_REGISTRY" ]; then npm config set registry "$NPM_REGISTRY"; fi \
    && (npm ci || npm install)
COPY web/ ./
# Dev builds stamp 0.0.0-dev-<short-sha>; release callers pass bare SemVer.
ARG VITE_APP_VERSION=${VERSION}-${GIT_SHA}
ENV VITE_APP_VERSION=${VITE_APP_VERSION}
RUN npm run build

FROM ${NGINX_BASE}
ARG VERSION=0.0.0-dev
ARG GIT_SHA=unknown
ARG BUILD_DATE=""
LABEL org.opencontainers.image.title="nereidfleet-frontend" \
      org.opencontainers.image.description="NereidFleet web console" \
      org.opencontainers.image.version="${VERSION}" \
      org.opencontainers.image.revision="${GIT_SHA}" \
      org.opencontainers.image.created="${BUILD_DATE}" \
      org.opencontainers.image.licenses="Apache-2.0" \
      org.opencontainers.image.source="https://github.com/NereidAI/NereidFleet"
COPY LICENSE NOTICE /licenses/
COPY deploy/images/frontend/nginx.conf /etc/nginx/nginx.conf
COPY --from=build /src/web/dist /usr/share/nginx/html
EXPOSE 80
CMD ["nginx", "-g", "daemon off;"]
