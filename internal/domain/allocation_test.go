// Copyright (C) 2026 NereidAI
// SPDX-License-Identifier: Apache-2.0

package domain

import (
	"errors"
	"testing"
	"time"
)

var allocationNow = time.Date(2026, 12, 27, 2, 0, 0, 0, time.UTC)

func boolPointer(v bool) *bool { return &v }

func allocationDevice(id string, mutate func(*DeviceWithSnapshot)) DeviceWithSnapshot {
	item := DeviceWithSnapshot{
		Device: Device{
			ID:          id,
			TenantID:    "tenant-1",
			Enabled:     true,
			Zone:        "zone-a",
			HealthReady: boolPointer(true),
			Capabilities: []DeviceCapability{
				{ID: "status.battery", Kind: "read"},
				{ID: "navigation.goal", Kind: "write"},
			},
		},
		Snapshot: DeviceSnapshot{
			DeviceID:   id,
			Online:     true,
			BatteryPct: 80,
			State:      "idle",
			ObservedAt: allocationNow,
		},
	}
	if mutate != nil {
		mutate(&item)
	}
	return item
}

func baseAllocationRequest() AllocationRequest {
	return AllocationRequest{
		TenantID:             "tenant-1",
		RequiredCapabilities: []string{"navigation.goal"},
		MinBatteryPct:        20,
		MaxSnapshotAge:       time.Minute,
		RequireHealthy:       true,
	}
}

func findCandidate(t *testing.T, plan *AssignmentPlan, deviceID string) Candidate {
	t.Helper()
	if plan == nil {
		t.Fatal("expected non-nil plan")
	}
	for _, candidate := range plan.Assignment.Candidates {
		if candidate.DeviceID == deviceID {
			return candidate
		}
	}
	t.Fatalf("candidate %s not found", deviceID)
	return Candidate{}
}

func assertReason(t *testing.T, candidate Candidate, want string) {
	t.Helper()
	for _, reason := range candidate.RejectReasons {
		if reason == want {
			return
		}
	}
	t.Fatalf("candidate %s reasons=%v, want reason %q", candidate.DeviceID, candidate.RejectReasons, want)
}

