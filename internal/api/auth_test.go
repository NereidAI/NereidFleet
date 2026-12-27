// Copyright (C) 2026 NereidAI
// SPDX-License-Identifier: Apache-2.0

package api

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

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
	deviceService := service.NewDeviceService(store.NewMemoryDeviceStore())
	return NewServerWithOptions(robotService, jobService, Options{
		Auth:    authCfg,
		Devices: deviceService,
	})
}

func sessionCookieFor(t *testing.T, secret string, identity auth.Identity) *http.Cookie {
	t.Helper()
	token, err := auth.SignSession(secret, identity, time.Hour, time.Now())
	if err != nil {
		t.Fatalf("sign session: %v", err)
	}
	return &http.Cookie{Name: auth.SessionCookie, Value: token}
}

func doRequest(srv *Server, method, target, body string, cookie *http.Cookie, headers map[string]string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(method, target, bytes.NewReader([]byte(body)))
	if body != "" {
		req.Header.Set("Content-Type", "application/json")
	}
	if cookie != nil {
		req.AddCookie(cookie)
	}
	for key, value := range headers {
		req.Header.Set(key, value)
	}
	rec := httptest.NewRecorder()
	srv.ServeHTTP(rec, req)
	return rec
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
		rec := doRequest(srv, http.MethodGet, path, "", nil, nil)
		if rec.Code != http.StatusUnauthorized {
			t.Fatalf("%s code = %d, want 401", path, rec.Code)
		}
	}
	rec := doRequest(srv, http.MethodGet, "/healthz", "", nil, nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("healthz must stay public, code = %d", rec.Code)
	}
}

func TestAuthPublicRoutesInNSMode(t *testing.T) {
	srv := newAuthTestServer(auth.Config{
		Mode: auth.ModeNS, NSBaseURL: "https://sphere.example.org",
		ProductID: "nereidfleet", ClientSecret: "secret", SessionSecret: "session-secret",
	})
	for _, path := range []string{"/healthz", "/v1/openapi.json"} {
		rec := doRequest(srv, http.MethodGet, path, "", nil, nil)
		if rec.Code != http.StatusOK {
			t.Fatalf("%s code = %d, want 200 without session in ns mode", path, rec.Code)
		}
	}
	if rec := doRequest(srv, http.MethodGet, "/v1/robots", "", nil, nil); rec.Code != http.StatusUnauthorized {
		t.Fatalf("/v1/robots code = %d, want 401 without session", rec.Code)
	}
}

func TestAuthCallbackPathIsConfigurableAndPublic(t *testing.T) {
	for _, callbackPath := range []string{"/custom/callback", "/v1/custom/callback"} {
		t.Run(callbackPath, func(t *testing.T) {
			srv := newAuthTestServer(auth.Config{
				Mode: auth.ModeNS, NSBaseURL: "https://sphere.example.org",
				ProductID: "nereidfleet", ClientSecret: "secret", SessionSecret: "session-secret",
				CallbackPath: callbackPath,
			})
			rec := doRequest(srv, http.MethodGet, callbackPath, "", nil, nil)
			if rec.Code != http.StatusBadRequest {
				t.Fatalf("custom callback without ticket code = %d, want 400 (route reachable without session)", rec.Code)
			}
			rec = doRequest(srv, http.MethodGet, "/auth/ns-callback", "", nil, nil)
			if rec.Code != http.StatusNotFound {
				t.Fatalf("default callback path should not be registered when overridden, code = %d", rec.Code)
			}
		})
	}
}

func TestAuthNSLoginRedirectsToSphere(t *testing.T) {
	srv := newAuthTestServer(auth.Config{
		Mode: auth.ModeNS, NSBaseURL: "https://sphere.example.org",
		ProductID: "nereidfleet", ClientSecret: "secret", SessionSecret: "session-secret",
	})
	rec := doRequest(srv, http.MethodGet, "/v1/auth/login?to=/devices/42", "", nil, nil)
	if rec.Code != http.StatusFound {
		t.Fatalf("login code = %d", rec.Code)
	}
	loc := rec.Header().Get("Location")
	if !strings.HasPrefix(loc, "https://sphere.example.org/auth/enter/nereidfleet?") ||
		!strings.Contains(loc, "to=%2Fdevices%2F42") {
		t.Fatalf("unexpected login redirect: %s", loc)
	}
}

