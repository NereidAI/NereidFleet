// Copyright (C) 2026 NereidAI
// SPDX-License-Identifier: Apache-2.0

import { Button, Result } from "antd";
import { useNavigate } from "react-router-dom";
import { useTranslation } from "react-i18next";

/** Fallback for unknown routes inside the authenticated shell. */
export default function NotFoundPage() {
  const { t } = useTranslation();
  const navigate = useNavigate();
  return (
    <Result
      status="404"
      title={t("pages.notFound.title")}
      subTitle={t("pages.notFound.body")}
      extra={
        <Button type="primary" onClick={() => navigate("/")}>
          {t("pages.notFound.home")}
        </Button>
      }
    />
  );
}
