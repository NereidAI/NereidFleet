<!-- Copyright (C) 2026 NereidAI; SPDX-License-Identifier: Apache-2.0 -->

# Contributing to NereidFleet

Thanks for taking the time to contribute.

## Development setup

- Go 1.27.3, matching the `go.mod` directive and the Dockerfile base image.
- golangci-lint v2.15.0 for `make lint`.
- Node.js 20+ for the web console (`web/`).
- Docker Compose and Helm for local deployment checks.

## Build and test commands

```bash
make verify        # gofmt check, go vet, go test ./..., and helm lint/template
make test          # Go unit tests
make lint          # golangci-lint
make fmt           # gofmt write
make build         # Build the API binary
make image         # Build the API image locally (no push)
make image-web     # Build the web console image locally (no push)
make helm-lint     # Validate the Helm chart
make dev-up        # Start the local Compose dev stack
make dev-down      # Stop the local Compose dev stack

cd web && npm run typecheck && npm run build
```

## Developer Certificate of Origin

Every contribution must be signed under the Developer Certificate of Origin.
Create commits with `git commit -s`, which adds a `Signed-off-by` trailer
using your configured git identity. The `Signed-off-by` trailer must match
the commit author exactly. The `DCO` GitHub Actions workflow
(`.github/workflows/dco.yml`) checks every non-merge commit in a pull request.

## SPDX license headers

Every hand-written source file starts with an SPDX header using the comment
form of its language:

- Go, shell, YAML, workflows, the Makefile, and dotfiles use the `//` or `#`
  comment form with `Copyright (C) 2026 NereidAI` and
  `SPDX-License-Identifier: Apache-2.0`.
- Markdown files use an HTML comment on the first line:
  `<!-- Copyright (C) 2026 NereidAI; SPDX-License-Identifier: Apache-2.0 -->`.
- Shell scripts place the header immediately after the shebang line.

`LICENSE` and `NOTICE` legal texts and generated lock files are exempt.

## Pull request checklist

- [ ] `make verify` and the web `typecheck`/`build` pass locally.
- [ ] Every commit carries a matching `Signed-off-by` trailer.
- [ ] New source files carry the SPDX header in the correct comment form.
- [ ] Comments, docs, and user-facing strings are English-only.
- [ ] No secrets, credentials, internal hostnames, or private network
      addresses are committed; `.env.example` contains placeholders only.
