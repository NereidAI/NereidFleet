// Copyright (C) 2026 NereidAI
// SPDX-License-Identifier: Apache-2.0

// Package sim provides a deterministic, scripted ConnectivityPort for
// offline multi-device scenarios. It wraps the in-memory fake adapter and
// queues nereid.event/v1 events for explicit, deterministic delivery.
package sim

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"sync"
	"time"

	"github.com/nereidai/nereidfleet/internal/adapter/fake"
	"github.com/nereidai/nereidfleet/internal/domain"
	"github.com/nereidai/nereidfleet/internal/port"
)

type Script string

const (
	ScriptSucceed              Script = "succeed"
	ScriptFailAborted          Script = "fail_aborted"
	ScriptTimeout              Script = "timeout"
	ScriptLowBatteryThenFail   Script = "low_battery_then_fail"
	ScriptCancelBeforeTerminal Script = "cancel_before_terminal"
	ScriptDuplicateEvent       Script = "duplicate_event"
	ScriptRedeliverSameID      Script = "redeliver_same_id"
)

const eventVersionV1 = "nereid.event/v1"

var ErrNoEventSink = errors.New("sim event sink is not configured")

type EventIngestor interface {
	Ingest(ctx context.Context, event domain.IngestEvent) (*domain.Job, bool, error)
}

type Adapter struct {
	*fake.Adapter
	mu        sync.Mutex
	snapshots map[string]port.DeviceSnapshot
	scripts   map[string]Script
	jobScript map[string]Script
	queue     []domain.IngestEvent
	held      map[string]domain.IngestEvent
	seqs      map[string]int64
	sink      EventIngestor
	now       func() time.Time
	closed    bool
}

func New(fixtures []domain.DeviceWithSnapshot) *Adapter {
	if len(fixtures) == 0 {
		fixtures = Fixtures()
	}
	robots := make([]domain.Robot, 0, len(fixtures))
	snapshots := make(map[string]port.DeviceSnapshot, len(fixtures))
	for _, fixture := range fixtures {
		robots = append(robots, domain.Robot{
			ID:           fixture.Device.ID,
			LinkDeviceID: fixture.Device.LinkDeviceID,
			Name:         fixture.Device.Name,
			Class:        fixture.Device.Class,
			Capabilities: append([]domain.CapabilityProfile(nil), fixture.Device.CapabilityProfiles...),
		})
		snapshot := fixture.Snapshot
		snapshot.DeviceID = fixture.Device.ID
		snapshots[fixture.Device.LinkDeviceID] = port.DeviceSnapshot{
			LinkDeviceID: fixture.Device.LinkDeviceID,
			Online:       snapshot.Online,
			BatteryPct:   normalizedBatteryPct(snapshot.BatteryPct),
			State:        snapshot.State,
		}
	}
	return &Adapter{
		Adapter:   fake.New(robots),
		snapshots: snapshots,
		scripts:   make(map[string]Script),
		jobScript: make(map[string]Script),
		held:      make(map[string]domain.IngestEvent),
		seqs:      make(map[string]int64),
		now:       time.Now,
	}
}

func (a *Adapter) GetSnapshot(_ context.Context, linkDeviceID string) (port.DeviceSnapshot, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	snapshot, ok := a.snapshots[linkDeviceID]
	if !ok {
		return port.DeviceSnapshot{}, port.ErrDeviceNotFound
	}
	return snapshot, nil
}

func (a *Adapter) SetEventSink(sink EventIngestor) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.sink = sink
}

func (a *Adapter) SetScript(deviceID string, script Script) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.scripts[deviceID] = script
}

func (a *Adapter) SetJobScript(jobID string, script Script) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.jobScript[jobID] = script
}

func (a *Adapter) SetClock(now func() time.Time) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.now = now
}

func (a *Adapter) Close() error {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.closed = true
	a.queue = nil
	a.held = make(map[string]domain.IngestEvent)
	return nil
}

func (a *Adapter) Stop() error { return a.Close() }

