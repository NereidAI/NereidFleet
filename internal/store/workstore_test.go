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

func TestMemoryDeviceStoreAndSnapshots(t *testing.T) {
	ctx := context.Background()
	store := NewMemoryDeviceStore()
	now := time.Date(2026, 12, 27, 7, 0, 0, 0, time.UTC)
	health := true
	availableFrom := now.Add(time.Minute)
	device := &domain.Device{
		ID:                 "d1",
		TenantID:           "tenant-a",
		LinkDeviceID:       "link-d1",
		Name:               "Device 1",
		Class:              domain.ClassWheeled,
		Enabled:            true,
		Zone:               "zone-a",
		Location:           &domain.GeoPoint{Latitude: 31.2, Longitude: 121.4},
		CapabilityProfiles: []domain.CapabilityProfile{domain.ProfileRobotNav},
		Capabilities: []domain.DeviceCapability{
			{ID: "navigation.goal", Kind: "write", Details: map[string]any{"mode": "nav"}, UpdatedAt: now},
			{ID: "status.battery", Kind: "read", UpdatedAt: now},
		},
		HealthReady:   &health,
		AvailableFrom: &availableFrom,
		Online:        true,
		BatteryPct:    75,
		LastState:     "idle",
		Metadata:      map[string]string{"site": "lab"},
		CreatedAt:     now,
		UpdatedAt:     now,
	}
	if err := store.Save(ctx, device); err != nil {
		t.Fatalf("save device: %v", err)
	}
	device.Capabilities[0].Details["mode"] = "mutated"
	device.Metadata["site"] = "mutated"
	got, err := store.Get(ctx, "d1")
	if err != nil {
		t.Fatalf("get device: %v", err)
	}
	if got.Capabilities[0].Details["mode"] != "nav" || got.Metadata["site"] != "lab" {
		t.Fatalf("device was not cloned: %+v", got)
	}
	if got.Location == nil || got.Location.Latitude != 31.2 || got.HealthReady == nil || !*got.HealthReady {
		t.Fatalf("device optional fields lost: %+v", got)
	}

	second := *device
	second.ID = "d0"
	second.LinkDeviceID = "link-d0"
	second.Capabilities = nil
	if err := store.Save(ctx, &second); err != nil {
		t.Fatalf("save second device: %v", err)
	}
	listed, err := store.List(ctx)
	if err != nil {
		t.Fatalf("list devices: %v", err)
	}
	if len(listed) != 2 || listed[0].ID != "d0" || listed[1].ID != "d1" {
		t.Fatalf("device list order mismatch: %+v", listed)
	}
	if _, err := store.Get(ctx, "missing"); !errors.Is(err, ErrDeviceNotFound) {
		t.Fatalf("missing device err=%v", err)
	}
	duplicateLink := *device
	duplicateLink.ID = "d-duplicate-link"
	if err := store.Save(ctx, &duplicateLink); !errors.Is(err, ErrDeviceLinkConflict) {
		t.Fatalf("duplicate link err=%v want ErrDeviceLinkConflict", err)
	}
	if err := store.Save(ctx, nil); !errors.Is(err, ErrInvalidInput) {
		t.Fatalf("nil device err=%v", err)
	}

	older := &domain.DeviceSnapshot{
		DeviceID: "d1", Online: true, BatteryPct: 90, State: "idle",
		Pose:       &domain.Pose{X: 1, Y: 2, Theta: 0.5, Frame: "map"},
		Telemetry:  map[string]any{"temp": 40.0},
		ObservedAt: now, ReceivedAt: now,
	}
	newer := &domain.DeviceSnapshot{
		DeviceID: "d1", Online: true, BatteryPct: 70, State: "moving", Charging: true,
		Location:   &domain.GeoPoint{Latitude: 31.3, Longitude: 121.5},
		ObservedAt: now.Add(time.Second), ReceivedAt: now.Add(time.Second),
	}
	if err := store.SaveSnapshot(ctx, newer); err != nil {
		t.Fatalf("save newer snapshot: %v", err)
	}
	if err := store.SaveSnapshot(ctx, older); err != nil {
		t.Fatalf("save older snapshot: %v", err)
	}
	latest, err := store.LatestSnapshot(ctx, "d1")
	if err != nil {
		t.Fatalf("latest snapshot: %v", err)
	}
	if latest.BatteryPct != 70 || !latest.Charging || latest.Location == nil {
		t.Fatalf("latest snapshot mismatch: %+v", latest)
	}
	history, err := store.ListSnapshots(ctx, "d1")
	if err != nil {
		t.Fatalf("list snapshots: %v", err)
	}
	if len(history) != 2 || history[0].BatteryPct != 90 || history[1].BatteryPct != 70 {
		t.Fatalf("snapshot history mismatch: %+v", history)
	}
	if _, err := store.LatestSnapshot(ctx, "missing"); !errors.Is(err, ErrSnapshotNotFound) {
		t.Fatalf("missing snapshot err=%v", err)
	}
	if err := store.SaveSnapshot(ctx, &domain.DeviceSnapshot{DeviceID: "missing"}); !errors.Is(err, ErrDeviceNotFound) {
		t.Fatalf("snapshot for missing device err=%v want ErrDeviceNotFound", err)
	}
}

