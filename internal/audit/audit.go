// Copyright (C) 2026 NereidAI
// SPDX-License-Identifier: Apache-2.0

// Package audit provides the audit log sink used for every remote control
// and actuation path. The core defines the event vocabulary and sink
// interface; deployments choose an in-memory sink (tests/demo) or a
// JSON-lines file sink. HTTP exposure arrives together with RBAC.
package audit

import (
	"context"
	"encoding/json"
	"os"
	"sync"
	"time"
)

type Action string

const (
	ActionJobCreated         Action = "job.created"
	ActionJobDispatched      Action = "job.dispatched"
	ActionJobDispatchFailed  Action = "job.dispatch_failed"
	ActionJobCancelRequested Action = "job.cancel_requested"
	ActionJobCanceled        Action = "job.canceled"
	ActionJobTimedOut        Action = "job.timed_out"
	ActionEventIngested      Action = "event.ingested"
	ActionEventDuplicate     Action = "event.duplicate"
	ActionEventRejected      Action = "event.rejected"
)

type Event struct {
	Time        time.Time         `json:"time"`
	Actor       string            `json:"actor"`
	Action      Action            `json:"action"`
	JobID       string            `json:"job_id,omitempty"`
	RobotID     string            `json:"robot_id,omitempty"`
	MissionID   string            `json:"mission_id,omitempty"`
	TenantID    string            `json:"tenant_id,omitempty"`
	EventID     string            `json:"event_id,omitempty"`
	Correlation map[string]string `json:"correlation,omitempty"`
	CatalogName string            `json:"catalog_name,omitempty"`
	CommandID   string            `json:"command_id,omitempty"`
	Outcome     string            `json:"outcome"`
	Detail      string            `json:"detail,omitempty"`
}

type Sink interface {
	Write(ctx context.Context, event Event) error
}

// NoopSink discards every event. It is the safe default when auditing is
// not configured.
type NoopSink struct{}

func (NoopSink) Write(context.Context, Event) error { return nil }

// MemorySink retains events in process order. It is safe for concurrent
// use and intended for tests and offline demos.
type MemorySink struct {
	mu     sync.Mutex
	events []Event
}

func NewMemorySink() *MemorySink {
	return &MemorySink{}
}

func (s *MemorySink) Write(_ context.Context, event Event) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.events = append(s.events, cloneEvent(event))
	return nil
}

func (s *MemorySink) List() []Event {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]Event, len(s.events))
	for i, event := range s.events {
		out[i] = cloneEvent(event)
	}
	return out
}

func cloneEvent(event Event) Event {
	if event.Correlation == nil {
		return event
	}
	correlation := make(map[string]string, len(event.Correlation))
	for k, v := range event.Correlation {
		correlation[k] = v
	}
	event.Correlation = correlation
	return event
}

// FileSink appends one JSON object per line (JSON Lines). The file is
// opened once and kept open; callers close it during shutdown.
type FileSink struct {
	mu sync.Mutex
	f  *os.File
}

func NewFileSink(path string) (*FileSink, error) {
	f, err := os.OpenFile(path, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600) //nolint:gosec // operator-selected audit log path
	if err != nil {
		return nil, err
	}
	return &FileSink{f: f}, nil
}

func (s *FileSink) Write(_ context.Context, event Event) error {
	line, err := json.Marshal(event)
	if err != nil {
		return err
	}
	line = append(line, '\n')
	s.mu.Lock()
	defer s.mu.Unlock()
	_, err = s.f.Write(line)
	return err
}

func (s *FileSink) Close() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.f == nil {
		return nil
	}
	err := s.f.Close()
	s.f = nil
	return err
}

type actorContextKey struct{}

// WithActor returns a context carrying the authenticated actor identity.
// Until OIDC middleware lands, callers pass the configured service
// account name.
func WithActor(ctx context.Context, actor string) context.Context {
	return context.WithValue(ctx, actorContextKey{}, actor)
}

func ActorFrom(ctx context.Context, fallback string) string {
	if actor, ok := ctx.Value(actorContextKey{}).(string); ok && actor != "" {
		return actor
	}
	return fallback
}
