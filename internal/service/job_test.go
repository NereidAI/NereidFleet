// Copyright (C) 2026 NereidAI
// SPDX-License-Identifier: Apache-2.0

package service

import (
	"context"
	"errors"
	"testing"

	"github.com/nereidai/nereidfleet/internal/adapter/fake"
	"github.com/nereidai/nereidfleet/internal/audit"
	"github.com/nereidai/nereidfleet/internal/domain"
	"github.com/nereidai/nereidfleet/internal/jobtype"
	"github.com/nereidai/nereidfleet/internal/store"
)

func newHarness() (*JobService, *RobotService, *fake.Adapter, *jobtype.Registry, *audit.MemorySink) {
	robots := []domain.Robot{
		{
			ID: "r1", LinkDeviceID: "d1", Name: "r1", Class: domain.ClassWheeled,
			Capabilities: []domain.CapabilityProfile{domain.ProfileRobotBase, domain.ProfileRobotNav},
		},
		{
			ID: "r2", LinkDeviceID: "d2", Name: "r2", Class: domain.ClassArm,
			Capabilities: []domain.CapabilityProfile{domain.ProfileRobotBase, domain.ProfileRobotArm},
		},
	}
	adapter := fake.New(robots)
	robotService := NewRobotService(adapter)
	registry := jobtype.NewRegistry()
	_ = registry.Register(jobtype.JobType{
		Name:           "demo-move",
		RequireProfile: string(domain.ProfileRobotNav),
		Schema: map[string]any{
			"type":                 "object",
			"additionalProperties": false,
			"required":             []any{"destination"},
			"properties": map[string]any{
				"destination": map[string]any{"type": "string"},
			},
		},
	})
	_ = registry.Register(jobtype.JobType{Name: "demo-free"})
	sink := audit.NewMemorySink()
	jobService := NewJobService(robotService, adapter, store.NewMemoryJobStore(), registry, sink)
	return jobService, robotService, adapter, registry, sink
}

func TestCreateJobDispatchesGoalCommand(t *testing.T) {
	jobs, _, adapter, _, _ := newHarness()
	ctx := context.Background()

	job, err := jobs.Create(ctx, CreateJobInput{
		Type:    "demo-move",
		RobotID: "r1",
		Params:  map[string]any{"destination": "wp-1"},
	})
	if err != nil {
		t.Fatalf("create: %v", err)
	}
	if job.State != domain.JobDispatched {
		t.Fatalf("state = %s, want DISPATCHED", job.State)
	}
	cmds := adapter.Commands()
	if len(cmds) != 1 || cmds[0].CatalogName != "Goal" || cmds[0].DeviceID != "d1" {
		t.Fatalf("unexpected commands: %+v", cmds)
	}
}

func TestCreateJobRejectsUnknownType(t *testing.T) {
	jobs, _, _, _, _ := newHarness()
	_, err := jobs.Create(context.Background(), CreateJobInput{Type: "nope", RobotID: "r1"})
	if !errors.Is(err, jobtype.ErrUnknownType) {
		t.Fatalf("err = %v, want ErrUnknownType", err)
	}
}

func TestCreateJobRejectsBadParams(t *testing.T) {
	jobs, _, _, _, _ := newHarness()
	_, err := jobs.Create(context.Background(), CreateJobInput{
		Type: "demo-move", RobotID: "r1", Params: map[string]any{"destination": 7},
	})
	if !errors.Is(err, jobtype.ErrInvalidParams) {
		t.Fatalf("err = %v, want ErrInvalidParams", err)
	}
	_, err = jobs.Create(context.Background(), CreateJobInput{
		Type: "demo-move", RobotID: "r1", Params: map[string]any{"unexpected": "x"},
	})
	if !errors.Is(err, jobtype.ErrInvalidParams) {
		t.Fatalf("err = %v, want ErrInvalidParams for unknown property", err)
	}
}

func TestCreateJobRejectsMissingCapability(t *testing.T) {
	jobs, _, _, _, _ := newHarness()
	_, err := jobs.Create(context.Background(), CreateJobInput{
		Type: "demo-move", RobotID: "r2", Params: map[string]any{"destination": "wp"},
	})
	if !errors.Is(err, ErrCapabilityDenied) {
		t.Fatalf("err = %v, want ErrCapabilityDenied", err)
	}
}

func TestCreateJobUnknownRobot(t *testing.T) {
	jobs, _, _, _, _ := newHarness()
	_, err := jobs.Create(context.Background(), CreateJobInput{Type: "demo-free", RobotID: "nope"})
	if !errors.Is(err, ErrRobotNotFound) {
		t.Fatalf("err = %v, want ErrRobotNotFound", err)
	}
}

func TestCreateJobValidation(t *testing.T) {
	jobs, _, _, _, _ := newHarness()
	if _, err := jobs.Create(context.Background(), CreateJobInput{RobotID: "r1"}); !errors.Is(err, ErrInvalidJob) {
		t.Fatalf("err = %v, want ErrInvalidJob", err)
	}
}

func TestParameterlessTypeRejectsParams(t *testing.T) {
	jobs, _, _, _, _ := newHarness()
	_, err := jobs.Create(context.Background(), CreateJobInput{
		Type: "demo-free", RobotID: "r1", Params: map[string]any{"x": 1},
	})
	if !errors.Is(err, jobtype.ErrInvalidParams) {
		t.Fatalf("err = %v, want ErrInvalidParams", err)
	}
}

