{{/* Labels on every rendered object: the chart's own, then the caller's. */}}
{{- define "cnpg-platform.labels" -}}
app.kubernetes.io/name: cnpg-platform
app.kubernetes.io/instance: {{ .Release.Name }}
app.kubernetes.io/managed-by: {{ .Release.Service }}
{{- with .Values.commonLabels }}
{{ toYaml . }}
{{- end }}
{{- end -}}

{{/* The variables the guard's two policies read from the parameter ConfigMap:
this namespace's entry, each list empty when it has none. */}}
{{- define "cnpg-platform.guardVariables" -}}
- name: ns
  expression: "namespaceObject.metadata.name"
{{- range list "prefixes" "platformRoles" "slotRoles" "databases" "owners" }}
- name: {{ . }}
  expression: "has(params.data) && (variables.ns + '.{{ . }}') in params.data ? params.data[variables.ns + '.{{ . }}'].split(',') : []"
{{- end }}
- name: people
  expression: "has(params.data) && (variables.ns + '.people') in params.data ? params.data[variables.ns + '.people'] : ''"
- name: reserved
  expression: "variables.platformRoles + variables.slotRoles + (variables.people == '' ? [] : [variables.people + '_admin', variables.people + '_observer', variables.people + '_read'])"
{{- end -}}

{{/* Annotations: commonAnnotations, then the object's own. Empty renders nothing. */}}
{{- define "cnpg-platform.annotations" -}}
{{- $a := merge (dict) (.own | default dict) (.root.Values.commonAnnotations | default dict) -}}
{{- with $a -}}
annotations:
  {{- toYaml . | nindent 2 }}
{{- end }}
{{- end -}}
