{{/*
Full name for the primary database's object.
Truncated to 63 chars for DNS-label compliance. PostgreSQL names may
carry underscores; Kubernetes names may not, so the metadata name is
slugged while spec.name stays verbatim.
*/}}
{{- define "cnpg-database.fullname" -}}
{{- printf "%s-%s" .Values.clusterName (.Values.databaseName | replace "_" "-") | trunc 63 | trimSuffix "-" -}}
{{- end -}}

{{/* The namespace every object is rendered into (the release namespace). */}}
{{- define "cnpg-database.namespace" -}}
{{- .Release.Namespace -}}
{{- end -}}

{{/* The default client-certificate issuer: the naming contract with the platform. */}}
{{- define "cnpg-database.defaultIssuer" -}}
{{- printf "cnpg-%s-%s" .Release.Namespace .Values.clusterName -}}
{{- end -}}

{{/*
The slot of a platform database release (values `slot`), as JSON: on, the
database <component>_<lane>, its two roles <database>_owner and
<database>_app, and the Kubernetes name stem <clusterName>-<component>-<lane>.
"-" becomes "_" in the PostgreSQL names. Nothing is cut: the guard refuses a
name over 63 characters. {"on": false} when slot.component is empty.
*/}}
{{- define "cnpg-database.slot" -}}
{{- $s := .Values.slot | default dict -}}
{{- if not $s.component -}}
{"on": false}
{{- else -}}
{{- if not $s.lane }}{{ fail "slot.lane is required when slot.component is set" }}{{ end -}}
{{- range $k := list "component" "lane" }}
{{- if not (regexMatch "^[a-z][a-z0-9-]*[a-z0-9]$|^[a-z]$" (get $s $k)) }}
{{- fail (printf "slot.%s %q must be lower-case letters, digits and -, starting with a letter" $k (get $s $k)) }}
{{- end }}
{{- end -}}
{{- $db := printf "%s_%s" $s.component $s.lane | replace "-" "_" -}}
{{- if gt (len (printf "%s_owner" $db)) 63 }}
{{- fail (printf "slot %s/%s: the role %s_owner is %d characters, over PostgreSQL's 63; names are refused, never cut (shorten the component or the lane)" $s.component $s.lane $db (len (printf "%s_owner" $db))) }}
{{- end -}}
{{- if and $s.locale (not (regexMatch "^[A-Za-z][A-Za-z0-9_]*([.][A-Za-z0-9-]+)?(@[A-Za-z0-9]+)?$" $s.locale)) -}}
{{- fail (printf "slot.locale %q is not a locale name such as en_US.UTF-8" $s.locale) -}}
{{- end -}}
{{- dict "on" true "locale" ($s.locale | default "") "component" $s.component "lane" $s.lane "database" $db "owner" (printf "%s_owner" $db) "app" (printf "%s_app" $db) "stem" (printf "%s-%s-%s" .Values.clusterName $s.component $s.lane) "auth" ($s.auth | default "certificate") | toJson -}}
{{- end -}}
{{- end -}}

{{/*
The values every template reads, as JSON {databaseName, owner, roles}: the
given ones, or in slot mode the slot's database and owner, and its two roles
appended to roles[]. reclaimPolicy fills every role's
databaseRoleReclaimPolicy that is not set.
*/}}
{{- define "cnpg-database.effective" -}}
{{- $v := .Values -}}
{{- $slot := include "cnpg-database.slot" . | fromJson -}}
{{- $roles := list -}}
{{- range $v.roles | default list }}{{ $roles = append $roles (deepCopy .) }}{{ end -}}
{{- $databaseName := $v.databaseName | default "" -}}
{{- $owner := $v.owner -}}
{{- if $slot.on -}}
{{- if $v.databaseName }}{{ fail "slot and databaseName are alternatives: the slot derives the database name" }}{{ end -}}
{{- $databaseName = $slot.database -}}
{{- $owner = $slot.owner -}}
{{- $s := $v.slot -}}
{{- range $r := list (dict "name" $slot.owner "limit" -1) (dict "name" $slot.app "limit" (int ($s.appConnectionLimit | default -1))) -}}
{{- $role := dict "name" $r.name "login" true "inherit" true "connectionLimit" $r.limit -}}
{{- if eq $slot.auth "certificate" -}}
{{- $_ := set $role "clientCertificate" (dict "enabled" true) -}}
{{- else if eq $slot.auth "password" -}}
{{- $secret := printf "%s-role-%s" $v.clusterName ($r.name | replace "_" "-") -}}
{{- $_ := set $role "generatedPassword" (dict "secretName" $secret) -}}
{{- $_ := set $role "passwordSecret" $secret -}}
{{- else -}}
{{- fail (printf "slot.auth %q must be certificate or password" $slot.auth) -}}
{{- end -}}
{{- $roles = append $roles $role -}}
{{- end -}}
{{- end -}}
{{- if $v.reclaimPolicy -}}
{{- range $roles }}{{ if not (hasKey . "databaseRoleReclaimPolicy") }}{{ $_ := set . "databaseRoleReclaimPolicy" $v.reclaimPolicy }}{{ end }}{{ end -}}
{{- end -}}
{{- dict "databaseName" $databaseName "owner" $owner "roles" $roles | toJson -}}
{{- end -}}
