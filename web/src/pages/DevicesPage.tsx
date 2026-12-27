// Copyright (C) 2026 NereidAI
// SPDX-License-Identifier: Apache-2.0

import { useState } from "react";
import { useQuery } from "@tanstack/react-query";
import { Card, Descriptions, Drawer, Progress, Table, Tag } from "antd";
import { useTranslation } from "react-i18next";

import PageHeader from "../components/PageHeader";
import { getDevice, listDeviceSnapshots, listDevices } from "../api/client";
import { formatTimestamp } from "../utils/formatTime";
import type { Device } from "../types";

/** Device ledger: capabilities, zones, online state, and battery. */
export default function DevicesPage() {
  const { t, i18n } = useTranslation();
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

  return (
    <>
      <PageHeader title={t("nav.devices")} helpId="devices" />
      <Card>
        <Table
          rowKey="id"
          loading={devices.isLoading}
          dataSource={devices.data ?? []}
          locale={{ emptyText: t("pages.devices.empty") }}
          onRow={(record: Device) => ({
            onClick: () => setSelected(record.id),
            style: { cursor: "pointer" },
          })}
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
              pagination={false}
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
