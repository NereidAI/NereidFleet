// Copyright (C) 2026 NereidAI
// SPDX-License-Identifier: Apache-2.0

// Package api exposes the fleet platform HTTP API using only the standard
// library. Handlers depend on services, never on connectivity adapters.
package api

import (
	"crypto/subtle"
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/nereidai/nereidfleet/internal/auth"
	"github.com/nereidai/nereidfleet/internal/domain"
	"github.com/nereidai/nereidfleet/internal/jobtype"
	"github.com/nereidai/nereidfleet/internal/port"
	"github.com/nereidai/nereidfleet/internal/service"
	"github.com/nereidai/nereidfleet/internal/store"
)

type Server struct {
	robots        *service.RobotService
	jobs          *service.JobService
	events        *service.EventService
	devices       *service.DeviceService
	workRequests  *service.WorkRequestService
	workSets      *service.WorkSetService
	allocations   *service.AllocationService
	internalToken string
	authCfg       auth.Config
	now           func() time.Time
	mux           *http.ServeMux
}

type Options struct {
	InternalToken string
	Events        *service.EventService
	Devices       *service.DeviceService
	WorkRequests  *service.WorkRequestService
	WorkSets      *service.WorkSetService
	Allocations   *service.AllocationService
	Auth          auth.Config
}

func NewServer(robots *service.RobotService, jobs *service.JobService) *Server {
	return NewServerWithOptions(robots, jobs, Options{})
}

func NewServerWithOptions(robots *service.RobotService, jobs *service.JobService, opts Options) *Server {
	s := &Server{
		robots:        robots,
		jobs:          jobs,
		events:        opts.Events,
		devices:       opts.Devices,
		workRequests:  opts.WorkRequests,
		workSets:      opts.WorkSets,
		allocations:   opts.Allocations,
		internalToken: opts.InternalToken,
		authCfg:       opts.Auth.Normalize(),
		now:           time.Now,
		mux:           http.NewServeMux(),
	}
	s.routes()
	return s
}

func (s *Server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if !s.authorized(r) {
		writeJSON(w, http.StatusUnauthorized, map[string]string{"error": "unauthorized"})
		return
	}
	s.mux.ServeHTTP(w, r)
}

// authorized enforces the product session in SSO mode ns. In local mode the
// break-glass administrator is implicit, so existing development flows and
// tests stay unchanged. Health, OpenAPI, auth routes, the configured NS
// callback path and machine-token internal routes carry their own access
// rules.
func (s *Server) authorized(r *http.Request) bool {
	if s.authCfg.Mode != auth.ModeNS {
		return true
	}
	path := r.URL.Path
	if path == "/healthz" || path == "/v1/openapi.json" ||
		path == s.authCfg.CallbackPath ||
		path == "/api/docs" || path == "/api/docs/" || strings.HasPrefix(path, "/api/docs/") ||
		strings.HasPrefix(path, "/v1/auth/") || strings.HasPrefix(path, "/internal/") {
		return true
	}
	if strings.HasPrefix(path, "/v1/") {
		_, ok := s.currentIdentity(r)
		return ok
	}
	return true
}

// endpoint is the single descriptor shared by route registration and the
// generated OpenAPI document, so the two cannot drift apart.
type endpoint struct {
	method               string
	pattern              string
	operationID          string
	summary              string
	tag                  string
	requestRef           string // component schema name for the request body, "" = none
	status               int    // success status code
	extraSuccessStatuses []int  // additional success status codes (e.g. idempotent replay)
	responseRef          string // component schema name for the success body, "" = untyped
	responseArray        bool
	errorStatuses        []int
	roles                []string // required suite roles; empty means any authenticated identity
	handler              http.HandlerFunc
}

func (s *Server) routes() {
	for _, ep := range s.endpoints() {
		handler := ep.handler
		isPublic := ep.pattern == "/v1/openapi.json" || ep.pattern == s.authCfg.CallbackPath
		if strings.HasPrefix(ep.pattern, "/v1/") &&
			!strings.HasPrefix(ep.pattern, "/v1/auth/") && !isPublic {
			handler = s.guard(ep, ep.handler)
		}
		s.mux.HandleFunc(ep.method+" "+ep.pattern, handler)
	}
	s.registerDocsRoutes()
}

// guard enforces the authenticated identity, role requirement, and same-origin
// check for browser cookie mutations in ns mode. Local mode is the implicit
// break-glass administrator, so existing development flows stay unchanged.
func (s *Server) guard(ep endpoint, next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		identity, ok := s.currentIdentity(r)
		if !ok {
			writeJSON(w, http.StatusUnauthorized, map[string]string{"error": "unauthorized"})
			return
		}
		if len(ep.roles) > 0 && !hasAnyRole(identity.Roles, ep.roles...) {
			writeJSON(w, http.StatusForbidden, map[string]string{"error": "forbidden"})
			return
		}
		if s.authCfg.Mode == auth.ModeNS && isMutatingMethod(r.Method) && !s.sameOriginRequest(r) {
			writeJSON(w, http.StatusForbidden, map[string]string{"error": "cross-origin request rejected"})
			return
		}
		next(w, r)
	}
}

func hasAnyRole(roles []string, required ...string) bool {
	for _, want := range required {
		for _, got := range roles {
			if strings.EqualFold(strings.TrimSpace(got), want) {
				return true
			}
		}
	}
	return false
}

func isMutatingMethod(method string) bool {
	switch method {
	case http.MethodGet, http.MethodHead, http.MethodOptions:
		return false
	default:
		return true
	}
}

// sameOriginRequest rejects mutating browser requests whose Origin header is
// present and disagrees with the request host. Non-browser clients without an
// Origin header remain allowed; SameSite=Lax still protects the cookie.
func (s *Server) sameOriginRequest(r *http.Request) bool {
	origin := strings.TrimSpace(r.Header.Get("Origin"))
	if origin == "" {
		return true
	}
	parsed, err := url.Parse(origin)
	if err != nil || parsed.Host == "" {
		return false
	}
	host := r.Host
	if forwarded := r.Header.Get("X-Forwarded-Host"); forwarded != "" {
		host = strings.TrimSpace(strings.Split(forwarded, ",")[0])
	}
	return strings.EqualFold(parsed.Host, host)
}

