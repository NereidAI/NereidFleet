// Copyright (C) 2026 NereidAI
// SPDX-License-Identifier: Apache-2.0

// Package port defines the Device Connectivity Port: the transport-neutral
// boundary between fleet domain logic and the underlying connectivity
// platform. NereidLink is the first and reference implementation.
package port

import (
	"context"
	"errors"

	"github.com/nereidai/nereidfleet/internal/domain"
)

var (
	ErrDeviceNotFound = errors.New("device not found")
	ErrCommandFailed  = errors.New("command delivery failed")
)

type DeviceSnapshot struct {
	LinkDeviceID string
	Online       bool
	BatteryPct   int32
	State        string
	Mode         int32
}

type CommandRequest struct {
	DeviceID    string
	CatalogName string
	Payload     string
	TimeoutMs   int32
}

type CommandResult struct {
	CommandID string
	Status    string
	Error     string
}

type TelemetryFrame struct {
	DeviceID string
	Key      string
	Value    string
}

type DevicePort interface {
	ListDevices(ctx context.Context) ([]domain.Robot, error)
	GetSnapshot(ctx context.Context, linkDeviceID string) (DeviceSnapshot, error)
}

type CommandPort interface {
	SendCommand(ctx context.Context, req CommandRequest) (CommandResult, error)
}

type TelemetryPort interface {
	Subscribe(ctx context.Context, handler func(TelemetryFrame)) error
}

type AlarmPort interface {
	AckAlarm(ctx context.Context, alarmID string) error
}

type ConnectivityPort interface {
	DevicePort
	CommandPort
	TelemetryPort
	AlarmPort
}
