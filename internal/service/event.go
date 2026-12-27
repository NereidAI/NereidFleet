// Copyright (C) 2026 NereidAI
// SPDX-License-Identifier: Apache-2.0

package service

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/nereidai/nereidfleet/internal/audit"
	"github.com/nereidai/nereidfleet/internal/domain"
	"github.com/nereidai/nereidfleet/internal/store"
)

const (
	EventVersionV1    = "nereid.event/v1"
	defaultEventActor = "event-ingest"
)

var (
	ErrInvalidEvent  = errors.New("invalid event")
	ErrEventConflict = errors.New("event conflict")
)

var knownEventTypes = map[string]struct{}{
	"agent.accepted":         {},
	"agent.rejected":         {},
	"mission.accepted":       {},
	"mission.persisted":      {},
	"mission.started":        {},
	"mission.step.started":   {},
	"mission.step.succeeded": {},
	"mission.step.failed":    {},
	"mission.step.retrying":  {},
	"mission.step.skipped":   {},
	"mission.safety_paused":  {},
	"mission.completed":      {},
	"mission.partial":        {},
	"mission.failed":         {},
	"mission.canceled":       {},
	"mission.expired":        {},
	"audit.record":           {},
	"artifact.available":     {},
	"artifact.upload_failed": {},
}

type EventService struct {
	jobs           store.JobStore
	events         store.EventStore
	audit          audit.Sink
	now            func() time.Time
	afterJobChange func(context.Context, *domain.Job)
}

func (s *EventService) SetAfterJobChange(fn func(context.Context, *domain.Job)) {
	s.afterJobChange = fn
}

func (s *EventService) notifyJobChange(ctx context.Context, job *domain.Job) {
	if s.afterJobChange != nil && job != nil {
		s.afterJobChange(ctx, job)
	}
}

func NewEventService(jobs store.JobStore, events store.EventStore, sink audit.Sink) *EventService {
	if sink == nil {
		sink = audit.NoopSink{}
	}
	return &EventService{
		jobs:   jobs,
		events: events,
		audit:  sink,
		now:    time.Now,
	}
}

// Ingest validates and applies one normalized nereid.event/v1 envelope.
// Duplicate event ids are idempotent no-ops returning the stored job.
func (s *EventService) Ingest(ctx context.Context, event domain.IngestEvent) (*domain.Job, bool, error) {
	if event.EventID == "" {
		s.recordEvent(ctx, event, nil, audit.ActionEventRejected, "invalid", "event_id is required")
		return nil, false, fmt.Errorf("%w: event_id is required", ErrInvalidEvent)
	}

	existing, err := s.events.GetEvent(ctx, event.EventID)
	if err == nil {
		job, jobErr := s.jobs.Get(ctx, existing.JobID)
		if jobErr != nil {
			return nil, true, jobErr
		}
		s.recordEvent(ctx, event, job, audit.ActionEventDuplicate, "duplicate", "")
		return job, true, nil
	}
	if !errors.Is(err, store.ErrEventNotFound) {
		return nil, false, err
	}

	if event.EventVersion != EventVersionV1 {
		s.recordEvent(ctx, event, nil, audit.ActionEventRejected, "invalid", "unsupported event_version")
		return nil, false, fmt.Errorf("%w: unsupported event_version %q", ErrInvalidEvent, event.EventVersion)
	}
	if _, ok := knownEventTypes[event.EventType]; !ok {
		s.recordEvent(ctx, event, nil, audit.ActionEventRejected, "invalid", "unknown event_type")
		return nil, false, fmt.Errorf("%w: unknown event_type %q", ErrInvalidEvent, event.EventType)
	}
	jobID := event.JobID
	if jobID == "" && event.Correlation != nil {
		jobID = event.Correlation["job_id"]
	}
	if jobID == "" {
		s.recordEvent(ctx, event, nil, audit.ActionEventRejected, "invalid", "job_id is required")
		return nil, false, fmt.Errorf("%w: job_id is required", ErrInvalidEvent)
	}
	if event.Seq < 0 {
		s.recordEvent(ctx, event, nil, audit.ActionEventRejected, "invalid", "seq must be non-negative")
		return nil, false, fmt.Errorf("%w: seq must be non-negative", ErrInvalidEvent)
	}

	job, err := s.jobs.Get(ctx, jobID)
	if err != nil {
		s.recordEvent(ctx, event, nil, audit.ActionEventRejected, "not_found", err.Error())
		return nil, false, err
	}

	existingEvents, err := s.events.ListEvents(ctx, jobID)
	if err != nil {
		return nil, false, err
	}
	maxSeq := int64(0)
	for _, item := range existingEvents {
		if item.Seq > maxSeq {
			maxSeq = item.Seq
		}
	}
	if event.Seq > 0 && maxSeq > 0 && event.Seq <= maxSeq {
		s.recordEvent(ctx, event, job, audit.ActionEventRejected, "conflict",
			fmt.Sprintf("non-monotonic seq %d after %d", event.Seq, maxSeq))
		return nil, false, fmt.Errorf("%w: non-monotonic seq %d after %d", ErrEventConflict, event.Seq, maxSeq)
	}
	gap := maxSeq > 0 && event.Seq > maxSeq+1

	target, hasTarget := eventTargetState(event)
	transitioned := false
	if hasTarget && job.State != target {
		probe := *job
		if err := probe.Transition(target); err != nil {
			s.recordEvent(ctx, event, job, audit.ActionEventRejected, "conflict", err.Error())
			return nil, false, fmt.Errorf("%w: %v", ErrEventConflict, err)
		}
		if err := job.Transition(target); err != nil {
			s.recordEvent(ctx, event, job, audit.ActionEventRejected, "conflict", err.Error())
			return nil, false, fmt.Errorf("%w: %v", ErrEventConflict, err)
		}
		job.UpdatedAt = s.now().UTC()
		if err := s.jobs.Save(ctx, job); err != nil {
			return nil, false, err
		}
		transitioned = true
	}

	payload := eventPayload(event)
	record := &domain.JobEvent{
		EventID:    event.EventID,
		JobID:      jobID,
		EventType:  event.EventType,
		Seq:        event.Seq,
		Payload:    payload,
		ReceivedAt: s.now().UTC(),
	}
	created, err := s.events.SaveEvent(ctx, record)
	if err != nil {
		return nil, false, err
	}
	if !created {
		s.recordEvent(ctx, event, job, audit.ActionEventDuplicate, "duplicate", "")
		return job, true, nil
	}

	outcome := "recorded"
	detail := ""
	if transitioned {
		outcome = "applied"
	} else if hasTarget {
		detail = "state_unchanged"
	} else {
		detail = "state_ignored"
	}
	if gap {
		if detail != "" {
			detail += "; "
		}
		detail += fmt.Sprintf("sequence_gap: expected > %d got %d", maxSeq, event.Seq)
	}
	s.recordEvent(ctx, event, job, audit.ActionEventIngested, outcome, detail)
	s.notifyJobChange(ctx, job)
	return job, false, nil
}

