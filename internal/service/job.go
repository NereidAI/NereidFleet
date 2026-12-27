// Copyright (C) 2026 NereidAI
// SPDX-License-Identifier: Apache-2.0

package service

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/nereidai/nereidfleet/internal/audit"
	"github.com/nereidai/nereidfleet/internal/domain"
	"github.com/nereidai/nereidfleet/internal/jobtype"
	"github.com/nereidai/nereidfleet/internal/port"
	"github.com/nereidai/nereidfleet/internal/store"
)

var (
	ErrInvalidJob          = errors.New("invalid job request")
	ErrJobNotFound         = errors.New("job not found")
	ErrIllegalState        = errors.New("illegal job state")
	ErrCapabilityDenied    = errors.New("robot lacks required capability")
	ErrIdempotencyConflict = errors.New("idempotency key payload conflict")
)

// Catalog method names match the EdgeX resources exposed by NereidRobot via
// the NereidLink command catalog.
const (
	catalogGoal       = "Goal"
	catalogGoalCancel = "GoalCancel"
)

const defaultActor = "service-account"

const defaultTenant = "default"

type JobService struct {
	robots      *RobotService
	command     port.CommandPort
	jobs        store.JobStore
	jobTypes    *jobtype.Registry
	audit       audit.Sink
	now         func() time.Time
	afterChange func(context.Context)
}

func (s *JobService) SetAfterChange(fn func(context.Context)) {
	s.afterChange = fn
}

func (s *JobService) notifyChange(ctx context.Context) {
	if s.afterChange != nil {
		s.afterChange(ctx)
	}
}

func NewJobService(
	robots *RobotService,
	command port.CommandPort,
	jobs store.JobStore,
	jobTypes *jobtype.Registry,
	sink audit.Sink,
) *JobService {
	if sink == nil {
		sink = audit.NoopSink{}
	}
	return &JobService{
		robots:   robots,
		command:  command,
		jobs:     jobs,
		jobTypes: jobTypes,
		audit:    sink,
		now:      time.Now,
	}
}

type CreateJobInput struct {
	ID             string         `json:"-"`
	TenantID       string         `json:"tenant_id,omitempty"`
	IdempotencyKey string         `json:"idempotency_key,omitempty"`
	Type           string         `json:"type"`
	RobotID        string         `json:"robot_id"`
	Params         map[string]any `json:"params"`
	SessionID      string         `json:"session_id,omitempty"`
	RunID          string         `json:"run_id,omitempty"`
	WorkRequestID  string         `json:"work_request_id,omitempty"`
	WorkSetID      string         `json:"work_set_id,omitempty"`
	MissionID      string         `json:"mission_id,omitempty"`
	MissionHash    string         `json:"mission_hash,omitempty"`
	PlanID         string         `json:"plan_id,omitempty"`
	MaxAttempts    int            `json:"max_attempts,omitempty"`
	DeadlineAt     *time.Time     `json:"deadline_at,omitempty"`
}

type createRequestFingerprint struct {
	TenantID      string         `json:"tenant_id"`
	Type          string         `json:"type"`
	RobotID       string         `json:"robot_id"`
	Params        map[string]any `json:"params"`
	SessionID     string         `json:"session_id"`
	RunID         string         `json:"run_id"`
	WorkRequestID string         `json:"work_request_id"`
	WorkSetID     string         `json:"work_set_id"`
	MissionID     string         `json:"mission_id"`
	MissionHash   string         `json:"mission_hash"`
	PlanID        string         `json:"plan_id"`
	MaxAttempts   int            `json:"max_attempts"`
	DeadlineAt    *time.Time     `json:"deadline_at,omitempty"`
}

func normalizeTenant(tenantID string) string {
	if tenantID == "" {
		return defaultTenant
	}
	return tenantID
}

func normalizeDeadline(deadline *time.Time) *time.Time {
	if deadline == nil {
		return nil
	}
	t := deadline.UTC()
	return &t
}

func normalizeMaxAttempts(value int) int {
	if value <= 0 {
		return 1
	}
	return value
}

