{{/*
posture "platform": fills, in place, the values a platform cluster repeats,
each ONLY while it is unset (null or empty), so an explicit value always
wins. Every template that reads one of them includes this first; it is
idempotent and prints nothing. The values.yaml header lists the fields.
*/}}
{{- define "cnpg-cluster.posture" -}}
{{- if .Values.posture -}}
{{- if ne .Values.posture "platform" -}}
{{- fail (printf "posture %q: only \"platform\" is known (or empty)" .Values.posture) -}}
{{- end -}}
{{- $v := .Values -}}
{{- $sch := $v.scheduling -}}
{{- if not $sch.databasePool -}}{{- $_ := set $sch "databasePool" "durable" -}}{{- end -}}
{{- if not $sch.tolerations -}}{{- $_ := set $sch "tolerations" (list (dict "key" "arch" "operator" "Exists")) -}}{{- end -}}
{{- $tr := $v.trust -}}
{{- if not $tr.namespace -}}{{- $_ := set $tr "namespace" "cert-manager" -}}{{- end -}}
{{- if kindIs "invalid" $tr.ca.enabled -}}{{- $_ := set $tr.ca "enabled" true -}}{{- end -}}
{{- if kindIs "invalid" $tr.bundle.enabled -}}{{- $_ := set $tr.bundle "enabled" true -}}{{- end -}}
{{- if kindIs "invalid" $tr.policy.enabled -}}{{- $_ := set $tr.policy "enabled" true -}}{{- end -}}
{{- if not $tr.policy.roles -}}
{{- $names := list -}}
{{- range ($v.roles | default list) -}}
{{- if and (has (.auth | default "cert") (list "cert" "password")) (ne .name $v.bootstrap.initdb.owner) -}}{{- $names = append $names .name -}}{{- end -}}
{{- end -}}
{{- if $v.bootstrap.initdb.owner -}}{{- $names = append $names $v.bootstrap.initdb.owner -}}{{- end -}}
{{- $_ := set $tr.policy "roles" $names -}}
{{- end -}}
{{- if kindIs "invalid" $v.replication.enabled -}}{{- $_ := set $v.replication "enabled" true -}}{{- end -}}
{{- if kindIs "invalid" $v.monitoring.podMonitor.enabled -}}{{- $_ := set $v.monitoring.podMonitor "enabled" false -}}{{- end -}}
{{- else -}}
{{- if kindIs "invalid" .Values.monitoring.podMonitor.enabled -}}{{- $_ := set .Values.monitoring.podMonitor "enabled" true -}}{{- end -}}
{{- end -}}
{{- end -}}

{{/*
Resolve the serverName for recovery source.
Defaults to clusterName if not explicitly set.
*/}}
{{- define "cnpg-cluster.sourceServerName" -}}
{{- /* No dig: .Values is chartutil.Values, which dig rejects with an
interface conversion panic the moment a recovery render runs. Chained
defaults survive absent intermediate keys. */ -}}
{{- $src := ((.Values.bootstrap | default dict).recovery | default dict).source | default dict -}}
{{- $src.serverName | default .Values.clusterName -}}
{{- end -}}

{{/*
The hba posture: hostssl only, never trust, implicit reject at the end.
hba is FIRST-MATCH, so password (scram) lines are emitted per password
role BEFORE the catch-all cert line — a leading blanket cert rule would
shadow scram and break every password login. Projects may APPEND via
postgresql.extra_pg_hba, never replace.
*/}}
{{- define "cnpg-cluster.pgHba" -}}
{{- if .Values.bootstrap.initdb.owner }}
- hostssl all {{ .Values.bootstrap.initdb.owner }} all scram-sha-256
{{- end }}
{{- range .Values.roles }}
{{- if and (eq (.auth | default "cert") "password") (ne .name $.Values.bootstrap.initdb.owner) }}
- hostssl all {{ .name | replace "-" "_" }} all scram-sha-256
{{- end }}
{{- end }}
{{- $peopleRoles := include "cnpg-cluster.peopleRoles" . | trim }}
{{- if $peopleRoles }}
- hostssl all {{ $peopleRoles }} all cert map=people
{{- end }}
{{- range ((.Values.postgresql.pgHba | default dict).beforeCatchAll | default list) }}
- {{ . }}
{{- end }}
{{- with .Values.peopleProject }}
{{- include "cnpg-cluster.peopleProjectCheck" $ }}
- hostssl all {{ . }}_admin,{{ . }}_observer,{{ . }}_read all cert clientname=DN map=people
{{- end }}
- hostssl all all all cert
{{- range .Values.postgresql.extra_pg_hba }}
- {{ . }}
{{- end }}
{{- end -}}

