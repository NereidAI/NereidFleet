// Copyright (C) 2026 NereidAI
// SPDX-License-Identifier: Apache-2.0

import { useQuery } from "@tanstack/react-query";
import { Card, Descriptions, Form, Select, Typography } from "antd";
import { useTranslation } from "react-i18next";

import PageHeader from "../components/PageHeader";
import { fetchHealth } from "../api/client";
import { useAuth } from "../store/auth";

/** Runtime settings: language, auth mode, backend health, and version. */
export default function SettingsPage() {
  const { me } = useAuth();
  const { t, i18n } = useTranslation();
  const health = useQuery({ queryKey: ["health"], queryFn: fetchHealth, retry: false });
  const language = i18n.language?.startsWith("zh") ? "zh" : "en";

  return (
    <>
      <PageHeader title={t("nav.settings")} helpId="sso" />
      <Card>
        <Descriptions column={1}>
          <Descriptions.Item label={t("pages.settings.authMode")}>{me?.mode ?? "—"}</Descriptions.Item>
          <Descriptions.Item label={t("pages.settings.backend")}>
            {health.isSuccess ? `${health.data.status} (:8090)` : t("common.unreachable")}
          </Descriptions.Item>
          <Descriptions.Item label={t("pages.settings.version")}>
            {import.meta.env.VITE_APP_VERSION ?? "dev"}
          </Descriptions.Item>
          <Descriptions.Item label={t("pages.settings.sso")}>
            {t("pages.settings.ssoBody")}
          </Descriptions.Item>
        </Descriptions>
        <Form layout="vertical" style={{ marginTop: 16 }}>
          <Form.Item
            label={t("pages.settings.language")}
            extra={<Typography.Text type="secondary">{t("pages.settings.languageHint")}</Typography.Text>}
          >
            <Select
              value={language}
              onChange={(value) => void i18n.changeLanguage(value)}
              options={[
                { value: "en", label: "English" },
                { value: "zh", label: "中文" },
              ]}
              style={{ width: 160 }}
            />
          </Form.Item>
        </Form>
      </Card>
    </>
  );
}
