// Copyright (C) 2026 NereidAI
// SPDX-License-Identifier: Apache-2.0

package store

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/nereidai/nereidfleet/internal/domain"
)

type PostgresDeviceStore struct {
	pool *pgxpool.Pool
}

func NewPostgresDeviceStore(pool *pgxpool.Pool) *PostgresDeviceStore {
	return &PostgresDeviceStore{pool: pool}
}

const deviceColumns = `
id, tenant_id, link_device_id, name, class, enabled, zone, location_json,
capability_profiles, metadata, online, battery_pct, last_state,
last_snapshot_at, health_ready, available_from, available_until,
created_at, updated_at`

func (s *PostgresDeviceStore) Save(ctx context.Context, device *domain.Device) error {
	if device == nil || device.ID == "" {
		return ErrInvalidInput
	}
	location, err := encodeOptionalJSON(device.Location)
	if err != nil {
		return fmt.Errorf("encode device location: %w", err)
	}
	profiles, err := encodeOptionalJSON(device.CapabilityProfiles)
	if err != nil {
		return fmt.Errorf("encode device capability profiles: %w", err)
	}
	metadata, err := encodeOptionalJSON(device.Metadata)
	if err != nil {
		return fmt.Errorf("encode device metadata: %w", err)
	}
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return fmt.Errorf("begin device save: %w", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	const query = `
INSERT INTO devices (` + deviceColumns + `)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14, $15, $16, $17, $18, $19)
ON CONFLICT (id) DO UPDATE SET
    tenant_id           = EXCLUDED.tenant_id,
    link_device_id      = EXCLUDED.link_device_id,
    name                = EXCLUDED.name,
    class               = EXCLUDED.class,
    enabled             = EXCLUDED.enabled,
    zone                = EXCLUDED.zone,
    location_json       = EXCLUDED.location_json,
    capability_profiles = EXCLUDED.capability_profiles,
    metadata            = EXCLUDED.metadata,
    online              = EXCLUDED.online,
    battery_pct         = EXCLUDED.battery_pct,
    last_state          = EXCLUDED.last_state,
    last_snapshot_at    = EXCLUDED.last_snapshot_at,
    health_ready        = EXCLUDED.health_ready,
    available_from      = EXCLUDED.available_from,
    available_until     = EXCLUDED.available_until,
    updated_at          = EXCLUDED.updated_at
`
	if _, err := tx.Exec(ctx, query,
		device.ID, device.TenantID, device.LinkDeviceID, device.Name,
		string(device.Class), device.Enabled, device.Zone, location, profiles,
		metadata, device.Online, device.BatteryPct, device.LastState,
		nullableTime(device.LastSnapshotAt), nullableBool(device.HealthReady),
		nullableTime(device.AvailableFrom), nullableTime(device.AvailableUntil),
		device.CreatedAt, device.UpdatedAt,
	); err != nil {
		var pgErr *pgconn.PgError
		if errors.As(err, &pgErr) && pgErr.Code == "23505" &&
			pgErr.ConstraintName == "devices_link_device_id_key" {
			return fmt.Errorf("%w: %s", ErrDeviceLinkConflict, device.LinkDeviceID)
		}
		return fmt.Errorf("save device %s: %w", device.ID, err)
	}
	if _, err := tx.Exec(ctx, `DELETE FROM device_capabilities WHERE device_id = $1`, device.ID); err != nil {
		return fmt.Errorf("clear device capabilities %s: %w", device.ID, err)
	}
	for _, capability := range device.Capabilities {
		if capability.ID == "" {
			continue
		}
		details, encodeErr := encodeOptionalJSON(capability.Details)
		if encodeErr != nil {
			return fmt.Errorf("encode capability details %s/%s: %w", device.ID, capability.ID, encodeErr)
		}
		if _, err := tx.Exec(ctx, `
INSERT INTO device_capabilities (device_id, capability_id, kind, adapter_ref, details, updated_at)
VALUES ($1, $2, $3, $4, $5, $6)`,
			device.ID, capability.ID, capability.Kind, capability.AdapterRef,
			details, capability.UpdatedAt,
		); err != nil {
			return fmt.Errorf("save capability %s/%s: %w", device.ID, capability.ID, err)
		}
	}
	if err := tx.Commit(ctx); err != nil {
		return fmt.Errorf("commit device save %s: %w", device.ID, err)
	}
	return nil
}

func (s *PostgresDeviceStore) Get(ctx context.Context, id string) (*domain.Device, error) {
	const query = `SELECT ` + deviceColumns + ` FROM devices WHERE id = $1`
	row := s.pool.QueryRow(ctx, query, id)
	device, err := scanDevice(row)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrDeviceNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("get device %s: %w", id, err)
	}
	capabilities, err := s.loadCapabilities(ctx, id)
	if err != nil {
		return nil, err
	}
	device.Capabilities = capabilities
	return device, nil
}

