#!/usr/bin/env bash
# Copyright (C) 2026 NereidAI
# SPDX-License-Identifier: Apache-2.0
#
# Offline Helm render contract tests: valid renders pass; missing SSO secrets,
# missing CNPG password, and invalid callback paths fail closed.

set -euo pipefail

CHART_DIR="$(cd "$(dirname "$0")/.." && pwd)"
BASE_ARGS=(--set sso.mode=ns --set sso.nsBaseUrl=https://sphere.example.org \
  --set sso.clientSecret=client-secret --set sso.sessionSecret=session-secret \
  --set postgresql.mode=cnpg --set postgresql.password=pg-secret)

expect_ok() {
  local name="$1"; shift
  if ! helm template nereidfleet "$CHART_DIR" "$@" >/dev/null; then
    echo "FAIL: expected render to succeed: $name" >&2
    exit 1
  fi
  echo "ok: $name"
}

expect_fail() {
  local name="$1"; shift
  if helm template nereidfleet "$CHART_DIR" "$@" >/dev/null 2>&1; then
    echo "FAIL: expected render to fail: $name" >&2
    exit 1
  fi
  echo "ok: $name rejected"
}

expect_fail "defaults missing required secrets"
expect_ok "values-example" -f "$CHART_DIR/values-example.yaml"
expect_ok "explicit ns + cnpg" "${BASE_ARGS[@]}"

expect_fail "missing ns base url" --set sso.mode=ns --set sso.nsBaseUrl= \
  --set sso.clientSecret=client-secret --set sso.sessionSecret=session-secret \
  --set postgresql.password=pg-secret
expect_fail "missing ns client secret" --set sso.mode=ns \
  --set sso.nsBaseUrl=https://sphere.example.org --set sso.clientSecret= \
  --set sso.sessionSecret=session-secret --set postgresql.password=pg-secret
expect_fail "missing session secret" --set sso.mode=ns \
  --set sso.nsBaseUrl=https://sphere.example.org --set sso.clientSecret=client-secret \
  --set sso.sessionSecret= --set postgresql.password=pg-secret
expect_fail "missing cnpg password" --set sso.mode=ns \
  --set sso.nsBaseUrl=https://sphere.example.org --set sso.clientSecret=client-secret \
  --set sso.sessionSecret=session-secret --set postgresql.mode=cnpg --set postgresql.password=
expect_fail "double-slash callback path" "${BASE_ARGS[@]}" --set sso.callbackPath=//evil.example/cb
expect_fail "absolute callback path" "${BASE_ARGS[@]}" --set sso.callbackPath=https://evil.example/cb
