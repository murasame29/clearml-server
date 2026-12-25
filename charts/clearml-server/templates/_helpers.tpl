{{- define "clearml-server.name" -}}
{{- default .Chart.Name .Values.nameOverride | trunc 63 | trimSuffix "-" -}}
{{- end -}}

{{- define "clearml-server.fullname" -}}
{{- if .Values.fullnameOverride -}}
{{- .Values.fullnameOverride | trunc 63 | trimSuffix "-" -}}
{{- else if contains (include "clearml-server.name" .) .Release.Name -}}
{{- .Release.Name | trunc 63 | trimSuffix "-" -}}
{{- else -}}
{{- printf "%s-%s" .Release.Name (include "clearml-server.name" .) | trunc 63 | trimSuffix "-" -}}
{{- end -}}
{{- end -}}

{{- define "clearml-server.serviceAccountName" -}}
{{- if .Values.serviceAccount.create -}}
{{- default (include "clearml-server.fullname" .) .Values.serviceAccount.name -}}
{{- else -}}
{{- default "default" .Values.serviceAccount.name -}}
{{- end -}}
{{- end -}}

{{- define "clearml-server.labels" -}}
helm.sh/chart: {{ printf "%s-%s" .Chart.Name .Chart.Version | replace "+" "_" | trunc 63 | trimSuffix "-" }}
app.kubernetes.io/name: {{ include "clearml-server.name" . }}
app.kubernetes.io/instance: {{ .Release.Name }}
app.kubernetes.io/version: {{ .Chart.AppVersion | quote }}
app.kubernetes.io/managed-by: {{ .Release.Service }}
{{- end -}}

{{- define "clearml-server.selectorLabels" -}}
app.kubernetes.io/name: {{ include "clearml-server.name" .root }}
app.kubernetes.io/instance: {{ .root.Release.Name }}
app.kubernetes.io/component: {{ .component }}
{{- end -}}

{{- define "clearml-server.image" -}}
{{- printf "%s/%s:%s" .root.Values.global.imageRegistry .cfg.image.repository (default .root.Chart.AppVersion .cfg.image.tag) -}}
{{- end -}}

{{/* global.env entries; a map value is rendered as valueFrom. */}}
{{- define "clearml-server.globalEnv" -}}
{{- range $k, $v := .Values.global.env }}
- name: {{ $k }}
  {{- if kindIs "map" $v }}
  valueFrom:
    {{- toYaml $v | nindent 4 }}
  {{- else }}
  value: {{ $v | quote }}
  {{- end }}
{{- end }}
{{- end -}}

{{/* Context: root, global (bool), extra (list). Renders env list items, or nothing. */}}
{{- define "clearml-server.env" -}}
{{- if .global }}{{ include "clearml-server.globalEnv" .root }}{{ end }}
{{- if .extra }}
{{ toYaml .extra }}
{{- end }}
{{- end -}}

{{/* Fileserver auth mode and internal delete secret, set once in fileserverAuth and passed to fileserver and async-delete. Context: root, secret (bool). */}}
{{- define "clearml-server.fileserverAuthEnv" -}}
- name: CLEARML__fileserver__auth__enabled
  value: {{ .root.Values.fileserverAuth.enabled | quote }}
{{- if and .root.Values.fileserverAuth.enabled .secret }}
{{- $name := required "fileserverAuth.internalDeleteSecret.existingSecret is required when fileserverAuth.enabled and async-delete is on" .root.Values.fileserverAuth.internalDeleteSecret.existingSecret }}
- name: CLEARML__fileserver__internal__delete_secret
  valueFrom:
    secretKeyRef:
      name: {{ $name }}
      key: {{ .root.Values.fileserverAuth.internalDeleteSecret.key }}
{{- end }}
{{- end -}}

{{/* Pod template shared by all components. Context: root, component, cfg, name, port, env (list), envFrom (list), args, probe (map), mounts, volumes. */}}
{{- define "clearml-server.podTemplate" -}}
metadata:
  labels:
    {{- include "clearml-server.selectorLabels" . | nindent 4 }}
    app.kubernetes.io/version: {{ .root.Chart.AppVersion | quote }}
    {{- with .cfg.podLabels }}{{ toYaml . | nindent 4 }}{{ end }}
  {{- with .cfg.podAnnotations }}
  annotations:
    {{- toYaml . | nindent 4 }}
  {{- end }}
spec:
  serviceAccountName: {{ default (include "clearml-server.serviceAccountName" .root) .serviceAccountName }}
  automountServiceAccountToken: {{ .root.Values.serviceAccount.automountServiceAccountToken }}
  {{- with .root.Values.global.imagePullSecrets }}
  imagePullSecrets:
    {{- toYaml . | nindent 4 }}
  {{- end }}
  securityContext:
    {{- toYaml .cfg.podSecurityContext | nindent 4 }}
  containers:
    - name: {{ .component }}
      image: {{ include "clearml-server.image" . | quote }}
      imagePullPolicy: {{ .root.Values.global.imagePullPolicy }}
      securityContext:
        {{- toYaml .cfg.securityContext | nindent 8 }}
      {{- with .args }}
      args:
        {{- toYaml . | nindent 8 }}
      {{- end }}
      {{- if .port }}
      ports:
        - name: http
          containerPort: {{ .port }}
      {{- end }}
      {{- with .env }}
      env:
        {{- . | nindent 8 }}
      {{- end }}
      {{- with .envFrom }}
      envFrom:
        {{- toYaml . | nindent 8 }}
      {{- end }}
      {{- if .probe }}
      livenessProbe:
        httpGet:
          path: {{ .probe.path }}
          port: http
        initialDelaySeconds: 10
        periodSeconds: 15
      readinessProbe:
        httpGet:
          path: {{ .probe.path }}
          port: http
        periodSeconds: 10
      startupProbe:
        httpGet:
          path: {{ .probe.path }}
          port: http
        periodSeconds: 5
        failureThreshold: 60
      {{- end }}
      {{- with .cfg.resources }}
      resources:
        {{- toYaml . | nindent 8 }}
      {{- end }}
      volumeMounts:
        - name: tmp
          mountPath: /tmp
        {{- with .mounts }}
        {{- toYaml . | nindent 8 }}
        {{- end }}
        {{- with .cfg.extraVolumeMounts }}
        {{- toYaml . | nindent 8 }}
        {{- end }}
  volumes:
    - name: tmp
      emptyDir: {}
    {{- with .volumes }}
    {{- toYaml . | nindent 4 }}
    {{- end }}
    {{- with .cfg.extraVolumes }}
    {{- toYaml . | nindent 4 }}
    {{- end }}
  {{- with .cfg.nodeSelector }}
  nodeSelector:
    {{- toYaml . | nindent 4 }}
  {{- end }}
  {{- with .cfg.affinity }}
  affinity:
    {{- toYaml . | nindent 4 }}
  {{- end }}
  {{- with .cfg.tolerations }}
  tolerations:
    {{- toYaml . | nindent 4 }}
  {{- end }}
{{- end -}}
