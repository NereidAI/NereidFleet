// Copyright (C) 2026 NereidAI
// SPDX-License-Identifier: Apache-2.0

import { useQuery } from "@tanstack/react-query";
import { Card, Col, Row, Statistic, Table, Tag } from "antd";
import { useTranslation } from "react-i18next";

import PageHeader from "../components/PageHeader";
import { fetchHealth, listDevices, listJobs, listWorkSets } from "../api/client";
import { formatTimestamp } from "../utils/formatTime";
import type { Job, JobState } from "../types";

export const jobStateColor: Record<JobState, string> = {
  PENDING: "default",
  DISPATCHED: "processing",
  RUNNING: "blue",
  CANCEL_REQUESTED: "orange",
  SUCCEEDED: "success",
  FAILED: "error",
  CANCELED: "default",
  TIMEOUT: "warning",
};

/** Overview: ledger counts, backend health, and recent jobs. */
export default function DashboardPage() {
  const { t, i18n } = useTranslation();
  const health = useQuery({ queryKey: ["health"], queryFn: fetchHealth, retry: false });
  const devices = useQuery({ queryKey: ["devices"], queryFn: listDevices });
  const jobs = useQuery({ queryKey: ["jobs"], queryFn: listJobs });
  const workSets = useQuery({ queryKey: ["work-sets"], queryFn: listWorkSets });

  const onlineDevices = (devices.data ?? []).filter((d) => d.online).length;

  return (
    <>
      <PageHeader title={t("nav.dashboard")} helpId="dashboard" />
      <Row gutter={16}>
        <Col span={6}>
          <Card>
            <Statistic
              title={t("pages.dashboard.devices")}
              value={devices.data?.length ?? 0}
              suffix={
                <span style={{ fontSize: 12, color: "#8c8c8c" }}>
                  ({t("pages.dashboard.liveDevices")}: {onlineDevices})
                </span>
              }
            />
          </Card>
        </Col>
        <Col span={6}>
          <Card>
            <Statistic title={t("pages.dashboard.jobs")} value={jobs.data?.length ?? 0} />
          </Card>
        </Col>
        <Col span={6}>
          <Card>
            <Statistic title={t("pages.dashboard.workSets")} value={workSets.data?.length ?? 0} />
          </Card>
        </Col>
        <Col span={6}>
          <Card>
            <Statistic
              title={t("common.backend")}
              value={health.isSuccess ? health.data.status : t("common.offline")}
            />
          </Card>
        </Col>
      </Row>
      <Card title={t("pages.dashboard.recentJobs")} style={{ marginTop: 16 }}>
        <Table
          rowKey="id"
          loading={jobs.isLoading}
          dataSource={(jobs.data ?? []).slice().reverse().slice(0, 10)}
          pagination={false}
          columns={[
            { title: t("pages.jobs.id"), dataIndex: "id" },
            { title: t("pages.jobs.type"), dataIndex: "type" },
            {
              title: t("pages.jobs.state"),
              dataIndex: "state",
              render: (state: JobState) => <Tag color={jobStateColor[state]}>{state}</Tag>,
            },
            { title: t("pages.jobs.target"), dataIndex: "target_robot" },
            {
              title: t("pages.jobs.created"),
              dataIndex: "created_at",
              render: (value: string, row: Job) =>
                formatTimestamp(value || row.updated_at, i18n.language ?? "en"),
            },
          ]}
        />
      </Card>
    </>
  );
}
