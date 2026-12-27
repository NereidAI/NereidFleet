// Copyright (C) 2026 NereidAI
// SPDX-License-Identifier: Apache-2.0

package api

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/nereidai/nereidfleet/internal/adapter/fake"
	"github.com/nereidai/nereidfleet/internal/auth"
	"github.com/nereidai/nereidfleet/internal/domain"
	"github.com/nereidai/nereidfleet/internal/service"
	"github.com/nereidai/nereidfleet/internal/store"
)

func newAuthTestServer(authCfg auth.Config) *Server {
	robots := []domain.Robot{
		{
			ID: "r1", LinkDeviceID: "d1", Name: "r1", Class: domain.ClassWheeled,
			Capabilities: []domain.CapabilityProfile{domain.ProfileRobotBase, domain.ProfileRobotNav},
		},
	}
	adapter := fake.New(robots)
	robotService := service.NewRobotService(adapter)
	jobService := service.NewJobService(robotService, adapter, store.NewMemoryJobStore(), newTestRegistry(), nil)
	return NewServerWithOptions(robotService, jobService, Options{Auth: authCfg})
}

func TestAuthLocalModeExposesBreakGlassIdentity(t *testing.T) {
	srv := newTestServer()
	req := httptest.NewRequest(http.MethodGet, "/v1/auth/me", nil)
	rec := httptest.NewRecorder()
	srv.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("auth/me code = %d body=%s", rec.Code, rec.Body.String())
	}
	var me authMeDTO
	if err := json.Unmarshal(rec.Body.Bytes(), &me); err != nil {
		t.Fatal(err)
	}
	if me.Mode != "local" || me.Sub != "admin" || len(me.Roles) != 1 {
		t.Fatalf("unexpected local identity: %+v", me)
	}
}

func TestAuthNSModeRequiresSession(t *testing.T) {
	srv := newAuthTestServer(auth.Config{
		Mode: auth.ModeNS, NSBaseURL: "https://sphere.example.org",
		ProductID: "nereidfleet", ClientSecret: "secret", SessionSecret: "session-secret",
	})
	for _, path := range []string{"/v1/robots", "/v1/devices", "/v1/auth/me"} {
		req := httptest.NewRequest(http.MethodGet, path, nil)
		rec := httptest.NewRecorder()
		srv.ServeHTTP(rec, req)
		if rec.Code != http.StatusUnauthorized {
			t.Fatalf("%s code = %d, want 401", path, rec.Code)
		}
	}
	req := httptest.NewRequest(http.MethodGet, "/healthz", nil)
	rec := httptest.NewRecorder()
	srv.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("healthz must stay public, code = %d", rec.Code)
	}
}

func TestAuthNSLoginRedirectsToSphere(t *testing.T) {
	srv := newAuthTestServer(auth.Config{
		Mode: auth.ModeNS, NSBaseURL: "https://sphere.example.org",
		ProductID: "nereidfleet", ClientSecret: "secret",
	})
	req := httptest.NewRequest(http.MethodGet, "/v1/auth/login?to=/devices/42", nil)
	rec := httptest.NewRecorder()
	srv.ServeHTTP(rec, req)
	if rec.Code != http.StatusFound {
		t.Fatalf("login code = %d", rec.Code)
	}
	loc := rec.Header().Get("Location")
	if !strings.HasPrefix(loc, "https://sphere.example.org/auth/enter/nereidfleet?") ||
		!strings.Contains(loc, "to=%2Fdevices%2F42") {
		t.Fatalf("unexpected login redirect: %s", loc)
	}
}

func TestAuthNSCallbackVerifiesTicketAndCreatesSession(t *testing.T) {
	ns := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/v1/auth/ticket/verify" {
			http.NotFound(w, r)
			return
		}
		if r.Header.Get("X-NS-Client-Id") != "nereidfleet" ||
			r.Header.Get("X-NS-Client-Secret") != "secret" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		var body struct {
			Ticket string `json:"ticket"`
		}
		_ = json.NewDecoder(r.Body).Decode(&body)
		if body.Ticket != "good" {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		_, _ = w.Write([]byte(`{"identity":{"sub":"u1","email":"alice@example.com","name":"Alice","preferred_username":"alice","roles":["operator"]},"to":"/jobs"}`))
	}))
	defer ns.Close()

	srv := newAuthTestServer(auth.Config{
		Mode: auth.ModeNS, NSBaseURL: ns.URL,
		ProductID: "nereidfleet", ClientSecret: "secret", SessionSecret: "session-secret",
	})

	req := httptest.NewRequest(http.MethodGet, "/v1/auth/ns-callback?ticket=good&to=/jobs", nil)
	rec := httptest.NewRecorder()
	srv.ServeHTTP(rec, req)
	if rec.Code != http.StatusFound {
		t.Fatalf("callback code = %d body=%s", rec.Code, rec.Body.String())
	}
	if loc := rec.Header().Get("Location"); loc != "/jobs" {
		t.Fatalf("callback redirect = %q, want /jobs", loc)
	}
	cookies := rec.Result().Cookies()
	var session *http.Cookie
	for _, c := range cookies {
		if c.Name == auth.SessionCookie {
			session = c
		}
	}
	if session == nil || session.Value == "" || !session.HttpOnly {
		t.Fatalf("session cookie missing or insecure: %+v", cookies)
	}

	req = httptest.NewRequest(http.MethodGet, "/v1/robots", nil)
	req.AddCookie(session)
	rec = httptest.NewRecorder()
	srv.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("authenticated robots code = %d body=%s", rec.Code, rec.Body.String())
	}

	req = httptest.NewRequest(http.MethodGet, "/v1/auth/me", nil)
	req.AddCookie(session)
	rec = httptest.NewRecorder()
	srv.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("auth/me code = %d", rec.Code)
	}
	var me authMeDTO
	if err := json.Unmarshal(rec.Body.Bytes(), &me); err != nil {
		t.Fatal(err)
	}
	if me.Sub != "u1" || me.Mode != "ns" || me.PreferredUsername != "alice" {
		t.Fatalf("unexpected identity: %+v", me)
	}

	// A rejected ticket bounces back to NS login without a session.
	req = httptest.NewRequest(http.MethodGet, "/v1/auth/ns-callback?ticket=bad&to=/jobs", nil)
	rec = httptest.NewRecorder()
	srv.ServeHTTP(rec, req)
	if rec.Code != http.StatusFound || !strings.Contains(rec.Header().Get("Location"), "/auth/enter/nereidfleet") {
		t.Fatalf("bad ticket redirect = %d %q", rec.Code, rec.Header().Get("Location"))
	}
	for _, c := range rec.Result().Cookies() {
		if c.Name == auth.SessionCookie {
			t.Fatalf("bad ticket must not set session cookie: %+v", c)
		}
	}
}

func TestAuthLogoutRedirectsToNS(t *testing.T) {
	srv := newAuthTestServer(auth.Config{
		Mode: auth.ModeNS, NSBaseURL: "https://sphere.example.org",
		ProductID: "nereidfleet", ClientSecret: "secret",
	})
	req := httptest.NewRequest(http.MethodGet, "/v1/auth/logout", nil)
	rec := httptest.NewRecorder()
	srv.ServeHTTP(rec, req)
	if rec.Code != http.StatusFound || rec.Header().Get("Location") != "https://sphere.example.org/auth/logout" {
		t.Fatalf("logout = %d %q", rec.Code, rec.Header().Get("Location"))
	}
}
