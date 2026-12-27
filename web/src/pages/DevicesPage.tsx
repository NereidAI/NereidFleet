// Copyright (C) 2026 NereidAI
// SPDX-License-Identifier: Apache-2.0

import { useEffect, useMemo, useState } from "react";
import { useQuery, useQueryClient } from "@tanstack/react-query";
import { Button, Card, Descriptions, Drawer, Progress, Table, Tag } from "antd";
import { ReloadOutlined } from "@ant-design/icons";
import { useTranslation } from "react-i18next";

import FilterSearchBar from "../components/FilterSearchBar";
import PageHeader from "../components/PageHeader";
import { getDevice, listDeviceSnapshots, listDevices } from "../api/client";
import { formatTimestamp } from "../utils/formatTime";
import type { Device, RobotClass } from "../types";

const CLASSES: RobotClass[] = ["wheeled", "quadruped", "wheel-legged", "arm", "humanoid"];

/** Device ledger: capabilities, zones, online state, and battery. */
export default function DevicesPage() {
  const { t, i18n } = useTranslation();
  const queryClient = useQueryClient();
  const devices = useQuery({ queryKey: ["devices"], queryFn: listDevices });
  const [selected, setSelected] = useState<string | null>(null);
  const detail = useQuery({
    queryKey: ["device", selected],
    queryFn: () => getDevice(selected ?? ""),
    enabled: selected !== null,
  });
  const snapshots = useQuery({
    queryKey: ["device-snapshots", selected],
    queryFn: () => listDeviceSnapshots(selected ?? ""),
    enabled: selected !== null,
  });

  const [search, setSearch] = useState("");
  const [classFilter, setClassFilter] = useState("");
  const [statusFilter, setStatusFilter] = useState("");
  const [zoneFilter, setZoneFilter] = useState("");
  const [page, setPage] = useState(1);
  const [pageSize, setPageSize] = useState(10);

  useEffect(() => {
    setPage(1);
  }, [search, classFilter, statusFilter, zoneFilter]);

  const allDevices = useMemo(() => devices.data ?? [], [devices.data]);
  const zones = useMemo(
    () => Array.from(new Set(allDevices.map((d) => d.zone).filter((z): z is string => Boolean(z)))),
    [allDevices],
  );

  const filtered = useMemo(() => {
    const q = search.trim().toLowerCase();
    return allDevices.filter((device) => {
      if (classFilter && device.class !== classFilter) return false;
      if (statusFilter === "online" && !device.online) return false;
      if (statusFilter === "offline" && device.online) return false;
      if (zoneFilter && device.zone !== zoneFilter) return false;
      if (!q) return true;
      const haystack = [
        device.id,
        device.name,
        device.zone ?? "",
        device.class,
        ...device.capability_profiles,
        ...device.capabilities.map((c) => c.id),
      ]
        .join(" ")
        .toLowerCase();
      return haystack.includes(q);
    });
  }, [allDevices, classFilter, statusFilter, zoneFilter, search]);

  return (
    <>
      <PageHeader
        title={t("nav.devices")}
        helpId="devices"
        extra={
          <Button
            icon={<ReloadOutlined />}
            loading={devices.isFetching}
            onClick={() => void queryClient.invalidateQueries({ queryKey: ["devices"] })}
          >
            {t("common.refresh")}
          </Button>
        }
      />
      <Card>
        <FilterSearchBar
          filters={[
            {
              key: "class",
              placeholder: t("pages.devices.filterClass"),
              value: classFilter,
              onChange: setClassFilter,
              options: CLASSES.map((c) => ({ value: c, label: c })),
            },
            {
              key: "status",
              placeholder: t("pages.devices.filterStatus"),
              value: statusFilter,
              onChange: setStatusFilter,
              options: [
                { value: "online", label: t("common.online") },
                { value: "offline", label: t("common.offline") },
              ],
            },
            {
              key: "zone",
              placeholder: t("pages.devices.filterZone"),
              value: zoneFilter,
              onChange: setZoneFilter,
              options: zones.map((zone) => ({ value: zone, label: zone })),
            },
          ]}
          searchValue={search}
          searchPlaceholder={t("pages.devices.searchPlaceholder")}
          onSearchChange={setSearch}
        />
        <Table
          rowKey="id"
          loading={devices.isLoading}
          dataSource={filtered}
          locale={{ emptyText: t("pages.devices.empty") }}
          onRow={(record: Device) => ({
            onClick: () => setSelected(record.id),
            style: { cursor: "pointer" },
          })}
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
            { title: t("pages.devices.id"), dataIndex: "id" },
            { title: t("pages.devices.name"), dataIndex: "name" },
            {
              title: t("pages.devices.class"),
              dataIndex: "class",
              render: (value: string) => <Tag>{value}</Tag>,
            },
            { title: t("pages.devices.zone"), dataIndex: "zone", render: (v) => v || "—" },
            {
              title: t("pages.devices.status"),
              dataIndex: "online",
              render: (online: boolean) =>
                online ? (
                  <Tag color="success">{t("common.online")}</Tag>
                ) : (
                  <Tag color="error">{t("common.offline")}</Tag>
                ),
            },
            {
              title: t("pages.devices.battery"),
              dataIndex: "battery_pct",
              render: (value: number) => (
                <Progress percent={value} size="small" style={{ width: 120 }} />
              ),
            },
            {
              title: t("pages.devices.capabilities"),
              dataIndex: "capabilities",
              render: (list: Device["capabilities"]) => (
                <>
                  {(list ?? []).map((c) => (
                    <Tag key={c.id}>{c.id}</Tag>
                  ))}
                </>
              ),
            },
            {
              title: t("pages.devices.enabled"),
              dataIndex: "enabled",
              render: (enabled: boolean) => (enabled ? t("common.yes") : t("common.no")),
            },
          ]}
        />
      </Card>
      <Drawer
        title={selected ?? ""}
        width={640}
        open={selected !== null}
        onClose={() => setSelected(null)}
      >
        {detail.data && (
          <>
            <Descriptions column={1} bordered size="small">
              <Descriptions.Item label={t("pages.devices.name")}>{detail.data.name}</Descriptions.Item>
              <Descriptions.Item label={t("pages.devices.class")}>{detail.data.class}</Descriptions.Item>
              <Descriptions.Item label={t("pages.devices.zone")}>
                {detail.data.zone || "—"}
              </Descriptions.Item>
              <Descriptions.Item label={t("pages.devices.battery")}>
                {detail.data.battery_pct}%
              </Descriptions.Item>
              <Descriptions.Item label={t("pages.devices.capabilities")}>
                {detail.data.capabilities.map((c) => (
                  <Tag key={c.id}>
                    {c.id} ({c.kind})
                  </Tag>
                ))}
              </Descriptions.Item>
            </Descriptions>
            <Table
              style={{ marginTop: 16 }}
              rowKey="observed_at"
              loading={snapshots.isLoading}
              dataSource={snapshots.data ?? []}
              pagination={{ pageSize: 10, showSizeChanger: true, showTotal: (total) => t("common.total", { total }) }}
              size="small"
              columns={[
                {
                  title: "Observed",
                  dataIndex: "observed_at",
                  render: (v: string) => formatTimestamp(v, i18n.language ?? "en"),
                },
                { title: "Online", dataIndex: "online", render: (v: boolean) => String(v) },
                { title: "Battery", dataIndex: "battery_pct", render: (v: number) => `${v}%` },
                { title: "State", dataIndex: "state" },
              ]}
            />
          </>
        )}
      </Drawer>
    </>
  );
}