func (s *Server) endpoints() []endpoint {
	endpoints := []endpoint{
		{
			method: http.MethodGet, pattern: "/healthz", operationID: "health",
			summary: "Liveness probe", tag: "System",
			status: http.StatusOK, responseRef: "Health",
			handler: s.health,
		},
		{
			method: http.MethodGet, pattern: "/v1/robots", operationID: "listRobots",
			summary: "List registered robots", tag: "Robots",
			status: http.StatusOK, responseRef: "Robot", responseArray: true,
			handler: s.listRobots,
		},
		{
			method: http.MethodGet, pattern: "/v1/robots/{id}", operationID: "getRobot",
			summary: "Get one robot", tag: "Robots",
			status: http.StatusOK, responseRef: "Robot",
			errorStatuses: []int{http.StatusNotFound},
			handler:       s.getRobot,
		},
		{
			method: http.MethodGet, pattern: "/v1/robots/{id}/snapshot", operationID: "getRobotSnapshot",
			summary: "Get the latest connectivity snapshot of a robot", tag: "Robots",
			status: http.StatusOK, responseRef: "RobotSnapshot",
			errorStatuses: []int{http.StatusNotFound, http.StatusBadGateway},
			handler:       s.getSnapshot,
		},
		{
			method: http.MethodGet, pattern: "/v1/job-types", operationID: "listJobTypes",
			summary: "List registered JobTypes and their parameter schemas", tag: "Jobs",
			status: http.StatusOK, responseRef: "JobType", responseArray: true,
			handler: s.listJobTypes,
		},
		{
			method: http.MethodGet, pattern: "/v1/jobs", operationID: "listJobs",
			summary: "List jobs", tag: "Jobs",
			status: http.StatusOK, responseRef: "Job", responseArray: true,
			handler: s.listJobs,
		},
		{
			method: http.MethodPost, pattern: "/v1/jobs", operationID: "createJob",
			summary: "Create and dispatch a job; idempotent replay returns 200", tag: "Jobs",
			requestRef: "CreateJobRequest",
			status:     http.StatusCreated, extraSuccessStatuses: []int{http.StatusOK}, responseRef: "Job",
			errorStatuses: []int{
				http.StatusBadRequest, http.StatusForbidden,
				http.StatusNotFound, http.StatusConflict, http.StatusBadGateway,
			},
			roles:   []string{"operator", "admin"},
			handler: s.createJob,
		},
		{
			method: http.MethodGet, pattern: "/v1/jobs/{id}", operationID: "getJob",
			summary: "Get one job", tag: "Jobs",
			status: http.StatusOK, responseRef: "Job",
			errorStatuses: []int{http.StatusNotFound},
			handler:       s.getJob,
		},
		{
			method: http.MethodPost, pattern: "/v1/jobs/{id}/cancel", operationID: "cancelJob",
			summary: "Cancel a job", tag: "Jobs",
			status: http.StatusOK, responseRef: "Job",
			errorStatuses: []int{
				http.StatusNotFound, http.StatusForbidden, http.StatusConflict, http.StatusBadGateway,
			},
			roles:   []string{"operator", "admin"},
			handler: s.cancelJob,
		},
		{
			method: http.MethodGet, pattern: "/v1/devices", operationID: "listDevices",
			summary: "List authoritative fleet devices", tag: "Devices",
			status: http.StatusOK, responseRef: "Device", responseArray: true,
			handler: s.listDevices,
		},
		{
			method: http.MethodPost, pattern: "/v1/devices", operationID: "createDevice",
			summary: "Register a device", tag: "Devices",
			requestRef: "CreateDeviceRequest", status: http.StatusCreated, responseRef: "Device",
			errorStatuses: []int{http.StatusBadRequest, http.StatusForbidden, http.StatusConflict},
			roles:         []string{"admin"},
			handler:       s.createDevice,
		},
		{
			method: http.MethodGet, pattern: "/v1/devices/{id}", operationID: "getDevice",
			summary: "Get one device", tag: "Devices",
			status: http.StatusOK, responseRef: "Device",
			errorStatuses: []int{http.StatusNotFound},
			handler:       s.getDevice,
		},
		{
			method: http.MethodGet, pattern: "/v1/devices/{id}/snapshots", operationID: "listDeviceSnapshots",
			summary: "List device snapshots in observation order", tag: "Devices",
			status: http.StatusOK, responseRef: "DeviceSnapshot", responseArray: true,
			errorStatuses: []int{http.StatusNotFound},
			handler:       s.listDeviceSnapshots,
		},
		{
			method: http.MethodPost, pattern: "/v1/work-requests", operationID: "createWorkRequest",
			summary: "Create a generic work request; idempotent replay returns 200", tag: "Work",
			requestRef: "CreateWorkRequestRequest",
			status:     http.StatusCreated, extraSuccessStatuses: []int{http.StatusOK}, responseRef: "WorkRequest",
			errorStatuses: []int{http.StatusBadRequest, http.StatusForbidden, http.StatusConflict},
			roles:         []string{"operator", "admin"},
			handler:       s.createWorkRequest,
		},
		{
			method: http.MethodGet, pattern: "/v1/work-requests/{id}", operationID: "getWorkRequest",
			summary: "Get one work request", tag: "Work",
			status: http.StatusOK, responseRef: "WorkRequest",
			errorStatuses: []int{http.StatusNotFound},
			handler:       s.getWorkRequest,
		},
		{
			method: http.MethodPost, pattern: "/v1/allocation/plan", operationID: "planAllocation",
			summary: "Run deterministic allocation and persist the assignment", tag: "Allocation",
			requestRef: "AllocationRequest", status: http.StatusOK, responseRef: "Assignment",
			errorStatuses: []int{http.StatusBadRequest, http.StatusForbidden, http.StatusConflict},
			roles:         []string{"operator", "admin"},
			handler:       s.planAllocation,
		},
		{
			method: http.MethodPost, pattern: "/v1/work-sets", operationID: "createWorkSet",
			summary: "Allocate items and create a work set with jobs; replay returns 200", tag: "Work",
			requestRef: "CreateWorkSetRequest",
			status:     http.StatusCreated, extraSuccessStatuses: []int{http.StatusOK}, responseRef: "WorkSet",
			errorStatuses: []int{
				http.StatusBadRequest, http.StatusForbidden, http.StatusNotFound,
				http.StatusConflict, http.StatusBadGateway,
			},
			roles:   []string{"operator", "admin"},
			handler: s.createWorkSet,
		},
		{
			method: http.MethodGet, pattern: "/v1/work-sets", operationID: "listWorkSets",
			summary: "List work sets", tag: "Work",
			status: http.StatusOK, responseRef: "WorkSet", responseArray: true,
			handler: s.listWorkSets,
		},
		{
			method: http.MethodGet, pattern: "/v1/work-sets/{id}", operationID: "getWorkSet",
			summary: "Get one work set with assignments and jobs", tag: "Work",
			status: http.StatusOK, responseRef: "WorkSet",
			errorStatuses: []int{http.StatusNotFound},
			handler:       s.getWorkSet,
		},
		{
			method: http.MethodGet, pattern: "/v1/assignments/{id}", operationID: "getAssignment",
			summary: "Get one persisted allocation assignment", tag: "Allocation",
			status: http.StatusOK, responseRef: "Assignment",
			errorStatuses: []int{http.StatusNotFound},
			handler:       s.getAssignment,
		},
		{
			method: http.MethodGet, pattern: "/v1/openapi.json", operationID: "getOpenAPI",
			summary: "OpenAPI 3.1 document for this API", tag: "System",
			status:  http.StatusOK,
			handler: s.serveOpenAPI,
		},
		{
			method: http.MethodGet, pattern: "/v1/auth/login", operationID: "authLogin",
			summary: "Redirect the browser to the NereidSphere ticket entry", tag: "Auth",
			status:  http.StatusFound,
			handler: s.authLogin,
		},
		{
			method: http.MethodGet, pattern: s.authCfg.CallbackPath, operationID: "authNSCallback",
			summary: "NereidSphere ticket callback; sets the signed session cookie", tag: "Auth",
			status:        http.StatusFound,
			errorStatuses: []int{http.StatusBadRequest},
			handler:       s.authNSCallback,
		},
		{
			method: http.MethodGet, pattern: "/v1/auth/me", operationID: "authMe",
			summary: "Current session identity", tag: "Auth",
			status: http.StatusOK, responseRef: "AuthIdentity",
			errorStatuses: []int{http.StatusUnauthorized},
			handler:       s.authMe,
		},
		{
			method: http.MethodGet, pattern: "/v1/auth/logout", operationID: "authLogout",
			summary: "Clear the local session and redirect to NereidSphere logout", tag: "Auth",
			status:  http.StatusFound,
			handler: s.authLogout,
		},
	}
	if s.internalToken != "" {
		endpoints = append(endpoints, endpoint{
			method: http.MethodPost, pattern: "/internal/v1/sweep", operationID: "sweepTimeouts",
			summary: "Transition expired jobs to TIMEOUT; machine bearer token required", tag: "Internal",
			status: http.StatusOK, responseRef: "SweepResult",
			errorStatuses: []int{http.StatusUnauthorized, http.StatusForbidden},
			handler:       s.sweepTimeouts,
		})
		endpoints = append(endpoints, endpoint{
			method: http.MethodPost, pattern: "/internal/v1/reconcile", operationID: "reconcileJob",
			summary: "Apply a goal status to one job; machine bearer token required", tag: "Internal",
			requestRef: "ReconcileRequest", status: http.StatusOK, responseRef: "Job",
			errorStatuses: []int{
				http.StatusBadRequest, http.StatusUnauthorized, http.StatusForbidden,
				http.StatusNotFound, http.StatusConflict,
			},
			handler: s.reconcileJob,
		})
		if s.events != nil {
			endpoints = append(endpoints, endpoint{
				method: http.MethodPost, pattern: "/internal/v1/events", operationID: "ingestEvent",
				summary: "Ingest a normalized nereid.event/v1 envelope; machine bearer token required", tag: "Internal",
				requestRef: "IngestEvent", status: http.StatusOK, responseRef: "Job",
				errorStatuses: []int{
					http.StatusBadRequest, http.StatusUnauthorized, http.StatusForbidden,
					http.StatusNotFound, http.StatusConflict,
				},
				handler: s.ingestEvent,
			})
		}
	}
	return endpoints
}