func (a *Adapter) SendCommand(ctx context.Context, req port.CommandRequest) (port.CommandResult, error) {
	result, err := a.Adapter.SendCommand(ctx, req)
	if err != nil {
		return result, err
	}
	var payload struct {
		JobID string `json:"job_id"`
	}
	_ = json.Unmarshal([]byte(req.Payload), &payload)
	jobID := payload.JobID
	if jobID == "" {
		jobID = req.DeviceID
	}

	a.mu.Lock()
	defer a.mu.Unlock()
	if a.closed {
		return result, nil
	}
	switch req.CatalogName {
	case "Goal":
		a.queueGoalLocked(jobID, req.DeviceID, a.scriptForLocked(jobID, req.DeviceID))
	case "GoalCancel":
		a.queueCancelLocked(jobID, req.DeviceID)
	}
	return result, nil
}

func (a *Adapter) scriptForLocked(jobID, deviceID string) Script {
	if script, ok := a.jobScript[jobID]; ok {
		return script
	}
	if script, ok := a.scripts[deviceID]; ok {
		return script
	}
	return ScriptSucceed
}

func (a *Adapter) nextSeqLocked(jobID string) int64 {
	a.seqs[jobID]++
	return a.seqs[jobID]
}

func (a *Adapter) eventLocked(jobID, deviceID, eventType, state string, seq int64, result, eventErr map[string]any) domain.IngestEvent {
	return domain.IngestEvent{
		EventVersion: eventVersionV1,
		EventID:      fmt.Sprintf("sim-%s-%d", jobID, seq),
		EventType:    eventType,
		OccurredAt:   a.now().UTC(),
		Source: domain.EventSource{
			Product:  "nereidagent",
			DeviceID: deviceID,
			EdgeID:   "sim-edge",
		},
		Correlation:  map[string]string{"job_id": jobID},
		JobID:        jobID,
		Seq:          seq,
		State:        state,
		Result:       result,
		Error:        eventErr,
		ArtifactRefs: []string{},
	}
}

func (a *Adapter) queueGoalLocked(jobID, deviceID string, script Script) {
	acceptedSeq := a.nextSeqLocked(jobID)
	executingSeq := a.nextSeqLocked(jobID)
	a.queue = append(a.queue,
		a.eventLocked(jobID, deviceID, "mission.accepted", "accepted", acceptedSeq, nil, nil),
		a.eventLocked(jobID, deviceID, "mission.started", "executing", executingSeq, nil, nil),
	)

	if script == ScriptCancelBeforeTerminal {
		seq := a.nextSeqLocked(jobID)
		a.held[jobID] = a.eventLocked(jobID, deviceID, "mission.completed", "succeeded", seq, nil, nil)
		return
	}

	terminalSeq := a.nextSeqLocked(jobID)
	var terminal domain.IngestEvent
	switch script {
	case ScriptFailAborted:
		terminal = a.eventLocked(jobID, deviceID, "mission.failed", "aborted", terminalSeq, nil, map[string]any{"code": "aborted"})
	case ScriptTimeout:
		terminal = a.eventLocked(jobID, deviceID, "mission.expired", "", terminalSeq, nil, map[string]any{"code": "timeout"})
	case ScriptLowBatteryThenFail:
		terminal = a.eventLocked(jobID, deviceID, "mission.failed", "failed", terminalSeq, nil, map[string]any{"code": "low_battery"})
	default:
		terminal = a.eventLocked(jobID, deviceID, "mission.completed", "succeeded", terminalSeq, nil, nil)
	}
	a.queue = append(a.queue, terminal)
	if script == ScriptDuplicateEvent || script == ScriptRedeliverSameID {
		duplicate := terminal
		duplicate.Correlation = cloneCorrelation(terminal.Correlation)
		a.queue = append(a.queue, duplicate)
	}
}

