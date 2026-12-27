// Copyright (C) 2026 NereidAI
// SPDX-License-Identifier: Apache-2.0

export type RobotClass =
  | "wheeled"
  | "quadruped"
  | "wheel-legged"
  | "arm"
  | "humanoid";

export type CapabilityProfile =
  | "robot-base"
  | "robot-nav"
  | "robot-camera"
  | "robot-legged"
  | "robot-arm"
  | "robot-humanoid";

export interface AuthMe {
  sub: string;
  email: string;
  name: string;
  preferred_username: string;
  roles: string[];
  mode: string;
}

export interface Robot {
  id: string;
  name: string;
  class: RobotClass;
  capabilities: CapabilityProfile[];
  link_device_id: string;
}

export interface RobotSnapshot {
  link_device_id: string;
  online: boolean;
  battery_percent: number;
  state: string;
  mode: number;
}

export type JobState =
  | "PENDING"
  | "DISPATCHED"
  | "RUNNING"
  | "CANCEL_REQUESTED"
  | "SUCCEEDED"
  | "FAILED"
  | "CANCELED"
  | "TIMEOUT";

export interface Job {
  id: string;
  tenant_id?: string;
  type: string;
  state: JobState;
  target_robot: string;
  params?: Record<string, unknown>;
  link_command_id?: string;
  work_request_id?: string;
  work_set_id?: string;
  mission_id?: string;
  mission_hash?: string;
  attempt?: number;
  max_attempts?: number;
  result_code?: string;
  result_detail?: string;
  correlation?: Record<string, string>;
  idempotency_key?: string;
  cancel_requested_at?: string;
  cancel_command_id?: string;
  deadline_at?: string;
  assigned_at?: string;
  created_at: string;
  updated_at: string;
}

export interface JobType {
  name: string;
  description?: string;
  require_profile?: string;
  schema?: Record<string, unknown>;
}

export interface DeviceCapability {
  id: string;
  kind: string;
  adapter_ref?: string;
  details?: Record<string, unknown>;
  updated_at: string;
}

export interface GeoPoint {
  latitude: number;
  longitude: number;
}

export interface Pose {
  x: number;
  y: number;
  theta: number;
  frame?: string;
}

export interface Device {
  id: string;
  tenant_id?: string;
  link_device_id: string;
  name: string;
  class: RobotClass;
  enabled: boolean;
  zone?: string;
  location?: GeoPoint;
  capability_profiles: CapabilityProfile[];
  capabilities: DeviceCapability[];
  health_ready?: boolean;
  online: boolean;
  battery_pct: number;
  last_state?: string;
  last_snapshot_at?: string;
  created_at: string;
  updated_at: string;
}

export interface DeviceSnapshot {
  device_id: string;
  online: boolean;
  battery_pct: number;
  state: string;
  charging: boolean;
  pose?: Pose;
  telemetry?: Record<string, unknown>;
  observed_at: string;
  received_at: string;
}

export interface AllocationRequest {
  tenant_id?: string;
  work_request_id?: string;
  work_set_id?: string;
  job_id?: string;
  assignment_id?: string;
  required_capabilities?: string[];
  required_profiles?: CapabilityProfile[];
  zone?: string;
  target_location?: GeoPoint;
  target_pose?: Pose;
  min_battery_pct?: number;
  charging_override?: boolean;
  max_snapshot_age_seconds?: number;
  require_healthy?: boolean;
  allow_concurrent?: boolean;
  max_active_jobs_per_device?: number;
  window_start?: string;
  window_end?: string;
}

export interface CandidateMetrics {
  snapshot_age_seconds: number;
  battery_pct: number;
  battery_headroom_pct: number;
  required_capability_count: number;
  matched_capability_count: number;
  missing_capabilities: string[];
  active_job_count: number;
  score: number;
}

export interface Candidate {
  device_id: string;
  accepted: boolean;
  score: number;
  metrics: CandidateMetrics;
  reject_reasons: string[];
}

export interface Assignment {
  id: string;
  tenant_id?: string;
  work_set_id?: string;
  work_request_id?: string;
  job_id?: string;
  allocator_version: string;
  selected_device_id?: string;
  candidates: Candidate[];
  constraints: AllocationRequest;
  created_at: string;
}

export interface WorkSet {
  id: string;
  tenant_id?: string;
  work_request_id?: string;
  name: string;
  objective: Record<string, unknown>;
  correlation: Record<string, string>;
  aggregate_state: string;
  replanning_epoch: number;
  allocator_version: string;
  idempotency_key?: string;
  assignments: Assignment[];
  jobs: Job[];
  created_at: string;
  updated_at: string;
}

export interface CreateJobRequest {
  type: string;
  robot_id: string;
  params?: Record<string, unknown>;
  idempotency_key?: string;
}

export interface CreateWorkSetItemRequest {
  sequence: number;
  job_type: string;
  params?: Record<string, unknown>;
  allocation: AllocationRequest;
}

export interface CreateWorkSetRequest {
  work_request_id?: string;
  name: string;
  idempotency_key?: string;
  objective?: Record<string, unknown>;
  items: CreateWorkSetItemRequest[];
}
