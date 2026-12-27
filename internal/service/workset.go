// Copyright (C) 2026 NereidAI
// SPDX-License-Identifier: Apache-2.0

package service

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"time"

	"github.com/nereidai/nereidfleet/internal/domain"
	"github.com/nereidai/nereidfleet/internal/store"
)

var ErrInvalidWorkSet = errors.New("invalid work set")

type WorkSetService struct {
	workSets     store.WorkSetStore
	workRequests store.WorkRequestStore
	assignments  store.AssignmentStore
	jobs         store.JobStore
	devices      store.DeviceStore
	jobService   *JobService
	now          func() time.Time
}

func NewWorkSetService(
	workSets store.WorkSetStore,
	workRequests store.WorkRequestStore,
	assignments store.AssignmentStore,
	jobs store.JobStore,
	devices store.DeviceStore,
	jobService *JobService,
) *WorkSetService {
	return &WorkSetService{
		workSets:     workSets,
		workRequests: workRequests,
		assignments:  assignments,
		jobs:         jobs,
		devices:      devices,
		jobService:   jobService,
		now:          time.Now,
	}
}

type CreateWorkSetInput struct {
	TenantID       string
	WorkRequestID  string
	Name           string
	Objective      map[string]any
	Correlation    map[string]string
	IdempotencyKey string
	Items          []CreateWorkSetItem
}

type CreateWorkSetItem struct {
	Sequence    int
	JobType     string
	Params      map[string]any
	MissionID   string
	MissionHash string
	PlanID      string
	MaxAttempts int
	DeadlineAt  *time.Time
	Allocation  domain.AllocationRequest
}

type WorkSetResult struct {
	WorkSet     *domain.WorkSet
	Assignments []*domain.Assignment
	Jobs        []*domain.Job
}

type workSetFingerprint struct {
	TenantID      string            `json:"tenant_id"`
	WorkRequestID string            `json:"work_request_id"`
	Name          string            `json:"name"`
	Objective     map[string]any    `json:"objective"`
	Correlation   map[string]string `json:"correlation"`
}

func workSetHash(in CreateWorkSetInput, tenantID string) (string, error) {
	encoded, err := json.Marshal(workSetFingerprint{
		TenantID:      tenantID,
		WorkRequestID: in.WorkRequestID,
		Name:          in.Name,
		Objective:     in.Objective,
		Correlation:   in.Correlation,
	})
	if err != nil {
		return "", err
	}
	sum := sha256.Sum256(encoded)
	return hex.EncodeToString(sum[:]), nil
}

func existingWorkSetHash(ws *domain.WorkSet) (string, error) {
	encoded, err := json.Marshal(workSetFingerprint{
		TenantID:      ws.TenantID,
		WorkRequestID: ws.WorkRequestID,
		Name:          ws.Name,
		Objective:     ws.Objective,
		Correlation:   ws.Correlation,
	})
	if err != nil {
		return "", err
	}
	sum := sha256.Sum256(encoded)
	return hex.EncodeToString(sum[:]), nil
}

