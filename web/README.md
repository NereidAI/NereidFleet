<!-- Copyright (C) 2026 NereidAI; SPDX-License-Identifier: Apache-2.0 -->

# NereidFleet Console

Business-agnostic, white-labelable web console for the NereidFleet platform
API. It follows the sibling products' UI conventions: Ant Design layout
with a collapsible sidebar and version footer, i18n (English/Chinese),
help drawer, language selector, user menu, and NereidSphere ticket SSO.

## Stack

- React 18 + TypeScript (strict)
- Vite 5
- Ant Design 5, TanStack Query, React Router, i18next, zustand, axios

## Develop

The Vite dev server proxies `/v1` and `/healthz` to the Go API on
`localhost:8090` (see `vite.config.ts`).

```bash
# terminal 1: API with demo data
NEREIDFLEET_DEMO_DATA=1 NEREIDFLEET_ADAPTER=sim PORT=8090 go run ./cmd/nereidfleet-api

# terminal 2: console
cd web
npm install
npm run dev
```

`SSO_MODE=local` (default) skips login in development. With `SSO_MODE=ns`,
the console redirects to `/v1/auth/login`, which hands off to NereidSphere
ticket SSO.

## Build and check

```bash
npm run typecheck   # tsc -b --noEmit
npm run build       # typecheck + production bundle to dist/
```

## Structure

```text
src/
├── api/client.ts          # Typed axios client mirroring the Go API DTOs
├── types.ts               # Shared API types (devices, jobs, work sets, allocation)
├── store/auth.ts          # Session identity from GET /v1/auth/me
├── components/            # AppLayout, RequireAuth, PageHeader, HelpDrawer, Markdown
├── help/                  # Help document registry and drawer state
├── locales/{en,zh}.ts     # Localized UI strings including help documents
├── pages/                 # Dashboard, Devices, Jobs, WorkSets, Profile, Settings, Help, Login
├── utils/                 # Version footer and locale-aware timestamp formatting
├── App.tsx
└── main.tsx
```

## Deployment

The production image is a static nginx container built by
`deploy/images/frontend/Dockerfile` (`ghcr.io/nereidai/nereidfleet-frontend`).
Path splitting between the API and console happens at the Ingress; the dev
compose stack uses `deploy/compose/nginx.dev.conf` to proxy `/v1`.
