-- Copyright (C) 2026 NereidAI
-- SPDX-License-Identifier: Apache-2.0
--
-- Reverse 0002_generic_work_ledger without touching the original 0001 jobs
-- table or its data.

DROP TABLE IF EXISTS job_events;
DROP TABLE IF EXISTS assignments;

DROP INDEX IF EXISTS jobs_mission_id_idx;
DROP INDEX IF EXISTS jobs_work_set_id_idx;
DROP INDEX IF EXISTS jobs_tenant_idempotency_key_idx;

ALTER TABLE jobs DROP COLUMN IF EXISTS assigned_at;
ALTER TABLE jobs DROP COLUMN IF EXISTS deadline_at;
ALTER TABLE jobs DROP COLUMN IF EXISTS cancel_command_id;
ALTER TABLE jobs DROP COLUMN IF EXISTS cancel_requested_at;
ALTER TABLE jobs DROP COLUMN IF EXISTS idempotency_key;
ALTER TABLE jobs DROP COLUMN IF EXISTS correlation_json;
ALTER TABLE jobs DROP COLUMN IF EXISTS result_detail;
ALTER TABLE jobs DROP COLUMN IF EXISTS result_code;
ALTER TABLE jobs DROP COLUMN IF EXISTS max_attempts;
ALTER TABLE jobs DROP COLUMN IF EXISTS attempt;
ALTER TABLE jobs DROP COLUMN IF EXISTS mission_hash;
ALTER TABLE jobs DROP COLUMN IF EXISTS mission_id;
ALTER TABLE jobs DROP COLUMN IF EXISTS work_set_id;
ALTER TABLE jobs DROP COLUMN IF EXISTS work_request_id;
ALTER TABLE jobs DROP COLUMN IF EXISTS tenant_id;

DROP TABLE IF EXISTS work_sets;
DROP TABLE IF EXISTS work_requests;
DROP TABLE IF EXISTS device_snapshots;
DROP TABLE IF EXISTS device_capabilities;
DROP TABLE IF EXISTS devices;
