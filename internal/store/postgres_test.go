// Copyright (C) 2026 NereidAI
// SPDX-License-Identifier: Apache-2.0

package store

import (
	"context"
	"errors"
	"os"
	"testing"
	"time"

	"github.com/golang-migrate/migrate/v4"
	"github.com/golang-migrate/migrate/v4/source/iofs"

	"github.com/nereidai/nereidfleet/internal/domain"
)

func migrateDown(dsn string) error {
	src, err := iofs.New(migrationsFS, "migrations")
	if err != nil {
		return err
	}
	m, err := migrate.NewWithSourceInstance("iofs", src, dsn)
	if err != nil {
		return err
	}
	defer func() { _, _ = m.Close() }()
	return m.Down()
}

// TestPostgresJobStoreContract exercises the real pgx implementation
// against a live database. It is opt-in: set NEREIDFLEET_TEST_DATABASE_URL
// to a scratch database (migrations are applied by the test itself). The
// default offline run skips it, keeping `make verify` network-free.
func TestPostgresJobStoreContract(t *testing.T) {
	dsn := os.Getenv("NEREIDFLEET_TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("set NEREIDFLEET_TEST_DATABASE_URL to run the Postgres contract test")
	}
	ctx := context.Background()

	if err := Migrate(dsn); err != nil {
		t.Fatalf("migrate up: %v", err)
	}
	t.Cleanup(func() {
		if err := migrateDown(dsn); err != nil {
			t.Logf("cleanup migrate down: %v", err)
		}
	})

	pool, err := Connect(ctx, dsn)
	if err != nil {
		t.Fatalf("connect: %v", err)
	}
	defer pool.Close()
	if err := pool.Ping(ctx); err != nil {
		t.Fatalf("ping: %v", err)
	}

	store := NewPostgresJobStore(pool)
	now := time.Now().UTC().Truncate(time.Microsecond)
	deadline := now.Add(time.Minute)
	job := &domain.Job{
		ID:             "pg-job-1",
		TenantID:       "tenant-pg",
		Type:           "generic-move",
		TargetRobot:    "r1",
		State:          domain.JobDispatched,
		Params:         map[string]any{"destination": "wp-1", "frame": "map"},
		LinkCommandID:  "cmd-1",
		WorkRequestID:  "wr-1",
		WorkSetID:      "ws-1",
		MissionID:      "mission-1",
		MissionHash:    "hash-1",
		Attempt:        1,
		MaxAttempts:    2,
		Correlation:    map[string]string{"session_id": "s", "run_id": "r", "job_id": "pg-job-1"},
		IdempotencyKey: "pg-key-1",
		DeadlineAt:     &deadline,
		CreatedAt:      now,
		UpdatedAt:      now,
	}
	if err := store.Save(ctx, job); err != nil {
		t.Fatalf("save: %v", err)
	}

	got, err := store.Get(ctx, job.ID)
	if err != nil {
		t.Fatalf("get: %v", err)
	}
	if got.Type != job.Type || got.State != domain.JobDispatched ||
		got.TargetRobot != "r1" || got.LinkCommandID != "cmd-1" {
		t.Fatalf("round trip mismatch: %+v", got)
	}
	if got.Params["destination"] != "wp-1" || got.Params["frame"] != "map" {
		t.Fatalf("params round trip mismatch: %+v", got.Params)
	}
	if got.TenantID != "tenant-pg" || got.MissionID != "mission-1" || got.Attempt != 1 ||
		got.MaxAttempts != 2 || got.Correlation["session_id"] != "s" ||
		got.IdempotencyKey != "pg-key-1" || got.DeadlineAt == nil {
		t.Fatalf("work fields round trip mismatch: %+v", got)
	}
	byKey, err := store.GetByIdempotencyKey(ctx, "tenant-pg", "pg-key-1")
	if err != nil || byKey.ID != job.ID {
		t.Fatalf("get by idempotency key: %+v err=%v", byKey, err)
	}
	duplicate := *job
	duplicate.ID = "pg-job-duplicate"
	existing, created, err := store.CreateIdempotent(ctx, &duplicate)
	if err != nil || created || existing.ID != job.ID {
		t.Fatalf("idempotent duplicate: %+v created=%v err=%v", existing, created, err)
	}

	if _, err := store.Get(ctx, "missing"); !errors.Is(err, ErrJobNotFound) {
		t.Fatalf("missing job err = %v, want ErrJobNotFound", err)
	}

	job.State = domain.JobRunning
	job.UpdatedAt = now.Add(time.Second)
	if err := store.Save(ctx, job); err != nil {
		t.Fatalf("upsert: %v", err)
	}
	updated, err := store.Get(ctx, job.ID)
	if err != nil {
		t.Fatalf("get after upsert: %v", err)
	}
	if updated.State != domain.JobRunning {
		t.Fatalf("state = %s, want RUNNING", updated.State)
	}

	second := &domain.Job{
		ID: "pg-job-2", Type: "noop", TargetRobot: "r2",
		State: domain.JobPending, CreatedAt: now.Add(2 * time.Second), UpdatedAt: now.Add(2 * time.Second),
	}
	if err := store.Save(ctx, second); err != nil {
		t.Fatalf("save second: %v", err)
	}
	listed, err := store.List(ctx)
	if err != nil {
		t.Fatalf("list: %v", err)
	}
	if len(listed) != 2 || listed[0].ID != "pg-job-1" || listed[1].ID != "pg-job-2" {
		t.Fatalf("list order/content mismatch: %+v", listed)
	}
}