type robotDTO struct {
	ID           string                     `json:"id"`
	Name         string                     `json:"name"`
	Class        domain.RobotClass          `json:"class"`
	Capabilities []domain.CapabilityProfile `json:"capabilities"`
	LinkDeviceID string                     `json:"link_device_id"`
}

type snapshotDTO struct {
	LinkDeviceID   string `json:"link_device_id"`
	Online         bool   `json:"online"`
	BatteryPercent int32  `json:"battery_percent"`
	State          string `json:"state"`
	Mode           int32  `json:"mode"`
}

type jobDTO struct {
	ID                string            `json:"id"`
	TenantID          string            `json:"tenant_id,omitempty"`
	Type              string            `json:"type"`
	State             domain.JobState   `json:"state"`
	TargetRobot       string            `json:"target_robot"`
	Params            map[string]any    `json:"params,omitempty"`
	LinkCommandID     string            `json:"link_command_id,omitempty"`
	WorkRequestID     string            `json:"work_request_id,omitempty"`
	WorkSetID         string            `json:"work_set_id,omitempty"`
	MissionID         string            `json:"mission_id,omitempty"`
	MissionHash       string            `json:"mission_hash,omitempty"`
	Attempt           int               `json:"attempt,omitempty"`
	MaxAttempts       int               `json:"max_attempts,omitempty"`
	ResultCode        string            `json:"result_code,omitempty"`
	ResultDetail      string            `json:"result_detail,omitempty"`
	Correlation       map[string]string `json:"correlation,omitempty"`
	IdempotencyKey    string            `json:"idempotency_key,omitempty"`
	CancelRequestedAt *time.Time        `json:"cancel_requested_at,omitempty"`
	CancelCommandID   string            `json:"cancel_command_id,omitempty"`
	DeadlineAt        *time.Time        `json:"deadline_at,omitempty"`
	AssignedAt        *time.Time        `json:"assigned_at,omitempty"`
	CreatedAt         time.Time         `json:"created_at"`
	UpdatedAt         time.Time         `json:"updated_at"`
}

type jobTypeDTO struct {
	Name           string         `json:"name"`
	Description    string         `json:"description,omitempty"`
	RequireProfile string         `json:"require_profile,omitempty"`
	Schema         map[string]any `json:"schema,omitempty"`
}

type createJobRequest struct {
	TenantID       string         `json:"tenant_id,omitempty"`
	IdempotencyKey string         `json:"idempotency_key,omitempty"`
	Type           string         `json:"type"`
	RobotID        string         `json:"robot_id"`
	Params         map[string]any `json:"params"`
	SessionID      string         `json:"session_id,omitempty"`
	RunID          string         `json:"run_id,omitempty"`
	WorkRequestID  string         `json:"work_request_id,omitempty"`
	WorkSetID      string         `json:"work_set_id,omitempty"`
	MissionID      string         `json:"mission_id,omitempty"`
	MissionHash    string         `json:"mission_hash,omitempty"`
	PlanID         string         `json:"plan_id,omitempty"`
	MaxAttempts    int            `json:"max_attempts,omitempty"`
	DeadlineAt     *time.Time     `json:"deadline_at,omitempty"`
}

type geoPointDTO struct {
	Latitude  float64 `json:"latitude"`
	Longitude float64 `json:"longitude"`
}

type poseDTO struct {
	X     float64 `json:"x"`
	Y     float64 `json:"y"`
	Theta float64 `json:"theta"`
	Frame string  `json:"frame,omitempty"`
}

func toGeoPointDTO(point *domain.GeoPoint) *geoPointDTO {
	if point == nil {
		return nil
	}
	return &geoPointDTO{Latitude: point.Latitude, Longitude: point.Longitude}
}

func fromGeoPointDTO(point *geoPointDTO) *domain.GeoPoint {
	if point == nil {
		return nil
	}
	return &domain.GeoPoint{Latitude: point.Latitude, Longitude: point.Longitude}
}

func toPoseDTO(pose *domain.Pose) *poseDTO {
	if pose == nil {
		return nil
	}
	return &poseDTO{X: pose.X, Y: pose.Y, Theta: pose.Theta, Frame: pose.Frame}
}

func fromPoseDTO(pose *poseDTO) *domain.Pose {
	if pose == nil {
		return nil
	}
	return &domain.Pose{X: pose.X, Y: pose.Y, Theta: pose.Theta, Frame: pose.Frame}
}

type deviceCapabilityDTO struct {
	ID         string         `json:"id"`
	Kind       string         `json:"kind"`
	AdapterRef string         `json:"adapter_ref,omitempty"`
	Details    map[string]any `json:"details,omitempty"`
	UpdatedAt  time.Time      `json:"updated_at"`
}