func (s *PostgresDeviceStore) List(ctx context.Context) ([]*domain.Device, error) {
	const query = `SELECT ` + deviceColumns + ` FROM devices ORDER BY id ASC`
	rows, err := s.pool.Query(ctx, query)
	if err != nil {
		return nil, fmt.Errorf("list devices: %w", err)
	}
	var out []*domain.Device
	for rows.Next() {
		device, scanErr := scanDevice(rows)
		if scanErr != nil {
			rows.Close()
			return nil, scanErr
		}
		out = append(out, device)
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return nil, fmt.Errorf("list devices rows: %w", err)
	}
	rows.Close()
	for _, device := range out {
		capabilities, err := s.loadCapabilities(ctx, device.ID)
		if err != nil {
			return nil, err
		}
		device.Capabilities = capabilities
	}
	return out, nil
}

func (s *PostgresDeviceStore) loadCapabilities(ctx context.Context, deviceID string) ([]domain.DeviceCapability, error) {
	const query = `
SELECT capability_id, kind, adapter_ref, details, updated_at
FROM device_capabilities WHERE device_id = $1 ORDER BY capability_id ASC`
	rows, err := s.pool.Query(ctx, query, deviceID)
	if err != nil {
		return nil, fmt.Errorf("list capabilities %s: %w", deviceID, err)
	}
	defer rows.Close()
	var out []domain.DeviceCapability
	for rows.Next() {
		var (
			capability domain.DeviceCapability
			details    []byte
		)
		if err := rows.Scan(
			&capability.ID, &capability.Kind, &capability.AdapterRef,
			&details, &capability.UpdatedAt,
		); err != nil {
			return nil, fmt.Errorf("scan capability %s: %w", deviceID, err)
		}
		if err := decodeOptionalJSON(details, &capability.Details); err != nil {
			return nil, fmt.Errorf("decode capability details %s/%s: %w", deviceID, capability.ID, err)
		}
		out = append(out, capability)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("capabilities rows %s: %w", deviceID, err)
	}
	return out, nil
}

func scanDevice(row rowScanner) (*domain.Device, error) {
	var (
		device         domain.Device
		class          string
		location       []byte
		profiles       []byte
		metadata       []byte
		lastSnapshot   pgtype.Timestamptz
		healthReady    pgtype.Bool
		availableFrom  pgtype.Timestamptz
		availableUntil pgtype.Timestamptz
	)
	if err := row.Scan(
		&device.ID, &device.TenantID, &device.LinkDeviceID, &device.Name,
		&class, &device.Enabled, &device.Zone, &location, &profiles, &metadata,
		&device.Online, &device.BatteryPct, &device.LastState, &lastSnapshot,
		&healthReady, &availableFrom, &availableUntil, &device.CreatedAt, &device.UpdatedAt,
	); err != nil {
		return nil, err
	}
	device.Class = domain.RobotClass(class)
	if lastSnapshot.Valid {
		t := lastSnapshot.Time
		device.LastSnapshotAt = &t
	}
	if healthReady.Valid {
		v := healthReady.Bool
		device.HealthReady = &v
	}
	if availableFrom.Valid {
		t := availableFrom.Time
		device.AvailableFrom = &t
	}
	if availableUntil.Valid {
		t := availableUntil.Time
		device.AvailableUntil = &t
	}
	if err := decodeOptionalJSON(location, &device.Location); err != nil {
		return nil, fmt.Errorf("decode device location: %w", err)
	}
	if err := decodeOptionalJSON(profiles, &device.CapabilityProfiles); err != nil {
		return nil, fmt.Errorf("decode device capability profiles: %w", err)
	}
	if err := decodeOptionalJSON(metadata, &device.Metadata); err != nil {
		return nil, fmt.Errorf("decode device metadata: %w", err)
	}
	return &device, nil
}

