// Copyright (C) 2026 NereidAI
// SPDX-License-Identifier: Apache-2.0

// Package store defines persistence ports for fleet state. The in-memory
// implementation supports offline development and tests; a PostgreSQL
// implementation is provided in this package with the same semantics.
package store

import (
	"context"
	"errors"
	"sort"
	"sync"

	"github.com/nereidai/nereidfleet/internal/domain"
)

var ErrJobNotFound = errors.New("job not found")

type JobStore interface {
	Save(ctx context.Context, job *domain.Job) error
	Get(ctx context.Context, id string) (*domain.Job, error)
	GetByIdempotencyKey(ctx context.Context, tenantID, key string) (*domain.Job, error)
	CreateIdempotent(ctx context.Context, job *domain.Job) (*domain.Job, bool, error)
	List(ctx context.Context) ([]*domain.Job, error)
}

type MemoryJobStore struct {
	mu   sync.RWMutex
	jobs map[string]*domain.Job
}

func NewMemoryJobStore() *MemoryJobStore {
	return &MemoryJobStore{jobs: make(map[string]*domain.Job)}
}

func (s *MemoryJobStore) Save(_ context.Context, job *domain.Job) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.jobs[job.ID] = cloneJob(job)
	return nil
}

func (s *MemoryJobStore) Get(_ context.Context, id string) (*domain.Job, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	job, ok := s.jobs[id]
	if !ok {
		return nil, ErrJobNotFound
	}
	return cloneJob(job), nil
}

func (s *MemoryJobStore) GetByIdempotencyKey(_ context.Context, tenantID, key string) (*domain.Job, error) {
	if key == "" {
		return nil, ErrJobNotFound
	}
	s.mu.RLock()
	defer s.mu.RUnlock()
	for _, job := range s.jobs {
		if job.TenantID == tenantID && job.IdempotencyKey == key {
			return cloneJob(job), nil
		}
	}
	return nil, ErrJobNotFound
}

func (s *MemoryJobStore) CreateIdempotent(_ context.Context, job *domain.Job) (*domain.Job, bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if job.IdempotencyKey != "" {
		for _, existing := range s.jobs {
			if existing.TenantID == job.TenantID && existing.IdempotencyKey == job.IdempotencyKey {
				return cloneJob(existing), false, nil
			}
		}
	}
	s.jobs[job.ID] = cloneJob(job)
	return cloneJob(job), true, nil
}

func (s *MemoryJobStore) List(_ context.Context) ([]*domain.Job, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	out := make([]*domain.Job, 0, len(s.jobs))
	for _, job := range s.jobs {
		out = append(out, cloneJob(job))
	}
	sort.SliceStable(out, func(i, j int) bool {
		if !out[i].CreatedAt.Equal(out[j].CreatedAt) {
			return out[i].CreatedAt.Before(out[j].CreatedAt)
		}
		return out[i].ID < out[j].ID
	})
	return out, nil
}

func cloneJob(job *domain.Job) *domain.Job {
	if job == nil {
		return nil
	}
	cp := *job
	if job.Params != nil {
		cp.Params = make(map[string]any, len(job.Params))
		for k, v := range job.Params {
			cp.Params[k] = v
		}
	}
	if job.Correlation != nil {
		cp.Correlation = make(map[string]string, len(job.Correlation))
		for k, v := range job.Correlation {
			cp.Correlation[k] = v
		}
	}
	if job.CancelRequestedAt != nil {
		t := *job.CancelRequestedAt
		cp.CancelRequestedAt = &t
	}
	if job.DeadlineAt != nil {
		t := *job.DeadlineAt
		cp.DeadlineAt = &t
	}
	if job.AssignedAt != nil {
		t := *job.AssignedAt
		cp.AssignedAt = &t
	}
	return &cp
}