type deviceDTO struct {
	ID                 string                     `json:"id"`
	TenantID           string                     `json:"tenant_id,omitempty"`
	LinkDeviceID       string                     `json:"link_device_id"`
	Name               string                     `json:"name"`
	Class              domain.RobotClass          `json:"class"`
	Enabled            bool                       `json:"enabled"`
	Zone               string                     `json:"zone,omitempty"`
	Location           *geoPointDTO               `json:"location,omitempty"`
	CapabilityProfiles []domain.CapabilityProfile `json:"capability_profiles"`
	Capabilities       []deviceCapabilityDTO      `json:"capabilities"`
	HealthReady        *bool                      `json:"health_ready,omitempty"`
	AvailableFrom      *time.Time                 `json:"available_from,omitempty"`
	AvailableUntil     *time.Time                 `json:"available_until,omitempty"`
	Online             bool                       `json:"online"`
	BatteryPct         int                        `json:"battery_pct"`
	LastState          string                     `json:"last_state,omitempty"`
	LastSnapshotAt     *time.Time                 `json:"last_snapshot_at,omitempty"`
	Metadata           map[string]string          `json:"metadata,omitempty"`
	CreatedAt          time.Time                  `json:"created_at"`
	UpdatedAt          time.Time                  `json:"updated_at"`
}

type createDeviceRequest struct {
	ID                 string                     `json:"id"`
	TenantID           string                     `json:"tenant_id,omitempty"`
	LinkDeviceID       string                     `json:"link_device_id"`
	Name               string                     `json:"name"`
	Class              domain.RobotClass          `json:"class"`
	Enabled            bool                       `json:"enabled"`
	Zone               string                     `json:"zone,omitempty"`
	Location           *geoPointDTO               `json:"location,omitempty"`
	CapabilityProfiles []domain.CapabilityProfile `json:"capability_profiles"`
	Capabilities       []deviceCapabilityDTO      `json:"capabilities"`
	HealthReady        *bool                      `json:"health_ready,omitempty"`
	AvailableFrom      *time.Time                 `json:"available_from,omitempty"`
	AvailableUntil     *time.Time                 `json:"available_until,omitempty"`
	Online             bool                       `json:"online"`
	BatteryPct         int                        `json:"battery_pct"`
	LastState          string                     `json:"last_state,omitempty"`
	LastSnapshotAt     *time.Time                 `json:"last_snapshot_at,omitempty"`
	Metadata           map[string]string          `json:"metadata,omitempty"`
}

type deviceSnapshotDTO struct {
	DeviceID   string         `json:"device_id"`
	Online     bool           `json:"online"`
	BatteryPct int            `json:"battery_pct"`
	State      string         `json:"state"`
	Charging   bool           `json:"charging"`
	Pose       *poseDTO       `json:"pose,omitempty"`
	Location   *geoPointDTO   `json:"location,omitempty"`
	Telemetry  map[string]any `json:"telemetry,omitempty"`
	ObservedAt time.Time      `json:"observed_at"`
	ReceivedAt time.Time      `json:"received_at"`
}

type allocationRequestDTO struct {
	TenantID               string                     `json:"tenant_id,omitempty"`
	WorkRequestID          string                     `json:"work_request_id,omitempty"`
	WorkSetID              string                     `json:"work_set_id,omitempty"`
	JobID                  string                     `json:"job_id,omitempty"`
	AssignmentID           string                     `json:"assignment_id,omitempty"`
	RequiredCapabilities   []string                   `json:"required_capabilities,omitempty"`
	RequiredProfiles       []domain.CapabilityProfile `json:"required_profiles,omitempty"`
	Zone                   string                     `json:"zone,omitempty"`
	TargetLocation         *geoPointDTO               `json:"target_location,omitempty"`
	TargetPose             *poseDTO                   `json:"target_pose,omitempty"`
	MinBatteryPct          int                        `json:"min_battery_pct,omitempty"`
	ChargingOverride       bool                       `json:"charging_override,omitempty"`
	MaxSnapshotAgeSeconds  *int                       `json:"max_snapshot_age_seconds,omitempty"`
	RequireHealthy         bool                       `json:"require_healthy,omitempty"`
	AllowConcurrent        bool                       `json:"allow_concurrent,omitempty"`
	MaxActiveJobsPerDevice int                        `json:"max_active_jobs_per_device,omitempty"`
	WindowStart            *time.Time                 `json:"window_start,omitempty"`
	WindowEnd              *time.Time                 `json:"window_end,omitempty"`
}

func toAllocationRequest(dto allocationRequestDTO) domain.AllocationRequest {
	out := domain.AllocationRequest{
		TenantID:               dto.TenantID,
		WorkRequestID:          dto.WorkRequestID,
		WorkSetID:              dto.WorkSetID,
		JobID:                  dto.JobID,
		AssignmentID:           dto.AssignmentID,
		RequiredCapabilities:   append([]string(nil), dto.RequiredCapabilities...),
		RequiredProfiles:       append([]domain.CapabilityProfile(nil), dto.RequiredProfiles...),
		Zone:                   dto.Zone,
		TargetLocation:         fromGeoPointDTO(dto.TargetLocation),
		TargetPose:             fromPoseDTO(dto.TargetPose),
		MinBatteryPct:          dto.MinBatteryPct,
		ChargingOverride:       dto.ChargingOverride,
		RequireHealthy:         dto.RequireHealthy,
		AllowConcurrent:        dto.AllowConcurrent,
		MaxActiveJobsPerDevice: dto.MaxActiveJobsPerDevice,
		WindowStart:            dto.WindowStart,
		WindowEnd:              dto.WindowEnd,
	}
	if dto.MaxSnapshotAgeSeconds != nil {
		out.MaxSnapshotAge = time.Duration(*dto.MaxSnapshotAgeSeconds) * time.Second
	}
	return out
}

func toAllocationRequestDTO(in domain.AllocationRequest) allocationRequestDTO {
	out := allocationRequestDTO{
		TenantID:               in.TenantID,
		WorkRequestID:          in.WorkRequestID,
		WorkSetID:              in.WorkSetID,
		JobID:                  in.JobID,
		AssignmentID:           in.AssignmentID,
		RequiredCapabilities:   append([]string(nil), in.RequiredCapabilities...),
		RequiredProfiles:       append([]domain.CapabilityProfile(nil), in.RequiredProfiles...),
		Zone:                   in.Zone,
		TargetLocation:         toGeoPointDTO(in.TargetLocation),
		TargetPose:             toPoseDTO(in.TargetPose),
		MinBatteryPct:          in.MinBatteryPct,
		ChargingOverride:       in.ChargingOverride,
		RequireHealthy:         in.RequireHealthy,
		AllowConcurrent:        in.AllowConcurrent,
		MaxActiveJobsPerDevice: in.MaxActiveJobsPerDevice,
		WindowStart:            in.WindowStart,
		WindowEnd:              in.WindowEnd,
	}
	if out.RequiredCapabilities == nil {
		out.RequiredCapabilities = []string{}
	}
	if out.RequiredProfiles == nil {
		out.RequiredProfiles = []domain.CapabilityProfile{}
	}
	if in.MaxSnapshotAge > 0 {
		seconds := int(in.MaxSnapshotAge / time.Second)
		out.MaxSnapshotAgeSeconds = &seconds
	}
	return out
}

