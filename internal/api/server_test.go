// Copyright (C) 2026 NereidAI
// SPDX-License-Identifier: Apache-2.0

package api

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/nereidai/nereidfleet/internal/adapter/fake"
	"github.com/nereidai/nereidfleet/internal/adapter/sim"
	"github.com/nereidai/nereidfleet/internal/domain"
	"github.com/nereidai/nereidfleet/internal/jobtype"
	"github.com/nereidai/nereidfleet/internal/service"
	"github.com/nereidai/nereidfleet/internal/store"
)

func newTestRegistry() *jobtype.Registry {
	registry := jobtype.NewRegistry()
	_ = registry.Register(jobtype.JobType{
		Name:           "demo-move",
		RequireProfile: string(domain.ProfileRobotNav),
		Schema: map[string]any{
			"type":                 "object",
			"additionalProperties": false,
			"required":             []any{"destination"},
			"properties": map[string]any{
				"destination": map[string]any{"type": "string"},
			},
		},
	})
	_ = registry.Register(jobtype.JobType{Name: "demo-free"})
	return registry
}

func newTestServer() *Server {
	robots := []domain.Robot{
		{
			ID: "r1", LinkDeviceID: "d1", Name: "r1", Class: domain.ClassWheeled,
			Capabilities: []domain.CapabilityProfile{domain.ProfileRobotBase, domain.ProfileRobotNav},
		},
	}
	adapter := fake.New(robots)
	robotService := service.NewRobotService(adapter)
	jobService := service.NewJobService(robotService, adapter, store.NewMemoryJobStore(), newTestRegistry(), nil)
	return NewServer(robotService, jobService)
}

func TestHealthAndRobots(t *testing.T) {
	srv := newTestServer()

	req := httptest.NewRequest(http.MethodGet, "/healthz", nil)
	rec := httptest.NewRecorder()
	srv.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("healthz code = %d", rec.Code)
	}

	req = httptest.NewRequest(http.MethodGet, "/v1/robots", nil)
	rec = httptest.NewRecorder()
	srv.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("robots code = %d", rec.Code)
	}
	var robots []robotDTO
	if err := json.Unmarshal(rec.Body.Bytes(), &robots); err != nil {
		t.Fatal(err)
	}
	if len(robots) != 1 || robots[0].ID != "r1" || robots[0].LinkDeviceID != "d1" {
		t.Fatalf("unexpected robots: %+v", robots)
	}
}

func TestJobLifecycleOverHTTP(t *testing.T) {
	srv := newTestServer()

	body, _ := json.Marshal(createJobRequest{
		Type: "demo-move", RobotID: "r1", Params: map[string]any{"destination": "wp-1"},
	})
	req := httptest.NewRequest(http.MethodPost, "/v1/jobs", bytes.NewReader(body))
	rec := httptest.NewRecorder()
	srv.ServeHTTP(rec, req)
	if rec.Code != http.StatusCreated {
		t.Fatalf("create code = %d body = %s", rec.Code, rec.Body.String())
	}
	var created jobDTO
	if err := json.Unmarshal(rec.Body.Bytes(), &created); err != nil {
		t.Fatal(err)
	}
	if created.State != domain.JobDispatched {
		t.Fatalf("state = %s, want DISPATCHED", created.State)
	}

	req = httptest.NewRequest(http.MethodPost, "/v1/jobs/"+created.ID+"/cancel", nil)
	rec = httptest.NewRecorder()
	srv.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("cancel code = %d body = %s", rec.Code, rec.Body.String())
	}
	var canceled jobDTO
	if err := json.Unmarshal(rec.Body.Bytes(), &canceled); err != nil {
		t.Fatal(err)
	}
	if canceled.State != domain.JobCancelRequested {
		t.Fatalf("state = %s, want CANCEL_REQUESTED", canceled.State)
	}
	if canceled.CancelRequestedAt == nil || canceled.CancelCommandID == "" {
		t.Fatalf("cancel metadata missing: %+v", canceled)
	}
}

