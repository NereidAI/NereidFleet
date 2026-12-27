<!-- Copyright (C) 2026 NereidAI; SPDX-License-Identifier: Apache-2.0 -->

# Deploying NereidFleet

All deployment assets live under `deploy/`.

## Local development (Docker Compose, non-production)

```bash
cp .env.example .env        # optional; fill placeholders for your host
make dev-up                 # PostgreSQL :55432, migrate job, API :8090, web :8081
make dev-logs
make dev-down
```

The compose stack runs PostgreSQL 17, an explicit `migrate up` job, the
API with the scripted sim adapter and demo data, and the static web
console. It is a development/demo path only, not supported for production.

For host-process development run `go run ./cmd/nereidfleet-api` and
`cd web && npm run dev` (Vite proxy on :5173, API on :8090).

## Production (Kubernetes / K3s Helm chart)

The chart lives at `deploy/helm/nereidfleet`. It deploys the API and static
web console, runs schema migrations as explicit Helm hooks, and supports
both CloudNativePG-managed PostgreSQL and an external database.

```bash
# CNPG prerequisite: the CloudNativePG operator must already be installed
# cluster-wide, unless using external mode.
helm upgrade --install nereidfleet deploy/helm/nereidfleet \
  -n nereidfleet --create-namespace -f site-values.yaml
```

Site values (secrets, hostnames, storage class) belong in an untracked
`site-values.yaml`. `deploy/helm/nereidfleet/values-example.yaml` lists the
supported keys with placeholders only.

### Database modes

- `postgresql.mode=cnpg` (default): renders a CloudNativePG `Cluster` and
  its credentials Secret; the API and migrate hook use the `-rw` service
  DSN. `postgresql.password` must be supplied by the operator.
- `postgresql.mode=external`: operator supplies `postgresql.externalDSN`;
  no CNPG resources or DB secret are rendered.

### Authentication

Interactive API docs are served offline by the backend at `/api/docs` (with
`/api/docs/openapi.json`); the chart Ingress and dev compose proxy `/api/docs`
to the API service.

Production uses NereidSphere ticket SSO (`sso.mode=ns`): browser ->
`/v1/auth/login` -> NS `/auth/enter/nereidfleet` -> the configured callback
path (default `/auth/ns-callback`, override with `sso.callbackPath`) ->
server-to-server `/api/v1/auth/ticket/verify` -> signed HttpOnly session
cookie. The Ingress must route the callback path to the API service; the
default chart does this (Exact path) while `/auth/login` stays on the web
console. `/healthz`, `/v1/openapi.json`, `/api/docs*`, `/v1/auth/*`, the
configured callback path, and `/internal/*` remain public in `ns` mode.
`sso.mode=local` is the development break-glass account only and must not be
used in production. When `sso.mode=ns`, Helm rendering requires
`sso.nsBaseUrl`, `sso.clientSecret`, and `sso.sessionSecret`; when
`postgresql.mode=cnpg`, it requires `postgresql.password`. The default
`values.yaml` leaves secrets empty so rendering fails closed; supply all of
them through the untracked operator values file (see `values-example.yaml`).

Dev compose proxies the `/v1/` and `/auth/` prefixes to the API (with
`/auth/login` kept on the SPA). Default `/auth/ns-callback` and `/v1/...`
callback paths work without changes; a custom callback path outside those
prefixes requires updating `deploy/compose/nginx.dev.conf` (and the Vite dev
proxy). The Helm Ingress routes the configured callback path explicitly.

## Images

- `ghcr.io/nereidai/nereidfleet-backend` — Go API (built from
  `deploy/images/backend/Dockerfile`)
- `ghcr.io/nereidai/nereidfleet-frontend` — static nginx console (built from
  `deploy/images/frontend/Dockerfile`)

Local builds use `make image` / `make image-frontend` (three tags, no push).
Tag-only publication uses `.github/workflows/release.yml`; pushes to main
publish the rolling dev channel via `.github/workflows/publish-dev.yml`.
