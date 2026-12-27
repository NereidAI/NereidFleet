// Copyright (C) 2026 NereidAI
// SPDX-License-Identifier: Apache-2.0

package sim_test

import (
	"context"
	"testing"
	"time"

	"github.com/nereidai/nereidfleet/internal/adapter/sim"
	"github.com/nereidai/nereidfleet/internal/domain"
	"github.com/nereidai/nereidfleet/internal/jobtype"
	"github.com/nereidai/nereidfleet/internal/service"
	"github.com/nereidai/nereidfleet/internal/store"
)

func hasProfile(device domain.Device, profile domain.CapabilityProfile) bool {
	for _, candidate := range device.CapabilityProfiles {
		if candidate == profile {
			return true
		}
	}
	return false
}

func TestFixturesContainMultiDeviceFleetAndLite3Profile(t *testing.T) {
	now := time.Date(2026, 12, 27, 11, 0, 0, 0, time.UTC)
	fixtures := sim.FixturesAt(now)
	if len(fixtures) < 4 {
		t.Fatalf("fixtures=%d want >=4", len(fixtures))
	}
	wheeled := 0
	quadruped := 0
	for _, fixture := range fixtures {
		if fixture.Device.TenantID == "" || fixture.Device.LinkDeviceID == "" || !fixture.Device.Enabled {
			t.Fatalf("incomplete fixture: %+v", fixture.Device)
		}
		if fixture.Device.Online != fixture.Snapshot.Online || !fixture.Snapshot.Online {
			t.Fatalf("fixture snapshot online mismatch: %+v", fixture)
		}
		if fixture.Snapshot.ObservedAt != now || fixture.Device.LastSnapshotAt == nil {
			t.Fatalf("fixture snapshot time mismatch: %+v", fixture)
		}
		switch fixture.Device.Class {
		case domain.ClassWheeled:
			wheeled++
			if !hasProfile(fixture.Device, domain.ProfileRobotNav) {
				t.Fatalf("wheeled fixture lacks nav profile: %+v", fixture.Device)
			}
			foundNav := false
			for _, capability := range fixture.Device.Capabilities {
				if capability.ID == "navigation.goal" {
					foundNav = true
				}
			}
			if !foundNav {
				t.Fatalf("wheeled fixture lacks navigation.goal: %+v", fixture.Device)
			}
		case domain.ClassQuadruped:
			quadruped++
			if hasProfile(fixture.Device, domain.ProfileRobotNav) {
				t.Fatal("quadruped fixture must not have nav profile")
			}
			foundRTSP := false
			for _, capability := range fixture.Device.Capabilities {
				if capability.ID == "navigation.goal" {
					t.Fatal("quadruped fixture must not have navigation.goal")
				}
				if capability.ID == "media.rtsp" {
					foundRTSP = true
				}
			}
			if !foundRTSP {
				t.Fatalf("quadruped fixture lacks media.rtsp: %+v", fixture.Device)
			}
		}
	}
	if wheeled < 3 || quadruped < 1 {
		t.Fatalf("wheeled=%d quadruped=%d", wheeled, quadruped)
	}
}

func newSimHarness(t *testing.T) (*sim.Adapter, *service.JobService, *store.MemoryJobStore, *store.MemoryEventStore) {
	t.Helper()
	now := time.Date(2026, 12, 27, 11, 30, 0, 0, time.UTC)
	adapter := sim.New(sim.FixturesAt(now))
	adapter.SetClock(func() time.Time { return now })
	jobStore := store.NewMemoryJobStore()
	eventStore := store.NewMemoryEventStore()
	eventService := service.NewEventService(jobStore, eventStore, nil)
	adapter.SetEventSink(eventService)
	robotService := service.NewRobotService(adapter)
	registry := jobtype.NewRegistry()
	if err := registry.Register(jobtype.JobType{Name: "demo-free"}); err != nil {
		t.Fatal(err)
	}
	jobs := service.NewJobService(robotService, adapter, jobStore, registry, nil)
	jobs.SetAfterChange(func(ctx context.Context) {
		if _, err := adapter.Drain(ctx); err != nil {
			t.Errorf("drain: %v", err)
		}
	})
	t.Cleanup(func() { _ = adapter.Close() })
	return adapter, jobs, jobStore, eventStore
}