func (s *WorkSetService) Create(ctx context.Context, in CreateWorkSetInput) (*WorkSetResult, bool, error) {
	tenantID := normalizeTenant(in.TenantID)
	if in.Name == "" {
		return nil, false, fmt.Errorf("%w: name is required", ErrInvalidWorkSet)
	}
	if len(in.Items) == 0 {
		return nil, false, fmt.Errorf("%w: at least one item is required", ErrInvalidWorkSet)
	}
	for _, item := range in.Items {
		if item.JobType == "" {
			return nil, false, fmt.Errorf("%w: item job_type is required", ErrInvalidWorkSet)
		}
	}
	if in.Objective == nil {
		in.Objective = map[string]any{}
	}
	if in.Correlation == nil {
		in.Correlation = map[string]string{}
	}
	hash, err := workSetHash(in, tenantID)
	if err != nil {
		return nil, false, fmt.Errorf("%w: %v", ErrInvalidWorkSet, err)
	}
	if in.IdempotencyKey != "" {
		existing, lookupErr := s.workSets.GetByIdempotencyKey(ctx, tenantID, in.IdempotencyKey)
		if lookupErr == nil {
			existingHash, hashErr := existingWorkSetHash(existing)
			if hashErr != nil {
				return nil, false, hashErr
			}
			if existingHash != hash {
				return nil, false, fmt.Errorf("%w: %s", ErrIdempotencyConflict, in.IdempotencyKey)
			}
			result, resultErr := s.resultFor(ctx, existing)
			return result, false, resultErr
		}
		if !errors.Is(lookupErr, store.ErrWorkSetNotFound) {
			return nil, false, lookupErr
		}
	}
	if in.WorkRequestID != "" {
		if _, err := s.workRequests.Get(ctx, in.WorkRequestID); err != nil {
			return nil, false, err
		}
	}

	now := s.now().UTC()
	ws := &domain.WorkSet{
		ID:               newID(),
		TenantID:         tenantID,
		WorkRequestID:    in.WorkRequestID,
		Name:             in.Name,
		Objective:        cloneAnyMap(in.Objective),
		Correlation:      cloneStringMap(in.Correlation),
		AggregateState:   "allocating",
		ReplanningEpoch:  0,
		AllocatorVersion: domain.AllocatorVersion,
		IdempotencyKey:   in.IdempotencyKey,
		CreatedAt:        now,
		UpdatedAt:        now,
	}
	stored, created, err := s.workSets.CreateIdempotent(ctx, ws)
	if err != nil {
		return nil, false, err
	}
	if !created {
		existingHash, hashErr := existingWorkSetHash(stored)
		if hashErr != nil {
			return nil, false, hashErr
		}
		if existingHash != hash {
			return nil, false, fmt.Errorf("%w: %s", ErrIdempotencyConflict, in.IdempotencyKey)
		}
		result, resultErr := s.resultFor(ctx, stored)
		return result, false, resultErr
	}
	ws = stored

	items := make([]domain.WorkSetItem, 0, len(in.Items))
	itemByJobID := make(map[string]CreateWorkSetItem, len(in.Items))
	for _, item := range in.Items {
		jobID := newID()
		allocation := item.Allocation
		allocation.TenantID = tenantID
		allocation.WorkSetID = ws.ID
		allocation.WorkRequestID = ws.WorkRequestID
		allocation.JobID = jobID
		items = append(items, domain.WorkSetItem{
			Sequence:   item.Sequence,
			JobID:      jobID,
			Allocation: allocation,
		})
		itemByJobID[jobID] = item
	}

	devices, err := loadDevicesWithSnapshots(ctx, s.devices)
	if err != nil {
		return nil, false, err
	}
	activeJobs, err := s.jobs.List(ctx)
	if err != nil {
		return nil, false, err
	}
	plan, planErr := domain.PlanWorkSetAllocations(domain.WorkSetAllocationRequest{
		WorkSet:    *ws,
		Items:      items,
		Devices:    devices,
		ActiveJobs: activeJobs,
		Now:        now,
	})

	assignmentsOut := make([]*domain.Assignment, 0, len(plan.Plans))
	jobsOut := make([]*domain.Job, 0, len(plan.Plans))
	var firstErr error
	for _, itemPlan := range plan.Plans {
		if itemPlan == nil {
			continue
		}
		assignment := &itemPlan.Assignment
		if assignment.ID == "" {
			assignment.ID = newID()
		}
		if assignment.TenantID == "" {
			assignment.TenantID = tenantID
		}
		if assignment.WorkSetID == "" {
			assignment.WorkSetID = ws.ID
		}
		if assignment.WorkRequestID == "" {
			assignment.WorkRequestID = ws.WorkRequestID
		}
		if assignment.CreatedAt.IsZero() {
			assignment.CreatedAt = now
		}
		plannedJobID := assignment.JobID
		assignment.JobID = ""
		if err := s.assignments.Save(ctx, assignment); err != nil {
			return nil, false, err
		}
		assignmentsOut = append(assignmentsOut, assignment)
		if assignment.SelectedDeviceID == "" {
			continue
		}
		item, ok := itemByJobID[plannedJobID]
		if !ok {
			if firstErr == nil {
				firstErr = fmt.Errorf("%w: planned job %s has no item", ErrInvalidWorkSet, plannedJobID)
			}
			continue
		}
		missionID := item.MissionID
		if missionID == "" {
			missionID = "mission-" + plannedJobID
		}
		job, _, jobErr := s.jobService.CreateIdempotent(ctx, CreateJobInput{
			ID:             plannedJobID,
			TenantID:       tenantID,
			IdempotencyKey: ws.ID + ":" + strconv.Itoa(item.Sequence),
			Type:           item.JobType,
			RobotID:        assignment.SelectedDeviceID,
			Params:         item.Params,
			SessionID:      ws.Correlation["session_id"],
			RunID:          ws.Correlation["run_id"],
			WorkRequestID:  ws.WorkRequestID,
			WorkSetID:      ws.ID,
			MissionID:      missionID,
			MissionHash:    item.MissionHash,
			PlanID:         item.PlanID,
			MaxAttempts:    item.MaxAttempts,
			DeadlineAt:     item.DeadlineAt,
		})
		if jobErr != nil && firstErr == nil {
			firstErr = jobErr
		}
		if job != nil {
			if latest, getErr := s.jobs.Get(ctx, job.ID); getErr == nil {
				job = latest
			}
			jobsOut = append(jobsOut, job)
			if assignment.JobID != job.ID {
				assignment.JobID = job.ID
				if err := s.assignments.Save(ctx, assignment); err != nil && firstErr == nil {
					firstErr = err
				}
			}
		}
	}
	if planErr != nil {
		if firstErr == nil {
			firstErr = planErr
		}
		ws.AggregateState = "allocation_failed"
		ws.UpdatedAt = s.now().UTC()
		if err := s.workSets.Save(ctx, ws); err != nil && firstErr == nil {
			firstErr = err
		}
	} else {
		refreshed, refreshErr := s.RefreshAggregate(ctx, ws.ID)
		if refreshErr != nil && firstErr == nil {
			firstErr = refreshErr
		}
		if refreshed != nil {
			ws = refreshed
		}
	}
	return &WorkSetResult{WorkSet: ws, Assignments: assignmentsOut, Jobs: jobsOut}, true, firstErr
}

