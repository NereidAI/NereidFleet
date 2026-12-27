// Copyright (C) 2026 NereidAI
// SPDX-License-Identifier: Apache-2.0

package service

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/nereidai/nereidfleet/internal/adapter/sim"
	"github.com/nereidai/nereidfleet/internal/domain"
	"github.com/nereidai/nereidfleet/internal/jobtype"
	"github.com/nereidai/nereidfleet/internal/store"
)

type workHarness struct {
	adapter      *sim.Adapter
	devices      *DeviceService
	workRequests *WorkRequestService
	allocations  *AllocationService
	workSets     *WorkSetService
	jobs         *JobService
	jobStore     *store.MemoryJobStore
}

func newWorkHarness(t *testing.T) *workHarness {
	t.Helper()
	now := time.Now().UTC()
	fixtures := sim.FixturesAt(now)
	adapter := sim.New(fixtures)
	adapter.SetClock(func() time.Time { return now })
	jobStore := store.NewMemoryJobStore()
	eventStore := store.NewMemoryEventStore()
	deviceStore := store.NewMemoryDeviceStore()
	workRequestStore := store.NewMemoryWorkRequestStore()
	workSetStore := store.NewMemoryWorkSetStore()
	assignmentStore := store.NewMemoryAssignmentStore()
	deviceService := NewDeviceService(deviceStore)
	for _, fixture := range fixtures {
		if _, err := deviceService.Create(context.Background(), &fixture.Device); err != nil {
			t.Fatalf("seed device: %v", err)
		}
		if err := deviceService.SaveSnapshot(context.Background(), &fixture.Snapshot); err != nil {
			t.Fatalf("seed snapshot: %v", err)
		}
	}
	robotService := NewRobotService(adapter)
	registry := jobtype.NewRegistry()
	if err := registry.Register(jobtype.JobType{Name: "demo-free"}); err != nil {
		t.Fatal(err)
	}
	jobService := NewJobService(robotService, adapter, jobStore, registry, nil)
	eventService := NewEventService(jobStore, eventStore, nil)
	workRequestService := NewWorkRequestService(workRequestStore)
	allocationService := NewAllocationService(deviceStore, assignmentStore, jobStore)
	workSetService := NewWorkSetService(
		workSetStore, workRequestStore, assignmentStore, jobStore, deviceStore, jobService,
	)
	eventService.SetAfterJobChange(func(ctx context.Context, job *domain.Job) {
		if job.WorkSetID != "" {
			if _, err := workSetService.RefreshAggregate(ctx, job.WorkSetID); err != nil {
				t.Errorf("refresh work set: %v", err)
			}
		}
	})
	adapter.SetEventSink(eventService)
	jobService.SetAfterChange(func(ctx context.Context) {
		if _, err := adapter.Drain(ctx); err != nil {
			t.Errorf("drain: %v", err)
		}
	})
	t.Cleanup(func() { _ = adapter.Close() })
	return &workHarness{
		adapter:      adapter,
		devices:      deviceService,
		workRequests: workRequestService,
		allocations:  allocationService,
		workSets:     workSetService,
		jobs:         jobService,
		jobStore:     jobStore,
	}
}