func (s *PostgresDeviceStore) SaveSnapshot(ctx context.Context, snapshot *domain.DeviceSnapshot) error {
	if snapshot == nil || snapshot.DeviceID == "" {
		return ErrInvalidInput
	}
	var exists bool
	if err := s.pool.QueryRow(ctx,
		`SELECT EXISTS (SELECT 1 FROM devices WHERE id = $1)`, snapshot.DeviceID,
	).Scan(&exists); err != nil {
		return fmt.Errorf("check device %s: %w", snapshot.DeviceID, err)
	}
	if !exists {
		return fmt.Errorf("%w: %s", ErrDeviceNotFound, snapshot.DeviceID)
	}
	pose, err := encodeOptionalJSON(snapshot.Pose)
	if err != nil {
		return fmt.Errorf("encode snapshot pose: %w", err)
	}
	location, err := encodeOptionalJSON(snapshot.Location)
	if err != nil {
		return fmt.Errorf("encode snapshot location: %w", err)
	}
	telemetry, err := encodeOptionalJSON(snapshot.Telemetry)
	if err != nil {
		return fmt.Errorf("encode snapshot telemetry: %w", err)
	}
	const query = `
INSERT INTO device_snapshots
    (device_id, online, battery_pct, state, charging, pose, location_json, telemetry, observed_at, received_at)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10)`
	if _, err := s.pool.Exec(ctx, query,
		snapshot.DeviceID, snapshot.Online, snapshot.BatteryPct, snapshot.State,
		snapshot.Charging, pose, location, telemetry, snapshot.ObservedAt, snapshot.ReceivedAt,
	); err != nil {
		return fmt.Errorf("save snapshot %s: %w", snapshot.DeviceID, err)
	}
	return nil
}

const snapshotColumns = `device_id, online, battery_pct, state, charging, pose, location_json, telemetry, observed_at, received_at`

func (s *PostgresDeviceStore) LatestSnapshot(ctx context.Context, deviceID string) (*domain.DeviceSnapshot, error) {
	const query = `SELECT ` + snapshotColumns + `
FROM device_snapshots WHERE device_id = $1
ORDER BY observed_at DESC, received_at DESC, id DESC LIMIT 1`
	snapshot, err := scanSnapshot(s.pool.QueryRow(ctx, query, deviceID))
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrSnapshotNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("latest snapshot %s: %w", deviceID, err)
	}
	return snapshot, nil
}

func (s *PostgresDeviceStore) ListSnapshots(ctx context.Context, deviceID string) ([]*domain.DeviceSnapshot, error) {
	const query = `SELECT ` + snapshotColumns + `
FROM device_snapshots WHERE device_id = $1
ORDER BY observed_at ASC, received_at ASC, id ASC`
	rows, err := s.pool.Query(ctx, query, deviceID)
	if err != nil {
		return nil, fmt.Errorf("list snapshots %s: %w", deviceID, err)
	}
	defer rows.Close()
	var out []*domain.DeviceSnapshot
	for rows.Next() {
		snapshot, scanErr := scanSnapshot(rows)
		if scanErr != nil {
			return nil, scanErr
		}
		out = append(out, snapshot)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("list snapshots rows %s: %w", deviceID, err)
	}
	return out, nil
}

func scanSnapshot(row rowScanner) (*domain.DeviceSnapshot, error) {
	var (
		snapshot  domain.DeviceSnapshot
		pose      []byte
		location  []byte
		telemetry []byte
	)
	if err := row.Scan(
		&snapshot.DeviceID, &snapshot.Online, &snapshot.BatteryPct,
		&snapshot.State, &snapshot.Charging, &pose, &location, &telemetry,
		&snapshot.ObservedAt, &snapshot.ReceivedAt,
	); err != nil {
		return nil, err
	}
	if err := decodeOptionalJSON(pose, &snapshot.Pose); err != nil {
		return nil, fmt.Errorf("decode snapshot pose: %w", err)
	}
	if err := decodeOptionalJSON(location, &snapshot.Location); err != nil {
		return nil, fmt.Errorf("decode snapshot location: %w", err)
	}
	if err := decodeOptionalJSON(telemetry, &snapshot.Telemetry); err != nil {
		return nil, fmt.Errorf("decode snapshot telemetry: %w", err)
	}
	return &snapshot, nil
}