func TestScriptedScriptsDriveJobStates(t *testing.T) {
	tests := []struct {
		name   string
		script sim.Script
		want   domain.JobState
	}{
		{"succeed", sim.ScriptSucceed, domain.JobSucceeded},
		{"fail_aborted", sim.ScriptFailAborted, domain.JobFailed},
		{"timeout", sim.ScriptTimeout, domain.JobTimeout},
		{"low_battery_then_fail", sim.ScriptLowBatteryThenFail, domain.JobFailed},
		{"duplicate_event", sim.ScriptDuplicateEvent, domain.JobSucceeded},
		{"redeliver_same_id", sim.ScriptRedeliverSameID, domain.JobSucceeded},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			adapter, jobs, jobStore, eventStore := newSimHarness(t)
			adapter.SetScript("link-sim-wheeled-1", tt.script)
			job, err := jobs.Create(context.Background(), service.CreateJobInput{
				Type: "demo-free", RobotID: "robot-sim-wheeled-1",
			})
			if err != nil {
				t.Fatalf("create: %v", err)
			}
			stored, err := jobStore.Get(context.Background(), job.ID)
			if err != nil {
				t.Fatalf("get: %v", err)
			}
			if stored.State != tt.want {
				t.Fatalf("state=%s want %s", stored.State, tt.want)
			}
			events, err := eventStore.ListEvents(context.Background(), job.ID)
			if err != nil {
				t.Fatalf("list events: %v", err)
			}
			if len(events) != 3 {
				t.Fatalf("stored events=%d want 3 (duplicate event_id ignored)", len(events))
			}
			if events[0].Seq != 1 || events[0].Payload["event_version"] != "nereid.event/v1" {
				t.Fatalf("unexpected event: %+v", events[0])
			}
			if events[0].ReceivedAt.IsZero() || events[0].Payload["occurred_at"] == "" {
				t.Fatalf("event timestamps missing: %+v", events[0])
			}
		})
	}
}

func TestCancelBeforeTerminalAndReleaseHeld(t *testing.T) {
	adapter, jobs, jobStore, _ := newSimHarness(t)
	ctx := context.Background()
	adapter.SetScript("link-sim-wheeled-1", sim.ScriptCancelBeforeTerminal)
	job, err := jobs.Create(ctx, service.CreateJobInput{
		Type: "demo-free", RobotID: "robot-sim-wheeled-1",
	})
	if err != nil {
		t.Fatalf("create: %v", err)
	}
	stored, err := jobStore.Get(ctx, job.ID)
	if err != nil || stored.State != domain.JobRunning {
		t.Fatalf("held terminal job state=%+v err=%v", stored, err)
	}
	if len(adapter.HeldEvents()) != 1 {
		t.Fatalf("held events=%d want 1", len(adapter.HeldEvents()))
	}
	canceled, err := jobs.Cancel(ctx, job.ID)
	if err != nil {
		t.Fatalf("cancel: %v", err)
	}
	stored, err = jobStore.Get(ctx, job.ID)
	if err != nil || stored.State != domain.JobCanceled {
		t.Fatalf("canceled state=%+v err=%v (returned %s)", stored, err, canceled.State)
	}

	second, err := jobs.Create(ctx, service.CreateJobInput{
		Type: "demo-free", RobotID: "robot-sim-wheeled-1",
	})
	if err != nil {
		t.Fatalf("create second: %v", err)
	}
	if _, err := adapter.ReleaseHeld(ctx); err != nil {
		t.Fatalf("release held: %v", err)
	}
	stored, err = jobStore.Get(ctx, second.ID)
	if err != nil || stored.State != domain.JobSucceeded {
		t.Fatalf("released held state=%+v err=%v", stored, err)
	}
}

func TestMultipleDevicesDistinctCommandsAndClose(t *testing.T) {
	adapter, jobs, jobStore, _ := newSimHarness(t)
	ctx := context.Background()
	robots := []string{"robot-sim-wheeled-1", "robot-sim-wheeled-2", "robot-sim-wheeled-3"}
	commandIDs := make(map[string]bool)
	for _, robot := range robots {
		job, err := jobs.Create(ctx, service.CreateJobInput{Type: "demo-free", RobotID: robot})
		if err != nil {
			t.Fatalf("create %s: %v", robot, err)
		}
		stored, err := jobStore.Get(ctx, job.ID)
		if err != nil || stored.State != domain.JobSucceeded {
			t.Fatalf("%s state=%+v err=%v", robot, stored, err)
		}
		if stored.LinkCommandID == "" || commandIDs[stored.LinkCommandID] {
			t.Fatalf("command id missing or duplicate: %q", stored.LinkCommandID)
		}
		commandIDs[stored.LinkCommandID] = true
	}
	if err := adapter.Close(); err != nil {
		t.Fatalf("close: %v", err)
	}
	if len(adapter.QueuedEvents()) != 0 {
		t.Fatalf("queued events after close: %d", len(adapter.QueuedEvents()))
	}
	if err := adapter.Close(); err != nil {
		t.Fatalf("second close: %v", err)
	}
}
