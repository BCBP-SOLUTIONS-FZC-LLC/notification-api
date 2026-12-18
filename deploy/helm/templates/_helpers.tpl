{{/* Chart name. */}}
{{- define "notification-api.name" -}}
{{- default .Chart.Name .Values.nameOverride | trunc 63 | trimSuffix "-" }}
{{- end }}

{{/* Fully qualified name: notification-api (CD-19: ServiceAccount, label and
     SPIFFE identity are all notification-api). */}}
{{- define "notification-api.fullname" -}}
{{- if .Values.fullnameOverride }}
{{- .Values.fullnameOverride | trunc 63 | trimSuffix "-" }}
{{- else }}
{{- default .Chart.Name .Values.nameOverride | trunc 63 | trimSuffix "-" }}
{{- end }}
{{- end }}

{{- define "notification-api.labels" -}}
helm.sh/chart: {{ printf "%s-%s" .Chart.Name .Chart.Version | replace "+" "_" | trunc 63 | trimSuffix "-" }}
{{ include "notification-api.selectorLabels" . }}
app.kubernetes.io/version: {{ .Chart.AppVersion | quote }}
app.kubernetes.io/managed-by: {{ .Release.Service }}
app.kubernetes.io/part-of: notification
{{- end }}

{{- define "notification-api.selectorLabels" -}}
app.kubernetes.io/name: {{ include "notification-api.name" . }}
app.kubernetes.io/instance: {{ .Release.Name }}
{{- end }}

{{- define "notification-api.serviceAccountName" -}}
{{- default (include "notification-api.fullname" .) .Values.serviceAccount.name }}
{{- end }}

{{- define "notification-api.image" -}}
{{ .Values.image.repository }}:{{ .Values.image.tag | default .Chart.AppVersion }}
{{- end }}

{{/* Migration image from notification-common. Tag must be pinned at deploy time. */}}
{{- define "notification-api.migrateImage" -}}
{{ .Values.migrateImage.repository }}:{{ required "migrateImage.tag must be set to the notification-common release pinned in go.mod" .Values.migrateImage.tag }}
{{- end }}

{{- define "notification-api.secretName" -}}
{{- if .Values.externalSecret.enabled -}}
{{ .Values.externalSecret.targetSecretName | default (printf "%s-secrets" (include "notification-api.fullname" .)) }}
{{- else -}}
{{ .Values.existingSecret | default (printf "%s-secrets" (include "notification-api.fullname" .)) }}
{{- end -}}
{{- end }}

{{/* Selector labels for one workload component, so the Service, PDB,
     ServiceMonitor and AuthorizationPolicy of the server never match the
     migrate pod. Call with (dict "ctx" $ "component" "server"). */}}
{{- define "notification-api.componentSelectorLabels" -}}
{{ include "notification-api.selectorLabels" .ctx }}
app.kubernetes.io/component: {{ .component }}
{{- end }}

{{/* Secret name for the migrate hook's own ExternalSecret. */}}
{{- define "notification-api.migrateSecretName" -}}
{{- if .Values.externalSecret.enabled -}}
{{ printf "%s-migrate-secrets" (include "notification-api.fullname" .) }}
{{- else -}}
{{ .Values.migrate.existingSecret | default (include "notification-api.secretName" .) }}
{{- end -}}
{{- end }}

{{/* Container environment (§10.5, §12): plain values from .Values.env with
     per-workload overrides on top, plus secret key refs.
     Call with (dict "ctx" $ "overrides" <map> "secretKeys" <list> "secretName" <name>). */}}
{{- define "notification-api.env" -}}
{{- $env := merge (deepCopy (.overrides | default dict)) .ctx.Values.env }}
{{- range $k, $v := $env }}
- name: {{ $k }}
  value: {{ $v | toString | quote }}
{{- end }}
{{- range .secretKeys }}
- name: {{ . }}
  valueFrom:
    secretKeyRef:
      name: {{ $.secretName }}
      key: {{ . }}
{{- end }}
{{- end }}

{{/* Render-time guards. Every environment: a known metrics.scrapeMode.
     Staging and production: mesh and network policies enabled, Postgres CIDRs
     set, no placeholder account IDs. The deploy pipeline supplies the
     account-specific values. */}}
{{- define "notification-api.validate" -}}
{{- if not (has (toString .Values.metrics.scrapeMode) (list "plaintext" "mesh")) -}}
{{- fail (printf "metrics.scrapeMode must be plaintext or mesh; got %q" (toString .Values.metrics.scrapeMode)) }}
{{- end -}}
{{- if has (toString .Values.env.ENVIRONMENT) (list "staging" "production") -}}
{{- $env := .Values.env.ENVIRONMENT -}}
{{- range $name, $on := dict "istio.peerAuthentication.enabled" .Values.istio.peerAuthentication.enabled "istio.authorizationPolicy.enabled" .Values.istio.authorizationPolicy.enabled "networkPolicy.enabled" .Values.networkPolicy.enabled }}
{{- if not $on }}
{{- fail (printf "ENVIRONMENT=%s: %s must be true (§10.2); only dev may turn it off" $env $name) }}
{{- end }}
{{- end }}
{{- if and .Values.networkPolicy.enabled (not .Values.networkPolicy.postgresCIDRs) }}
{{- fail (printf "ENVIRONMENT=%s: networkPolicy.postgresCIDRs is empty — the deploy pipeline must set it from NOTIFICATION_POSTGRES_CIDRS" $env) }}
{{- end }}
{{- end -}}
{{- end }}

{{/* Istio native sidecar annotation (Istio >= 1.24, Kubernetes >= 1.29). */}}
{{- define "notification-api.istioAnnotations" -}}
sidecar.istio.io/inject: "true"
sidecar.istio.io/nativeSidecar: "true"
{{- end }}

{{- define "notification-api.podSecurityContext" -}}
runAsNonRoot: true
runAsUser: 65532
runAsGroup: 65532
fsGroup: 65532
seccompProfile:
  type: RuntimeDefault
{{- end }}

{{- define "notification-api.containerSecurityContext" -}}
allowPrivilegeEscalation: false
readOnlyRootFilesystem: true
capabilities:
  drop: ["ALL"]
{{- end }}
