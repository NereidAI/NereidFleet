// Copyright (C) 2026 NereidAI
// SPDX-License-Identifier: Apache-2.0

package service

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/nereidai/nereidfleet/internal/audit"
	"github.com/nereidai/nereidfleet/internal/domain"
	"github.com/nereidai/nereidfleet/internal/store"
)

func newEventHarness() (*JobService, *EventService, *store.MemoryEventStore, *audit.MemorySink) {
	jobs, _, _, _, sink := newHarness()
	eventStore := store.NewMemoryEventStore()
	eventService := NewEventService(jobs.jobs, eventStore, sink)
	return jobs, eventService, eventStore, sink
}

func makeIngestEvent(eventID, jobID, eventType, state string, seq int64) domain.IngestEvent {
	return domain.IngestEvent{
		EventVersion: EventVersionV1,
		EventID:      eventID,
		EventType:    eventType,
		OccurredAt:   time.Date(2026, 12, 27, 10, 0, 0, 0, time.UTC),
		Source:       domain.EventSource{Product: "nereidagent", DeviceID: "d1", EdgeID: "edge-1"},
		TenantID:     "tenant-event",
		Correlation:  map[string]string{"job_id": jobID, "mission_id": "mission-1"},
		JobID:        jobID,
		MissionID:    "mission-1",
		Seq:          seq,
		State:        state,
	}
}

func TestIngestEventAppliesStateAndDeduplicates(t *testing.T) {
	jobs, eventService, eventStore, sink := newEventHarness()
	ctx := context.Background()
	job, err := jobs.Create(ctx, CreateJobInput{
		Type: "demo-free", RobotID: "r1", MissionID: "mission-1",
	})
	if err != nil {
		t.Fatalf("create: %v", err)
	}
	started := makeIngestEvent("ev-1", job.ID, "mission.started", "executing", 1)
	updated, duplicate, err := eventService.Ingest(ctx, started)
	if err != nil || duplicate || updated.State != domain.JobRunning {
		t.Fatalf("ingest executing: job=%+v duplicate=%v err=%v", updated, duplicate, err)
	}
	completed := makeIngestEvent("ev-2", job.ID, "mission.completed", "succeeded", 2)
	updated, duplicate, err = eventService.Ingest(ctx, completed)
	if err != nil || duplicate || updated.State != domain.JobSucceeded {
		t.Fatalf("ingest succeeded: job=%+v duplicate=%v err=%v", updated, duplicate, err)
	}
	events, err := eventStore.ListEvents(ctx, job.ID)
	if err != nil || len(events) != 2 {
		t.Fatalf("events=%+v err=%v", events, err)
	}
	if events[0].Payload["event_id"] != "ev-1" || events[1].Payload["state"] != "succeeded" {
		t.Fatalf("event payload mismatch: %+v", events)
	}

	replayed, duplicate, err := eventService.Ingest(ctx, started)
	if err != nil || !duplicate || replayed.State != domain.JobSucceeded {
		t.Fatalf("duplicate replay: job=%+v duplicate=%v err=%v", replayed, duplicate, err)
	}
	events, _ = eventStore.ListEvents(ctx, job.ID)
	if len(events) != 2 {
		t.Fatalf("duplicate stored extra event: %d", len(events))
	}
	ingested := 0
	duplicates := 0
	for _, event := range sink.List() {
		switch event.Action {
		case audit.ActionEventIngested:
			ingested++
			if event.Actor != defaultEventActor || event.EventID == "" ||
				event.Correlation["mission_id"] != "mission-1" || event.MissionID != "mission-1" {
				t.Fatalf("ingest audit metadata missing: %+v", event)
			}
		case audit.ActionEventDuplicate:
			duplicates++
		}
	}
	if ingested != 2 || duplicates != 1 {
		t.Fatalf("audit ingested=%d duplicates=%d", ingested, duplicates)
	}
}

func TestIngestEventPersistsUnknownAndCancelingWithoutTransition(t *testing.T) {
	jobs, eventService, eventStore, _ := newEventHarness()
	ctx := context.Background()
	job, err := jobs.Create(ctx, CreateJobInput{Type: "demo-free", RobotID: "r1"})
	if err != nil {
		t.Fatalf("create: %v", err)
	}
	for i, state := range []string{"canceling", "unknown"} {
		event := makeIngestEvent(
			"ev-ignored-"+state, job.ID, "mission.step.started", state, int64(i+1),
		)
		updated, duplicate, err := eventService.Ingest(ctx, event)
		if err != nil || duplicate || updated.State != domain.JobDispatched {
			t.Fatalf("state %s: job=%+v duplicate=%v err=%v", state, updated, duplicate, err)
		}
	}
	events, err := eventStore.ListEvents(ctx, job.ID)
	if err != nil || len(events) != 2 {
		t.Fatalf("ignored state events not persisted: %+v err=%v", events, err)
	}
}

