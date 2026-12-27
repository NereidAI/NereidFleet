-- Copyright (C) 2026 NereidAI
-- SPDX-License-Identifier: Apache-2.0

CREATE TABLE jobs (
    id              TEXT PRIMARY KEY,
    type            TEXT        NOT NULL,
    target_robot    TEXT        NOT NULL,
    state           TEXT        NOT NULL,
    params          JSONB,
    link_command_id TEXT        NOT NULL DEFAULT '',
    created_at      TIMESTAMPTZ NOT NULL,
    updated_at      TIMESTAMPTZ NOT NULL
);

CREATE INDEX jobs_target_robot_idx ON jobs (target_robot);
CREATE INDEX jobs_state_idx ON jobs (state);
