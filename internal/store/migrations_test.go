// Copyright (C) 2026 NereidAI
// SPDX-License-Identifier: Apache-2.0

package store

import (
	"strconv"
	"strings"
	"testing"
)

// TestMigrationsArePaired asserts every embedded migration version has both
// an up and a down file, and that no stray file is embedded. An unpaired
// migration would only surface during an incident rollback.
func TestMigrationsArePaired(t *testing.T) {
	entries, err := migrationsFS.ReadDir("migrations")
	if err != nil {
		t.Fatalf("read embedded migrations: %v", err)
	}
	if len(entries) == 0 {
		t.Fatal("no embedded migrations found")
	}

	up := map[int]bool{}
	down := map[int]bool{}
	for _, entry := range entries {
		name := entry.Name()
		var direction string
		switch {
		case strings.HasSuffix(name, ".up.sql"):
			direction = "up"
		case strings.HasSuffix(name, ".down.sql"):
			direction = "down"
		default:
			t.Errorf("stray file embedded in migrations/: %s", name)
			continue
		}
		stem := strings.TrimSuffix(name, "."+direction+".sql")
		digits, _, ok := strings.Cut(stem, "_")
		if !ok {
			t.Errorf("migration %q has no slug after the version", name)
			continue
		}
		version, err := strconv.Atoi(digits)
		if err != nil {
			t.Errorf("migration %q does not start with a numeric version: %v", name, err)
			continue
		}
		if direction == "up" {
			up[version] = true
		} else {
			down[version] = true
		}
	}
	for version := range up {
		if !down[version] {
			t.Errorf("migration %04d is missing its down file", version)
		}
	}
	for version := range down {
		if !up[version] {
			t.Errorf("migration %04d is missing its up file", version)
		}
	}
}