type PostgresWorkRequestStore struct {
	pool *pgxpool.Pool
}

func NewPostgresWorkRequestStore(pool *pgxpool.Pool) *PostgresWorkRequestStore {
	return &PostgresWorkRequestStore{pool: pool}
}

const workRequestColumns = `
id, tenant_id, application_id, idempotency_key, correlation_json,
intent_summary, desired_json, constraints_json, status, created_at, updated_at`

func workRequestArgs(request *domain.WorkRequest) ([]any, error) {
	correlation, err := encodeOptionalJSON(request.Correlation)
	if err != nil {
		return nil, err
	}
	desired, err := encodeOptionalJSON(request.Desired)
	if err != nil {
		return nil, err
	}
	constraints, err := encodeOptionalJSON(request.Constraints)
	if err != nil {
		return nil, err
	}
	return []any{
		request.ID, request.TenantID, request.ApplicationID, request.IdempotencyKey,
		correlation, request.IntentSummary, desired, constraints, request.Status,
		request.CreatedAt, request.UpdatedAt,
	}, nil
}

func (s *PostgresWorkRequestStore) Save(ctx context.Context, request *domain.WorkRequest) error {
	if request == nil || request.ID == "" {
		return ErrInvalidInput
	}
	args, err := workRequestArgs(request)
	if err != nil {
		return fmt.Errorf("encode work request: %w", err)
	}
	const query = `
INSERT INTO work_requests (` + workRequestColumns + `)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11)
ON CONFLICT (id) DO UPDATE SET
    tenant_id = EXCLUDED.tenant_id,
    application_id = EXCLUDED.application_id,
    idempotency_key = EXCLUDED.idempotency_key,
    correlation_json = EXCLUDED.correlation_json,
    intent_summary = EXCLUDED.intent_summary,
    desired_json = EXCLUDED.desired_json,
    constraints_json = EXCLUDED.constraints_json,
    status = EXCLUDED.status,
    updated_at = EXCLUDED.updated_at`
	if _, err := s.pool.Exec(ctx, query, args...); err != nil {
		return fmt.Errorf("save work request %s: %w", request.ID, err)
	}
	return nil
}

func (s *PostgresWorkRequestStore) Get(ctx context.Context, id string) (*domain.WorkRequest, error) {
	const query = `SELECT ` + workRequestColumns + ` FROM work_requests WHERE id = $1`
	request, err := scanWorkRequest(s.pool.QueryRow(ctx, query, id))
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrWorkRequestNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("get work request %s: %w", id, err)
	}
	return request, nil
}

func (s *PostgresWorkRequestStore) GetByIdempotencyKey(ctx context.Context, tenantID, key string) (*domain.WorkRequest, error) {
	if key == "" {
		return nil, ErrWorkRequestNotFound
	}
	const query = `SELECT ` + workRequestColumns + `
FROM work_requests WHERE tenant_id = $1 AND idempotency_key = $2 AND idempotency_key <> ''`
	request, err := scanWorkRequest(s.pool.QueryRow(ctx, query, tenantID, key))
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrWorkRequestNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("get work request by idempotency key: %w", err)
	}
	return request, nil
}

func (s *PostgresWorkRequestStore) CreateIdempotent(ctx context.Context, request *domain.WorkRequest) (*domain.WorkRequest, bool, error) {
	if request == nil || request.ID == "" {
		return nil, false, ErrInvalidInput
	}
	if request.IdempotencyKey == "" {
		if err := s.Save(ctx, request); err != nil {
			return nil, false, err
		}
		return request, true, nil
	}
	args, err := workRequestArgs(request)
	if err != nil {
		return nil, false, fmt.Errorf("encode work request: %w", err)
	}
	const query = `
INSERT INTO work_requests (` + workRequestColumns + `)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11)
ON CONFLICT (tenant_id, idempotency_key) WHERE idempotency_key <> '' DO NOTHING`
	tag, err := s.pool.Exec(ctx, query, args...)
	if err != nil {
		return nil, false, fmt.Errorf("create work request %s: %w", request.ID, err)
	}
	if tag.RowsAffected() == 1 {
		return request, true, nil
	}
	existing, err := s.GetByIdempotencyKey(ctx, request.TenantID, request.IdempotencyKey)
	if err != nil {
		return nil, false, err
	}
	return existing, false, nil
}