func TestAuthNSCallbackVerifiesTicketAndUsesNSTo(t *testing.T) {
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
		_, _ = w.Write([]byte(`{"identity":{"sub":"u1","email":"alice@example.com","name":"Alice","preferred_username":"alice","roles":["operator"]},"to":"/from-ns"}`))
	}))
	defer ns.Close()

	srv := newAuthTestServer(auth.Config{
		Mode: auth.ModeNS, NSBaseURL: ns.URL,
		ProductID: "nereidfleet", ClientSecret: "secret", SessionSecret: "session-secret",
	})

	// The NS-returned `to` wins over the browser query parameter.
	rec := doRequest(srv, http.MethodGet, "/auth/ns-callback?ticket=good&to=/jobs", "", nil, nil)
	if rec.Code != http.StatusFound {
		t.Fatalf("callback code = %d body=%s", rec.Code, rec.Body.String())
	}
	if loc := rec.Header().Get("Location"); loc != "/from-ns" {
		t.Fatalf("callback redirect = %q, want /from-ns", loc)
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

	rec = doRequest(srv, http.MethodGet, "/v1/robots", "", session, nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("authenticated robots code = %d body=%s", rec.Code, rec.Body.String())
	}

	rec = doRequest(srv, http.MethodGet, "/v1/auth/me", "", session, nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("auth/me code = %d", rec.Code)
	}
	var me authMeDTO
	if err := json.Unmarshal(rec.Body.Bytes(), &me); err != nil {
		t.Fatal(err)
	}
	if me.Sub != "u1" || me.Mode != "ns" || me.PreferredUsername != "alice" || len(me.Roles) != 1 {
		t.Fatalf("unexpected identity: %+v", me)
	}

	// A rejected ticket bounces back to NS login without a session.
	rec = doRequest(srv, http.MethodGet, "/auth/ns-callback?ticket=bad&to=/jobs", "", nil, nil)
	if rec.Code != http.StatusFound || !strings.Contains(rec.Header().Get("Location"), "/auth/enter/nereidfleet") {
		t.Fatalf("bad ticket redirect = %d %q", rec.Code, rec.Header().Get("Location"))
	}
	for _, c := range rec.Result().Cookies() {
		if c.Name == auth.SessionCookie {
			t.Fatalf("bad ticket must not set session cookie: %+v", c)
		}
	}
}