func (a *Adapter) queueCancelLocked(jobID, deviceID string) {
	if held, ok := a.held[jobID]; ok {
		held.EventType = "mission.canceled"
		held.State = "canceled"
		held.Result = nil
		held.Error = nil
		delete(a.held, jobID)
		a.queue = append(a.queue, held)
		return
	}
	for i := len(a.queue) - 1; i >= 0; i-- {
		if a.queue[i].JobID != jobID {
			continue
		}
		switch a.queue[i].EventType {
		case "mission.completed", "mission.failed", "mission.expired":
			a.queue[i].EventType = "mission.canceled"
			a.queue[i].State = "canceled"
			a.queue[i].Result = nil
			a.queue[i].Error = nil
			return
		}
	}
	seq := a.nextSeqLocked(jobID)
	a.queue = append(a.queue, a.eventLocked(jobID, deviceID, "mission.canceled", "canceled", seq, nil, nil))
}

// Drain delivers queued events in FIFO order. It never starts goroutines.
func (a *Adapter) Drain(ctx context.Context) (int, error) {
	delivered := 0
	for {
		a.mu.Lock()
		if a.closed || len(a.queue) == 0 {
			a.mu.Unlock()
			return delivered, nil
		}
		event := a.queue[0]
		a.queue = a.queue[1:]
		sink := a.sink
		a.mu.Unlock()
		if sink == nil {
			a.mu.Lock()
			a.queue = append([]domain.IngestEvent{event}, a.queue...)
			a.mu.Unlock()
			return delivered, ErrNoEventSink
		}
		if _, _, err := sink.Ingest(ctx, event); err != nil {
			a.mu.Lock()
			a.queue = append([]domain.IngestEvent{event}, a.queue...)
			a.mu.Unlock()
			return delivered, err
		}
		delivered++
	}
}

// ReleaseHeld releases held terminal events in deterministic job-id order.
func (a *Adapter) ReleaseHeld(ctx context.Context) (int, error) {
	a.mu.Lock()
	jobIDs := make([]string, 0, len(a.held))
	for jobID := range a.held {
		jobIDs = append(jobIDs, jobID)
	}
	sort.Strings(jobIDs)
	for _, jobID := range jobIDs {
		a.queue = append(a.queue, a.held[jobID])
		delete(a.held, jobID)
	}
	a.mu.Unlock()
	return a.Drain(ctx)
}

func (a *Adapter) QueuedEvents() []domain.IngestEvent {
	a.mu.Lock()
	defer a.mu.Unlock()
	out := make([]domain.IngestEvent, len(a.queue))
	for i, event := range a.queue {
		out[i] = cloneEvent(event)
	}
	return out
}

func (a *Adapter) HeldEvents() []domain.IngestEvent {
	a.mu.Lock()
	defer a.mu.Unlock()
	out := make([]domain.IngestEvent, 0, len(a.held))
	jobIDs := make([]string, 0, len(a.held))
	for jobID := range a.held {
		jobIDs = append(jobIDs, jobID)
	}
	sort.Strings(jobIDs)
	for _, jobID := range jobIDs {
		out = append(out, cloneEvent(a.held[jobID]))
	}
	return out
}

func normalizedBatteryPct(value int) int32 {
	if value < 0 {
		value = 0
	}
	if value > 100 {
		value = 100
	}
	return int32(value) //nolint:gosec // value is normalized to the 0..100 battery range
}

func cloneEvent(event domain.IngestEvent) domain.IngestEvent {
	cp := event
	cp.Correlation = cloneCorrelation(event.Correlation)
	if event.Result != nil {
		cp.Result = cloneAnyMap(event.Result)
	}
	if event.Error != nil {
		cp.Error = cloneAnyMap(event.Error)
	}
	cp.ArtifactRefs = append([]string(nil), event.ArtifactRefs...)
	return cp
}

func cloneCorrelation(in map[string]string) map[string]string {
	if in == nil {
		return nil
	}
	out := make(map[string]string, len(in))
	for k, v := range in {
		out[k] = v
	}
	return out
}

func cloneAnyMap(in map[string]any) map[string]any {
	out := make(map[string]any, len(in))
	for k, v := range in {
		out[k] = v
	}
	return out
}

