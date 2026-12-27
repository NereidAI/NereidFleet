// Copyright (C) 2026 NereidAI
// SPDX-License-Identifier: Apache-2.0

package service

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/nereidai/nereidfleet/internal/audit"
	"github.com/nereidai/nereidfleet/internal/domain"
)

func TestCreateJobIdempotentReplayAndConflict(t *testing.T) {
	jobs, _, adapter, _, _ := newHarness()
	ctx := context.Background()
	deadline := time.Date(2026, 12, 27, 3, 0, 0, 0, time.UTC)
	input := CreateJobInput{
		TenantID:       "tenant-a",
		IdempotencyKey: "key-1",
		Type:           "demo-move",
		RobotID:        "r1",
		Params:         map[string]any{"destination": "wp-1"},
		SessionID:      "sess-1",
		RunID:          "run-1",
		WorkRequestID:  "wr-1",
		WorkSetID:      "ws-1",
		MissionID:      "mission-1",
		MissionHash:    "hash-1",
		PlanID:         "plan-1",
		MaxAttempts:    3,
		DeadlineAt:     &deadline,
	}

	created, isNew, err := jobs.CreateIdempotent(ctx, input)
	if err != nil || !isNew {
		t.Fatalf("first create: job=%+v new=%v err=%v", created, isNew, err)
	}
	if created.TenantID != "tenant-a" || created.IdempotencyKey != "key-1" {
		t.Fatalf("tenant/idempotency missing: %+v", created)
	}
	if created.Attempt != 1 || created.MaxAttempts != 3 || created.AssignedAt == nil {
		t.Fatalf("attempt/assigned fields mismatch: %+v", created)
	}
	if created.DeadlineAt == nil || !created.DeadlineAt.Equal(deadline) {
		t.Fatalf("deadline=%v want %v", created.DeadlineAt, deadline)
	}
	for _, key := range []string{
		"session_id", "run_id", "work_request_id", "work_set_id",
		"job_id", "mission_id", "plan_id",
	} {
		if _, ok := created.Correlation[key]; !ok {
			t.Fatalf("correlation missing key %q: %+v", key, created.Correlation)
		}
	}
	if created.Correlation["job_id"] != created.ID || created.Correlation["mission_id"] != "mission-1" {
		t.Fatalf("correlation values mismatch: %+v", created.Correlation)
	}
	if len(adapter.Commands()) != 1 {
		t.Fatalf("commands=%d want 1", len(adapter.Commands()))
	}

	replayed, isNew, err := jobs.CreateIdempotent(ctx, input)
	if err != nil || isNew {
		t.Fatalf("replay: job=%+v new=%v err=%v", replayed, isNew, err)
	}
	if replayed.ID != created.ID || replayed.LinkCommandID != created.LinkCommandID {
		t.Fatalf("replay returned different job: %+v vs %+v", replayed, created)
	}
	if len(adapter.Commands()) != 1 {
		t.Fatalf("idempotent replay dispatched again: commands=%d", len(adapter.Commands()))
	}

	conflict := input
	conflict.Params = map[string]any{"destination": "wp-2"}
	if _, _, err := jobs.CreateIdempotent(ctx, conflict); !errors.Is(err, ErrIdempotencyConflict) {
		t.Fatalf("conflict err=%v want ErrIdempotencyConflict", err)
	}
	if len(adapter.Commands()) != 1 {
		t.Fatalf("conflict dispatched command: commands=%d", len(adapter.Commands()))
	}

	otherTenant := input
	otherTenant.TenantID = "tenant-b"
	other, isNew, err := jobs.CreateIdempotent(ctx, otherTenant)
	if err != nil || !isNew || other.ID == created.ID {
		t.Fatalf("other tenant should create a new job: %+v new=%v err=%v", other, isNew, err)
	}
	if len(adapter.Commands()) != 2 {
		t.Fatalf("other tenant commands=%d want 2", len(adapter.Commands()))
	}
}