func TestCreateJobIdempotencyOverHTTP(t *testing.T) {
	srv := newTestServer()
	body, _ := json.Marshal(createJobRequest{
		Type: "demo-move", RobotID: "r1", Params: map[string]any{"destination": "wp-1"},
		SessionID: "sess-http", MissionID: "mission-http", PlanID: "plan-http",
	})

	post := func(payload []byte, tenant, key string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(http.MethodPost, "/v1/jobs", bytes.NewReader(payload))
		if tenant != "" {
			req.Header.Set("X-Tenant-ID", tenant)
		}
		if key != "" {
			req.Header.Set("Idempotency-Key", key)
		}
		rec := httptest.NewRecorder()
		srv.ServeHTTP(rec, req)
		return rec
	}

	first := post(body, "tenant-http", "key-http")
	if first.Code != http.StatusCreated {
		t.Fatalf("first code=%d body=%s", first.Code, first.Body.String())
	}
	var created jobDTO
	if err := json.Unmarshal(first.Body.Bytes(), &created); err != nil {
		t.Fatal(err)
	}
	if created.TenantID != "tenant-http" || created.Correlation["mission_id"] != "mission-http" {
		t.Fatalf("unexpected created job: %+v", created)
	}

	replay := post(body, "tenant-http", "key-http")
	if replay.Code != http.StatusOK {
		t.Fatalf("replay code=%d body=%s", replay.Code, replay.Body.String())
	}
	var replayed jobDTO
	if err := json.Unmarshal(replay.Body.Bytes(), &replayed); err != nil {
		t.Fatal(err)
	}
	if replayed.ID != created.ID || replayed.LinkCommandID != created.LinkCommandID {
		t.Fatalf("replay mismatch: %+v vs %+v", replayed, created)
	}

	conflictBody, _ := json.Marshal(createJobRequest{
		Type: "demo-move", RobotID: "r1", Params: map[string]any{"destination": "wp-2"},
		SessionID: "sess-http", MissionID: "mission-http", PlanID: "plan-http",
	})
	conflict := post(conflictBody, "tenant-http", "key-http")
	if conflict.Code != http.StatusConflict {
		t.Fatalf("conflict code=%d body=%s", conflict.Code, conflict.Body.String())
	}
}

func TestInternalSweepRequiresTokenAndTimesOutJobs(t *testing.T) {
	robots := []domain.Robot{
		{
			ID: "r1", LinkDeviceID: "d1", Name: "r1", Class: domain.ClassWheeled,
			Capabilities: []domain.CapabilityProfile{domain.ProfileRobotBase, domain.ProfileRobotNav},
		},
	}
	adapter := fake.New(robots)
	robotService := service.NewRobotService(adapter)
	jobService := service.NewJobService(robotService, adapter, store.NewMemoryJobStore(), newTestRegistry(), nil)
	srv := NewServerWithOptions(robotService, jobService, Options{InternalToken: "test-internal-token"})

	deadline := time.Now().UTC().Add(-time.Minute)
	job, err := jobService.Create(context.Background(), service.CreateJobInput{
		Type: "demo-free", RobotID: "r1", DeadlineAt: &deadline,
	})
	if err != nil {
		t.Fatalf("create: %v", err)
	}
	srv.now = func() time.Time { return deadline.Add(time.Second) }

	req := httptest.NewRequest(http.MethodPost, "/internal/v1/sweep", nil)
	rec := httptest.NewRecorder()
	srv.ServeHTTP(rec, req)
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("missing token code=%d want 401", rec.Code)
	}
	req = httptest.NewRequest(http.MethodPost, "/internal/v1/sweep", nil)
	req.Header.Set("Authorization", "Bearer wrong-token")
	rec = httptest.NewRecorder()
	srv.ServeHTTP(rec, req)
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("wrong token code=%d want 401", rec.Code)
	}

	req = httptest.NewRequest(http.MethodPost, "/internal/v1/sweep", nil)
	req.Header.Set("Authorization", "Bearer test-internal-token")
	rec = httptest.NewRecorder()
	srv.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("sweep code=%d body=%s", rec.Code, rec.Body.String())
	}
	var result sweepResultDTO
	if err := json.Unmarshal(rec.Body.Bytes(), &result); err != nil {
		t.Fatal(err)
	}
	if result.Count != 1 || len(result.Swept) != 1 || result.Swept[0].ID != job.ID ||
		result.Swept[0].State != domain.JobTimeout || result.Swept[0].ResultCode != "deadline_exceeded" {
		t.Fatalf("unexpected sweep result: %+v", result)
	}

	noInternal := newTestServer()
	req = httptest.NewRequest(http.MethodPost, "/internal/v1/sweep", nil)
	rec = httptest.NewRecorder()
	noInternal.ServeHTTP(rec, req)
	if rec.Code != http.StatusNotFound {
		t.Fatalf("unconfigured internal route code=%d want 404", rec.Code)
	}
}