func TestWorkSetFlowAllocatesDistinctDevicesAndAggregates(t *testing.T) {
	h := newWorkHarness(t)
	ctx := context.Background()
	request, created, err := h.workRequests.Create(ctx, CreateWorkRequestInput{
		TenantID: "default", ApplicationID: "app-1", IdempotencyKey: "wr-1",
		IntentSummary: "generic multi-device work",
		Constraints:   domain.AllocationRequest{RequiredCapabilities: []string{"navigation.goal"}},
	})
	if err != nil || !created {
		t.Fatalf("create work request: request=%+v created=%v err=%v", request, created, err)
	}
	replayedRequest, created, err := h.workRequests.Create(ctx, CreateWorkRequestInput{
		TenantID: "default", ApplicationID: "app-1", IdempotencyKey: "wr-1",
		IntentSummary: "generic multi-device work",
		Constraints:   domain.AllocationRequest{RequiredCapabilities: []string{"navigation.goal"}},
	})
	if err != nil || created || replayedRequest.ID != request.ID {
		t.Fatalf("work request replay: %+v created=%v err=%v", replayedRequest, created, err)
	}
	if _, _, err := h.workRequests.Create(ctx, CreateWorkRequestInput{
		TenantID: "default", ApplicationID: "app-1", IdempotencyKey: "wr-1",
		IntentSummary: "changed",
	}); !errors.Is(err, ErrIdempotencyConflict) {
		t.Fatalf("work request conflict err=%v", err)
	}

	allocation := domain.AllocationRequest{
		RequiredCapabilities: []string{"navigation.goal"},
		MinBatteryPct:        50,
		MaxSnapshotAge:       time.Minute,
		RequireHealthy:       true,
	}
	input := CreateWorkSetInput{
		TenantID: "default", WorkRequestID: request.ID, Name: "generic-set",
		IdempotencyKey: "ws-1",
		Correlation:    map[string]string{"session_id": "sess-1", "run_id": "run-1"},
		Objective:      map[string]any{"goal": "generic"},
		Items: []CreateWorkSetItem{
			{Sequence: 3, JobType: "demo-free", Allocation: allocation},
			{Sequence: 1, JobType: "demo-free", Allocation: allocation},
			{Sequence: 2, JobType: "demo-free", Allocation: allocation},
		},
	}
	result, created, err := h.workSets.Create(ctx, input)
	if err != nil || !created {
		t.Fatalf("create work set: result=%+v created=%v err=%v", result, created, err)
	}
	if len(result.Assignments) != 3 || len(result.Jobs) != 3 {
		t.Fatalf("assignments=%d jobs=%d", len(result.Assignments), len(result.Jobs))
	}
	selected := make(map[string]bool)
	commandIDs := make(map[string]bool)
	for _, job := range result.Jobs {
		if job.WorkSetID != result.WorkSet.ID || job.MissionID == "" {
			t.Fatalf("job missing work set/mission: %+v", job)
		}
		if job.Correlation["job_id"] != job.ID || job.Correlation["session_id"] != "sess-1" {
			t.Fatalf("job correlation mismatch: %+v", job.Correlation)
		}
		if job.State != domain.JobSucceeded {
			t.Fatalf("job state=%s want SUCCEEDED", job.State)
		}
		if job.LinkCommandID == "" || commandIDs[job.LinkCommandID] {
			t.Fatalf("command id missing/duplicate: %q", job.LinkCommandID)
		}
		commandIDs[job.LinkCommandID] = true
		selected[job.TargetRobot] = true
	}
	if len(selected) != 3 {
		t.Fatalf("selected devices=%v want 3 distinct", selected)
	}
	if selected["robot-sim-quadruped-lite3"] {
		t.Fatal("quadruped without navigation.goal must not be selected")
	}
	for _, assignment := range result.Assignments {
		if assignment.AllocatorVersion != domain.AllocatorVersion || assignment.JobID == "" {
			t.Fatalf("assignment incomplete: %+v", assignment)
		}
	}
	if result.WorkSet.AggregateState != "succeeded" {
		t.Fatalf("aggregate state=%q want succeeded", result.WorkSet.AggregateState)
	}

	replayed, created, err := h.workSets.Create(ctx, input)
	if err != nil || created || replayed.WorkSet.ID != result.WorkSet.ID {
		t.Fatalf("work set replay: %+v created=%v err=%v", replayed, created, err)
	}
	if len(replayed.Jobs) != 3 {
		t.Fatalf("work set replay jobs=%d want 3", len(replayed.Jobs))
	}
	conflict := input
	conflict.Name = "different"
	if _, _, err := h.workSets.Create(ctx, conflict); !errors.Is(err, ErrIdempotencyConflict) {
		t.Fatalf("work set conflict err=%v", err)
	}

	plan, err := h.allocations.Plan(ctx, allocation)
	if err != nil || plan.Assignment.SelectedDeviceID == "" {
		t.Fatalf("direct allocation: plan=%+v err=%v", plan, err)
	}
	if _, err := h.allocations.GetAssignment(ctx, plan.Assignment.ID); err != nil {
		t.Fatalf("get assignment: %v", err)
	}
}

