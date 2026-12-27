// Copyright (C) 2026 NereidAI
// SPDX-License-Identifier: Apache-2.0

package domain

import (
	"errors"
	"math"
	"sort"
	"time"
)

// AllocatorVersion identifies the deterministic filtering and scoring rules.
// Bump it when scoring or stable reason semantics change.
const AllocatorVersion = "fleet-allocator/v1.0.0"

const (
	// DefaultMinBatteryPct is used when an allocation request leaves the
	// minimum battery threshold unset.
	DefaultMinBatteryPct = 20
	// DefaultSnapshotMaxAge bounds how old the latest device observation may be.
	DefaultSnapshotMaxAge = 30 * time.Second
	// DefaultMaxActiveJobsPerDevice applies when concurrent placement is allowed
	// without an explicit per-device limit.
	DefaultMaxActiveJobsPerDevice = 1
)

// ErrNoEligibleDevice is returned when every candidate is filtered or ranked
// out. The typed error retains the complete candidate report.
var ErrNoEligibleDevice = errors.New("no eligible device")

// NoEligibleDeviceError carries the full deterministic allocation report.
type NoEligibleDeviceError struct {
	Plan *AssignmentPlan
}

func (e *NoEligibleDeviceError) Error() string {
	return ErrNoEligibleDevice.Error()
}

func (e *NoEligibleDeviceError) Unwrap() error {
	return ErrNoEligibleDevice
}

// GeoPoint uses WGS84 latitude and longitude in degrees.
type GeoPoint struct {
	Latitude  float64
	Longitude float64
}

// Pose is a local planar position in meters and heading in radians.
type Pose struct {
	X     float64
	Y     float64
	Theta float64
	Frame string
}

// DeviceCapability is one canonical capability record for a device.
type DeviceCapability struct {
	ID         string
	Kind       string
	AdapterRef string
	Details    map[string]any
	UpdatedAt  time.Time
}

// Device is the authoritative fleet device record.
type Device struct {
	ID                 string
	TenantID           string
	LinkDeviceID       string
	Name               string
	Class              RobotClass
	Enabled            bool
	Zone               string
	Location           *GeoPoint
	CapabilityProfiles []CapabilityProfile
	Capabilities       []DeviceCapability
	HealthReady        *bool
	AvailableFrom      *time.Time
	AvailableUntil     *time.Time
	Online             bool
	BatteryPct         int
	LastState          string
	LastSnapshotAt     *time.Time
	Metadata           map[string]string
	CreatedAt          time.Time
	UpdatedAt          time.Time
}

// DeviceSnapshot is the latest or historical device observation used by the
// allocator. The store layer may persist additional raw telemetry separately.
type DeviceSnapshot struct {
	DeviceID   string
	Online     bool
	BatteryPct int
	State      string
	Charging   bool
	Pose       *Pose
	Location   *GeoPoint
	Telemetry  map[string]any
	ObservedAt time.Time
	ReceivedAt time.Time
}

// DeviceWithSnapshot joins authoritative device configuration with the
// observation used for one allocation decision.
type DeviceWithSnapshot struct {
	Device   Device
	Snapshot DeviceSnapshot
}

// AllocationRequest contains deterministic constraints and scoring inputs.
type AllocationRequest struct {
	TenantID               string
	WorkRequestID          string
	WorkSetID              string
	JobID                  string
	AssignmentID           string
	RequiredCapabilities   []string
	RequiredProfiles       []CapabilityProfile
	Zone                   string
	TargetLocation         *GeoPoint
	TargetPose             *Pose
	MinBatteryPct          int
	ChargingOverride       bool
	MaxSnapshotAge         time.Duration
	RequireHealthy         bool
	AllowConcurrent        bool
	MaxActiveJobsPerDevice int
	WindowStart            *time.Time
	WindowEnd              *time.Time
}

// CandidateMetrics records the values used to explain an allocation decision.
type CandidateMetrics struct {
	SnapshotAgeSeconds      float64
	BatteryPct              int
	BatteryHeadroomPct      int
	RequiredCapabilityCount int
	MatchedCapabilityCount  int
	MissingCapabilities     []string
	ActiveJobCount          int
	CapabilityScore         float64
	BatteryScore            float64
	LoadScore               float64
	FreshnessScore          float64
	ProximityScore          float64
	DistanceM               *float64
	Score                   float64
}

