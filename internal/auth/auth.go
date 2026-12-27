// Copyright (C) 2026 NereidAI
// SPDX-License-Identifier: Apache-2.0

// Package auth implements the suite SSO integration standard's mode 1
// (NereidSphere-federated tickets) for NereidFleet. The browser exchanges a
// single-use, short-lived NS ticket at our callback; we verify it server to
// server and mint a signed, expiring local session cookie. Mode "local" is
// the development/break-glass administrator and mirrors the sibling products.
package auth

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"
)

const (
	ModeLocal = "local"
	ModeNS    = "ns"

	// SessionCookie is the HttpOnly cookie carrying the signed local session.
	SessionCookie = "nereidfleet_session"

	defaultProductID     = "nereidfleet"
	defaultCallbackPath  = "/auth/ns-callback"
	defaultSessionTTL    = 8 * time.Hour
	defaultSessionSecret = "dev-only-change-me" //nolint:gosec // development break-glass default; production injects NEREIDFLEET_SESSION_SECRET
)

// Identity is the suite identity snapshot carried by an NS ticket and the
// local session payload. It intentionally matches the sibling products.
type Identity struct {
	Sub               string   `json:"sub"`
	Email             string   `json:"email"`
	Name              string   `json:"name"`
	PreferredUsername string   `json:"preferred_username"`
	Roles             []string `json:"roles"`
}

// Config holds the product-side SSO settings. Zero values normalize to the
// safe development defaults (mode local, product nereidfleet).
type Config struct {
	Mode          string
	NSBaseURL     string
	ProductID     string
	ClientSecret  string
	CallbackPath  string
	SessionSecret string
}

// Normalize fills empty fields with suite-standard defaults. The development
// session secret is only applied in local mode; ns mode must be configured
// explicitly and fails closed through Validate.
func (c Config) Normalize() Config {
	if c.Mode == "" {
		c.Mode = ModeLocal
	}
	if c.ProductID == "" {
		c.ProductID = defaultProductID
	}
	if c.CallbackPath == "" {
		c.CallbackPath = defaultCallbackPath
	}
	if c.Mode == ModeLocal && c.SessionSecret == "" {
		c.SessionSecret = defaultSessionSecret
	}
	c.NSBaseURL = strings.TrimRight(c.NSBaseURL, "/")
	return c
}

// ValidateCallbackPath enforces a single-slash rooted relative path without
// path-doubling, absolute URL components, backslashes, control characters,
// or query/fragment parts.
func ValidateCallbackPath(path string) error {
	if path == "" {
		return errors.New("callback path is required")
	}
	if !strings.HasPrefix(path, "/") || strings.HasPrefix(path, "//") {
		return fmt.Errorf("callback path %q must be a single-slash rooted relative path", path)
	}
	for _, r := range path {
		if r < 0x20 || r == 0x7f {
			return fmt.Errorf("callback path contains control characters")
		}
	}
	if strings.ContainsAny(path, "\\?#") {
		return fmt.Errorf("callback path %q contains unsupported characters", path)
	}
	parsed, err := url.Parse(path)
	if err != nil || parsed.Scheme != "" || parsed.Host != "" {
		return fmt.Errorf("callback path %q must be relative", path)
	}
	return nil
}

// Validate checks the auth configuration. In ns mode every ticket exchange
// dependency and the session signing secret must be explicitly configured;
// local mode remains the development break-glass path.
func (c Config) Validate() error {
	c = c.Normalize()
	if c.Mode != ModeLocal && c.Mode != ModeNS {
		return fmt.Errorf("unsupported sso mode %q", c.Mode)
	}
	if err := ValidateCallbackPath(c.CallbackPath); err != nil {
		return err
	}
	if c.Mode != ModeNS {
		return nil
	}
	if c.NSBaseURL == "" {
		return errors.New("sso.mode=ns requires NS_BASE_URL / sso.ns.base_url")
	}
	parsed, err := url.Parse(c.NSBaseURL)
	if err != nil || (parsed.Scheme != "http" && parsed.Scheme != "https") || parsed.Host == "" {
		return fmt.Errorf("NS_BASE_URL %q must be an absolute http(s) URL", c.NSBaseURL)
	}
	if c.ClientSecret == "" {
		return errors.New("sso.mode=ns requires NS_CLIENT_SECRET / sso.ns.client_secret")
	}
	if c.SessionSecret == "" {
		return errors.New("sso.mode=ns requires NEREIDFLEET_SESSION_SECRET / sso.session_secret")
	}
	return nil
}

// LocalIdentity is the break-glass development administrator returned in
// mode local, matching NereidPilot's local account.
func (c Config) LocalIdentity() Identity {
	return Identity{
		Sub:               "admin",
		Email:             "admin@nereidai.local",
		Name:              "Admin",
		PreferredUsername: "admin",
		Roles:             []string{"admin"},
	}
}

// EntryURL builds the browser URL that starts the NS ticket flow for a
// validated relative return path.
func (c Config) EntryURL(to string) string {
	if c.NSBaseURL == "" {
		return "/"
	}
	query := url.Values{}
	query.Set("to", SafeRedirectTo(to))
	return fmt.Sprintf("%s/auth/enter/%s?%s", c.NSBaseURL, url.PathEscape(c.ProductID), query.Encode())
}

