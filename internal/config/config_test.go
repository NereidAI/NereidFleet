// Copyright (C) 2026 NereidAI
// SPDX-License-Identifier: Apache-2.0

package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestLoadDefaults(t *testing.T) {
	withCleanEnv(t)
	cfg, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Port != "8090" || cfg.Adapter != "fake" || cfg.DemoData || cfg.JobTypesFile != "" {
		t.Fatalf("unexpected defaults: %+v", cfg)
	}
	if cfg.SSO.Mode != "local" || cfg.SSO.NS.ProductID != "nereidfleet" ||
		cfg.SSO.NS.CallbackPath != "/auth/ns-callback" {
		t.Fatalf("unexpected sso defaults: %+v", cfg.SSO)
	}
}

func TestLoadSSOModeNSFailsClosed(t *testing.T) {
	base := []string{
		"SSO_MODE=ns",
		"NS_BASE_URL=https://sphere.example.org",
		"NS_CLIENT_ID=nereidfleet",
		"NS_CLIENT_SECRET=secret",
		"NEREIDFLEET_SESSION_SECRET=session-secret",
	}
	setEnv := func(t *testing.T, values []string) {
		for _, item := range values {
			key, val, _ := strings.Cut(item, "=")
			t.Setenv(key, val)
		}
	}
	t.Run("valid", func(t *testing.T) {
		withCleanEnv(t)
		setEnv(t, base)
		if _, err := Load(); err != nil {
			t.Fatalf("valid ns config rejected: %v", err)
		}
	})
	for name, missing := range map[string]string{
		"missing base url":      "NS_BASE_URL=",
		"missing client secret": "NS_CLIENT_SECRET=",
		"missing session":       "NEREIDFLEET_SESSION_SECRET=",
		"invalid callback":      "SSO_CALLBACK_PATH=//evil.example/cb",
		"absolute callback":     "SSO_CALLBACK_PATH=https://evil.example/cb",
	} {
		t.Run(name, func(t *testing.T) {
			withCleanEnv(t)
			vals := append([]string(nil), base...)
			key, _, _ := strings.Cut(missing, "=")
			replaced := false
			for i, item := range vals {
				if strings.HasPrefix(item, key+"=") {
					vals[i] = missing
					replaced = true
				}
			}
			if !replaced {
				vals = append(vals, missing)
			}
			setEnv(t, vals)
			if _, err := Load(); err == nil {
				t.Fatalf("expected ns config to fail for %s", name)
			}
		})
	}
}

func TestLoadCallbackOverride(t *testing.T) {
	withCleanEnv(t)
	withCallback := []string{"SSO_MODE=ns", "NS_BASE_URL=https://sphere.example.org", "NS_CLIENT_SECRET=secret", "NEREIDFLEET_SESSION_SECRET=session-secret", "SSO_CALLBACK_PATH=/custom/callback"}
	for _, item := range withCallback {
		key, val, _ := strings.Cut(item, "=")
		t.Setenv(key, val)
	}
	cfg, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	if cfg.SSO.NS.CallbackPath != "/custom/callback" {
		t.Fatalf("callback = %q", cfg.SSO.NS.CallbackPath)
	}
}

func TestLoadSSOEnvOverrides(t *testing.T) {
	withCleanEnv(t)
	t.Setenv("SSO_MODE", "ns")
	t.Setenv("NS_BASE_URL", "https://sphere.example.org")
	t.Setenv("NS_CLIENT_ID", "nereidfleet")
	t.Setenv("NS_CLIENT_SECRET", "s3cret")
	t.Setenv("SSO_CALLBACK_PATH", "/auth/ns-callback")
	t.Setenv("NEREIDFLEET_SESSION_SECRET", "session-secret")

	cfg, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	if cfg.SSO.Mode != "ns" || cfg.SSO.NS.BaseURL != "https://sphere.example.org" ||
		cfg.SSO.NS.ClientSecret != "s3cret" || cfg.SSO.SessionSecret != "session-secret" {
		t.Fatalf("sso env overrides failed: %+v", cfg.SSO)
	}

	t.Setenv("SSO_MODE", "bogus")
	if _, err := Load(); err == nil {
		t.Fatal("unsupported sso mode must error")
	}
}