func TestMemoryWorkRequestAndWorkSetStores(t *testing.T) {
	ctx := context.Background()
	now := time.Date(2026, 12, 27, 8, 0, 0, 0, time.UTC)
	requests := NewMemoryWorkRequestStore()
	request := &domain.WorkRequest{
		ID: "wr1", TenantID: "tenant-a", ApplicationID: "app-1",
		IdempotencyKey: "wr-key", Correlation: map[string]string{"session_id": "s1"},
		IntentSummary: "generic work", Desired: map[string]any{"count": 2},
		Constraints: domain.AllocationRequest{
			TenantID: "tenant-a", RequiredCapabilities: []string{"navigation.goal"},
		},
		Status: "accepted", CreatedAt: now, UpdatedAt: now,
	}
	created, isNew, err := requests.CreateIdempotent(ctx, request)
	if err != nil || !isNew || created.ID != "wr1" {
		t.Fatalf("create work request: %+v new=%v err=%v", created, isNew, err)
	}
	request.Correlation["session_id"] = "mutated"
	got, err := requests.Get(ctx, "wr1")
	if err != nil || got.Correlation["session_id"] != "s1" {
		t.Fatalf("work request clone/get: %+v err=%v", got, err)
	}
	duplicate := *request
	duplicate.ID = "wr2"
	existing, isNew, err := requests.CreateIdempotent(ctx, &duplicate)
	if err != nil || isNew || existing.ID != "wr1" {
		t.Fatalf("work request idempotency: %+v new=%v err=%v", existing, isNew, err)
	}
	if _, err := requests.Get(ctx, "missing"); !errors.Is(err, ErrWorkRequestNotFound) {
		t.Fatalf("missing work request err=%v", err)
	}

	workSets := NewMemoryWorkSetStore()
	workSet := &domain.WorkSet{
		ID: "ws1", TenantID: "tenant-a", WorkRequestID: "wr1", Name: "generic-set",
		Objective: map[string]any{"goal": "move"}, Correlation: map[string]string{"run_id": "r1"},
		AggregateState: "allocating", ReplanningEpoch: 2, AllocatorVersion: "fleet-allocator/v1.0.0",
		IdempotencyKey: "ws-key", CreatedAt: now, UpdatedAt: now,
	}
	if _, isNew, err := workSets.CreateIdempotent(ctx, workSet); err != nil || !isNew {
		t.Fatalf("create work set: new=%v err=%v", isNew, err)
	}
	wsDuplicate := *workSet
	wsDuplicate.ID = "ws2"
	existingSet, isNew, err := workSets.CreateIdempotent(ctx, &wsDuplicate)
	if err != nil || isNew || existingSet.ID != "ws1" {
		t.Fatalf("work set idempotency: %+v new=%v err=%v", existingSet, isNew, err)
	}
	if gotSet, err := workSets.Get(ctx, "ws1"); err != nil || gotSet.Objective["goal"] != "move" {
		t.Fatalf("get work set: %+v err=%v", gotSet, err)
	}
	if _, err := workSets.Get(ctx, "missing"); !errors.Is(err, ErrWorkSetNotFound) {
		t.Fatalf("missing work set err=%v", err)
	}
}

