// Copyright (C) 2026 NereidAI
// SPDX-License-Identifier: Apache-2.0

// Shared typed API client for the NereidFleet platform API. All requests are
// same-origin: Vite proxies /v1 and /healthz to the Go API on :8090 in
// development, and the production reverse proxy serves both on one origin.

import axios from "axios";

import type {
  Assignment,
  AuthMe,
  CreateJobRequest,
  CreateWorkSetRequest,
  Device,
  DeviceSnapshot,
  Job,
  JobType,
  Robot,
  RobotSnapshot,
  WorkSet,
} from "../types";

export const api = axios.create({ baseURL: "/", timeout: 30_000 });

// Send the browser to the login page when a session expires or is revoked.
// The login page itself is excluded so an unauthenticated /auth/me probe does
// not cause a redirect loop.
api.interceptors.response.use(
  (response) => response,
  (error: unknown) => {
    if (
      axios.isAxiosError(error) &&
      error.response?.status === 401 &&
      typeof window !== "undefined" &&
      window.location.pathname !== "/auth/login"
    ) {
      window.location.assign("/auth/login");
    }
    return Promise.reject(error);
  },
);

export interface ApiError {
  status: number;
  message: string;
}

/** extractError normalizes an axios failure into a displayable message. */
export function extractError(error: unknown): ApiError {
  if (axios.isAxiosError(error)) {
    const data = error.response?.data as { error?: string } | undefined;
    return {
      status: error.response?.status ?? 0,
      message: data?.error ?? error.message,
    };
  }
  return { status: 0, message: String(error) };
}

export async function fetchHealth(): Promise<{ status: string }> {
  const { data } = await api.get<{ status: string }>("/healthz");
  return data;
}

/** fetchMe returns the current session identity; throws 401 when unauthenticated. */
export async function fetchMe(): Promise<AuthMe> {
  const { data } = await api.get<AuthMe>("/v1/auth/me");
  return data;
}

export async function listRobots(): Promise<Robot[]> {
  const { data } = await api.get<Robot[]>("/v1/robots");
  return data;
}

export async function getRobotSnapshot(robotId: string): Promise<RobotSnapshot> {
  const { data } = await api.get<RobotSnapshot>(
    `/v1/robots/${encodeURIComponent(robotId)}/snapshot`,
  );
  return data;
}

export async function listJobTypes(): Promise<JobType[]> {
  const { data } = await api.get<JobType[]>("/v1/job-types");
  return data;
}

export async function listJobs(): Promise<Job[]> {
  const { data } = await api.get<Job[]>("/v1/jobs");
  return data;
}

export async function createJob(body: CreateJobRequest): Promise<Job> {
  const { data } = await api.post<Job>("/v1/jobs", body);
  return data;
}

export async function cancelJob(jobId: string): Promise<Job> {
  const { data } = await api.post<Job>(
    `/v1/jobs/${encodeURIComponent(jobId)}/cancel`,
  );
  return data;
}

export async function listDevices(): Promise<Device[]> {
  const { data } = await api.get<Device[]>("/v1/devices");
  return data;
}

export async function getDevice(deviceId: string): Promise<Device> {
  const { data } = await api.get<Device>(
    `/v1/devices/${encodeURIComponent(deviceId)}`,
  );
  return data;
}

export async function listDeviceSnapshots(
  deviceId: string,
): Promise<DeviceSnapshot[]> {
  const { data } = await api.get<DeviceSnapshot[]>(
    `/v1/devices/${encodeURIComponent(deviceId)}/snapshots`,
  );
  return data;
}

export async function listWorkSets(): Promise<WorkSet[]> {
  const { data } = await api.get<WorkSet[]>("/v1/work-sets");
  return data;
}

export async function getWorkSet(workSetId: string): Promise<WorkSet> {
  const { data } = await api.get<WorkSet>(
    `/v1/work-sets/${encodeURIComponent(workSetId)}`,
  );
  return data;
}

export async function createWorkSet(body: CreateWorkSetRequest): Promise<WorkSet> {
  const { data } = await api.post<WorkSet>("/v1/work-sets", body);
  return data;
}

export async function getAssignment(assignmentId: string): Promise<Assignment> {
  const { data } = await api.get<Assignment>(
    `/v1/assignments/${encodeURIComponent(assignmentId)}`,
  );
  return data;
}