// Candidate is the per-device allocation record persisted in an Assignment.
type Candidate struct {
	DeviceID      string
	Accepted      bool
	Score         float64
	Metrics       CandidateMetrics
	RejectReasons []string
}

// Assignment is the selected-device decision and its complete candidate list.
type Assignment struct {
	ID               string
	TenantID         string
	WorkSetID        string
	WorkRequestID    string
	JobID            string
	AllocatorVersion string
	SelectedDeviceID string
	Candidates       []Candidate
	Constraints      AllocationRequest
	CreatedAt        time.Time
}

// AssignmentPlan is the pure allocator result.
type AssignmentPlan struct {
	Assignment Assignment
}

var legacyProfileCapabilities = map[CapabilityProfile]string{
	ProfileRobotBase:     "status.battery",
	ProfileRobotNav:      "navigation.goal",
	ProfileRobotCamera:   "media.capture_still",
	ProfileRobotLegged:   "motion.velocity",
	ProfileRobotArm:      "manipulation.joint_trajectory",
	ProfileRobotHumanoid: "humanoid.whole_body",
}

func (r AllocationRequest) normalized() AllocationRequest {
	out := r
	if out.MinBatteryPct == 0 {
		out.MinBatteryPct = DefaultMinBatteryPct
	}
	if out.MaxSnapshotAge == 0 {
		out.MaxSnapshotAge = DefaultSnapshotMaxAge
	}
	if out.MaxActiveJobsPerDevice == 0 {
		out.MaxActiveJobsPerDevice = DefaultMaxActiveJobsPerDevice
	}
	return out
}

func (r AllocationRequest) requiredCapabilityIDs() []string {
	seen := make(map[string]struct{})
	ids := make([]string, 0, len(r.RequiredCapabilities)+len(r.RequiredProfiles))
	add := func(id string) {
		if id == "" {
			return
		}
		if _, ok := seen[id]; ok {
			return
		}
		seen[id] = struct{}{}
		ids = append(ids, id)
	}
	for _, id := range r.RequiredCapabilities {
		add(id)
	}
	for _, profile := range r.RequiredProfiles {
		if id, ok := legacyProfileCapabilities[profile]; ok {
			add(id)
		} else {
			add(string(profile))
		}
	}
	sort.Strings(ids)
	return ids
}

// PlanAllocation is a pure deterministic allocation function. It performs no
// I/O, random selection, network access, or persistence.
func PlanAllocation(
	request AllocationRequest,
	devices []DeviceWithSnapshot,
	activeJobs []*Job,
	now time.Time,
) (*AssignmentPlan, error) {
	req := request.normalized()
	required := req.requiredCapabilityIDs()
	activeCounts := countActiveJobsByDevice(activeJobs)

	candidates := make([]Candidate, 0, len(devices))
	eligible := make([]int, 0)
	for _, item := range devices {
		candidate := evaluateCandidate(item, req, required, activeCounts, now)
		if candidate.Accepted {
			eligible = append(eligible, len(candidates))
		}
		candidates = append(candidates, candidate)
	}

	sort.SliceStable(eligible, func(i, j int) bool {
		left := candidates[eligible[i]]
		right := candidates[eligible[j]]
		if left.Metrics.Score != right.Metrics.Score {
			return left.Metrics.Score > right.Metrics.Score
		}
		return left.DeviceID < right.DeviceID
	})

	selectedDeviceID := ""
	if len(eligible) > 0 {
		winner := eligible[0]
		selectedDeviceID = candidates[winner].DeviceID
		candidates[winner].Accepted = true
		candidates[winner].RejectReasons = nil
		for _, idx := range eligible[1:] {
			candidates[idx].Accepted = false
			candidates[idx].RejectReasons = append(
				candidates[idx].RejectReasons, "ranked_out",
			)
		}
	}

	sort.SliceStable(candidates, func(i, j int) bool {
		return candidates[i].DeviceID < candidates[j].DeviceID
	})

	plan := &AssignmentPlan{Assignment: Assignment{
		ID:               req.AssignmentID,
		TenantID:         req.TenantID,
		WorkSetID:        req.WorkSetID,
		WorkRequestID:    req.WorkRequestID,
		JobID:            req.JobID,
		AllocatorVersion: AllocatorVersion,
		SelectedDeviceID: selectedDeviceID,
		Candidates:       candidates,
		Constraints:      req,
		CreatedAt:        now,
	}}
	if selectedDeviceID == "" {
		return plan, &NoEligibleDeviceError{Plan: plan}
	}
	return plan, nil
}