func (s *PostgresWorkRequestStore) List(ctx context.Context) ([]*domain.WorkRequest, error) {
	const query = `SELECT ` + workRequestColumns + ` FROM work_requests ORDER BY created_at ASC, id ASC`
	rows, err := s.pool.Query(ctx, query)
	if err != nil {
		return nil, fmt.Errorf("list work requests: %w", err)
	}
	defer rows.Close()
	var out []*domain.WorkRequest
	for rows.Next() {
		request, scanErr := scanWorkRequest(rows)
		if scanErr != nil {
			return nil, scanErr
		}
		out = append(out, request)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("list work requests rows: %w", err)
	}
	return out, nil
}

func scanWorkRequest(row rowScanner) (*domain.WorkRequest, error) {
	var (
		request     domain.WorkRequest
		correlation []byte
		desired     []byte
		constraints []byte
	)
	if err := row.Scan(
		&request.ID, &request.TenantID, &request.ApplicationID, &request.IdempotencyKey,
		&correlation, &request.IntentSummary, &desired, &constraints,
		&request.Status, &request.CreatedAt, &request.UpdatedAt,
	); err != nil {
		return nil, err
	}
	if err := decodeOptionalJSON(correlation, &request.Correlation); err != nil {
		return nil, fmt.Errorf("decode work request correlation: %w", err)
	}
	if err := decodeOptionalJSON(desired, &request.Desired); err != nil {
		return nil, fmt.Errorf("decode work request desired: %w", err)
	}
	if err := decodeOptionalJSON(constraints, &request.Constraints); err != nil {
		return nil, fmt.Errorf("decode work request constraints: %w", err)
	}
	return &request, nil
}

type PostgresWorkSetStore struct {
	pool *pgxpool.Pool
}

func NewPostgresWorkSetStore(pool *pgxpool.Pool) *PostgresWorkSetStore {
	return &PostgresWorkSetStore{pool: pool}
}

const workSetColumns = `
id, tenant_id, COALESCE(work_request_id, ''), name, objective_json,
correlation_json, aggregate_state, replanning_epoch, allocator_version,
idempotency_key, created_at, updated_at`

func workSetArgs(workSet *domain.WorkSet) ([]any, error) {
	objective, err := encodeOptionalJSON(workSet.Objective)
	if err != nil {
		return nil, err
	}
	correlation, err := encodeOptionalJSON(workSet.Correlation)
	if err != nil {
		return nil, err
	}
	return []any{
		workSet.ID, workSet.TenantID, nullableString(workSet.WorkRequestID),
		workSet.Name, objective, correlation, workSet.AggregateState,
		workSet.ReplanningEpoch, workSet.AllocatorVersion, workSet.IdempotencyKey,
		workSet.CreatedAt, workSet.UpdatedAt,
	}, nil
}

func (s *PostgresWorkSetStore) Save(ctx context.Context, workSet *domain.WorkSet) error {
	if workSet == nil || workSet.ID == "" {
		return ErrInvalidInput
	}
	args, err := workSetArgs(workSet)
	if err != nil {
		return fmt.Errorf("encode work set: %w", err)
	}
	const query = `
INSERT INTO work_sets (id, tenant_id, work_request_id, name, objective_json, correlation_json, aggregate_state, replanning_epoch, allocator_version, idempotency_key, created_at, updated_at)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12)
ON CONFLICT (id) DO UPDATE SET
    tenant_id = EXCLUDED.tenant_id,
    work_request_id = EXCLUDED.work_request_id,
    name = EXCLUDED.name,
    objective_json = EXCLUDED.objective_json,
    correlation_json = EXCLUDED.correlation_json,
    aggregate_state = EXCLUDED.aggregate_state,
    replanning_epoch = EXCLUDED.replanning_epoch,
    allocator_version = EXCLUDED.allocator_version,
    idempotency_key = EXCLUDED.idempotency_key,
    updated_at = EXCLUDED.updated_at`
	if _, err := s.pool.Exec(ctx, query, args...); err != nil {
		return fmt.Errorf("save work set %s: %w", workSet.ID, err)
	}
	return nil
}