func TestCancelDispatchedJobSendsGoalCancel(t *testing.T) {
	jobs, _, adapter, _, _ := newHarness()
	ctx := context.Background()
	job, _ := jobs.Create(ctx, CreateJobInput{Type: "demo-free", RobotID: "r1"})

	canceled, err := jobs.Cancel(ctx, job.ID)
	if err != nil {
		t.Fatalf("cancel: %v", err)
	}
	if canceled.State != domain.JobCancelRequested {
		t.Fatalf("state = %s, want CANCEL_REQUESTED", canceled.State)
	}
	if canceled.CancelRequestedAt == nil || canceled.CancelCommandID == "" {
		t.Fatalf("cancel metadata missing: %+v", canceled)
	}
	cmds := adapter.Commands()
	if len(cmds) != 2 || cmds[1].CatalogName != "GoalCancel" {
		t.Fatalf("expected GoalCancel second, got %+v", cmds)
	}
	confirmed, err := jobs.Reconcile(ctx, job.ID, domain.GoalCanceled)
	if err != nil || confirmed.State != domain.JobCanceled {
		t.Fatalf("reconcile canceled: %v %v", confirmed, err)
	}
}

func TestReconcileMapsGoalStatus(t *testing.T) {
	jobs, _, _, _, _ := newHarness()
	ctx := context.Background()
	job, _ := jobs.Create(ctx, CreateJobInput{Type: "demo-free", RobotID: "r1"})

	running, err := jobs.Reconcile(ctx, job.ID, domain.GoalExecuting)
	if err != nil || running.State != domain.JobRunning {
		t.Fatalf("reconcile executing: %v %s", err, running.State)
	}
	done, err := jobs.Reconcile(ctx, job.ID, domain.GoalSucceeded)
	if err != nil || done.State != domain.JobSucceeded {
		t.Fatalf("reconcile succeeded: %v %s", err, done.State)
	}
	if _, err := jobs.Reconcile(ctx, job.ID, domain.GoalAborted); !errors.Is(err, ErrIllegalState) {
		t.Fatalf("terminal transition err = %v, want ErrIllegalState", err)
	}
}

func TestReconcileIgnoresNonTerminalStatus(t *testing.T) {
	jobs, _, _, _, _ := newHarness()
	ctx := context.Background()
	job, _ := jobs.Create(ctx, CreateJobInput{Type: "demo-free", RobotID: "r1"})

	out, err := jobs.Reconcile(ctx, job.ID, domain.GoalCanceling)
	if err != nil || out.State != domain.JobDispatched {
		t.Fatalf("canceling must not change state, got %s err %v", out.State, err)
	}
}

func TestSendFailureMarksJobFailed(t *testing.T) {
	jobs, _, adapter, _, _ := newHarness()
	adapter.SetFailSend(true)
	job, err := jobs.Create(context.Background(), CreateJobInput{Type: "demo-free", RobotID: "r1"})
	if err == nil {
		t.Fatal("expected send error")
	}
	stored, getErr := jobs.Get(context.Background(), job.ID)
	if getErr != nil || stored.State != domain.JobFailed {
		t.Fatalf("stored state = %s, want FAILED (err %v)", stored.State, getErr)
	}
}

func TestAuditEventsOnDispatchAndCancel(t *testing.T) {
	jobs, _, _, _, sink := newHarness()
	ctx := context.Background()
	job, err := jobs.Create(ctx, CreateJobInput{Type: "demo-free", RobotID: "r1"})
	if err != nil {
		t.Fatalf("create: %v", err)
	}
	if _, err := jobs.Cancel(ctx, job.ID); err != nil {
		t.Fatalf("cancel: %v", err)
	}

	events := sink.List()
	if len(events) != 3 {
		t.Fatalf("got %d events, want 3: %+v", len(events), events)
	}
	want := []audit.Action{
		audit.ActionJobCreated, audit.ActionJobDispatched, audit.ActionJobCancelRequested,
	}
	for i, action := range want {
		if events[i].Action != action {
			t.Fatalf("event %d = %s, want %s", i, events[i].Action, action)
		}
		if events[i].Actor != defaultActor || events[i].JobID != job.ID || events[i].Time.IsZero() {
			t.Fatalf("event metadata incomplete: %+v", events[i])
		}
	}
	if events[1].CommandID == "" || events[1].CatalogName != "Goal" {
		t.Fatalf("dispatch event missing command details: %+v", events[1])
	}
}

func TestAuditRecordsDispatchFailure(t *testing.T) {
	jobs, _, adapter, _, sink := newHarness()
	adapter.SetFailSend(true)
	_, _ = jobs.Create(context.Background(), CreateJobInput{Type: "demo-free", RobotID: "r1"})

	events := sink.List()
	last := events[len(events)-1]
	if last.Action != audit.ActionJobDispatchFailed || last.Outcome != "failed" || last.Detail == "" {
		t.Fatalf("unexpected failure event: %+v", last)
	}
}

func TestAuditActorFromContext(t *testing.T) {
	jobs, _, _, _, sink := newHarness()
	ctx := audit.WithActor(context.Background(), "operator-42")
	if _, err := jobs.Create(ctx, CreateJobInput{Type: "demo-free", RobotID: "r1"}); err != nil {
		t.Fatalf("create: %v", err)
	}
	for _, event := range sink.List() {
		if event.Actor != "operator-42" {
			t.Fatalf("actor = %q, want operator-42", event.Actor)
		}
	}
}