func createRequestHash(in CreateJobInput, tenantID string) (string, error) {
	payload := createRequestFingerprint{
		TenantID:      tenantID,
		Type:          in.Type,
		RobotID:       in.RobotID,
		Params:        in.Params,
		SessionID:     in.SessionID,
		RunID:         in.RunID,
		WorkRequestID: in.WorkRequestID,
		WorkSetID:     in.WorkSetID,
		MissionID:     in.MissionID,
		MissionHash:   in.MissionHash,
		PlanID:        in.PlanID,
		MaxAttempts:   normalizeMaxAttempts(in.MaxAttempts),
		DeadlineAt:    normalizeDeadline(in.DeadlineAt),
	}
	encoded, err := json.Marshal(payload)
	if err != nil {
		return "", err
	}
	sum := sha256.Sum256(encoded)
	return hex.EncodeToString(sum[:]), nil
}

func jobRequestHash(job *domain.Job) (string, error) {
	correlation := job.Correlation
	correlationValue := func(key, fallback string) string {
		if correlation != nil && correlation[key] != "" {
			return correlation[key]
		}
		return fallback
	}
	payload := createRequestFingerprint{
		TenantID:      job.TenantID,
		Type:          job.Type,
		RobotID:       job.TargetRobot,
		Params:        job.Params,
		SessionID:     correlationValue("session_id", ""),
		RunID:         correlationValue("run_id", ""),
		WorkRequestID: job.WorkRequestID,
		WorkSetID:     job.WorkSetID,
		MissionID:     job.MissionID,
		MissionHash:   job.MissionHash,
		PlanID:        correlationValue("plan_id", ""),
		MaxAttempts:   normalizeMaxAttempts(job.MaxAttempts),
		DeadlineAt:    normalizeDeadline(job.DeadlineAt),
	}
	encoded, err := json.Marshal(payload)
	if err != nil {
		return "", err
	}
	sum := sha256.Sum256(encoded)
	return hex.EncodeToString(sum[:]), nil
}

func (s *JobService) Create(ctx context.Context, in CreateJobInput) (*domain.Job, error) {
	job, _, err := s.CreateIdempotent(ctx, in)
	return job, err
}

