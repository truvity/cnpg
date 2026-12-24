{{/* What a schema cannot say. Every rule has a fixture under
tests/invalid/cnpg-monthly-copy/. */}}
{{- define "cnpg-monthly-copy.validate" -}}
{{- $seen := dict }}
{{- range $i, $e := include "cnpg-monthly-copy.resolved" . | fromJsonArray }}
{{- $id := printf "copies[%d] (%s)" $i $e.cluster }}
{{- if not $e.region }}{{ fail (printf "%s: region is required (defaults.region or on the entry)" $id) }}{{ end }}
{{- if gt (len $e.jobName) 52 }}{{ fail (printf "%s: the CronJob name %q is longer than 52 characters" $id $e.jobName) }}{{ end }}
{{- if hasKey $seen $e.cluster }}{{ fail (printf "%s: the cluster is listed twice" $id) }}{{ end }}
{{- $_ := set $seen $e.cluster true }}
{{- if not $e.serverName }}{{ fail (printf "%s: source.serverName, or source.project and source.generation, is required" $id) }}{{ end }}
{{- if and $e.source.serverName $e.source.generation }}{{ fail (printf "%s: source.serverName and source.generation are two spellings of one value: set one" $id) }}{{ end }}
{{- if or (and $e.source.generation (not $e.source.project)) (and $e.source.project (not $e.source.generation)) }}{{ fail (printf "%s: source.project and source.generation go together" $id) }}{{ end }}
{{- range $p := list $e.prefix $e.destinationPrefix }}
{{- if or (not (hasSuffix "/" $p)) (hasPrefix "/" $p) (contains "*" $p) (contains "?" $p) }}{{ fail (printf "%s: prefix %q must be <namespace>/<cluster>/: no leading slash, a trailing one, no glob" $id $p) }}{{ end }}
{{- end }}
{{- if eq $e.source.bucket $e.destination.bucket }}{{ fail (printf "%s: the destination bucket is the source bucket; the copy needs a bucket whose lock and lifecycle are its own" $id) }}{{ end }}
{{- end }}
{{- end -}}
