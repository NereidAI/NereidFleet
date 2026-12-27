// Copyright (C) 2026 NereidAI
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"context"
	"fmt"
	"log"
	"net/http"
	"os"
	"time"

	"github.com/nereidai/nereidfleet/internal/adapter/fake"
	"github.com/nereidai/nereidfleet/internal/adapter/sim"
	"github.com/nereidai/nereidfleet/internal/api"
	"github.com/nereidai/nereidfleet/internal/audit"
	"github.com/nereidai/nereidfleet/internal/auth"
	"github.com/nereidai/nereidfleet/internal/config"
	"github.com/nereidai/nereidfleet/internal/domain"
	"github.com/nereidai/nereidfleet/internal/jobtype"
	"github.com/nereidai/nereidfleet/internal/port"
	"github.com/nereidai/nereidfleet/internal/service"
	"github.com/nereidai/nereidfleet/internal/store"
	"github.com/nereidai/nereidfleet/internal/version"
)

const readHeaderTimeout = 10 * time.Second

func main() {
	log.Printf("nereidfleet-api %s (%s)", version.Version, version.GitSHA)

	if len(os.Args) > 1 && os.Args[1] == "migrate" {
		runMigrate(os.Args[2:])
		return
	}
	serve()
}

// runMigrate applies embedded schema migrations explicitly. It never runs
// during normal startup, so multi-replica rollouts cannot race on DDL.
func runMigrate(args []string) {
	if len(args) != 1 || args[0] != "up" {
		log.Fatal("usage: nereidfleet-api migrate up")
	}
	cfg, err := config.Load()
	if err != nil {
		log.Fatalf("config: %v", err)
	}
	if cfg.DatabaseURL == "" {
		log.Fatal("database_url / NEREIDFLEET_DATABASE_URL is required for migrate up")
	}
	if err := store.Migrate(cfg.DatabaseURL); err != nil {
		log.Fatalf("migrate: %v", err)
	}
	log.Print("migrations applied")
}

func serve() {
	cfg, err := config.Load()
	if err != nil {
		log.Fatalf("config: %v", err)
	}
	registry, err := buildRegistry(cfg)
	if err != nil {
		log.Fatalf("job types: %v", err)
	}

	auditSink, closeSink, err := buildAuditSink(cfg)
	if err != nil {
		log.Fatalf("audit sink: %v", err)
	}
	defer func() { _ = closeSink() }()

	stores, closeStore, err := buildStores(cfg)
	if err != nil {
		log.Fatalf("job store: %v", err)
	}
	defer func() { _ = closeStore() }()

	deviceService := service.NewDeviceService(stores.devices)
	var connectivity port.ConnectivityPort
	var simAdapter *sim.Adapter
	robotCount := 0
	switch cfg.Adapter {
	case "sim":
		fixtures := sim.Fixtures()
		simAdapter = sim.New(fixtures)
		connectivity = simAdapter
		robotCount = len(fixtures)
		if cfg.DemoData {
			seedSimDevices(deviceService, fixtures)
		}
	default:
		robots := demoRobots(cfg)
		connectivity = fake.New(robots)
		robotCount = len(robots)
		if cfg.DemoData {
			seedFakeDevices(deviceService, robots)
		}
	}

	robotService := service.NewRobotService(connectivity)
	jobService := service.NewJobService(robotService, connectivity, stores.jobs, registry, auditSink)
	eventService := service.NewEventService(stores.jobs, stores.events, auditSink)
	workRequestService := service.NewWorkRequestService(stores.workRequests)
	allocationService := service.NewAllocationService(stores.devices, stores.assignments, stores.jobs)
	workSetService := service.NewWorkSetService(
		stores.workSets, stores.workRequests, stores.assignments,
		stores.jobs, stores.devices, jobService,
	)
	eventService.SetAfterJobChange(func(ctx context.Context, job *domain.Job) {
		if job.WorkSetID == "" {
			return
		}
		if _, err := workSetService.RefreshAggregate(ctx, job.WorkSetID); err != nil {
			log.Printf("refresh work set %s: %v", job.WorkSetID, err)
		}
	})
	if simAdapter != nil {
		simAdapter.SetEventSink(eventService)
		jobService.SetAfterChange(func(ctx context.Context) {
			if _, err := simAdapter.Drain(ctx); err != nil {
				log.Printf("sim drain: %v", err)
			}
		})
	}
	server := api.NewServerWithOptions(robotService, jobService, api.Options{
		InternalToken: cfg.InternalToken,
		Events:        eventService,
		Devices:       deviceService,
		WorkRequests:  workRequestService,
		WorkSets:      workSetService,
		Allocations:   allocationService,
		Auth: auth.Config{
			Mode:          cfg.SSO.Mode,
			NSBaseURL:     cfg.SSO.NS.BaseURL,
			ProductID:     cfg.SSO.NS.ProductID,
			ClientSecret:  cfg.SSO.NS.ClientSecret,
			CallbackPath:  cfg.SSO.NS.CallbackPath,
			SessionSecret: cfg.SSO.SessionSecret,
		},
	})

	addr := ":" + cfg.Port
	httpServer := &http.Server{
		Addr:              addr,
		Handler:           server,
		ReadHeaderTimeout: readHeaderTimeout,
	}
	log.Printf(
		"listening on %s (%s adapter, %d robots, %d job types, %s)",
		addr, cfg.Adapter, robotCount, len(registry.List()), storeLabel(stores.jobs),
	)
	if err := httpServer.ListenAndServe(); err != nil {
		log.Fatal(err)
	}
}