func TestInternalEventsAndReconcile(t *testing.T) {
	robots := []domain.Robot{
		{
			ID: "r1", LinkDeviceID: "d1", Name: "r1", Class: domain.ClassWheeled,
			Capabilities: []domain.CapabilityProfile{domain.ProfileRobotBase, domain.ProfileRobotNav},
		},
	}
	adapter := fake.New(robots)
	robotService := service.NewRobotService(adapter)
	jobStore := store.NewMemoryJobStore()
	eventStore := store.NewMemoryEventStore()
	jobService := service.NewJobService(robotService, adapter, jobStore, newTestRegistry(), nil)
	eventService := service.NewEventService(jobStore, eventStore, nil)
	srv := NewServerWithOptions(robotService, jobService, Options{
		InternalToken: "test-internal-token",
		Events:        eventService,
	})
	job, err := jobService.Create(context.Background(), service.CreateJobInput{
		Type: "demo-free", RobotID: "r1", MissionID: "mission-http",
	})
	if err != nil {
		t.Fatalf("create: %v", err)
	}
	event := map[string]any{
		"event_version": service.EventVersionV1,
		"event_id":      "ev-http-1",
		"event_type":    "mission.started",
		"occurred_at":   time.Now().UTC().Format(time.RFC3339Nano),
		"source":        map[string]any{"product": "nereidagent", "device_id": "d1"},
		"tenant_id":     "tenant-http",
		"correlation":   map[string]string{"job_id": job.ID},
		"job_id":        job.ID,
		"mission_id":    "mission-http",
		"seq":           1,
		"state":         "executing",
	}
	post := func(path string, payload any, token string) *httptest.ResponseRecorder {
		body, _ := json.Marshal(payload)
		req := httptest.NewRequest(http.MethodPost, path, bytes.NewReader(body))
		if token != "" {
			req.Header.Set("Authorization", "Bearer "+token)
		}
		rec := httptest.NewRecorder()
		srv.ServeHTTP(rec, req)
		return rec
	}
	rec := post("/internal/v1/events", event, "wrong-token")
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("events wrong token code=%d", rec.Code)
	}
	rec = post("/internal/v1/events", event, "test-internal-token")
	if rec.Code != http.StatusOK {
		t.Fatalf("events code=%d body=%s", rec.Code, rec.Body.String())
	}
	var updated jobDTO
	if err := json.Unmarshal(rec.Body.Bytes(), &updated); err != nil {
		t.Fatal(err)
	}
	if updated.State != domain.JobRunning {
		t.Fatalf("event state=%s want RUNNING", updated.State)
	}
	replay := post("/internal/v1/events", event, "test-internal-token")
	if replay.Code != http.StatusOK {
		t.Fatalf("events replay code=%d body=%s", replay.Code, replay.Body.String())
	}
	conflict := post("/internal/v1/events", map[string]any{
		"event_version": service.EventVersionV1,
		"event_id":      "ev-http-conflict",
		"event_type":    "mission.step.started",
		"seq":           2,
		"state":         "unknown",
		"job_id":        job.ID,
	}, "test-internal-token")
	if conflict.Code != http.StatusOK {
		t.Fatalf("unknown state should be recorded: code=%d body=%s", conflict.Code, conflict.Body.String())
	}

	reconcile := post("/internal/v1/reconcile", map[string]string{
		"job_id": job.ID, "goal_status": string(domain.GoalSucceeded),
	}, "test-internal-token")
	if reconcile.Code != http.StatusOK {
		t.Fatalf("reconcile succeeded code=%d body=%s", reconcile.Code, reconcile.Body.String())
	}
	reconcile = post("/internal/v1/reconcile", map[string]string{
		"job_id": job.ID, "goal_status": string(domain.GoalExecuting),
	}, "test-internal-token")
	if reconcile.Code != http.StatusConflict {
		t.Fatalf("terminal reconcile should conflict: code=%d body=%s", reconcile.Code, reconcile.Body.String())
	}
	invalid := post("/internal/v1/reconcile", map[string]string{"job_id": job.ID}, "test-internal-token")
	if invalid.Code != http.StatusBadRequest {
		t.Fatalf("invalid reconcile code=%d", invalid.Code)
	}
	req := httptest.NewRequest(http.MethodGet, "/v1/openapi.json", nil)
	rec = httptest.NewRecorder()
	srv.ServeHTTP(rec, req)
	var doc map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &doc); err != nil {
		t.Fatal(err)
	}
	paths := doc["paths"].(map[string]any)
	for _, path := range []string{"/internal/v1/events", "/internal/v1/reconcile", "/internal/v1/sweep"} {
		if _, ok := paths[path]; !ok {
			t.Fatalf("OpenAPI missing internal path %s", path)
		}
	}
	schemas := doc["components"].(map[string]any)["schemas"].(map[string]any)
	for _, name := range []string{"IngestEvent", "ReconcileRequest", "SweepResult"} {
		if _, ok := schemas[name]; !ok {
			t.Fatalf("OpenAPI missing schema %s", name)
		}
	}
}

