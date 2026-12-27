// Copyright (C) 2026 NereidAI
// SPDX-License-Identifier: Apache-2.0

// Package fake provides an in-memory ConnectivityPort for offline
// development and tests. It mirrors the behavior the NereidLink adapter must
// exhibit without any network or SDK dependency.
package fake

import (
	"context"
	"sync"

	"github.com/nereidai/nereidfleet/internal/domain"
	"github.com/nereidai/nereidfleet/internal/port"
)

type Adapter struct {
	mu        sync.Mutex
	robots    []domain.Robot
	snapshots map[string]port.DeviceSnapshot
	commands  []port.CommandRequest
	results   map[string]port.CommandResult
	acked     []string
	frames    []port.TelemetryFrame
	failSend  bool
}

func New(robots []domain.Robot) *Adapter {
	snapshots := make(map[string]port.DeviceSnapshot, len(robots))
	for _, r := range robots {
		snapshots[r.LinkDeviceID] = port.DeviceSnapshot{
			LinkDeviceID: r.LinkDeviceID,
			Online:       true,
			BatteryPct:   100,
			State:        "idle",
		}
	}
	return &Adapter{
		robots:    append([]domain.Robot(nil), robots...),
		snapshots: snapshots,
		results:   make(map[string]port.CommandResult),
	}
}

func (a *Adapter) ListDevices(_ context.Context) ([]domain.Robot, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	return append([]domain.Robot(nil), a.robots...), nil
}

func (a *Adapter) GetSnapshot(_ context.Context, linkDeviceID string) (port.DeviceSnapshot, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	s, ok := a.snapshots[linkDeviceID]
	if !ok {
		return port.DeviceSnapshot{}, port.ErrDeviceNotFound
	}
	return s, nil
}

func (a *Adapter) SendCommand(_ context.Context, req port.CommandRequest) (port.CommandResult, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.failSend {
		return port.CommandResult{}, port.ErrCommandFailed
	}
	a.commands = append(a.commands, req)
	id := req.CatalogName + "-" + req.DeviceID
	res := port.CommandResult{CommandID: id, Status: "SUCCEEDED"}
	if configured, ok := a.results[req.CatalogName]; ok {
		res = configured
	}
	return res, nil
}

func (a *Adapter) Subscribe(_ context.Context, handler func(port.TelemetryFrame)) error {
	a.mu.Lock()
	frames := append([]port.TelemetryFrame(nil), a.frames...)
	a.mu.Unlock()
	for _, f := range frames {
		handler(f)
	}
	return nil
}

func (a *Adapter) AckAlarm(_ context.Context, alarmID string) error {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.acked = append(a.acked, alarmID)
	return nil
}

func (a *Adapter) Commands() []port.CommandRequest {
	a.mu.Lock()
	defer a.mu.Unlock()
	return append([]port.CommandRequest(nil), a.commands...)
}

func (a *Adapter) AckedAlarms() []string {
	a.mu.Lock()
	defer a.mu.Unlock()
	return append([]string(nil), a.acked...)
}

func (a *Adapter) SetFailSend(fail bool) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.failSend = fail
}
