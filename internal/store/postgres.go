// Copyright (C) 2026 NereidAI
// SPDX-License-Identifier: Apache-2.0

package store

import (
	"context"
	"embed"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/golang-migrate/migrate/v4"
	"github.com/golang-migrate/migrate/v4/source/iofs"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/nereidai/nereidfleet/internal/domain"

	// Register the postgres migrate driver via blank import.
	_ "github.com/golang-migrate/migrate/v4/database/postgres"
)

//go:embed migrations/*.sql
var migrationsFS embed.FS

// Connect opens the shared pgx connection pool. The pool is safe for
// concurrent use.
func Connect(ctx context.Context, dsn string) (*pgxpool.Pool, error) {
	return pgxpool.New(ctx, dsn)
}

// Migrate applies all pending up migrations. It is invoked explicitly via
// the `migrate up` CLI command, never automatically at startup, so
// multi-replica rollouts cannot race on DDL. ErrNoChange is success.
func Migrate(dsn string) error {
	src, err := iofs.New(migrationsFS, "migrations")
	if err != nil {
		return err
	}
	m, err := migrate.NewWithSourceInstance("iofs", src, dsn)
	if err != nil {
		return err
	}
	defer func() { _, _ = m.Close() }()
	if err := m.Up(); err != nil && !errors.Is(err, migrate.ErrNoChange) {
		return err
	}
	return nil
}

// PostgresJobStore is the durable JobStore. Repository semantics match
// MemoryJobStore, including upsert-on-Save, so call sites never branch on
// the implementation.
type PostgresJobStore struct {
	pool *pgxpool.Pool
}

func NewPostgresJobStore(pool *pgxpool.Pool) *PostgresJobStore {
	return &PostgresJobStore{pool: pool}
}

const jobColumns = `
id, tenant_id, type, target_robot, state, params, link_command_id,
work_request_id, work_set_id, mission_id, mission_hash, attempt, max_attempts,
result_code, result_detail, correlation_json, idempotency_key,
cancel_requested_at, cancel_command_id, deadline_at, assigned_at,
created_at, updated_at`

func (s *PostgresJobStore) Save(ctx context.Context, job *domain.Job) error {
	args, err := jobArgs(job)
	if err != nil {
		return err
	}
	const query = `
INSERT INTO jobs (` + jobColumns + `)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14, $15, $16, $17, $18, $19, $20, $21, $22, $23)
ON CONFLICT (id) DO UPDATE SET
    tenant_id            = EXCLUDED.tenant_id,
    type                 = EXCLUDED.type,
    target_robot         = EXCLUDED.target_robot,
    state                = EXCLUDED.state,
    params               = EXCLUDED.params,
    link_command_id      = EXCLUDED.link_command_id,
    work_request_id      = EXCLUDED.work_request_id,
    work_set_id          = EXCLUDED.work_set_id,
    mission_id           = EXCLUDED.mission_id,
    mission_hash         = EXCLUDED.mission_hash,
    attempt              = EXCLUDED.attempt,
    max_attempts         = EXCLUDED.max_attempts,
    result_code          = EXCLUDED.result_code,
    result_detail        = EXCLUDED.result_detail,
    correlation_json     = EXCLUDED.correlation_json,
    idempotency_key      = EXCLUDED.idempotency_key,
    cancel_requested_at  = EXCLUDED.cancel_requested_at,
    cancel_command_id    = EXCLUDED.cancel_command_id,
    deadline_at          = EXCLUDED.deadline_at,
    assigned_at          = EXCLUDED.assigned_at,
    updated_at           = EXCLUDED.updated_at
`
	if _, err := s.pool.Exec(ctx, query, args...); err != nil {
		return fmt.Errorf("save job %s: %w", job.ID, err)
	}
	return nil
}

func (s *PostgresJobStore) Get(ctx context.Context, id string) (*domain.Job, error) {
	const query = `SELECT ` + jobColumns + ` FROM jobs WHERE id = $1`
	row := s.pool.QueryRow(ctx, query, id)
	job, err := scanJob(row)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrJobNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("get job %s: %w", id, err)
	}
	return job, nil
}

func (s *PostgresJobStore) GetByIdempotencyKey(ctx context.Context, tenantID, key string) (*domain.Job, error) {
	if key == "" {
		return nil, ErrJobNotFound
	}
	const query = `SELECT ` + jobColumns + `
FROM jobs WHERE tenant_id = $1 AND idempotency_key = $2 AND idempotency_key <> ''`
	row := s.pool.QueryRow(ctx, query, tenantID, key)
	job, err := scanJob(row)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrJobNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("get job by idempotency key: %w", err)
	}
	return job, nil
}