// CreateIdempotent creates and dispatches a job. When a non-empty
// IdempotencyKey is supplied, an identical replay returns the stored job with
// created=false and no second command dispatch; a different payload returns
// ErrIdempotencyConflict.
func (s *JobService) CreateIdempotent(ctx context.Context, in CreateJobInput) (*domain.Job, bool, error) {
	tenantID := normalizeTenant(in.TenantID)
	deadline := normalizeDeadline(in.DeadlineAt)
	requestHash, err := createRequestHash(in, tenantID)
	if err != nil {
		return nil, false, fmt.Errorf("%w: %v", ErrInvalidJob, err)
	}
	if in.IdempotencyKey != "" {
		existing, lookupErr := s.jobs.GetByIdempotencyKey(ctx, tenantID, in.IdempotencyKey)
		if lookupErr == nil {
			existingHash, hashErr := jobRequestHash(existing)
			if hashErr != nil {
				return nil, false, hashErr
			}
			if existingHash != requestHash {
				return nil, false, fmt.Errorf("%w: %s", ErrIdempotencyConflict, in.IdempotencyKey)
			}
			return existing, false, nil
		}
		if !errors.Is(lookupErr, store.ErrJobNotFound) {
			return nil, false, lookupErr
		}
	}

	if in.Type == "" || in.RobotID == "" {
		return nil, false, fmt.Errorf("%w: type and robot_id are required", ErrInvalidJob)
	}
	definition, ok := s.jobTypes.Get(in.Type)
	if !ok {
		return nil, false, fmt.Errorf("%w: %s", jobtype.ErrUnknownType, in.Type)
	}
	if err := s.jobTypes.Validate(in.Type, in.Params); err != nil {
		return nil, false, err
	}
	robot, err := s.robots.GetRobot(ctx, in.RobotID)
	if err != nil {
		return nil, false, err
	}
	if definition.RequireProfile != "" &&
		!robot.HasCapability(domain.CapabilityProfile(definition.RequireProfile)) {
		return nil, false, fmt.Errorf("%w: %s needs %s", ErrCapabilityDenied, robot.ID, definition.RequireProfile)
	}

	now := s.now().UTC()
	jobID := in.ID
	if jobID == "" {
		jobID = newID()
	}
	job := &domain.Job{
		ID:             jobID,
		TenantID:       tenantID,
		Type:           in.Type,
		TargetRobot:    robot.ID,
		State:          domain.JobPending,
		Params:         in.Params,
		WorkRequestID:  in.WorkRequestID,
		WorkSetID:      in.WorkSetID,
		MissionID:      in.MissionID,
		MissionHash:    in.MissionHash,
		Attempt:        1,
		MaxAttempts:    normalizeMaxAttempts(in.MaxAttempts),
		IdempotencyKey: in.IdempotencyKey,
		DeadlineAt:     deadline,
		Correlation: map[string]string{
			"session_id":      in.SessionID,
			"run_id":          in.RunID,
			"work_request_id": in.WorkRequestID,
			"work_set_id":     in.WorkSetID,
			"job_id":          "",
			"mission_id":      in.MissionID,
			"plan_id":         in.PlanID,
		},
		CreatedAt: now,
		UpdatedAt: now,
	}
	job.Correlation["job_id"] = job.ID

	if job.IdempotencyKey != "" {
		stored, created, createErr := s.jobs.CreateIdempotent(ctx, job)
		if createErr != nil {
			return nil, false, createErr
		}
		if !created {
			existingHash, hashErr := jobRequestHash(stored)
			if hashErr != nil {
				return nil, false, hashErr
			}
			if existingHash != requestHash {
				return nil, false, fmt.Errorf("%w: %s", ErrIdempotencyConflict, job.IdempotencyKey)
			}
			return stored, false, nil
		}
		job = stored
	} else if err := s.jobs.Save(ctx, job); err != nil {
		return nil, false, err
	}
	s.record(ctx, audit.Event{
		Action:  audit.ActionJobCreated,
		JobID:   job.ID,
		RobotID: robot.ID,
		Outcome: "recorded",
	})

	payload, err := json.Marshal(map[string]any{
		"job_id": job.ID,
		"type":   job.Type,
		"params": job.Params,
	})
	if err != nil {
		return nil, false, err
	}
	result, err := s.command.SendCommand(ctx, port.CommandRequest{
		DeviceID:    robot.LinkDeviceID,
		CatalogName: catalogGoal,
		Payload:     string(payload),
	})
	if err != nil {
		_ = job.Transition(domain.JobFailed)
		job.ResultCode = "dispatch_failed"
		job.ResultDetail = err.Error()
		job.UpdatedAt = s.now().UTC()
		_ = s.jobs.Save(ctx, job)
		s.record(ctx, audit.Event{
			Action:      audit.ActionJobDispatchFailed,
			JobID:       job.ID,
			RobotID:     robot.ID,
			CatalogName: catalogGoal,
			Outcome:     "failed",
			Detail:      err.Error(),
		})
		s.notifyChange(ctx)
		return job, true, err
	}

	job.LinkCommandID = result.CommandID
	if err := job.Transition(domain.JobDispatched); err != nil {
		return nil, false, err
	}
	assignedAt := s.now().UTC()
	job.AssignedAt = &assignedAt
	job.UpdatedAt = assignedAt
	if err := s.jobs.Save(ctx, job); err != nil {
		return nil, false, err
	}
	s.record(ctx, audit.Event{
		Action:      audit.ActionJobDispatched,
		JobID:       job.ID,
		RobotID:     robot.ID,
		CatalogName: catalogGoal,
		CommandID:   result.CommandID,
		Outcome:     "accepted",
	})
	s.notifyChange(ctx)
	return job, true, nil
}