func TestIngestEventIllegalTransitionConflictsAndAudits(t *testing.T) {
	jobs, eventService, eventStore, sink := newEventHarness()
	ctx := context.Background()
	job, err := jobs.Create(ctx, CreateJobInput{Type: "demo-free", RobotID: "r1"})
	if err != nil {
		t.Fatalf("create: %v", err)
	}
	if _, err := jobs.Reconcile(ctx, job.ID, domain.GoalExecuting); err != nil {
		t.Fatalf("reconcile executing: %v", err)
	}
	if _, err := jobs.Reconcile(ctx, job.ID, domain.GoalSucceeded); err != nil {
		t.Fatalf("reconcile succeeded: %v", err)
	}
	event := makeIngestEvent("ev-conflict", job.ID, "mission.step.started", "executing", 1)
	_, _, err = eventService.Ingest(ctx, event)
	if !errors.Is(err, ErrEventConflict) {
		t.Fatalf("err=%v want ErrEventConflict", err)
	}
	stored, err := jobs.Get(ctx, job.ID)
	if err != nil || stored.State != domain.JobSucceeded {
		t.Fatalf("conflict corrupted job: %+v err=%v", stored, err)
	}
	events, _ := eventStore.ListEvents(ctx, job.ID)
	if len(events) != 0 {
		t.Fatalf("conflict stored event: %+v", events)
	}
	rejected := 0
	for _, item := range sink.List() {
		if item.Action == audit.ActionEventRejected && item.Outcome == "conflict" {
			rejected++
		}
	}
	if rejected != 1 {
		t.Fatalf("rejected audit count=%d want 1", rejected)
	}
}

func TestIngestEventEnforcesMonotonicSeqAndRecordsGap(t *testing.T) {
	jobs, eventService, _, sink := newEventHarness()
	ctx := context.Background()
	job, err := jobs.Create(ctx, CreateJobInput{Type: "demo-free", RobotID: "r1"})
	if err != nil {
		t.Fatalf("create: %v", err)
	}
	first := makeIngestEvent("ev-seq-1", job.ID, "mission.started", "executing", 1)
	if _, _, err := eventService.Ingest(ctx, first); err != nil {
		t.Fatalf("first event: %v", err)
	}
	duplicateSeq := makeIngestEvent("ev-seq-dup", job.ID, "mission.step.started", "executing", 1)
	if _, _, err := eventService.Ingest(ctx, duplicateSeq); !errors.Is(err, ErrEventConflict) {
		t.Fatalf("duplicate seq err=%v want ErrEventConflict", err)
	}
	gap := makeIngestEvent("ev-seq-3", job.ID, "mission.completed", "succeeded", 3)
	updated, duplicate, err := eventService.Ingest(ctx, gap)
	if err != nil || duplicate || updated.State != domain.JobSucceeded {
		t.Fatalf("gap event: job=%+v duplicate=%v err=%v", updated, duplicate, err)
	}
	foundGap := false
	for _, item := range sink.List() {
		if item.Action == audit.ActionEventIngested && strings.Contains(item.Detail, "sequence_gap") {
			foundGap = true
		}
	}
	if !foundGap {
		t.Fatal("sequence gap was not recorded in audit")
	}
}

func TestIngestEventValidatesEnvelope(t *testing.T) {
	jobs, eventService, _, _ := newEventHarness()
	ctx := context.Background()
	job, err := jobs.Create(ctx, CreateJobInput{Type: "demo-free", RobotID: "r1"})
	if err != nil {
		t.Fatalf("create: %v", err)
	}
	cases := []struct {
		name   string
		mutate func(*domain.IngestEvent)
	}{
		{"version", func(e *domain.IngestEvent) { e.EventVersion = "nereid.event/v2" }},
		{"type", func(e *domain.IngestEvent) { e.EventType = "unknown.event" }},
		{"job id", func(e *domain.IngestEvent) {
			e.JobID = ""
			e.Correlation = nil
		}},
		{"seq", func(e *domain.IngestEvent) { e.Seq = -1 }},
	}
	for _, tt := range cases {
		t.Run(tt.name, func(t *testing.T) {
			event := makeIngestEvent("ev-invalid-"+tt.name, job.ID, "mission.started", "executing", 1)
			tt.mutate(&event)
			if _, _, err := eventService.Ingest(ctx, event); !errors.Is(err, ErrInvalidEvent) {
				t.Fatalf("err=%v want ErrInvalidEvent", err)
			}
		})
	}
	missing := makeIngestEvent("ev-missing-job", "missing-job", "mission.started", "executing", 1)
	if _, _, err := eventService.Ingest(ctx, missing); !errors.Is(err, store.ErrJobNotFound) {
		t.Fatalf("missing job err=%v want ErrJobNotFound", err)
	}
}

func TestIngestEventActorAndFailedStateMapping(t *testing.T) {
	jobs, eventService, _, sink := newEventHarness()
	ctx := audit.WithActor(context.Background(), "machine-client")
	job, err := jobs.Create(ctx, CreateJobInput{Type: "demo-free", RobotID: "r1"})
	if err != nil {
		t.Fatalf("create: %v", err)
	}
	event := makeIngestEvent("ev-failed", job.ID, "mission.step.failed", "failed", 1)
	updated, _, err := eventService.Ingest(ctx, event)
	if err != nil || updated.State != domain.JobFailed {
		t.Fatalf("failed mapping: job=%+v err=%v", updated, err)
	}
	for _, item := range sink.List() {
		if item.Action == audit.ActionEventIngested && item.Actor != "machine-client" {
			t.Fatalf("actor=%q want machine-client", item.Actor)
		}
	}
}