func TestLoadFileAndEnvOverride(t *testing.T) {
	withCleanEnv(t)
	dir := t.TempDir()
	path := filepath.Join(dir, "config.yaml")
	if err := os.WriteFile(path, []byte("port: \"9090\"\ndemo_data: true\njobtypes_file: /etc/types.yaml\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("NEREIDFLEET_CONFIG_FILE", path)

	cfg, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Port != "9090" || !cfg.DemoData || cfg.JobTypesFile != "/etc/types.yaml" {
		t.Fatalf("file values not loaded: %+v", cfg)
	}

	t.Setenv("PORT", "7070")
	t.Setenv("NEREIDFLEET_DEMO_DATA", "false")
	t.Setenv("NEREIDFLEET_LINK_BASE_URL", "https://link.example")
	t.Setenv("NEREIDFLEET_LINK_CLIENT_ID", "fleet-sa")
	t.Setenv("NEREIDFLEET_INTERNAL_TOKEN", "test-internal-token")
	t.Setenv("NEREIDFLEET_ADAPTER", "sim")
	cfg, err = Load()
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Port != "7070" {
		t.Fatalf("env override for port failed: %+v", cfg)
	}
	if cfg.DemoData {
		t.Fatalf("env override for demo_data failed: %+v", cfg)
	}
	if cfg.Link.BaseURL != "https://link.example" || cfg.Link.ClientID != "fleet-sa" {
		t.Fatalf("link env overrides failed: %+v", cfg.Link)
	}
	if cfg.InternalToken != "test-internal-token" {
		t.Fatalf("internal token env override failed: %q", cfg.InternalToken)
	}
	if cfg.Adapter != "sim" {
		t.Fatalf("adapter env override failed: %q", cfg.Adapter)
	}
}

func TestLoadLinkAndAuditFromFile(t *testing.T) {
	withCleanEnv(t)
	dir := t.TempDir()
	path := filepath.Join(dir, "config.yaml")
	content := []byte(`
port: "8090"
audit_file: /var/log/fleet-audit.jsonl
database_url: postgres://fleet:fleet@db:5432/fleet
link:
  base_url: https://link.internal
  client_id: fleet
  client_secret: secret
  token_url: https://link.internal/oauth/token
`)
	if err := os.WriteFile(path, content, 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("NEREIDFLEET_CONFIG_FILE", path)

	cfg, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	if cfg.AuditFile != "/var/log/fleet-audit.jsonl" {
		t.Fatalf("audit_file = %q", cfg.AuditFile)
	}
	if cfg.DatabaseURL != "postgres://fleet:fleet@db:5432/fleet" {
		t.Fatalf("database_url = %q", cfg.DatabaseURL)
	}
	if cfg.Link.BaseURL != "https://link.internal" || cfg.Link.ClientSecret != "secret" ||
		cfg.Link.TokenURL != "https://link.internal/oauth/token" {
		t.Fatalf("link section not loaded: %+v", cfg.Link)
	}
}

func TestLoadRejectsUnknownKeysAndMissingFile(t *testing.T) {
	withCleanEnv(t)
	dir := t.TempDir()

	missing := filepath.Join(dir, "missing.yaml")
	t.Setenv("NEREIDFLEET_CONFIG_FILE", missing)
	if _, err := Load(); err == nil {
		t.Fatal("missing config file must error")
	}

	bad := filepath.Join(dir, "bad.yaml")
	if err := os.WriteFile(bad, []byte("port: \"8090\"\nunknown_key: 1\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("NEREIDFLEET_CONFIG_FILE", bad)
	if _, err := Load(); err == nil {
		t.Fatal("unknown config key must error")
	}

	valid := filepath.Join(dir, "valid.yaml")
	if err := os.WriteFile(valid, []byte("port: \"8090\"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("NEREIDFLEET_CONFIG_FILE", valid)
	t.Setenv("NEREIDFLEET_ADAPTER", "unknown")
	if _, err := Load(); err == nil {
		t.Fatal("unsupported adapter must error")
	}
}

func withCleanEnv(t *testing.T) {
	t.Helper()
	for _, key := range []string{
		"PORT", "NEREIDFLEET_DEMO_DATA",
		"NEREIDFLEET_JOBTYPES_FILE", "NEREIDFLEET_CONFIG_FILE",
		"NEREIDFLEET_AUDIT_FILE", "NEREIDFLEET_DATABASE_URL",
		"NEREIDFLEET_INTERNAL_TOKEN", "NEREIDFLEET_ADAPTER",
		"NEREIDFLEET_LINK_BASE_URL", "NEREIDFLEET_LINK_CLIENT_ID",
		"NEREIDFLEET_LINK_CLIENT_SECRET", "NEREIDFLEET_LINK_TOKEN_URL",
		"SSO_MODE", "NS_BASE_URL", "NS_CLIENT_ID", "NS_CLIENT_SECRET",
		"SSO_CALLBACK_PATH", "NEREIDFLEET_SESSION_SECRET",
	} {
		t.Setenv(key, "")
	}
}
