// Copyright (C) 2026 NereidAI
// SPDX-License-Identifier: Apache-2.0

package store

import (
	"context"
	"errors"
	"sort"
	"sync"

	"github.com/nereidai/nereidfleet/internal/domain"
)

var (
	ErrWorkRequestNotFound = errors.New("work request not found")
	ErrWorkSetNotFound     = errors.New("work set not found")
	ErrAssignmentNotFound  = errors.New("assignment not found")
	ErrEventNotFound       = errors.New("job event not found")
)

type WorkRequestStore interface {
	Save(ctx context.Context, request *domain.WorkRequest) error
	Get(ctx context.Context, id string) (*domain.WorkRequest, error)
	GetByIdempotencyKey(ctx context.Context, tenantID, key string) (*domain.WorkRequest, error)
	CreateIdempotent(ctx context.Context, request *domain.WorkRequest) (*domain.WorkRequest, bool, error)
	List(ctx context.Context) ([]*domain.WorkRequest, error)
}

type MemoryWorkRequestStore struct {
	mu       sync.RWMutex
	requests map[string]*domain.WorkRequest
}

func NewMemoryWorkRequestStore() *MemoryWorkRequestStore {
	return &MemoryWorkRequestStore{requests: make(map[string]*domain.WorkRequest)}
}