type candidateMetricsDTO struct {
	SnapshotAgeSeconds      float64  `json:"snapshot_age_seconds"`
	BatteryPct              int      `json:"battery_pct"`
	BatteryHeadroomPct      int      `json:"battery_headroom_pct"`
	RequiredCapabilityCount int      `json:"required_capability_count"`
	MatchedCapabilityCount  int      `json:"matched_capability_count"`
	MissingCapabilities     []string `json:"missing_capabilities"`
	ActiveJobCount          int      `json:"active_job_count"`
	CapabilityScore         float64  `json:"capability_score"`
	BatteryScore            float64  `json:"battery_score"`
	LoadScore               float64  `json:"load_score"`
	FreshnessScore          float64  `json:"freshness_score"`
	ProximityScore          float64  `json:"proximity_score"`
	DistanceM               *float64 `json:"distance_m,omitempty"`
	Score                   float64  `json:"score"`
}

type candidateDTO struct {
	DeviceID      string              `json:"device_id"`
	Accepted      bool                `json:"accepted"`
	Score         float64             `json:"score"`
	Metrics       candidateMetricsDTO `json:"metrics"`
	RejectReasons []string            `json:"reject_reasons"`
}

type assignmentDTO struct {
	ID               string               `json:"id"`
	TenantID         string               `json:"tenant_id,omitempty"`
	WorkSetID        string               `json:"work_set_id,omitempty"`
	WorkRequestID    string               `json:"work_request_id,omitempty"`
	JobID            string               `json:"job_id,omitempty"`
	AllocatorVersion string               `json:"allocator_version"`
	SelectedDeviceID string               `json:"selected_device_id,omitempty"`
	Candidates       []candidateDTO       `json:"candidates"`
	Constraints      allocationRequestDTO `json:"constraints"`
	CreatedAt        time.Time            `json:"created_at"`
}

type workRequestDTO struct {
	ID             string               `json:"id"`
	TenantID       string               `json:"tenant_id,omitempty"`
	ApplicationID  string               `json:"application_id,omitempty"`
	IdempotencyKey string               `json:"idempotency_key,omitempty"`
	Correlation    map[string]string    `json:"correlation"`
	IntentSummary  string               `json:"intent_summary"`
	Desired        map[string]any       `json:"desired"`
	Constraints    allocationRequestDTO `json:"constraints"`
	Status         string               `json:"status"`
	CreatedAt      time.Time            `json:"created_at"`
	UpdatedAt      time.Time            `json:"updated_at"`
}

type createWorkRequestRequest struct {
	TenantID       string               `json:"tenant_id,omitempty"`
	ApplicationID  string               `json:"application_id,omitempty"`
	IdempotencyKey string               `json:"idempotency_key,omitempty"`
	IntentSummary  string               `json:"intent_summary"`
	Status         string               `json:"status,omitempty"`
	Correlation    map[string]string    `json:"correlation,omitempty"`
	Desired        map[string]any       `json:"desired,omitempty"`
	Constraints    allocationRequestDTO `json:"constraints"`
}

type createWorkSetItemRequest struct {
	Sequence    int                  `json:"sequence"`
	JobType     string               `json:"job_type"`
	Params      map[string]any       `json:"params,omitempty"`
	MissionID   string               `json:"mission_id,omitempty"`
	MissionHash string               `json:"mission_hash,omitempty"`
	PlanID      string               `json:"plan_id,omitempty"`
	MaxAttempts int                  `json:"max_attempts,omitempty"`
	DeadlineAt  *time.Time           `json:"deadline_at,omitempty"`
	Allocation  allocationRequestDTO `json:"allocation"`
}

type createWorkSetRequest struct {
	TenantID       string                     `json:"tenant_id,omitempty"`
	WorkRequestID  string                     `json:"work_request_id,omitempty"`
	Name           string                     `json:"name"`
	Objective      map[string]any             `json:"objective,omitempty"`
	Correlation    map[string]string          `json:"correlation,omitempty"`
	IdempotencyKey string                     `json:"idempotency_key,omitempty"`
	Items          []createWorkSetItemRequest `json:"items"`
}

type workSetDTO struct {
	ID               string            `json:"id"`
	TenantID         string            `json:"tenant_id,omitempty"`
	WorkRequestID    string            `json:"work_request_id,omitempty"`
	Name             string            `json:"name"`
	Objective        map[string]any    `json:"objective"`
	Correlation      map[string]string `json:"correlation"`
	AggregateState   string            `json:"aggregate_state"`
	ReplanningEpoch  int               `json:"replanning_epoch"`
	AllocatorVersion string            `json:"allocator_version"`
	IdempotencyKey   string            `json:"idempotency_key,omitempty"`
	Assignments      []assignmentDTO   `json:"assignments"`
	Jobs             []jobDTO          `json:"jobs"`
	CreatedAt        time.Time         `json:"created_at"`
	UpdatedAt        time.Time         `json:"updated_at"`
}

func toDeviceDTO(device *domain.Device) deviceDTO {
	capabilities := make([]deviceCapabilityDTO, 0, len(device.Capabilities))
	for _, capability := range device.Capabilities {
		capabilities = append(capabilities, deviceCapabilityDTO{
			ID:         capability.ID,
			Kind:       capability.Kind,
			AdapterRef: capability.AdapterRef,
			Details:    capability.Details,
			UpdatedAt:  capability.UpdatedAt,
		})
	}
	profiles := append([]domain.CapabilityProfile(nil), device.CapabilityProfiles...)
	if profiles == nil {
		profiles = []domain.CapabilityProfile{}
	}
	return deviceDTO{
		ID:                 device.ID,
		TenantID:           device.TenantID,
		LinkDeviceID:       device.LinkDeviceID,
		Name:               device.Name,
		Class:              device.Class,
		Enabled:            device.Enabled,
		Zone:               device.Zone,
		Location:           toGeoPointDTO(device.Location),
		CapabilityProfiles: profiles,
		Capabilities:       capabilities,
		HealthReady:        device.HealthReady,
		AvailableFrom:      device.AvailableFrom,
		AvailableUntil:     device.AvailableUntil,
		Online:             device.Online,
		BatteryPct:         device.BatteryPct,
		LastState:          device.LastState,
		LastSnapshotAt:     device.LastSnapshotAt,
		Metadata:           device.Metadata,
		CreatedAt:          device.CreatedAt,
		UpdatedAt:          device.UpdatedAt,
	}
}

func fromCreateDeviceRequest(req createDeviceRequest) *domain.Device {
	capabilities := make([]domain.DeviceCapability, 0, len(req.Capabilities))
	for _, capability := range req.Capabilities {
		capabilities = append(capabilities, domain.DeviceCapability{
			ID:         capability.ID,
			Kind:       capability.Kind,
			AdapterRef: capability.AdapterRef,
			Details:    capability.Details,
			UpdatedAt:  capability.UpdatedAt,
		})
	}
	return &domain.Device{
		ID:                 req.ID,
		TenantID:           req.TenantID,
		LinkDeviceID:       req.LinkDeviceID,
		Name:               req.Name,
		Class:              req.Class,
		Enabled:            req.Enabled,
		Zone:               req.Zone,
		Location:           fromGeoPointDTO(req.Location),
		CapabilityProfiles: append([]domain.CapabilityProfile(nil), req.CapabilityProfiles...),
		Capabilities:       capabilities,
		HealthReady:        req.HealthReady,
		AvailableFrom:      req.AvailableFrom,
		AvailableUntil:     req.AvailableUntil,
		Online:             req.Online,
		BatteryPct:         req.BatteryPct,
		LastState:          req.LastState,
		LastSnapshotAt:     req.LastSnapshotAt,
		Metadata:           req.Metadata,
	}
}

