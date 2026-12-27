// Copyright (C) 2026 NereidAI
// SPDX-License-Identifier: Apache-2.0

package service

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/nereidai/nereidfleet/internal/domain"
	"github.com/nereidai/nereidfleet/internal/store"
)

var (
	ErrInvalidDevice  = errors.New("invalid device")
	ErrDeviceConflict = errors.New("device conflict")
)

type DeviceService struct {
	devices store.DeviceStore
	now     func() time.Time
}

func NewDeviceService(devices store.DeviceStore) *DeviceService {
	return &DeviceService{devices: devices, now: time.Now}
}

func (s *DeviceService) Create(ctx context.Context, device *domain.Device) (*domain.Device, error) {
	if device == nil || device.ID == "" || device.LinkDeviceID == "" {
		return nil, fmt.Errorf("%w: id and link_device_id are required", ErrInvalidDevice)
	}
	cp := *device
	if cp.TenantID == "" {
		cp.TenantID = defaultTenant
	}
	now := s.now().UTC()
	if cp.CreatedAt.IsZero() {
		cp.CreatedAt = now
	}
	if cp.UpdatedAt.IsZero() {
		cp.UpdatedAt = now
	}
	if cp.Capabilities == nil {
		cp.Capabilities = []domain.DeviceCapability{}
	}
	for i := range cp.Capabilities {
		if cp.Capabilities[i].UpdatedAt.IsZero() {
			cp.Capabilities[i].UpdatedAt = now
		}
	}
	if _, err := s.devices.Get(ctx, cp.ID); err == nil {
		return nil, fmt.Errorf("%w: device %s already exists", ErrDeviceConflict, cp.ID)
	} else if !errors.Is(err, store.ErrDeviceNotFound) {
		return nil, err
	}
	existing, err := s.devices.List(ctx)
	if err != nil {
		return nil, err
	}
	for _, item := range existing {
		if item.LinkDeviceID == cp.LinkDeviceID {
			return nil, fmt.Errorf("%w: link_device_id %s already exists", ErrDeviceConflict, cp.LinkDeviceID)
		}
	}
	if err := s.devices.Save(ctx, &cp); err != nil {
		return nil, err
	}
	return &cp, nil
}

func (s *DeviceService) Get(ctx context.Context, id string) (*domain.Device, error) {
	return s.devices.Get(ctx, id)
}

func (s *DeviceService) List(ctx context.Context) ([]*domain.Device, error) {
	return s.devices.List(ctx)
}

func (s *DeviceService) SaveSnapshot(ctx context.Context, snapshot *domain.DeviceSnapshot) error {
	if snapshot == nil || snapshot.DeviceID == "" {
		return fmt.Errorf("%w: device_id is required", ErrInvalidDevice)
	}
	if _, err := s.devices.Get(ctx, snapshot.DeviceID); err != nil {
		return err
	}
	cp := *snapshot
	if cp.ReceivedAt.IsZero() {
		cp.ReceivedAt = s.now().UTC()
	}
	return s.devices.SaveSnapshot(ctx, &cp)
}

func (s *DeviceService) ListSnapshots(ctx context.Context, deviceID string) ([]*domain.DeviceSnapshot, error) {
	if _, err := s.devices.Get(ctx, deviceID); err != nil {
		return nil, err
	}
	return s.devices.ListSnapshots(ctx, deviceID)
}
