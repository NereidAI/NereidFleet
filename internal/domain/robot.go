// Copyright (C) 2026 NereidAI
// SPDX-License-Identifier: Apache-2.0

// Package domain holds business-agnostic fleet primitives shared across the
// platform. It contains no transport, persistence, or vertical-industry
// vocabulary.
package domain

type RobotClass string

const (
	ClassWheeled   RobotClass = "wheeled"
	ClassQuadruped RobotClass = "quadruped"
	ClassWheelLeg  RobotClass = "wheel-legged"
	ClassArm       RobotClass = "arm"
	ClassHumanoid  RobotClass = "humanoid"
)

type CapabilityProfile string

const (
	ProfileRobotBase     CapabilityProfile = "robot-base"
	ProfileRobotNav      CapabilityProfile = "robot-nav"
	ProfileRobotCamera   CapabilityProfile = "robot-camera"
	ProfileRobotLegged   CapabilityProfile = "robot-legged"
	ProfileRobotArm      CapabilityProfile = "robot-arm"
	ProfileRobotHumanoid CapabilityProfile = "robot-humanoid"
)

type Robot struct {
	ID           string
	LinkDeviceID string
	Name         string
	Class        RobotClass
	Capabilities []CapabilityProfile
}

func (r Robot) HasCapability(p CapabilityProfile) bool {
	for _, c := range r.Capabilities {
		if c == p {
			return true
		}
	}
	return false
}
