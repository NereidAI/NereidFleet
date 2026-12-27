// Copyright (C) 2026 NereidAI
// SPDX-License-Identifier: Apache-2.0

package service

import (
	"context"
	"errors"
	"time"

	"github.com/nereidai/nereidfleet/internal/domain"
	"github.com/nereidai/nereidfleet/internal/store"
)

type AllocationService struct {
	devices     store.DeviceStore
	assignments store.AssignmentStore
	jobs        store.JobStore
	now         func() time.Time
}

func NewAllocationService(
	devices store.DeviceStore,
	assignments store.AssignmentStore,
	jobs store.JobStore,
) *AllocationService {
	return &AllocationService{
		devices:     devices,
		assignments: assignments,
		jobs:        jobs,
		now:         time.Now,
	}
}

func loadDevicesWithSnapshots(ctx context.Context, devices store.DeviceStore) ([]domain.DeviceWithSnapshot, error) {
	list, err := devices.List(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]domain.DeviceWithSnapshot, 0, len(list))
	for _, device := range list {
		snapshot, snapErr := devices.LatestSnapshot(ctx, device.ID)
		if errors.Is(snapErr, store.ErrSnapshotNotFound) {
			fallback := &domain.DeviceSnapshot{
				DeviceID:   device.ID,
				Online:     device.Online,
				BatteryPct: device.BatteryPct,
				State:      device.LastState,
			}
			if device.LastSnapshotAt != nil {
				fallback.ObservedAt = *device.LastSnapshotAt
				fallback.ReceivedAt = *device.LastSnapshotAt
			}
			snapshot = fallback
		} else if snapErr != nil {
			return nil, snapErr
		}
		out = append(out, domain.DeviceWithSnapshot{Device: *device, Snapshot: *snapshot})
	}
	return out, nil
}

func (s *AllocationService) Plan(ctx context.Context, request domain.AllocationRequest) (*domain.AssignmentPlan, error) {
	if request.TenantID == "" {
		request.TenantID = defaultTenant
	}
	if request.AssignmentID == "" {
		request.AssignmentID = newID()
	}
	devices, err := loadDevicesWithSnapshots(ctx, s.devices)
	if err != nil {
		return nil, err
	}
	activeJobs, err := s.jobs.List(ctx)
	if err != nil {
		return nil, err
	}
	plan, planErr := domain.PlanAllocation(request, devices, activeJobs, s.now().UTC())
	if plan == nil {
		return nil, planErr
	}
	if saveErr := s.assignments.Save(ctx, &plan.Assignment); saveErr != nil {
		return plan, saveErr
	}
	return plan, planErr
}

func (s *AllocationService) GetAssignment(ctx context.Context, id string) (*domain.Assignment, error) {
	return s.assignments.Get(ctx, id)
}
