{{- define "cnpg-monthly-copy.labels" -}}
app.kubernetes.io/name: cnpg-monthly-copy
app.kubernetes.io/instance: {{ .Release.Name }}
app.kubernetes.io/managed-by: {{ .Release.Service }}
{{- with .Values.commonLabels }}
{{ toYaml . }}
{{- end }}
{{- end -}}

{{- define "cnpg-monthly-copy.image" -}}
{{ .Values.image.repository }}:{{ .Values.image.tag | default .Chart.AppVersion }}{{ with .Values.image.digest }}@{{ . }}{{ end }}
{{- end -}}

{{/* Every copies[] entry with `defaults` merged under it and the derived
values filled in, as a JSON array: jobName, serviceAccount, sourceURL,
destinationURL, serverName. */}}
{{- define "cnpg-monthly-copy.resolved" -}}
{{- $out := list }}
{{- range $d := .Values.copies }}
{{- $e := mergeOverwrite (deepCopy $.Values.defaults) (deepCopy $d) }}
{{- $s := $e.source }}
{{- $prefix := $s.prefix | default (printf "%s/%s/" $.Release.Namespace $e.cluster) }}
{{- $dprefix := $e.destination.prefix | default $prefix }}
{{- $server := $s.serverName | default "" }}
{{- if and (not $server) $s.generation }}{{ $server = printf "%s-pg-%s" $s.project $s.generation }}{{ end }}
{{- $_ := set $e "jobName" (printf "%s-monthly-copy" $e.cluster) }}
{{- $_ := set $e "serviceAccount" ($e.serviceAccount | default (printf "%s-restore" $e.cluster)) }}
{{- $_ := set $e "serverName" $server }}
{{- $_ := set $e "prefix" $prefix }}
{{- $_ := set $e "destinationPrefix" $dprefix }}
{{- $_ := set $e "sourceURL" (printf "s3://%s/%s" $s.bucket (trimSuffix "/" $prefix)) }}
{{- $_ := set $e "destinationURL" (printf "s3://%s/%s" $e.destination.bucket (trimSuffix "/" $dprefix)) }}
{{- $out = append $out $e }}
{{- end }}
{{- toJson $out }}
{{- end -}}