func TestCreateJobValidationAndNotFound(t *testing.T) {
	srv := newTestServer()

	body, _ := json.Marshal(createJobRequest{Type: "x"})
	req := httptest.NewRequest(http.MethodPost, "/v1/jobs", bytes.NewReader(body))
	rec := httptest.NewRecorder()
	srv.ServeHTTP(rec, req)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("code = %d, want 400", rec.Code)
	}

	body, _ = json.Marshal(createJobRequest{
		Type: "demo-move", RobotID: "r1", Params: map[string]any{"wrong": "field"},
	})
	req = httptest.NewRequest(http.MethodPost, "/v1/jobs", bytes.NewReader(body))
	rec = httptest.NewRecorder()
	srv.ServeHTTP(rec, req)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("schema violation code = %d, want 400", rec.Code)
	}

	req = httptest.NewRequest(http.MethodGet, "/v1/robots/missing", nil)
	rec = httptest.NewRecorder()
	srv.ServeHTTP(rec, req)
	if rec.Code != http.StatusNotFound {
		t.Fatalf("code = %d, want 404", rec.Code)
	}
}

func TestJobTypesEndpoint(t *testing.T) {
	srv := newTestServer()

	req := httptest.NewRequest(http.MethodGet, "/v1/job-types", nil)
	rec := httptest.NewRecorder()
	srv.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("code = %d", rec.Code)
	}
	var types []jobTypeDTO
	if err := json.Unmarshal(rec.Body.Bytes(), &types); err != nil {
		t.Fatal(err)
	}
	if len(types) != 2 {
		t.Fatalf("got %d job types, want 2: %+v", len(types), types)
	}
}

func TestOpenAPIDocument(t *testing.T) {
	srv := newTestServer()

	req := httptest.NewRequest(http.MethodGet, "/v1/openapi.json", nil)
	rec := httptest.NewRecorder()
	srv.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("code = %d", rec.Code)
	}
	var doc map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &doc); err != nil {
		t.Fatal(err)
	}
	if doc["openapi"] != openAPIVersion {
		t.Fatalf("openapi = %v, want %s", doc["openapi"], openAPIVersion)
	}
	paths, ok := doc["paths"].(map[string]any)
	if !ok {
		t.Fatal("paths missing")
	}
	for _, ep := range srv.endpoints() {
		item, ok := paths[ep.pattern].(map[string]any)
		if !ok {
			t.Fatalf("path %s missing from document", ep.pattern)
		}
		if _, ok := item[strings.ToLower(ep.method)].(map[string]any); !ok {
			t.Fatalf("method %s %s missing from document", ep.method, ep.pattern)
		}
	}
	schemas := doc["components"].(map[string]any)["schemas"].(map[string]any)
	for _, name := range []string{"Robot", "Job", "CreateJobRequest", "JobType", "Error"} {
		if _, ok := schemas[name]; !ok {
			t.Fatalf("schema %s missing", name)
		}
	}
	if _, ok := schemas["JobTypeParams-demo-move"]; !ok {
		t.Fatal("per-type parameter schema JobTypeParams-demo-move missing")
	}
	jobProps := schemas["Job"].(map[string]any)["properties"].(map[string]any)
	stateEnum := jobProps["state"].(map[string]any)["enum"].([]any)
	foundCancelRequested := false
	for _, value := range stateEnum {
		if value == string(domain.JobCancelRequested) {
			foundCancelRequested = true
		}
	}
	if !foundCancelRequested {
		t.Fatalf("Job.state enum missing %s: %v", domain.JobCancelRequested, stateEnum)
	}
	for _, field := range []string{
		"tenant_id", "mission_id", "correlation", "cancel_requested_at",
		"cancel_command_id", "deadline_at", "result_code",
	} {
		if _, ok := jobProps[field]; !ok {
			t.Fatalf("Job schema missing field %s", field)
		}
	}
	createPath := paths["/v1/jobs"].(map[string]any)["post"].(map[string]any)
	responses := createPath["responses"].(map[string]any)
	for _, code := range []string{"200", "201", "409"} {
		if _, ok := responses[code]; !ok {
			t.Fatalf("POST /v1/jobs OpenAPI missing response %s", code)
		}
	}
}