func TestPlanAllocationStableRejectReasons(t *testing.T) {
	tests := []struct {
		name       string
		device     func() DeviceWithSnapshot
		request    func() AllocationRequest
		activeJobs []*Job
		wantReason string
	}{
		{
			name: "tenant mismatch",
			device: func() DeviceWithSnapshot {
				return allocationDevice("d1", func(d *DeviceWithSnapshot) { d.Device.TenantID = "other" })
			},
			request:    baseAllocationRequest,
			wantReason: "tenant_mismatch",
		},
		{
			name: "disabled",
			device: func() DeviceWithSnapshot {
				return allocationDevice("d1", func(d *DeviceWithSnapshot) { d.Device.Enabled = false })
			},
			request:    baseAllocationRequest,
			wantReason: "disabled",
		},
		{
			name: "offline",
			device: func() DeviceWithSnapshot {
				return allocationDevice("d1", func(d *DeviceWithSnapshot) { d.Snapshot.Online = false })
			},
			request:    baseAllocationRequest,
			wantReason: "offline",
		},
		{
			name: "stale snapshot",
			device: func() DeviceWithSnapshot {
				return allocationDevice("d1", func(d *DeviceWithSnapshot) {
					d.Snapshot.ObservedAt = allocationNow.Add(-2 * time.Minute)
				})
			},
			request:    baseAllocationRequest,
			wantReason: "stale_snapshot",
		},
		{
			name: "outside request time window",
			device: func() DeviceWithSnapshot {
				return allocationDevice("d1", nil)
			},
			request: func() AllocationRequest {
				req := baseAllocationRequest()
				end := allocationNow.Add(-time.Minute)
				req.WindowEnd = &end
				return req
			},
			wantReason: "outside_time_window",
		},
		{
			name: "outside device availability window",
			device: func() DeviceWithSnapshot {
				return allocationDevice("d1", func(d *DeviceWithSnapshot) {
					end := allocationNow.Add(-time.Minute)
					d.Device.AvailableUntil = &end
				})
			},
			request:    baseAllocationRequest,
			wantReason: "outside_time_window",
		},
		{
			name: "zone mismatch",
			device: func() DeviceWithSnapshot {
				return allocationDevice("d1", func(d *DeviceWithSnapshot) { d.Device.Zone = "zone-b" })
			},
			request: func() AllocationRequest {
				req := baseAllocationRequest()
				req.Zone = "zone-a"
				return req
			},
			wantReason: "zone_mismatch",
		},
		{
			name: "missing capability",
			device: func() DeviceWithSnapshot {
				return allocationDevice("d1", nil)
			},
			request: func() AllocationRequest {
				req := baseAllocationRequest()
				req.RequiredCapabilities = []string{"media.capture_still"}
				return req
			},
			wantReason: "missing_capability:media.capture_still",
		},
		{
			name: "battery below threshold",
			device: func() DeviceWithSnapshot {
				return allocationDevice("d1", func(d *DeviceWithSnapshot) { d.Snapshot.BatteryPct = 19 })
			},
			request:    baseAllocationRequest,
			wantReason: "battery_below_threshold",
		},
		{
			name: "health failed",
			device: func() DeviceWithSnapshot {
				return allocationDevice("d1", func(d *DeviceWithSnapshot) { d.Device.HealthReady = boolPointer(false) })
			},
			request:    baseAllocationRequest,
			wantReason: "health_failed",
		},
		{
			name: "active job conflict",
			device: func() DeviceWithSnapshot {
				return allocationDevice("d1", nil)
			},
			request: baseAllocationRequest,
			activeJobs: []*Job{
				{ID: "j-active", TargetRobot: "d1", State: JobRunning},
			},
			wantReason: "active_job_conflict",
		},
		{
			name: "over concurrent load limit",
			device: func() DeviceWithSnapshot {
				return allocationDevice("d1", nil)
			},
			request: func() AllocationRequest {
				req := baseAllocationRequest()
				req.AllowConcurrent = true
				req.MaxActiveJobsPerDevice = 2
				return req
			},
			activeJobs: []*Job{
				{ID: "j-1", TargetRobot: "d1", State: JobRunning},
				{ID: "j-2", TargetRobot: "d1", State: JobDispatched},
			},
			wantReason: "over_load_limit",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			devices := []DeviceWithSnapshot{tt.device()}
			req := tt.request()
			plan, err := PlanAllocation(req, devices, tt.activeJobs, allocationNow)
			if !errors.Is(err, ErrNoEligibleDevice) {
				t.Fatalf("err=%v, want ErrNoEligibleDevice", err)
			}
			var noDevice *NoEligibleDeviceError
			if !errors.As(err, &noDevice) || noDevice.Plan == nil {
				t.Fatalf("error does not carry assignment plan: %v", err)
			}
			candidate := findCandidate(t, plan, "d1")
			if candidate.Accepted {
				t.Fatalf("candidate should be rejected: %+v", candidate)
			}
			assertReason(t, candidate, tt.wantReason)
		})
	}
}

func TestBatteryBoundaryAndChargingOverride(t *testing.T) {
	devices := []DeviceWithSnapshot{
		allocationDevice("equal", func(d *DeviceWithSnapshot) { d.Snapshot.BatteryPct = 20 }),
	}
	plan, err := PlanAllocation(baseAllocationRequest(), devices, nil, allocationNow)
	if err != nil {
		t.Fatalf("equal threshold should pass: %v", err)
	}
	if plan.Assignment.SelectedDeviceID != "equal" {
		t.Fatalf("selected=%q", plan.Assignment.SelectedDeviceID)
	}

	low := []DeviceWithSnapshot{
		allocationDevice("low", func(d *DeviceWithSnapshot) {
			d.Snapshot.BatteryPct = 10
			d.Snapshot.Charging = true
		}),
	}
	req := baseAllocationRequest()
	req.ChargingOverride = true
	plan, err = PlanAllocation(req, low, nil, allocationNow)
	if err != nil {
		t.Fatalf("charging override should pass: %v", err)
	}
	if plan.Assignment.SelectedDeviceID != "low" {
		t.Fatalf("selected=%q", plan.Assignment.SelectedDeviceID)
	}

	req.ChargingOverride = false
	_, err = PlanAllocation(req, low, nil, allocationNow)
	if !errors.Is(err, ErrNoEligibleDevice) {
		t.Fatalf("without override err=%v", err)
	}
}

func TestLegacyProfilesMapToCanonicalCapabilities(t *testing.T) {
	devices := []DeviceWithSnapshot{
		allocationDevice("d1", func(d *DeviceWithSnapshot) {
			d.Device.Capabilities = []DeviceCapability{{ID: "navigation.goal"}}
		}),
	}
	req := baseAllocationRequest()
	req.RequiredCapabilities = nil
	req.RequiredProfiles = []CapabilityProfile{ProfileRobotNav}
	plan, err := PlanAllocation(req, devices, nil, allocationNow)
	if err != nil {
		t.Fatalf("profile requirement should map: %v", err)
	}
	if plan.Assignment.SelectedDeviceID != "d1" {
		t.Fatalf("selected=%q", plan.Assignment.SelectedDeviceID)
	}
}

