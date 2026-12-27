-- Copyright (C) 2026 NereidAI
-- SPDX-License-Identifier: Apache-2.0
--
-- Generic work ledger: devices, capabilities, snapshots, work requests,
-- work sets, assignments and de-duplicated job events. This migration is
-- additive over 0001_jobs and preserves existing jobs rows.

CREATE TABLE devices (
    id                  TEXT PRIMARY KEY,
    tenant_id           TEXT        NOT NULL DEFAULT '',
    link_device_id      TEXT        NOT NULL UNIQUE,
    name                TEXT        NOT NULL DEFAULT '',
    class               TEXT        NOT NULL DEFAULT '',
    enabled             BOOLEAN     NOT NULL DEFAULT FALSE,
    zone                TEXT        NOT NULL DEFAULT '',
    location_json       JSONB,
    capability_profiles JSONB,
    metadata            JSONB,
    online              BOOLEAN     NOT NULL DEFAULT FALSE,
    battery_pct         INT         NOT NULL DEFAULT 0,
    last_state          TEXT        NOT NULL DEFAULT '',
    last_snapshot_at    TIMESTAMPTZ,
    health_ready        BOOLEAN,
    available_from      TIMESTAMPTZ,
    available_until     TIMESTAMPTZ,
    created_at          TIMESTAMPTZ NOT NULL,
    updated_at          TIMESTAMPTZ NOT NULL
);

CREATE INDEX devices_tenant_id_idx ON devices (tenant_id);

CREATE TABLE device_capabilities (
    device_id      TEXT        NOT NULL REFERENCES devices (id) ON DELETE CASCADE,
    capability_id  TEXT        NOT NULL,
    kind           TEXT        NOT NULL DEFAULT '',
    adapter_ref    TEXT        NOT NULL DEFAULT '',
    details        JSONB,
    updated_at     TIMESTAMPTZ NOT NULL,
    PRIMARY KEY (device_id, capability_id)
);

CREATE TABLE device_snapshots (
    id             BIGSERIAL PRIMARY KEY,
    device_id      TEXT        NOT NULL REFERENCES devices (id) ON DELETE CASCADE,
    online         BOOLEAN     NOT NULL,
    battery_pct    INT         NOT NULL DEFAULT 0,
    state          TEXT        NOT NULL DEFAULT '',
    charging       BOOLEAN     NOT NULL DEFAULT FALSE,
    pose           JSONB,
    location_json  JSONB,
    telemetry      JSONB,
    observed_at    TIMESTAMPTZ NOT NULL,
    received_at    TIMESTAMPTZ NOT NULL
);

CREATE INDEX device_snapshots_device_observed_idx
    ON device_snapshots (device_id, observed_at);

CREATE TABLE work_requests (
    id              TEXT PRIMARY KEY,
    tenant_id       TEXT        NOT NULL DEFAULT '',
    application_id  TEXT        NOT NULL DEFAULT '',
    idempotency_key TEXT        NOT NULL DEFAULT '',
    correlation_json JSONB,
    intent_summary  TEXT        NOT NULL DEFAULT '',
    desired_json    JSONB,
    constraints_json JSONB,
    status          TEXT        NOT NULL DEFAULT '',
    created_at      TIMESTAMPTZ NOT NULL,
    updated_at      TIMESTAMPTZ NOT NULL
);

CREATE UNIQUE INDEX work_requests_tenant_idempotency_key_idx
    ON work_requests (tenant_id, idempotency_key)
    WHERE idempotency_key <> '';

CREATE TABLE work_sets (
    id                TEXT PRIMARY KEY,
    tenant_id         TEXT        NOT NULL DEFAULT '',
    work_request_id   TEXT REFERENCES work_requests (id) ON DELETE SET NULL,
    name              TEXT        NOT NULL DEFAULT '',
    objective_json    JSONB,
    correlation_json  JSONB,
    aggregate_state   TEXT        NOT NULL DEFAULT '',
    replanning_epoch  INT         NOT NULL DEFAULT 0,
    allocator_version TEXT        NOT NULL DEFAULT '',
    idempotency_key   TEXT        NOT NULL DEFAULT '',
    created_at        TIMESTAMPTZ NOT NULL,
    updated_at        TIMESTAMPTZ NOT NULL
);

CREATE INDEX work_sets_work_request_id_idx ON work_sets (work_request_id);
CREATE UNIQUE INDEX work_sets_tenant_idempotency_key_idx
    ON work_sets (tenant_id, idempotency_key)
    WHERE idempotency_key <> '';

ALTER TABLE jobs ADD COLUMN tenant_id TEXT NOT NULL DEFAULT '';
ALTER TABLE jobs ADD COLUMN work_request_id TEXT NOT NULL DEFAULT '';
ALTER TABLE jobs ADD COLUMN work_set_id TEXT NOT NULL DEFAULT '';
ALTER TABLE jobs ADD COLUMN mission_id TEXT NOT NULL DEFAULT '';
ALTER TABLE jobs ADD COLUMN mission_hash TEXT NOT NULL DEFAULT '';
ALTER TABLE jobs ADD COLUMN attempt INT NOT NULL DEFAULT 0;
ALTER TABLE jobs ADD COLUMN max_attempts INT NOT NULL DEFAULT 1;
ALTER TABLE jobs ADD COLUMN result_code TEXT NOT NULL DEFAULT '';
ALTER TABLE jobs ADD COLUMN result_detail TEXT NOT NULL DEFAULT '';
ALTER TABLE jobs ADD COLUMN correlation_json JSONB;
ALTER TABLE jobs ADD COLUMN idempotency_key TEXT NOT NULL DEFAULT '';
ALTER TABLE jobs ADD COLUMN cancel_requested_at TIMESTAMPTZ;
ALTER TABLE jobs ADD COLUMN cancel_command_id TEXT NOT NULL DEFAULT '';
ALTER TABLE jobs ADD COLUMN deadline_at TIMESTAMPTZ;
ALTER TABLE jobs ADD COLUMN assigned_at TIMESTAMPTZ;

CREATE UNIQUE INDEX jobs_tenant_idempotency_key_idx
    ON jobs (tenant_id, idempotency_key)
    WHERE idempotency_key <> '';
CREATE INDEX jobs_work_set_id_idx ON jobs (work_set_id);
CREATE INDEX jobs_mission_id_idx ON jobs (mission_id);

CREATE TABLE assignments (
    id                TEXT PRIMARY KEY,
    tenant_id         TEXT        NOT NULL DEFAULT '',
    work_set_id       TEXT REFERENCES work_sets (id) ON DELETE SET NULL,
    job_id            TEXT REFERENCES jobs (id) ON DELETE SET NULL,
    work_request_id   TEXT REFERENCES work_requests (id) ON DELETE SET NULL,
    allocator_version TEXT        NOT NULL DEFAULT '',
    selected_device_id TEXT       NOT NULL DEFAULT '',
    candidates_json   JSONB,
    constraints_json  JSONB,
    created_at        TIMESTAMPTZ NOT NULL
);

CREATE INDEX assignments_work_set_id_idx ON assignments (work_set_id);
CREATE INDEX assignments_job_id_idx ON assignments (job_id);

CREATE TABLE job_events (
    event_id      TEXT PRIMARY KEY,
    job_id        TEXT        NOT NULL,
    event_type    TEXT        NOT NULL,
    seq           BIGINT      NOT NULL,
    payload_json  JSONB,
    received_at   TIMESTAMPTZ NOT NULL
);

CREATE INDEX job_events_job_seq_idx ON job_events (job_id, seq);