// Fixtures returns the standard four-device demo fleet with fresh snapshots.
func Fixtures() []domain.DeviceWithSnapshot {
	return FixturesAt(time.Now().UTC())
}

// FixturesAt returns deterministic fixtures with the supplied observation time.
func FixturesAt(now time.Time) []domain.DeviceWithSnapshot {
	health := true
	devices := []struct {
		id         string
		linkID     string
		name       string
		class      domain.RobotClass
		zone       string
		battery    int
		profiles   []domain.CapabilityProfile
		capability []domain.DeviceCapability
	}{
		{
			id: "robot-sim-wheeled-1", linkID: "link-sim-wheeled-1", name: "sim-wheeled-1",
			class: domain.ClassWheeled, zone: "zone-a", battery: 90,
			profiles: []domain.CapabilityProfile{domain.ProfileRobotBase, domain.ProfileRobotNav},
			capability: []domain.DeviceCapability{
				{ID: "status.battery", Kind: "read"},
				{ID: "navigation.goal", Kind: "write"},
				{ID: "media.capture_still", Kind: "media"},
			},
		},
		{
			id: "robot-sim-wheeled-2", linkID: "link-sim-wheeled-2", name: "sim-wheeled-2",
			class: domain.ClassWheeled, zone: "zone-b", battery: 75,
			profiles: []domain.CapabilityProfile{domain.ProfileRobotBase, domain.ProfileRobotNav},
			capability: []domain.DeviceCapability{
				{ID: "status.battery", Kind: "read"},
				{ID: "navigation.goal", Kind: "write"},
			},
		},
		{
			id: "robot-sim-wheeled-3", linkID: "link-sim-wheeled-3", name: "sim-wheeled-3",
			class: domain.ClassWheeled, zone: "zone-c", battery: 60,
			profiles: []domain.CapabilityProfile{domain.ProfileRobotBase, domain.ProfileRobotNav},
			capability: []domain.DeviceCapability{
				{ID: "status.battery", Kind: "read"},
				{ID: "navigation.goal", Kind: "write"},
			},
		},
		{
			id: "robot-sim-quadruped-lite3", linkID: "link-sim-quadruped-lite3", name: "sim-quadruped-lite3",
			class: domain.ClassQuadruped, zone: "zone-a", battery: 55,
			profiles: []domain.CapabilityProfile{domain.ProfileRobotBase},
			capability: []domain.DeviceCapability{
				{ID: "status.battery", Kind: "read"},
				{ID: "telemetry.read", Kind: "read"},
				{ID: "media.rtsp", Kind: "media"},
				{ID: "motion.velocity", Kind: "write"},
				{ID: "stop.emergency", Kind: "stop"},
			},
		},
	}

	out := make([]domain.DeviceWithSnapshot, 0, len(devices))
	for _, item := range devices {
		capabilities := make([]domain.DeviceCapability, len(item.capability))
		for i, capability := range item.capability {
			capability.UpdatedAt = now
			capabilities[i] = capability
		}
		device := domain.Device{
			ID:                 item.id,
			TenantID:           "default",
			LinkDeviceID:       item.linkID,
			Name:               item.name,
			Class:              item.class,
			Enabled:            true,
			Zone:               item.zone,
			CapabilityProfiles: append([]domain.CapabilityProfile(nil), item.profiles...),
			Capabilities:       capabilities,
			HealthReady:        &health,
			Online:             true,
			BatteryPct:         item.battery,
			LastState:          "idle",
			LastSnapshotAt:     &now,
			CreatedAt:          now,
			UpdatedAt:          now,
		}
		snapshot := domain.DeviceSnapshot{
			DeviceID:   item.id,
			Online:     true,
			BatteryPct: item.battery,
			State:      "idle",
			Telemetry:  map[string]any{},
			ObservedAt: now,
			ReceivedAt: now,
		}
		out = append(out, domain.DeviceWithSnapshot{Device: device, Snapshot: snapshot})
	}
	return out
}