func toDeviceSnapshotDTO(snapshot *domain.DeviceSnapshot) deviceSnapshotDTO {
	return deviceSnapshotDTO{
		DeviceID:   snapshot.DeviceID,
		Online:     snapshot.Online,
		BatteryPct: snapshot.BatteryPct,
		State:      snapshot.State,
		Charging:   snapshot.Charging,
		Pose:       toPoseDTO(snapshot.Pose),
		Location:   toGeoPointDTO(snapshot.Location),
		Telemetry:  snapshot.Telemetry,
		ObservedAt: snapshot.ObservedAt,
		ReceivedAt: snapshot.ReceivedAt,
	}
}

func toCandidateDTO(candidate domain.Candidate) candidateDTO {
	missing := append([]string(nil), candidate.Metrics.MissingCapabilities...)
	if missing == nil {
		missing = []string{}
	}
	reasons := append([]string(nil), candidate.RejectReasons...)
	if reasons == nil {
		reasons = []string{}
	}
	return candidateDTO{
		DeviceID: candidate.DeviceID,
		Accepted: candidate.Accepted,
		Score:    candidate.Score,
		Metrics: candidateMetricsDTO{
			SnapshotAgeSeconds:      candidate.Metrics.SnapshotAgeSeconds,
			BatteryPct:              candidate.Metrics.BatteryPct,
			BatteryHeadroomPct:      candidate.Metrics.BatteryHeadroomPct,
			RequiredCapabilityCount: candidate.Metrics.RequiredCapabilityCount,
			MatchedCapabilityCount:  candidate.Metrics.MatchedCapabilityCount,
			MissingCapabilities:     missing,
			ActiveJobCount:          candidate.Metrics.ActiveJobCount,
			CapabilityScore:         candidate.Metrics.CapabilityScore,
			BatteryScore:            candidate.Metrics.BatteryScore,
			LoadScore:               candidate.Metrics.LoadScore,
			FreshnessScore:          candidate.Metrics.FreshnessScore,
			ProximityScore:          candidate.Metrics.ProximityScore,
			DistanceM:               candidate.Metrics.DistanceM,
			Score:                   candidate.Metrics.Score,
		},
		RejectReasons: reasons,
	}
}

func toAssignmentDTO(assignment *domain.Assignment) assignmentDTO {
	candidates := make([]candidateDTO, 0, len(assignment.Candidates))
	for _, candidate := range assignment.Candidates {
		candidates = append(candidates, toCandidateDTO(candidate))
	}
	return assignmentDTO{
		ID:               assignment.ID,
		TenantID:         assignment.TenantID,
		WorkSetID:        assignment.WorkSetID,
		WorkRequestID:    assignment.WorkRequestID,
		JobID:            assignment.JobID,
		AllocatorVersion: assignment.AllocatorVersion,
		SelectedDeviceID: assignment.SelectedDeviceID,
		Candidates:       candidates,
		Constraints:      toAllocationRequestDTO(assignment.Constraints),
		CreatedAt:        assignment.CreatedAt,
	}
}

func toWorkRequestDTO(request *domain.WorkRequest) workRequestDTO {
	correlation := request.Correlation
	if correlation == nil {
		correlation = map[string]string{}
	}
	desired := request.Desired
	if desired == nil {
		desired = map[string]any{}
	}
	return workRequestDTO{
		ID:             request.ID,
		TenantID:       request.TenantID,
		ApplicationID:  request.ApplicationID,
		IdempotencyKey: request.IdempotencyKey,
		Correlation:    correlation,
		IntentSummary:  request.IntentSummary,
		Desired:        desired,
		Constraints:    toAllocationRequestDTO(request.Constraints),
		Status:         request.Status,
		CreatedAt:      request.CreatedAt,
		UpdatedAt:      request.UpdatedAt,
	}
}

func toWorkSetDTO(result *service.WorkSetResult) workSetDTO {
	objective := result.WorkSet.Objective
	if objective == nil {
		objective = map[string]any{}
	}
	correlation := result.WorkSet.Correlation
	if correlation == nil {
		correlation = map[string]string{}
	}
	assignments := make([]assignmentDTO, 0, len(result.Assignments))
	for _, assignment := range result.Assignments {
		assignments = append(assignments, toAssignmentDTO(assignment))
	}
	jobs := make([]jobDTO, 0, len(result.Jobs))
	for _, job := range result.Jobs {
		jobs = append(jobs, toJobDTO(job))
	}
	return workSetDTO{
		ID:               result.WorkSet.ID,
		TenantID:         result.WorkSet.TenantID,
		WorkRequestID:    result.WorkSet.WorkRequestID,
		Name:             result.WorkSet.Name,
		Objective:        objective,
		Correlation:      correlation,
		AggregateState:   result.WorkSet.AggregateState,
		ReplanningEpoch:  result.WorkSet.ReplanningEpoch,
		AllocatorVersion: result.WorkSet.AllocatorVersion,
		IdempotencyKey:   result.WorkSet.IdempotencyKey,
		Assignments:      assignments,
		Jobs:             jobs,
		CreatedAt:        result.WorkSet.CreatedAt,
		UpdatedAt:        result.WorkSet.UpdatedAt,
	}
}

func toRobotDTO(r domain.Robot) robotDTO {
	return robotDTO{
		ID:           r.ID,
		Name:         r.Name,
		Class:        r.Class,
		Capabilities: r.Capabilities,
		LinkDeviceID: r.LinkDeviceID,
	}
}

func toJobDTO(j *domain.Job) jobDTO {
	return jobDTO{
		ID:                j.ID,
		TenantID:          j.TenantID,
		Type:              j.Type,
		State:             j.State,
		TargetRobot:       j.TargetRobot,
		Params:            j.Params,
		LinkCommandID:     j.LinkCommandID,
		WorkRequestID:     j.WorkRequestID,
		WorkSetID:         j.WorkSetID,
		MissionID:         j.MissionID,
		MissionHash:       j.MissionHash,
		Attempt:           j.Attempt,
		MaxAttempts:       j.MaxAttempts,
		ResultCode:        j.ResultCode,
		ResultDetail:      j.ResultDetail,
		Correlation:       j.Correlation,
		IdempotencyKey:    j.IdempotencyKey,
		CancelRequestedAt: j.CancelRequestedAt,
		CancelCommandID:   j.CancelCommandID,
		DeadlineAt:        j.DeadlineAt,
		AssignedAt:        j.AssignedAt,
		CreatedAt:         j.CreatedAt,
		UpdatedAt:         j.UpdatedAt,
	}
}

func toJobTypeDTO(t jobtype.JobType) jobTypeDTO {
	return jobTypeDTO{
		Name:           t.Name,
		Description:    t.Description,
		RequireProfile: t.RequireProfile,
		Schema:         t.Schema,
	}
}

func (s *Server) health(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
}

