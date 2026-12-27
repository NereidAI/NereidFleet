// Copyright (C) 2026 NereidAI
// SPDX-License-Identifier: Apache-2.0

// Package apidocs embeds the vendored Swagger UI static assets so the API
// documentation works in air-gapped deployments without an external CDN.
package apidocs

import (
	"embed"
	"io/fs"
)

//go:embed swaggerui
var swaggerUIFS embed.FS

// AssetFS returns the Swagger UI static tree rooted at the swaggerui directory.
func AssetFS() (fs.FS, error) {
	return fs.Sub(swaggerUIFS, "swaggerui")
}