{{/*
peopleProject names three roles ({p}_admin, _observer, _read). Fails
the render when any of them is also the owner, a roles[] entry or a user of a
beforeCatchAll line: the people hba line (cert, clientname=DN) would then
sit in front of, or in place of, that role's own login. The hba line itself
names exactly these three roles, never a pattern, so no other role can match.
*/}}
{{- define "cnpg-cluster.peopleProjectCheck" -}}
{{- $p := .Values.peopleProject -}}
{{- $mine := list (printf "%s_admin" $p) (printf "%s_observer" $p) (printf "%s_read" $p) -}}
{{- $taken := list (.Values.bootstrap.initdb.owner | default "") -}}
{{- range (.Values.roles | default list) -}}
{{- $taken = append $taken (.name | replace "-" "_") -}}
{{- end -}}
{{- range ((.Values.postgresql.pgHba | default dict).beforeCatchAll | default list) -}}
{{- $f := regexSplit "\\s+" (trim .) -1 -}}
{{- if ge (len $f) 3 -}}
{{- range (splitList "," (index $f 2)) -}}
{{- $taken = append $taken (trimAll "\"" .) -}}
{{- end -}}
{{- end -}}
{{- end -}}
{{- range $mine -}}
{{- if has . $taken -}}
{{- fail (printf "peopleProject %q: the role %q is also the owner, a roles[] entry or a beforeCatchAll user; rename the project or the role (the people hba line would otherwise shadow its own login)" $p .) -}}
{{- end -}}
{{- end -}}
{{- end -}}

{{/*
The distinct database roles people map to, sorted, comma-joined (an hba
user list). Empty when `people` is empty. Validates the whole people
surface and every `map=` an hba line names: a map with no rows would
reject every connection that reaches it, silently, at connect time.
*/}}
{{- define "cnpg-cluster.peopleRoles" -}}
{{- $roles := list -}}
{{- range (.Values.people | default list) -}}
{{- if hasPrefix "pg_" .role -}}
{{- fail (printf "people: role %q starts with pg_, which PostgreSQL reserves for its predefined roles" .role) -}}
{{- end -}}
{{- $roles = append $roles .role -}}
{{- end -}}
{{- $lines := concat (((.Values.postgresql.pgHba | default dict).beforeCatchAll | default list)) (.Values.postgresql.extra_pg_hba | default list) -}}
{{- range $lines -}}
{{- range (regexFindAll "map=[^ \t]+" . -1) -}}
{{- $name := trimPrefix "map=" . -}}
{{- if ne $name "people" -}}
{{- fail (printf "pg_hba line uses map=%s, but the only pg_ident map this chart renders is \"people\" (from values `people`)" $name) -}}
{{- end -}}
{{- if not $roles -}}
{{- fail "pg_hba line uses map=people, but `people` is empty: a map with no rows rejects every connection that reaches it" -}}
{{- end -}}
{{- end -}}
{{- end -}}
{{- uniq (sortAlpha $roles) | join "," -}}
{{- end -}}

{{/* pg_ident rows for the people map. */}}
{{- define "cnpg-cluster.pgIdent" -}}
{{- with .Values.peopleProject }}
{{- /* PostgreSQL 17 presents the DN as OU=..,CN=.. and 18 as CN=..,OU=..; one row per order, each a single capture group. */}}
- people "/^CN=[^,\\]+,OU=({{ . }}_admin|{{ . }}_observer|{{ . }}_read)$" \1
- people "/^OU=({{ . }}_admin|{{ . }}_observer|{{ . }}_read),CN=[^,\\]+$" \1
{{- end }}
{{- range (.Values.people | default list) }}
- people {{ .email }} {{ .role }}
{{- end }}
{{- end -}}

{{/* The per-database client CA Secret and the replication Secret. */}}
{{/* The Secret the chart-issued replication Certificate writes. Never
<cluster>-replication, -ca or -server: those are the names the CNPG
operator generates itself, and cert-manager will not overwrite an
operator-owned Secret. */}}
{{- define "cnpg-cluster.replicationSecretName" -}}
{{- $r := .Values.replication | default dict -}}
{{- if $r.secretName -}}{{ $r.secretName | trim }}{{- else -}}{{ .Values.clusterName }}-replication-tls{{- end -}}
{{- end }}

{{- define "cnpg-cluster.replicationEnabled" -}}
{{- if ((.Values.replication | default dict).enabled) -}}true{{- end -}}
{{- end -}}

{{/* Issuer and CA names; cluster-scoped, so namespace-qualified. */}}
{{- define "cnpg-cluster.trustName" -}}
{{- printf "cnpg-%s-%s" .Values.namespace .Values.clusterName -}}
{{- end -}}

