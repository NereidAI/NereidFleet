// Copyright (C) 2026 NereidAI
// SPDX-License-Identifier: Apache-2.0

package domain

import "time"

// WorkRequest is the tenant-scoped generic unit of requested work.
type WorkRequest struct {
	ID             string
	TenantID       string
	ApplicationID  string
	IdempotencyKey string
	Correlation    map[string]string
	IntentSummary  string
	Desired        map[string]any
	Constraints    AllocationRequest
	Status         string
	CreatedAt      time.Time
	UpdatedAt      time.Time
}

// WorkSet groups generic work items without introducing a vertical-specific
// campaign aggregate.
type WorkSet struct {
	ID               string
	TenantID         string
	WorkRequestID    string
	Name             string
	Objective        map[string]any
	Correlation      map[string]string
	AggregateState   string
	ReplanningEpoch  int
	AllocatorVersion string
	IdempotencyKey   string
	CreatedAt        time.Time
	UpdatedAt        time.Time
}

// WorkSetItem is one ordered allocation request within a WorkSet.
type WorkSetItem struct {
	Sequence   int
	JobID      string
	Allocation AllocationRequest
}

// WorkSetAllocationRequest plans an ordered group of work items.
type WorkSetAllocationRequest struct {
	WorkSet    WorkSet
	Items      []WorkSetItem
	Devices    []DeviceWithSnapshot
	ActiveJobs []*Job
	Now        time.Time
}

// WorkSetAllocationPlan contains one allocation plan per ordered item.
type WorkSetAllocationPlan struct {
	WorkSetID string
	Plans     []*AssignmentPlan
}

// JobEvent is a de-duplicated ingest event stored for one Job.
type JobEvent struct {
	EventID    string
	JobID      string
	EventType  string
	Seq        int64
	Payload    map[string]any
	ReceivedAt time.Time
}

// EventSource identifies the producing product and device/edge.
type EventSource struct {
	Product  string `json:"product"`
	DeviceID string `json:"device_id"`
	EdgeID   string `json:"edge_id"`
}

// IngestEvent is the normalized nereid.event/v1 envelope accepted by Fleet.
type IngestEvent struct {
	EventVersion  string            `json:"event_version"`
	EventID       string            `json:"event_id"`
	EventType     string            `json:"event_type"`
	OccurredAt    time.Time         `json:"occurred_at"`
	Source        EventSource       `json:"source"`
	TenantID      string            `json:"tenant_id"`
	Correlation   map[string]string `json:"correlation"`
	JobID         string            `json:"job_id"`
	MissionID     string            `json:"mission_id"`
	Seq           int64             `json:"seq"`
	State         string            `json:"state"`
	StepID        string            `json:"step_id"`
	Capability    string            `json:"capability"`
	CanonicalHash string            `json:"canonical_hash"`
	Risk          string            `json:"risk"`
	Result        map[string]any    `json:"result"`
	Error         map[string]any    `json:"error"`
	ArtifactRefs  []string          `json:"artifact_refs"`
}