func TestWorkSetAllocationFailureReturnsReasons(t *testing.T) {
	h := newWorkHarness(t)
	ctx := context.Background()
	_, _, err := h.workSets.Create(ctx, CreateWorkSetInput{
		TenantID: "default", Name: "impossible",
		Items: []CreateWorkSetItem{{
			Sequence: 1, JobType: "demo-free",
			Allocation: domain.AllocationRequest{
				RequiredCapabilities: []string{"media.capture_still"},
				MinBatteryPct:        95,
				MaxSnapshotAge:       time.Minute,
				RequireHealthy:       true,
			},
		}},
	})
	if !errors.Is(err, domain.ErrNoEligibleDevice) {
		t.Fatalf("err=%v want ErrNoEligibleDevice", err)
	}
	list, err := h.workSets.ListResults(ctx)
	if err != nil || len(list) != 1 {
		t.Fatalf("list work sets: %+v err=%v", list, err)
	}
	if list[0].WorkSet.AggregateState != "allocation_failed" {
		t.Fatalf("aggregate state=%q", list[0].WorkSet.AggregateState)
	}
	if len(list[0].Assignments) != 1 || len(list[0].Assignments[0].Candidates) == 0 {
		t.Fatalf("reasons not persisted: %+v", list[0].Assignments)
	}
}

func TestDeviceServiceConflictsAndSnapshots(t *testing.T) {
	h := newWorkHarness(t)
	ctx := context.Background()
	if _, err := h.devices.Create(ctx, &domain.Device{ID: "dup-id", LinkDeviceID: "link-sim-wheeled-1"}); !errors.Is(err, ErrDeviceConflict) {
		t.Fatalf("duplicate link err=%v", err)
	}
	if _, err := h.devices.Create(ctx, &domain.Device{ID: "robot-sim-wheeled-1", LinkDeviceID: "new-link"}); !errors.Is(err, ErrDeviceConflict) {
		t.Fatalf("duplicate id err=%v", err)
	}
	snapshots, err := h.devices.ListSnapshots(ctx, "robot-sim-wheeled-1")
	if err != nil || len(snapshots) != 1 {
		t.Fatalf("snapshots=%+v err=%v", snapshots, err)
	}
	if _, err := h.devices.ListSnapshots(ctx, "missing"); !errors.Is(err, store.ErrDeviceNotFound) {
		t.Fatalf("missing device snapshots err=%v", err)
	}
}

func TestAggregateStateTable(t *testing.T) {
	cases := []struct {
		name string
		jobs []*domain.Job
		want string
	}{
		{"empty", nil, "pending"},
		{"active", []*domain.Job{{State: domain.JobRunning}}, "active"},
		{"succeeded", []*domain.Job{{State: domain.JobSucceeded}, {State: domain.JobSucceeded}}, "succeeded"},
		{"failed", []*domain.Job{{State: domain.JobFailed}, {State: domain.JobTimeout}}, "failed"},
		{"canceled", []*domain.Job{{State: domain.JobCanceled}}, "canceled"},
		{"partial", []*domain.Job{{State: domain.JobSucceeded}, {State: domain.JobFailed}}, "partial"},
	}
	for _, tt := range cases {
		t.Run(tt.name, func(t *testing.T) {
			if got := aggregateState(tt.jobs); got != tt.want {
				t.Fatalf("aggregateState=%q want %q", got, tt.want)
			}
		})
	}
}
