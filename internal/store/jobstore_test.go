// Copyright (C) 2026 NereidAI
// SPDX-License-Identifier: Apache-2.0

package store

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/nereidai/nereidfleet/internal/domain"
)

func TestMemoryJobStoreIdempotencyAndClone(t *testing.T) {
	ctx := context.Background()
	store := NewMemoryJobStore()
	now := time.Date(2026, 12, 27, 5, 0, 0, 0, time.UTC)
	job := &domain.Job{
		ID:             "j1",
		TenantID:       "tenant-a",
		Type:           "demo",
		TargetRobot:    "r1",
		State:          domain.JobPending,
		Params:         map[string]any{"destination": "wp-1"},
		Correlation:    map[string]string{"mission_id": "m1"},
		IdempotencyKey: "key-1",
		CreatedAt:      now,
		UpdatedAt:      now,
	}
	created, isNew, err := store.CreateIdempotent(ctx, job)
	if err != nil || !isNew || created.ID != job.ID {
		t.Fatalf("create: %+v new=%v err=%v", created, isNew, err)
	}

	duplicate := &domain.Job{
		ID:             "j2",
		TenantID:       "tenant-a",
		Type:           "demo",
		TargetRobot:    "r1",
		State:          domain.JobPending,
		IdempotencyKey: "key-1",
	}
	existing, isNew, err := store.CreateIdempotent(ctx, duplicate)
	if err != nil || isNew || existing.ID != "j1" {
		t.Fatalf("duplicate create: %+v new=%v err=%v", existing, isNew, err)
	}

	got, err := store.GetByIdempotencyKey(ctx, "tenant-a", "key-1")
	if err != nil || got.ID != "j1" {
		t.Fatalf("get by key: %+v err=%v", got, err)
	}
	if _, err := store.GetByIdempotencyKey(ctx, "tenant-b", "key-1"); !errors.Is(err, ErrJobNotFound) {
		t.Fatalf("other tenant err=%v want ErrJobNotFound", err)
	}
	if _, err := store.GetByIdempotencyKey(ctx, "tenant-a", ""); !errors.Is(err, ErrJobNotFound) {
		t.Fatalf("empty key err=%v want ErrJobNotFound", err)
	}

	job.Params["destination"] = "mutated"
	job.Correlation["mission_id"] = "mutated"
	stored, err := store.Get(ctx, "j1")
	if err != nil {
		t.Fatalf("get: %v", err)
	}
	if stored.Params["destination"] != "wp-1" || stored.Correlation["mission_id"] != "m1" {
		t.Fatalf("store did not clone maps: %+v", stored)
	}
}

func TestMemoryJobStoreListIsDeterministic(t *testing.T) {
	ctx := context.Background()
	store := NewMemoryJobStore()
	now := time.Date(2026, 12, 27, 6, 0, 0, 0, time.UTC)
	for _, job := range []*domain.Job{
		{ID: "b", CreatedAt: now, UpdatedAt: now},
		{ID: "a", CreatedAt: now, UpdatedAt: now},
		{ID: "c", CreatedAt: now.Add(-time.Second), UpdatedAt: now},
	} {
		if err := store.Save(ctx, job); err != nil {
			t.Fatalf("save %s: %v", job.ID, err)
		}
	}
	for i := 0; i < 5; i++ {
		listed, err := store.List(ctx)
		if err != nil {
			t.Fatalf("list: %v", err)
		}
		if len(listed) != 3 || listed[0].ID != "c" || listed[1].ID != "a" || listed[2].ID != "b" {
			t.Fatalf("iteration %d order=%v", i, []string{listed[0].ID, listed[1].ID, listed[2].ID})
		}
	}
}
