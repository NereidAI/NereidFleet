// Copyright (C) 2026 NereidAI
// SPDX-License-Identifier: Apache-2.0

package auth

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

func TestSessionRoundTripAndTamper(t *testing.T) {
	now := time.Date(2026, 12, 27, 10, 0, 0, 0, time.UTC)
	identity := Identity{
		Sub: "sub-1", Email: "alice@example.com", Name: "Alice",
		PreferredUsername: "alice", Roles: []string{"user", "operator"},
	}
	token, err := SignSession("secret", identity, time.Hour, now)
	if err != nil {
		t.Fatalf("sign: %v", err)
	}
	got, ok := ReadSession("secret", token, now.Add(30*time.Minute))
	if !ok {
		t.Fatal("valid session rejected")
	}
	if got.Sub != identity.Sub || got.Email != identity.Email || len(got.Roles) != 2 {
		t.Fatalf("identity mismatch: %+v", got)
	}
	if _, ok := ReadSession("other-secret", token, now); ok {
		t.Fatal("session accepted with wrong secret")
	}
	if _, ok := ReadSession("secret", token, now.Add(2*time.Hour)); ok {
		t.Fatal("expired session accepted")
	}
	if _, ok := ReadSession("secret", "garbage", now); ok {
		t.Fatal("malformed session accepted")
	}
}

func TestSafeRedirectTo(t *testing.T) {
	cases := map[string]string{
		"":                     "/",
		"/":                    "/",
		"/devices/42":          "/devices/42",
		"/\\evil.example":      "/",
		"//evil.example":       "/",
		"https://evil.example": "/",
		"relative":             "/",
		"/ok\r\nLocation: x":   "/",
		"/ok\x00evil":          "/",
		"/ok\t":                "/",
		"/ok\\backslash":       "/",
		"/jobs?tab=active":     "/jobs?tab=active",
	}
	for input, want := range cases {
		if got := SafeRedirectTo(input); got != want {
			t.Errorf("SafeRedirectTo(%q) = %q, want %q", input, got, want)
		}
	}
}

func TestValidateCallbackPath(t *testing.T) {
	valid := []string{"/auth/ns-callback", "/v1/auth/ns-callback", "/custom/callback"}
	for _, path := range valid {
		if err := ValidateCallbackPath(path); err != nil {
			t.Errorf("ValidateCallbackPath(%q) unexpected error: %v", path, err)
		}
	}
	invalid := []string{"", "auth/callback", "//evil.example/auth", "https://evil.example/auth", "/auth/ns-callback?x=1", "/auth/#frag", "/auth\\ns", "/auth/\r\nns"}
	for _, path := range invalid {
		if err := ValidateCallbackPath(path); err == nil {
			t.Errorf("ValidateCallbackPath(%q) expected error", path)
		}
	}
}

func TestConfigValidateFailClosed(t *testing.T) {
	base := Config{
		Mode: ModeNS, NSBaseURL: "https://sphere.example.org",
		ProductID: "nereidfleet", ClientSecret: "client-secret",
		SessionSecret: "session-secret",
	}
	if err := base.Validate(); err != nil {
		t.Fatalf("valid ns config rejected: %v", err)
	}
	cases := map[string]Config{
		"missing base url":       {Mode: ModeNS, ClientSecret: "c", SessionSecret: "s"},
		"missing client secret":  {Mode: ModeNS, NSBaseURL: "https://sphere.example.org", SessionSecret: "s"},
		"missing session secret": {Mode: ModeNS, NSBaseURL: "https://sphere.example.org", ClientSecret: "c"},
		"invalid callback":       {Mode: ModeNS, NSBaseURL: "https://sphere.example.org", ClientSecret: "c", SessionSecret: "s", CallbackPath: "//evil.example/cb"},
	}
	for name, cfg := range cases {
		if err := cfg.Validate(); err == nil {
			t.Errorf("%s: expected validation error", name)
		}
	}
	local := Config{Mode: ModeLocal}
	if err := local.Validate(); err != nil {
		t.Fatalf("local mode should validate with defaults: %v", err)
	}
	if local.Normalize().SessionSecret == "" {
		t.Fatal("local mode normalized session secret is empty")
	}
	if got := (Config{Mode: ModeNS}).Normalize().SessionSecret; got != "" {
		t.Fatalf("ns mode must not fall back to dev session secret, got %q", got)
	}
}