{{/* The client-CA Secret the Cluster reads (spec.certificates.clientCASecret)
and the trust-manager Bundle that writes it: they share one name, because a
Bundle's target Secret takes the Bundle's name. A Bundle is cluster-scoped, so
the name must be unique across namespaces. By default it is
<clusterName>-client-ca, unique while every cluster name is. With
trust.bundle.namespaced (a shared cluster, which has the same name in every
namespace, e.g. primary-pg) it is the namespace-unique trust name,
cnpg-<namespace>-<clusterName>-client-ca. Refused over 63 characters. */}}
{{- define "cnpg-cluster.clientCAName" -}}
{{- $b := (.Values.trust | default dict).bundle | default dict -}}
{{- $n := printf "%s-client-ca" .Values.clusterName -}}
{{- if eq ($b.namespaced | default false) true -}}
{{- $n = printf "%s-client-ca" (include "cnpg-cluster.trustName" .) -}}
{{- end -}}
{{- if gt (len $n) 63 -}}
{{- fail (printf "trust.bundle: the client-CA Bundle and Secret name %q is %d characters, over 63; shorten namespace or clusterName" $n (len $n)) -}}
{{- end -}}
{{- $n -}}
{{- end -}}

{{/* Validates and returns the trust namespace. */}}
{{- define "cnpg-cluster.trustNamespace" -}}
{{- $ns := (.Values.trust | default dict).namespace | default "" -}}
{{- if not $ns -}}
{{- fail "trust.namespace is required with trust.ca.enabled or trust.bundle.enabled: the CA Secret must live in cert-manager's cluster resource namespace, which is also the namespace trust-manager reads sources from" -}}
{{- end -}}
{{- $ns -}}
{{- end -}}

{{/*
Default s3 prefix = {namespace}/{clusterName}/ — the backup permission
model's write scope.
*/}}
{{- define "cnpg-cluster.s3Prefix" -}}
{{- .Values.backup.s3Prefix | default (printf "%s/%s" .Values.namespace .Values.clusterName) -}}
{{- end -}}

{{/*
serverTLS is on when an issuer is named. Chained defaults, not dig:
.Values is chartutil.Values (see sourceServerName above).
*/}}
{{- define "cnpg-cluster.serverTLSEnabled" -}}
{{- $tls := .Values.serverTLS | default dict -}}
{{- if ($tls.issuerRef | default dict).name -}}true{{- end -}}
{{- end -}}

{{/*
Names-only server TLS: serverTLS.existingSecret + existingCASecret name
Secrets somebody else owns. Prints "true" when both are set; fails when only
one is, or when the chart's own Certificate (issuerRef) is asked for too.
Rendering no object for these Secrets is the point, so nothing else reads
the names but cluster.yaml.
*/}}
{{- define "cnpg-cluster.serverTLSExisting" -}}
{{- $tls := .Values.serverTLS | default dict -}}
{{- $tlsName := trim ($tls.existingSecret | default "") -}}
{{- $caName := trim ($tls.existingCASecret | default "") -}}
{{- if or $tlsName $caName -}}
{{- if not (and $tlsName $caName) -}}
{{- fail "serverTLS.existingSecret and serverTLS.existingCASecret go together: set both or neither" -}}
{{- end -}}
{{- if include "cnpg-cluster.serverTLSEnabled" . -}}
{{- fail "serverTLS.existingSecret/existingCASecret cannot be combined with serverTLS.issuerRef: either the chart requests the server certificate or it uses Secrets that already exist" -}}
{{- end -}}
true
{{- end -}}
{{- end -}}

