# NereidFleet

[![CI](https://github.com/NereidAI/NereidFleet/actions/workflows/ci.yml/badge.svg)](https://github.com/NereidAI/NereidFleet/actions/workflows/ci.yml)
[![Dev Images](https://github.com/NereidAI/NereidFleet/actions/workflows/publish-dev.yml/badge.svg)](https://github.com/NereidAI/NereidFleet/actions/workflows/publish-dev.yml)
[![DCO](https://github.com/NereidAI/NereidFleet/actions/workflows/dco.yml/badge.svg)](https://github.com/NereidAI/NereidFleet/actions/workflows/dco.yml)
[![License](https://img.shields.io/github/license/NereidAI/NereidFleet)](LICENSE)
[![Architectures](https://img.shields.io/badge/arch-amd64%20%7C%20arm64-627185?logo=linux&logoColor=white)](https://github.com/NereidAI/NereidFleet/actions/workflows/release.yml)
[![Go](https://img.shields.io/badge/go-1.27.3-00ADD8?logo=go&logoColor=white)](go.mod)
[![Node](https://img.shields.io/badge/node-%3E%3D24-339933?logo=node.js&logoColor=white)](web/package.json)
[![React](https://img.shields.io/badge/React-18-61DAFB?logo=react&logoColor=black)](web/package.json)
[![Ant Design](https://img.shields.io/badge/Ant%20Design-5-0170FE?logo=antdesign&logoColor=white)](web/package.json)
[![TypeScript](https://img.shields.io/badge/TypeScript-5-3178C6?logo=typescript&logoColor=white)](web/package.json)
[![Vite](https://img.shields.io/badge/Vite-5-646CFF?logo=vite&logoColor=white)](web/package.json)
[![Conventional Commits](https://img.shields.io/badge/Conventional%20Commits-1.0.0-fe519e?logo=conventionalcommits&logoColor=white)](https://www.conventionalcommits.org/)
[![GHCR backend](https://img.shields.io/badge/GHCR-backend-2496ED?logo=docker&logoColor=white)](https://github.com/NereidAI/NereidFleet/pkgs/container/nereidfleet-backend)
[![GHCR frontend](https://img.shields.io/badge/GHCR-frontend-2496ED?logo=docker&logoColor=white)](https://github.com/NereidAI/NereidFleet/pkgs/container/nereidfleet-frontend)

> **NereidFleet** — an open-source, business-agnostic fleet management platform for embodied-intelligence robot fleets.

## Overview

NereidFleet provides **Management**, **Control**, and **Collaboration** capabilities for heterogeneous robot fleets:

- **Management**: device registry, capabilities, snapshots, zones, and audit trail.
- **Control**: deterministic device allocation, job dispatch, cancellation, and reconciliation of execution events.
- **Collaboration**: work requests, work sets, assignment explanations, and extension points for vertical applications.

The framework keeps business logic out of the core: vertical applications register `JobType` definitions and integrate through the HTTP API. It is designed around an open robotics stack including ROS 2, Open-RMF, EdgeX Foundry, and Eclipse Zenoh.

### Architecture

| Layer | Technology | Role |
|---|---|---|
| Device | ROS 2 | Robot control, navigation, sensing, and safety |
| Edge | EdgeX Foundry | Device services, profiles, and edge data |
| Fleet orchestration | Open-RMF | Multi-robot scheduling and traffic coordination |
| Transport | Eclipse Zenoh | Robot-to-fleet communication |
| Platform | NereidFleet | Management API, work ledger, deterministic allocation, audit, and web console |

Transport details stay behind the `internal/port` connectivity boundary; domain logic depends only on port interfaces.

## Getting Started

### Prerequisites

- Go 1.27.3
- Node.js 24 (for the web console)
- Docker and Docker Compose (for local database and container workflows)
- Helm 3.18+ (for Kubernetes deployment)

### Run locally

```bash
# API with the scripted multi-device simulator and demo data
NEREIDFLEET_ADAPTER=sim NEREIDFLEET_DEMO_DATA=1 PORT=8090 go run ./cmd/nereidfleet-api
```

```bash
# Web console (Vite dev server proxies /v1 and /healthz to :8090)
cd web
npm install
npm run dev
```

Configuration is loaded from defaults, an optional YAML file (`NEREIDFLEET_CONFIG_FILE`), and environment overrides. See `configs/nereidfleet.example.yaml` and `.env.example` for the available keys and placeholders.

### API overview

- `GET /healthz` — liveness probe
- `GET /v1/robots`, `GET /v1/robots/{id}`, `GET /v1/robots/{id}/snapshot`
- `GET /v1/job-types`, `GET/POST /v1/jobs`, `GET /v1/jobs/{id}`, `POST /v1/jobs/{id}/cancel`
- `GET/POST /v1/devices`, `GET /v1/devices/{id}`, `GET /v1/devices/{id}/snapshots`
- `POST /v1/work-requests`, `GET /v1/work-requests/{id}`
- `POST /v1/allocation/plan`
- `GET/POST /v1/work-sets`, `GET /v1/work-sets/{id}`, `GET /v1/assignments/{id}`
- `GET /v1/openapi.json` — OpenAPI 3.1 document generated from the route descriptors
- `GET /api/docs` — embedded offline Swagger UI; `GET /api/docs/openapi.json` serves the same spec
- `GET /v1/auth/login`, `GET /v1/auth/me`, `GET /v1/auth/logout` and the configured callback path (default `/auth/ns-callback`) — SSO session endpoints

Machine routes under `/internal/v1/` require `Authorization: Bearer <token>` when `NEREIDFLEET_INTERNAL_TOKEN` is configured:

- `POST /internal/v1/events` — normalized `nereid.event/v1` event ingestion
- `POST /internal/v1/reconcile` — goal-status reconciliation
- `POST /internal/v1/sweep` — deadline timeout sweep

### Authentication

`SSO_MODE=local` is the development mode and exposes a local administrator session without a login. `SSO_MODE=ns` enables NereidSphere ticket SSO:

```bash
SSO_MODE=ns NS_BASE_URL=https://nereidsphere.example.com \
NS_CLIENT_ID=nereidfleet NS_CLIENT_SECRET=<client-secret> \
NEREIDFLEET_SESSION_SECRET=<session-secret> go run ./cmd/nereidfleet-api
```

In `ns` mode the browser signs in through `/v1/auth/login`; the backend verifies the one-time ticket server-to-server and sets a signed HttpOnly session cookie. The callback path defaults to `/auth/ns-callback` and can be overridden with `SSO_CALLBACK_PATH` / `sso.callback_path` (single-slash relative path). `SSO_MODE=ns` fails closed at startup unless `NS_BASE_URL`, `NS_CLIENT_SECRET`, and `NEREIDFLEET_SESSION_SECRET` are configured; `SSO_MODE=local` is for local development only.

Public in `ns` mode: `/healthz`, `/v1/openapi.json`, `/api/docs*`, `/v1/auth/*`, the configured callback path, and `/internal/*` (machine bearer token). Other `/v1/*` routes require the session. Minimal RBAC: authenticated users may read GET routes; `operator` or `admin` is required for job dispatch/cancel, work requests, work sets, and allocation; device registration requires `admin`. Mutating browser requests check the `Origin` header against the request host.

Dev compose (`deploy/compose/nginx.dev.conf`) and the Vite dev server proxy the `/v1/` and `/auth/` prefixes to the backend (with `/auth/login` kept on the SPA) plus `/api/docs`. The default callback `/auth/ns-callback` and any `/v1/...` callback work out of the box; a custom callback path outside those prefixes requires updating the dev proxy rules (the Helm Ingress routes the configured callback path explicitly).

Known deferred item: just-in-time persistence of a local user/role table keyed by `identity.sub` is not implemented in this slice. The validated identity snapshot and roles are carried in the signed session and refreshed at each NS login; there is no local user administration surface yet.

### Database

The API runs with an in-memory store by default. Set `NEREIDFLEET_DATABASE_URL` (or `database_url` in config) to use PostgreSQL, and apply embedded migrations explicitly:

```bash
NEREIDFLEET_DATABASE_URL=postgres://user:pass@host:5432/nereidfleet?sslmode=disable \
  go run ./cmd/nereidfleet-api migrate up
```

## Deployment

```bash
make dev-up        # Docker Compose dev stack: PostgreSQL, migrate, API, web (non-production)
make dev-down
make image          # Build the backend image locally (no push)
make image-frontend # Build the frontend image locally (no push)
make helm-lint      # Validate the Helm chart
make helm-template  # Render the Helm chart
```

- **Compose**: `deploy/compose/docker-compose.dev.yml` is a local development and demo stack.
- **Kubernetes**: `deploy/helm/nereidfleet` deploys the API and static console, runs schema migrations as explicit Helm hooks, and supports CloudNativePG (`postgresql.mode=cnpg`) or an external database (`postgresql.mode=external`). See `deploy/README.md`.
- **CI/CD**: `.github/workflows/` contains `ci.yml` (Go and web gates plus multi-arch image cache warm), `dco.yml`, `release.yml` (tag-only image and chart publication), and `publish-dev.yml` (rolling dev channel).

## Repository Layout

```text
NereidFleet/
├── cmd/
│   └── nereidfleet-api/    # Platform API entry point (serve + migrate up)
├── internal/
│   ├── domain/             # Robot, Job state machine, allocation, work ledger
│   ├── port/               # Device Connectivity Port interfaces
│   ├── adapter/            # fake, scripted sim, and compile-safe Link adapter stub
│   ├── service/            # Robot, job, event, allocation, and work-set services
│   ├── api/                # HTTP API, OpenAPI 3.1, Swagger UI, auth routes
│   ├── apidocs/            # Embedded offline Swagger UI assets
│   ├── auth/               # Ticket verification and signed sessions
│   ├── audit/              # Audit event vocabulary and sinks
│   ├── config/             # YAML + env configuration loader
│   ├── jobtype/            # JobType registry and schema validation
│   ├── store/              # Memory/Postgres stores and embedded migrations
│   └── version/
├── web/                    # React + TypeScript + Ant Design console
├── deploy/
│   ├── compose/            # Local dev compose stack
│   ├── helm/nereidfleet/   # Kubernetes chart
│   └── images/             # API and web Dockerfiles
├── .github/workflows/      # CI, DCO, release, publish-dev
├── Makefile                # build/test/vet/lint/verify/image/helm/dev targets
└── README.md
```

Vertical applications live in separate repositories and integrate through `JobType` registration, keeping this repository free of business vocabulary.

## Safety

- **E-stop is local-first**: the platform soft stop is a secondary command and is never treated as the safety-rated channel; robots retain an independent local emergency stop.
- **Least privilege**: RBAC and audit are required for remote actuation.
- **Network isolation**: control and platform domains are separated; multi-robot DDS deployments require network or peer isolation.
- **Edge autonomy**: degraded behavior on network loss is an explicit design requirement.

## Acknowledgments

NereidFleet is designed on top of open robotics and edge-computing ecosystems. We thank the maintainers and contributors of:

- [EdgeX Foundry](https://www.edgexfoundry.org/) (Apache-2.0, hosted by the Linux Foundation) — device-service, profile, and edge data framework concepts informing robot onboarding and edge integration.
- [Open-RMF](https://www.open-rmf.org/) (Apache-2.0) — reference model for multi-robot task orchestration, traffic negotiation, and fleet adapters.
- [ROS 2](https://docs.ros.org/en/jazzy/) (Apache-2.0) — robot-side control, navigation, and real-time middleware.
- [Eclipse Zenoh](https://zenoh.io/) and [zenoh-plugin-ros2dds](https://github.com/eclipse-zenoh/zenoh-plugin-ros2dds) (Apache-2.0 / EPL-2.0) — cloud-edge communication and ROS 2 DDS bridging.
- [Free Fleet](https://github.com/open-rmf/free_fleet) and [rmf-web](https://github.com/open-rmf/rmf-web) (Apache-2.0) — open reference implementations for fleet adapters and dashboards.

These projects are independent open-source efforts; their inclusion does not imply endorsement of NereidFleet or NereidAI. Third-party components retain their original licenses.

## License

Apache-2.0. See [LICENSE](LICENSE) and [NOTICE](NOTICE).