func newFullTestServer(t *testing.T) (*Server, *service.DeviceService, *service.WorkRequestService, *service.WorkSetService) {
	t.Helper()
	now := time.Now().UTC()
	fixtures := sim.FixturesAt(now)
	adapter := sim.New(fixtures)
	jobStore := store.NewMemoryJobStore()
	eventStore := store.NewMemoryEventStore()
	deviceStore := store.NewMemoryDeviceStore()
	workRequestStore := store.NewMemoryWorkRequestStore()
	workSetStore := store.NewMemoryWorkSetStore()
	assignmentStore := store.NewMemoryAssignmentStore()
	deviceService := service.NewDeviceService(deviceStore)
	for _, fixture := range fixtures {
		if _, err := deviceService.Create(context.Background(), &fixture.Device); err != nil {
			t.Fatalf("seed device: %v", err)
		}
		if err := deviceService.SaveSnapshot(context.Background(), &fixture.Snapshot); err != nil {
			t.Fatalf("seed snapshot: %v", err)
		}
	}
	robotService := service.NewRobotService(adapter)
	registry := jobtype.NewRegistry()
	if err := registry.Register(jobtype.JobType{Name: "demo-free"}); err != nil {
		t.Fatal(err)
	}
	jobService := service.NewJobService(robotService, adapter, jobStore, registry, nil)
	eventService := service.NewEventService(jobStore, eventStore, nil)
	workRequestService := service.NewWorkRequestService(workRequestStore)
	allocationService := service.NewAllocationService(deviceStore, assignmentStore, jobStore)
	workSetService := service.NewWorkSetService(
		workSetStore, workRequestStore, assignmentStore, jobStore, deviceStore, jobService,
	)
	eventService.SetAfterJobChange(func(ctx context.Context, job *domain.Job) {
		if job.WorkSetID != "" {
			if _, err := workSetService.RefreshAggregate(ctx, job.WorkSetID); err != nil {
				t.Errorf("refresh work set: %v", err)
			}
		}
	})
	adapter.SetEventSink(eventService)
	jobService.SetAfterChange(func(ctx context.Context) {
		if _, err := adapter.Drain(ctx); err != nil {
			t.Errorf("drain: %v", err)
		}
	})
	t.Cleanup(func() { _ = adapter.Close() })
	srv := NewServerWithOptions(robotService, jobService, Options{
		Devices:      deviceService,
		WorkRequests: workRequestService,
		WorkSets:     workSetService,
		Allocations:  allocationService,
	})
	return srv, deviceService, workRequestService, workSetService
}

func doJSON(t *testing.T, srv *Server, method, path string, body any, headers map[string]string) *httptest.ResponseRecorder {
	t.Helper()
	var reader *bytes.Reader
	if body != nil {
		encoded, err := json.Marshal(body)
		if err != nil {
			t.Fatal(err)
		}
		reader = bytes.NewReader(encoded)
	} else {
		reader = bytes.NewReader(nil)
	}
	req := httptest.NewRequest(method, path, reader)
	for key, value := range headers {
		req.Header.Set(key, value)
	}
	rec := httptest.NewRecorder()
	srv.ServeHTTP(rec, req)
	return rec
}