func TestSignAndReadSessionRequireSecret(t *testing.T) {
	now := time.Now()
	if _, err := SignSession("", Identity{Sub: "u1"}, time.Hour, now); err == nil {
		t.Fatal("SignSession accepted empty secret")
	}
	if _, ok := ReadSession("", "payload.sig", now); ok {
		t.Fatal("ReadSession accepted empty secret")
	}
}

func TestEntryURLAndLogoutURL(t *testing.T) {
	cfg := Config{NSBaseURL: "https://sphere.example.org/", ProductID: "nereidfleet"}.Normalize()
	if got := cfg.EntryURL("/devices/42"); got != "https://sphere.example.org/auth/enter/nereidfleet?to=%2Fdevices%2F42" {
		t.Fatalf("entry url = %q", got)
	}
	if got := cfg.LogoutURL(); got != "https://sphere.example.org/auth/logout" {
		t.Fatalf("logout url = %q", got)
	}
	empty := Config{}.Normalize()
	if empty.EntryURL("/") != "/" || empty.LogoutURL() != "/" {
		t.Fatal("unconfigured NS must fall back to local paths")
	}
}

func TestVerifyTicketExchangesWithNS(t *testing.T) {
	var gotClientID, gotSecret, gotTicket string
	ns := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/v1/auth/ticket/verify" || r.Method != http.MethodPost {
			t.Errorf("unexpected request %s %s", r.Method, r.URL.Path)
		}
		gotClientID = r.Header.Get("X-NS-Client-Id")
		gotSecret = r.Header.Get("X-NS-Client-Secret")
		var body struct {
			Ticket string `json:"ticket"`
		}
		_ = json.NewDecoder(r.Body).Decode(&body)
		gotTicket = body.Ticket
		if body.Ticket != "valid-ticket" {
			w.WriteHeader(http.StatusBadRequest)
			_, _ = w.Write([]byte(`{"error":{"code":"TICKET_INVALID","message":"invalid"}}`))
			return
		}
		_, _ = w.Write([]byte(`{"identity":{"sub":"u1","email":"a@example.com","name":"Alice","preferred_username":"alice","roles":["operator"]},"to":"/devices"}`))
	}))
	defer ns.Close()

	cfg := Config{
		Mode: ModeNS, NSBaseURL: ns.URL, ProductID: "nereidfleet",
		ClientSecret: "shared-secret", SessionSecret: "session-secret",
	}
	result, err := VerifyTicket(context.Background(), cfg, "valid-ticket")
	if err != nil {
		t.Fatalf("verify: %v", err)
	}
	if gotClientID != "nereidfleet" || gotSecret != "shared-secret" || gotTicket != "valid-ticket" {
		t.Fatalf("NS request headers/body mismatch: %q %q %q", gotClientID, gotSecret, gotTicket)
	}
	identity := result.Identity
	if identity.Sub != "u1" || len(identity.Roles) != 1 || identity.Roles[0] != "operator" {
		t.Fatalf("identity mismatch: %+v", identity)
	}
	if result.To != "/devices" {
		t.Fatalf("to = %q, want /devices", result.To)
	}

	if _, err := VerifyTicket(context.Background(), cfg, "bad-ticket"); err == nil {
		t.Fatal("rejected ticket must return error")
	}
	if _, err := VerifyTicket(context.Background(), cfg, ""); err == nil {
		t.Fatal("empty ticket must return error")
	}
}
