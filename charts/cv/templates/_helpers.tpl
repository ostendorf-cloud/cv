{{/* SPDX-License-Identifier: LicenseRef-Proprietary */}}

{{- define "cv.name" -}}
{{- default .Chart.Name .Values.nameOverride | trunc 63 | trimSuffix "-" }}
{{- end }}

{{- define "cv.fullname" -}}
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

{{- define "cv.chart" -}}
{{- printf "%s-%s" .Chart.Name .Chart.Version | replace "+" "_" | trunc 63 | trimSuffix "-" }}
{{- end }}

{{/* The name of a resource of a component, at most 63 characters whatever the component. Argument: dict "root" . "component" "api" */}}
{{- define "cv.componentName" -}}
{{- $room := sub 62 (len .component) | int }}
{{- printf "%s-%s" (include "cv.fullname" .root | trunc $room | trimSuffix "-") .component }}
{{- end }}

{{/* Selector labels. Argument: dict "root" . "component" "api" */}}
{{- define "cv.selectorLabels" -}}
app.kubernetes.io/name: {{ include "cv.name" .root }}
app.kubernetes.io/instance: {{ .root.Release.Name }}
app.kubernetes.io/component: {{ .component }}
{{- end }}

{{/* All labels. Argument: dict "root" . "component" "api" */}}
{{- define "cv.labels" -}}
helm.sh/chart: {{ include "cv.chart" .root }}
{{ include "cv.selectorLabels" . }}
app.kubernetes.io/version: {{ .root.Chart.AppVersion | quote }}
app.kubernetes.io/managed-by: {{ .root.Release.Service }}
{{- end }}

{{/* The image reference. Argument: the root context. */}}
{{- define "cv.image" -}}
{{- if .Values.imageDigest -}}
{{ .Values.imageRepository }}@{{ .Values.imageDigest }}
{{- else -}}
{{ .Values.imageRepository }}:{{ default .Chart.AppVersion .Values.imageTag }}
{{- end -}}
{{- end }}

{{/* The name of the ServiceAccount. Argument: the root context. */}}
{{- define "cv.serviceAccountName" -}}
{{- if .Values.serviceAccountCreate -}}
{{- default (include "cv.componentName" (dict "root" . "component" "api")) .Values.serviceAccountName }}
{{- else -}}
{{- default "default" .Values.serviceAccountName }}
{{- end -}}
{{- end }}

{{/* The path prefix of the service without a trailing slash: empty for the root. */}}
{{- define "cv.path" -}}
{{- trimSuffix "/" (default "" .Values.ingressPath) -}}
{{- end }}

{{/* The path of an Ingress or HTTPRoute rule: `/` for the root. */}}
{{- define "cv.rulePath" -}}
{{- default "/" (include "cv.path" .) -}}
{{- end }}

{{/* The public address of the service: https, its host and its path. Empty without a host. */}}
{{- define "cv.publicUrl" -}}
{{- if .Values.ingressHost -}}
{{- printf "https://%s%s" .Values.ingressHost (include "cv.path" .) -}}
{{- end -}}
{{- end }}

{{/*
The security context of the pod. With `hardeningEnabled` the fixed hardened context, else the value `podSecurityContext`.
The result is empty when that value is empty. Argument: the root context.
*/}}
{{- define "cv.podSecurityContext" -}}
{{- if .Values.hardeningEnabled -}}
fsGroup: 65532
runAsGroup: 65532
runAsNonRoot: true
runAsUser: 65532
seccompProfile:
  type: RuntimeDefault
{{- else if .Values.podSecurityContext -}}
{{ toYaml .Values.podSecurityContext }}
{{- end -}}
{{- end }}

{{/*
The security context of the container. With `hardeningEnabled` the fixed hardened context, else the value `securityContext`.
The result is empty when that value is empty. Argument: the root context.
*/}}
{{- define "cv.securityContext" -}}
{{- if .Values.hardeningEnabled -}}
allowPrivilegeEscalation: false
capabilities:
  drop:
  - ALL
readOnlyRootFilesystem: true
{{- else if .Values.securityContext -}}
{{ toYaml .Values.securityContext }}
{{- end -}}
{{- end }}
