// Copyright (C) 2026 NereidAI
// SPDX-License-Identifier: Apache-2.0

package api

import (
	"net/http"
	"strings"

	"github.com/nereidai/nereidfleet/internal/apidocs"
)

const docsRoot = "/api/docs/"

const swaggerUIHTML = `<!DOCTYPE html>
<html lang="en">
<head>
  <meta charset="utf-8">
  <meta name="viewport" content="width=device-width, initial-scale=1">
  <link rel="icon" href="/api/docs/favicon.png" type="image/png">
  <link rel="stylesheet" href="/api/docs/swagger-ui.css">
  <title>NereidFleet API Docs</title>
  <style>
    body { margin: 0; }
  </style>
</head>
<body>
  <div id="swagger-ui"></div>
  <script src="/api/docs/swagger-ui-bundle.js" charset="utf-8"></script>
  <script>
    window.onload = function () {
      window.ui = SwaggerUIBundle({
        url: "/api/docs/openapi.json",
        dom_id: "#swagger-ui",
        deepLinking: true,
        persistAuthorization: true,
        presets: [SwaggerUIBundle.presets.apis],
        layout: "BaseLayout"
      });
    };
  </script>
</body>
</html>`

func (s *Server) registerDocsRoutes() {
	s.mux.HandleFunc("GET /api/docs", s.serveAPIDocs)
	s.mux.HandleFunc("GET /api/docs/", s.serveAPIDocsAsset)
}

func (s *Server) serveAPIDocs(w http.ResponseWriter, _ *http.Request) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	_, _ = w.Write([]byte(swaggerUIHTML))
}

func (s *Server) serveAPIDocsAsset(w http.ResponseWriter, r *http.Request) {
	relative := strings.TrimPrefix(r.URL.Path, docsRoot)
	if relative == "" {
		s.serveAPIDocs(w, r)
		return
	}
	if relative == "openapi.json" {
		writeJSON(w, http.StatusOK, s.openAPIDocument())
		return
	}
	assets, err := apidocs.AssetFS()
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "docs assets unavailable"})
		return
	}
	http.StripPrefix(docsRoot, http.FileServerFS(assets)).ServeHTTP(w, r)
}