func TestCreateJobIdempotencyConcurrentReplayDispatchesOnce(t *testing.T) {
	jobs, _, adapter, _, _ := newHarness()
	ctx := context.Background()
	input := CreateJobInput{
		TenantID:       "tenant-concurrent",
		IdempotencyKey: "key-concurrent",
		Type:           "demo-free",
		RobotID:        "r1",
	}
	const workers = 8
	var wg sync.WaitGroup
	ids := make(chan string, workers)
	createdCount := make(chan bool, workers)
	errs := make(chan error, workers)
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			job, created, err := jobs.CreateIdempotent(ctx, input)
			if err != nil {
				errs <- err
				return
			}
			ids <- job.ID
			createdCount <- created
		}()
	}
	wg.Wait()
	close(ids)
	close(createdCount)
	close(errs)
	for err := range errs {
		t.Fatalf("concurrent create: %v", err)
	}
	firstID := ""
	createdTotal := 0
	for id := range ids {
		if firstID == "" {
			firstID = id
		}
		if id != firstID {
			t.Fatalf("concurrent replay returned different job ids: %s vs %s", id, firstID)
		}
	}
	for created := range createdCount {
		if created {
			createdTotal++
		}
	}
	if createdTotal != 1 {
		t.Fatalf("createdTotal=%d want 1", createdTotal)
	}
	if len(adapter.Commands()) != 1 {
		t.Fatalf("commands=%d want 1", len(adapter.Commands()))
	}
}

func TestCancelSendFailureLeavesJobUnchanged(t *testing.T) {
	jobs, _, adapter, _, _ := newHarness()
	ctx := context.Background()
	job, err := jobs.Create(ctx, CreateJobInput{Type: "demo-free", RobotID: "r1"})
	if err != nil {
		t.Fatalf("create: %v", err)
	}
	adapter.SetFailSend(true)
	if _, err := jobs.Cancel(ctx, job.ID); err == nil {
		t.Fatal("expected cancel send failure")
	}
	stored, err := jobs.Get(ctx, job.ID)
	if err != nil {
		t.Fatalf("get: %v", err)
	}
	if stored.State != domain.JobDispatched {
		t.Fatalf("state=%s want DISPATCHED after send failure", stored.State)
	}
	if stored.CancelRequestedAt != nil || stored.CancelCommandID != "" {
		t.Fatalf("cancel metadata mutated after send failure: %+v", stored)
	}
}

func TestCancelRequestedReconcileTerminalOutcomes(t *testing.T) {
	tests := []struct {
		name   string
		status domain.GoalStatus
		want   domain.JobState
	}{
		{name: "canceled", status: domain.GoalCanceled, want: domain.JobCanceled},
		{name: "succeeded race", status: domain.GoalSucceeded, want: domain.JobSucceeded},
		{name: "failed", status: domain.GoalAborted, want: domain.JobFailed},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			jobs, _, _, _, _ := newHarness()
			ctx := context.Background()
			job, err := jobs.Create(ctx, CreateJobInput{Type: "demo-free", RobotID: "r1"})
			if err != nil {
				t.Fatalf("create: %v", err)
			}
			requested, err := jobs.Cancel(ctx, job.ID)
			if err != nil || requested.State != domain.JobCancelRequested {
				t.Fatalf("cancel: %v %+v", err, requested)
			}
			out, err := jobs.Reconcile(ctx, job.ID, tt.status)
			if err != nil {
				t.Fatalf("reconcile: %v", err)
			}
			if out.State != tt.want {
				t.Fatalf("state=%s want %s", out.State, tt.want)
			}
		})
	}
}

func TestCancelPendingJobRemainsLocalTerminal(t *testing.T) {
	jobs, _, adapter, _, _ := newHarness()
	ctx := context.Background()
	pending := &domain.Job{
		ID:          "pending-local",
		TenantID:    defaultTenant,
		Type:        "demo-free",
		TargetRobot: "r1",
		State:       domain.JobPending,
		CreatedAt:   time.Now().UTC(),
		UpdatedAt:   time.Now().UTC(),
	}
	if err := jobs.jobs.Save(ctx, pending); err != nil {
		t.Fatalf("save pending: %v", err)
	}
	out, err := jobs.Cancel(ctx, pending.ID)
	if err != nil {
		t.Fatalf("cancel pending: %v", err)
	}
	if out.State != domain.JobCanceled {
		t.Fatalf("state=%s want CANCELED", out.State)
	}
	if len(adapter.Commands()) != 0 {
		t.Fatalf("pending cancel sent commands: %+v", adapter.Commands())
	}
}

