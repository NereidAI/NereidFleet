// Copyright (C) 2026 NereidAI
// SPDX-License-Identifier: Apache-2.0

import { useEffect, useMemo, useState } from "react";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { App, Button, Card, Form, Input, InputNumber, Select, Space, Table, Tag } from "antd";
import { ReloadOutlined } from "@ant-design/icons";
import { useTranslation } from "react-i18next";

import FilterSearchBar from "../components/FilterSearchBar";
import PageHeader from "../components/PageHeader";
import { createWorkSet, extractError, listJobTypes, listWorkSets } from "../api/client";
import { formatTimestamp } from "../utils/formatTime";
import type { Assignment, Candidate, WorkSet } from "../types";

interface DraftItem {
  job_type: string;
  destination: string;
  min_battery_pct: number;
  required_capabilities: string;
}

const defaultItem = (jobType: string): DraftItem => ({
  job_type: jobType,
  destination: "wp-1",
  min_battery_pct: 20,
  required_capabilities: "navigation.goal",
});

/** Work set allocation: deterministic plan, assignments, and jobs. */
export default function WorkSetsPage() {
  const { t, i18n } = useTranslation();
  const { message } = App.useApp();
  const queryClient = useQueryClient();
  const workSets = useQuery({ queryKey: ["work-sets"], queryFn: listWorkSets });
  const jobTypes = useQuery({ queryKey: ["job-types"], queryFn: listJobTypes });

  const firstType = jobTypes.data?.[0]?.name ?? "generic-move";
  const [name, setName] = useState("work-set-1");
  const [items, setItems] = useState<DraftItem[]>([defaultItem("generic-move")]);

  const [search, setSearch] = useState("");
  const [stateFilter, setStateFilter] = useState("");
  const [page, setPage] = useState(1);
  const [pageSize, setPageSize] = useState(10);

  useEffect(() => {
    setPage(1);
  }, [search, stateFilter]);

  const filteredWorkSets = useMemo(() => {
    const all = workSets.data ?? [];
    const q = search.trim().toLowerCase();
    return all.filter((ws) => {
      if (stateFilter && ws.aggregate_state !== stateFilter) return false;
      if (!q) return true;
      const selected = (ws.assignments ?? []).map((a) => a.selected_device_id ?? "").join(" ");
      return [ws.id, ws.name, selected].join(" ").toLowerCase().includes(q);
    });
  }, [workSets.data, search, stateFilter]);

  const states = useMemo(
    () =>
      Array.from(
        new Set((workSets.data ?? []).map((ws) => ws.aggregate_state).filter(Boolean)),
      ),
    [workSets.data],
  );

  const create = useMutation({
    mutationFn: () =>
      createWorkSet({
        name,
        items: items.map((item, index) => ({
          sequence: index,
          job_type: item.job_type || firstType,
          params: { destination: item.destination || "wp-1" },
          allocation: {
            required_capabilities: item.required_capabilities
              .split(",")
              .map((v) => v.trim())
              .filter(Boolean),
            min_battery_pct: item.min_battery_pct,
          },
        })),
      }),
    onSuccess: () => {
      message.success(t("pages.workSets.createdOk"));
      void queryClient.invalidateQueries({ queryKey: ["work-sets"] });
      void queryClient.invalidateQueries({ queryKey: ["jobs"] });
    },
    onError: (error) =>
      message.error(`${t("pages.workSets.failed")}: ${extractError(error).message}`),
  });

  const updateItem = (index: number, patch: Partial<DraftItem>) => {
    setItems((prev) => prev.map((item, i) => (i === index ? { ...item, ...patch } : item)));
  };

  const typeOptions = (jobTypes.data ?? []).map((item) => ({ value: item.name, label: item.name }));

  const expandedRow = (ws: WorkSet) => (
    <div>
      <Table
        rowKey="id"
        size="small"
        pagination={false}
        dataSource={ws.assignments ?? []}
        columns={[
          { title: "Assignment", dataIndex: "id" },
          { title: t("pages.workSets.selected"), dataIndex: "selected_device_id", render: (v) => v || "—" },
          { title: t("pages.workSets.allocator"), dataIndex: "allocator_version" },
          {
            title: t("pages.workSets.candidates"),
            dataIndex: "candidates",
            render: (candidates: Candidate[], assignment: Assignment) => (
              <Table
                rowKey="device_id"
                size="small"
                pagination={false}
                dataSource={candidates ?? []}
                columns={[
                  { title: "Device", dataIndex: "device_id" },
                  { title: "Accepted", dataIndex: "accepted", render: (v: boolean) => String(v) },
                  { title: t("pages.workSets.score"), dataIndex: "score" },
                  {
                    title: t("pages.workSets.reasons"),
                    dataIndex: "reject_reasons",
                    render: (reasons: string[]) =>
                      (reasons ?? []).length ? reasons.join(", ") : assignment.selected_device_id === candidates[0]?.device_id ? "selected" : "—",
                  },
                ]}
              />
            ),
          },
        ]}
      />
    </div>
  );

  return (
    <>
      <PageHeader
        title={t("nav.workSets")}
        helpId="work-sets"
        extra={
          <Button
            icon={<ReloadOutlined />}
            loading={workSets.isFetching}
            onClick={() => void queryClient.invalidateQueries({ queryKey: ["work-sets"] })}
          >
            {t("common.refresh")}
          </Button>
        }
      />
      <Card title={t("pages.workSets.createTitle")} style={{ marginBottom: 16 }}>
        <Form layout="vertical" onFinish={() => create.mutate()}>
          <Form.Item label={t("pages.workSets.name")}>
            <Input value={name} onChange={(e) => setName(e.target.value)} style={{ maxWidth: 320 }} />
          </Form.Item>
          {items.map((item, index) => (
            <Card
              key={index}
              type="inner"
              size="small"
              title={`${t("pages.workSets.item")} ${index + 1}`}
              style={{ marginBottom: 8 }}
              extra={
                items.length > 1 ? (
                  <Button
                    size="small"
                    danger
                    onClick={() => setItems((prev) => prev.filter((_, i) => i !== index))}
                  >
                    {t("pages.workSets.removeItem")}
                  </Button>
                ) : null
              }
            >
              <Space wrap>
                <Form.Item label={t("pages.jobs.jobType")} style={{ marginBottom: 0 }}>
                  <Select
                    style={{ width: 160 }}
                    options={typeOptions}
                    value={item.job_type}
                    onChange={(value) => updateItem(index, { job_type: value })}
                  />
                </Form.Item>
                <Form.Item label={t("pages.workSets.destination")} style={{ marginBottom: 0 }}>
                  <Input
                    value={item.destination}
                    onChange={(e) => updateItem(index, { destination: e.target.value })}
                    style={{ width: 160 }}
                  />
                </Form.Item>
                <Form.Item label={t("pages.workSets.minBattery")} style={{ marginBottom: 0 }}>
                  <InputNumber
                    min={0}
                    max={100}
                    value={item.min_battery_pct}
                    onChange={(value) => updateItem(index, { min_battery_pct: value ?? 20 })}
                  />
                </Form.Item>
                <Form.Item label={t("pages.workSets.requiredCapabilities")} style={{ marginBottom: 0 }}>
                  <Input
                    value={item.required_capabilities}
                    onChange={(e) => updateItem(index, { required_capabilities: e.target.value })}
                    style={{ width: 240 }}
                  />
                </Form.Item>
              </Space>
            </Card>
          ))}
          <Space>
            <Button
              onClick={() => setItems((prev) => [...prev, defaultItem(firstType)])}
            >
              {t("pages.workSets.addItem")}
            </Button>
            <Button type="primary" htmlType="submit" loading={create.isPending}>
              {t("pages.workSets.create")}
            </Button>
          </Space>
        </Form>
      </Card>
      <Card title={t("nav.workSets")}>
        <FilterSearchBar
          filters={[
            {
              key: "state",
              placeholder: t("pages.workSets.filterState"),
              value: stateFilter,
              onChange: setStateFilter,
              options: states.map((state) => ({ value: state, label: state })),
            },
          ]}
          searchValue={search}
          searchPlaceholder={t("pages.workSets.searchPlaceholder")}
          onSearchChange={setSearch}
        />
        <Table
          rowKey="id"
          loading={workSets.isLoading}
          dataSource={filteredWorkSets}
          locale={{ emptyText: t("pages.workSets.empty") }}
          expandable={{ expandedRowRender: expandedRow }}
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
            { title: t("pages.workSets.id"), dataIndex: "id" },
            { title: t("pages.workSets.name"), dataIndex: "name" },
            {
              title: t("pages.workSets.state"),
              dataIndex: "aggregate_state",
              render: (state: string) => <Tag color="blue">{state || "—"}</Tag>,
            },
            { title: t("pages.workSets.allocator"), dataIndex: "allocator_version" },
            {
              title: t("pages.workSets.selected"),
              dataIndex: "assignments",
              render: (list: Assignment[]) => (
                <>
                  {(list ?? []).map((a) => (
                    <Tag key={a.id}>{a.selected_device_id || "—"}</Tag>
                  ))}
                </>
              ),
            },
            {
              title: t("pages.workSets.jobs"),
              dataIndex: "jobs",
              render: (list: WorkSet["jobs"]) => (list ?? []).length,
            },
            {
              title: t("pages.jobs.created"),
              dataIndex: "created_at",
              render: (value: string) => formatTimestamp(value, i18n.language ?? "en"),
            },
          ]}
        />
      </Card>
    </>
  );
}