{{/*
The effective backup values, as JSON: .Values.backup with the opt-in preset
laid over what is left empty. An explicit value always wins; with none of
backup.bucket, backup.generation and backup.mode set, the result is
.Values.backup unchanged.
  backup.bucket {prefix, project, env, region}: bucketName
      <prefix>-<project>-<env>-<region> (pkg/backupnaming.ProjectBucketName,
      same checks), only when bucketName is empty.
  backup.generation: serverName <project>-pg-<generation>
      (pkg/backupnaming.ServerName), only when serverName is empty. The
      project is backup.project, else backup.bucket.project.
  backup.mode perProjectBucket: the settings of a bucket whose writer roles
      cannot delete: retentionDays 0 (when left at the chart default 30),
      tags {cnpg-backup-retention: managed} and historyTags
      {cnpg-backup-retention: keep} (when empty) and onDemand.name the
      generation (when empty and backup.onDemandFromGeneration is true, the
      default). Needs backup.generation.
*/}}
{{- define "cnpg-cluster.backup" -}}
{{- $b := deepCopy .Values.backup -}}
{{- $bk := $b.bucket | default dict -}}
{{- $project := $b.project | default "" -}}
{{- if and $project $bk.project (ne $project $bk.project) -}}
{{- fail (printf "backup.project %q and backup.bucket.project %q differ" $project $bk.project) -}}
{{- end -}}
{{- $project = $project | default ($bk.project | default "") -}}
{{- if and (not $b.bucketName) $bk -}}
{{- range $k := list "prefix" "project" "env" "region" -}}
{{- if not (index $bk $k) -}}{{- fail (printf "project bucket name: %s is empty (backup.bucket.%s)" $k $k) -}}{{- end -}}
{{- end -}}
{{- $name := printf "%s-%s-%s-%s" $bk.prefix $bk.project $bk.env $bk.region -}}
{{- if gt (len $name) 63 -}}{{- fail (printf "bucket name %q is %d characters, S3 allows 63" $name (len $name)) -}}{{- end -}}
{{- if lt (len $name) 3 -}}{{- fail (printf "bucket name %q is %d characters, S3 needs at least 3" $name (len $name)) -}}{{- end -}}
{{- if not (regexMatch "^[a-z0-9-]+$" $name) -}}{{- fail (printf "bucket name %q is not in [a-z0-9-]" $name) -}}{{- end -}}
{{- if or (hasPrefix "-" $name) (hasSuffix "-" $name) -}}{{- fail (printf "bucket name %q must not start or end with a hyphen" $name) -}}{{- end -}}
{{- $_ := set $b "bucketName" $name -}}
{{- end -}}
{{- if and (not $b.serverName) $b.generation -}}
{{- if not $project -}}{{- fail "backup.generation needs backup.project (or backup.bucket.project)" -}}{{- end -}}
{{- $_ := set $b "serverName" (printf "%s-pg-%s" $project $b.generation) -}}
{{- end -}}
{{- if $b.mode -}}
{{- if ne $b.mode "perProjectBucket" -}}{{- fail (printf "backup.mode %q: only perProjectBucket is known" $b.mode) -}}{{- end -}}
{{- if not $b.generation -}}{{- fail "backup.mode perProjectBucket needs backup.generation" -}}{{- end -}}
{{- if eq (int $b.retentionDays) 30 -}}{{- $_ := set $b "retentionDays" 0 -}}{{- end -}}
{{- if not $b.tags -}}{{- $_ := set $b "tags" (dict "cnpg-backup-retention" "managed") -}}{{- end -}}
{{- if not $b.historyTags -}}{{- $_ := set $b "historyTags" (dict "cnpg-backup-retention" "keep") -}}{{- end -}}
{{- $od := $b.onDemand | default dict -}}
{{- if and $b.onDemandFromGeneration (not $od.name) -}}{{- $_ := set $b "onDemand" (merge (dict "name" $b.generation) $od) -}}{{- end -}}
{{- end -}}
{{- toJson $b -}}
{{- end -}}

{{/*
The empty-bootstrap guard (values guards.emptyBootstrap), resolved, as JSON:
  on        the guard applies (explicitly, or by default under
            backup.mode perProjectBucket with archiving on and neither
            backup.existingSecret nor backup.endpointCA)
  job       the hook Job is rendered: on, bootstrap.mode initdb and no
            override
  override  the reason of allowNonEmptyArchive (on only), else ""
Fails the render on a contradiction: enabled true without archiving, or
with static credentials or a private CA (the Job uses the restore
ServiceAccount's ambient identity and the system roots only), or the
override without a reason.
*/}}
{{- define "cnpg-cluster.emptyBootstrapGuard" -}}
{{- $g := ((.Values.guards | default dict).emptyBootstrap | default dict) -}}
{{- $b := include "cnpg-cluster.backup" . | fromJson -}}
{{- $archiving := not (not (and $b.enabled $b.bucketName)) -}}
{{- $static := not (not (or $b.existingSecret $b.endpointCA)) -}}
{{- $on := false -}}
{{- if kindIs "invalid" $g.enabled -}}
{{- $on = and $archiving (eq ($b.mode | default "") "perProjectBucket") (not $static) -}}
{{- else if $g.enabled -}}
{{- if not $archiving -}}
{{- fail "guards.emptyBootstrap.enabled is true but archiving is off (backup.enabled and a bucket): there is no archive to guard" -}}
{{- end -}}
{{- if $static -}}
{{- fail "guards.emptyBootstrap supports the ambient identity of its ServiceAccount and the system roots only: it cannot be enabled with backup.existingSecret or backup.endpointCA (set guards.emptyBootstrap.enabled false)" -}}
{{- end -}}
{{- $on = true -}}
{{- end -}}
{{- $override := "" -}}
{{- if $g.allowNonEmptyArchive -}}
{{- $override = trim ($g.reason | default "") -}}
{{- if not $override -}}
{{- fail "guards.emptyBootstrap.allowNonEmptyArchive needs guards.emptyBootstrap.reason: say why an initdb onto a non-empty archive is intended" -}}
{{- end -}}
{{- end -}}
{{- $job := and $on (eq .Values.bootstrap.mode "initdb") (not $g.allowNonEmptyArchive) -}}
{{- dict "on" $on "job" $job "override" (ternary $override "" $on) | toJson -}}
{{- end -}}
