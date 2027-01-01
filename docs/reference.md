# Reference

Every value, generated from `values.yaml`'s own comments in each chart.
`values.schema.json` (in the same directory as each chart) is the strict,
machine-checked form of this table — an unknown top-level key, or a value of
the wrong type, fails the render rather than being silently ignored.

## charts/cnpg-platform

Everything is off until enabled, and there are no estate defaults. The
chart renders nothing with its default values.

| Key | Type | Default | What it does |
|---|---|---|---|
| `commonLabels` / `commonAnnotations` | map | `{}` | Stamped on every object the chart renders. |
| `storageClasses.enabled` | bool | `false` | Render `storageClasses.classes`. Enabled with no classes fails the render. |
| `storageClasses.classes[].name` | string | required | Class name. Duplicates fail the render. |
| `storageClasses.classes[].provisioner` | string | required | CSI provisioner. |
| `storageClasses.classes[].parameters` | map[string]string | `{}` | Provisioner parameters. |
| `storageClasses.classes[].reclaimPolicy` | `Retain` \| `Delete` | `Retain` | What happens to the volume when its claim is deleted. |
| `storageClasses.classes[].volumeBindingMode` | `WaitForFirstConsumer` \| `Immediate` | `WaitForFirstConsumer` | Bind where the pod is scheduled. |
| `storageClasses.classes[].allowVolumeExpansion` | bool | `true` | Online growth. |
| `storageClasses.classes[].isDefault` | bool | `false` | Sets the default-class annotation. At most one class. |
| `storageClasses.classes[].mountOptions` / `labels` / `annotations` | list / map / map | empty | Passthrough. |
| `metricsNetworkPolicy.enabled` | bool | `false` | One `NetworkPolicy` per listed namespace opening the metrics port on database instance pods. |
| `metricsNetworkPolicy.name` | string | `cnpg-instance-metrics` | Policy name. |
| `metricsNetworkPolicy.port` | int | `9187` | The instance exporter's port. |
| `metricsNetworkPolicy.namespaces` | []string \| []object | `[]` | Required when enabled. Each entry is a namespace name, or `{name, labels, annotations}` when that namespace's policy needs metadata the others do not carry (merged over `metricsNetworkPolicy.labels` / `.annotations`, the entry winning). A namespace listed twice fails the render. |
| `metricsNetworkPolicy.from` | []NetworkPolicyPeer | `[]` | Required when enabled; no default scraper. Each peer needs a selector. |
| `podMonitor.enabled` | bool | `false` | Render ONE `PodMonitor` that scrapes every CloudNativePG instance pod the scraper can see: pods labelled `cnpg.io/podRole=instance` (the operator sets it on instance pods and only there), the port named `metrics`, path `/metrics`. The scrape job is `<namespace>/<name>`. Needs the `monitoring.coreos.com/v1` `PodMonitor` API (prometheus-operator, or the VictoriaMetrics operator's converter); the chart does not probe for it. A database that renders its own `PodMonitor` (`cnpg-cluster` does, by default) would be scraped twice: turn that one off (`monitoring.podMonitor.enabled=false`) or leave this off. |
| `podMonitor.name` / `.namespace` | string | `cnpg-instances` / release namespace | The object's name and namespace. |
| `podMonitor.namespaces` | []string | `[]` | Namespaces whose instance pods are scraped. Empty means every namespace (`namespaceSelector.any`). |
| `podMonitor.interval` | duration | `""` | Scrape interval; empty is the scraper's own default. |
| `podMonitor.podTargetLabels` | []string | `[]` | Pod labels copied onto every scraped series, e.g. `cnpg-cluster/backup-expected` (becomes `cnpg_cluster_backup_expected`), which `alerts.backupNotConfigured` reads. |
| `podMonitor.dropPgSettings` / `.keepPgSettings` | bool / []string | `true` / the eight the upstream dashboard reads | Drops the `cnpg_pg_settings_*` family (roughly 500-700 series per instance) before storage, sparing the listed settings. The same relabeling `cnpg-cluster`'s own `PodMonitor` renders. An empty `keepPgSettings` drops the whole family. |
| `podMonitor.metricRelabelings` | []object | `[]` | Appended after the drop. Write `action` explicitly on every rule. |
| `podMonitor.labels` / `.annotations` | map | `{}` | On the object. |
| `alerts.enabled` | bool | `false` | Render the rule object. Enabled with every rule off fails the render. |
| `alerts.kind` | `PrometheusRule` \| `VMRule` | `PrometheusRule` | Which CRD. |
| `alerts.name` | string | `cnpg-baseline` | Object and group name. |
| `alerts.labels` / `annotations` / `ruleLabels` | map | `{}` | On the object / on the object / on every rule. |
| `alerts.selector` | string | `""` | Extra label matchers, added to every expression, e.g. `namespace=~"pg-.*"`. |
| `alerts.severity.warning` / `.critical` | string | `warning` / `critical` | The `severity` label values. |
| `alerts.archiving.enabled` / `.for` | bool / duration | `true` / `15m` | `CnpgWalArchivingFailing`: the last failed archive is newer than the last success. |
| `alerts.backupAge.enabled` / `.maxAgeSeconds` / `.for` | bool / int / duration | `true` / `172800` / `30m` | `CnpgBackupTooOld`: `time() - barman_cloud_cloudnative_pg_io_last_available_backup_timestamp`. The metric is the barman-cloud plugin sidecar's (plugin-barman-cloud v0.13.0, the release of chart 0.7.0: `internal/cnpgi/instance/metrics.go` lines 37-52 name it, 123 and 150 fill it from the ObjectStore `status.serverRecoveryWindow[server].lastSuccessfulBackupTime`; the operator relays plugin metrics under their own names). It is 0 when no backup is recorded, so a never-backed-up cluster fires too. The in-core `cnpg_collector_last_available_backup_timestamp` is deprecated since CloudNativePG 1.26 and stays 0 under the plugin, so it is not used. Set `enabled: false` if backups are taken another way. |
| `alerts.replicationLag.enabled` / `.maxLagSeconds` / `.for` | bool / int / duration | `true` / `300` / `10m` | `CnpgReplicationLagHigh`. |
| `alerts.exporterDown.enabled` / `.for` | bool / duration | `true` / `5m` | `CnpgInstanceExporterDown`: `cnpg_collector_up == 0`, the exporter is up but cannot reach PostgreSQL. |
| `alerts.scrapeDown.enabled` / `.jobRegex` / `.for` | bool / string / duration | `true` / `.+/.+` / `10m` | `CnpgInstanceScrapeDown`: `up{container="postgres",job=~"<jobRegex>"} == 0`, the instance's scrape target is down. The `cnpg-cluster` PodMonitor's job is `<namespace>/<clusterName>` and its target is the `postgres` container. A target that is absent (no PodMonitor, scrape dropped) cannot fire an `up == 0` rule. |
| `alerts.backupNotConfigured.enabled` / `.for` | bool / duration | `true` / `1h` | `CnpgBackupNotConfigured` (warning): `cnpg_collector_up{cnpg_cluster_backup_expected!="false"} unless on (namespace, pod) barman_cloud_cloudnative_pg_io_last_available_backup_timestamp`. An instance that exports no barman-cloud backup series has no backups configured, which `CnpgBackupTooOld` cannot see (no series, no alert). Both series come from the same scrape target, so they join on `(namespace, pod)`. A cluster that is deliberately not backed up opts out in the `cnpg-cluster` chart with `backup.expected: false` and a `backup.notExpectedReason`; the opt-out reaches the rule through the `cnpg_cluster_backup_expected` series label, which the `cnpg-cluster` PodMonitor adds, so it needs that PodMonitor (or a scrape that adds the same label). A cluster that backs up another way, with no barman-cloud metric, should also set `alerts.backupNotConfigured.enabled=false` or opt out. |
| `alerts.manualSwitchover.enabled` / `.for` | bool / duration | `true` / `10m` | `CnpgManualSwitchoverRequired` (warning): `cnpg_collector_manual_switchover_required > 0`. The primary needs a restart and `primaryUpdateStrategy` is `supervised`, so the operator waits for a person to switch over. Runbook: [runbooks.md](runbooks.md#cnpgmanualswitchoverrequired). |
| `alerts.fenced.enabled` / `.for` | bool / duration | `true` / `15m` | `CnpgInstanceFenced` (warning): `cnpg_collector_fencing_on > 0`. The instance is fenced (`cnpg.io/fencedInstances` on the Cluster): PostgreSQL is stopped on it. The exporter keeps serving the gauge while fenced. Runbook: [runbooks.md](runbooks.md#cnpginstancefenced). |
| `alerts.runbookUrl` | string | `https://github.com/truvity/cnpg/blob/master/docs/runbooks.md` | `runbook_url` of the rules with a runbook section (the two above): this URL plus `#<alert, lower-case>`. Empty renders no link. |
| `alerts.certExpiry.enabled` | bool | `false` | `CnpgCertificateExpiring` and `CnpgCertificateExpiryImminent`, from cert-manager's metric. |
| `alerts.certExpiry.nameRegex` | string | `""` | Required when enabled: RE2 over the Certificate `name` label. |
| `alerts.certExpiry.warnDays` / `.criticalDays` / `.for` | int / int / duration | `14` / `3` / `10m` | `warnDays` must exceed `criticalDays`. |
| `alerts.walDisk.enabled` / `.pvcRegex` / `.minFreeFraction` / `.for` | bool / string / number / duration | `true` / `.*-wal` / `0.15` / `10m` | `CnpgWalVolumeFillingUp`, from kubelet volume stats; needs the cluster to have a WAL volume (`prod`). |
| `admission.databaseRoleGuard.enabled` | bool | `false` | Render the `ValidatingAdmissionPolicy` and its binding. |
| `admission.databaseRoleGuard.namespaceSelector` | LabelSelector | `{}` | Required when enabled, with `matchLabels` or `matchExpressions`. |
| `admission.databaseRoleGuard.forbid` | []string | all five | Subset of `superuser`, `replication`, `bypassrls`, `createrole`, `createdb`. |
| `admission.databaseRoleGuard.forbidPredefinedRoles` | bool | `false` | Also refuse a `DatabaseRole` whose `inRoles` names a `pg_*` predefined role (`pg_read_all_data` and `pg_write_all_data` reach every database of a cluster). Turn it on, Deny last, once no live role holds one. |
| `admission.databaseRoleGuard.exemptLabel` | string | `""` | A label whose presence exempts a `DatabaseRole` from the policy (the binding's `objectSelector`: `DoesNotExist`). `cnpg-cluster` labels its people roles `cnpg-cluster/people`. Empty = no exemption. |
| `admission.databaseRoleGuard.namespaces` | map | `{}` | Entries for the name, membership and ownership rules, keyed by namespace name. Empty renders nothing new. Refused together with `exemptLabel`. See [the per-namespace rules](#per-namespace-name-membership-and-ownership-rules). |
| `admission.databaseRoleGuard.params.name` / `.namespace` | string | `cnpg-database-role-guard-params` / release namespace | The ConfigMap the entries are rendered into. A missing ConfigMap denies the request. |
| `admission.databaseRoleGuard.validationActions` | []string | `[Deny]` | `Deny`, `Warn`, `Audit`. |
| `admission.databaseRoleGuard.failurePolicy` | string | `Fail` | `Fail` or `Ignore`. |
| `admission.databaseRoleGuard.name` | string | `cnpg-database-role-guard` | Policy and binding name. |

The guard assumes the `DatabaseRole` spec fields `superuser`, `replication`,
`bypassrls` and `createrole`; a spec that omits one is accepted.

### Per-namespace name, membership and ownership rules

For a namespace where a product can declare databases and roles, an entry in
`admission.databaseRoleGuard.namespaces` holds the product to its own names.
The entries are rendered into one ConfigMap that the policies read through
`paramKind` and `paramRef` (`parameterNotFoundAction: Deny`). The key is the
namespace name; no label picks or skips an entry. With any entry, a second
policy `<name>-database` covers `Database` objects.

```yaml
admission:
  databaseRoleGuard:
    namespaces:
      shop:                                   # the namespace NAME
        prefixes: [shop_]                     # required; each ends in "_", never pg_
        people: shared_shop                   # <people>_admin|observer|read
        platformRoles: []                     # rendered by cnpg-cluster
        platformSlotRoles: [shop_primary_owner, shop_primary_app]
        platformDatabases: [shop_primary, placeholder]
        ownerNames: [shop_primary_owner, placeholder]
```

In a namespace with an entry:

- A `DatabaseRole`'s and a `Database`'s `spec.name` starts with one of
  `prefixes`, and is not a name the platform renders.
- Every `inRoles` entry of a product role starts with a prefix and is neither a
  platform role, a people role nor an `ownerNames` role.
- A product `Database`'s `spec.owner`, and each `spec.schemas[].owner`, is held
  to the same rule.
- A name the platform renders is valid only on its canonical object (`_`
  written as `-`): `<cluster>-<role>` for `platformRoles` and the people
  roles, `<cluster>-role-<role>` for `platformSlotRoles`,
  `<cluster>-<database>` for `platformDatabases`. A listed role joins
  `ownerNames` only (`<people>_read` also `pg_read_all_data`); a listed
  database and its schemas are owned by an `ownerNames` role.
- The attribute pins apply as everywhere the guard covers.

List **everything** the platform renders in the namespace: an unlisted
platform object outside the prefixes (the `placeholder` database of `initdb`,
the owners a test cluster's people admin joins) is refused like a product's.
An update by the operator (a finalizer, an annotation) is validated too, so an
existing object that breaks a rule must be fixed before `Deny`. Run with
`Audit` first and read the results.

What it does not do. Admission cannot tell a platform's object from a
product's: both arrive from the same GitOps identity. So a product that
updates a canonical object is not stopped by the name rule. A covered namespace
with no entry keeps the attribute pins and `forbidPredefinedRoles` only.

## charts/cnpg-project-platform

The objects a platform owns for a project's CloudNativePG `Cluster` when the
project's own chart does not render them: the barman-cloud `ObjectStore`, the
`ScheduledBackup` that takes base backups into it, and the server
certificate with its CA Secret. Every list is empty until asked for, so the
chart renders nothing with its default values, and nothing in it names an
estate: every name, namespace and address is an entry's input.

The chart decides NOTHING about which project gets which object, or whether a
project has moved to this arrangement yet. The caller computes that and
passes the result as entries, and as `enabled` on an entry it wants to keep
in its input but not render. It adds no `app.kubernetes.io` labels: an object
that already exists under another renderer keeps its metadata exactly, and
only `commonLabels`, `commonAnnotations` and the entry's own are rendered.
Two entries that would render the same object (same kind, namespace and name)
fail the render, whichever list they are in.

| Key | Type | Default | What it does |
|---|---|---|---|
| `commonLabels` / `commonAnnotations` | map | `{}` | On every object. An entry's own keys win. |
| `objectStores[].name` / `.namespace` | string | required | The `ObjectStore`'s name and namespace. |
| `objectStores[].bucketName` / `.prefix` | string | required | The destination, `s3://<bucketName>/<prefix>`. The prefix has no leading or trailing slash. Credentials are the pod's ambient identity (`inheritFromIAMRole`); a store that needs a Secret is `cnpg-cluster`'s. |
| `objectStores[].retentionDays` | int | `30` | The functional point-in-time window, rendered as `retentionPolicy: <n>d`. A bucket lifecycle rule is only a backstop and must outlive it. |
| `objectStores[].dataCompression` | `bzip2` \| `gzip` \| `lz4` \| `snappy` \| `""` | `snappy` | Base-backup compression; empty sends none. |
| `objectStores[].walCompression` | as above plus `xz`, `zstd` | `zstd` | WAL compression. |
| `objectStores[].encryption` | `AES256` \| `aws:kms` \| `""` | `AES256` | Server-side encryption asked for on every upload, on data and WAL. Empty sends no header, for stores that reject it. |
| `objectStores[].dataJobs` / `.walMaxParallel` | int | `2` / `4` | Parallel uploads. |
| `scheduledBackups[].name` / `.namespace` / `.clusterName` / `.objectStoreName` | string | required | The `ScheduledBackup`, the CNPG `Cluster` it backs up and the `ObjectStore` it writes to. Method `plugin`, `backupOwnerReference: self`. |
| `scheduledBackups[].schedule` | string | `0 0 2 * * *` | Six-field cron, seconds first. |
| `scheduledBackups[].name` / `.objectStoreName` | string | `<clusterName>-scheduled-backup` / `<clusterName>-objectstore` | Left out, they take the cnpg-cluster chart's convention (its ObjectStore is `<clusterName>-objectstore`). |
| `serverTLSDefaults` | object | `{}` | `issuerRef`, `caCertificates`, `duration`, `renewBefore`, `privateKey`, `labels` merged under every `serverTLS` entry, the entry winning. A platform sets what is the same for every Cluster once, and an entry carries only its Cluster. |
| `argocd.scheduledBackupSyncWave` | string | `"25"` | `argocd.argoproj.io/sync-wave` on every ScheduledBackup (after the Cluster and its ObjectStore). `""` renders none. The entry's own annotation wins. |
| `argocd.serverTLSSyncWave` | string | `"-1"` | The wave of the server Certificate and CA Secret: before the Cluster (wave 0) that names them. A Cluster cannot become healthy without the CA Secret, and Argo CD starts no later wave until the earlier is healthy. `""` renders none. |
| `argocd.guardCASecret` | bool | `true` | `argocd.argoproj.io/sync-options: Prune=false,Delete=false` on the CA Secret alone, so removing an entry never drops the CA a running database verifies with. |
| `serverTLS[].clusterName` / `.namespace` | string | required | The `Cluster`. The `Certificate` covers `<clusterName>-{rw,ro,r}.<namespace>.svc.cluster.local` and nothing shorter (a private CA constrained to `cluster.local` cannot sign the short forms). |
| `serverTLS[].certificateName` / `.secretName` / `.caSecretName` | string | `<clusterName>-server-tls` / `<clusterName>-server-tls` / `<clusterName>-server-ca` | The names, so an object another renderer made can be taken over under its own name. The Certificate and its Secret may share a name; two Secrets or two Certificates may not. |
| `serverTLS[].issuerRef` | `{name, kind, group}` | required | The cert-manager issuer. |
| `serverTLS[].caCertificates` | []string (PEM) | required | The roots the issued chain verifies against, in order, each trimmed and joined on a new line into the CA Secret's `ca.crt` (what the operator, replicas and poolers verify the server with). The issued Secret's own `ca.crt` is not enough: an issuer below an intermediate puts the intermediate there, and libpq will not accept a trust anchor that is not self-signed. The Secret carries `ca.crt` as `stringData`. |
| `serverTLS[].duration` / `.renewBefore` / `.privateKey` | duration / duration / object | unset | Passed to the `Certificate` when set; cert-manager's defaults otherwise. |
| `*[].labels` / `.annotations` | map | `{}` | On the entry's object(s); the CA Secret also carries `cnpg.io/reload: "true"`, the `Certificate` sets it on its Secret through `secretTemplate`, so a renewal is served without a restart. |
| `serverTLS[].caSecretAnnotations` | map | `{}` | Annotations on the CA Secret only, merged over the entry's `annotations` (this one wins). Lets the Certificate and the CA Secret differ, e.g. an Argo CD `sync-options` guard on the Secret alone. |
| `*[].enabled` | bool | `true` | `false` renders nothing for the entry and exempts it from the duplicate check. |

A namespace named `on`, `off`, `y` or `n` is read by YAML as a boolean and
refused by the schema; quote it.

## charts/cnpg-backup-access

ACK `Role` and `PodIdentityAssociation` objects for each cluster's archive and
restore access to a per-project backup bucket; see [backup-access.md](backup-access.md).
Nothing renders until `clusters` is listed.

| Key | Type | Default | Meaning |
| --- | --- | --- | --- |
| `global.accountID` | string | required | Source account of the Roles; `aws:SourceAccount` in the trust policy. |
| `global.partition` | string | `aws` | `aws`, `aws-cn` or `aws-us-gov`. |
| `global.region` | string | required | EKS cluster region: pins `aws:SourceArn` in the trust policy and sets `services.k8s.aws/region`. |
| `global.eksClusterName` | string | required | `clusterName` of every association. |
| `global.rolePrefix` | string | required | Role names are `<rolePrefix>-<cluster>-archive` and `-restore`. Not required when every cluster sets `roleNames.defaultRoles: false`. |
| `global.permissionsBoundaryARN` | string | `""` | Permissions boundary of every Role. |
| `global.objectNamespace` | string | release namespace | Namespace of the ACK objects. |
| `global.useRoleRef` | bool | `false` | `roleRef` instead of the computed `roleARN`. |
| `global.tags` | map | `{}` | Tags on every Role and association. |
| `bucket.name` | string | required | The project's bucket in the backup account. |
| `bucket.kms.keyAlias`, `bucket.kms.accountID` | string | `""` | Vault mode: the bucket is in another account and encrypts by default with SSE-KMS by this key (S3 Bucket Key on). Set both or neither; the region is `global.region`. The policies drop the `AES256` condition, limit `s3:ListBucket` with `StringLikeIfExists`, and add `Kms1Archive` / `Kms1Restore` on the key by alias, through S3, for this bucket. The `ObjectStore` must then send no encryption (`backup.encryption: ""`). See [backup-access.md](backup-access.md#a-vault-bucket-with-its-own-kms-key-bucketkms). |
| `clusters[].name`, `.namespace` | string | required | The CNPG cluster; the name is unique. |
| `clusters[].prefix` | string | `<namespace>/<name>/` | Must end in `/`, unique. |
| `clusters[].archive.serviceAccount` | string | cluster name | ServiceAccount bound to the archive role. |
| `clusters[].archive.association` | bool | `true` | `false` renders the archive `Role` but no archive `PodIdentityAssociation`, for the cutover period in which the ServiceAccount is still bound to a legacy role (EKS allows one association per cluster, namespace and ServiceAccount). Set it back to `true` at the cutover. See [moving-to-a-new-backup-bucket.md](moving-to-a-new-backup-bucket.md). |
| `clusters[].roleNames.archive`, `.restore` | string | `""` | Additional Roles under these explicit names, beside the default ones (same trust, policy and ServiceAccount). See [backup-access.md](backup-access.md#two-name-shapes-during-an-overlap-rolenames). |
| `clusters[].roleNames.bindExplicit` | bool | `false` | Bind the associations to the explicit Roles instead of the default ones. |
| `clusters[].roleNames.defaultRoles` | bool | `true` | `false` renders no default-named Role, only the explicit ones; requires `roleNames.archive`, `roleNames.restore` when restore is on, and `bindExplicit: true`. See [backup-access.md](backup-access.md#explicit-names-only-rolenamesdefaultroles-false). |
| `clusters[].restore.enabled` | bool | `true` | Render the restore role and association. |
| `clusters[].restore.serviceAccount` | string | `<name>-restore` | ServiceAccount bound to the restore role. |
| `clusters[].restore.namespace` | string | cluster namespace | Namespace of the restore ServiceAccount. The `cnpg-restore-drill` release namespace and the empty-bootstrap guard's namespace must both be this one ([restore-drill.md](restore-drill.md#identity)). |
| `clusters[].restore.createServiceAccount` | bool | `false` | Render the restore ServiceAccount. |
| `clusters[].restore.monthlyCopy.bucket` | string | unset | With it, the restore role is no longer read-only: it may also put and read back objects under one prefix of this second bucket ([monthly-copy.md](monthly-copy.md)). No delete. |
| `clusters[].restore.monthlyCopy.prefix` | string | the cluster's prefix | That prefix. |
| `clusters[].restore.monthlyCopy.kms.keyAlias`, `.accountID` | string | required | The second bucket's default key, admitted through S3 for that bucket only. |
| `commonLabels`, `commonAnnotations` | map | `{}` | On every object. |

## charts/cnpg-monthly-copy

One CronJob per source cluster that keeps one restorable base backup a month in a
second bucket; see [monthly-copy.md](monthly-copy.md). Nothing renders until
`copies` is listed.

| Key | Type | Default | Meaning |
| --- | --- | --- | --- |
| `image.repository`, `.tag`, `.digest`, `.pullPolicy` | string | `ghcr.io/truvity/cnpg/cnpgctl`, the chart's `appVersion`, none, `IfNotPresent` | The `cnpgctl` image. |
| `imagePullSecrets` | list | `[]` | On the pods. |
| `defaults.schedule` | string | `0 6 * * *` | Cron in UTC. |
| `defaults.region` | string | required | Region of the buckets. |
| `defaults.timeoutMinutes` | int | `360` | The Job's `activeDeadlineSeconds`; the next run goes on where a stopped one left off. |
| `defaults.suspend` | bool | `false` | Suspend the CronJob. |
| `copies[].cluster` | string | required | The source `Cluster`. |
| `copies[].serviceAccount` | string | `<cluster>-restore` | Must exist in the release namespace (`cnpg-backup-access` `restore.createServiceAccount: true`). |
| `copies[].source.bucket` | string | required | The archive's bucket. |
| `copies[].source.prefix` | string | `<release namespace>/<cluster>/` | Set it to `<cluster namespace>/<cluster>/` when `restore.namespace` is not the cluster's. |
| `copies[].source.serverName`, or `.project` + `.generation` | string | required | The barman server name. |
| `copies[].destination.bucket` | string | required | The long-kept bucket. |
| `copies[].destination.prefix` | string | the source's | Must be the prefix the role may write. |
| `copies[].acceptedMissing` | list of `YYYY-MM` | `[]` | Months whose copy is lost for good: they no longer fail the Job. |
| `resources`, `nodeSelector`, `tolerations`, `podLabels`, `podAnnotations` | | `10m`/`64Mi`, limit `256Mi`; empty | The pods. |
| `successfulJobsHistoryLimit`, `failedJobsHistoryLimit` | int | `1`, `3` | |
| `alerts.enabled`, `.kind`, `.maxAgeSeconds`, `.severity`, `.ruleLabels` | | `false`, `PrometheusRule`, `259200`, `warning`, `{}` | `CnpgMonthlyCopyMissing`. |
| `platformEgress.enabled` | bool | `false` | `NetworkPolicy` `<release>-platform-egress`: the copy pods to TCP 443 outside `except`. Only where a namespace baseline allows DNS and the Pod Identity agent ([monthly-copy.md](monthly-copy.md#network)). |
| `platformEgress.except` | list of IPv4 ranges | private and link-local ranges | Left out of the 443 rule. |
| `commonLabels` | map | `{}` | On every object. |

## charts/cnpg-restore-drill

Scheduled restore drills, in the release namespace (the drill namespace); see
[restore-drill.md](restore-drill.md). Nothing renders until `drills` is listed.
Every key of `defaults` can also be set on a `drills[]` entry, for that drill;
the entry's non-empty value wins and maps merge key by key.

| Key | Type | Default | Meaning |
| --- | --- | --- | --- |
| `image.repository`, `.tag`, `.digest`, `.pullPolicy` | string | `ghcr.io/truvity/cnpg/cnpgctl`, the chart's `appVersion`, none, `IfNotPresent` | The `cnpgctl` image of the same release (the one `cnpg-cluster`'s guard runs); a digest, when set, is appended. |
| `imagePullSecrets` | list | `[]` | On the runner and exporter pods. |
| `defaults.timeoutMinutes` | int | `120` | `cnpgctl drill --timeout`; the Job's `activeDeadlineSeconds` is this plus 30 minutes. At least 10. |
| `defaults.storageClass` | string | required | StorageClass of the drill volumes; must delete its volumes. |
| `defaults.storageSize`, `.walStorageSize` | string | the source's | Drill volume sizes. |
| `defaults.instance.cpuRequest`, `.memoryRequest`, `.memoryLimit` | string | `250m`, `512Mi`, `1Gi` (cnpgctl's) | The drill instance. |
| `defaults.instance.podAnnotations` | map | `{}` | On the drill's pods and volumes. |
| `defaults.instance.nodeSelector`, `.tolerations` | map, list | the source's | Placement of the drill's pods; either one set replaces the copy. A toleration has `key`, `effect`, and `operator` `Equal` (with `value`) or `Exists`. |
| `defaults.sidecarEnv` | map | `{}` | Environment of the barman-cloud sidecar; static credentials are refused by cnpgctl. |
| `defaults.checks.databases` | list | derived | Expected databases. A drill with its own `jobName` expects what the restore holds instead. |
| `defaults.checks.minRows` | map | `{}` (each expected database `1`) | `<db>: n` over all user tables, `<db>/<schema>.<table>: n` for one table. |
| `defaults.checks.count` | string | `exact` | `exact` or `estimate`. |
| `defaults.checks.maxRecoveryPointAgeHours` | int | `24` | How old the recovered data may be. |
| `defaults.checks.statementTimeoutMinutes` | int | `15` | Bound on each SQL statement. |
| `defaults.checks.maxRecoveryAttempts` | int | `2` | Failed recovery pods that end a drill early. |
| `defaults.suspend` | bool | `false` | Suspend the CronJob. |
| `defaults.restoreServiceAccount.annotations`, `.labels` | map | `{}` | For a web identity (set it on the `drills[]` entry: a role is one cluster's). Either one set renders the restore ServiceAccount `<drillName>`; nothing else may create it. See [restore-drill.md](restore-drill.md#identity). |
| `drills[].namespace`, `.cluster` | string | required | The source `Cluster`. A source appears once. |
| `drills[].drillName` | string | `<cluster>-restore` | The drill `Cluster`'s name = the restore ServiceAccount's; at most 50 characters, unique, never a runner's or the exporter's ServiceAccount. |
| `drills[].jobName` | string | `drillName` | A second drill of the same source: own CronJob, runner and result; needs `exporter.enabled: false`. |
| `drills[].schedule` | string | monthly, derived | Cron in UTC; the default day (1-28), hour (04-23) and minute come from `<namespace>/<cluster>` (and `jobName`, when set). An hour of 1, 2 or 3 is refused. Drills of one source must not overlap. |
| `drills[].archive.bucket` | string | the source's | With it, the destination is `s3://<bucket>/<prefix without the trailing />`. |
| `drills[].archive.prefix` | string | `<namespace>/<cluster>/` | Needs `bucket`; ends in `/`, no leading `/`. |
| `drills[].archive.serverName` | string | the source's | The barman server name, generation suffix included. |
| `drills[].archive.project`, `.generation` | string | `""` | Together, instead of `serverName`: `<project>-pg-<generation>`. |
| `drills[].archive.endpointURL` | string | the source's | S3 endpoint. |
| `runner.resources` | object | `10m`/`64Mi`, limit `256Mi` | The CronJob pods. |
| `runner.nodeSelector`, `.tolerations`, `.podLabels`, `.podAnnotations` | | empty | The CronJob pods. |
| `runner.successfulJobsHistoryLimit`, `.failedJobsHistoryLimit` | int | `1`, `3` | |
| `runner.startingDeadlineSeconds` | int | `3600` | A run missed by more than this waits for next month. |
| `exporter.enabled` | bool | `true` | `cnpgctl drill-metrics` on port 8080. |
| `exporter.resources`, `.nodeSelector`, `.tolerations`, `.podLabels`, `.podAnnotations` | | `5m`/`32Mi`, limit `64Mi`; empty | The exporter pod. |
| `podMonitor.enabled`, `.interval`, `.labels` | | `true`, `""`, `{}` | A `PodMonitor` (`honorLabels: true`) when the API is served. |
| `networkPolicy.enabled` | bool | `false` | Ingress to the drill instances (5432 from the runners, 8000 from `operator`) and to the exporter (8080 from `metrics`). |
| `networkPolicy.operator` | list | `[]` | NetworkPolicyPeer entries for the CloudNativePG operator; required when enabled. |
| `networkPolicy.metrics` | list | `[]` | NetworkPolicyPeer entries for the scraper; the exporter's policy renders only when set. |
| `platformEgress.enabled` | bool | `false` | Egress: `<release>-recovery-egress` (the recovery Job's pod to TCP 443 outside `except`) and `<release>-runner-egress` (the runners to the drill instances on 5432). Only where a namespace baseline allows DNS, the API server and the Pod Identity agent ([restore-drill.md](restore-drill.md#network)). |
| `platformEgress.except` | list of IPv4 ranges | private and link-local ranges | Left out of the 443 rule. |
| `commonLabels` | map | `{}` | On every object. |

## charts/cnpg-cluster

### Identity

| Key | Type | Default | What it does |
|---|---|---|---|
| `clusterName` | string | `""` (required) | Name of the CNPG `Cluster` and the prefix for every resource this chart renders. |
| `namespace` | string | `""` (required) | Namespace the `Cluster` and its companion resources are rendered into. |
| `profile` | string | `""` (required) | `devel` (1 instance, no PDB) or `prod` (3 instances, PDB, quorum failover annotation, WAL volume, pod anti-affinity). The render fails when unset or invalid — a misspelled profile must never silently degrade `prod` to `devel`. Platform-injected; a project does not set it. |
| `labels` | map[string]string | `{}` | Stamped on the `Cluster` CR and, via `inheritedMetadata`, fanned out to Pods/PVCs/Services by the operator's own `INHERITED_LABELS` setting — list a key there too or it goes nowhere. |
| `serviceAccount.annotations`, `.labels` | map[string]string | `{}` | `spec.serviceAccountTemplate.metadata`: stamped on the ServiceAccount the operator creates under the cluster's name. For a web identity (clusters outside EKS), e.g. `eks.amazonaws.com/role-arn`. Unset renders nothing. Does not reach the empty-bootstrap guard's ServiceAccount (`guards.emptyBootstrap.serviceAccount`, default `<clusterName>-restore`). |

### `backup` (platform-injected)

The bucket and the identity that may write to it are the platform's to mint
and hand in here.

| Key | Type | Default | What it does |
|---|---|---|---|
| `backup.enabled` | bool | `false` | Turns on continuous WAL archiving and renders the backup `ObjectStore`/`ScheduledBackup`. An empty `bucketName` keeps archiving off even when `true`. |
| `backup.expected` / `backup.notExpectedReason` | bool / string | `true` / `""` | Whether the cluster is meant to be backed up. `false` is the declared opt-out from `cnpg-platform`'s `CnpgBackupNotConfigured` and REQUIRES a non-empty reason (the render fails otherwise). It adds the pod label `cnpg-cluster/backup-expected: "false"` through `spec.inheritedMetadata.labels` (unlike `labels`, not gated by the operator's `INHERITED_LABELS`; the operator patches it onto running pods, no restart), and the `PodMonitor` gets `podTargetLabels: [cnpg-cluster/backup-expected]`, so every scraped series of the cluster carries the label `cnpg_cluster_backup_expected="false"` (the operator turns each non-alphanumeric character of the pod-label key into `_`). Default render: neither is emitted. |
| `backup.bucketName` | string | `""` | S3 (or S3-compatible) bucket backups are written to. |
| `backup.s3Prefix` | string | `""` | Prefix under the bucket. Defaults to `{namespace}/{clusterName}/` — the permission-model write scope — when empty. Override only for recovery drills. |
| `backup.serverName` | string | `""` | Barman server directory under the prefix; defaults to `clusterName`. A recreated (fresh `initdb`) cluster must not reuse its predecessor's archive dir — barman's `check-wal-archive` refuses a non-empty archive for a new timeline history — so bump a generation suffix (`{clusterName}-g2`, `-g3`, ...) on recreate; `guards.emptyBootstrap` refuses the sync before that happens. A recovery-bootstrapped cluster reads the old dir (`bootstrap.recovery.source`) and archives into a new generation: never two writers on one dir ([runbooks.md](runbooks.md)). After a bump on a running cluster, take an on-demand `Backup` at once: the new dir has no base backup until then. |
| `backup.schedule` | string (cron) | `"0 0 2 * * *"` | Schedule for the `ScheduledBackup`. |
| `backup.immediate` | bool | `true` | The `ScheduledBackup` takes its first base backup when it is created, not at the first cron tick, so a new cluster is restorable at once. The operator ignores it on a `ScheduledBackup` that has already run, and it does not fire on a `serverName` bump: take an on-demand `Backup` (method `plugin`) right after one. |
| `backup.target` | `primary` or `prefer-standby` | `primary` | The instance a scheduled base backup is taken from. On the primary, `pg_backup_stop` switches the WAL segment and waits for its archiving, so a completed `Backup` is restorable. On a standby it can do neither: on a quiet database the last segment the backup needs is not archived until the next write, although the `Backup` reads `completed`, and a restore fails with `WAL ends before end of online backup`. Use `prefer-standby` (the operator's own default) only for a database that writes all the time. |
| `backup.retentionDays` | integer | `30` | The functional PITR window, enforced by the barman-cloud plugin's own pruning. A bucket lifecycle rule, if the platform sets one, is only a backstop for what the plugin fails to prune and must outlive this window. `0` renders no `retentionPolicy` at all, so the plugin never prunes: use it with the no-delete roles of a per-project bucket, where pruning would get 403 and mark backups failed and expiry is the bucket lifecycle's job (see [moving-to-a-new-backup-bucket.md](moving-to-a-new-backup-bucket.md)). |
| `backup.tags` | map of string | `{}` | Object tags on every base backup and WAL upload (`ObjectStore` `spec.configuration.tags`, barman `--tags`). The backupstore lifecycle expires objects tagged `cnpg-backup-retention: managed`. Empty renders nothing. |
| `backup.historyTags` | map of string | `{}` | Object tags on the timeline history files only (`spec.configuration.historyTags`, barman `--history-tags`). The backupstore lifecycle never expires objects tagged `cnpg-backup-retention: keep`, so set that here. Empty renders nothing. |
| `backup.onDemand.name` | string | unset | Renders one `Backup` (method `plugin`, this cluster's `ObjectStore`) named `{clusterName}-{name}`, annotated `argocd.argoproj.io/sync-options: Prune=false`. Use a NEW id at each `serverName` bump (`immediate` does not fire then): a new id renders a new `Backup`, the old one is left alone. A lowercase DNS label; unset renders none. Needs `backup.enabled` and a `bucketName`. |
| `backup.walCompression` | string | `zstd` | WAL segment compression. The plugin's WAL enum is wider than the data enum below (adds xz/zstd). |
| `backup.dataCompression` | string | `snappy` | Base backup compression. Narrower enum than WAL's (bzip2/gzip/lz4/snappy). |
| `backup.encryption` | string | `AES256` | Server-side encryption header requested on every upload. Empty sends no `x-amz-server-side-encryption` header and leaves encryption to the bucket's own policy — required by stores that reject the header (Cloudflare R2 among them). |
| `backup.endpoint` | string | `""` | S3-compatible endpoint URL (Cloudflare R2, MinIO, Ceph RGW, ...). Empty keeps the AWS endpoint, so nothing changes for an AWS caller. Addressed path-style, the S3 SDK's own default once an endpoint is set; no region is needed either (signs with `us-east-1`, which R2 aliases to its single `auto` region and MinIO ignores). |
| `backup.endpointCA.name` / `.key` | string | unset | Secret (and key inside it) holding the PEM bundle that verifies a private endpoint's certificate. Both are required together; empty trusts the system roots. |
| `backup.existingSecret` | string | `""` | Existing Secret with static `AWS_ACCESS_KEY_ID`/`AWS_SECRET_ACCESS_KEY`. Empty keeps the pod's ambient identity (`inheritFromIAMRole`) — the right default on AWS, since asking for keys there would ask for the thing pod identity exists to remove. |
| `backup.existingSecretKeys.accessKeyId` / `.secretAccessKey` | string | `AWS_ACCESS_KEY_ID` / `AWS_SECRET_ACCESS_KEY` | Key names read from `existingSecret`. |
| `backup.existingSecretKeys.sessionToken` / `.region` | string | `""` | Read only when named — the plugin refuses a missing key rather than skipping it, so leave these empty for the usual static key pair. |

### `bootstrap` (project-declared, static)

| Key | Type | Default | What it does |
|---|---|---|---|
| `bootstrap.mode` | string | `initdb` | `initdb` creates a fresh database; `recovery` bootstraps from `bootstrap.recovery.source`. |
| `bootstrap.initdb.database` | string | `""` | Bootstrap database name. Empty renders no `initdb` bootstrap block. |
| `bootstrap.initdb.owner` | string | `""` | Technical owner role for the bootstrap database — used only by the migration job (DDL), never interactively. CNPG's own `initdb` also mints the `{clusterName}-app` basic-auth Secret for it. Also the implicit owner for `databases[]`/`customers[]` entries that don't set their own. |
| `bootstrap.initdb.schemas` | []string | `[]` | Declarative schemas on the bootstrap database. |
| `bootstrap.recovery.source.*` | — | all empty | Bucket coordinates for the archive being recovered from, same shape and meaning as `backup.*` (it may be a different store than the one this cluster archives to going forward — a drill from R2 into a cluster that archives to AWS, say). Has no `encryption` key: the archive was already written with whatever encryption it was written with. |
| `bootstrap.recovery.target.targetTime` | string | `""` | PITR target timestamp. Empty recovers to the latest available point. |
| `bootstrap.recovery.target.exclusive` | bool | `false` | Whether the recovery target is exclusive. |

### `guards` (pre-sync checks)

`emptyBootstrap` is a Helm `pre-install,pre-upgrade` hook, which Argo CD runs as a `PreSync` hook on
every sync; `stuckReload` is an ordinary CronJob. See [cnpgctl.md](cnpgctl.md#guard-empty-bootstrap) for the check
and [runbooks.md](runbooks.md#the-empty-bootstrap-guard-refused-a-sync) for a refusal.

| Key | Type | Default | What it does |
|---|---|---|---|
| `guards.emptyBootstrap.enabled` | bool/null | `null` | The empty-bootstrap guard: a hook `Job` (`cnpgctl guard empty-bootstrap`) that fails the sync when the `Cluster` does not exist (or is being deleted), `bootstrap.mode` is `initdb` and `s3://<bucket>/<s3Prefix>/<serverName>/` already holds `base/` or `wals/` objects. It passes when the `Cluster` exists (every ordinary upgrade) or that dir is empty (a new cluster, or a re-create under a bumped `serverName` generation). `null` = on when `backup.mode` is `perProjectBucket` with archiving on and neither `backup.existingSecret` nor `backup.endpointCA`; off otherwise. `true` forces it on (refused without archiving, or with static credentials or a private CA); `false` turns it off. Nothing is rendered for `bootstrap.mode: recovery`. With it on, the chart renders, as hooks, a `Role` (`get` on this one `Cluster`) and `RoleBinding` at weight `-11` and the `Job` at `-10`, all `before-hook-creation`; the `Job` is `{clusterName}-bootstrap-guard`. |
| `guards.emptyBootstrap.allowNonEmptyArchive` / `reason` | bool / string | `false` / `""` | The escape hatch for an intended `initdb` onto a non-empty archive dir: no hook is rendered and the `Cluster` carries the reason as the annotation `cnpg-cluster/empty-bootstrap-override`. The render fails without a reason. Remove both once the cluster exists. |
| `guards.emptyBootstrap.serviceAccount` | string | `{clusterName}-restore` | The identity the `Job` runs as: it must be able to `s3:ListBucket` the archive (the restore role of `cnpg-backup-access`, whose `restore.createServiceAccount` renders this ServiceAccount). It must exist before the sync; without it no pod starts and the `Job` fails at `activeDeadlineSeconds`. |
| `guards.emptyBootstrap.namespace` | string | `namespace` | Namespace of the `Job` and that ServiceAccount, for a restore ServiceAccount outside the cluster's namespace (`cnpg-backup-access` `restore.namespace`). The `Role` and `RoleBinding` stay in the cluster's namespace. |
| `guards.emptyBootstrap.region` | string | `backup.bucket.region` | The bucket's region; empty falls back to the pod's `AWS_REGION`; with neither the `Job` fails (exit 2). `backup.endpoint` is passed when set. |
| `guards.emptyBootstrap.image.*` | — | `ghcr.io/truvity/cnpg/cnpgctl`, tag = the chart's `appVersion`, no digest, `IfNotPresent` | The `cnpgctl` image this repository's release publishes at its own version. |
| `guards.emptyBootstrap.activeDeadlineSeconds` | int | `300` | A `Job` not finished by then fails, and the sync with it. A refusal (exit 1) fails it at once (`podFailurePolicy`); an error (exit 2) is retried twice. |
| `guards.emptyBootstrap.resources` | object | `{}` | Empty = `10m`/`32Mi` requested, `64Mi` limit. |
| `guards.emptyBootstrap.platformEgress.enabled` | bool | `false` | A hook `NetworkPolicy` `{clusterName}-bootstrap-guard` at weight `-11`: the `Job`'s pod to TCP 443 outside `except`. Only where a namespace baseline allows DNS, the API server and the Pod Identity agent. |
| `guards.emptyBootstrap.platformEgress.except` | list of IPv4 ranges | private and link-local ranges | Left out of the 443 rule. |
| `guards.stuckReload.enabled` | bool | `false` | **Opt-in** workaround for [cloudnative-pg#11627](https://github.com/cloudnative-pg/cloudnative-pg/issues/11627): a plain `CronJob` (not a hook) running `cnpgctl guard stuck-reload`, which runs `SELECT pg_reload_conf()` on every ready instance when the `Cluster` has shown `Ready=False` for `stuckFor` at one of `phases` with every instance ready ([cnpgctl.md](cnpgctl.md#guard-stuck-reload)). Renders the `CronJob`, its own ServiceAccount `{clusterName}-stuck-reload`, a `Role` (`get` this `Cluster`; `list` pods; `create` `pods/exec` and `events`) and a `RoleBinding`, in the cluster's namespace; no NetworkPolicy (the exec goes through the API server). Nothing changes while it is off. |
| `guards.stuckReload.schedule` | string | `*/5 * * * *` | Cron schedule, five space-separated fields (minute hour day-of-month month day-of-week; no `@hourly`-style macros, no `CRON_TZ=`), checked by the schema; a run that does not finish is not overlapped (`Forbid`). Every run is a `Job` and a pod: no successful `Job` is kept, one failed `Job` is kept, and a finished `Job` is deleted 120 s after it ends (`ttlSecondsAfterFinished`), so a lower cadence means less pod and pod-IP churn. |
| `guards.stuckReload.stuckFor` | duration | `5m` | How long `Ready` must have been not-`True`. |
| `guards.stuckReload.phases` | []string | the three phases of the bug | `status.phase` values that count as stuck (no commas). |
| `guards.stuckReload.image.*` | — | as `guards.emptyBootstrap.image.*` | The `cnpgctl` image; the tag defaults to the chart's `appVersion`, so chart and image release together. |
| `guards.stuckReload.activeDeadlineSeconds` | int | `240` | A run not finished by then fails; the next schedule tick retries. The deadline counts from Job start, so it covers the cnpgctl image pull on a node that has never pulled it (240 s, not 120, leaves room for that pull). |
| `guards.stuckReload.resources` | object | `{}` | Empty = `10m`/`32Mi` requested, `64Mi` limit. |

### `databases`, `customers`, `roles` (project-declared)

| Key | Type | Default | What it does |
|---|---|---|---|
| `databases[].name` | string | required | PostgreSQL database name (absorbs what the retired standalone use of `cnpg-database` did inline). |
| `databases[].owner` | string | `bootstrap.initdb.owner` | Owner role. |
| `databases[].schemas` | []string | `[]` | Declarative schemas on this database. |
| `databases[].ensure` | string | `present` | `present` or `absent`. |
| `customers[].name` | string | required | Renders a `Database` (`customer-{name}`, owned by `bootstrap.initdb.owner`) plus a `{name}-access` NOLOGIN `DatabaseRole` — the shared-cluster, database-per-customer shape. One daemon certificate joins many customer databases via `inRoles`; one shared PITR timeline. |
| `customers[].ensure` | string | `present` | `present` or `absent`. |
| `roles[].name` | string | required | Rendered as a `DatabaseRole` CR, unless it equals `bootstrap.initdb.owner` (which needs no entry — `initdb` already minted its Secret). |
| `roles[].auth` | string | `cert` | `cert` — operator-issued mTLS client certificate in Secret `{name}-client-cert` (the terminal state for applications). `password` — the compatibility escape hatch; any non-owner password role must bring its own `passwordSecret` (a `kubernetes.io/basic-auth` Secret) since the chart never generates passwords: template-time randomness would rotate the password under a running application on every GitOps sync. |
| `roles[].inRoles` | []string | `[]` | Roles this role is a member of. |
| `roles[].passwordSecret` | string | unset | Required when `auth: password` on a non-owner role. |

### Overridable knobs (the profile provides defaults)

| Key | Type | Default | What it does |
|---|---|---|---|
| `instances` | integer or null | `null` | Instance count. Null = profile default (devel 1, prod 3). `prod` requires >= 3 — quorum failover is meaningless below it. |
| `storage.size` | string | `""` | Empty = profile default (devel `2Gi`, prod `10Gi`). |
| `storage.storageClass` | string | `""` | Empty = profile default (devel `cnpg-gp3-delete`, prod `cnpg-gp3`). |
| `walStorage.size` | string | `"5Gi"` | WAL volume size. `prod` only; `devel` skips the WAL volume entirely. |
| `resources` | object | `{}` | Raw Kubernetes `ResourceRequirements` (passthrough). Empty = profile default (devel `100m`/`256Mi` request + `512Mi` limit with `shared_buffers: 64MB`; prod `250m`/`512Mi` request + `1Gi` limit). A set value replaces the default wholesale, not merges with it. |
| `postgresql.parameters` | map | `{}` | Extra `postgresql.conf` parameters, merged over the profile's own (`synchronous_commit`, `shared_buffers`, `max_slot_wal_keep_size`). |
| `postgresql.extra_pg_hba` | []string | `[]` | Extra `pg_hba.conf` lines, appended **after** the catch-all `hostssl all all all cert`. hba is first-match, so these reach nothing today; kept for compatibility. Use `postgresql.pgHba.beforeCatchAll`. |
| `postgresql.pgHba.beforeCatchAll` | []string | `[]` | Extra `pg_hba.conf` lines placed after the scram and people lines and before the catch-all, where they can match. |
| `enableSuperuserAccess` | bool | `false` | `spec.enableSuperuserAccess`. |

### `serverTLS` (optional)

By default the operator mints a self-signed CA per cluster and signs the
server certificate from it. Naming an issuer moves the **server** side only
— client CA, replication certificates and `pg_hba` are unchanged.

| Key | Type | Default | What it does |
|---|---|---|---|
| `serverTLS.issuerRef.name` / `.kind` / `.group` | string | `""` | cert-manager issuer. Empty `name` = the operator's own CA (default). |
| `serverTLS.duration` / `.renewBefore` | string | `""` | Passed to the `Certificate` when set; cert-manager's own defaults otherwise. |
| `serverTLS.privateKey` | object | `{}` | Passthrough to the `Certificate`'s `spec.privateKey`, e.g. `{algorithm: ECDSA, size: 384}` — an issuer that signs one key type only (most Vault/OpenBAO roles) refuses any other. |
| `serverTLS.caCertificates` | string (PEM) | `""` | Required with `issuerRef.name`: the roots that verify the issued chain. Becomes the server CA Secret's `ca.crt`. The issued Secret's own `ca.crt` is not enough when the issuer sits below an intermediate — libpq will not accept a trust anchor that is not self-signed. |

The rendered `Certificate` covers every Service of the cluster fully
qualified: `{clusterName}-{rw,ro,r}.{namespace}.svc.cluster.local`. A client
under `sslmode=verify-full` must dial one of those names.

The `Certificate` sets `secretTemplate.labels: {cnpg.io/reload: "true"}` and
the `{clusterName}-server-ca` Secret carries the same label. CloudNativePG
reloads a user-provided server Secret only when it has that label; without
it a renewed certificate is not served until the instance restarts.

#### Names-only mode: Secrets that already exist

When something else already mints the server certificate Secret and the
server CA Secret (for example `app-db-server-tls` and `app-db-server-ca`) and
clients verify against that CA, name them and the chart renders nothing for
the server side:

| Key | Type | Default | What it does |
|---|---|---|---|
| `serverTLS.existingSecret` | string | `""` | Name of an existing `kubernetes.io/tls` Secret. Becomes `spec.certificates.serverTLSSecret`. |
| `serverTLS.existingCASecret` | string | `""` | Name of an existing Secret holding the CA in `ca.crt`. Becomes `spec.certificates.serverCASecret`. |

No `Certificate`, `Issuer` or CA `Secret` is rendered for the server side;
the client CA, replication and trust objects are unaffected. The render
fails when only one of the two names is set, and when they are combined with
`serverTLS.issuerRef` (the chart cannot both request the certificate and use
one that exists).

The chart does not own these Secrets, so their producer must label them
`cnpg.io/reload` (any value, for example `""`): CloudNativePG reloads a
referenced Secret only with that label, otherwise a renewed certificate is not
served until the instance restarts.

### `trust`, `replication`, `people` (optional, platform-installed)

Per-database client trust; the platform installs the chart once per cluster. Everything is off by default and a default render is unchanged. Model and ordering: [`authentication.md`](authentication.md).

| Key | Type | Default | Meaning |
|---|---|---|---|
| `trust.namespace` | string | `""` | cert-manager's cluster resource namespace, also trust-manager's trust namespace. Required with `ca.enabled` or `bundle.enabled`. |
| `trust.ca.enabled` | bool | `false` | Renders a self-signed `Issuer`, a CA `Certificate` (ECDSA P-384) in `trust.namespace`, and `ClusterIssuer` `cnpg-<namespace>-<clusterName>` using that CA. |
| `trust.ca.duration` / `.renewBefore` | string | `87600h` / unset | CA lifetime. |
| `trust.policy.enabled` | bool | `false` | Renders an approver-policy `CertificateRequestPolicy` (only the database namespace, `client auth` only, CN in `roles` plus `streaming_replica`, ECDSA only) and the `ClusterRole` + `RoleBinding` that let the requester `use` it. |
| `trust.policy.roles` | []string | `[]` | Common names admitted. Names starting `pg_` are refused. |
| `trust.policy.rolePattern` | string | `""` | An RE2 regular expression for common names not known at render time (a test cluster whose lanes create roles at runtime). Set, the rule gains `\|\| (!self.startsWith('pg_') && size(bytes(self)) <= 63 && self.matches(r'^(?:<pattern>)$'))`: a matching name is never `pg_*` and at most 63 bytes (PostgreSQL silently truncates a longer name). The render fails unless the pattern starts with `^` and ends with `$` (CEL `matches` is an unanchored search), and on a single quote or a line break. The chart wraps the pattern as `^(?:<pattern>)$`, so every top-level alternative is anchored. Empty = no pattern, and the render is unchanged. |
| `trust.policy.maxDuration` | string | `""` | Renders `spec.constraints.maxDuration` on the policy (a duration such as `24h`). Empty = none. |
| `trust.policy.requester.name` / `.namespace` | string | `cert-manager` / `cert-manager` | The ServiceAccount that requests on behalf of a `Certificate`; bound in the database namespace only. |
| `trust.bundle.enabled` | bool | `false` | Renders a trust-manager `Bundle` delivering `<clusterName>-client-ca` (key `ca.crt`, label `cnpg.io/reload`) into the database namespace. A `Bundle` is cluster-scoped and its Secret shares its name, so the cluster name must be unique across namespaces. |
| `trust.bundle.extraCertificates` | []string (PEM) | `[]` | Extra roots in the bundle, e.g. a people root. |
| `replication.enabled` | bool | `false` | Renders a `Certificate` (CN `streaming_replica`, `client auth`) from the ClusterIssuer and sets `certificates.clientCASecret: <clusterName>-client-ca` and `replicationTLSSecret` (the Secret name below) on the Cluster. |
| `replication.secretName` | string | `""` | Secret the replication `Certificate` writes. Empty = `<clusterName>-replication-tls`, which never collides with the operator's own `<clusterName>-replication`, `-ca` or `-server`. See `docs/adoption.md`. |
| `peopleOwners` | []string | `[]` | The roles the people admin role (`{peopleProject}_admin`) is a member of: the owners of the cluster's databases. Empty = `[bootstrap.initdb.owner]`. `pg_*` is refused. The three people roles carry the label `cnpg-cluster/people: <level>`. |
| `people[].email` / `.role` | string | `[]` | A row of the `people` pg_ident map and the database role the person may connect as. Roles starting `pg_` are refused. Non-empty `people` adds `hostssl all <roles> all cert map=people` before the catch-all. |

A `map=` in any `pg_hba` line that names no rows (`map=people` with empty `people`, or any other map name) fails the render.

### `monitoring`

Every instance pod serves the PostgreSQL exporter on port 9187 (port name
`metrics`). By default the chart renders a `monitoring.coreos.com/v1`
`PodMonitor` for the cluster's instance pods (`cnpg.io/cluster: {clusterName}`,
`cnpg.io/podRole: instance`), named after the cluster, so its scrape job is
`<namespace>/<clusterName>`. It is rendered only when the cluster serves the
`PodMonitor` API (`.Capabilities.APIVersions.Has "monitoring.coreos.com/v1/PodMonitor"`:
prometheus-operator, or the VictoriaMetrics operator's converter). A cluster
without those CRDs installs unchanged and the object is simply absent;
`helm template` cannot ask a cluster, so pass
`--api-versions monitoring.coreos.com/v1/PodMonitor` to see it. It is a chart
value rather than the operator's `Cluster.spec.monitoring.enablePodMonitor`
because that field is deprecated upstream: the CloudNativePG 1.30 monitoring
documentation ("Deprecation of Automatic `PodMonitor` Creation") says it will
be removed and tells users to create the `PodMonitor` manually. The chart never
sets it.

| Key | Type | Default | What it does |
|---|---|---|---|
| `monitoring.podMonitor.enabled` | bool | `true` | Render the `PodMonitor` when the `PodMonitor` API is served. `false` never renders it. |
| `monitoring.podMonitor.interval` | string | `""` | Scrape interval (e.g. `30s`). Empty = the scraper's default. |
| `monitoring.podMonitor.dropPgSettings` | bool | `true` | Drop the `cnpg_pg_settings_*` family (one series per PostgreSQL setting per instance, roughly 500-700) with a `metricRelabelings` rule. |
| `monitoring.podMonitor.keepPgSettings` | []string | the eight settings the upstream dashboard reads | With `dropPgSettings`, the `name` values of `cnpg_pg_settings_setting` kept anyway: `block_size`, `effective_cache_size`, `maintenance_work_mem`, `max_connections`, `random_page_cost`, `seq_page_cost`, `shared_buffers`, `work_mem`. Empty = drop the whole family. |
| `monitoring.podMonitor.metricRelabelings` | []object | `[]` | Passthrough to the endpoint, rendered AFTER the drop, so yours append. Write `action` on every rule: only the prometheus-operator CRD defaults it, and the VictoriaMetrics operator converts these objects. |
| `monitoring.podMonitor.labels` | map | `{}` | Extra labels on the `PodMonitor` object (merged with top-level `labels`). |
| `monitoring.networkPolicy.from` | []NetworkPolicyPeer | `[]` | Who may reach TCP 9187 on this cluster's instance pods. Non-empty renders `NetworkPolicy` `<clusterName>-metrics` (ingress, selector `cnpg.io/cluster: {clusterName}`, `cnpg.io/podRole: instance`); empty renders none. |
| `monitoring.networkPolicy.enabled` | bool | unset | Optional. `true` with an empty `from` fails the render (an empty peer list means allow-all, so there is no default scraper); `false` suppresses the policy. |
| `monitoring.networkPolicy.labels` | map | `{}` | Extra labels on the `NetworkPolicy` (merged with top-level `labels`). |

**Labels.** The exporter already puts `cluster="<clusterName>"` on its own
series (the CloudNativePG monitoring documentation shows
`cnpg_collector_up{cluster="cluster-example"} 1`), and the upstream Grafana
dashboard's `cluster` variable reads exactly that label from
`cnpg_collector_up`; its other variables use `namespace` and `pod`, which the
scrape adds. So the chart adds no `cluster` relabeling: with the scraper's
default `honor_labels: false`, a target label of that name would move the
exporter's value to `exported_cluster` and break the dashboard. The upstream
`cluster` chart's own PodMonitor adds none either.

**The `pg_settings` drop and the dashboard.** The upstream dashboard reads
`cnpg_pg_settings_setting` for the eight settings above, so the default drop
keeps those and removes the rest (three relabel rules: mark the kept names with a
temporary label, drop the family's unmarked series, then `labeldrop` the temporary
label, because Prometheus does not reliably strip `__`-prefixed labels after metric
relabeling).

The exporter is served over plain HTTP; the chart does not enable
`spec.monitoring.tls`. A default-deny ingress policy must admit the scraper to
port 9187 on the instance pods: set `monitoring.networkPolicy.from`.

### `scheduling` (estate facts — no default)

| Key | Type | Default | What it does |
|---|---|---|---|
| `scheduling.databasePool` | string | `""` | Node pool name. Selects `nodeSelector: {karpenter.sh/nodepool: <value>}` and adds a matching `Equal`/`NoSchedule` toleration for it automatically. Pins both profiles equally — there is no profile-aware default (unlike releases before the current one; see `docs/adoption.md`). |
| `scheduling.tolerations` | []object | `[]` | Extra raw Kubernetes tolerations (passthrough), appended after the pool's own (if `databasePool` is set). |
| `scheduling.hardSpread` | bool or null | `null` | `true` renders `affinity.podAntiAffinityType: required` and a zone spread with `whenUnsatisfiable: DoNotSchedule`; `false` renders no anti-affinity and `ScheduleAnyway`. `null` follows the profile (hard on `prod`, soft on `devel`). |

### `karpenter` (off by default)

| Key | Type | Default | What it does |
|---|---|---|---|
| `karpenter.doNotDisrupt` | bool | `false` | `true` puts `karpenter.sh/do-not-disrupt: "true"` on every instance pod (`spec.inheritedMetadata.annotations`), on both profiles: Karpenter never evicts an instance, so a drift or expiry drain of its node waits for the node pool's `terminationGracePeriod` and then force-deletes the pod, the primary included. Leave it off on a node pool with `consolidationPolicy: WhenEmpty`: consolidation never picks a node that runs a pod, and a planned drain is safe without it (below). Turn it on for a cluster on a pool that consolidates under-utilised nodes (`WhenEmptyOrUnderutilized`, `Balanced`). Releases before this key rendered the annotation on every `prod` cluster. |

How a Karpenter drain goes without the annotation: Karpenter taints the node
`karpenter.sh/disrupted:NoSchedule` (it does not cordon) and evicts its pods
through the Eviction API, which honours PodDisruptionBudgets. The operator
treats that taint as a drain (`karpenter.sh/disrupted` is in its default
`DRAIN_TAINTS`, next to `node.kubernetes.io/unschedulable`) and switches the
primary over to a ready replica on another node; the former primary is then a
replica. On `prod` (`enablePDB: true`, three instances) the operator's
`<clusterName>` budget lets one replica go at a time and `<clusterName>-primary`
none, so replicas leave one by one, each recreated on another node (same
zone, its volume is zonal) and ready before the next. A drain stays blocked
only while the cluster is short of a ready replica; then Karpenter keeps
retrying until the node pool's `terminationGracePeriod`, and the platform's
`CNPGInstanceOnDisruptedNode` alert fires (`docs/runbooks.md`).

Switching the key off on a running cluster leaves the annotation on the
running pods: CloudNativePG patches added or changed inherited annotations
onto pods in place (no restart) but never removes one. Take it off by hand
(metadata only, no restart):
`kubectl annotate pod -n <namespace> -l cnpg.io/cluster=<clusterName> karpenter.sh/do-not-disrupt-`.

## charts/cnpg-database

The chart a product installs (typically as a dependency of its own `-infra`
chart) against the cluster the platform installed with `cnpg-cluster`. It
renders, in the release namespace only, `Database` objects, unprivileged
`DatabaseRole` objects and a cert-manager `Certificate` per role that asks for
a client certificate. It renders nothing else.

### Identity and guard

One render-time guard (`templates/guard.yaml`) checks these; a mismatch fails
the render instead of leaving a `Database` that never reconciles.

| Key | Type | Default | What it does |
|---|---|---|---|
| `clusterName` | string | required | Name of the platform's CNPG `Cluster`; a DNS label. |
| `namespace` | string | `""` | Optional. When set it must equal the release namespace; the chart renders into the namespace it is installed into. |
| `databaseName` | string | `""` | The primary database (`spec.name`). Empty renders none. Shape `^[a-z][a-z0-9_]{0,62}$`; `postgres`, `template0` and `template1` are refused. |
| `owner` | string | `app` | Owner of the primary database and default owner of `databases[]`. Shape `^[a-z][a-z0-9_-]{0,62}$`; `pg_*` is refused. |
| `expect.clusterName` / `expect.databaseName` / `expect.owner` | string | unset | Exact-match assertions for a product that derives these names from its own install name; a mismatch fails the render. |
| `allowedConsumers` | []string | `[]` | Retired: no-op, kept for values compatibility. |
| `reclaimPolicy` | string | `""` | The reclaim policy of every `Database` and `DatabaseRole` that sets none of its own: `delete` drops the database or role with the object (a preview lane, an ephemeral installation), `retain` keeps it. Empty = the operator's default (`retain`). |

### A platform database release (`slot`)

One component in one lane, installed as a release of its own. Set `slot.component` and `slot.lane` and every name is derived; one over PostgreSQL's 63 characters is refused, never cut. `databaseName` must stay unset, and `roles[]` adds further roles.

| Key | Type | Default | What it does |
|---|---|---|---|
| `slot.component` / `slot.lane` | string | `""` | Lower-case letters, digits and `-`, starting with a letter. Derive the database `<component>_<lane>` (owner `<component>_<lane>_owner`), the `Database` object `<clusterName>-<component>-<lane>`, and the roles `<component>_<lane>_owner` (the migration's) and `<component>_<lane>_app` (the application's), `-` as `_`. Empty component = off. |
| `slot.auth` | string | `certificate` | `certificate`: a client certificate per role, Secret `<clusterName>-role-<component>-<lane>-owner` and `-app`. `password`: a generated basic-auth Secret per role under the same names. |
| `slot.connectionLimit` / `slot.appConnectionLimit` | int | `-1` | `CONNECTION LIMIT` of the database and of the app role. |
| `slot.locale` | string | `""` | The `LOCALE` (`lc_collate` and `lc_ctype`) the slot's database is created with, e.g. `en_US.UTF-8`; a name the cluster's image has. Renders `spec.locale` and `spec.template: template0` on the `Database` (a locale other than `template1`'s needs `template0`). Empty renders neither: the cluster's default. CloudNativePG applies it at `CREATE DATABASE` only and never alters a database that exists (its `locale` fields are immutable once set), so setting it on a live database does nothing until the database is dropped and recreated. |

### `grants` (needs `slot`)

| Key | Type | Default | What it does |
|---|---|---|---|
| `grants.enabled` | bool | `false` | A Job (Helm `post-install,post-upgrade` hook; Argo CD `PostSync`) runs `cnpgctl grants` as the slot's owner: `CONNECT` and `TEMPORARY` revoked from `PUBLIC`, `CONNECT` granted to this release's login roles and `extraConnect`. It waits for the database and its roles. Schema-level grants stay the application's migration's. |
| `grants.extraConnect` | []string | `[]` | Roles outside this release that may connect (the cluster's people roles, an analytics role). `pg_*` is refused. |
| `grants.host` / `grants.port` | string / int | `<clusterName>-rw.<namespace>.svc.cluster.local` / `5432` | Where the Job connects, with `sslmode=verify-full`. |
| `grants.serverCASecret` / `grants.serverCAKey` | string | `<clusterName>-server-ca` / `ca.crt` | The CA the server certificate is verified against. |
| `grants.timeout` / `grants.activeDeadlineSeconds` | string / int | `10m` / `900` | How long it waits for the database and roles; when the Job is failed. |
| `grants.image` | object | `ghcr.io/truvity/cnpg/cnpgctl`, tag = appVersion | The cnpgctl image. |
| `grants.resources` | object | 10m/32Mi, limit 64Mi | |

### `databases[]`

| Key | Type | Default | What it does |
|---|---|---|---|
| `databases[].name` | string | required | Database name, same shape as `databaseName`; names are compared with `_` and `-` equal, duplicates are refused. The object name is `{clusterName}-{name}` with `_` as `-`. |
| `databases[].owner` | string | `owner` | Owner role. |
| `databases[].ensure` | string | `present` | `present` or `absent`. |
| `databases[].databaseReclaimPolicy` | string | unset | `retain` or `delete`. |
| `databases[].schemas` | []string | `[]` | Declarative schemas, owned by `owner`. |

### `roles[]`

`superuser`, `replication`, `bypassrls`, `createrole` and `createdb` are
refused at render time (the platform's admission policy refuses them as well).
A role name starting with `pg_`, and membership in a `pg_*` role through
`inRoles`, are refused.

| Key | Type | Default | What it does |
|---|---|---|---|
| `roles[].name` | string | required | Role name, `^[a-z][a-z0-9_-]{0,62}$`. Also the certificate `commonName`. The object name is `{clusterName}-role-{name}` with `_` as `-`. |
| `roles[].login` / `inherit` / `inRoles` / `connectionLimit` / `passwordSecret` / `disablePassword` / `validUntil` / `comment` / `ensure` / `databaseRoleReclaimPolicy` | | CNPG defaults | Passed to the `DatabaseRole` spec unchanged; `login` defaults to `true`, `ensure` to `present`. |
| `roles[].objectName` / `labels` | string / map | `{clusterName}-role-{name}` / none | Override the `DatabaseRole` object name, and put labels on it (and on the generated-password objects unless `generatedPassword.labels` is set). For a product that must keep the names it already renders. |
| `roles[].databaseRole` | bool | `true` | `false` renders only the generated `Password` and `ExternalSecret`, no `DatabaseRole`: for a consumer whose own `Cluster` declares the managed role and only needs the password Secret. Requires `generatedPassword`; refused together with `clientCertificate`, `passwordSecret`, `objectName`, and `login`, `inherit`, `inRoles`, `connectionLimit`, `disablePassword`, `validUntil`, `comment`, `ensure`, `databaseRoleReclaimPolicy` (they only configure a `DatabaseRole`). The Password and ExternalSecret are identical to the `true` case. |
| `roles[].generatedPassword` | object | unset | Opt-in, a password the chart can generate without rotating it. Renders an External Secrets `Password` generator and a once-only `ExternalSecret` (`refreshInterval: "0"`, a `kubernetes.io/basic-auth` Secret with `username` the role name), both named `secretName`, and points the `DatabaseRole`'s `passwordSecret` at that Secret. **Needs the External Secrets CRDs** (`generators.external-secrets.io/v1alpha1` Password, `external-secrets.io/v1` ExternalSecret) and a running operator; a role without it renders none of this, so the dependency is optional. The chart does not check for the CRDs (the same as the cert-manager `Certificate`; `helm template` cannot see them): an install without them fails at apply. It is generated once and never refreshed: a refresh would mint a new password and lock out every pod that holds the old one. A rollover is a deliberate act with a restart. |
| `roles[].generatedPassword.secretName` | string | required | Name of the Secret, the `Password` and the `ExternalSecret`. A name that already exists in a cluster must be passed unchanged, or the password is regenerated. An alternative to a client certificate, to `passwordSecret` (unless equal) and to `disablePassword: true`; each combination fails the render. |
| `roles[].generatedPassword.labels` | map | unset | Labels on the `Password` and the `ExternalSecret` only. Unset (or empty), they carry the role's `labels`, as before; set, they carry these instead, so a consumer whose generator objects have labels different from its `DatabaseRole` renders no label churn. |
| `roles[].generatedPassword.length` / `digits` / `symbols` / `noUpper` / `allowRepeat` | | `32` / `5` / `0` / `false` / `true` | The generator's spec. No symbols by default: the password is read back into a connection string. |
| `roles[].clientCertificate.enabled` | bool | `false` | Renders a `Certificate` into Secret `{clusterName}-role-{name}` (`_` as `-`), `commonName` the role name, usage `client auth`, `rotationPolicy: Always`, `secretTemplate.labels: {cnpg.io/reload: "true"}`. Needs `login: true` and no `passwordSecret`. |
| `roles[].clientCertificate.algorithm` / `size` / `duration` / `renewBefore` | | from `clientCertificate.*` | Per-role override of the defaults below. `size` defaults to 256 for `ECDSA` and 2048 for `RSA`. |
| `roles[].clientCertificate.issuerRef` | object | from `clientCertificateIssuerRef` | `name`, `kind` (`ClusterIssuer` or `Issuer`), `group`. |
| `roles[].clientCertificate.additionalOutputFormats` | []string | `[]` | `[DER]` adds the key as PKCS#8 DER in the Secret, for Java clients (pgjdbc). |

### Certificate defaults

| Key | Type | Default | What it does |
|---|---|---|---|
| `clientCertificate.algorithm` | string | `ECDSA` | `ECDSA` (P-256) or `RSA`. |
| `clientCertificate.size` / `duration` / `renewBefore` / `additionalOutputFormats` | | unset | Defaults for every role's certificate. |
| `clientCertificateIssuerRef` | object | `{}` | Empty name = the platform's naming contract, `ClusterIssuer` `cnpg-{namespace}-{clusterName}`. |

## charts/cnpg-client

A **library chart** (`type: library`): it renders nothing on its own. An
application chart lists it as a dependency and includes its named templates
to connect to a CNPG cluster with a client certificate and
`sslmode=verify-full`. Every template takes one dict,
`(dict "context" $ "client" .Values.postgres)`; `context` is the calling
chart's root context and `client` holds the inputs below.

```yaml
# Chart.yaml of the application
dependencies:
  - name: cnpg-client
    version: <release>
    repository: oci://ghcr.io/truvity/charts
```

Naming contract, shared with `cnpg-cluster`: the role's client certificate is
the Secret `<cluster>-role-<role>` (`tls.crt`, `tls.key`, optionally
`key.der`); the server CA is the Secret `<cluster>-server-ca` (`ca.crt`).

| Template | Render under | Output |
|---|---|---|
| `cnpg-client.volumes` | pod `volumes:` | one projected volume with both Secrets |
| `cnpg-client.volumeMounts` | container `volumeMounts:` | the volume, read-only |
| `cnpg-client.env` | container `env:` | `PGHOST`, `PGPORT`, `PGDATABASE`, `PGUSER`, `PGSSLMODE=verify-full`, `PGSSLROOTCERT`, `PGSSLCERT`, `PGSSLKEY`, plus the optional URL variables |
| `cnpg-client.networkPolicy` | a manifest of its own | egress from `podSelector` to `cnpg.io/cluster: <cluster>` on the port |

| Input | Type | Default | What it does |
|---|---|---|---|
| `cluster` | string | required | The CNPG `Cluster` name (a DNS label). |
| `role` | string | required | The role the certificate names; becomes `PGUSER`. Lower-case letters, digits, `-` and `_`; never a `pg_` role. `PGUSER` and the certificate name keep the role as written; the Secret name slugs `_` to `-` (`app_rw` reads `<cluster>-role-app-rw`). |
| `database` | string | `""` | `PGDATABASE`; left out when empty. |
| `namespace` | string | release namespace | The cluster's namespace, for the host name. |
| `service` | `rw`\|`ro`\|`r` | `rw` | Which cluster Service to connect to. |
| `clusterDomain` | string | `""` | Empty renders the short `<cluster>-<service>.<namespace>.svc` host; set it to append a cluster domain. |
| `port` | int | `5432` | `PGPORT` and the policy port. |
| `sslmode` | string | `verify-full` | Only `verify-full` is accepted; anything else fails the render. |
| `mountPath` | string | `/var/run/cnpg-client` | Directory of the projected files. |
| `volumeName` | string | `cnpg-client` | Name of the volume. |
| `keyDer` | bool | `false` | Also project `key.der` (DER PKCS#8), which pgjdbc reads. |
| `certMode`, `keyMode` | string | `0444`, `0440` | File modes. libpq accepts a root-owned key up to `0640`; a non-root pod reads `0440` through `securityContext.fsGroup`, which the pod must set. |
| `dsnEnv` | string | `""` | Name of an extra env var carrying a `postgresql://` URL (all TLS parameters included). |
| `jdbcEnv` | string | `""` | Name of an extra env var carrying a `jdbc:postgresql://` URL; needs `keyDer: true`. |
| `sslfactory` | string | `org.postgresql.ssl.jdbc4.LibPQFactory` | The JDBC `sslfactory`. |
| `podSelector` | map | required for the policy | `matchLabels` of the application's pods. |
| `clusterNamespaceSelector` | bool | `false` | Add a namespace selector for `namespace`, for a cluster outside the release's namespace. |
| `name` | string | `<release>-cnpg-<cluster>` | NetworkPolicy name. |

An input that is not listed fails the render (a library template has no
`values.schema.json`). The policy selects the application's pods for Egress,
which denies their other egress, DNS included; NetworkPolicies add up, so the
application's own chart grants what else it needs. See
[connecting.md](connecting.md) for driver notes.