func (s *PostgresJobStore) CreateIdempotent(ctx context.Context, job *domain.Job) (*domain.Job, bool, error) {
	if job.IdempotencyKey == "" {
		if err := s.Save(ctx, job); err != nil {
			return nil, false, err
		}
		return job, true, nil
	}
	args, err := jobArgs(job)
	if err != nil {
		return nil, false, err
	}
	const query = `
INSERT INTO jobs (` + jobColumns + `)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14, $15, $16, $17, $18, $19, $20, $21, $22, $23)
ON CONFLICT (tenant_id, idempotency_key) WHERE idempotency_key <> '' DO NOTHING
`
	tag, err := s.pool.Exec(ctx, query, args...)
	if err != nil {
		return nil, false, fmt.Errorf("create idempotent job %s: %w", job.ID, err)
	}
	if tag.RowsAffected() == 1 {
		return job, true, nil
	}
	existing, err := s.GetByIdempotencyKey(ctx, job.TenantID, job.IdempotencyKey)
	if err != nil {
		return nil, false, err
	}
	return existing, false, nil
}

func (s *PostgresJobStore) List(ctx context.Context) ([]*domain.Job, error) {
	const query = `SELECT ` + jobColumns + ` FROM jobs ORDER BY created_at ASC, id ASC`
	rows, err := s.pool.Query(ctx, query)
	if err != nil {
		return nil, fmt.Errorf("list jobs: %w", err)
	}
	defer rows.Close()

	var out []*domain.Job
	for rows.Next() {
		job, err := scanJob(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, job)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("list jobs rows: %w", err)
	}
	return out, nil
}

func jobArgs(job *domain.Job) ([]any, error) {
	var params []byte
	if job.Params != nil {
		encoded, err := json.Marshal(job.Params)
		if err != nil {
			return nil, fmt.Errorf("encode job params: %w", err)
		}
		params = encoded
	}
	var correlation []byte
	if job.Correlation != nil {
		encoded, err := json.Marshal(job.Correlation)
		if err != nil {
			return nil, fmt.Errorf("encode job correlation: %w", err)
		}
		correlation = encoded
	}
	return []any{
		job.ID, job.TenantID, job.Type, job.TargetRobot, string(job.State), params,
		job.LinkCommandID, job.WorkRequestID, job.WorkSetID, job.MissionID, job.MissionHash,
		job.Attempt, job.MaxAttempts, job.ResultCode, job.ResultDetail, correlation,
		job.IdempotencyKey, nullableTime(job.CancelRequestedAt), job.CancelCommandID,
		nullableTime(job.DeadlineAt), nullableTime(job.AssignedAt), job.CreatedAt, job.UpdatedAt,
	}, nil
}

func nullableTime(value *time.Time) any {
	if value == nil {
		return nil
	}
	return *value
}

type rowScanner interface {
	Scan(dest ...any) error
}

func scanJob(row rowScanner) (*domain.Job, error) {
	var (
		job         domain.Job
		state       string
		params      []byte
		correlation []byte
		cancelAt    pgtype.Timestamptz
		deadlineAt  pgtype.Timestamptz
		assignedAt  pgtype.Timestamptz
	)
	if err := row.Scan(
		&job.ID, &job.TenantID, &job.Type, &job.TargetRobot, &state, &params,
		&job.LinkCommandID, &job.WorkRequestID, &job.WorkSetID, &job.MissionID,
		&job.MissionHash, &job.Attempt, &job.MaxAttempts, &job.ResultCode,
		&job.ResultDetail, &correlation, &job.IdempotencyKey, &cancelAt,
		&job.CancelCommandID, &deadlineAt, &assignedAt, &job.CreatedAt, &job.UpdatedAt,
	); err != nil {
		return nil, err
	}
	job.State = domain.JobState(state)
	if cancelAt.Valid {
		t := cancelAt.Time
		job.CancelRequestedAt = &t
	}
	if deadlineAt.Valid {
		t := deadlineAt.Time
		job.DeadlineAt = &t
	}
	if assignedAt.Valid {
		t := assignedAt.Time
		job.AssignedAt = &t
	}
	if len(params) > 0 {
		if err := json.Unmarshal(params, &job.Params); err != nil {
			return nil, fmt.Errorf("decode job params: %w", err)
		}
	}
	if len(correlation) > 0 {
		if err := json.Unmarshal(correlation, &job.Correlation); err != nil {
			return nil, fmt.Errorf("decode job correlation: %w", err)
		}
	}
	return &job, nil
}