func TestSweepTimeoutsUsesDeterministicClockAndAudits(t *testing.T) {
	jobs, _, _, _, sink := newHarness()
	ctx := context.Background()
	now := time.Date(2026, 12, 27, 4, 0, 0, 0, time.UTC)
	jobs.now = func() time.Time { return now }
	past := now.Add(-time.Second)
	exact := now
	future := now.Add(time.Second)

	expired, err := jobs.Create(ctx, CreateJobInput{
		Type: "demo-free", RobotID: "r1", DeadlineAt: &past,
	})
	if err != nil {
		t.Fatalf("create expired: %v", err)
	}
	exactJob, err := jobs.Create(ctx, CreateJobInput{
		Type: "demo-free", RobotID: "r1", DeadlineAt: &exact,
	})
	if err != nil {
		t.Fatalf("create exact: %v", err)
	}
	active, err := jobs.Create(ctx, CreateJobInput{
		Type: "demo-free", RobotID: "r1", DeadlineAt: &future,
	})
	if err != nil {
		t.Fatalf("create active: %v", err)
	}
	noDeadline, err := jobs.Create(ctx, CreateJobInput{Type: "demo-free", RobotID: "r1"})
	if err != nil {
		t.Fatalf("create no deadline: %v", err)
	}
	succeeded, err := jobs.Create(ctx, CreateJobInput{
		Type: "demo-free", RobotID: "r1", DeadlineAt: &past,
	})
	if err != nil {
		t.Fatalf("create succeeded: %v", err)
	}
	if _, err := jobs.Reconcile(ctx, succeeded.ID, domain.GoalExecuting); err != nil {
		t.Fatalf("reconcile executing: %v", err)
	}
	if _, err := jobs.Reconcile(ctx, succeeded.ID, domain.GoalSucceeded); err != nil {
		t.Fatalf("reconcile succeeded: %v", err)
	}

	swept, err := jobs.SweepTimeouts(ctx, now)
	if err != nil {
		t.Fatalf("sweep: %v", err)
	}
	if len(swept) != 2 {
		t.Fatalf("swept=%d want 2: %+v", len(swept), swept)
	}
	for _, id := range []string{expired.ID, exactJob.ID} {
		job, err := jobs.Get(ctx, id)
		if err != nil {
			t.Fatalf("get %s: %v", id, err)
		}
		if job.State != domain.JobTimeout || job.ResultCode != "deadline_exceeded" {
			t.Fatalf("job %s state=%s result=%s", id, job.State, job.ResultCode)
		}
	}
	for _, id := range []string{active.ID, noDeadline.ID, succeeded.ID} {
		job, err := jobs.Get(ctx, id)
		if err != nil {
			t.Fatalf("get %s: %v", id, err)
		}
		if job.State == domain.JobTimeout {
			t.Fatalf("job %s should not time out", id)
		}
	}
	timedOutEvents := 0
	for _, event := range sink.List() {
		if event.Action == audit.ActionJobTimedOut {
			timedOutEvents++
			if event.Outcome != "timed_out" || event.Detail != "deadline_exceeded" {
				t.Fatalf("unexpected timeout audit event: %+v", event)
			}
		}
	}
	if timedOutEvents != 2 {
		t.Fatalf("timeout audit events=%d want 2", timedOutEvents)
	}
}

func TestCancelTerminalJobIsIllegalState(t *testing.T) {
	jobs, _, _, _, _ := newHarness()
	ctx := context.Background()
	job, err := jobs.Create(ctx, CreateJobInput{Type: "demo-free", RobotID: "r1"})
	if err != nil {
		t.Fatalf("create: %v", err)
	}
	if _, err := jobs.Reconcile(ctx, job.ID, domain.GoalExecuting); err != nil {
		t.Fatalf("reconcile executing: %v", err)
	}
	if _, err := jobs.Reconcile(ctx, job.ID, domain.GoalSucceeded); err != nil {
		t.Fatalf("reconcile: %v", err)
	}
	if _, err := jobs.Cancel(ctx, job.ID); !errors.Is(err, ErrIllegalState) {
		t.Fatalf("cancel terminal err=%v want ErrIllegalState", err)
	}
}