func (s *WorkSetService) GetResult(ctx context.Context, id string) (*WorkSetResult, error) {
	ws, err := s.workSets.Get(ctx, id)
	if err != nil {
		return nil, err
	}
	return s.resultFor(ctx, ws)
}

func (s *WorkSetService) ListResults(ctx context.Context) ([]*WorkSetResult, error) {
	list, err := s.workSets.List(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]*WorkSetResult, 0, len(list))
	for _, ws := range list {
		result, resultErr := s.resultFor(ctx, ws)
		if resultErr != nil {
			return nil, resultErr
		}
		out = append(out, result)
	}
	return out, nil
}

func (s *WorkSetService) resultFor(ctx context.Context, ws *domain.WorkSet) (*WorkSetResult, error) {
	assignments, err := s.assignments.ListByWorkSet(ctx, ws.ID)
	if err != nil {
		return nil, err
	}
	if assignments == nil {
		assignments = []*domain.Assignment{}
	}
	allJobs, err := s.jobs.List(ctx)
	if err != nil {
		return nil, err
	}
	jobs := make([]*domain.Job, 0)
	for _, job := range allJobs {
		if job.WorkSetID == ws.ID {
			jobs = append(jobs, job)
		}
	}
	return &WorkSetResult{WorkSet: ws, Assignments: assignments, Jobs: jobs}, nil
}

func (s *WorkSetService) RefreshAggregate(ctx context.Context, workSetID string) (*domain.WorkSet, error) {
	ws, err := s.workSets.Get(ctx, workSetID)
	if err != nil {
		return nil, err
	}
	allJobs, err := s.jobs.List(ctx)
	if err != nil {
		return nil, err
	}
	jobs := make([]*domain.Job, 0)
	for _, job := range allJobs {
		if job.WorkSetID == workSetID {
			jobs = append(jobs, job)
		}
	}
	state := aggregateState(jobs)
	if ws.AggregateState != state {
		ws.AggregateState = state
		ws.UpdatedAt = s.now().UTC()
		if err := s.workSets.Save(ctx, ws); err != nil {
			return nil, err
		}
	}
	return ws, nil
}

func aggregateState(jobs []*domain.Job) string {
	if len(jobs) == 0 {
		return "pending"
	}
	succeeded := 0
	failed := 0
	canceled := 0
	active := 0
	for _, job := range jobs {
		switch job.State {
		case domain.JobSucceeded:
			succeeded++
		case domain.JobFailed, domain.JobTimeout:
			failed++
		case domain.JobCanceled:
			canceled++
		default:
			active++
		}
	}
	if active > 0 {
		return "active"
	}
	switch {
	case succeeded == len(jobs):
		return "succeeded"
	case canceled == len(jobs):
		return "canceled"
	case succeeded > 0:
		return "partial"
	default:
		return "failed"
	}
}

func (s *WorkSetService) GetAssignment(ctx context.Context, id string) (*domain.Assignment, error) {
	return s.assignments.Get(ctx, id)
}
