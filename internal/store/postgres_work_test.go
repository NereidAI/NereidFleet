// Copyright (C) 2026 NereidAI
// SPDX-License-Identifier: Apache-2.0

package store

import (
	"context"
	"os"
	"testing"
	"time"

	"github.com/golang-migrate/migrate/v4"
	"github.com/golang-migrate/migrate/v4/source/iofs"

	"github.com/nereidai/nereidfleet/internal/domain"
)

func TestPostgresWorkStoresContract(t *testing.T) {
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

	now := time.Now().UTC().Truncate(time.Microsecond)
	health := true
	devices := NewPostgresDeviceStore(pool)
	device := &domain.Device{
		ID: "pg-d1", TenantID: "tenant-pg", LinkDeviceID: "pg-link-d1",
		Name: "Device", Class: domain.ClassWheeled, Enabled: true, Zone: "zone-a",
		Location:           &domain.GeoPoint{Latitude: 31.2, Longitude: 121.4},
		CapabilityProfiles: []domain.CapabilityProfile{domain.ProfileRobotNav},
		Capabilities: []domain.DeviceCapability{
			{ID: "navigation.goal", Kind: "write", Details: map[string]any{"mode": "nav"}, UpdatedAt: now},
		},
		HealthReady: &health, Online: true, BatteryPct: 80, LastState: "idle",
		Metadata: map[string]string{"site": "lab"}, CreatedAt: now, UpdatedAt: now,
	}
	if err := devices.Save(ctx, device); err != nil {
		t.Fatalf("save device: %v", err)
	}
	gotDevice, err := devices.Get(ctx, "pg-d1")
	if err != nil || len(gotDevice.Capabilities) != 1 || gotDevice.Location == nil || !*gotDevice.HealthReady {
		t.Fatalf("get device: %+v err=%v", gotDevice, err)
	}
	if err := devices.SaveSnapshot(ctx, &domain.DeviceSnapshot{
		DeviceID: "pg-d1", Online: true, BatteryPct: 70, State: "moving",
		Pose:      &domain.Pose{X: 1, Y: 2, Theta: 0.1, Frame: "map"},
		Telemetry: map[string]any{"temp": 41.0}, ObservedAt: now, ReceivedAt: now,
	}); err != nil {
		t.Fatalf("save snapshot: %v", err)
	}
	latest, err := devices.LatestSnapshot(ctx, "pg-d1")
	if err != nil || latest.BatteryPct != 70 || latest.Pose == nil {
		t.Fatalf("latest snapshot: %+v err=%v", latest, err)
	}

	requests := NewPostgresWorkRequestStore(pool)
	request := &domain.WorkRequest{
		ID: "pg-wr1", TenantID: "tenant-pg", ApplicationID: "app-1",
		IdempotencyKey: "pg-wr-key", Correlation: map[string]string{"session_id": "s1"},
		IntentSummary: "generic work", Desired: map[string]any{"count": 1},
		Constraints: domain.AllocationRequest{TenantID: "tenant-pg"},
		Status:      "accepted", CreatedAt: now, UpdatedAt: now,
	}
	createdRequest, isNew, err := requests.CreateIdempotent(ctx, request)
	if err != nil || !isNew || createdRequest.ID != "pg-wr1" {
		t.Fatalf("create work request: %+v new=%v err=%v", createdRequest, isNew, err)
	}
	duplicateRequest := *request
	duplicateRequest.ID = "pg-wr2"
	existingRequest, isNew, err := requests.CreateIdempotent(ctx, &duplicateRequest)
	if err != nil || isNew || existingRequest.ID != "pg-wr1" {
		t.Fatalf("duplicate work request: %+v new=%v err=%v", existingRequest, isNew, err)
	}

	workSets := NewPostgresWorkSetStore(pool)
	workSet := &domain.WorkSet{
		ID: "pg-ws1", TenantID: "tenant-pg", WorkRequestID: "pg-wr1", Name: "generic-set",
		Objective: map[string]any{"goal": "move"}, Correlation: map[string]string{"run_id": "r1"},
		AggregateState: "allocating", ReplanningEpoch: 1,
		AllocatorVersion: domain.AllocatorVersion, IdempotencyKey: "pg-ws-key",
		CreatedAt: now, UpdatedAt: now,
	}
	if _, isNew, err := workSets.CreateIdempotent(ctx, workSet); err != nil || !isNew {
		t.Fatalf("create work set: new=%v err=%v", isNew, err)
	}
	gotSet, err := workSets.Get(ctx, "pg-ws1")
	if err != nil || gotSet.WorkRequestID != "pg-wr1" || gotSet.Objective["goal"] != "move" {
		t.Fatalf("get work set: %+v err=%v", gotSet, err)
	}

	jobs := NewPostgresJobStore(pool)
	job := &domain.Job{
		ID: "pg-w3-job", TenantID: "tenant-pg", Type: "demo", TargetRobot: "pg-d1",
		State: domain.JobPending, CreatedAt: now, UpdatedAt: now,
	}
	if err := jobs.Save(ctx, job); err != nil {
		t.Fatalf("save job for assignment: %v", err)
	}
	assignments := NewPostgresAssignmentStore(pool)
	assignment := &domain.Assignment{
		ID: "pg-a1", TenantID: "tenant-pg", WorkSetID: "pg-ws1", WorkRequestID: "pg-wr1",
		JobID: "pg-w3-job", AllocatorVersion: domain.AllocatorVersion,
		SelectedDeviceID: "pg-d1",
		Candidates:       []domain.Candidate{{DeviceID: "pg-d1", Accepted: true, Score: 90}},
		Constraints:      domain.AllocationRequest{TenantID: "tenant-pg"}, CreatedAt: now,
	}
	if err := assignments.Save(ctx, assignment); err != nil {
		t.Fatalf("save assignment: %v", err)
	}
	gotAssignment, err := assignments.Get(ctx, "pg-a1")
	if err != nil || gotAssignment.SelectedDeviceID != "pg-d1" || len(gotAssignment.Candidates) != 1 {
		t.Fatalf("get assignment: %+v err=%v", gotAssignment, err)
	}
	byWorkSet, err := assignments.ListByWorkSet(ctx, "pg-ws1")
	if err != nil || len(byWorkSet) != 1 {
		t.Fatalf("list assignment by work set: %+v err=%v", byWorkSet, err)
	}

	events := NewPostgresEventStore(pool)
	event := &domain.JobEvent{
		EventID: "pg-ev1", JobID: "pg-w3-job", EventType: "job.state", Seq: 1,
		Payload: map[string]any{"state": "running"}, ReceivedAt: now,
	}
	if created, err := events.SaveEvent(ctx, event); err != nil || !created {
		t.Fatalf("save event: created=%v err=%v", created, err)
	}
	if created, err := events.SaveEvent(ctx, event); err != nil || created {
		t.Fatalf("duplicate event: created=%v err=%v", created, err)
	}
	listedEvents, err := events.ListEvents(ctx, "pg-w3-job")
	if err != nil || len(listedEvents) != 1 || listedEvents[0].EventID != "pg-ev1" {
		t.Fatalf("list events: %+v err=%v", listedEvents, err)
	}
}

