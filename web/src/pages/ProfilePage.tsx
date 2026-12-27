// Copyright (C) 2026 NereidAI
// SPDX-License-Identifier: Apache-2.0

import { Card, Descriptions, Tag } from "antd";
import { useTranslation } from "react-i18next";

import PageHeader from "../components/PageHeader";
import { useAuth } from "../store/auth";

/** Current session identity from GET /v1/auth/me. */
export default function ProfilePage() {
  const { me } = useAuth();
  const { t } = useTranslation();

  if (!me) return null;
  return (
    <>
      <PageHeader title={t("nav.profile")} helpId="sso" />
      <Card>
        <Descriptions column={1}>
          <Descriptions.Item label={t("pages.profile.subject")}>{me.sub}</Descriptions.Item>
          <Descriptions.Item label={t("pages.profile.username")}>
            {me.preferred_username || "—"}
          </Descriptions.Item>
          <Descriptions.Item label={t("pages.profile.name")}>{me.name || "—"}</Descriptions.Item>
          <Descriptions.Item label={t("pages.profile.email")}>{me.email || "—"}</Descriptions.Item>
          <Descriptions.Item label={t("pages.profile.roles")}>
            {me.roles.map((role) => (
              <Tag key={role}>{role}</Tag>
            ))}
          </Descriptions.Item>
          <Descriptions.Item label={t("pages.profile.authMode")}>{me.mode}</Descriptions.Item>
        </Descriptions>
      </Card>
    </>
  );
}