func (s *MemoryWorkRequestStore) Save(_ context.Context, request *domain.WorkRequest) error {
	if request == nil || request.ID == "" {
		return ErrInvalidInput
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.requests[request.ID] = cloneWorkRequest(request)
	return nil
}

func (s *MemoryWorkRequestStore) Get(_ context.Context, id string) (*domain.WorkRequest, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	request, ok := s.requests[id]
	if !ok {
		return nil, ErrWorkRequestNotFound
	}
	return cloneWorkRequest(request), nil
}

func (s *MemoryWorkRequestStore) GetByIdempotencyKey(_ context.Context, tenantID, key string) (*domain.WorkRequest, error) {
	if key == "" {
		return nil, ErrWorkRequestNotFound
	}
	s.mu.RLock()
	defer s.mu.RUnlock()
	for _, request := range s.requests {
		if request.TenantID == tenantID && request.IdempotencyKey == key {
			return cloneWorkRequest(request), nil
		}
	}
	return nil, ErrWorkRequestNotFound
}

func (s *MemoryWorkRequestStore) CreateIdempotent(_ context.Context, request *domain.WorkRequest) (*domain.WorkRequest, bool, error) {
	if request == nil || request.ID == "" {
		return nil, false, ErrInvalidInput
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if request.IdempotencyKey != "" {
		for _, existing := range s.requests {
			if existing.TenantID == request.TenantID && existing.IdempotencyKey == request.IdempotencyKey {
				return cloneWorkRequest(existing), false, nil
			}
		}
	}
	s.requests[request.ID] = cloneWorkRequest(request)
	return cloneWorkRequest(request), true, nil
}

func (s *MemoryWorkRequestStore) List(_ context.Context) ([]*domain.WorkRequest, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	out := make([]*domain.WorkRequest, 0, len(s.requests))
	for _, request := range s.requests {
		out = append(out, cloneWorkRequest(request))
	}
	sort.SliceStable(out, func(i, j int) bool {
		if !out[i].CreatedAt.Equal(out[j].CreatedAt) {
			return out[i].CreatedAt.Before(out[j].CreatedAt)
		}
		return out[i].ID < out[j].ID
	})
	return out, nil
}

type WorkSetStore interface {
	Save(ctx context.Context, workSet *domain.WorkSet) error
	Get(ctx context.Context, id string) (*domain.WorkSet, error)
	GetByIdempotencyKey(ctx context.Context, tenantID, key string) (*domain.WorkSet, error)
	CreateIdempotent(ctx context.Context, workSet *domain.WorkSet) (*domain.WorkSet, bool, error)
	List(ctx context.Context) ([]*domain.WorkSet, error)
}

type MemoryWorkSetStore struct {
	mu       sync.RWMutex
	workSets map[string]*domain.WorkSet
}

func NewMemoryWorkSetStore() *MemoryWorkSetStore {
	return &MemoryWorkSetStore{workSets: make(map[string]*domain.WorkSet)}
}

func (s *MemoryWorkSetStore) Save(_ context.Context, workSet *domain.WorkSet) error {
	if workSet == nil || workSet.ID == "" {
		return ErrInvalidInput
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.workSets[workSet.ID] = cloneWorkSet(workSet)
	return nil
}

func (s *MemoryWorkSetStore) Get(_ context.Context, id string) (*domain.WorkSet, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	workSet, ok := s.workSets[id]
	if !ok {
		return nil, ErrWorkSetNotFound
	}
	return cloneWorkSet(workSet), nil
}

func (s *MemoryWorkSetStore) GetByIdempotencyKey(_ context.Context, tenantID, key string) (*domain.WorkSet, error) {
	if key == "" {
		return nil, ErrWorkSetNotFound
	}
	s.mu.RLock()
	defer s.mu.RUnlock()
	for _, workSet := range s.workSets {
		if workSet.TenantID == tenantID && workSet.IdempotencyKey == key {
			return cloneWorkSet(workSet), nil
		}
	}
	return nil, ErrWorkSetNotFound
}

func (s *MemoryWorkSetStore) CreateIdempotent(_ context.Context, workSet *domain.WorkSet) (*domain.WorkSet, bool, error) {
	if workSet == nil || workSet.ID == "" {
		return nil, false, ErrInvalidInput
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if workSet.IdempotencyKey != "" {
		for _, existing := range s.workSets {
			if existing.TenantID == workSet.TenantID && existing.IdempotencyKey == workSet.IdempotencyKey {
				return cloneWorkSet(existing), false, nil
			}
		}
	}
	s.workSets[workSet.ID] = cloneWorkSet(workSet)
	return cloneWorkSet(workSet), true, nil
}

func (s *MemoryWorkSetStore) List(_ context.Context) ([]*domain.WorkSet, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	out := make([]*domain.WorkSet, 0, len(s.workSets))
	for _, workSet := range s.workSets {
		out = append(out, cloneWorkSet(workSet))
	}
	sort.SliceStable(out, func(i, j int) bool {
		if !out[i].CreatedAt.Equal(out[j].CreatedAt) {
			return out[i].CreatedAt.Before(out[j].CreatedAt)
		}
		return out[i].ID < out[j].ID
	})
	return out, nil
}

type AssignmentStore interface {
	Save(ctx context.Context, assignment *domain.Assignment) error
	Get(ctx context.Context, id string) (*domain.Assignment, error)
	List(ctx context.Context) ([]*domain.Assignment, error)
	ListByWorkSet(ctx context.Context, workSetID string) ([]*domain.Assignment, error)
}

type MemoryAssignmentStore struct {
	mu          sync.RWMutex
	assignments map[string]*domain.Assignment
}

func NewMemoryAssignmentStore() *MemoryAssignmentStore {
	return &MemoryAssignmentStore{assignments: make(map[string]*domain.Assignment)}
}

func (s *MemoryAssignmentStore) Save(_ context.Context, assignment *domain.Assignment) error {
	if assignment == nil || assignment.ID == "" {
		return ErrInvalidInput
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.assignments[assignment.ID] = cloneAssignment(assignment)
	return nil
}

func (s *MemoryAssignmentStore) Get(_ context.Context, id string) (*domain.Assignment, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	assignment, ok := s.assignments[id]
	if !ok {
		return nil, ErrAssignmentNotFound
	}
	return cloneAssignment(assignment), nil
}

func (s *MemoryAssignmentStore) List(_ context.Context) ([]*domain.Assignment, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	out := make([]*domain.Assignment, 0, len(s.assignments))
	for _, assignment := range s.assignments {
		out = append(out, cloneAssignment(assignment))
	}
	sortAssignments(out)
	return out, nil
}

func (s *MemoryAssignmentStore) ListByWorkSet(_ context.Context, workSetID string) ([]*domain.Assignment, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	out := make([]*domain.Assignment, 0)
	for _, assignment := range s.assignments {
		if assignment.WorkSetID == workSetID {
			out = append(out, cloneAssignment(assignment))
		}
	}
	sortAssignments(out)
	return out, nil
}

func sortAssignments(out []*domain.Assignment) {
	sort.SliceStable(out, func(i, j int) bool {
		if !out[i].CreatedAt.Equal(out[j].CreatedAt) {
			return out[i].CreatedAt.Before(out[j].CreatedAt)
		}
		return out[i].ID < out[j].ID
	})
}

type EventStore interface {
	SaveEvent(ctx context.Context, event *domain.JobEvent) (bool, error)
	GetEvent(ctx context.Context, eventID string) (*domain.JobEvent, error)
	ListEvents(ctx context.Context, jobID string) ([]*domain.JobEvent, error)
}

type MemoryEventStore struct {
	mu     sync.RWMutex
	events map[string]*domain.JobEvent
}

func NewMemoryEventStore() *MemoryEventStore {
	return &MemoryEventStore{events: make(map[string]*domain.JobEvent)}
}

func (s *MemoryEventStore) SaveEvent(_ context.Context, event *domain.JobEvent) (bool, error) {
	if event == nil || event.EventID == "" || event.JobID == "" {
		return false, ErrInvalidInput
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, exists := s.events[event.EventID]; exists {
		return false, nil
	}
	s.events[event.EventID] = cloneJobEvent(event)
	return true, nil
}

func (s *MemoryEventStore) GetEvent(_ context.Context, eventID string) (*domain.JobEvent, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	event, ok := s.events[eventID]
	if !ok {
		return nil, ErrEventNotFound
	}
	return cloneJobEvent(event), nil
}

func (s *MemoryEventStore) ListEvents(_ context.Context, jobID string) ([]*domain.JobEvent, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	out := make([]*domain.JobEvent, 0)
	for _, event := range s.events {
		if jobID == "" || event.JobID == jobID {
			out = append(out, cloneJobEvent(event))
		}
	}
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].Seq != out[j].Seq {
			return out[i].Seq < out[j].Seq
		}
		if !out[i].ReceivedAt.Equal(out[j].ReceivedAt) {
			return out[i].ReceivedAt.Before(out[j].ReceivedAt)
		}
		return out[i].EventID < out[j].EventID
	})
	return out, nil
}

func cloneWorkRequest(request *domain.WorkRequest) *domain.WorkRequest {
	if request == nil {
		return nil
	}
	cp := *request
	cp.Correlation = cloneStringMap(request.Correlation)
	cp.Desired = cloneAnyMap(request.Desired)
	cp.Constraints = cloneAllocationRequest(request.Constraints)
	return &cp
}

func cloneWorkSet(workSet *domain.WorkSet) *domain.WorkSet {
	if workSet == nil {
		return nil
	}
	cp := *workSet
	cp.Objective = cloneAnyMap(workSet.Objective)
	cp.Correlation = cloneStringMap(workSet.Correlation)
	return &cp
}

func cloneAssignment(assignment *domain.Assignment) *domain.Assignment {
	if assignment == nil {
		return nil
	}
	cp := *assignment
	cp.Constraints = cloneAllocationRequest(assignment.Constraints)
	if assignment.Candidates != nil {
		cp.Candidates = make([]domain.Candidate, len(assignment.Candidates))
		for i, candidate := range assignment.Candidates {
			cp.Candidates[i] = candidate
			cp.Candidates[i].RejectReasons = append([]string(nil), candidate.RejectReasons...)
			cp.Candidates[i].Metrics.MissingCapabilities = append(
				[]string(nil), candidate.Metrics.MissingCapabilities...,
			)
			if candidate.Metrics.DistanceM != nil {
				distance := *candidate.Metrics.DistanceM
				cp.Candidates[i].Metrics.DistanceM = &distance
			}
		}
	}
	return &cp
}

func cloneJobEvent(event *domain.JobEvent) *domain.JobEvent {
	if event == nil {
		return nil
	}
	cp := *event
	cp.Payload = cloneAnyMap(event.Payload)
	return &cp
}

func cloneStringMap(in map[string]string) map[string]string {
	if in == nil {
		return nil
	}
	out := make(map[string]string, len(in))
	for k, v := range in {
		out[k] = v
	}
	return out
}

func cloneAnyMap(in map[string]any) map[string]any {
	if in == nil {
		return nil
	}
	out := make(map[string]any, len(in))
	for k, v := range in {
		out[k] = v
	}
	return out
}

func cloneAllocationRequest(in domain.AllocationRequest) domain.AllocationRequest {
	out := in
	out.RequiredCapabilities = append([]string(nil), in.RequiredCapabilities...)
	out.RequiredProfiles = append([]domain.CapabilityProfile(nil), in.RequiredProfiles...)
	if in.TargetLocation != nil {
		location := *in.TargetLocation
		out.TargetLocation = &location
	}
	if in.TargetPose != nil {
		pose := *in.TargetPose
		out.TargetPose = &pose
	}
	if in.WindowStart != nil {
		t := *in.WindowStart
		out.WindowStart = &t
	}
	if in.WindowEnd != nil {
		t := *in.WindowEnd
		out.WindowEnd = &t
	}
	return out
}
