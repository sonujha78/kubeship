{{/* Chart name, optionally overridden. */}}
{{- define "shortly.name" -}}
{{- default .Chart.Name .Values.nameOverride | trunc 63 | trimSuffix "-" }}
{{- end }}

{{/* Release-scoped name used as the prefix of every resource. */}}
{{- define "shortly.fullname" -}}
{{- if .Values.fullnameOverride }}
{{- .Values.fullnameOverride | trunc 63 | trimSuffix "-" }}
{{- else }}
{{- $name := default .Chart.Name .Values.nameOverride }}
{{- if contains $name .Release.Name }}
{{- .Release.Name | trunc 63 | trimSuffix "-" }}
{{- else }}
{{- printf "%s-%s" .Release.Name $name | trunc 63 | trimSuffix "-" }}
{{- end }}
{{- end }}
{{- end }}

{{/* Labels shared by every resource. */}}
{{- define "shortly.labels" -}}
helm.sh/chart: {{ printf "%s-%s" .Chart.Name .Chart.Version | replace "+" "_" | trunc 63 | trimSuffix "-" }}
app.kubernetes.io/name: {{ include "shortly.name" . }}
app.kubernetes.io/instance: {{ .Release.Name }}
app.kubernetes.io/managed-by: {{ .Release.Service }}
app.kubernetes.io/version: {{ .Chart.AppVersion | quote }}
{{- end }}

{{/* Labels of one component. Call with (dict "ctx" . "component" "api"). */}}
{{- define "shortly.componentLabels" -}}
{{ include "shortly.labels" .ctx }}
app.kubernetes.io/component: {{ .component }}
{{- end }}

{{/* Immutable selector labels of one component. Same call style. */}}
{{- define "shortly.selectorLabels" -}}
app.kubernetes.io/name: {{ include "shortly.name" .ctx }}
app.kubernetes.io/instance: {{ .ctx.Release.Name }}
app.kubernetes.io/component: {{ .component }}
{{- end }}

{{/* Name of the Secret that holds the PostgreSQL password. */}}
{{- define "shortly.postgresSecretName" -}}
{{- default (printf "%s-postgres" (include "shortly.fullname" .)) .Values.postgres.auth.existingSecret }}
{{- end }}