// LogoutURL returns the browser-followable NS logout URL, or "/" when NS is
// not configured.
func (c Config) LogoutURL() string {
	if c.NSBaseURL == "" {
		return "/"
	}
	return c.NSBaseURL + "/auth/logout"
}

type sessionPayload struct {
	Sub               string   `json:"sub"`
	Email             string   `json:"email"`
	Name              string   `json:"name"`
	PreferredUsername string   `json:"preferred_username"`
	Roles             []string `json:"roles"`
	Exp               int64    `json:"exp"`
}

// SignSession mints a signed, expiring session token (base64url payload plus
// HMAC-SHA256 signature), matching the sibling product implementation.
func SignSession(secret string, identity Identity, ttl time.Duration, now time.Time) (string, error) {
	if secret == "" {
		return "", errors.New("session secret is required")
	}
	if ttl <= 0 {
		ttl = defaultSessionTTL
	}
	roles := append([]string(nil), identity.Roles...)
	if len(roles) == 0 {
		roles = []string{"user"}
	}
	payload := sessionPayload{
		Sub:               identity.Sub,
		Email:             identity.Email,
		Name:              identity.Name,
		PreferredUsername: identity.PreferredUsername,
		Roles:             roles,
		Exp:               now.Add(ttl).Unix(),
	}
	raw, err := json.Marshal(payload)
	if err != nil {
		return "", err
	}
	body := base64.RawURLEncoding.EncodeToString(raw)
	signature := sign(secret, body)
	return body + "." + signature, nil
}

// ReadSession validates the token signature and expiry.
func ReadSession(secret, token string, now time.Time) (Identity, bool) {
	if secret == "" {
		return Identity{}, false
	}
	body, signature, ok := strings.Cut(token, ".")
	if !ok || body == "" || signature == "" {
		return Identity{}, false
	}
	if !hmac.Equal([]byte(signature), []byte(sign(secret, body))) {
		return Identity{}, false
	}
	raw, err := base64.RawURLEncoding.DecodeString(body)
	if err != nil {
		return Identity{}, false
	}
	var payload sessionPayload
	if err := json.Unmarshal(raw, &payload); err != nil {
		return Identity{}, false
	}
	if payload.Sub == "" || payload.Exp < now.Unix() {
		return Identity{}, false
	}
	roles := payload.Roles
	if len(roles) == 0 {
		roles = []string{"user"}
	}
	return Identity{
		Sub:               payload.Sub,
		Email:             payload.Email,
		Name:              payload.Name,
		PreferredUsername: payload.PreferredUsername,
		Roles:             roles,
	}, true
}

func sign(secret, body string) string {
	mac := hmac.New(sha256.New, []byte(secret))
	_, _ = mac.Write([]byte(body))
	return hex.EncodeToString(mac.Sum(nil))
}

// SafeRedirectTo only allows a same-origin relative path without backslashes
// or control characters, preventing open redirects on the callback path.
func SafeRedirectTo(value string) string {
	if value == "" || !strings.HasPrefix(value, "/") || strings.HasPrefix(value, "//") {
		return "/"
	}
	for _, r := range value {
		if r < 0x20 || r == 0x7f || r == '\\' {
			return "/"
		}
	}
	parsed, err := url.Parse(value)
	if err != nil || parsed.Scheme != "" || parsed.Host != "" {
		return "/"
	}
	return value
}

type verifyResponse struct {
	Identity Identity `json:"identity"`
	To       string   `json:"to"`
}

type verifyRequest struct {
	Ticket string `json:"ticket"`
}

// TicketResult is the verified NS identity plus its validated return path.
type TicketResult struct {
	Identity Identity
	To       string
}

// VerifyTicket exchanges a single-use NS ticket server to server and returns
// the identity snapshot and the NS-supplied return path. Errors never include
// the client secret or ticket value.
func VerifyTicket(ctx context.Context, cfg Config, ticket string) (TicketResult, error) {
	cfg = cfg.Normalize()
	if err := cfg.Validate(); err != nil {
		return TicketResult{}, err
	}
	if ticket == "" {
		return TicketResult{}, errors.New("missing ticket")
	}
	body, err := json.Marshal(verifyRequest{Ticket: ticket})
	if err != nil {
		return TicketResult{}, err
	}
	endpoint := cfg.NSBaseURL + "/api/v1/auth/ticket/verify"
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(body))
	if err != nil {
		return TicketResult{}, err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-NS-Client-Id", cfg.ProductID)
	req.Header.Set("X-NS-Client-Secret", cfg.ClientSecret)

	client := &http.Client{Timeout: 10 * time.Second}
	resp, err := client.Do(req)
	if err != nil {
		return TicketResult{}, err
	}
	defer func() { _ = resp.Body.Close() }()
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return TicketResult{}, err
	}
	if resp.StatusCode != http.StatusOK {
		return TicketResult{}, fmt.Errorf("ticket verify rejected with status %d", resp.StatusCode)
	}
	var parsed verifyResponse
	if err := json.Unmarshal(raw, &parsed); err != nil {
		return TicketResult{}, fmt.Errorf("decode ticket verify response: %w", err)
	}
	identity := parsed.Identity
	if identity.Sub == "" {
		return TicketResult{}, errors.New("ticket verify response missing identity.sub")
	}
	if len(identity.Roles) == 0 {
		identity.Roles = []string{"user"}
	}
	return TicketResult{Identity: identity, To: SafeRedirectTo(parsed.To)}, nil
}
