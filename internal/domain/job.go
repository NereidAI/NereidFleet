// Copyright (C) 2026 NereidAI
// SPDX-License-Identifier: Apache-2.0

package domain

import (
	"fmt"
	"time"
)

type JobState string

const (
	JobPending         JobState = "PENDING"
	JobDispatched      JobState = "DISPATCHED"
	JobRunning         JobState = "RUNNING"
	JobSucceeded       JobState = "SUCCEEDED"
	JobFailed          JobState = "FAILED"
	JobCancelRequested JobState = "CANCEL_REQUESTED"
	JobCanceled        JobState = "CANCELED"
	JobTimeout         JobState = "TIMEOUT"
)

// GoalStatus mirrors the neutral action status vocabulary published by
// NereidRobot's GoalStatus resource.
type GoalStatus string

const (
	GoalUnknown   GoalStatus = "unknown"
	GoalRejected  GoalStatus = "rejected"
	GoalAccepted  GoalStatus = "accepted"
	GoalExecuting GoalStatus = "executing"
	GoalCanceling GoalStatus = "canceling"
	GoalSucceeded GoalStatus = "succeeded"
	GoalCanceled  GoalStatus = "canceled"
	GoalAborted   GoalStatus = "aborted"
	GoalFailed    GoalStatus = "failed"
)

var allowedTransitions = map[JobState]map[JobState]bool{
	JobPending: {JobDispatched: true, JobCanceled: true, JobFailed: true, JobTimeout: true},
	JobDispatched: {
		JobRunning: true, JobFailed: true, JobCancelRequested: true, JobCanceled: true, JobTimeout: true,
	},
	JobRunning: {
		JobSucceeded: true, JobFailed: true, JobCancelRequested: true, JobCanceled: true, JobTimeout: true,
	},
	JobCancelRequested: {
		JobSucceeded: true, JobFailed: true, JobCanceled: true, JobTimeout: true,
	},
	JobSucceeded: {},
	JobFailed:    {},
	JobCanceled:  {},
	JobTimeout:   {},
}

type Job struct {
	ID                string
	TenantID          string
	Type              string
	TargetRobot       string
	State             JobState
	Params            map[string]any
	LinkCommandID     string
	WorkRequestID     string
	WorkSetID         string
	MissionID         string
	MissionHash       string
	Attempt           int
	MaxAttempts       int
	ResultCode        string
	ResultDetail      string
	Correlation       map[string]string
	IdempotencyKey    string
	CancelRequestedAt *time.Time
	CancelCommandID   string
	DeadlineAt        *time.Time
	AssignedAt        *time.Time
	CreatedAt         time.Time
	UpdatedAt         time.Time
}

func (j *Job) Transition(to JobState) error {
	if !allowedTransitions[j.State][to] {
		return fmt.Errorf("illegal job transition %s -> %s for job %s", j.State, to, j.ID)
	}
	j.State = to
	return nil
}

// MapGoalStatus maps a NereidRobot GoalStatus onto a fleet JobState.
// GoalCanceling is non-terminal; the caller must keep the job RUNNING and
// confirm cancellation later through GoalQuery, matching the robot contract.
func MapGoalStatus(s GoalStatus) (JobState, bool) {
	switch s {
	case GoalAccepted:
		return JobDispatched, true
	case GoalExecuting:
		return JobRunning, true
	case GoalSucceeded:
		return JobSucceeded, true
	case GoalRejected, GoalAborted, GoalFailed:
		return JobFailed, true
	case GoalCanceled:
		return JobCanceled, true
	default:
		return "", false
	}
}
