// Copyright (C) 2026 NereidAI
// SPDX-License-Identifier: Apache-2.0

package api

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"github.com/nereidai/nereidfleet/internal/auth"
)

func TestAPIDocsShellAndAssets(t *testing.T) {
	srv := newTestServer()
	for _, path := range []string{"/api/docs", "/api/docs/"} {
		rec := doRequest(srv, http.MethodGet, path, "", nil, nil)
		if rec.Code != http.StatusOK {
			t.Fatalf("%s status = %d, want 200", path, rec.Code)
		}
		body := rec.Body.String()
		if !strings.Contains(body, "swagger-ui-bundle.js") || !strings.Contains(body, "/api/docs/openapi.json") {
			t.Fatalf("%s missing Swagger UI references", path)
		}
	}
	rec := doRequest(srv, http.MethodGet, "/api/docs/swagger-ui.css", "", nil, nil)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Header().Get("Content-Type"), "css") {
		t.Fatalf("css asset status=%d content-type=%q", rec.Code, rec.Header().Get("Content-Type"))
	}
	rec = doRequest(srv, http.MethodGet, "/api/docs/does-not-exist.js", "", nil, nil)
	if rec.Code != http.StatusNotFound {
		t.Fatalf("missing asset status = %d, want 404", rec.Code)
	}
	rec = doRequest(srv, http.MethodPost, "/api/docs/openapi.json", "", nil, nil)
	if rec.Code == http.StatusOK {
		t.Fatal("POST docs spec unexpectedly returned 200")
	}
}

func TestAPIDocsSpecIsValidOpenAPIAndPublicInNSMode(t *testing.T) {
	srv := newAuthTestServer(auth.Config{
		Mode: auth.ModeNS, NSBaseURL: "https://sphere.example.org",
		ProductID: "nereidfleet", ClientSecret: "secret", SessionSecret: "session-secret",
	})
	for _, path := range []string{"/api/docs", "/api/docs/openapi.json"} {
		rec := doRequest(srv, http.MethodGet, path, "", nil, nil)
		if rec.Code != http.StatusOK {
			t.Fatalf("%s in ns mode = %d, want 200", path, rec.Code)
		}
	}
	rec := doRequest(srv, http.MethodGet, "/api/docs/openapi.json", "", nil, nil)
	var doc map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &doc); err != nil {
		t.Fatalf("docs spec is not JSON: %v", err)
	}
	if doc["openapi"] != openAPIVersion {
		t.Fatalf("openapi = %v, want %s", doc["openapi"], openAPIVersion)
	}
	paths, ok := doc["paths"].(map[string]any)
	if !ok {
		t.Fatal("docs spec missing paths")
	}
	if _, ok := paths["/v1/robots"]; !ok {
		t.Fatal("docs spec missing /v1/robots")
	}
}
