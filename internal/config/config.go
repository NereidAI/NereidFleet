// Copyright (C) 2026 NereidAI
// SPDX-License-Identifier: Apache-2.0

// Package config loads runtime configuration from an optional YAML file
// (NEREIDFLEET_CONFIG_FILE) with environment variable overrides. The
// framework must run fully offline with defaults, so every field has a
// zero-dependency default and no field is mandatory.
package config

import (
	"bytes"
	"fmt"
	"os"
	"strconv"

	"gopkg.in/yaml.v3"

	"github.com/nereidai/nereidfleet/internal/auth"
)

type Config struct {
	// Port is the HTTP listen port for the platform API.
	Port string `yaml:"port"`
	// DemoData seeds the fake adapter with sample robots and JobTypes.
	DemoData bool `yaml:"demo_data"`
	// JobTypesFile optionally points to a YAML JobType registry file.
	JobTypesFile string `yaml:"jobtypes_file"`
	// AuditFile optionally points to a JSON-lines audit log. Empty means
	// audit events are retained in memory only.
	AuditFile string `yaml:"audit_file"`
	// DatabaseURL is the Postgres DSN. When empty, the API runs on the
	// in-memory store for offline development.
	DatabaseURL string `yaml:"database_url"`
	// InternalToken is the machine bearer token for /internal/* routes. When
	// empty those routes are not registered.
	InternalToken string `yaml:"internal_token"`
	// Adapter selects the ConnectivityPort implementation: fake (default) or
	// sim (deterministic multi-device scripted fleet).
	Adapter string `yaml:"adapter"`
	// Link holds optional NereidLink northbound service-account credentials.
	Link LinkConfig `yaml:"link"`
	// SSO holds the NereidSphere ticket (mode ns) or local break-glass
	// (mode local) authentication settings.
	SSO SSOConfig `yaml:"sso"`
}

type LinkConfig struct {
	BaseURL      string `yaml:"base_url"`
	ClientID     string `yaml:"client_id"`
	ClientSecret string `yaml:"client_secret"`
	TokenURL     string `yaml:"token_url"`
}

type SSOConfig struct {
	Mode          string   `yaml:"mode"`
	SessionSecret string   `yaml:"session_secret"`
	NS            NSConfig `yaml:"ns"`
}

type NSConfig struct {
	BaseURL      string `yaml:"base_url"`
	ProductID    string `yaml:"product_id"`
	ClientSecret string `yaml:"client_secret"`
	CallbackPath string `yaml:"callback_path"`
}

// Load reads defaults, then an optional YAML config file, then environment
// overrides. Precedence: env > file > built-in defaults.
func Load() (Config, error) {
	cfg := Config{
		Port:    "8090",
		Adapter: "fake",
		SSO: SSOConfig{
			Mode: "local",
			NS: NSConfig{
				ProductID:    "nereidfleet",
				CallbackPath: "/auth/ns-callback",
			},
		},
	}

	if path := os.Getenv("NEREIDFLEET_CONFIG_FILE"); path != "" {
		data, err := os.ReadFile(path) //nolint:gosec // operator-selected configuration file path
		if err != nil {
			return Config{}, fmt.Errorf("read config file %s: %w", path, err)
		}
		decoder := yaml.NewDecoder(bytes.NewReader(data))
		decoder.KnownFields(true)
		if err := decoder.Decode(&cfg); err != nil {
			return Config{}, fmt.Errorf("parse config file %s: %w", path, err)
		}
		if cfg.Port == "" {
			cfg.Port = "8090"
		}
		if cfg.Adapter == "" {
			cfg.Adapter = "fake"
		}
		if cfg.SSO.Mode == "" {
			cfg.SSO.Mode = "local"
		}
		if cfg.SSO.NS.ProductID == "" {
			cfg.SSO.NS.ProductID = "nereidfleet"
		}
		if cfg.SSO.NS.CallbackPath == "" {
			cfg.SSO.NS.CallbackPath = "/auth/ns-callback"
		}
	}

	if v := os.Getenv("PORT"); v != "" {
		cfg.Port = v
	}
	if v, ok := lookupBool("NEREIDFLEET_DEMO_DATA"); ok {
		cfg.DemoData = v
	}
	if v := os.Getenv("NEREIDFLEET_JOBTYPES_FILE"); v != "" {
		cfg.JobTypesFile = v
	}
	if v := os.Getenv("NEREIDFLEET_AUDIT_FILE"); v != "" {
		cfg.AuditFile = v
	}
	if v := os.Getenv("NEREIDFLEET_DATABASE_URL"); v != "" {
		cfg.DatabaseURL = v
	}
	if v := os.Getenv("NEREIDFLEET_INTERNAL_TOKEN"); v != "" {
		cfg.InternalToken = v
	}
	if v := os.Getenv("NEREIDFLEET_ADAPTER"); v != "" {
		cfg.Adapter = v
	}
	if cfg.Adapter != "fake" && cfg.Adapter != "sim" {
		return Config{}, fmt.Errorf("unsupported adapter %q (want fake or sim)", cfg.Adapter)
	}
	applyEnv(&cfg.Link.BaseURL, "NEREIDFLEET_LINK_BASE_URL")
	applyEnv(&cfg.Link.ClientID, "NEREIDFLEET_LINK_CLIENT_ID")
	applyEnv(&cfg.Link.ClientSecret, "NEREIDFLEET_LINK_CLIENT_SECRET")
	applyEnv(&cfg.Link.TokenURL, "NEREIDFLEET_LINK_TOKEN_URL")
	applyEnv(&cfg.SSO.Mode, "SSO_MODE")
	applyEnv(&cfg.SSO.NS.BaseURL, "NS_BASE_URL")
	applyEnv(&cfg.SSO.NS.ProductID, "NS_CLIENT_ID")
	applyEnv(&cfg.SSO.NS.ClientSecret, "NS_CLIENT_SECRET")
	applyEnv(&cfg.SSO.NS.CallbackPath, "SSO_CALLBACK_PATH")
	applyEnv(&cfg.SSO.SessionSecret, "NEREIDFLEET_SESSION_SECRET")
	if cfg.SSO.Mode != "local" && cfg.SSO.Mode != "ns" {
		return Config{}, fmt.Errorf("unsupported sso mode %q (want local or ns)", cfg.SSO.Mode)
	}
	authCfg := auth.Config{
		Mode:          cfg.SSO.Mode,
		NSBaseURL:     cfg.SSO.NS.BaseURL,
		ProductID:     cfg.SSO.NS.ProductID,
		ClientSecret:  cfg.SSO.NS.ClientSecret,
		CallbackPath:  cfg.SSO.NS.CallbackPath,
		SessionSecret: cfg.SSO.SessionSecret,
	}
	if err := authCfg.Validate(); err != nil {
		return Config{}, fmt.Errorf("sso config: %w", err)
	}
	return cfg, nil
}

func applyEnv(target *string, key string) {
	if v := os.Getenv(key); v != "" {
		*target = v
	}
}

func lookupBool(key string) (bool, bool) {
	raw, ok := os.LookupEnv(key)
	if !ok {
		return false, false
	}
	value, err := strconv.ParseBool(raw)
	if err != nil {
		return false, false
	}
	return value, true
}
