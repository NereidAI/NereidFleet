// Copyright (C) 2026 NereidAI
// SPDX-License-Identifier: Apache-2.0

import { useEffect, useMemo, useState } from "react";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { App, Button, Card, Col, Form, Input, Row, Select, Table, Tag } from "antd";
import { ReloadOutlined } from "@ant-design/icons";
import { useTranslation } from "react-i18next";

import FilterSearchBar from "../components/FilterSearchBar";
import PageHeader from "../components/PageHeader";
import { cancelJob, createJob, extractError, listJobs, listJobTypes, listRobots } from "../api/client";
import { formatTimestamp } from "../utils/formatTime";
import { jobStateColor } from "./DashboardPage";
import type { Job, JobState } from "../types";

const CANCELLABLE: JobState[] = ["PENDING", "DISPATCHED", "RUNNING", "CANCEL_REQUESTED"];
const JOB_STATES: JobState[] = [
  "PENDING",
  "DISPATCHED",
  "RUNNING",
  "CANCEL_REQUESTED",
  "SUCCEEDED",
  "FAILED",
  "CANCELED",
  "TIMEOUT",
];

/** Job ledger: manual dispatch, search/filter/pagination, and cancellation. */
export default function JobsPage() {
  const { t, i18n } = useTranslation();
  const { message } = App.useApp();
  const queryClient = useQueryClient();
  const jobs = useQuery({ queryKey: ["jobs"], queryFn: listJobs });
  const jobTypes = useQuery({ queryKey: ["job-types"], queryFn: listJobTypes });
  const robots = useQuery({ queryKey: ["robots"], queryFn: listRobots });

  const [jobType, setJobType] = useState<string | undefined>();
  const [robotId, setRobotId] = useState<string | undefined>();
  const [params, setParams] = useState('{"destination":"wp-1"}');

  const [search, setSearch] = useState("");
  const [stateFilter, setStateFilter] = useState("");
  const [typeFilter, setTypeFilter] = useState("");
  const [page, setPage] = useState(1);
  const [pageSize, setPageSize] = useState(10);

  useEffect(() => {
    setPage(1);
  }, [search, stateFilter, typeFilter]);

  const create = useMutation({
    mutationFn: () => {
      let parsed: Record<string, unknown> = {};
      try {
        parsed = params.trim() ? (JSON.parse(params) as Record<string, unknown>) : {};
      } catch {
        throw new Error("invalid JSON params");
      }
      return createJob({ type: jobType ?? "", robot_id: robotId ?? "", params: parsed });
    },
    onSuccess: () => {
      message.success(t("pages.jobs.createdOk"));
      void queryClient.invalidateQueries({ queryKey: ["jobs"] });
    },
    onError: (error) => message.error(`${t("pages.jobs.failed")}: ${extractError(error).message}`),
  });

  const cancel = useMutation({
    mutationFn: (jobId: string) => cancelJob(jobId),
    onSuccess: () => {
      message.success(t("pages.jobs.cancelOk"));
      void queryClient.invalidateQueries({ queryKey: ["jobs"] });
    },
    onError: (error) => message.error(`${t("pages.jobs.failed")}: ${extractError(error).message}`),
  });

  const typeOptions = (jobTypes.data ?? []).map((item) => ({ value: item.name, label: item.name }));
  const robotOptions = (robots.data ?? []).map((item) => ({ value: item.id, label: item.name }));

  const filteredJobs = useMemo(() => {
    const all = jobs.data ?? [];
    const q = search.trim().toLowerCase();
    return all.filter((job) => {
      if (stateFilter && job.state !== stateFilter) return false;
      if (typeFilter && job.type !== typeFilter) return false;
      if (!q) return true;
      return [job.id, job.type, job.target_robot, job.work_set_id ?? "", job.mission_id ?? ""]
        .join(" ")
        .toLowerCase()
        .includes(q);
    });
  }, [jobs.data, search, stateFilter, typeFilter]);

  return (
    <>
      <PageHeader
        title={t("nav.jobs")}
        helpId="jobs"
        extra={
          <Button
            icon={<ReloadOutlined />}
            loading={jobs.isFetching}
            onClick={() => void queryClient.invalidateQueries({ queryKey: ["jobs"] })}
          >
            {t("common.refresh")}
          </Button>
        }
      />
      <Row gutter={16}>
        <Col span={10}>
          <Card title={t("pages.jobs.createTitle")}>
            <Form layout="vertical" onFinish={() => create.mutate()}>
              <Form.Item label={t("pages.jobs.jobType")} required>
                <Select options={typeOptions} value={jobType} onChange={setJobType} />
              </Form.Item>
              <Form.Item label={t("pages.jobs.robot")} required>
                <Select options={robotOptions} value={robotId} onChange={setRobotId} />
              </Form.Item>
              <Form.Item label={t("pages.jobs.params")} extra={t("pages.jobs.paramsHint")}>
                <Input.TextArea rows={4} value={params} onChange={(e) => setParams(e.target.value)} />
              </Form.Item>
              <Button type="primary" htmlType="submit" loading={create.isPending}>
                {t("pages.jobs.create")}
              </Button>
            </Form>
          </Card>
        </Col>
        <Col span={14}>
          <Card title={t("nav.jobs")}>
            <FilterSearchBar
              filters={[
                {
                  key: "state",
                  placeholder: t("pages.jobs.filterState"),
                  value: stateFilter,
                  onChange: setStateFilter,
                  options: JOB_STATES.map((state) => ({ value: state, label: state })),
                },
                {
                  key: "type",
                  placeholder: t("pages.jobs.filterType"),
                  value: typeFilter,
                  onChange: setTypeFilter,
                  options: (jobTypes.data ?? []).map((item) => ({
                    value: item.name,
                    label: item.name,
                  })),
                },
              ]}
              searchValue={search}
              searchPlaceholder={t("pages.jobs.searchPlaceholder")}
              onSearchChange={setSearch}
            />
            <Table
              rowKey="id"
              loading={jobs.isLoading}
              dataSource={filteredJobs}
              locale={{ emptyText: t("pages.jobs.empty") }}
              pagination={{
                current: page,
                pageSize,
                showSizeChanger: true,
                pageSizeOptions: [10, 20, 50],
                showTotal: (total) => t("common.total", { total }),
                onChange: (nextPage, nextSize) => {
                  setPage(nextPage);
                  setPageSize(nextSize);
                },
              }}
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
                  render: (value: string) => formatTimestamp(value, i18n.language ?? "en"),
                },
                {
                  title: t("common.actions"),
                  render: (_: unknown, job: Job) =>
                    CANCELLABLE.includes(job.state) ? (
                      <Button
                        size="small"
                        danger
                        loading={cancel.isPending && cancel.variables === job.id}
                        onClick={() => cancel.mutate(job.id)}
                      >
                        {t("pages.jobs.cancel")}
                      </Button>
                    ) : null,
                },
              ]}
            />
          </Card>
        </Col>
      </Row>
    </>
  );
}