func TestAuthCallbackFallsBackToSafeQueryToWhenNSReturnsInvalid(t *testing.T) {
	ns := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"identity":{"sub":"u2","roles":["user"]},"to":"//evil.example"}`))
	}))
	defer ns.Close()
	srv := newAuthTestServer(auth.Config{
		Mode: auth.ModeNS, NSBaseURL: ns.URL,
		ProductID: "nereidfleet", ClientSecret: "secret", SessionSecret: "session-secret",
	})
	rec := doRequest(srv, http.MethodGet, "/auth/ns-callback?ticket=t&to=/jobs", "", nil, nil)
	if rec.Code != http.StatusFound || rec.Header().Get("Location") != "/jobs" {
		t.Fatalf("callback = %d %q, want /jobs", rec.Code, rec.Header().Get("Location"))
	}

	rec = doRequest(srv, http.MethodGet, "/auth/ns-callback?ticket=t&to=/\\evil.example", "", nil, nil)
	if rec.Code != http.StatusFound || rec.Header().Get("Location") != "/" {
		t.Fatalf("unsafe fallback = %d %q, want /", rec.Code, rec.Header().Get("Location"))
	}
}

func TestAuthLogoutRedirectsToNS(t *testing.T) {
	srv := newAuthTestServer(auth.Config{
		Mode: auth.ModeNS, NSBaseURL: "https://sphere.example.org",
		ProductID: "nereidfleet", ClientSecret: "secret", SessionSecret: "session-secret",
	})
	rec := doRequest(srv, http.MethodGet, "/v1/auth/logout", "", nil, nil)
	if rec.Code != http.StatusFound || rec.Header().Get("Location") != "https://sphere.example.org/auth/logout" {
		t.Fatalf("logout = %d %q", rec.Code, rec.Header().Get("Location"))
	}
}

func TestAuthRBACMinimalRoles(t *testing.T) {
	cfg := auth.Config{
		Mode: auth.ModeNS, NSBaseURL: "https://sphere.example.org",
		ProductID: "nereidfleet", ClientSecret: "secret", SessionSecret: "session-secret",
	}
	srv := newAuthTestServer(cfg)
	userCookie := sessionCookieFor(t, "session-secret", auth.Identity{Sub: "user1", Roles: []string{"user"}})
	operatorCookie := sessionCookieFor(t, "session-secret", auth.Identity{Sub: "op1", Roles: []string{"operator"}})
	adminCookie := sessionCookieFor(t, "session-secret", auth.Identity{Sub: "admin1", Roles: []string{"admin"}})

	// Reads are allowed for any authenticated role.
	if rec := doRequest(srv, http.MethodGet, "/v1/devices", "", userCookie, nil); rec.Code != http.StatusOK {
		t.Fatalf("user GET devices = %d, want 200", rec.Code)
	}

	// Job writes require operator/admin.
	jobBody := `{"type":"demo-free","robot_id":"r1"}`
	if rec := doRequest(srv, http.MethodPost, "/v1/jobs", jobBody, userCookie, nil); rec.Code != http.StatusForbidden {
		t.Fatalf("user POST jobs = %d, want 403", rec.Code)
	}
	if rec := doRequest(srv, http.MethodPost, "/v1/jobs", jobBody, operatorCookie, nil); rec.Code != http.StatusCreated {
		t.Fatalf("operator POST jobs = %d body=%s, want 201", rec.Code, rec.Body.String())
	}

	// Device registration requires admin.
	deviceBody := `{"id":"d-new","link_device_id":"ld-new","name":"new","class":"wheeled","enabled":true,"online":true,"capability_profiles":[],"capabilities":[]}`
	if rec := doRequest(srv, http.MethodPost, "/v1/devices", deviceBody, operatorCookie, nil); rec.Code != http.StatusForbidden {
		t.Fatalf("operator POST devices = %d, want 403", rec.Code)
	}
	if rec := doRequest(srv, http.MethodPost, "/v1/devices", deviceBody, adminCookie, nil); rec.Code != http.StatusCreated {
		t.Fatalf("admin POST devices = %d body=%s, want 201", rec.Code, rec.Body.String())
	}

	// Without a session write routes still return 401.
	if rec := doRequest(srv, http.MethodPost, "/v1/jobs", jobBody, nil, nil); rec.Code != http.StatusUnauthorized {
		t.Fatalf("anonymous POST jobs = %d, want 401", rec.Code)
	}
}

func TestAuthOriginCheckForCookieMutations(t *testing.T) {
	srv := newAuthTestServer(auth.Config{
		Mode: auth.ModeNS, NSBaseURL: "https://sphere.example.org",
		ProductID: "nereidfleet", ClientSecret: "secret", SessionSecret: "session-secret",
	})
	cookie := sessionCookieFor(t, "session-secret", auth.Identity{Sub: "op", Roles: []string{"operator"}})
	rec := doRequest(srv, http.MethodPost, "http://fleet.example.com/v1/jobs", `{"type":"demo-free","robot_id":"r1"}`, cookie, map[string]string{
		"Origin": "https://evil.example",
	})
	if rec.Code != http.StatusForbidden {
		t.Fatalf("cross-origin POST = %d, want 403", rec.Code)
	}
	rec = doRequest(srv, http.MethodPost, "http://fleet.example.com/v1/jobs", `{"type":"demo-free","robot_id":"r1"}`, cookie, map[string]string{
		"Origin": "http://fleet.example.com",
	})
	if rec.Code != http.StatusCreated {
		t.Fatalf("same-origin POST = %d body=%s, want 201", rec.Code, rec.Body.String())
	}
}

func TestRequestIsHTTPSHandlesProxyChain(t *testing.T) {
	req := httptest.NewRequest(http.MethodGet, "/", nil)
	req.Header.Set("X-Forwarded-Proto", "https, http")
	if !requestIsHTTPS(req) {
		t.Fatal("comma-separated https chain must be detected")
	}
	req.Header.Set("X-Forwarded-Proto", "http")
	if requestIsHTTPS(req) {
		t.Fatal("plain http must not be detected as https")
	}
}