func evaluateCandidate(
	item DeviceWithSnapshot,
	req AllocationRequest,
	required []string,
	activeCounts map[string]int,
	now time.Time,
) Candidate {
	device := item.Device
	snapshot := item.Snapshot
	reasons := make([]string, 0)

	if req.TenantID != "" && device.TenantID != req.TenantID {
		reasons = append(reasons, "tenant_mismatch")
	}
	if !device.Enabled {
		reasons = append(reasons, "disabled")
	}
	if !snapshot.Online {
		reasons = append(reasons, "offline")
	}

	age := now.Sub(snapshot.ObservedAt)
	if req.MaxSnapshotAge > 0 && age > req.MaxSnapshotAge {
		reasons = append(reasons, "stale_snapshot")
	}

	if (req.WindowStart != nil && now.Before(*req.WindowStart)) ||
		(req.WindowEnd != nil && now.After(*req.WindowEnd)) ||
		(device.AvailableFrom != nil && now.Before(*device.AvailableFrom)) ||
		(device.AvailableUntil != nil && now.After(*device.AvailableUntil)) {
		reasons = append(reasons, "outside_time_window")
	}

	if req.Zone != "" && device.Zone != req.Zone {
		reasons = append(reasons, "zone_mismatch")
	}

	capabilitySet := make(map[string]struct{}, len(device.Capabilities))
	for _, capability := range device.Capabilities {
		if capability.ID != "" {
			capabilitySet[capability.ID] = struct{}{}
		}
	}
	missing := make([]string, 0)
	matched := 0
	for _, id := range required {
		if _, ok := capabilitySet[id]; ok {
			matched++
			continue
		}
		missing = append(missing, id)
		reasons = append(reasons, "missing_capability:"+id)
	}

	batteryThreshold := req.MinBatteryPct
	batteryAllowed := batteryThreshold < 0 || snapshot.BatteryPct >= batteryThreshold
	if !batteryAllowed && req.ChargingOverride && snapshot.Charging {
		batteryAllowed = true
	}
	if !batteryAllowed {
		reasons = append(reasons, "battery_below_threshold")
	}

	if req.RequireHealthy && (device.HealthReady == nil || !*device.HealthReady) {
		reasons = append(reasons, "health_failed")
	}

	activeJobs := activeCounts[device.ID]
	if device.LinkDeviceID != "" && device.LinkDeviceID != device.ID {
		activeJobs += activeCounts[device.LinkDeviceID]
	}
	if activeJobs > 0 && !req.AllowConcurrent {
		reasons = append(reasons, "active_job_conflict")
	}
	if req.AllowConcurrent && req.MaxActiveJobsPerDevice > 0 &&
		activeJobs >= req.MaxActiveJobsPerDevice {
		reasons = append(reasons, "over_load_limit")
	}

	capabilityScore := 1.0
	if len(required) > 0 {
		capabilityScore = float64(matched) / float64(len(required))
	}
	batteryScore := clampUnit(float64(snapshot.BatteryPct) / 100.0)
	loadScore := 1.0
	if req.AllowConcurrent && req.MaxActiveJobsPerDevice > 0 {
		loadScore = clampUnit(1.0 - float64(activeJobs)/float64(req.MaxActiveJobsPerDevice))
	} else if activeJobs > 0 {
		loadScore = 0
	}
	freshnessScore := 1.0
	if req.MaxSnapshotAge > 0 {
		freshnessScore = clampUnit(1.0 - age.Seconds()/req.MaxSnapshotAge.Seconds())
	}

	distance, proximityScore := proximityMetrics(req, item)
	score := 100 * (0.45*capabilityScore +
		0.20*batteryScore +
		0.15*loadScore +
		0.10*freshnessScore +
		0.10*proximityScore)

	return Candidate{
		DeviceID: device.ID,
		Accepted: len(reasons) == 0,
		Score:    score,
		Metrics: CandidateMetrics{
			SnapshotAgeSeconds:      age.Seconds(),
			BatteryPct:              snapshot.BatteryPct,
			BatteryHeadroomPct:      snapshot.BatteryPct - batteryThreshold,
			RequiredCapabilityCount: len(required),
			MatchedCapabilityCount:  matched,
			MissingCapabilities:     missing,
			ActiveJobCount:          activeJobs,
			CapabilityScore:         capabilityScore,
			BatteryScore:            batteryScore,
			LoadScore:               loadScore,
			FreshnessScore:          freshnessScore,
			ProximityScore:          proximityScore,
			DistanceM:               distance,
			Score:                   score,
		},
		RejectReasons: reasons,
	}
}