func (s *PostgresWorkSetStore) Get(ctx context.Context, id string) (*domain.WorkSet, error) {
	const query = `SELECT ` + workSetColumns + ` FROM work_sets WHERE id = $1`
	workSet, err := scanWorkSet(s.pool.QueryRow(ctx, query, id))
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrWorkSetNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("get work set %s: %w", id, err)
	}
	return workSet, nil
}

func (s *PostgresWorkSetStore) GetByIdempotencyKey(ctx context.Context, tenantID, key string) (*domain.WorkSet, error) {
	if key == "" {
		return nil, ErrWorkSetNotFound
	}
	const query = `SELECT ` + workSetColumns + `
FROM work_sets WHERE tenant_id = $1 AND idempotency_key = $2 AND idempotency_key <> ''`
	workSet, err := scanWorkSet(s.pool.QueryRow(ctx, query, tenantID, key))
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrWorkSetNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("get work set by idempotency key: %w", err)
	}
	return workSet, nil
}

func (s *PostgresWorkSetStore) CreateIdempotent(ctx context.Context, workSet *domain.WorkSet) (*domain.WorkSet, bool, error) {
	if workSet == nil || workSet.ID == "" {
		return nil, false, ErrInvalidInput
	}
	if workSet.IdempotencyKey == "" {
		if err := s.Save(ctx, workSet); err != nil {
			return nil, false, err
		}
		return workSet, true, nil
	}
	args, err := workSetArgs(workSet)
	if err != nil {
		return nil, false, fmt.Errorf("encode work set: %w", err)
	}
	const query = `
INSERT INTO work_sets (id, tenant_id, work_request_id, name, objective_json, correlation_json, aggregate_state, replanning_epoch, allocator_version, idempotency_key, created_at, updated_at)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12)
ON CONFLICT (tenant_id, idempotency_key) WHERE idempotency_key <> '' DO NOTHING`
	tag, err := s.pool.Exec(ctx, query, args...)
	if err != nil {
		return nil, false, fmt.Errorf("create work set %s: %w", workSet.ID, err)
	}
	if tag.RowsAffected() == 1 {
		return workSet, true, nil
	}
	existing, err := s.GetByIdempotencyKey(ctx, workSet.TenantID, workSet.IdempotencyKey)
	if err != nil {
		return nil, false, err
	}
	return existing, false, nil
}

func (s *PostgresWorkSetStore) List(ctx context.Context) ([]*domain.WorkSet, error) {
	const query = `SELECT ` + workSetColumns + ` FROM work_sets ORDER BY created_at ASC, id ASC`
	rows, err := s.pool.Query(ctx, query)
	if err != nil {
		return nil, fmt.Errorf("list work sets: %w", err)
	}
	defer rows.Close()
	var out []*domain.WorkSet
	for rows.Next() {
		workSet, scanErr := scanWorkSet(rows)
		if scanErr != nil {
			return nil, scanErr
		}
		out = append(out, workSet)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("list work sets rows: %w", err)
	}
	return out, nil
}

func scanWorkSet(row rowScanner) (*domain.WorkSet, error) {
	var (
		workSet     domain.WorkSet
		objective   []byte
		correlation []byte
	)
	if err := row.Scan(
		&workSet.ID, &workSet.TenantID, &workSet.WorkRequestID, &workSet.Name,
		&objective, &correlation, &workSet.AggregateState, &workSet.ReplanningEpoch,
		&workSet.AllocatorVersion, &workSet.IdempotencyKey,
		&workSet.CreatedAt, &workSet.UpdatedAt,
	); err != nil {
		return nil, err
	}
	if err := decodeOptionalJSON(objective, &workSet.Objective); err != nil {
		return nil, fmt.Errorf("decode work set objective: %w", err)
	}
	if err := decodeOptionalJSON(correlation, &workSet.Correlation); err != nil {
		return nil, fmt.Errorf("decode work set correlation: %w", err)
	}
	return &workSet, nil
}