func TestPlanAllocationDeterministicTieBreakAndRankedOut(t *testing.T) {
	devices := []DeviceWithSnapshot{
		allocationDevice("zeta", nil),
		allocationDevice("alpha", nil),
		allocationDevice("mid", func(d *DeviceWithSnapshot) { d.Snapshot.BatteryPct = 50 }),
	}
	req := baseAllocationRequest()

	var first *AssignmentPlan
	for i := 0; i < 20; i++ {
		shuffled := []DeviceWithSnapshot{devices[2], devices[0], devices[1]}
		plan, err := PlanAllocation(req, shuffled, nil, allocationNow)
		if err != nil {
			t.Fatalf("allocation failed on iteration %d: %v", i, err)
		}
		if plan.Assignment.SelectedDeviceID != "alpha" {
			t.Fatalf("iteration %d selected=%q, want alpha", i, plan.Assignment.SelectedDeviceID)
		}
		if first == nil {
			first = plan
			continue
		}
		if first.Assignment.SelectedDeviceID != plan.Assignment.SelectedDeviceID {
			t.Fatal("selection changed across repeated runs")
		}
	}

	if got := first.Assignment.Candidates[0].DeviceID; got != "alpha" {
		t.Fatalf("candidates must be sorted by device id, first=%q", got)
	}
	rankedOut := findCandidate(t, first, "mid")
	if rankedOut.Accepted {
		t.Fatalf("lower-score eligible candidate should be marked ranked_out: %+v", rankedOut)
	}
	assertReason(t, rankedOut, "ranked_out")
	if first.Assignment.AllocatorVersion != AllocatorVersion {
		t.Fatalf("version=%q want %q", first.Assignment.AllocatorVersion, AllocatorVersion)
	}
}

func TestPlanAllocationCountsConcurrentLoad(t *testing.T) {
	devices := []DeviceWithSnapshot{allocationDevice("d1", nil)}
	req := baseAllocationRequest()
	req.AllowConcurrent = true
	req.MaxActiveJobsPerDevice = 3
	active := []*Job{
		{ID: "j1", TargetRobot: "d1", State: JobRunning},
		{ID: "j2", TargetRobot: "d1", State: JobPending},
	}
	plan, err := PlanAllocation(req, devices, active, allocationNow)
	if err != nil {
		t.Fatalf("two active jobs below limit should pass: %v", err)
	}
	candidate := findCandidate(t, plan, "d1")
	if candidate.Metrics.ActiveJobCount != 2 {
		t.Fatalf("active count=%d want 2", candidate.Metrics.ActiveJobCount)
	}
	if candidate.Metrics.LoadScore <= 0 || candidate.Metrics.LoadScore >= 1 {
		t.Fatalf("load score=%v should be between 0 and 1", candidate.Metrics.LoadScore)
	}
}

func TestPlanWorkSetAssignsDistinctIdleDevicesInSequenceOrder(t *testing.T) {
	devices := []DeviceWithSnapshot{
		allocationDevice("d-a", nil),
		allocationDevice("d-b", nil),
		allocationDevice("d-c", nil),
	}
	workSet := WorkSet{ID: "ws-1", TenantID: "tenant-1"}
	items := []WorkSetItem{
		{Sequence: 2, JobID: "job-2", Allocation: baseAllocationRequest()},
		{Sequence: 1, JobID: "job-1", Allocation: baseAllocationRequest()},
		{Sequence: 3, JobID: "job-3", Allocation: baseAllocationRequest()},
	}
	plan, err := PlanWorkSetAllocations(WorkSetAllocationRequest{
		WorkSet: workSet,
		Items:   items,
		Devices: devices,
		Now:     allocationNow,
	})
	if err != nil {
		t.Fatalf("workset allocation failed: %v", err)
	}
	if len(plan.Plans) != 3 {
		t.Fatalf("plans=%d want 3", len(plan.Plans))
	}
	wantJobs := []string{"job-1", "job-2", "job-3"}
	wantDevices := []string{"d-a", "d-b", "d-c"}
	for i, wantJob := range wantJobs {
		if plan.Plans[i].Assignment.JobID != wantJob {
			t.Fatalf("plan %d job=%q want %q", i, plan.Plans[i].Assignment.JobID, wantJob)
		}
		if got := plan.Plans[i].Assignment.SelectedDeviceID; got != wantDevices[i] {
			t.Fatalf("job %s selected=%q want %q", wantJob, got, wantDevices[i])
		}
	}
}
