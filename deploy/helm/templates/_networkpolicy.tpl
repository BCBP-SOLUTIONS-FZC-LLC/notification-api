{{/* NetworkPolicy egress rules shared by the server and migrate policies (§10.2). */}}
{{- define "notification-api.np.dns" -}}
# DNS.
- to:
    - namespaceSelector:
        matchLabels:
          kubernetes.io/metadata.name: kube-system
  ports:
    - { port: 53, protocol: UDP }
    - { port: 53, protocol: TCP }
{{- end }}

{{- define "notification-api.np.istiod" -}}
# Istio sidecar: xDS and certificates from istiod.
- to:
    - namespaceSelector:
        matchLabels:
          kubernetes.io/metadata.name: {{ .Values.networkPolicy.istioNamespace }}
      podSelector:
        matchLabels:
          app: istiod
  ports:
    - { port: 15012, protocol: TCP }
{{- end }}

{{- define "notification-api.np.postgresTo" -}}
{{- with .Values.networkPolicy.postgresCIDRs -}}
to:
{{- range . }}
  - ipBlock: { cidr: {{ . | quote }} }
{{- end }}
{{- end }}
{{- end }}

{{- define "notification-api.np.valkey" -}}
# Valkey/Redis: unread-count cache (§6, U-3).
- to:
    - namespaceSelector:
        matchLabels:
          kubernetes.io/metadata.name: {{ .Values.networkPolicy.valkeyNamespace }}
      podSelector:
        matchLabels:
          {{- toYaml .Values.networkPolicy.valkeyPodLabels | nindent 10 }}
  ports:
    - { port: {{ .Values.networkPolicy.valkeyPort }}, protocol: TCP }
{{- end }}

{{- define "notification-api.np.openbao" -}}
# OpenBao: Slack bot token storage (T-5, T-7, CB-1).
- to:
    - namespaceSelector:
        matchLabels:
          kubernetes.io/metadata.name: {{ .Values.networkPolicy.openBaoNamespace }}
      podSelector:
        matchLabels:
          {{- toYaml .Values.networkPolicy.openBaoPodLabels | nindent 10 }}
  ports:
    - { port: {{ .Values.networkPolicy.openBaoPort }}, protocol: TCP }
{{- end }}

{{- define "notification-api.np.observability" -}}
# OTel collector (traces).
- to:
    - namespaceSelector:
        matchLabels:
          kubernetes.io/metadata.name: {{ .Values.networkPolicy.observabilityNamespace }}
  ports:
    - { port: 4317, protocol: TCP }
{{- end }}

{{- define "notification-api.np.https" -}}
# HTTPS out to public addresses: Slack API, Teams/Microsoft OAuth.
- to:
    - ipBlock:
        cidr: 0.0.0.0/0
        except: [10.0.0.0/8, 172.16.0.0/12, 192.168.0.0/16]
  ports:
    - { port: 443, protocol: TCP }
{{- with .Values.networkPolicy.egressGateway }}
{{- if .namespace }}
# Mesh egress gateway.
- to:
    - namespaceSelector:
        matchLabels:
          kubernetes.io/metadata.name: {{ .namespace }}
      {{- with .podLabels }}
      podSelector:
        matchLabels:
          {{- toYaml . | nindent 10 }}
      {{- end }}
  ports:
    - { port: 443, protocol: TCP }
{{- end }}
{{- end }}
{{- end }}