func (s *Server) listRobots(w http.ResponseWriter, r *http.Request) {
	robots, err := s.robots.ListRobots(r.Context())
	if err != nil {
		writeError(w, err)
		return
	}
	out := make([]robotDTO, 0, len(robots))
	for _, robot := range robots {
		out = append(out, toRobotDTO(robot))
	}
	writeJSON(w, http.StatusOK, out)
}

func (s *Server) getRobot(w http.ResponseWriter, r *http.Request) {
	robot, err := s.robots.GetRobot(r.Context(), r.PathValue("id"))
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, toRobotDTO(robot))
}

func (s *Server) getSnapshot(w http.ResponseWriter, r *http.Request) {
	snap, err := s.robots.GetSnapshot(r.Context(), r.PathValue("id"))
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, snapshotDTO{
		LinkDeviceID:   snap.LinkDeviceID,
		Online:         snap.Online,
		BatteryPercent: snap.BatteryPct,
		State:          snap.State,
		Mode:           snap.Mode,
	})
}

func (s *Server) listJobTypes(w http.ResponseWriter, r *http.Request) {
	types := s.jobs.ListTypes()
	out := make([]jobTypeDTO, 0, len(types))
	for _, t := range types {
		out = append(out, toJobTypeDTO(t))
	}
	writeJSON(w, http.StatusOK, out)
}

func (s *Server) listJobs(w http.ResponseWriter, r *http.Request) {
	jobs, err := s.jobs.List(r.Context())
	if err != nil {
		writeError(w, err)
		return
	}
	out := make([]jobDTO, 0, len(jobs))
	for _, job := range jobs {
		out = append(out, toJobDTO(job))
	}
	writeJSON(w, http.StatusOK, out)
}

func (s *Server) getJob(w http.ResponseWriter, r *http.Request) {
	job, err := s.jobs.Get(r.Context(), r.PathValue("id"))
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, toJobDTO(job))
}

func (s *Server) createJob(w http.ResponseWriter, r *http.Request) {
	var req createJobRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid JSON body"})
		return
	}
	tenantID := r.Header.Get("X-Tenant-ID")
	if tenantID == "" {
		tenantID = req.TenantID
	}
	idempotencyKey := r.Header.Get("Idempotency-Key")
	if idempotencyKey == "" {
		idempotencyKey = req.IdempotencyKey
	}
	job, created, err := s.jobs.CreateIdempotent(r.Context(), service.CreateJobInput{
		TenantID:       tenantID,
		IdempotencyKey: idempotencyKey,
		Type:           req.Type,
		RobotID:        req.RobotID,
		Params:         req.Params,
		SessionID:      req.SessionID,
		RunID:          req.RunID,
		WorkRequestID:  req.WorkRequestID,
		WorkSetID:      req.WorkSetID,
		MissionID:      req.MissionID,
		MissionHash:    req.MissionHash,
		PlanID:         req.PlanID,
		MaxAttempts:    req.MaxAttempts,
		DeadlineAt:     req.DeadlineAt,
	})
	if err != nil {
		writeError(w, err)
		return
	}
	status := http.StatusOK
	if created {
		status = http.StatusCreated
	}
	writeJSON(w, status, toJobDTO(job))
}

func (s *Server) cancelJob(w http.ResponseWriter, r *http.Request) {
	job, err := s.jobs.Cancel(r.Context(), r.PathValue("id"))
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, toJobDTO(job))
}

func serviceUnavailable(w http.ResponseWriter) {
	writeJSON(w, http.StatusServiceUnavailable, map[string]string{"error": "service unavailable"})
}

func (s *Server) listDevices(w http.ResponseWriter, r *http.Request) {
	if s.devices == nil {
		serviceUnavailable(w)
		return
	}
	devices, err := s.devices.List(r.Context())
	if err != nil {
		writeError(w, err)
		return
	}
	out := make([]deviceDTO, 0, len(devices))
	for _, device := range devices {
		out = append(out, toDeviceDTO(device))
	}
	writeJSON(w, http.StatusOK, out)
}

func (s *Server) createDevice(w http.ResponseWriter, r *http.Request) {
	if s.devices == nil {
		serviceUnavailable(w)
		return
	}
	var req createDeviceRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid JSON body"})
		return
	}
	device, err := s.devices.Create(r.Context(), fromCreateDeviceRequest(req))
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, toDeviceDTO(device))
}

func (s *Server) getDevice(w http.ResponseWriter, r *http.Request) {
	if s.devices == nil {
		serviceUnavailable(w)
		return
	}
	device, err := s.devices.Get(r.Context(), r.PathValue("id"))
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, toDeviceDTO(device))
}

func (s *Server) listDeviceSnapshots(w http.ResponseWriter, r *http.Request) {
	if s.devices == nil {
		serviceUnavailable(w)
		return
	}
	snapshots, err := s.devices.ListSnapshots(r.Context(), r.PathValue("id"))
	if err != nil {
		writeError(w, err)
		return
	}
	out := make([]deviceSnapshotDTO, 0, len(snapshots))
	for _, snapshot := range snapshots {
		out = append(out, toDeviceSnapshotDTO(snapshot))
	}
	writeJSON(w, http.StatusOK, out)
}

func (s *Server) createWorkRequest(w http.ResponseWriter, r *http.Request) {
	if s.workRequests == nil {
		serviceUnavailable(w)
		return
	}
	var req createWorkRequestRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid JSON body"})
		return
	}
	tenantID := r.Header.Get("X-Tenant-ID")
	if tenantID == "" {
		tenantID = req.TenantID
	}
	idempotencyKey := r.Header.Get("Idempotency-Key")
	if idempotencyKey == "" {
		idempotencyKey = req.IdempotencyKey
	}
	request, created, err := s.workRequests.Create(r.Context(), service.CreateWorkRequestInput{
		TenantID:       tenantID,
		ApplicationID:  req.ApplicationID,
		IdempotencyKey: idempotencyKey,
		IntentSummary:  req.IntentSummary,
		Status:         req.Status,
		Correlation:    req.Correlation,
		Desired:        req.Desired,
		Constraints:    toAllocationRequest(req.Constraints),
	})
	if err != nil {
		writeError(w, err)
		return
	}
	status := http.StatusOK
	if created {
		status = http.StatusCreated
	}
	writeJSON(w, status, toWorkRequestDTO(request))
}

func (s *Server) getWorkRequest(w http.ResponseWriter, r *http.Request) {
	if s.workRequests == nil {
		serviceUnavailable(w)
		return
	}
	request, err := s.workRequests.Get(r.Context(), r.PathValue("id"))
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, toWorkRequestDTO(request))
}

func (s *Server) planAllocation(w http.ResponseWriter, r *http.Request) {
	if s.allocations == nil {
		serviceUnavailable(w)
		return
	}
	var req allocationRequestDTO
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid JSON body"})
		return
	}
	tenantID := r.Header.Get("X-Tenant-ID")
	if tenantID == "" {
		tenantID = req.TenantID
	}
	allocationReq := toAllocationRequest(req)
	allocationReq.TenantID = tenantID
	plan, err := s.allocations.Plan(r.Context(), allocationReq)
	if err != nil {
		if plan != nil && errors.Is(err, domain.ErrNoEligibleDevice) {
			writeJSON(w, http.StatusConflict, map[string]any{
				"error":      err.Error(),
				"assignment": toAssignmentDTO(&plan.Assignment),
			})
			return
		}
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, toAssignmentDTO(&plan.Assignment))
}

