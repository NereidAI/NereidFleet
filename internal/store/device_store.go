// Copyright (C) 2026 NereidAI
// SPDX-License-Identifier: Apache-2.0

package store

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"sync"

	"github.com/nereidai/nereidfleet/internal/domain"
)

var (
	ErrDeviceNotFound     = errors.New("device not found")
	ErrSnapshotNotFound   = errors.New("device snapshot not found")
	ErrDeviceLinkConflict = errors.New("device link id already exists")
	ErrInvalidInput       = errors.New("invalid store input")
)

type DeviceStore interface {
	Save(ctx context.Context, device *domain.Device) error
	Get(ctx context.Context, id string) (*domain.Device, error)
	List(ctx context.Context) ([]*domain.Device, error)
	SaveSnapshot(ctx context.Context, snapshot *domain.DeviceSnapshot) error
	LatestSnapshot(ctx context.Context, deviceID string) (*domain.DeviceSnapshot, error)
	ListSnapshots(ctx context.Context, deviceID string) ([]*domain.DeviceSnapshot, error)
}

type MemoryDeviceStore struct {
	mu        sync.RWMutex
	devices   map[string]*domain.Device
	snapshots map[string][]*domain.DeviceSnapshot
}

func NewMemoryDeviceStore() *MemoryDeviceStore {
	return &MemoryDeviceStore{
		devices:   make(map[string]*domain.Device),
		snapshots: make(map[string][]*domain.DeviceSnapshot),
	}
}

func (s *MemoryDeviceStore) Save(_ context.Context, device *domain.Device) error {
	if device == nil || device.ID == "" {
		return ErrInvalidInput
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	for id, existing := range s.devices {
		if id != device.ID && existing.LinkDeviceID == device.LinkDeviceID {
			return fmt.Errorf("%w: %s", ErrDeviceLinkConflict, device.LinkDeviceID)
		}
	}
	s.devices[device.ID] = cloneDevice(device)
	return nil
}

func (s *MemoryDeviceStore) Get(_ context.Context, id string) (*domain.Device, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	device, ok := s.devices[id]
	if !ok {
		return nil, ErrDeviceNotFound
	}
	return cloneDevice(device), nil
}

func (s *MemoryDeviceStore) List(_ context.Context) ([]*domain.Device, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	out := make([]*domain.Device, 0, len(s.devices))
	for _, device := range s.devices {
		out = append(out, cloneDevice(device))
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	return out, nil
}

func (s *MemoryDeviceStore) SaveSnapshot(_ context.Context, snapshot *domain.DeviceSnapshot) error {
	if snapshot == nil || snapshot.DeviceID == "" {
		return ErrInvalidInput
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, ok := s.devices[snapshot.DeviceID]; !ok {
		return fmt.Errorf("%w: %s", ErrDeviceNotFound, snapshot.DeviceID)
	}
	s.snapshots[snapshot.DeviceID] = append(s.snapshots[snapshot.DeviceID], cloneSnapshot(snapshot))
	return nil
}

func (s *MemoryDeviceStore) LatestSnapshot(_ context.Context, deviceID string) (*domain.DeviceSnapshot, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	list := s.snapshots[deviceID]
	if len(list) == 0 {
		return nil, ErrSnapshotNotFound
	}
	latest := cloneSnapshot(list[0])
	for _, snapshot := range list[1:] {
		if snapshot.ObservedAt.After(latest.ObservedAt) ||
			(snapshot.ObservedAt.Equal(latest.ObservedAt) &&
				!snapshot.ReceivedAt.Before(latest.ReceivedAt)) {
			latest = cloneSnapshot(snapshot)
		}
	}
	return latest, nil
}

func (s *MemoryDeviceStore) ListSnapshots(_ context.Context, deviceID string) ([]*domain.DeviceSnapshot, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	out := make([]*domain.DeviceSnapshot, 0, len(s.snapshots[deviceID]))
	for _, snapshot := range s.snapshots[deviceID] {
		out = append(out, cloneSnapshot(snapshot))
	}
	sort.SliceStable(out, func(i, j int) bool {
		if !out[i].ObservedAt.Equal(out[j].ObservedAt) {
			return out[i].ObservedAt.Before(out[j].ObservedAt)
		}
		return out[i].ReceivedAt.Before(out[j].ReceivedAt)
	})
	return out, nil
}

func cloneDevice(device *domain.Device) *domain.Device {
	if device == nil {
		return nil
	}
	cp := *device
	if device.Location != nil {
		location := *device.Location
		cp.Location = &location
	}
	if device.CapabilityProfiles != nil {
		cp.CapabilityProfiles = append([]domain.CapabilityProfile(nil), device.CapabilityProfiles...)
	}
	if device.Capabilities != nil {
		cp.Capabilities = make([]domain.DeviceCapability, len(device.Capabilities))
		for i, capability := range device.Capabilities {
			cp.Capabilities[i] = capability
			if capability.Details != nil {
				cp.Capabilities[i].Details = make(map[string]any, len(capability.Details))
				for k, v := range capability.Details {
					cp.Capabilities[i].Details[k] = v
				}
			}
		}
	}
	if device.HealthReady != nil {
		v := *device.HealthReady
		cp.HealthReady = &v
	}
	if device.AvailableFrom != nil {
		t := *device.AvailableFrom
		cp.AvailableFrom = &t
	}
	if device.AvailableUntil != nil {
		t := *device.AvailableUntil
		cp.AvailableUntil = &t
	}
	if device.LastSnapshotAt != nil {
		t := *device.LastSnapshotAt
		cp.LastSnapshotAt = &t
	}
	if device.Metadata != nil {
		cp.Metadata = make(map[string]string, len(device.Metadata))
		for k, v := range device.Metadata {
			cp.Metadata[k] = v
		}
	}
	return &cp
}

func cloneSnapshot(snapshot *domain.DeviceSnapshot) *domain.DeviceSnapshot {
	if snapshot == nil {
		return nil
	}
	cp := *snapshot
	if snapshot.Pose != nil {
		pose := *snapshot.Pose
		cp.Pose = &pose
	}
	if snapshot.Location != nil {
		location := *snapshot.Location
		cp.Location = &location
	}
	if snapshot.Telemetry != nil {
		cp.Telemetry = make(map[string]any, len(snapshot.Telemetry))
		for k, v := range snapshot.Telemetry {
			cp.Telemetry[k] = v
		}
	}
	return &cp
}