type PostgresAssignmentStore struct {
	pool *pgxpool.Pool
}

func NewPostgresAssignmentStore(pool *pgxpool.Pool) *PostgresAssignmentStore {
	return &PostgresAssignmentStore{pool: pool}
}

const assignmentColumns = `
id, tenant_id, COALESCE(work_set_id, ''), COALESCE(job_id, ''),
COALESCE(work_request_id, ''), allocator_version, selected_device_id,
candidates_json, constraints_json, created_at`

func assignmentArgs(assignment *domain.Assignment) ([]any, error) {
	candidates, err := encodeOptionalJSON(assignment.Candidates)
	if err != nil {
		return nil, err
	}
	constraints, err := encodeOptionalJSON(assignment.Constraints)
	if err != nil {
		return nil, err
	}
	return []any{
		assignment.ID, assignment.TenantID, nullableString(assignment.WorkSetID),
		nullableString(assignment.JobID), nullableString(assignment.WorkRequestID),
		assignment.AllocatorVersion, assignment.SelectedDeviceID, candidates,
		constraints, assignment.CreatedAt,
	}, nil
}

func (s *PostgresAssignmentStore) Save(ctx context.Context, assignment *domain.Assignment) error {
	if assignment == nil || assignment.ID == "" {
		return ErrInvalidInput
	}
	args, err := assignmentArgs(assignment)
	if err != nil {
		return fmt.Errorf("encode assignment: %w", err)
	}
	const query = `
INSERT INTO assignments (id, tenant_id, work_set_id, job_id, work_request_id, allocator_version, selected_device_id, candidates_json, constraints_json, created_at)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10)
ON CONFLICT (id) DO UPDATE SET
    tenant_id = EXCLUDED.tenant_id,
    work_set_id = EXCLUDED.work_set_id,
    job_id = EXCLUDED.job_id,
    work_request_id = EXCLUDED.work_request_id,
    allocator_version = EXCLUDED.allocator_version,
    selected_device_id = EXCLUDED.selected_device_id,
    candidates_json = EXCLUDED.candidates_json,
    constraints_json = EXCLUDED.constraints_json`
	if _, err := s.pool.Exec(ctx, query, args...); err != nil {
		return fmt.Errorf("save assignment %s: %w", assignment.ID, err)
	}
	return nil
}

func (s *PostgresAssignmentStore) Get(ctx context.Context, id string) (*domain.Assignment, error) {
	const query = `SELECT ` + assignmentColumns + ` FROM assignments WHERE id = $1`
	assignment, err := scanAssignment(s.pool.QueryRow(ctx, query, id))
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrAssignmentNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("get assignment %s: %w", id, err)
	}
	return assignment, nil
}

func (s *PostgresAssignmentStore) List(ctx context.Context) ([]*domain.Assignment, error) {
	const query = `SELECT ` + assignmentColumns + ` FROM assignments ORDER BY created_at ASC, id ASC`
	rows, err := s.pool.Query(ctx, query)
	if err != nil {
		return nil, fmt.Errorf("list assignments: %w", err)
	}
	defer rows.Close()
	var out []*domain.Assignment
	for rows.Next() {
		assignment, scanErr := scanAssignment(rows)
		if scanErr != nil {
			return nil, scanErr
		}
		out = append(out, assignment)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("list assignments rows: %w", err)
	}
	return out, nil
}

func (s *PostgresAssignmentStore) ListByWorkSet(ctx context.Context, workSetID string) ([]*domain.Assignment, error) {
	query := `SELECT ` + assignmentColumns + ` FROM assignments WHERE work_set_id = $1 ORDER BY created_at ASC, id ASC`
	args := []any{workSetID}
	if workSetID == "" {
		query = `SELECT ` + assignmentColumns + ` FROM assignments WHERE work_set_id IS NULL ORDER BY created_at ASC, id ASC`
		args = nil
	}
	rows, err := s.pool.Query(ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf("list assignments by work set: %w", err)
	}
	defer rows.Close()
	var out []*domain.Assignment
	for rows.Next() {
		assignment, scanErr := scanAssignment(rows)
		if scanErr != nil {
			return nil, scanErr
		}
		out = append(out, assignment)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("list assignments by work set rows: %w", err)
	}
	return out, nil
}

