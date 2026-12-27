// Copyright (C) 2026 NereidAI
// SPDX-License-Identifier: Apache-2.0

// Package service holds application services orchestrating domain objects
// through ports. It contains no HTTP or SDK types.
package service

import (
	"context"
	"errors"
	"fmt"

	"github.com/nereidai/nereidfleet/internal/domain"
	"github.com/nereidai/nereidfleet/internal/port"
)

var ErrRobotNotFound = errors.New("robot not found")

type RobotService struct {
	devices port.DevicePort
}

func NewRobotService(devices port.DevicePort) *RobotService {
	return &RobotService{devices: devices}
}

func (s *RobotService) ListRobots(ctx context.Context) ([]domain.Robot, error) {
	return s.devices.ListDevices(ctx)
}

func (s *RobotService) GetRobot(ctx context.Context, robotID string) (domain.Robot, error) {
	robots, err := s.devices.ListDevices(ctx)
	if err != nil {
		return domain.Robot{}, err
	}
	for _, r := range robots {
		if r.ID == robotID {
			return r, nil
		}
	}
	return domain.Robot{}, fmt.Errorf("%w: %s", ErrRobotNotFound, robotID)
}

func (s *RobotService) GetSnapshot(ctx context.Context, robotID string) (port.DeviceSnapshot, error) {
	robot, err := s.GetRobot(ctx, robotID)
	if err != nil {
		return port.DeviceSnapshot{}, err
	}
	return s.devices.GetSnapshot(ctx, robot.LinkDeviceID)
}