func countActiveJobsByDevice(jobs []*Job) map[string]int {
	counts := make(map[string]int)
	for _, job := range jobs {
		if job == nil || isTerminalJobState(job.State) {
			continue
		}
		counts[job.TargetRobot]++
	}
	return counts
}

func isTerminalJobState(state JobState) bool {
	switch state {
	case JobSucceeded, JobFailed, JobCanceled, JobTimeout:
		return true
	default:
		return false
	}
}

func proximityMetrics(req AllocationRequest, item DeviceWithSnapshot) (*float64, float64) {
	if req.TargetLocation != nil {
		source := item.Device.Location
		if source == nil {
			source = item.Snapshot.Location
		}
		if source != nil {
			distance := haversineMeters(*source, *req.TargetLocation)
			return &distance, 1.0 / (1.0 + distance/1000.0)
		}
	}
	if req.TargetPose != nil && item.Snapshot.Pose != nil {
		dx := item.Snapshot.Pose.X - req.TargetPose.X
		dy := item.Snapshot.Pose.Y - req.TargetPose.Y
		distance := math.Hypot(dx, dy)
		return &distance, 1.0 / (1.0 + distance/10.0)
	}
	return nil, 0.5
}

func haversineMeters(a, b GeoPoint) float64 {
	const earthRadiusM = 6_371_000.0
	lat1 := a.Latitude * math.Pi / 180
	lat2 := b.Latitude * math.Pi / 180
	dLat := (b.Latitude - a.Latitude) * math.Pi / 180
	dLon := (b.Longitude - a.Longitude) * math.Pi / 180
	h := math.Sin(dLat/2)*math.Sin(dLat/2) +
		math.Cos(lat1)*math.Cos(lat2)*math.Sin(dLon/2)*math.Sin(dLon/2)
	return 2 * earthRadiusM * math.Asin(math.Sqrt(h))
}

func clampUnit(v float64) float64 {
	if v < 0 {
		return 0
	}
	if v > 1 {
		return 1
	}
	return v
}

// PlanWorkSetAllocations orders items by explicit sequence and assigns
// distinct idle devices by default. Newly planned jobs are treated as active
// load for later items in the same WorkSet.
func PlanWorkSetAllocations(request WorkSetAllocationRequest) (*WorkSetAllocationPlan, error) {
	items := append([]WorkSetItem(nil), request.Items...)
	sort.SliceStable(items, func(i, j int) bool {
		if items[i].Sequence != items[j].Sequence {
			return items[i].Sequence < items[j].Sequence
		}
		return items[i].JobID < items[j].JobID
	})

	activeJobs := append([]*Job(nil), request.ActiveJobs...)
	plan := &WorkSetAllocationPlan{WorkSetID: request.WorkSet.ID}
	for _, item := range items {
		req := item.Allocation
		if req.JobID == "" {
			req.JobID = item.JobID
		}
		if req.WorkSetID == "" {
			req.WorkSetID = request.WorkSet.ID
		}
		if req.WorkRequestID == "" {
			req.WorkRequestID = request.WorkSet.WorkRequestID
		}
		if req.TenantID == "" {
			req.TenantID = request.WorkSet.TenantID
		}

		assignmentPlan, err := PlanAllocation(req, request.Devices, activeJobs, request.Now)
		plan.Plans = append(plan.Plans, assignmentPlan)
		if err != nil {
			return plan, err
		}
		if assignmentPlan.Assignment.SelectedDeviceID != "" {
			activeJobs = append(activeJobs, &Job{
				ID:          req.JobID,
				TargetRobot: assignmentPlan.Assignment.SelectedDeviceID,
				State:       JobPending,
				CreatedAt:   request.Now,
				UpdatedAt:   request.Now,
			})
		}
	}
	return plan, nil
}
