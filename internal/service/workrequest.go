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
	"time"

	"github.com/nereidai/nereidfleet/internal/domain"
	"github.com/nereidai/nereidfleet/internal/store"
)

var ErrInvalidWorkRequest = errors.New("invalid work request")

type WorkRequestService struct {
	workRequests store.WorkRequestStore
	now          func() time.Time
}

func NewWorkRequestService(workRequests store.WorkRequestStore) *WorkRequestService {
	return &WorkRequestService{workRequests: workRequests, now: time.Now}
}

type CreateWorkRequestInput struct {
	TenantID       string
	ApplicationID  string
	IdempotencyKey string
	IntentSummary  string
	Status         string
	Correlation    map[string]string
	Desired        map[string]any
	Constraints    domain.AllocationRequest
}

type workRequestFingerprint struct {
	TenantID      string                   `json:"tenant_id"`
	ApplicationID string                   `json:"application_id"`
	IntentSummary string                   `json:"intent_summary"`
	Status        string                   `json:"status"`
	Correlation   map[string]string        `json:"correlation"`
	Desired       map[string]any           `json:"desired"`
	Constraints   domain.AllocationRequest `json:"constraints"`
}

func workRequestHash(in CreateWorkRequestInput, tenantID, status string) (string, error) {
	payload := workRequestFingerprint{
		TenantID:      tenantID,
		ApplicationID: in.ApplicationID,
		IntentSummary: in.IntentSummary,
		Status:        status,
		Correlation:   in.Correlation,
		Desired:       in.Desired,
		Constraints:   in.Constraints,
	}
	encoded, err := json.Marshal(payload)
	if err != nil {
		return "", err
	}
	sum := sha256.Sum256(encoded)
	return hex.EncodeToString(sum[:]), nil
}

func existingWorkRequestHash(request *domain.WorkRequest) (string, error) {
	payload := workRequestFingerprint{
		TenantID:      request.TenantID,
		ApplicationID: request.ApplicationID,
		IntentSummary: request.IntentSummary,
		Status:        request.Status,
		Correlation:   request.Correlation,
		Desired:       request.Desired,
		Constraints:   request.Constraints,
	}
	encoded, err := json.Marshal(payload)
	if err != nil {
		return "", err
	}
	sum := sha256.Sum256(encoded)
	return hex.EncodeToString(sum[:]), nil
}

func (s *WorkRequestService) Create(ctx context.Context, in CreateWorkRequestInput) (*domain.WorkRequest, bool, error) {
	tenantID := normalizeTenant(in.TenantID)
	status := in.Status
	if status == "" {
		status = "accepted"
	}
	if in.IntentSummary == "" {
		return nil, false, fmt.Errorf("%w: intent_summary is required", ErrInvalidWorkRequest)
	}
	if in.Constraints.TenantID == "" {
		in.Constraints.TenantID = tenantID
	}
	if in.Correlation == nil {
		in.Correlation = map[string]string{}
	}
	if in.Desired == nil {
		in.Desired = map[string]any{}
	}
	hash, err := workRequestHash(in, tenantID, status)
	if err != nil {
		return nil, false, fmt.Errorf("%w: %v", ErrInvalidWorkRequest, err)
	}
	if in.IdempotencyKey != "" {
		existing, lookupErr := s.workRequests.GetByIdempotencyKey(ctx, tenantID, in.IdempotencyKey)
		if lookupErr == nil {
			existingHash, hashErr := existingWorkRequestHash(existing)
			if hashErr != nil {
				return nil, false, hashErr
			}
			if existingHash != hash {
				return nil, false, fmt.Errorf("%w: %s", ErrIdempotencyConflict, in.IdempotencyKey)
			}
			return existing, false, nil
		}
		if !errors.Is(lookupErr, store.ErrWorkRequestNotFound) {
			return nil, false, lookupErr
		}
	}
	constraints := in.Constraints
	if constraints.TenantID == "" {
		constraints.TenantID = tenantID
	}
	now := s.now().UTC()
	request := &domain.WorkRequest{
		ID:             newID(),
		TenantID:       tenantID,
		ApplicationID:  in.ApplicationID,
		IdempotencyKey: in.IdempotencyKey,
		Correlation:    cloneStringMap(in.Correlation),
		IntentSummary:  in.IntentSummary,
		Desired:        cloneAnyMap(in.Desired),
		Constraints:    constraints,
		Status:         status,
		CreatedAt:      now,
		UpdatedAt:      now,
	}
	stored, created, err := s.workRequests.CreateIdempotent(ctx, request)
	if err != nil {
		return nil, false, err
	}
	if !created {
		existingHash, hashErr := existingWorkRequestHash(stored)
		if hashErr != nil {
			return nil, false, hashErr
		}
		if existingHash != hash {
			return nil, false, fmt.Errorf("%w: %s", ErrIdempotencyConflict, in.IdempotencyKey)
		}
		return stored, false, nil
	}
	return stored, true, nil
}

func (s *WorkRequestService) Get(ctx context.Context, id string) (*domain.WorkRequest, error) {
	return s.workRequests.Get(ctx, id)
}

func (s *WorkRequestService) List(ctx context.Context) ([]*domain.WorkRequest, error) {
	return s.workRequests.List(ctx)
}

func cloneStringMap(in map[string]string) map[string]string {
	if in == nil {
		return map[string]string{}
	}
	out := make(map[string]string, len(in))
	for k, v := range in {
		out[k] = v
	}
	return out
}

func cloneAnyMap(in map[string]any) map[string]any {
	if in == nil {
		return map[string]any{}
	}
	out := make(map[string]any, len(in))
	for k, v := range in {
		out[k] = v
	}
	return out
}