func TestMemoryAssignmentAndEventStores(t *testing.T) {
	ctx := context.Background()
	now := time.Date(2026, 12, 27, 9, 0, 0, 0, time.UTC)
	assignments := NewMemoryAssignmentStore()
	distance := 12.5
	assignment := &domain.Assignment{
		ID: "a1", TenantID: "tenant-a", WorkSetID: "ws1", WorkRequestID: "wr1", JobID: "j1",
		AllocatorVersion: domain.AllocatorVersion, SelectedDeviceID: "d1",
		Candidates: []domain.Candidate{
			{DeviceID: "d1", Accepted: true, Score: 90},
			{DeviceID: "d2", Accepted: false, Score: 80, RejectReasons: []string{"ranked_out"}},
		},
		Constraints: domain.AllocationRequest{TenantID: "tenant-a"},
		CreatedAt:   now,
	}
	assignment.Candidates[1].Metrics.DistanceM = &distance
	if err := assignments.Save(ctx, assignment); err != nil {
		t.Fatalf("save assignment: %v", err)
	}
	assignment.Candidates[1].RejectReasons[0] = "mutated"
	got, err := assignments.Get(ctx, "a1")
	if err != nil || got.Candidates[1].RejectReasons[0] != "ranked_out" || got.Candidates[1].Metrics.DistanceM == nil {
		t.Fatalf("assignment clone/get: %+v err=%v", got, err)
	}
	second := *assignment
	second.ID = "a2"
	second.WorkSetID = "ws2"
	second.Candidates = nil
	if err := assignments.Save(ctx, &second); err != nil {
		t.Fatalf("save second assignment: %v", err)
	}
	listed, err := assignments.ListByWorkSet(ctx, "ws1")
	if err != nil || len(listed) != 1 || listed[0].ID != "a1" {
		t.Fatalf("list by work set: %+v err=%v", listed, err)
	}
	all, err := assignments.List(ctx)
	if err != nil || len(all) != 2 || all[0].ID != "a1" || all[1].ID != "a2" {
		t.Fatalf("list assignments: %+v err=%v", all, err)
	}
	if _, err := assignments.Get(ctx, "missing"); !errors.Is(err, ErrAssignmentNotFound) {
		t.Fatalf("missing assignment err=%v", err)
	}

	events := NewMemoryEventStore()
	event := &domain.JobEvent{
		EventID: "ev-2", JobID: "j1", EventType: "job.state", Seq: 2,
		Payload: map[string]any{"state": "running"}, ReceivedAt: now,
	}
	if created, err := events.SaveEvent(ctx, event); err != nil || !created {
		t.Fatalf("save event: created=%v err=%v", created, err)
	}
	if created, err := events.SaveEvent(ctx, event); err != nil || created {
		t.Fatalf("duplicate event must be no-op: created=%v err=%v", created, err)
	}
	first := &domain.JobEvent{EventID: "ev-1", JobID: "j1", EventType: "job.state", Seq: 1, ReceivedAt: now}
	if _, err := events.SaveEvent(ctx, first); err != nil {
		t.Fatalf("save first event: %v", err)
	}
	other := &domain.JobEvent{EventID: "ev-3", JobID: "j2", EventType: "job.state", Seq: 1, ReceivedAt: now}
	if _, err := events.SaveEvent(ctx, other); err != nil {
		t.Fatalf("save other event: %v", err)
	}
	jobEvents, err := events.ListEvents(ctx, "j1")
	if err != nil || len(jobEvents) != 2 || jobEvents[0].EventID != "ev-1" || jobEvents[1].EventID != "ev-2" {
		t.Fatalf("list events: %+v err=%v", jobEvents, err)
	}
	if gotEvent, err := events.GetEvent(ctx, "ev-2"); err != nil || gotEvent.Payload["state"] != "running" {
		t.Fatalf("get event: %+v err=%v", gotEvent, err)
	}
	if _, err := events.GetEvent(ctx, "missing"); !errors.Is(err, ErrEventNotFound) {
		t.Fatalf("missing event err=%v", err)
	}
}