func scanAssignment(row rowScanner) (*domain.Assignment, error) {
	var (
		assignment  domain.Assignment
		candidates  []byte
		constraints []byte
	)
	if err := row.Scan(
		&assignment.ID, &assignment.TenantID, &assignment.WorkSetID,
		&assignment.JobID, &assignment.WorkRequestID, &assignment.AllocatorVersion,
		&assignment.SelectedDeviceID, &candidates, &constraints, &assignment.CreatedAt,
	); err != nil {
		return nil, err
	}
	if err := decodeOptionalJSON(candidates, &assignment.Candidates); err != nil {
		return nil, fmt.Errorf("decode assignment candidates: %w", err)
	}
	if err := decodeOptionalJSON(constraints, &assignment.Constraints); err != nil {
		return nil, fmt.Errorf("decode assignment constraints: %w", err)
	}
	return &assignment, nil
}

type PostgresEventStore struct {
	pool *pgxpool.Pool
}

func NewPostgresEventStore(pool *pgxpool.Pool) *PostgresEventStore {
	return &PostgresEventStore{pool: pool}
}

func (s *PostgresEventStore) SaveEvent(ctx context.Context, event *domain.JobEvent) (bool, error) {
	if event == nil || event.EventID == "" || event.JobID == "" {
		return false, ErrInvalidInput
	}
	payload, err := encodeOptionalJSON(event.Payload)
	if err != nil {
		return false, fmt.Errorf("encode event payload: %w", err)
	}
	const query = `
INSERT INTO job_events (event_id, job_id, event_type, seq, payload_json, received_at)
VALUES ($1, $2, $3, $4, $5, $6)
ON CONFLICT (event_id) DO NOTHING`
	tag, err := s.pool.Exec(ctx, query,
		event.EventID, event.JobID, event.EventType, event.Seq, payload, event.ReceivedAt,
	)
	if err != nil {
		return false, fmt.Errorf("save event %s: %w", event.EventID, err)
	}
	return tag.RowsAffected() == 1, nil
}

func (s *PostgresEventStore) GetEvent(ctx context.Context, eventID string) (*domain.JobEvent, error) {
	const query = `
SELECT event_id, job_id, event_type, seq, payload_json, received_at
FROM job_events WHERE event_id = $1`
	event, err := scanJobEvent(s.pool.QueryRow(ctx, query, eventID))
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrEventNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("get event %s: %w", eventID, err)
	}
	return event, nil
}

func (s *PostgresEventStore) ListEvents(ctx context.Context, jobID string) ([]*domain.JobEvent, error) {
	query := `
SELECT event_id, job_id, event_type, seq, payload_json, received_at
FROM job_events`
	args := []any(nil)
	if jobID != "" {
		query += ` WHERE job_id = $1`
		args = append(args, jobID)
	}
	query += ` ORDER BY seq ASC, received_at ASC, event_id ASC`
	rows, err := s.pool.Query(ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf("list events: %w", err)
	}
	defer rows.Close()
	var out []*domain.JobEvent
	for rows.Next() {
		event, scanErr := scanJobEvent(rows)
		if scanErr != nil {
			return nil, scanErr
		}
		out = append(out, event)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("list events rows: %w", err)
	}
	return out, nil
}

func scanJobEvent(row rowScanner) (*domain.JobEvent, error) {
	var (
		event   domain.JobEvent
		payload []byte
	)
	if err := row.Scan(
		&event.EventID, &event.JobID, &event.EventType, &event.Seq,
		&payload, &event.ReceivedAt,
	); err != nil {
		return nil, err
	}
	if err := decodeOptionalJSON(payload, &event.Payload); err != nil {
		return nil, fmt.Errorf("decode event payload: %w", err)
	}
	return &event, nil
}

func encodeOptionalJSON(value any) ([]byte, error) {
	if value == nil {
		return nil, nil
	}
	return json.Marshal(value)
}

func decodeOptionalJSON(data []byte, target any) error {
	if len(data) == 0 {
		return nil
	}
	return json.Unmarshal(data, target)
}

func nullableString(value string) any {
	if value == "" {
		return nil
	}
	return value
}

func nullableBool(value *bool) any {
	if value == nil {
		return nil
	}
	return *value
}