func TestDevicesWorkRequestAllocationWorkSetAPI(t *testing.T) {
	srv, _, _, _ := newFullTestServer(t)

	rec := doJSON(t, srv, http.MethodGet, "/v1/devices", nil, nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("list devices code=%d body=%s", rec.Code, rec.Body.String())
	}
	var devices []deviceDTO
	if err := json.Unmarshal(rec.Body.Bytes(), &devices); err != nil {
		t.Fatal(err)
	}
	if len(devices) < 4 {
		t.Fatalf("devices=%d want >=4", len(devices))
	}

	createDeviceBody := map[string]any{
		"id": "robot-api-extra", "link_device_id": "link-api-extra", "name": "api-extra",
		"class": "wheeled", "enabled": true, "zone": "zone-z",
		"capability_profiles": []string{"robot-base"},
		"capabilities":        []map[string]any{{"id": "status.battery", "kind": "read"}},
		"online":              true, "battery_pct": 88,
	}
	rec = doJSON(t, srv, http.MethodPost, "/v1/devices", createDeviceBody, nil)
	if rec.Code != http.StatusCreated {
		t.Fatalf("create device code=%d body=%s", rec.Code, rec.Body.String())
	}
	var createdDevice deviceDTO
	if err := json.Unmarshal(rec.Body.Bytes(), &createdDevice); err != nil {
		t.Fatal(err)
	}
	if createdDevice.ID != "robot-api-extra" || createdDevice.Capabilities[0].ID != "status.battery" {
		t.Fatalf("unexpected device: %+v", createdDevice)
	}
	rec = doJSON(t, srv, http.MethodPost, "/v1/devices", createDeviceBody, nil)
	if rec.Code != http.StatusConflict {
		t.Fatalf("duplicate device code=%d body=%s", rec.Code, rec.Body.String())
	}
	rec = doJSON(t, srv, http.MethodGet, "/v1/devices/robot-api-extra", nil, nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("get device code=%d", rec.Code)
	}
	rec = doJSON(t, srv, http.MethodGet, "/v1/devices/robot-api-extra/snapshots", nil, nil)
	if rec.Code != http.StatusOK || strings.TrimSpace(rec.Body.String()) != "[]" {
		t.Fatalf("empty snapshots code=%d body=%s", rec.Code, rec.Body.String())
	}
	rec = doJSON(t, srv, http.MethodGet, "/v1/devices/robot-sim-wheeled-1/snapshots", nil, nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("snapshots code=%d", rec.Code)
	}
	var snapshots []deviceSnapshotDTO
	if err := json.Unmarshal(rec.Body.Bytes(), &snapshots); err != nil || len(snapshots) != 1 {
		t.Fatalf("snapshots=%+v err=%v", snapshots, err)
	}
	rec = doJSON(t, srv, http.MethodGet, "/v1/devices/missing", nil, nil)
	if rec.Code != http.StatusNotFound {
		t.Fatalf("missing device code=%d", rec.Code)
	}

	workRequestBody := map[string]any{
		"application_id": "app-1", "intent_summary": "generic api work",
		"constraints": map[string]any{"required_capabilities": []string{"navigation.goal"}},
	}
	rec = doJSON(t, srv, http.MethodPost, "/v1/work-requests", workRequestBody, map[string]string{
		"Idempotency-Key": "wr-api-1", "X-Tenant-ID": "default",
	})
	if rec.Code != http.StatusCreated {
		t.Fatalf("create work request code=%d body=%s", rec.Code, rec.Body.String())
	}
	var workRequest workRequestDTO
	if err := json.Unmarshal(rec.Body.Bytes(), &workRequest); err != nil {
		t.Fatal(err)
	}
	rec = doJSON(t, srv, http.MethodPost, "/v1/work-requests", workRequestBody, map[string]string{
		"Idempotency-Key": "wr-api-1", "X-Tenant-ID": "default",
	})
	if rec.Code != http.StatusOK {
		t.Fatalf("replay work request code=%d body=%s", rec.Code, rec.Body.String())
	}
	var replayedRequest workRequestDTO
	if err := json.Unmarshal(rec.Body.Bytes(), &replayedRequest); err != nil || replayedRequest.ID != workRequest.ID {
		t.Fatalf("work request replay=%+v err=%v", replayedRequest, err)
	}
	conflictBody := map[string]any{
		"application_id": "app-1", "intent_summary": "changed",
		"constraints": map[string]any{"required_capabilities": []string{"navigation.goal"}},
	}
	rec = doJSON(t, srv, http.MethodPost, "/v1/work-requests", conflictBody, map[string]string{
		"Idempotency-Key": "wr-api-1", "X-Tenant-ID": "default",
	})
	if rec.Code != http.StatusConflict {
		t.Fatalf("work request conflict code=%d body=%s", rec.Code, rec.Body.String())
	}
	rec = doJSON(t, srv, http.MethodGet, "/v1/work-requests/"+workRequest.ID, nil, nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("get work request code=%d", rec.Code)
	}

	allocationBody := map[string]any{
		"required_capabilities":    []string{"navigation.goal"},
		"min_battery_pct":          50,
		"max_snapshot_age_seconds": 60,
		"require_healthy":          true,
	}
	rec = doJSON(t, srv, http.MethodPost, "/v1/allocation/plan", allocationBody, nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("plan allocation code=%d body=%s", rec.Code, rec.Body.String())
	}
	var assignment assignmentDTO
	if err := json.Unmarshal(rec.Body.Bytes(), &assignment); err != nil {
		t.Fatal(err)
	}
	if assignment.SelectedDeviceID == "" || len(assignment.Candidates) < 4 {
		t.Fatalf("unexpected assignment: %+v", assignment)
	}
	rec = doJSON(t, srv, http.MethodGet, "/v1/assignments/"+assignment.ID, nil, nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("get assignment code=%d body=%s", rec.Code, rec.Body.String())
	}
	rec = doJSON(t, srv, http.MethodPost, "/v1/allocation/plan", map[string]any{
		"required_capabilities":    []string{"media.capture_still"},
		"min_battery_pct":          95,
		"max_snapshot_age_seconds": 60,
		"require_healthy":          true,
	}, nil)
	if rec.Code != http.StatusConflict {
		t.Fatalf("no eligible allocation code=%d body=%s", rec.Code, rec.Body.String())
	}
	var conflict map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &conflict); err != nil {
		t.Fatal(err)
	}
	if _, ok := conflict["assignment"]; !ok {
		t.Fatalf("allocation conflict missing assignment reasons: %v", conflict)
	}

	item := map[string]any{
		"job_type": "demo-free",
		"allocation": map[string]any{
			"required_capabilities":    []string{"navigation.goal"},
			"min_battery_pct":          50,
			"max_snapshot_age_seconds": 60,
			"require_healthy":          true,
		},
	}
	workSetBody := map[string]any{
		"name": "api-set", "work_request_id": workRequest.ID,
		"correlation": map[string]string{"session_id": "sess-api"},
		"items": []map[string]any{
			func() map[string]any { m := cloneTestMap(item); m["sequence"] = 3; return m }(),
			func() map[string]any { m := cloneTestMap(item); m["sequence"] = 1; return m }(),
			func() map[string]any { m := cloneTestMap(item); m["sequence"] = 2; return m }(),
		},
	}
	rec = doJSON(t, srv, http.MethodPost, "/v1/work-sets", workSetBody, map[string]string{
		"Idempotency-Key": "ws-api-1", "X-Tenant-ID": "default",
	})
	if rec.Code != http.StatusCreated {
		t.Fatalf("create work set code=%d body=%s", rec.Code, rec.Body.String())
	}
	var workSet workSetDTO
	if err := json.Unmarshal(rec.Body.Bytes(), &workSet); err != nil {
		t.Fatal(err)
	}
	if len(workSet.Jobs) != 3 || len(workSet.Assignments) != 3 || workSet.AggregateState != "succeeded" {
		t.Fatalf("unexpected work set: %+v", workSet)
	}
	selected := map[string]bool{}
	for _, job := range workSet.Jobs {
		if job.WorkSetID != workSet.ID || job.State != domain.JobSucceeded || job.MissionID == "" {
			t.Fatalf("unexpected work set job: %+v", job)
		}
		selected[job.TargetRobot] = true
	}
	if len(selected) != 3 {
		t.Fatalf("selected devices=%v", selected)
	}
	rec = doJSON(t, srv, http.MethodGet, "/v1/work-sets", nil, nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("list work sets code=%d", rec.Code)
	}
	var workSets []workSetDTO
	if err := json.Unmarshal(rec.Body.Bytes(), &workSets); err != nil || len(workSets) != 1 {
		t.Fatalf("work sets=%+v err=%v", workSets, err)
	}
	rec = doJSON(t, srv, http.MethodGet, "/v1/work-sets/"+workSet.ID, nil, nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("get work set code=%d", rec.Code)
	}
	rec = doJSON(t, srv, http.MethodPost, "/v1/work-sets", workSetBody, map[string]string{
		"Idempotency-Key": "ws-api-1", "X-Tenant-ID": "default",
	})
	if rec.Code != http.StatusOK {
		t.Fatalf("replay work set code=%d body=%s", rec.Code, rec.Body.String())
	}
	var replayedSet workSetDTO
	if err := json.Unmarshal(rec.Body.Bytes(), &replayedSet); err != nil || replayedSet.ID != workSet.ID {
		t.Fatalf("work set replay=%+v err=%v", replayedSet, err)
	}
	rec = doJSON(t, srv, http.MethodGet, "/v1/assignments/"+workSet.Assignments[0].ID, nil, nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("get work set assignment code=%d", rec.Code)
	}

	rec = doJSON(t, srv, http.MethodGet, "/v1/openapi.json", nil, nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("openapi code=%d", rec.Code)
	}
	var doc map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &doc); err != nil {
		t.Fatal(err)
	}
	paths := doc["paths"].(map[string]any)
	for _, path := range []string{
		"/v1/devices", "/v1/devices/{id}", "/v1/devices/{id}/snapshots",
		"/v1/work-requests", "/v1/work-requests/{id}", "/v1/allocation/plan",
		"/v1/work-sets", "/v1/work-sets/{id}", "/v1/assignments/{id}",
	} {
		if _, ok := paths[path]; !ok {
			t.Fatalf("OpenAPI missing path %s", path)
		}
	}
	schemas := doc["components"].(map[string]any)["schemas"].(map[string]any)
	for _, name := range []string{
		"Device", "DeviceSnapshot", "CreateDeviceRequest", "WorkRequest",
		"CreateWorkRequestRequest", "AllocationRequest", "Candidate",
		"Assignment", "WorkSet", "CreateWorkSetRequest",
	} {
		if _, ok := schemas[name]; !ok {
			t.Fatalf("OpenAPI missing schema %s", name)
		}
	}
}