func (s *Server) createWorkSet(w http.ResponseWriter, r *http.Request) {
	if s.workSets == nil {
		serviceUnavailable(w)
		return
	}
	var req createWorkSetRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid JSON body"})
		return
	}
	tenantID := r.Header.Get("X-Tenant-ID")
	if tenantID == "" {
		tenantID = req.TenantID
	}
	idempotencyKey := r.Header.Get("Idempotency-Key")
	if idempotencyKey == "" {
		idempotencyKey = req.IdempotencyKey
	}
	items := make([]service.CreateWorkSetItem, 0, len(req.Items))
	for _, item := range req.Items {
		items = append(items, service.CreateWorkSetItem{
			Sequence:    item.Sequence,
			JobType:     item.JobType,
			Params:      item.Params,
			MissionID:   item.MissionID,
			MissionHash: item.MissionHash,
			PlanID:      item.PlanID,
			MaxAttempts: item.MaxAttempts,
			DeadlineAt:  item.DeadlineAt,
			Allocation:  toAllocationRequest(item.Allocation),
		})
	}
	result, created, err := s.workSets.Create(r.Context(), service.CreateWorkSetInput{
		TenantID:       tenantID,
		WorkRequestID:  req.WorkRequestID,
		Name:           req.Name,
		Objective:      req.Objective,
		Correlation:    req.Correlation,
		IdempotencyKey: idempotencyKey,
		Items:          items,
	})
	if err != nil {
		if result != nil && errors.Is(err, domain.ErrNoEligibleDevice) {
			writeJSON(w, http.StatusConflict, map[string]any{
				"error":    err.Error(),
				"work_set": toWorkSetDTO(result),
			})
			return
		}
		writeError(w, err)
		return
	}
	status := http.StatusOK
	if created {
		status = http.StatusCreated
	}
	writeJSON(w, status, toWorkSetDTO(result))
}

func (s *Server) listWorkSets(w http.ResponseWriter, r *http.Request) {
	if s.workSets == nil {
		serviceUnavailable(w)
		return
	}
	results, err := s.workSets.ListResults(r.Context())
	if err != nil {
		writeError(w, err)
		return
	}
	out := make([]workSetDTO, 0, len(results))
	for _, result := range results {
		out = append(out, toWorkSetDTO(result))
	}
	writeJSON(w, http.StatusOK, out)
}

func (s *Server) getWorkSet(w http.ResponseWriter, r *http.Request) {
	if s.workSets == nil {
		serviceUnavailable(w)
		return
	}
	result, err := s.workSets.GetResult(r.Context(), r.PathValue("id"))
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, toWorkSetDTO(result))
}

func (s *Server) getAssignment(w http.ResponseWriter, r *http.Request) {
	if s.allocations == nil {
		serviceUnavailable(w)
		return
	}
	assignment, err := s.allocations.GetAssignment(r.Context(), r.PathValue("id"))
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, toAssignmentDTO(assignment))
}

type sweepResultDTO struct {
	Swept []jobDTO `json:"swept"`
	Count int      `json:"count"`
}

func (s *Server) authorizeInternal(w http.ResponseWriter, r *http.Request) bool {
	const prefix = "Bearer "
	header := r.Header.Get("Authorization")
	if !strings.HasPrefix(header, prefix) ||
		subtle.ConstantTimeCompare([]byte(header[len(prefix):]), []byte(s.internalToken)) != 1 {
		writeJSON(w, http.StatusUnauthorized, map[string]string{"error": "unauthorized"})
		return false
	}
	return true
}

func (s *Server) sweepTimeouts(w http.ResponseWriter, r *http.Request) {
	if !s.authorizeInternal(w, r) {
		return
	}
	swept, err := s.jobs.SweepTimeouts(r.Context(), s.now().UTC())
	if err != nil {
		writeError(w, err)
		return
	}
	out := sweepResultDTO{Swept: make([]jobDTO, 0, len(swept)), Count: len(swept)}
	for _, job := range swept {
		out.Swept = append(out.Swept, toJobDTO(job))
	}
	writeJSON(w, http.StatusOK, out)
}

type reconcileRequest struct {
	JobID      string `json:"job_id"`
	GoalStatus string `json:"goal_status"`
}

func (s *Server) reconcileJob(w http.ResponseWriter, r *http.Request) {
	if !s.authorizeInternal(w, r) {
		return
	}
	var req reconcileRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid JSON body"})
		return
	}
	if req.JobID == "" || req.GoalStatus == "" {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "job_id and goal_status are required"})
		return
	}
	job, err := s.jobs.Reconcile(r.Context(), req.JobID, domain.GoalStatus(req.GoalStatus))
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, toJobDTO(job))
}

func (s *Server) ingestEvent(w http.ResponseWriter, r *http.Request) {
	if !s.authorizeInternal(w, r) {
		return
	}
	if s.events == nil {
		writeJSON(w, http.StatusServiceUnavailable, map[string]string{"error": "event service unavailable"})
		return
	}
	var event domain.IngestEvent
	if err := json.NewDecoder(r.Body).Decode(&event); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid JSON body"})
		return
	}
	job, _, err := s.events.Ingest(r.Context(), event)
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, toJobDTO(job))
}

func writeJSON(w http.ResponseWriter, status int, body any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(body)
}

func writeError(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, service.ErrRobotNotFound) ||
		errors.Is(err, store.ErrJobNotFound) ||
		errors.Is(err, store.ErrDeviceNotFound) ||
		errors.Is(err, store.ErrSnapshotNotFound) ||
		errors.Is(err, store.ErrWorkRequestNotFound) ||
		errors.Is(err, store.ErrWorkSetNotFound) ||
		errors.Is(err, store.ErrAssignmentNotFound) ||
		errors.Is(err, store.ErrEventNotFound):
		writeJSON(w, http.StatusNotFound, map[string]string{"error": err.Error()})
	case errors.Is(err, service.ErrInvalidJob) ||
		errors.Is(err, service.ErrInvalidEvent) ||
		errors.Is(err, service.ErrInvalidDevice) ||
		errors.Is(err, service.ErrInvalidWorkRequest) ||
		errors.Is(err, service.ErrInvalidWorkSet) ||
		errors.Is(err, jobtype.ErrUnknownType) ||
		errors.Is(err, jobtype.ErrInvalidParams):
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
	case errors.Is(err, service.ErrCapabilityDenied):
		writeJSON(w, http.StatusForbidden, map[string]string{"error": err.Error()})
	case errors.Is(err, service.ErrIllegalState) ||
		errors.Is(err, service.ErrIdempotencyConflict) ||
		errors.Is(err, service.ErrEventConflict) ||
		errors.Is(err, service.ErrDeviceConflict) ||
		errors.Is(err, domain.ErrNoEligibleDevice):
		writeJSON(w, http.StatusConflict, map[string]string{"error": err.Error()})
	case errors.Is(err, port.ErrDeviceNotFound) || errors.Is(err, port.ErrCommandFailed):
		writeJSON(w, http.StatusBadGateway, map[string]string{"error": err.Error()})
	default:
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "internal error"})
	}
}
