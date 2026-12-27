// Copyright (C) 2026 NereidAI
// SPDX-License-Identifier: Apache-2.0

// Package jobtype implements the JobType extension point: external
// applications register their job types together with a parameter schema,
// while the core never interprets the parameters themselves.
//
// The schema is a deliberately small JSON Schema subset: object type,
// required properties, primitive property types, enum, and
// additionalProperties:false. Full JSON Schema validation belongs to the
// OpenAPI layer later; this subset keeps the framework dependency-free and
// predictable for integrators.
package jobtype

import (
	"bytes"
	"errors"
	"fmt"
	"os"

	"github.com/nereidai/nereidfleet/internal/domain"
	"gopkg.in/yaml.v3"
)

var (
	ErrUnknownType   = errors.New("unknown job type")
	ErrInvalidParams = errors.New("invalid job parameters")
)

type JobType struct {
	Name           string         `yaml:"name"`
	Description    string         `yaml:"description"`
	RequireProfile string         `yaml:"require_profile"`
	Schema         map[string]any `yaml:"schema"`
}

type Registry struct {
	types map[string]JobType
}

func NewRegistry() *Registry {
	return &Registry{types: make(map[string]JobType)}
}

func LoadRegistryFromFile(path string) (*Registry, error) {
	data, err := os.ReadFile(path) //nolint:gosec // operator-selected JobType registry path
	if err != nil {
		return nil, fmt.Errorf("load job types file: %w", err)
	}
	var entries []JobType
	decoder := yaml.NewDecoder(bytes.NewReader(data))
	decoder.KnownFields(true)
	if err := decoder.Decode(&entries); err != nil {
		return nil, fmt.Errorf("parse job types file: %w", err)
	}
	registry := NewRegistry()
	for _, entry := range entries {
		if entry.Name == "" {
			return nil, errors.New("job type with empty name")
		}
		if err := registry.Register(entry); err != nil {
			return nil, err
		}
	}
	return registry, nil
}

func (r *Registry) Register(t JobType) error {
	if t.Name == "" {
		return errors.New("job type name is required")
	}
	if t.RequireProfile != "" {
		switch domain.CapabilityProfile(t.RequireProfile) {
		case domain.ProfileRobotBase, domain.ProfileRobotNav, domain.ProfileRobotCamera,
			domain.ProfileRobotLegged, domain.ProfileRobotArm, domain.ProfileRobotHumanoid:
		default:
			return fmt.Errorf("job type %s references unknown capability profile %q", t.Name, t.RequireProfile)
		}
	}
	if _, exists := r.types[t.Name]; exists {
		return fmt.Errorf("job type %s already registered", t.Name)
	}
	r.types[t.Name] = t
	return nil
}

func (r *Registry) Get(name string) (JobType, bool) {
	t, ok := r.types[name]
	return t, ok
}

func (r *Registry) List() []JobType {
	out := make([]JobType, 0, len(r.types))
	for _, t := range r.types {
		out = append(out, t)
	}
	return out
}

// Validate checks params against the registered type's schema subset.
// A missing/empty schema means the type accepts no parameters.
func (r *Registry) Validate(typeName string, params map[string]any) error {
	t, ok := r.types[typeName]
	if !ok {
		return fmt.Errorf("%w: %s", ErrUnknownType, typeName)
	}
	if t.Schema == nil {
		if len(params) != 0 {
			return fmt.Errorf("%w: type %s accepts no parameters", ErrInvalidParams, typeName)
		}
		return nil
	}
	return validateObject(t.Schema, params)
}

func validateObject(schema map[string]any, value map[string]any) error {
	if schema["type"] == "object" {
		if addl, ok := schema["additionalProperties"].(bool); ok && !addl {
			props, _ := schema["properties"].(map[string]any)
			for key := range value {
				if _, known := props[key]; !known {
					return fmt.Errorf("%w: unknown property %q", ErrInvalidParams, key)
				}
			}
		}
	}
	if required, ok := schema["required"].([]any); ok {
		for _, item := range required {
			name, _ := item.(string)
			if _, present := value[name]; !present {
				return fmt.Errorf("%w: missing required property %q", ErrInvalidParams, name)
			}
		}
	}
	props, _ := schema["properties"].(map[string]any)
	for name, propSchema := range props {
		raw, present := value[name]
		if !present {
			continue
		}
		prop, ok := propSchema.(map[string]any)
		if !ok {
			continue
		}
		if err := validateValue(prop, raw, name); err != nil {
			return err
		}
	}
	return nil
}

func validateValue(prop map[string]any, raw any, field string) error {
	expected, _ := prop["type"].(string)
	switch expected {
	case "string":
		if _, ok := raw.(string); !ok {
			return fmt.Errorf("%w: %q must be a string", ErrInvalidParams, field)
		}
	case "integer":
		if !isInteger(raw) {
			return fmt.Errorf("%w: %q must be an integer", ErrInvalidParams, field)
		}
	case "number":
		if _, ok := raw.(float64); !ok {
			return fmt.Errorf("%w: %q must be a number", ErrInvalidParams, field)
		}
	case "boolean":
		if _, ok := raw.(bool); !ok {
			return fmt.Errorf("%w: %q must be a boolean", ErrInvalidParams, field)
		}
	case "object":
		nested, ok := raw.(map[string]any)
		if !ok {
			return fmt.Errorf("%w: %q must be an object", ErrInvalidParams, field)
		}
		if err := validateObject(prop, nested); err != nil {
			return err
		}
	}
	if enum, ok := prop["enum"].([]any); ok && expected == "string" {
		str, _ := raw.(string)
		matched := false
		for _, option := range enum {
			if option == str {
				matched = true
				break
			}
		}
		if !matched {
			return fmt.Errorf("%w: %q must be one of %v", ErrInvalidParams, field, enum)
		}
	}
	return nil
}

func isInteger(raw any) bool {
	number, ok := raw.(float64)
	if !ok {
		return false
	}
	return number == float64(int64(number))
}