func eventTargetState(event domain.IngestEvent) (domain.JobState, bool) {
	state := strings.ToLower(strings.TrimSpace(event.State))
	if state != "" {
		return domain.MapGoalStatus(domain.GoalStatus(state))
	}
	switch event.EventType {
	case "agent.accepted", "mission.accepted", "mission.persisted":
		return domain.JobDispatched, true
	case "mission.started", "mission.step.started", "mission.step.succeeded",
		"mission.step.retrying", "mission.step.skipped":
		return domain.JobRunning, true
	case "mission.completed":
		return domain.JobSucceeded, true
	case "mission.failed":
		return domain.JobFailed, true
	case "mission.canceled":
		return domain.JobCanceled, true
	case "mission.expired":
		return domain.JobTimeout, true
	default:
		return "", false
	}
}

func eventPayload(event domain.IngestEvent) map[string]any {
	encoded, err := json.Marshal(event)
	if err != nil {
		return nil
	}
	var payload map[string]any
	if err := json.Unmarshal(encoded, &payload); err != nil {
		return nil
	}
	return payload
}

func (s *EventService) recordEvent(
	ctx context.Context,
	event domain.IngestEvent,
	job *domain.Job,
	action audit.Action,
	outcome, detail string,
) {
	auditEvent := audit.Event{
		Time:        s.now().UTC(),
		Actor:       audit.ActorFrom(ctx, defaultEventActor),
		Action:      action,
		JobID:       event.JobID,
		MissionID:   event.MissionID,
		TenantID:    event.TenantID,
		EventID:     event.EventID,
		Correlation: cloneCorrelation(event.Correlation),
		Outcome:     outcome,
		Detail:      detail,
	}
	if auditEvent.JobID == "" && event.Correlation != nil {
		auditEvent.JobID = event.Correlation["job_id"]
	}
	if job != nil {
		if auditEvent.JobID == "" {
			auditEvent.JobID = job.ID
		}
		auditEvent.RobotID = job.TargetRobot
		if auditEvent.MissionID == "" {
			auditEvent.MissionID = job.MissionID
		}
		if auditEvent.TenantID == "" {
			auditEvent.TenantID = job.TenantID
		}
	}
	_ = s.audit.Write(ctx, auditEvent)
}

func cloneCorrelation(in map[string]string) map[string]string {
	if in == nil {
		return nil
	}
	out := make(map[string]string, len(in))
	for k, v := range in {
		out[k] = v
	}
	return out
}