func cloneTestMap(in map[string]any) map[string]any {
	out := make(map[string]any, len(in))
	for k, v := range in {
		out[k] = v
	}
	return out
}

func TestEmptySlicesSerializeAsArrays(t *testing.T) {
	robots := []domain.Robot{}
	adapter := fake.New(robots)
	robotService := service.NewRobotService(adapter)
	registry := jobtype.NewRegistry()
	jobStore := store.NewMemoryJobStore()
	jobService := service.NewJobService(robotService, adapter, jobStore, registry, nil)
	deviceStore := store.NewMemoryDeviceStore()
	workRequestStore := store.NewMemoryWorkRequestStore()
	workSetStore := store.NewMemoryWorkSetStore()
	assignmentStore := store.NewMemoryAssignmentStore()
	deviceService := service.NewDeviceService(deviceStore)
	workRequestService := service.NewWorkRequestService(workRequestStore)
	allocationService := service.NewAllocationService(deviceStore, assignmentStore, jobStore)
	workSetService := service.NewWorkSetService(
		workSetStore, workRequestStore, assignmentStore, jobStore, deviceStore, jobService,
	)
	srv := NewServerWithOptions(robotService, jobService, Options{
		Devices:      deviceService,
		WorkRequests: workRequestService,
		WorkSets:     workSetService,
		Allocations:  allocationService,
	})
	for _, path := range []string{"/v1/devices", "/v1/work-sets"} {
		rec := doJSON(t, srv, http.MethodGet, path, nil, nil)
		if rec.Code != http.StatusOK || strings.TrimSpace(rec.Body.String()) != "[]" {
			t.Fatalf("%s code=%d body=%q", path, rec.Code, rec.Body.String())
		}
	}
}