func (s *JobService) Cancel(ctx context.Context, jobID string) (*domain.Job, error) {
	job, err := s.jobs.Get(ctx, jobID)
	if err != nil {
		return nil, err
	}
	if job.State == domain.JobPending {
		if err := job.Transition(domain.JobCanceled); err != nil {
			return nil, fmt.Errorf("%w: %v", ErrIllegalState, err)
		}
		job.UpdatedAt = s.now().UTC()
		if err := s.jobs.Save(ctx, job); err != nil {
			return nil, err
		}
		s.record(ctx, audit.Event{
			Action:  audit.ActionJobCanceled,
			JobID:   job.ID,
			RobotID: job.TargetRobot,
			Outcome: "canceled",
			Detail:  "canceled before dispatch",
		})
		s.notifyChange(ctx)
		return job, nil
	}

	switch job.State {
	case domain.JobDispatched, domain.JobRunning:
		probe := *job
		if err := probe.Transition(domain.JobCancelRequested); err != nil {
			return nil, fmt.Errorf("%w: %v", ErrIllegalState, err)
		}
	case domain.JobCancelRequested:
		// Re-sending GoalCancel is allowed while confirmation is pending.
	default:
		return nil, fmt.Errorf("%w: cannot cancel job in state %s", ErrIllegalState, job.State)
	}

	robot, err := s.robots.GetRobot(ctx, job.TargetRobot)
	if err != nil {
		return nil, err
	}
	payload, _ := json.Marshal(map[string]any{"job_id": job.ID})
	result, err := s.command.SendCommand(ctx, port.CommandRequest{
		DeviceID:    robot.LinkDeviceID,
		CatalogName: catalogGoalCancel,
		Payload:     string(payload),
	})
	if err != nil {
		return nil, err
	}
	if job.State != domain.JobCancelRequested {
		if err := job.Transition(domain.JobCancelRequested); err != nil {
			return nil, fmt.Errorf("%w: %v", ErrIllegalState, err)
		}
	}
	now := s.now().UTC()
	job.CancelRequestedAt = &now
	job.CancelCommandID = result.CommandID
	job.UpdatedAt = now
	if err := s.jobs.Save(ctx, job); err != nil {
		return nil, err
	}
	s.record(ctx, audit.Event{
		Action:      audit.ActionJobCancelRequested,
		JobID:       job.ID,
		RobotID:     robot.ID,
		CatalogName: catalogGoalCancel,
		CommandID:   result.CommandID,
		Outcome:     "cancel_requested",
	})
	s.notifyChange(ctx)
	return job, nil
}

func (s *JobService) record(ctx context.Context, event audit.Event) {
	event.Time = s.now().UTC()
	event.Actor = audit.ActorFrom(ctx, defaultActor)
	_ = s.audit.Write(ctx, event)
}

// Reconcile applies a reported NereidRobot GoalStatus to a stored job.
// Non-terminal and unknown statuses are ignored.
func (s *JobService) Reconcile(ctx context.Context, jobID string, status domain.GoalStatus) (*domain.Job, error) {
	job, err := s.jobs.Get(ctx, jobID)
	if err != nil {
		return nil, err
	}
	target, ok := domain.MapGoalStatus(status)
	if !ok {
		return job, nil
	}
	if job.State == target {
		return job, nil
	}
	if err := job.Transition(target); err != nil {
		return nil, fmt.Errorf("%w: %v", ErrIllegalState, err)
	}
	job.UpdatedAt = s.now().UTC()
	if err := s.jobs.Save(ctx, job); err != nil {
		return nil, err
	}
	s.notifyChange(ctx)
	return job, nil
}

// SweepTimeouts transitions jobs whose deadline has been reached in the
// non-terminal states into TIMEOUT using the deterministic supplied clock.
func (s *JobService) SweepTimeouts(ctx context.Context, now time.Time) ([]*domain.Job, error) {
	jobs, err := s.jobs.List(ctx)
	if err != nil {
		return nil, err
	}
	now = now.UTC()
	swept := make([]*domain.Job, 0)
	for _, job := range jobs {
		if job.DeadlineAt == nil || now.Before(*job.DeadlineAt) {
			continue
		}
		switch job.State {
		case domain.JobPending, domain.JobDispatched, domain.JobRunning, domain.JobCancelRequested:
		default:
			continue
		}
		if err := job.Transition(domain.JobTimeout); err != nil {
			return swept, fmt.Errorf("%w: %v", ErrIllegalState, err)
		}
		job.ResultCode = "deadline_exceeded"
		job.ResultDetail = "deadline exceeded"
		job.UpdatedAt = now
		if err := s.jobs.Save(ctx, job); err != nil {
			return swept, err
		}
		s.record(ctx, audit.Event{
			Action:  audit.ActionJobTimedOut,
			JobID:   job.ID,
			RobotID: job.TargetRobot,
			Outcome: "timed_out",
			Detail:  "deadline_exceeded",
		})
		s.notifyChange(ctx)
		swept = append(swept, job)
	}
	return swept, nil
}

func (s *JobService) Get(ctx context.Context, id string) (*domain.Job, error) {
	return s.jobs.Get(ctx, id)
}

func (s *JobService) List(ctx context.Context) ([]*domain.Job, error) {
	return s.jobs.List(ctx)
}

func (s *JobService) ListTypes() []jobtype.JobType {
	return s.jobTypes.List()
}

func newID() string {
	b := make([]byte, 8)
	if _, err := rand.Read(b); err != nil {
		panic(err)
	}
	return hex.EncodeToString(b)
}
