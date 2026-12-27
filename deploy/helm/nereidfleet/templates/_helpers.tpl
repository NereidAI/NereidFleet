# Copyright (C) 2026 NereidAI
# SPDX-License-Identifier: Apache-2.0

{{- define "nereidfleet.labels" -}}
app.kubernetes.io/name: nereidfleet
app.kubernetes.io/instance: {{ .Release.Name }}
app.kubernetes.io/managed-by: {{ .Release.Service }}
{{- end -}}

{{- define "nereidfleet.databaseURL" -}}
{{- if eq .Values.postgresql.mode "cnpg" -}}
postgres://$(DB_USER):$(DB_PASSWORD)@{{ .Release.Name }}-postgresql-rw:5432/$(DB_NAME)?sslmode=disable
{{- else -}}
{{ .Values.postgresql.externalDSN }}
{{- end -}}
{{- end -}}

{{- define "nereidfleet.dbEnv" -}}
{{- if eq .Values.postgresql.mode "cnpg" }}
- name: DB_USER
  valueFrom:
    secretKeyRef:
      name: {{ .Release.Name }}-pg-creds
      key: username
- name: DB_PASSWORD
  valueFrom:
    secretKeyRef:
      name: {{ .Release.Name }}-pg-creds
      key: password
- name: DB_NAME
  valueFrom:
    secretKeyRef:
      name: {{ .Release.Name }}-pg-creds
      key: database
{{- end }}
- name: NEREIDFLEET_DATABASE_URL
  value: {{ include "nereidfleet.databaseURL" . | quote }}
{{- end -}}
