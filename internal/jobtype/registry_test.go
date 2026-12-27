// Copyright (C) 2026 NereidAI
// SPDX-License-Identifier: Apache-2.0

package jobtype

import (
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/nereidai/nereidfleet/internal/domain"
)

func TestRegisterRejectsUnknownProfileAndDuplicates(t *testing.T) {
	registry := NewRegistry()
	if err := registry.Register(JobType{Name: "ok", RequireProfile: string(domain.ProfileRobotNav)}); err != nil {
		t.Fatalf("register: %v", err)
	}
	if err := registry.Register(JobType{Name: "ok"}); err == nil {
		t.Fatal("duplicate registration must fail")
	}
	if err := registry.Register(JobType{Name: "bad", RequireProfile: "nope"}); err == nil {
		t.Fatal("unknown profile must fail")
	}
	if err := registry.Register(JobType{}); err == nil {
		t.Fatal("empty name must fail")
	}
}

func TestValidateParameterlessType(t *testing.T) {
	registry := NewRegistry()
	_ = registry.Register(JobType{Name: "free"})

	if err := registry.Validate("free", nil); err != nil {
		t.Fatalf("nil params: %v", err)
	}
	if err := registry.Validate("free", map[string]any{}); err != nil {
		t.Fatalf("empty params: %v", err)
	}
	if err := registry.Validate("free", map[string]any{"x": 1}); !errors.Is(err, ErrInvalidParams) {
		t.Fatalf("err = %v, want ErrInvalidParams", err)
	}
	if err := registry.Validate("missing", nil); !errors.Is(err, ErrUnknownType) {
		t.Fatalf("err = %v, want ErrUnknownType", err)
	}
}

func TestValidateSchemaSubset(t *testing.T) {
	registry := NewRegistry()
	_ = registry.Register(JobType{
		Name: "complex",
		Schema: map[string]any{
			"type":                 "object",
			"additionalProperties": false,
			"required":             []any{"destination", "count"},
			"properties": map[string]any{
				"destination": map[string]any{"type": "string"},
				"count":       map[string]any{"type": "integer"},
				"frame": map[string]any{
					"type": "string",
					"enum": []any{"map", "odom"},
				},
				"nested": map[string]any{
					"type":                 "object",
					"additionalProperties": false,
					"properties": map[string]any{
						"flag": map[string]any{"type": "boolean"},
					},
				},
			},
		},
	})

	valid := map[string]any{
		"destination": "wp-1",
		"count":       float64(3),
		"frame":       "map",
		"nested":      map[string]any{"flag": true},
	}
	if err := registry.Validate("complex", valid); err != nil {
		t.Fatalf("valid params: %v", err)
	}
	if err := registry.Validate("complex", map[string]any{"count": float64(1)}); !errors.Is(err, ErrInvalidParams) {
		t.Fatalf("missing required: err = %v", err)
	}
	if err := registry.Validate("complex", map[string]any{
		"destination": "wp", "count": "three",
	}); !errors.Is(err, ErrInvalidParams) {
		t.Fatalf("wrong type: err = %v", err)
	}
	if err := registry.Validate("complex", map[string]any{
		"destination": "wp", "count": float64(1), "frame": "base_link",
	}); !errors.Is(err, ErrInvalidParams) {
		t.Fatalf("enum mismatch: err = %v", err)
	}
	if err := registry.Validate("complex", map[string]any{
		"destination": "wp", "count": float64(1), "unexpected": true,
	}); !errors.Is(err, ErrInvalidParams) {
		t.Fatalf("unknown property: err = %v", err)
	}
	if err := registry.Validate("complex", map[string]any{
		"destination": "wp", "count": float64(1),
		"nested": map[string]any{"flag": "yes"},
	}); !errors.Is(err, ErrInvalidParams) {
		t.Fatalf("nested type mismatch: err = %v", err)
	}
}

func TestLoadRegistryFromFile(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "jobtypes.yaml")
	content := []byte(`
- name: from-file
  description: loaded from YAML
  require_profile: robot-nav
  schema:
    type: object
    required: [destination]
    properties:
      destination:
        type: string
- name: noop
`)
	if err := os.WriteFile(path, content, 0o600); err != nil {
		t.Fatal(err)
	}
	registry, err := LoadRegistryFromFile(path)
	if err != nil {
		t.Fatalf("load: %v", err)
	}
	if _, ok := registry.Get("from-file"); !ok {
		t.Fatal("from-file type not registered")
	}
	if err := registry.Validate("from-file", map[string]any{"destination": "wp"}); err != nil {
		t.Fatalf("validate loaded type: %v", err)
	}

	if _, err := LoadRegistryFromFile(filepath.Join(dir, "missing.yaml")); err == nil {
		t.Fatal("missing file must error")
	}

	bad := filepath.Join(dir, "bad.yaml")
	if err := os.WriteFile(bad, []byte("- name: x\n  unknown_field: 1\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := LoadRegistryFromFile(bad); err == nil {
		t.Fatal("malformed YAML must error")
	}

	emptyName := filepath.Join(dir, "empty.yaml")
	if err := os.WriteFile(emptyName, []byte("- description: no name\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := LoadRegistryFromFile(emptyName); err == nil {
		t.Fatal("empty type name must error")
	}
}
