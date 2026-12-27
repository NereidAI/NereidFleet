// Copyright (C) 2026 NereidAI
// SPDX-License-Identifier: Apache-2.0

package domain

import "testing"

func TestJobHappyPath(t *testing.T) {
	j := Job{ID: "j1", Type: "demo", TargetRobot: "r1", State: JobPending}
	for _, next := range []JobState{JobDispatched, JobRunning, JobSucceeded} {
		if err := j.Transition(next); err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
	}
	if j.State != JobSucceeded {
		t.Fatalf("got %s, want SUCCEEDED", j.State)
	}
}

func TestJobIllegalTransition(t *testing.T) {
	j := Job{ID: "j2", State: JobPending}
	if err := j.Transition(JobRunning); err == nil {
		t.Fatal("expected error for PENDING -> RUNNING")
	}
	if err := j.Transition(JobDispatched); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if err := j.Transition(JobSucceeded); err == nil {
		t.Fatal("terminal skip DISPATCHED -> SUCCEEDED must be rejected")
	}
}

func TestCancelRequestedTransitions(t *testing.T) {
	legal := []JobState{JobSucceeded, JobFailed, JobCanceled, JobTimeout}
	for _, next := range legal {
		j := Job{ID: "j", State: JobDispatched}
		if err := j.Transition(JobCancelRequested); err != nil {
			t.Fatalf("DISPATCHED -> CANCEL_REQUESTED: %v", err)
		}
		if err := j.Transition(next); err != nil {
			t.Fatalf("CANCEL_REQUESTED -> %s: %v", next, err)
		}
	}
	j := Job{ID: "j", State: JobCancelRequested}
	if err := j.Transition(JobRunning); err == nil {
		t.Fatal("CANCEL_REQUESTED -> RUNNING must be rejected")
	}
}

func TestTerminalStatesRejectAll(t *testing.T) {
	for _, terminal := range []JobState{JobSucceeded, JobFailed, JobCanceled, JobTimeout} {
		j := Job{ID: "j", State: terminal}
		if err := j.Transition(JobRunning); err == nil {
			t.Fatalf("terminal state %s accepted a transition", terminal)
		}
	}
}

func TestMapGoalStatus(t *testing.T) {
	cases := map[GoalStatus]JobState{
		GoalAccepted:  JobDispatched,
		GoalExecuting: JobRunning,
		GoalSucceeded: JobSucceeded,
		GoalRejected:  JobFailed,
		GoalAborted:   JobFailed,
		GoalFailed:    JobFailed,
		GoalCanceled:  JobCanceled,
	}
	for in, want := range cases {
		got, ok := MapGoalStatus(in)
		if !ok || got != want {
			t.Fatalf("MapGoalStatus(%s) = %s,%v want %s", in, got, ok, want)
		}
	}
	if _, ok := MapGoalStatus(GoalCanceling); ok {
		t.Fatal("canceling is non-terminal and must not map to a job state")
	}
	if _, ok := MapGoalStatus(GoalUnknown); ok {
		t.Fatal("unknown must not produce a job state")
	}
}

func TestRobotCapabilityCheck(t *testing.T) {
	r := Robot{ID: "r1", Class: ClassWheeled, Capabilities: []CapabilityProfile{ProfileRobotBase, ProfileRobotNav}}
	if !r.HasCapability(ProfileRobotNav) || r.HasCapability(ProfileRobotArm) {
		t.Fatal("capability check returned wrong result")
	}
}