func TestPostgresMigrationRestartPersistenceAndDown(t *testing.T) {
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

	now := time.Now().UTC().Truncate(time.Microsecond)
	pool1, err := Connect(ctx, dsn)
	if err != nil {
		t.Fatalf("connect first pool: %v", err)
	}
	job := &domain.Job{
		ID: "pg-restart-job", TenantID: "tenant-pg", Type: "demo",
		TargetRobot: "pg-d1", State: domain.JobDispatched,
		WorkRequestID: "wr-restart", WorkSetID: "ws-restart",
		MissionID: "mission-restart", MissionHash: "hash-restart",
		Attempt: 1, MaxAttempts: 2,
		Correlation: map[string]string{"session_id": "s", "run_id": "r"},
		CreatedAt:   now, UpdatedAt: now,
	}
	if err := NewPostgresJobStore(pool1).Save(ctx, job); err != nil {
		pool1.Close()
		t.Fatalf("save job before restart: %v", err)
	}
	device := &domain.Device{
		ID: "pg-restart-device", TenantID: "tenant-pg",
		LinkDeviceID: "pg-restart-link", Name: "restart", Class: domain.ClassWheeled,
		Enabled: true, Online: true, BatteryPct: 77, LastState: "idle",
		CreatedAt: now, UpdatedAt: now,
	}
	if err := NewPostgresDeviceStore(pool1).Save(ctx, device); err != nil {
		pool1.Close()
		t.Fatalf("save device before restart: %v", err)
	}
	pool1.Close()

	pool2, err := Connect(ctx, dsn)
	if err != nil {
		t.Fatalf("connect second pool: %v", err)
	}
	gotJob, err := NewPostgresJobStore(pool2).Get(ctx, job.ID)
	if err != nil || gotJob.MissionID != "mission-restart" || gotJob.Correlation["session_id"] != "s" {
		pool2.Close()
		t.Fatalf("job after reconnect: %+v err=%v", gotJob, err)
	}
	gotDevice, err := NewPostgresDeviceStore(pool2).Get(ctx, device.ID)
	if err != nil || gotDevice.BatteryPct != 77 || gotDevice.LinkDeviceID != "pg-restart-link" {
		pool2.Close()
		t.Fatalf("device after reconnect: %+v err=%v", gotDevice, err)
	}
	pool2.Close()

	src, err := iofs.New(migrationsFS, "migrations")
	if err != nil {
		t.Fatalf("migration source: %v", err)
	}
	migrator, err := migrate.NewWithSourceInstance("iofs", src, dsn)
	if err != nil {
		t.Fatalf("migrator: %v", err)
	}
	if err := migrator.Steps(-1); err != nil {
		_, _ = migrator.Close()
		t.Fatalf("rollback 0002: %v", err)
	}
	_, _ = migrator.Close()

	pool3, err := Connect(ctx, dsn)
	if err != nil {
		t.Fatalf("connect after down: %v", err)
	}
	defer pool3.Close()
	var count int
	if err := pool3.QueryRow(ctx, `SELECT COUNT(*) FROM information_schema.tables WHERE table_name = 'devices'`).Scan(&count); err != nil {
		t.Fatalf("count devices table: %v", err)
	}
	if count != 0 {
		t.Fatalf("devices table still exists after 0002 down")
	}
	if err := pool3.QueryRow(ctx, `SELECT COUNT(*) FROM information_schema.columns WHERE table_name = 'jobs' AND column_name = 'tenant_id'`).Scan(&count); err != nil {
		t.Fatalf("count jobs.tenant_id column: %v", err)
	}
	if count != 0 {
		t.Fatalf("jobs.tenant_id still exists after 0002 down")
	}
	if err := pool3.QueryRow(ctx, `SELECT COUNT(*) FROM jobs WHERE id = $1`, job.ID).Scan(&count); err != nil {
		t.Fatalf("count preserved job: %v", err)
	}
	if count != 1 {
		t.Fatalf("0001 job row not preserved after 0002 down: count=%d", count)
	}
}