type closeFunc func() error

type stores struct {
	jobs         store.JobStore
	events       store.EventStore
	devices      store.DeviceStore
	workRequests store.WorkRequestStore
	workSets     store.WorkSetStore
	assignments  store.AssignmentStore
}

func buildStores(cfg config.Config) (*stores, closeFunc, error) {
	if cfg.DatabaseURL == "" {
		return &stores{
			jobs:         store.NewMemoryJobStore(),
			events:       store.NewMemoryEventStore(),
			devices:      store.NewMemoryDeviceStore(),
			workRequests: store.NewMemoryWorkRequestStore(),
			workSets:     store.NewMemoryWorkSetStore(),
			assignments:  store.NewMemoryAssignmentStore(),
		}, func() error { return nil }, nil
	}
	ctx, cancel := context.WithTimeout(context.Background(), readHeaderTimeout)
	defer cancel()
	pool, err := store.Connect(ctx, cfg.DatabaseURL)
	if err != nil {
		return nil, nil, fmt.Errorf("connect postgres: %w", err)
	}
	if err := pool.Ping(ctx); err != nil {
		pool.Close()
		return nil, nil, fmt.Errorf("ping postgres: %w", err)
	}
	return &stores{
		jobs:         store.NewPostgresJobStore(pool),
		events:       store.NewPostgresEventStore(pool),
		devices:      store.NewPostgresDeviceStore(pool),
		workRequests: store.NewPostgresWorkRequestStore(pool),
		workSets:     store.NewPostgresWorkSetStore(pool),
		assignments:  store.NewPostgresAssignmentStore(pool),
	}, func() error { pool.Close(); return nil }, nil
}

func seedSimDevices(devices *service.DeviceService, fixtures []domain.DeviceWithSnapshot) {
	ctx := context.Background()
	for _, fixture := range fixtures {
		device := fixture.Device
		snapshot := fixture.Snapshot
		if _, err := devices.Create(ctx, &device); err != nil {
			log.Printf("seed device %s: %v", device.ID, err)
			continue
		}
		if err := devices.SaveSnapshot(ctx, &snapshot); err != nil {
			log.Printf("seed snapshot %s: %v", device.ID, err)
		}
	}
}

func seedFakeDevices(devices *service.DeviceService, robots []domain.Robot) {
	ctx := context.Background()
	now := time.Now().UTC()
	health := true
	for _, robot := range robots {
		device := domain.Device{
			ID:                 robot.ID,
			TenantID:           "default",
			LinkDeviceID:       robot.LinkDeviceID,
			Name:               robot.Name,
			Class:              robot.Class,
			Enabled:            true,
			CapabilityProfiles: append([]domain.CapabilityProfile(nil), robot.Capabilities...),
			HealthReady:        &health,
			Online:             true,
			BatteryPct:         100,
			LastState:          "idle",
			LastSnapshotAt:     &now,
			CreatedAt:          now,
			UpdatedAt:          now,
		}
		if _, err := devices.Create(ctx, &device); err != nil {
			log.Printf("seed device %s: %v", device.ID, err)
			continue
		}
		if err := devices.SaveSnapshot(ctx, &domain.DeviceSnapshot{
			DeviceID: device.ID, Online: true, BatteryPct: 100, State: "idle",
			ObservedAt: now, ReceivedAt: now,
		}); err != nil {
			log.Printf("seed snapshot %s: %v", device.ID, err)
		}
	}
}

func storeLabel(s store.JobStore) string {
	if _, ok := s.(*store.PostgresJobStore); ok {
		return "postgres store"
	}
	return "in-memory store"
}

func buildAuditSink(cfg config.Config) (audit.Sink, func() error, error) {
	if cfg.AuditFile == "" {
		return audit.NoopSink{}, func() error { return nil }, nil
	}
	sink, err := audit.NewFileSink(cfg.AuditFile)
	if err != nil {
		return nil, nil, err
	}
	return sink, sink.Close, nil
}

func buildRegistry(cfg config.Config) (*jobtype.Registry, error) {
	if cfg.JobTypesFile != "" {
		return jobtype.LoadRegistryFromFile(cfg.JobTypesFile)
	}
	registry := jobtype.NewRegistry()
	if !cfg.DemoData {
		return registry, nil
	}
	if err := registry.Register(jobtype.JobType{
		Name:           "generic-move",
		Description:    "Move a navigation-capable robot to a generic destination.",
		RequireProfile: string(domain.ProfileRobotNav),
		Schema: map[string]any{
			"type":                 "object",
			"additionalProperties": false,
			"required":             []any{"destination"},
			"properties": map[string]any{
				"destination": map[string]any{"type": "string"},
				"frame": map[string]any{
					"type": "string",
					"enum": []any{"map", "odom"},
				},
			},
		},
	}); err != nil {
		return nil, err
	}
	if err := registry.Register(jobtype.JobType{
		Name:        "noop",
		Description: "Parameter-free type for smoke testing and examples.",
	}); err != nil {
		return nil, err
	}
	return registry, nil
}

func demoRobots(cfg config.Config) []domain.Robot {
	if !cfg.DemoData {
		return nil
	}
	return []domain.Robot{
		{
			ID:           "robot-demo-1",
			LinkDeviceID: "link-device-demo-1",
			Name:         "demo-wheeled-1",
			Class:        domain.ClassWheeled,
			Capabilities: []domain.CapabilityProfile{
				domain.ProfileRobotBase,
				domain.ProfileRobotNav,
			},
		},
	}
}
