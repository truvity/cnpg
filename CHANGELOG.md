# Changelog

One heading per tag, newest first, prose written for a consumer deciding
whether to move. See `docs/adoption.md` for the zero-diff gate every
upgrade is expected to clear.

## v2.58.1

- **Fixed (chart `cnpg-restore-drill`, `platformEgress.enabled`): the runners can connect to the restored database where the network policy implementation resolves a Service's ClusterIP by the policy's pod selector.** `<release>-runner-egress` selects the drill instances by `cnpg.io/cluster` alone; it also asked for `cnpg.io/podRole: instance`, which the `<drill>-rw` Service does not select on, so the connection timed out although the recovery had worked. The ingress policy is unchanged. **Changes only a render with `platformEgress.enabled`.**

## v2.58.0

- **Added (chart `cnpg-platform`): per-namespace rules for the database guard, `admission.databaseRoleGuard.namespaces`.** In a namespace with an entry, a product's `DatabaseRole` and `Database` are named under the project's role prefixes and never take a name the platform renders, its `inRoles` stay under them, and a `Database`'s `spec.owner` and schema owners are held to the same; what the platform renders (people roles included) is listed by exact name and valid only on its canonical object. A second `ValidatingAdmissionPolicy`, `<name>-database`, covers `Database`. `exemptLabel` is refused together with entries. **No default change:** with no entry, every existing render is byte for byte what it was.

## v2.57.0

- **Added: egress policies for the jobs**, for a namespace whose baseline isolates egress and does not admit its own pods to each other.
  - **Chart `cnpg-restore-drill`, `platformEgress.enabled`.** `<release>-recovery-egress`: the recovery Job's pod to TCP 443 outside `except`. `<release>-runner-egress`: the runners to the drill instances on 5432.
  - **Chart `cnpg-monthly-copy`, `platformEgress.enabled`.** `<release>-platform-egress`: the copy pods to TCP 443 outside `except`.
  - **Chart `cnpg-cluster`, and `cnpg-projects` by generation, `guards.emptyBootstrap.platformEgress.enabled`.** `<clusterName>-bootstrap-guard`: the guard's pod to TCP 443 outside `except`, as a hook one weight before the Job. Turned off again, the last hook object stays until it is deleted by hand, like the guard's other hook objects.
  - **`except`** defaults to `10.0.0.0/8`, `172.16.0.0/12`, `192.168.0.0/16` and `169.254.0.0/16`, as for the instances' `platformEgress`.
  - **Not in them:** DNS, the Kubernetes API server and the Pod Identity agent, which the namespace's baseline names.
- **No default change.** Every value is off by default, and without them every existing render is byte for byte what it was.

## v2.56.0

- **Added (chart `cnpg-cluster`, and `cnpg-projects` by generation): `serviceAccount.annotations` and `serviceAccount.labels`**, rendered into `spec.serviceAccountTemplate`, so a cluster outside EKS can name its archive role by web identity.
- **Added (chart `cnpg-restore-drill`): `restoreServiceAccount.annotations` and `.labels`**, per drill, which renders the restore ServiceAccount `<drillName>` with them. `docs/restore-drill.md` describes the web identity way beside Pod Identity.
- **No default change.** Without the new keys every existing render is byte for byte what it was.

## v2.55.0

- **Added (chart `cnpg-monthly-copy`, `cnpgctl monthly-copy`, Go package `pkg/monthly`): one restorable copy per database per month in a long-retention bucket.** A daily CronJob copies, for every month the source archive still holds (and keeps failing for a month that was never copied, until it is listed in `acceptedMissing`), the first completed base backup that can be restored and exactly the WAL from its beginning to its end (server-side S3 copy, `backup.info` last, object sizes verified, with a manifest; an interrupted copy goes on where it stopped). It reads the source with the cluster's restore identity, needs no database access and deletes nothing. An optional alert, `CnpgMonthlyCopyMissing`. Design and restore: `docs/monthly-copy.md`.
- **Added (chart `cnpg-backup-access`): `restore.monthlyCopy`**, which lets the restore role write and read back one prefix of the monthly bucket. No delete right.
- **Added (chart `cnpg-restore-drill`, `cnpgctl drill --result-name`, `--databases-from-restore`): `drills[].jobName`**, a second drill of the same cluster, for testing the monthly copies. It requires `exporter.enabled: false`.
- **Fixed (`cnpgctl drill`): a run deletes only the objects it created**, and one that finds another run's objects ends as "already running".
- **No default change.** Without the new keys every existing render is byte for byte what it was.

## v2.54.0

- **Added (chart `cnpg-backup-access`, Go package `backupstore`): `bucket.kms.previousKeyAliases` with `previousKeyAccess` (`VaultKey.PreviousAliases`, `PreviousAccess`), so a bucket's default key can be changed without stopping the archive or losing the older backups.** Each role gains a `KmsPrevious…` statement, through S3 and for its bucket only, on the keys that carry one of the listed aliases. `previousKeyAccess: write` gives the role there what it has on `keyAlias` (the archiver writes and reads, the restorer reads): use it while the bucket may still encrypt with the old key. `previousKeyAccess: decrypt` allows `kms:Decrypt` only: use it once the bucket encrypts with the new key, and remove the alias when the last object under the old key has expired. The value is required with the aliases. **No default change:** unset renders nothing.

## v2.53.0

- **Fixed (charts `cnpg-cluster`, `cnpg-projects` and `cnpg-project-platform`): scheduled base backups are taken from the primary, so a completed backup of a quiet database is restorable.** Before, the `ScheduledBackup` named no target and the operator took it from a standby.
  - **What went wrong.** A base backup needs the WAL up to its end. PostgreSQL switches and archives that last segment itself only when the backup runs on the primary. From a standby of a database with no writes, the segment stayed unarchived until the next write, the `Backup` read `completed`, and a restore failed with `WAL ends before end of online backup`. A restore drill found it.
  - **What changes in a render.** Every `ScheduledBackup` gains `target: primary`. The base backup's read load moves to the primary; it runs once a day by default.
  - **To keep the old behaviour**, set `backup.target: prefer-standby` (`scheduledBackups[].target` in the platform charts), for a large database that writes all the time.
  - **Backups already taken from a standby** become restorable at the next WAL switch on the primary: any write followed by `archive_timeout`, or `select pg_switch_wal()`.

- **Added (chart `cnpg-cluster`, and `cnpg-projects` by generation): `platformEgress`, the platform's egress policy from a cluster's instances, the counterpart of `platformIngress`.**
  - **What it renders.** On, the chart renders the NetworkPolicy `<clusterName>-platform-egress`. It selects `cnpg.io/cluster: <clusterName>` and lists Egress only.
  - **What it allows.** The cluster's own instances on 5432 and 8000 (streaming replication, `pg_rewind`, the join of a replica). TCP 443 to `0.0.0.0/0` outside `except`, for the object store (WAL archive and base backups).
  - **The `except` default.** `10.0.0.0/8`, `172.16.0.0/12`, `192.168.0.0/16` and `169.254.0.0/16`. The schema takes IPv4 ranges only.
  - **What it leaves out.** DNS and the Kubernetes API server: the namespace's baseline names those. Turn it on only in a namespace whose baseline already isolates egress; elsewhere, listing Egress would leave the instances without DNS.
  - **No default change.** It is off by default, and every existing render is byte for byte what it was.
  - **Tests.** New tests `TestPlatformEgress` and `TestPlatformEgressExcept`, and the golden case `platform-network` (`platformIngress` and `platformEgress` on, which `cnpg-projects` must render identically).

## v2.52.0

- **Added (chart `cnpg-cluster`, and `cnpg-projects` by generation): `trust.policy.rolePattern` and `trust.policy.maxDuration` on the client approver policy.** `rolePattern` is an RE2 regular expression for common names that are not known at render time, such as the per-lane roles a test cluster creates at runtime. Set, the policy's common-name rule gains `|| (!self.startsWith('pg_') && size(bytes(self)) <= 63 && self.matches(r'^(?:<pattern>)$'))` after the static list (the chart wraps the pattern, so every top-level alternative is anchored: RE2 reads a bare `^a|b$` as `(^a)|(b$)`), and its message names the pattern; a name must still not start with `pg_` and is capped at 63 bytes, because PostgreSQL silently truncates a longer role name. The render fails unless the pattern starts with `^` and ends with `$` (CEL `matches` is an unanchored search, so an unanchored pattern would admit every name that merely contains a match), and fails on a single quote or a line break, which would break the CEL raw string. `streaming_replica` stays in the static list only. `maxDuration` renders `spec.constraints.maxDuration` on the same policy. **No default change:** both keys are empty by default and unset renders nothing, so every existing render is byte for byte what it was. New tests `TestRolePattern_UnsetIsByteIdentical`, `TestRolePattern_RendersTheRule`, `TestRolePattern_Refused`, `TestPolicyMaxDuration`, the golden case `trust-policy-pattern` and three negative fixtures under `tests/invalid/cnpg-cluster/`.

## v2.51.0

- **Added (cnpgctl grants, Go package `dbgrants`): the grants Job logs what it ran and what it changed.** It prints each statement before it runs (`sql: ...`), the database's ACL (`pg_database.datacl`, PostgreSQL's default when NULL) before and after, and their difference: `changed: +<aclitem> -<aclitem>`, or `changed: none` when no privilege moved, so the log of a resync proves it changed nothing. Reading the ACL needs no privilege beyond the owner's. `dbgrants.Options.Log` receives these lines (nil discards); the ACL is read through the new optional `dbgrants.ACLReader` interface, which `PGConn` implements, so a custom `Conn` without it still works and logs `acl: not read`. **No chart change:** every render is byte for byte what it was. New tests `TestDiffACL`, `TestApply_LogsStatementsAndACLDiff`, `TestApply_ResyncChangedNone`.

- **Added (chart `cnpg-database`): `slot.locale`, the locale a slot's database is created with.** Set, the slot's `Database` renders `spec.locale` and `spec.template: template0` (a locale other than `template1`'s needs `template0`); unset, nothing changes and every existing render is identical. CloudNativePG applies the locale at `CREATE DATABASE` only: it never alters a database that exists, so a release that adds it to a live database must drop and recreate the database (an empty one) for it to take effect. The `cnpgctl` image tag on the grants Job follows the release.

## v2.50.0

- **Added (client `@truvity/cnpg-client`): published to npmjs.org as well as GitHub Packages.** A `v*` tag now also publishes the TypeScript client to npmjs.org by npm trusted publishing (no npm token anywhere), so `npm install @truvity/cnpg-client` needs no `.npmrc` and no token. The GitHub Packages copy is published as before; it is retired once the consumers that map the `@truvity` scope to it have moved. **Upgrade:** none for a consumer; to use the npmjs copy, drop the `@truvity:registry` line for this package.

## v2.49.0

- **Fixed (cnpgctl drill): a database minimum of 0 (`--min-rows <db>=0`) also accepts a database with no user tables, for a freshly provisioned database that the application has not migrated yet.** Before, an empty database failed "no user table" whatever its minimum. With no minimum, or a minimum of 1 or more, an empty database still fails as before, and a per-table minimum on an empty database still fails with "table not found".

- **Changed (chart `cnpg-cluster`): the stuck-reload guard's default `activeDeadlineSeconds` is 240 (was 120).** The deadline counts from Job start, so on a node that has never pulled the cnpgctl image the pull alone could fail a run before the guard started, and the failed Job raised a job-failed alert. A run on a warm node is unchanged. Set `guards.stuckReload.activeDeadlineSeconds` to keep 120. **No other default changes:** schedule, history limits, `backoffLimit` and `ttlSecondsAfterFinished` are as before.

## v2.48.0

- **Added (chart `cnpg-database`): `grants.serviceAccount`, so the grants Job can run as a ServiceAccount other than the namespace's `default`.** The Job needs no Kubernetes API and mounts no token, but an admission policy that refuses pods on a namespace's `default` ServiceAccount refused its pod, so the post-install/post-upgrade hook waited out `activeDeadlineSeconds` and the release failed. `grants.serviceAccount.create: true` renders a ServiceAccount with no permissions and `automountServiceAccountToken: false`, named `grants.serviceAccount.name` or `<clusterName>-<component>-<lane>-grants`, as a plain resource (it exists before the hook runs), and the Job runs as it. `grants.serviceAccount.name` alone runs the Job as that existing ServiceAccount and renders none. The schema refuses a name that is not a DNS label. **No default change:** unset, no `serviceAccountName` and no ServiceAccount are rendered, so every existing render is byte for byte what it was. New test `TestGrants_ServiceAccount`.

## v2.47.0

- **Added (chart `cnpg-cluster`, and `cnpg-projects` by generation): `smartShutdownTimeout`, which bounds how long a switchover leaves a cluster without a writable primary.** It renders `spec.smartShutdownTimeout`: the seconds a stopping instance waits in PostgreSQL's smart shutdown for its client sessions before a fast shutdown ends them. During a switchover the old primary keeps the primary lease through that wait while the `-rw` Service already has no endpoint. With the operator's default of 180 s, a client holding an idle connection can leave the cluster without a writer for about three minutes. A value such as 15 ends those sessions sooner, and their pools reconnect to the new primary. **No default change:** unset (`null`), nothing is rendered and the operator's 180 s applies, so every existing render is byte for byte what it was. New test `TestSmartShutdownTimeout_UnsetByDefault`.

## v2.46.1

- **Changed (chart `cnpg-cluster`, and `cnpg-projects` by generation): the stuck-reload guard churns fewer pods.** `guards.stuckReload.schedule` defaults to `*/5 * * * *` (was `*/3 * * * *`) and must be a 5-field cron string (macros and `CRON_TZ=` are refused at render time). The CronJob keeps no successful Job and one failed Job (were 1 and 3), and a finished Job is deleted 120 s after it ends (`ttlSecondsAfterFinished`). A stuck Cluster is now reloaded within `stuckFor` plus 5 minutes. Set `schedule` to keep the old cadence.

## v2.46.0

- **Added (chart `cnpg-backup-access`): `clusters[].roleNames.defaultRoles: false` renders only the explicit roles, for a cluster born on its explicit names.** No `<rolePrefix>-<cluster>-archive|restore` Role is rendered. The entry must set `roleNames.archive`, `roleNames.restore` (when restore is on) and `bindExplicit: true`, and the associations bind the explicit roles. `archive.association: false` still renders the archive role alone, so the roles can be made before the cluster exists. `global.rolePrefix` is required only while some cluster renders default roles. **No default change:** without the key, every render is byte for byte what it was.

## v2.45.0

- **Added (chart `cnpg-backup-access`, Go package `backupstore`): a vault mode for a bucket in another account that encrypts by default with SSE-KMS by a dedicated key (S3 Bucket Key on).** `bucket.kms.keyAlias` and `bucket.kms.accountID` (both or neither; `TenantRolePolicyArgs.VaultKey` in Go) drop the `AES256` condition on `s3:PutObject`, limit `s3:ListBucket` with `StringLikeIfExists` on the cluster's prefix (so HeadBucket still passes), and add `Kms1Archive` (`kms:GenerateDataKey*`, `kms:Decrypt`) / `Kms1Restore` (`kms:Decrypt`) on the key by alias, through S3, for this bucket only. A half-set `bucket.kms`, an `alias/aws/...` alias or a non-12-digit account is refused. Set the cluster's `backup.encryption: ""` with it, so barman sends no SSE header and the bucket's default key applies. **No default change:** without `bucket.kms` every render and policy is byte for byte what it was.

## v2.44.0

- **Fixed (pgclient):** on pgx 5.13 or later a pgclient connection sent no client certificate, so certificate auth failed with "connection requires a valid client certificate" (SQLSTATE 28000). pgx 5.13 keeps a file-backed certificate in a loader tied to the parsed TLS configuration, and pgclient's `BeforeConnect` hands each new connection a freshly parsed one. pgclient now reads `tls.crt` and `tls.key` at each TLS handshake (`GetClientCertificate`). The certificate is sent on any pgx version and whatever acceptable-CA list the server names, and a renewed Secret is used by the next connection. pgx moves to 5.13.0. **Consumers on pgx 5.13+ need this release;** until they take it, hold pgx below 5.13. New test `TestClientCertificateSurvivesBeforeConnect` (fails before the fix). Because the certificate is now always sent, a certificate from the wrong authority is refused by the server with a TLS alert ("remote error: tls: unknown certificate authority") instead of PostgreSQL 28000; `IsRetryable` treats such a server alert as final, so it is not retried.
- **Added (cnpg-database):** the grants Job and its NetworkPolicy, both named `<clusterName>-<component>-<lane>-grants`, are refused at render time when that name is over 63 characters (the Job's name is its pods' `job-name` label value). Before, such a release rendered and failed at apply. A name of 63 or fewer renders as before: no existing render moves. New test `TestGrants_NameOver63`.
- **Fixed (cnpg-cluster, cnpg-projects):** a shared cluster's client-CA trust-manager Bundle no longer collides across namespaces. The Bundle is cluster-scoped and its target Secret takes its name, so two clusters of one name in different namespaces (kernel's shared `primary-pg`, one per namespace) rendered one Bundle `<clusterName>-client-ca`. Only one namespace got its client-CA Secret, and the others' Clusters stayed at 0 instances ("missing specified client CA secret"). The new opt-in `trust.bundle.namespaced: true` names the Bundle and its Secret after the namespace-unique trust name, `cnpg-<namespace>-<clusterName>-client-ca` (refused over 63 characters), and the Cluster's `spec.certificates.clientCASecret` follows. Off by default, so every existing cluster renders the same objects; the goldens change only in the Bundle's rendered template comment. trust-manager must be authorized for the new Secret name. Every other cluster-scoped object a cluster renders (ClusterIssuer, CertificateRequestPolicy, ClusterRole) already uses the namespace-unique trust name. New tests `TestClientCABundle_NamespacedNames` (cnpg-cluster) and `TestSharedClustersAcrossNamespaces` (cnpg-projects, three namespaces at once).

## v2.43.1

- Dependency updates.

## v2.43.0

- **Fix (chart `cnpg-database`): a role key asked for as DER is PKCS#8.** cert-manager encodes keys as PKCS#1 (SEC1 for ECDSA) by default and the DER output keeps that, but pgjdbc reads only PKCS#8 DER (`Could not read SSL key file ... overrun`). With `DER` in `additionalOutputFormats` the Certificate now sets `privateKey.encoding: PKCS8`; `clientCertificate.encoding` (`PKCS1` | `PKCS8`, per role or chart-wide) sets it explicitly. Without DER and without an encoding nothing changes. An existing Certificate is not re-issued for the encoding alone: renew it once (or delete its Secret).
- **Feature (chart `cnpg-cluster`, and `cnpg-projects` by generation): `platformIngress`,** an opt-in NetworkPolicy on the instances that admits the operator (8000, 5432), the instances themselves and every `cnpg-database` grants Job (5432). For a shared cluster whose products render their own ingress policies on it: once any policy selects the instances, the operator's status probes and the grants Job are refused otherwise. Off by default.

## v2.42.0

- **Feature (chart `cnpg-database`, `cnpgctl`): a platform database release.** `slot.component` and `slot.lane` derive every name of one component in one lane: the database `<component>_<lane>`, its roles `<component>_<lane>_owner` and `<component>_<lane>_app`, and their credentials `<clusterName>-role-<component>-<lane>-owner|app` (a client certificate, or with `slot.auth: password` a generated basic-auth Secret). A name over 63 characters is refused, never cut. `reclaimPolicy` sets the reclaim policy of every `Database` and `DatabaseRole` that sets none (`delete` for a preview lane or an ephemeral installation). `grants.enabled` adds a hook Job running the new `cnpgctl grants` as the owner: `CONNECT` and `TEMPORARY` revoked from `PUBLIC`, `CONNECT` granted to the release's own roles and `grants.extraConnect`, because in a cluster several databases share every login role could otherwise open every database. **No default change:** without `slot`, `reclaimPolicy` and `grants`, every render is byte for byte what it was.
- **Feature (chart `cnpg-cluster`, and `cnpg-projects` by generation): `peopleOwners`,** the owners the people admin role is a member of, for a cluster several databases share; empty keeps `[bootstrap.initdb.owner]`. The three people `DatabaseRole`s gain the label `cnpg-cluster/people: <level>`. **Render change:** that label is new on every people role.
- **Feature (chart `cnpg-platform`): the DatabaseRole guard** refuses `createdb` too (in the default `forbid` list), and gains `forbidPredefinedRoles` (refuse `inRoles` naming a `pg_*` role; default `false`) and `exemptLabel` (an `objectSelector` that exempts labelled roles, such as the people roles). **Render change:** the default policy gains the `createdb` rule.
- **Feature (chart `cnpg-database`): a NetworkPolicy for the grants Job** (`grants.networkPolicy`, on by default with `grants.enabled`), so the Job works in a namespace that denies egress by default: egress to the cluster's instances (`cnpg.io/cluster`) on `grants.port`, and to DNS on port 53, at `grants.networkPolicy.dnsTo` (empty = any destination, port 53 only; on EKS Auto Mode, pass the VPC CIDR). A plain resource, not a hook.
- **Change (chart `cnpg-cluster`, and `cnpg-projects` by generation): `peopleProject` accepts underscores, up to 54 characters,** so the people roles can be scoped per namespace (`<vendor>_<project>_<customer>_admin|observer|read`, OU the same). A project-only value renders as before.
- Dependency updates.

## v2.41.1

- Dependency updates.

## v2.41.0

- **Feature (chart `cnpg-backup-access`, Go packages `backupnaming` and `backupstore`): a second name shape for the backup tenant roles, `<env>-<vendor>-<project>-<customer>[-<part>].pg-archive` and `.pg-restore` (at most 64 characters), beside the default `<env>-pg-<cluster>-archive|restore`.** `backupnaming.TenantRoleName` builds and validates the dotted names (every segment a DNS label; `RoleClassArchive`, `RoleClassRestore`). `backupstore.ProjectCluster` gains `ExtraArchiveRoleNames` and `ExtraRestoreRoleNames`: the bucket policy and, in KMS mode, the key policy admit those roles on the cluster's prefix beside the defaults (an extra archive role with the same session tags). Two archive tenants of one prefix are now admitted when both carry the same `SessionTags` (one ServiceAccount under two role names); with different or no tags they are still refused. The chart gains `clusters[].roleNames.archive` and `.restore` (an additional Role per purpose under that name, same trust and policy) and `roleNames.bindExplicit` (moves the Pod Identity association to the explicit Role; default `false` keeps it on the default one). **No default change:** with none of these set, every render and every policy is byte for byte what it was.

## v2.40.1

- Dependency updates.

## v2.40.0

- **Feature (chart `barman-cloud-crds`): the CustomResourceDefinitions of the barman-cloud plugin move to upstream v0.16.0 (chart version 0.16.0, from 0.13.0).** The new fields are additive: `spec.s3AddressingStyle` on an `ObjectStore` (`auto`, `virtual` or `path`; needs `s3Credentials` and Barman 3.18 or later), `spec.s3Credentials.sseCustomerKey` (a Secret reference to a base64 256-bit key for SSE-C; it cannot be combined with `encryption` on `data` or `wal`), and `zstd` in the base backup compression enum. Existing objects validate as before. Upstream v0.16.0 needs CloudNativePG 1.30 or later. Install these CRDs before, or with, the plugin that serves them.

## v2.39.2

- Dependency updates.

## v2.39.1

- `github.com/klauspost/compress` v1.20.3, which fixes GO-2026-6865 (a panic decoding two-block frames).

## v2.39.0

### Added

- **Feature (chart `cnpg-cluster`, `cnpgctl`): opt-in stuck-reload guard, `guards.stuckReload`, and `cnpgctl guard stuck-reload`.** Works around [cloudnative-pg#11627](https://github.com/cloudnative-pg/cloudnative-pg/issues/11627): after a primary change (a node rotation, say) a dropped configuration reload leaves the `Cluster` at `status.phase` "Waiting for the instances to become active" (or "Switchover in progress", or the plugin-error phase) with `Ready=False` for good, although every instance is ready. When the `Cluster` shows that signature for longer than `stuckFor` (default `5m`), is not hibernated and has no fenced instances, the command runs `SELECT pg_reload_conf()` (idempotent, no data change) in every ready instance pod and records a `StuckReload` Event on the `Cluster`. The chart renders a CronJob (every 3 minutes by default) with its own ServiceAccount `<cluster>-stuck-reload` and a namespace-scoped Role (`get` this `Cluster`, `list` pods, `create` `pods/exec` and `events`); `pods/exec` cannot be narrowed by label in RBAC, so the binary only ever runs the fixed statement in this `Cluster`'s instance pods. **No default change:** `guards.stuckReload.enabled` is `false`, so no existing render changes. The image tag defaults to the chart's `appVersion`, so chart and image release together. The Go module gains `gorilla/websocket`, `moby/spdystream` and `k8s.io/streaming` as indirect dependencies of client-go's exec.

## v2.38.0

### Changed

- **Behaviour (charts `cnpg-cluster`, `cnpg-projects`): the primary lease renews every 15 s, not every 2 s.** The chart now renders `spec.primaryLease` with `leaseDurationSeconds: 60`, `renewDeadlineSeconds: 40` and `retryPeriodSeconds: 15` (CloudNativePG's own defaults are 15, 10 and 2). The primary writes that Kubernetes Lease once per retry period, so every database cost the API server's audit log about 1,800 entries an hour; it now costs about 240. The price is failover time: a standby promotes only after the lease has gone unrenewed for `leaseDurationSeconds`, so an unplanned loss of the primary takes up to about a minute to recover (about 15 s before). A planned switchover releases the lease and waits at most one retry period. Needs CloudNativePG 1.30 or later (the CRD has no `primaryLease` before). Set `primaryLease: null` to render none and keep the operator's defaults, or set the three values per cluster; they must satisfy `retryPeriodSeconds < renewDeadlineSeconds < leaseDurationSeconds`. A consumer that renders these charts therefore sees a diff on every Cluster.

## v2.37.0

### Changed

- **Feature (charts `cnpg-cluster`, `cnpg-projects`): `scheduling.hardSpread`** (bool or null, schema-validated) decides the instance placement independently of the profile. `true` renders `affinity.podAntiAffinityType: required` and the zone `topologySpreadConstraint` with `whenUnsatisfiable: DoNotSchedule`; `false` renders no anti-affinity and `ScheduleAnyway`. Unset (the default) follows the profile exactly as before, so no existing render changes. Use `true` on a `devel` cluster of three instances that runs on reclaimable nodes, so one reclaim cannot take the primary and a standby together.

## v2.36.2

- Dependency updates.

## v2.36.1

- Dependency updates.

## v2.36.0

### Changed

- **Feature (charts `cnpg-cluster`, `cnpg-projects`): `karpenter.doNotDisrupt`** (bool, schema-validated) decides whether the instance pods carry `karpenter.sh/do-not-disrupt: "true"` (`spec.inheritedMetadata.annotations`). `true` renders it on either profile, for a cluster on a node pool that consolidates under-utilised nodes.
  - **Behaviour change (default): off.** Until now every `prod` cluster carried the annotation unconditionally. On a database pool with `consolidationPolicy: WhenEmpty` consolidation never touches a node that runs a pod, so the annotation only blocked planned drift and expiry drains: Karpenter waited for the node pool's `terminationGracePeriod` and then force-deleted the pods, the primary included. Without it the drain is native: Karpenter taints the node `karpenter.sh/disrupted` and evicts through the Eviction API, the operator (which treats that taint as a drain) switches the primary over to a replica on another node, and its PodDisruptionBudgets let the replicas go one at a time. Goldens that change: the `prod` cases of `cnpg-cluster` (`annotations`, `empty-bootstrap-guard`, `full-prod`, `platform-posture`, `platform-posture-explicit`) and `cnpg-projects` (`bootstrap-guard`, `full`, `identity-check`, `posture`) lose the annotation and nothing else; new case `cnpg-cluster/karpenter-do-not-disrupt`. To keep the old render, set `karpenter.doNotDisrupt: true`.
  - **After upgrading, remove the annotation from the running pods by hand.** CloudNativePG patches added or changed inherited annotations onto running pods in place but never removes one, so the pods keep it until they are recreated: `kubectl annotate pod -n <namespace> -l cnpg.io/cluster=<clusterName> karpenter.sh/do-not-disrupt-` (metadata only, no restart). Changing `inheritedMetadata` never restarts an instance: the operator's rollout check compares the pod spec, not its metadata.
- **Documentation:** `docs/reference.md` gains the `karpenter` section (how a Karpenter drain goes without the annotation); `docs/runbooks.md`, `CNPGInstanceOnDisruptedNode`, describes the native drain and when the alert still fires (a cluster short of a ready replica, a left-over or opted-in annotation, a single instance with a PodDisruptionBudget).

## v2.35.0

### Added

- **Feature (`cnpgctl drill`, Go package `drill`): automated restore drills.** A new, explicitly mutating command recovers a CloudNativePG cluster's barman-cloud archive (latest base backup plus every archived WAL segment, no recovery target) into a throwaway one-instance `Cluster` named `<cluster>-restore`, waits until it is promoted and healthy, checks it, deletes everything it created and records the result. The drill `Cluster` is named after the read-only restore ServiceAccount of `cnpg-backup-access`: the operator runs its recovery Job as the ServiceAccount named after the Cluster and the barman-cloud plugin binds its `ObjectStore` RBAC to that same name (verified in CloudNativePG 1.30 and plugin v0.13 to v0.15), so the archive is read with the restore role only. Before anything is created, a hard check refuses a drill `Cluster` with a backup section, a plugin entry, a replica setup or another recovery source, and an `ObjectStore` with a retention policy or credentials of its own. Archive coordinates, image, volume sizes, placement and the expected databases come from the source `Cluster`, its `ObjectStore`, volume claims and `Database` objects, each overridable by a flag. Checks: `pg_is_in_recovery()` is false, the expected databases exist with at least one user table and a minimum of rows (default non-empty; per database or per table; exact counts by default, `--count estimate` for large databases), and the recovery point (the later of the last replayed commit and the base backup start) is at most `--max-recovery-point-age` old (default 24h). The teardown runs on success, failure, timeout (default 2h) and SIGTERM; a drill already running (exit 3) is left alone, a stale one is deleted first, and an object of the drill's name it did not create is never touched. Failures print the Cluster's conditions, pods, events and recent log lines. See `docs/restore-drill.md` and `docs/cnpgctl.md`.
- **Feature (`cnpgctl drill-metrics`): the recorded drill results as metrics.** Each drill writes `ConfigMap` `<drill>-result` (keeping the last success across failures); this exporter serves them as `cnpg_restore_drill_configured`, `cnpg_restore_drill_last_run_timestamp_seconds`, `cnpg_restore_drill_last_success_timestamp_seconds`, `cnpg_restore_drill_last_result`, `cnpg_restore_drill_last_duration_seconds` and `cnpg_restore_drill_recovery_point_age_seconds`, labelled with the source `namespace` and `cluster`. `docs/restore-drill.md` gives the alert expressions (a failed drill; no successful drill in 35 days) and why a ConfigMap plus an exporter was chosen over kube-state-metrics custom-resource-state (which cannot read a core kind) and over pushing to a metrics endpoint.
- **Feature (chart `cnpg-restore-drill`, new): monthly restore drills.** Per `drills[]` entry (source namespace and cluster, optional archive coordinates with `project`/`generation` for the server name, schedule, sizes, placement, checks; `defaults` merged under every entry) a CronJob running `cnpgctl drill` in the release namespace with its own ServiceAccount `<drill>-runner`, a Role there narrowed to its own drill's names and a read-only Role in the source namespace; the exporter Deployment and, where the API is served, a `PodMonitor` with `honorLabels`; optional ingress NetworkPolicies (drill instances: 5432 from the runners, 8000 from the operator; exporter: 8080 from the scraper). The default schedule is monthly, on a day, hour (04 to 23 UTC, never inside the 01:00 to 04:00 base backup window) and minute derived from the source's name; `concurrencyPolicy: Forbid`, `backoffLimit: 0`, `activeDeadlineSeconds` of the timeout plus 30 minutes. A storage class is required. Closed values schema, goldens and invalid fixtures as for the other charts.
- **Release:** the `cnpgctl` image (`ghcr.io/truvity/cnpg/cnpgctl`, added in v2.34.0 with the empty-bootstrap guard) now also carries `cnpgctl drill` and `drill-metrics`; `cnpg-restore-drill` runs it at the chart's own `appVersion`, like the guard.
- **Conformance:** with `CNPG_CONFORMANCE_BACKUP=1`, the backup assertion is followed by a restore drill of the same archive on the kind cluster (assertion 9).

### Changed

- **`cnpg-backup-access` docs:** the restore identity has two users, the empty-bootstrap guard and the restore drill; both run in `restore.namespace` (the `cnpg-restore-drill` release namespace, and `guards.emptyBootstrap.namespace` when it is not the cluster's). `docs/runbooks.md` gains `CnpgRestoreDrillFailed` and `CnpgRestoreDrillOverdue`.

## v2.34.0

### Added

- **Feature (charts `cnpg-cluster`, `cnpg-projects`; `cnpgctl`; Go package `guard`): the empty-bootstrap guard.** If a `Cluster` object is deleted and GitOps re-creates it with an `initdb` bootstrap, it comes up as an EMPTY database while its archive still holds the data, and barman's `check-wal-archive` notices only once the empty database is already serving. `guards.emptyBootstrap` renders, as `pre-install,pre-upgrade` hooks (Argo CD: `PreSync`, on every sync), a `Role` (`get` on this one `Cluster`) and `RoleBinding` at weight `-11` and a `Job` `<clusterName>-bootstrap-guard` at `-10`, all `before-hook-creation`. The `Job` runs `cnpgctl guard empty-bootstrap` as the read-only restore ServiceAccount `<clusterName>-restore` (`cnpg-backup-access`, `restore.createServiceAccount`) and fails the sync when the `Cluster` does not exist (or is being deleted), `bootstrap.mode` is `initdb` and `s3://<bucket>/<s3Prefix>/<serverName>/` already holds `base/` or `wals/` objects. It passes when the `Cluster` exists (every ordinary upgrade: a `get`, no object-store read) or that dir is empty (a new cluster, or a re-create under a bumped serverName generation); it never passes when it cannot look. Nothing is rendered for `bootstrap.mode: recovery`. The escape hatch `allowNonEmptyArchive: true` with a required `reason` renders no hook and puts the reason on the `Cluster` (`cnpg-cluster/empty-bootstrap-override`). Also `serviceAccount`, `namespace` (a restore namespace of its own), `region` (default `backup.bucket.region`), `image`, `activeDeadlineSeconds` (300) and `resources`.
  - **Behaviour change (default): ON with `backup.mode: perProjectBucket`** and archiving on (without `backup.existingSecret` or `backup.endpointCA`), off otherwise; `guards.emptyBootstrap.enabled: false` turns it off, `true` turns it on elsewhere. In that mode the restore ServiceAccount exists by design and the archive is append-only, so a non-empty dir is the norm. **Before taking this release, make sure `<clusterName>-restore` exists in the cluster's namespace** (or turn the guard off): without it the hook pod cannot start and the sync fails after five minutes. Goldens that change: `cnpg-cluster/backup-preset` (gains the three hooks); new cases `cnpg-cluster/empty-bootstrap-guard`, `cnpg-cluster/empty-bootstrap-override`, `cnpg-projects/bootstrap-guard`, and five refusals under `tests/invalid/cnpg-cluster/guard-*`.
  - `cnpgctl guard empty-bootstrap --namespace --cluster --destination s3://… [--server-name] [--region] [--endpoint] [--bootstrap] [--allow-non-empty-archive --reason]`: exit 0 pass, 1 refused, 2 error. It reads the one `Cluster` (kubeconfig, else in-cluster) and lists at most one key under each of `base/` and `wals/` with the AWS SDK's default credential chain (EKS Pod Identity included), so `s3:ListBucket` is all it needs. In Go: `guard.EmptyBootstrap`, `guard.S3Lister`. `go.mod` gains `aws-sdk-go-v2` (`config`, `service/s3`).
  - The release publishes the image `ghcr.io/truvity/cnpg/cnpgctl:<version>` (ko, `cgr.dev/chainguard/static` pinned by digest, linux amd64 and arm64); the chart's default tag is its own `appVersion`, i.e. the same release.
- **Feature (chart `cnpg-platform`, alerts):** two rules in the `cnpg-baseline` group, on by default with `alerts.enabled`, each with a `runbook_url` into `docs/runbooks.md` (`alerts.runbookUrl`): `CnpgManualSwitchoverRequired` (`cnpg_collector_manual_switchover_required > 0` for `alerts.manualSwitchover.for` 10m, warning: the primary waits for a person to switch over) and `CnpgInstanceFenced` (`cnpg_collector_fencing_on > 0` for `alerts.fenced.for` 15m, warning). Goldens that change: the five `cnpg-platform` alert cases.
- **Documentation: `docs/runbooks.md`.** Latest-point recovery after losing a cluster, point-in-time recovery into a side cluster, a phase stuck after a primary change (upstream #11627), the empty-bootstrap guard's refusals, and one section per alert that links there (these two and truvity/observability's `CNPGBackupFailed`, `CNPGBackupStuck`, `CNPGInstanceOnDisruptedNode`, `CNPGClusterPhaseStuck`). `docs/cnpgctl.md`, `docs/reference.md`, `docs/backup-access.md`, `docs/moving-to-a-new-backup-bucket.md` and the README describe the guard; the `backup.serverName` comment no longer says a recovery-bootstrapped cluster continues the old dir (it reads the old dir and archives into a new generation).

- Documentation only: the README describes the four client adapters, the opt-in `cnpgctl verify` checks and the published `cnpg-projects` chart as they are, and the `backupstore` package comment points at `docs/backupstore.md`; the README install examples use the current release (2.33.1). No chart, module or client changes.

## v2.33.1

- Dependency updates.

## v2.33.0

### Added

- **Feature (chart `cnpg-projects`): an opt-in identity check per cluster row.** `clusters[].identityCheck: {enabled, expectRole, serviceAccount, expectAccount}` (a sibling of `values`) renders, for each enabled row, the platform's standard check (`service-lib.identityCheck` from truvity/policy): a `pre-install,pre-upgrade` hook Job in the row's namespace that runs as the row's ServiceAccount (default: the Cluster's name) with `-expect-role` and fails until a pod admitted now has the archive role's Pod Identity, so a database pod is not created in the gap where the association is `Synced` but EKS's webhook cannot yet see it. Off by default: a render that sets nothing is byte-identical (the existing goldens are unchanged; the new case is `identity-check`). `enabled` without `expectRole` is refused. The chart still renders no ServiceAccount: the CNPG operator creates and owns the Cluster's, so enable the check for a row only after its Cluster exists. The check pod carries a chart name and component of its own, which no CNPG or application selector matches.
  - The chart gains a dependency on `service-lib` 1.54.0 (`oci://ghcr.io/truvity/charts`, `Chart.lock` committed, `charts/*/charts/` ignored) and a digest-pinned `images.identity-check` (truvity/k8s 0.34.0); `cnpg-cluster` does not depend on it. `just test`, `just golden` and `just charts` run `hack/chart-deps.sh` first.
  - `expectAccount` (12 digits, quoted, optional) is forwarded to service-lib 1.54.0, which passes `-expect-account` to the check (`images.identity-check` 0.34.0, truvity/k8s v0.34.0 or later): the check fails unless the pod runs in that AWS account as well as under the role. Anything but 12 digits is refused.
- **Feature (`cnpgctl verify`, Go package `verify`): `--check-identity`, the detective half of the Pod Identity check.** It lists the instance Pods of the cluster (read-only) and fails for any whose `plugin-barman-cloud` sidecar (the container the barman-cloud plugin injects) lacks `AWS_CONTAINER_CREDENTIALS_FULL_URI` or `AWS_CONTAINER_AUTHORIZATION_TOKEN_FILE`: a Pod admitted before EKS could see its Pod Identity association carries no credentials for its whole life. The result names Pods and missing variables only, never a value; it is a SKIP when no Pod has the sidecar. Off by default, so existing runs and their output are unchanged. In Go: `verify.Options.CheckIdentity`, with the optional `verify.IdentitySource` (`InstancePods`) that `KubeSource` implements; a `Source` without it gets a FAIL result. `docs/cnpgctl.md` and the cutover guide (`docs/moving-to-a-new-backup-bucket.md`, a gate after recreating the instances) describe it. The preventive half is the `cnpg-projects` `identityCheck` hook.

## v2.32.0

### Removed

- **Breaking (Go, `backupstore`), shipped in a v2 minor (the module path stays `/v2`): the adoption aliases are gone.** `Args.LegacyTopLevel`, `ProjectBucketsArgs.LegacyTopLevel`, the `WithLegacyTopLevel` role option and the `FormerTypeToken` constant are removed, and the component no longer aliases itself from `truvity:k8s/aws:BackupBucket`. They let a state written before the resources were wrapped in the component (loose under the stack, or under the old type) adopt with no replace; once a stack has been applied with the component, its state holds the component URNs and the aliases resolve to nothing. Before upgrading, apply every stack that still sets one of them with your current version, then drop the option: a preview then shows no create or delete. The AWS SDK's own type aliases (the v2 split) still apply beneath the component. A caller that needs an alias now passes it as a resource option (`New`'s options; `WithResourceOptions` for `NewRole`).
- **Development only: the deprecated `just chart-lint` and `just helm-package` aliases.** Use `just charts` and `just package`, which they pointed at. CI's recipe list runs `charts`. No chart, module or client changes.

## v2.31.0

### Added

- **Feature (chart `cnpg-database`):** two opt-in options for a role with a generated password, for a consumer that already has its own objects. A render that sets neither is byte-identical (the existing goldens are unchanged; the new cases are `generated-labels` and `generated-only`).
  - `roles[].generatedPassword.labels` puts labels on the `Password` generator and the `ExternalSecret` only. Unset (or empty), they carry the role's `labels` as before; set, they carry these instead, and the `DatabaseRole` keeps the role's `labels`. Use it when your generator objects have labels that differ from the role's, so adopting the chart causes no label change.
  - `roles[].databaseRole: false` renders only the `Password` and the `ExternalSecret`, no `DatabaseRole`, for a consumer whose own `Cluster` declares the managed role and only needs the password Secret. The two objects are identical to the default case. It requires `generatedPassword`; the render fails when it is combined with `clientCertificate`, `passwordSecret`, `objectName` or any field that only configures a `DatabaseRole` (`login`, `inherit`, `inRoles`, `connectionLimit`, `disablePassword`, `validUntil`, `comment`, `ensure`, `databaseRoleReclaimPolicy`). The default is `true`.

## v2.30.0

- **Fixed (Go, TypeScript, Python and Kotlin clients):** the default retry now rides out a switchover or failover. It used to stop after 5 tries, and with jittered back-off from 200ms those tries were spent in about 1.5 seconds, so the 30 second budget never applied; a CloudNativePG switchover leaves the primary unreachable for 10 to 30 seconds, and every call on the defaults (`Retry`/`Do`, `retry`, `withRetry`, and the first connection in `New`) failed in the middle of it. The default policy now has no attempt cap and is bounded by time: initial delay 200ms, max delay 2s (was 5s), budget 45s (was 30s). `RetryPolicy.Attempts` (`attempts`) of 0 means no cap and is the new default; a value above 0 still caps the tries, and a negative one is refused. `CNPG_CLIENT_RETRY_ATTEMPTS` unset or `0` means no cap, `CNPG_CLIENT_RETRY_BUDGET` and `CNPG_CLIENT_RETRY_MAX_DELAY` set the budget and the sleep ceiling. The caller's context deadline or abort signal still ends the retry sooner. A process that pinned all three values keeps its behaviour; one that relied on the defaults now waits up to 45 seconds before a persistent connection failure is returned (set `CNPG_CLIENT_RETRY_BUDGET` lower to fail faster). `IsRetryable` is unchanged. This changes default behaviour, so it is a minor release (v2.30.0).

## v2.29.0

- **Feature (chart `cnpg-database`):** an opt-in generated password for a login role, so a product stops copying the same three objects. `roles[].generatedPassword: {secretName, length, digits, symbols, noUpper, allowRepeat}` renders an External Secrets `Password` generator and a once-only `ExternalSecret` (`refreshInterval: "0"`, a `kubernetes.io/basic-auth` Secret) named `secretName`, and points the `DatabaseRole`'s `passwordSecret` at it. `roles[].objectName` and `roles[].labels` let a product keep the object names and labels it already renders (a renamed Secret would be regenerated and lock out running pods). A render that sets none of them is byte-identical (the existing goldens are unchanged; the new case is `generated-password`). The External Secrets CRDs are needed only by a role that sets `generatedPassword`; the chart does not probe for them. The render fails when `generatedPassword` is combined with a client certificate, a different `passwordSecret` or `disablePassword: true`, or has no `secretName`.

## v2.28.0

- **Feature (charts `cnpg-cluster`, `cnpg-projects`):** an opt-in posture profile and an external password role, so a platform stops repeating the same values and one hand-written hba line per project. A render that sets neither is byte-identical (the existing goldens are unchanged; the new cases are `platform-posture`, `platform-posture-explicit` and, for `cnpg-projects`, `posture`).
  - `posture: platform` fills, only while a value is unset, `scheduling.databasePool: durable`, `scheduling.tolerations: [{key: arch, operator: Exists}]`, `trust.namespace: cert-manager`, `trust.ca.enabled`, `trust.policy.enabled` and `trust.bundle.enabled` true, `trust.policy.roles` (the `roles[]` that hold a credential, then the bootstrap owner), `replication.enabled: true` and `monitoring.podMonitor.enabled: false`. An explicit value always wins, `false` included: the five booleans now default to `null` (read as before: `false`, and `true` for the PodMonitor), so "unset" can be told from "set to the old default". It does not invent the caller's inputs: the private PKI roots (`trust.bundle.extraCertificates`), `peopleProject`, `profile`, the backup coordinates and `serverTLS`. An unknown posture fails the render.
  - `roles[].external: true` (with `auth: password`): another release declares the `DatabaseRole` and its Secret. The chart renders no `DatabaseRole` and needs no `passwordSecret`, and emits the role's `hostssl all <name> all scram-sha-256` line where every password role has it: after the owner's, before the people lines, the `beforeCatchAll` lines and the catch-all. For a role whose line a consumer wrote in `postgresql.pgHba.beforeCatchAll` the `pg_hba` is byte-identical (a test pins the order: owner, password roles, people, catch-all). The people check still refuses an external role that collides with `{project}_admin|observer|read`.

## v2.27.0

- **Feature (charts `cnpg-cluster`, `cnpg-projects`):** an opt-in backup preset that states the per-project model once, so a consumer passes coordinates instead of repeating the rules. Every value only fills what is left empty (an explicit value wins), and a render that sets none of them is byte-identical (the existing goldens are unchanged; the new case is `backup-preset`).
  - `backup.bucket: {prefix, project, env, region}` computes `bucketName` as `<prefix>-<project>-<env>-<region>`, the rule of `backupnaming.ProjectBucketName` with the same checks (all four required, 3 to 63 characters, `[a-z0-9-]`, no edge hyphen); the render fails on an invalid name. A Go test holds the chart to `ProjectBucketName` over a table of inputs.
  - `backup.generation: <gN>` computes `serverName` as `<project>-pg-<gN>` (`backupnaming.ServerName`); the project is `backup.project`, else `backup.bucket.project`.
  - `backup.mode: perProjectBucket` sets what a bucket with no-delete writer roles needs: `retentionDays` 0 (while it is left at the default 30), `tags {cnpg-backup-retention: managed}`, `historyTags {cnpg-backup-retention: keep}` and `onDemand.name` = the generation (each while empty; `backup.onDemandFromGeneration: false` renders no one-off `Backup`, for a cluster born on its bucket). It requires `backup.generation`. The schedule is not touched.

## v2.26.0

- **Feature (`cnpgctl verify`, package `pkg/verify`):** two opt-in assertions. `--pool-label key=value` (`Options.PoolLabel`) fails unless every Pod of the cluster runs on a node with that label; `--check-applied` (`Options.CheckApplied`) fails unless every `Database` and `DatabaseRole` of the cluster reports `status.applied: true`, naming each object that does not (with its `status.message`). Both are off by default, so a run without them is unchanged. The data comes from the new optional interfaces `PlacementSource` and `DeclarativeSource`, which `KubeSource` implements; `Source` is unchanged, and a custom `Source` without them gets a FAIL result when an option is set. `ParsePoolLabel` splits the flag value. The extra reads need `get` on nodes and `list` on pods, `databases` and `databaseroles`.
- **Docs:** `docs/moving-to-a-new-backup-bucket.md` gains what the first live cutovers taught: take a base backup into the old location before the move; verify the new association in AWS (the controller can report one Synced that does not exist); build the switch change after the detach has merged; the old primary keeps the old role's cached credentials and never rejoins until its pod is deleted once it is a replica; a switchover can stick (upstream issue 11627, fixed by `SELECT pg_reload_conf()` on each instance); a slow image pull is not a failure; the chart's `onDemand` `Backup` can complete into the OLD location, so the base backup is re-taken after the restarts and its presence in the new location (and its replica) is checked. `docs/cnpgctl.md` documents the flags.

## v2.25.0

- **Feature (Go, new package `pkg/backupplan`):** the backup cutover plan, with no cloud SDK. `Phase` (`Legacy`, `Prepare`, `Detach`, `Switched`) with `ParsePhase`, `Valid`, `Phases` and the predicates `OnNewPath`, `ArchiveAssociated` and `LegacyBindsDatabase` (the one-association-per-ServiceAccount order of docs/moving-to-a-new-backup-bucket.md), and `BuildAccess(AccessArgs)`, a pure builder of the `cnpg-backup-access` release rows (`AccessRow`: project, bucket via `backupnaming.ProjectBucketName`, role prefix via `backupnaming.RolePrefix`, phase and clusters with `Association = Phase.ArchiveAssociated()`) for every project that is `OnNewPath`. Opt-in: no existing API changes.

## v2.24.0

- **Feature (Go, `backupstore`):** an opt-in replica for the per-project bucket set. `ProjectBucketsArgs.Replica *ProjectReplica` (`Region`, `Provider`, `ObjectLockGovernance`, `ObjectLockDays`, `RolePermissionsBoundary`, `RoleName`, `KeyDescription`) gives every project's bucket a replica in another region of the same account and maps onto the existing `Args.Replica` per project: replication from the primary, and with `ObjectLockGovernance` the replica is created with Object Lock in GOVERNANCE mode, a default retention of `ObjectLockDays` (default `Lifecycle.RetentionDays`), the delete-protection bucket policy and the lifecycle rules. A caller that leaves `Replica` nil gets byte-identical resources (the `projects/urns.json` golden is unchanged); `projects/urns-replica.json` pins the replica case. Object Lock is creation-time only, and objects that existed before replication need S3 Batch Replication (docs/backupstore.md).
- **Feature (Go, `pkg/backupnaming`):** `ReplicaBucketName(prefix, project, env, region)` (the replica's name; the prefix is still a required input) and `ReplicationRoleName(env, project)` (`<env>-pg-<project>-replication`, the default replication role name).

## v2.23.0

- **Feature (Go, new package `pkg/backupnaming`):** the naming rules of the per-project backup model, with no cloud SDK: `ProjectBucketName(prefix, project, env, region)` (`<prefix>-<project>-<env>-<region>`; the prefix is a required input, the library has no estate stem) with `ValidateBucketName` (3 to 63 characters, `[a-z0-9-]`, no edge hyphen), `ClusterPrefix(namespace, cluster)` (`<namespace>/<cluster>/`), `RolePrefix(env)`, `ArchiveRoleName` and `RestoreRoleName` (`<env>-pg-<cluster>-archive|restore`), `RestoreServiceAccount` and `ServerName(project, generation)` (`<project>-pg-<generation>`).
- **Feature (Go, `backupstore`):** `NewProjectBuckets(ctx, *ProjectBucketsArgs)` creates one `BackupStore` per project of an environment (SSE-S3, `SingleProject`, `DenyDestructive`, one expiry age; an archive tenant with the association's cluster, namespace and ServiceAccount session tags and a restore tenant per cluster), and `BuildProjectBuckets` returns the validated `Args` without registering. The default registration is a component named after the bucket, directly under the stack, with the options you pass: the same Pulumi identity as `New(ctx, bucketName, args, pulumi.Providers(p))` per bucket (a golden and an equality test pin it). `ResourceName`, `ResourceOptions`, `ProjectOptions` (aliases, parents), `LegacyTopLevel` and `Protect` keep a caller's existing URNs. Opt-in: no existing API changes.
- **Behaviour change (chart `cnpg-backup-access`):** the `PodIdentityAssociation` objects no longer carry `services.k8s.aws/adoption-policy: adopt-or-create`. A render of associations loses the annotation (the `Role` objects keep it: role names are unique, so adopting is safe). With adoption, a new association object adopts the existing association of the same (EKS cluster, namespace, ServiceAccount); when the legacy object that also owns it is pruned, its controller deletes the association in AWS and the database is left with none while the new object still reports Synced. `global.adoptAssociations: true` restores the old behaviour. A release that already created the objects with the annotation keeps the annotation in the cluster until the objects are re-applied; it only matters at creation.
- **Docs:** `docs/moving-to-a-new-backup-bucket.md` has a new cutover order (the old "retain and adopt" advice is removed): the legacy association leaves in a first sync and is verified gone in AWS, then `archive.association: true` and the cluster values in a second; every instance is recreated (replicas first, then a switchover); a primary that cannot archive blocks its shutdown up to `stopDelay`; the chart's `onDemand` `Backup` fires at sync, before the restarts, and fails, so a new-named one is taken after them; the plugin deletes Kubernetes `Backup` records that are not in the new location's catalog (S3 is untouched). `docs/backupstore.md` documents the bucket set and URN preservation, `docs/backup-access.md` the adoption value.

## v2.22.0

- **Feature (charts `cnpg-cluster`, `cnpg-projects`):** what a move to a new backup bucket needs, all opt-in; a render that sets none of them is byte-identical (the existing goldens are unchanged).
  - `backup.retentionDays: 0` renders no `retentionPolicy` on the `ObjectStore`. With the no-delete roles of a per-project bucket the plugin's pruning would get 403 and mark backups failed; expiry is the bucket lifecycle's job. The default stays `30`.
  - `backup.tags` and `backup.historyTags` render `spec.configuration.tags` and `.historyTags` (the `cnpg-backup-retention: managed` / `keep` contract of the backupstore lifecycle). Default empty.
  - `backup.onDemand.name: <id>` renders a one-off plugin `Backup` named `<clusterName>-<id>` with `argocd.argoproj.io/sync-options: Prune=false`; a new id renders a new `Backup` and leaves the old one. `ScheduledBackup` `immediate` does not fire on a `serverName` bump; this does. Default off.
  - `cnpg-projects` carries the same templates (`hack/sync-cnpg-projects.sh`); the parity test now covers the new `backup-cutover` case.
- **Feature (chart `cnpg-backup-access`):** `clusters[].archive.association: false` renders the archive `Role` but no `PodIdentityAssociation`, for the cutover period in which the ServiceAccount is still bound to a legacy role (EKS allows one association per cluster, namespace and ServiceAccount). Default `true`.
- **Docs:** new guide docs/moving-to-a-new-backup-bucket.md: the cutover order, the PITR gap until the first base backup in the new location completes, and restoring older points from the old `serverName`.

## v2.21.0

- **Feature (chart `cnpg-backup-access`, new):** the source-account side of a per-project backup bucket as ACK objects. For each cluster entry it renders an `iam.services.k8s.aws` `Role` `<rolePrefix>-<cluster>-archive` and `-restore` (Pod Identity trust pinned to `aws:SourceAccount`, `aws:SourceArn` (the EKS cluster) and the binding's namespace and ServiceAccount session tags, optional permissions boundary, tags, and an inline policy generated from the bucket name, prefix and partition) and the `eks.services.k8s.aws` `PodIdentityAssociation` of each (archive: the cluster's own ServiceAccount; restore: `<cluster>-restore`, optionally in a drill namespace, optionally rendered as a `ServiceAccount`). The inline policies equal `backupstore.TenantRolePolicy` for an SSE-S3 `SingleProject` bucket byte for byte; a Go test renders the chart and compares them. The association's `roleARN` is computed (the `cnpg-projects` `backupAccess` pattern); `global.useRoleRef` writes `roleRef` instead. The render is refused for an empty bucket, account, region, EKS cluster or role prefix, a duplicate cluster or prefix, and a prefix that does not end in `/`. Published as `oci://ghcr.io/truvity/charts/cnpg-backup-access`; see docs/backup-access.md.
- **Feature (Go, `backupstore`):** the per-cluster access model, all opt-in. A caller that sets none of the new fields gets byte-identical resources and policies (a golden test pins a minimal and a full configuration); a note on the one escape change below.
  - `Args.Encryption: EncryptionSSES3` makes the bucket `AES256` by default, creates no KMS key (primary or replica), gives role policies and the replication role no KMS statements, and adds a bucket-policy deny of `s3:PutObject` unless `s3:x-amz-server-side-encryption` is `AES256` (the client must send the header: the plugin's `encryption: AES256`). `KMSKeyARN` is empty in that mode. KMS stays the default.
  - `Args.Tenants []Tenant` (role ARN, prefix `<namespace>/<cluster>/`, purpose `archive`|`restore`, optional Pod Identity session tags `eks-cluster-name`, `kubernetes-namespace`, `kubernetes-service-account`) replace the writer glob: per tenant an allow of exactly its rights on its prefix, a strict `s3:ListBucket` with `s3:prefix` limited to the prefix (no `StringLikeIfExists`), and an explicit deny for the role outside its prefixes; globally, denies of `DeleteObject`, `DeleteObjectVersion`, `BypassGovernanceRetention`, `PutLifecycleConfiguration`, `PutBucketPolicy`, `DeleteBucketPolicy`, `PutBucketVersioning`, `PutReplicationConfiguration` and `PutBucketObjectLockConfiguration` for principals outside the backup account (`Args.DenyDestructive` turns the global denies on without tenants). **Behaviour to know:** barman-cloud calls HeadBucket first, which carries no `s3:prefix`, so a strict prefix list returns 403 to it; `Args.SingleProject` (below) admits the unprefixed list for a bucket that holds one project. Archive also gets `s3:PutObjectTagging` (barman sends `--tags` with the upload).
  - `TenantRolePolicy`, `Args.TenantRolePolicies` and the `BackupStore.TenantRolePolicies` output return the identity policy of each tenant role as JSON for the caller to attach in the source account (archive: put with the `AES256` condition, abort, list parts, get, tagging on the prefix; restore: get on the prefix; list limited to the prefix; never a delete).
  - `Args.Lifecycle` (`RetentionDays`, `NoncurrentDays` and `AbortMultipartDays` default 7, optional `Transitions`) and `LifecycleRules` generate one tag-based expiry rule, `housekeeping` (noncurrent versions, incomplete multipart uploads, expired delete markers) and optional tiering. Objects are selected by `cnpg-backup-retention=managed` (`ObjectStore` `tags`; `historyTags: keep` so history files never expire).
  - `Replica.ObjectLockGovernance` creates the replica with Object Lock in GOVERNANCE mode (retention `Replica.ObjectLockDays`, default N), the delete-protection bucket policy and lifecycle rules. Object Lock is creation-time only: an existing replica is not changed in place (setting it forces a replacement that protection refuses); create a new replica bucket.
- **Feature (Go, `backupstore`):** a bucket per project per environment is the documented standard shape, with one expiry age per bucket. This reworks the unreleased API of the entry above; nothing here was ever tagged, so the changes are not breaking.
  - `Args.SingleProject` (requires `Tenants`): every tenant may `s3:ListBucket` the whole bucket, in the bucket policy and in the tenant role policies (`TenantRolePolicyArgs.SingleProject`), so barman-cloud's HeadBucket works; the list-outside-prefix deny is dropped. Put and get stay on the tenant's own `<namespace>/<cluster>/` prefix and the explicit deny outside it stays, as does the absence of any delete. Replaces `Tenant.AllowHeadBucket`, which is removed.
  - `Lifecycle` has one expiry age: `BaseBackupDays` is renamed `RetentionDays`, and `WALMarginDays`, the per-path `base-backups/...` and `wal/...` rules and `Tenant.ServerName` (only the lifecycle used it) are removed. The single `managed` rule expires everything tagged `cnpg-backup-retention=managed` at `RetentionDays`; `keep`-tagged history files never expire; `housekeeping` and `Transitions` are unchanged; the replica lifecycle and the Object Lock governance default retention use the same days. `LifecycleRules(l, withTiering)` no longer takes the tenants.
  - **Requirement:** a backup's WAL is archived after the backup starts, so with backups scheduled away from midnight UTC (02:00, say) both are created on the same UTC day and expire together. Keep the backup schedule away from midnight UTC (docs/backupstore.md).
- **Note (Go, `backupstore`):** bucket and replica policy documents are now marshalled without HTML escaping. The bytes are unchanged for every valid AWS name or ARN (none holds `<`, `>` or `&`).

## v2.20.0

- **Behaviour change (Go, `backupstore`):** the bucket's default encryption rule now sets `BucketKeyEnabled: true` (S3 Bucket Keys), and states `BlockedEncryptionTypes: [SSE-C]` (what S3 already applies), by default and without an option. A busy backup bucket drops about 99% of its KMS requests (one observed bucket made about 78k `GenerateDataKey` calls an hour). For an existing bucket the next apply is one in-place update of the `-encryption` resource (`bucketKeyEnabled: false => true`); it affects only objects written afterwards, nothing is rewritten, and no resource is created, replaced or deleted. A caller that already enabled bucket keys through a transform sees no change and can drop the transform.

## v2.19.0

- **Feature (Go):** `backupstore.NewRole` and `backupstore.RolePolicy`, the writer's side of the backup store. `NewRole` makes the IAM role the bucket's writer glob admits, with its inline policy and one Pod Identity association per service account, as the `truvity/k8s` Pod Identity component. The policy is write (put, get, delete, multipart) on one prefix, read and list on the project prefix, and the bucket's key; `RolePolicy` renders it alone. Bucket and key ARNs, both prefixes, the names, namespace and service accounts are inputs. Options (`WithChildNames`, `WithLegacyTopLevel`, `WithProtect`, `WithIgnoreAssociationTags`, `WithResourceOptions`) let a caller that already runs such a role keep its logical names and aliases, so its URNs do not move. The policy bytes are pinned by a test. New dependency: `github.com/truvity/k8s` v0.28.0.
- **Feature (charts `cnpg-projects`, `cnpg-project-platform`):** the platform objects take their conventions from the chart. A `scheduledBackups[]` entry without `name` / `objectStoreName` is named `{clusterName}-scheduled-backup` and points at `{clusterName}-objectstore`. `serverTLSDefaults` holds what every Cluster of a platform shares (`issuerRef`, `caCertificates`, `duration`, `renewBefore`, `privateKey`, `labels`) and is merged under each `serverTLS[]` entry, the entry winning. Because of this, `name`, `objectStoreName`, `issuerRef` and `caCertificates` are no longer required by the schema on an entry; the render still fails when the merged entry lacks `issuerRef` or `caCertificates`, or a scheduled backup lacks `clusterName`.
- **Behaviour change (annotations on the platform objects):** new `argocd.scheduledBackupSyncWave` (`"25"`), `argocd.serverTLSSyncWave` (`"-1"`, the server Certificate and CA Secret sync before the Cluster that names them) and `argocd.guardCASecret` (`true`: `argocd.argoproj.io/sync-options: Prune=false,Delete=false` on the CA Secret alone). They are on by default, so a render of a ScheduledBackup, Certificate or CA Secret gains those annotations (an entry's own annotations win). Set the waves to `""` and `guardCASecret` to `false` to render none. Nothing else in the render changes; the cnpg-cluster chart is untouched.

## v2.18.4

- **Fix (TypeScript client):** `CnpgPool.create` no longer fails on a slow or refused first try. The first connection ran `health()`, whose 2s bound ended a cold start (DNS, TLS verify-full, authentication) with `first connection ... health: timed out`, and `isRetryable` read only the top-level error, so that timeout and even `ECONNREFUSED` (wrapped by `health()`) were never retried. Each startup try is now a raw `select 1` with its own 5s bound (`STARTUP_ATTEMPT_TIMEOUT_MS`, error class `AttemptTimeoutError`) under `config.retry`; `isRetryable` walks the `cause` chain; `health()` keeps its 2s bound. New `RetryPolicy.onRetry(attempt, err, delayMs)` hook, called before each sleep, and `CnpgPoolOptions.signal` to abandon the first connection (an abort is never retried). Mirrors the Go client fix of v2.18.2.

## v2.18.3

- Dependency updates.

## v2.18.2

- **Fix (the transitional ddl role is gone):** the `DatabaseRole` that v2.18.1 re-declared for a retained `{project}_ddl` role (`databaseRoleReclaimPolicy: delete`) is no longer rendered. With the object gone from the render, a GitOps controller that prunes deletes it, the operator drops the PostgreSQL role, and the `ddl` level is fully removed. Before moving, check that the role owns nothing and holds no grants (`select count(*) from pg_class c join pg_roles r on r.oid=c.relowner where r.rolname='{project}_ddl'` and the `pg_shdepend` rows for it); a role that owns objects makes the drop fail visibly on the object. If the controller does not prune (`Prune=false`), delete the `{cluster}-{project}-ddl` objects by hand. A render of `peopleProject` now has no `_ddl` object at all.

- **Fix:** the Go client's first connection (`pgclient.New`) no longer fails on a slow first try. Each try was bounded by the 2s health timeout, and `IsRetryable` treats a deadline as the caller's own, so a cold start (DNS, TLS verify-full, authentication) that took over 2s ended `New` with `first connection ... health: context deadline exceeded` on the first try and the configured retry never ran. Each startup try now has its own 5s timeout (`StartupAttemptTimeout`), and a try that times out while the caller's context is live is retried under `cfg.Retry`. `Health` keeps its 2s bound. New `RetryPolicy.OnRetry` hook, called before each sleep, so a service can log every attempt.

## v2.18.1

- **Fix:** the `people` pg_ident rule assumed the DN order of PostgreSQL 17 (`OU=..,CN=..`); PostgreSQL 18 presents `CN=..,OU=..` and no row matched (`no match in usermap "people"`). `peopleProject` now renders two rows, one per order, each with a single capture group, same anti-injection shape (exactly one OU, a CN without an unescaped comma, no other RDN).
- **Fix:** v2.18.0 asked the operator to drop a retained `{project}_ddl` role with a `DatabaseRole` of `ensure: absent`; the operator rejects that (`ensure: absent is not supported for DatabaseRole; delete the resource with databaseRoleReclaimPolicy: delete instead`), so the sync of the existing `*-ddl` objects failed. The chart now re-declares that legacy object with `databaseRoleReclaimPolicy: delete` (everything else as in v2.17.x). Syncing it makes the policy live; the release after it removes the object, which prunes it and drops the role (check first that it owns nothing). Adopt v2.18.1 directly rather than v2.18.0 if the ddl objects exist.

## v2.18.0

- **Feature (minor, a role is removed):** `peopleProject` drops the `ddl` level. It now renders three roles: `{project}_admin` (member of the database owner, never superuser), `{project}_observer` and `{project}_read`. The hba line names those three and the pg_ident rule accepts `OU={project}_(admin|observer|read)`. A certificate with `OU={project}_ddl` no longer maps. For a cluster that rendered `{project}_ddl` under v2.17.x (the PostgreSQL role was kept by `databaseRoleReclaimPolicy: retain`), the chart renders a transitional `DatabaseRole` meant to drop it (it did not work, see v2.18.1). Check first that the role owns nothing (`select count(*) from pg_class c join pg_roles r on r.oid=c.relowner where r.rolname='{project}_ddl'`); a role that owns objects makes the drop fail visibly and nothing is lost. That transitional object goes in a later release. A render without `peopleProject` is byte-identical.

## v2.17.1

- **Fix:** `peopleProject` (v2.17.0) rendered the hba line `hostssl all /^{project}_.*$ all cert clientname=DN map=people` BEFORE the caller's `beforeCatchAll` lines. The pattern matched every role that starts with the project name, such as an application role `{project}_app`, and first match wins, so that role had to present a client certificate and its password login failed. The line now names exactly the four people roles (`{p}_admin,{p}_ddl,{p}_observer,{p}_read`) and sits AFTER the `beforeCatchAll` lines, still before the catch-all. The render also fails when one of the four names is the owner, a `roles[]` entry or a user of a `beforeCatchAll` line. A render without `peopleProject` is byte-identical.

## v2.17.0

- **Feature:** `peopleProject` on `cnpg-cluster` (and `cnpg-projects`): a person's database role comes from the OU of their client certificate, by convention. Set to the project name, the chart renders the four roles `{project}_admin` (member of the database owner, never superuser), `{project}_ddl`, `{project}_observer` and `{project}_read` (no credential of their own), the hba line `hostssl all /^{project}_.*$ all cert clientname=DN map=people` before the catch-all, and one pg_ident rule mapping a certificate with `OU={project}_{level}` to that role. The person connects with `-U {project}_{level}`; a certificate with another project's OU, with no OU, or with a second OU does not map. Off by default: a render without it is byte-identical. The client CA must carry the issuing root of those certificates (`trust.bundle.extraCertificates`).

## v2.16.0

- **Feature:** `roles[]` of `cnpg-cluster` (and `cnpg-projects`) take `auth: none` and `login`. `auth: none` renders a `DatabaseRole` with neither a client certificate nor a password: the shape of the `people_*` roles (`people_cluster_admin`, `people_ddl`, `people_schema_observer`, `people_read_all`), which a person reaches only through the `people` pg_ident map, and which get their rights from `inRoles`. `login: false` renders a pure group role (default `true`, as before). The `DatabaseRole` object name now turns `_` into `-` (a role name with an underscore made an invalid Kubernetes name before; a name without one renders as it did). A render that sets neither field is byte-identical to v2.15.1.

## v2.15.1

- **Fix:** v2.15.0 set `immediate: true` only on the ScheduledBackup that `cnpg-cluster` renders for itself. The `scheduledBackups[]` list of `cnpg-projects` and of `cnpg-project-platform`, which is what the estate renders, did not get it. Both now render `immediate: true` per entry by default; `immediate: false` on an entry leaves it out. The operator acts on the field only for a ScheduledBackup that has never been checked (`status.lastCheckTime` unset), so an existing, running ScheduledBackup takes no extra backup; one that has never run takes its first base backup once. The render diff is that one line on each ScheduledBackup.

## v2.15.0

- **Feature:** `cnpg-cluster` (and `cnpg-projects`, which carries its templates) renders `immediate: true` on the `ScheduledBackup` by default (`backup.immediate`), so a new cluster takes its first base backup when the `ScheduledBackup` is created instead of at the first cron tick. Until then such a cluster archives WAL with no base backup under its server directory, nothing is restorable, and a "no recent backup" alert on the barman-cloud plugin's `last_available_backup_timestamp` fires for up to a day. The render diff is that one line on every `ScheduledBackup`; the operator reads the field only on a `ScheduledBackup` that has never run, so an existing one is unaffected. It does not fire on a `serverName` bump, so the values file and `docs/reference.md` now say to take an on-demand `Backup` (method `plugin`) right after one. `backup.immediate: false` restores the previous render.

## v2.14.0

- **Feature:** `github.com/truvity/cnpg/v2/pkg/servertls`, the check of a catalogue's per-environment list of where a project's CNPG server takes its certificate from a workload issuer: the project has the postgres capability, and every listed environment is known, listed once, and has a primary install. It moves here from a consuming repository's own catalogue code. No chart, `cnpgctl` or client change: every render is byte-identical to v2.13.0.

## v2.13.0

- **Feature:** `cnpg-projects` stamps `services.k8s.aws/adoption-policy: adopt-or-create` on its ACK Roles and PodIdentityAssociations, so an archive role or association that already exists under the same identity (role name; cluster, namespace and ServiceAccount) is adopted instead of failing with "already exists". Needs the ResourceAdoption feature gate on the ACK IAM and EKS controllers. Nothing is deleted or recreated; `backupAccess.annotations` can override the policy.

## v2.12.0

- **Feature:** new chart `cnpg-projects`: every project's database on one Kubernetes cluster from a list of rows, so one Application or release carries them all. A `clusters[]` entry renders exactly what `cnpg-cluster` renders for the same values (the templates are carried over by `hack/sync-cnpg-projects.sh`, which CI checks, and a test compares the objects). It also takes the `cnpg-project-platform` inputs (`scheduledBackups`, `serverTLS`; Rule Z: the cluster chart renders the ObjectStore) and `backupAccess`: per project an IAM role and its Pod Identity associations through ACK (S3 write only on `{project}/{primaryCluster}/*`, read on `{project}/*`, the backup key), created in `backupAccess.objectNamespace` so the controller's own identity mints them and a project's narrower identity cannot. `cnpg-project-platform` stays for installs that use it.
- **Feature:** `cnpg-cluster` takes `annotations`, stamped on the Cluster and on the ObjectStore (for example a deployment tool's never-prune markers on the two objects that hold data). Default empty: a default render is byte-identical.

## v2.11.0

- **Feature:** `github.com/truvity/cnpg/v2/pkg/aws/backupstore`, the cross-account CNPG backup bucket and its KMS key as a Pulumi component (`truvity:cnpg/aws:BackupStore`), moves here from `truvity/k8s` (`pkg/aws/backupbucket`, `truvity:k8s/aws:BackupBucket`). The code and every child's logical name are unchanged; the component aliases itself from the former type, so a stack that deployed `backupbucket` adopts it with no replace and a zero-change preview. It builds the versioned, KMS-encrypted bucket, the bucket and key policies that admit a writer-role glob and deny version deletion outside the backup account, the lifecycle backstop, optional Object Lock and an optional same-account cross-region replica. It builds no IAM role: the writer role and its Pod Identity belong to the cluster's cnpg-projects chart. The module's dependency graph gains the Pulumi SDK and the AWS provider; charts and `cnpgctl` are unchanged. See `docs/backupstore.md`.

## v2.10.1

- Dependency and CI pin updates only (ci-workflows v3.25.0, devbox packages, `uv`, lock-file maintenance). No chart, `cnpgctl` or client change: every render is byte-identical to v2.10.0.

## v2.10.0

- **Feature:** `cnpg-project-platform` `serverTLS[].caSecretAnnotations`: annotations on the CA `Secret` only, merged over the entry's `annotations`, so the `Certificate` and the `Secret` can carry different metadata. Default none; a render without it is byte-identical to v2.9.0.
- No other chart changes: every other render is byte-identical to v2.9.0.

## v2.9.0

- **Feature:** new chart `cnpg-project-platform` (published as `oci://ghcr.io/truvity/charts/cnpg-project-platform`): the per-project objects a platform owns beside a CloudNativePG `Cluster` that another chart renders. Three lists, each empty until asked for: `objectStores` (the barman-cloud `ObjectStore`, destination `s3://<bucketName>/<prefix>`, the pod's ambient identity for credentials), `scheduledBackups` (a `ScheduledBackup`, method `plugin`, naming the `ObjectStore` it writes to) and `serverTLS` (a cert-manager `Certificate` for the `-rw`, `-ro` and `-r` Services and the CA `Secret` carrying `ca.crt`, both marked `cnpg.io/reload`). Every name, namespace and address is an input and the chart decides nothing about which project gets which object; an entry can be switched off with `enabled: false`. The names of the three server-TLS objects can be set, so a platform can take over objects another renderer made under their own names. No `app.kubernetes.io` labels are added: an object keeps exactly the metadata its entry names. Defaults render nothing. Strict schema, goldens and refused fixtures under `tests/`.
- **Feature:** `cnpg-platform` gains `podMonitor`: ONE `PodMonitor` for every CloudNativePG instance pod the scraper can see (selected by `cnpg.io/podRole=instance`, port `metrics`), with the same `cnpg_pg_settings_*` drop `cnpg-cluster`'s own monitor renders. Off by default; a render with the default values is unchanged. Values `podMonitor.enabled`, `.name`, `.namespace`, `.namespaces`, `.interval`, `.podTargetLabels`, `.dropPgSettings`, `.keepPgSettings`, `.metricRelabelings`, `.labels`, `.annotations`. A database that renders its own `PodMonitor` is scraped twice beside it: turn that one off.
- **Feature:** `cnpg-platform`'s `metricsNetworkPolicy.namespaces` entries may be an object `{name, labels, annotations}` as well as a name, for a namespace whose policy needs metadata the others do not carry. A namespace listed twice now fails the render. Plain names render exactly as before.
- No other chart changes: every other render is byte-identical to v2.8.0.

## v2.8.0

- **Feature:** `charts/barman-cloud-crds`, the CustomResourceDefinitions of the barman-cloud plugin, moves here from `truvity/ocictl` and is published from here (`oci://ghcr.io/truvity/charts/barman-cloud-crds`) at the UPSTREAM version it mirrors, as it was from `truvity/ocictl`: `0.13.0` today, already in the registry, so the first release here publishes nothing for it. A release publishes the chart only when its version is not in the registry yet, and never overwrites one. The rendered CRDs are byte-identical to the ocictl chart. The CRDs are generated from `crdctl.yaml` by `just crds` (crdctl from a pinned `truvity/ocictl` release) and committed; `just crds-check` fails when they drift from the pinned upstream.
- No other chart changes.

## v2.7.0

- **Feature:** Kotlin/JVM adapter `clients/kotlin` (`com.truvity.cnpg:cnpg-client`, pgjdbc + HikariCP, Java 21 or later, built with Maven like the Keycloak providers). Same contract and the same 14 conformance cases as the Go and TypeScript adapters: `verify-full` only with the CA file as the sole trust root, no free-form JDBC URL, the CA, client certificate, key and password file read again for every new connection (`ReloadingDataSource`; pgjdbc reads the TLS files itself per connection), retry of connection-class errors only (the whole cause chain is read, because pgjdbc and HikariCP wrap), a health check bounded to 2s, and opt-in OpenTelemetry spans (API only) that carry the statement and never its arguments. Two things differ from the other languages and are documented in `clients/kotlin/README.md`: pgjdbc reads the client key as DER PKCS#8, so `PGSSLKEY` points at the `cnpg-client` chart's `key.der` (`keyDer: true`); and HikariCP will not retire a connection sooner than 30 seconds, so a shorter `CNPG_CLIENT_CONN_MAX_LIFETIME` is a configuration error instead of a silent 30 minutes.
- **Feature:** Python adapter `clients/python` (`truvity-cnpg-client`, import `truvity_cnpg`, psycopg 3 + psycopg_pool, Python 3.10 or later, built and locked with uv). Same contract and the same 14 conformance cases. Distributed as a wheel and an sdist attached to the GitHub release of the tag (GitHub Packages has no Python registry; release assets of a public repository need no token): `pip install "truvity-cnpg-client[binary] @ https://github.com/truvity/cnpg/releases/download/v2.7.0/truvity_cnpg_client-2.7.0-py3-none-any.whl"`. Public PyPI is a later decision. libpq reads the TLS files for every connection; the password file is read by the pool's connection class for every connection. Needs the client key at `0600` when owned by the process's own user (libpq's rule); the chart's `0440` works with `fsGroup`.
- **Feature:** the release workflow publishes the Kotlin artifact to GitHub Packages (Maven, `https://maven.pkg.github.com/truvity/cnpg`) at the tag's version, after the release job and next to the npm job. GitHub Packages needs a token in `settings.xml` even for public packages; see `clients/kotlin/README.md`. CI runs the same build as a dry run.
- **Test:** `clients/conformance/pg-tls.sh` also writes the client keys as DER PKCS#8 (`*.key.der`); new CI recipes `clients-kotlin`, `clients-kotlin-conformance`, `clients-python` and `clients-python-conformance`; `devbox.json` gains `temurin-bin-21`, `maven`, `python@3.14.4` and `uv`. `guard.sh` reads JUnit XML (`guard.sh kotlin|python <report>`).
- No chart changes: every chart renders byte-identical to v2.6.0.

## v2.6.0

- **Feature:** PostgreSQL client adapters under `clients/`: one contract (`clients/README.md`), one conformance case list, one implementation per language. They connect with `verify-full` only (a missing CA, or any weaker `sslmode`, is a configuration error), read the CA, client certificate, key and password file again for every new connection (so a cert-manager renewal needs no restart), retry only connection-class errors (what a CloudNativePG switchover looks like: `57P01`, `57P02`, `57P03`, `08xxx`, `25006`, `53300`, EOF, reset) with jittered backoff, expose a health check, and offer opt-in OpenTelemetry spans that carry the statement with its placeholders and never its arguments. Their inputs are the libpq environment the `cnpg-client` library chart already renders (`PGHOST`, `PGSSLROOTCERT`, `PGSSLCERT`, `PGSSLKEY`, ...) plus `CNPG_CLIENT_*` tuning variables. Python and Kotlin follow.
- **Feature:** Go adapter `github.com/truvity/cnpg/v2/clients/go/pgclient` (pgx/v5) and `.../pgclient/otelpg` (OpenTelemetry API only). It is part of the existing module, so the new minor is all a consumer needs: `go get github.com/truvity/cnpg/v2@v2.6.0`. The module's dependency graph gains pgx and the OpenTelemetry API; the charts and `cnpgctl` are unchanged.
- **Feature:** TypeScript adapter `clients/ts` (`@truvity/cnpg-client`, node-postgres). Published to GitHub Packages (`https://npm.pkg.github.com`) by the release workflow at the tag's version; the package contains only the built output and the README. GitHub Packages answers 401 to anonymous installs even for a public package, so installing needs an `.npmrc` with a token that has `read:packages` (`clients/ts/README.md`). Public registries (npmjs, PyPI, Maven Central) are a later step.
- **Test:** `clients/conformance/` runs each adapter against a real PostgreSQL that serves TLS: certificates generated per run, an image pinned by digest, 14 cases (verify-full, unknown CA, host name mismatch, refused weaker modes, password and certificate roles, certificate and password rotation, backend termination, a primary switch, statement timeout, permanent errors not retried, health, tracing without arguments). A guard fails the CI job unless every case ran and passed, so a skipped suite cannot be green. New CI recipes `clients-ts`, `clients-go-conformance` and `clients-ts-conformance`; `devbox.json` gains `nodejs@22`.
- No chart changes: every chart renders byte-identical to v2.5.0.

## v2.5.0

- **Feature:** `cnpg-platform` baseline alerts gain `CnpgBackupNotConfigured` (warning, `for: 1h`): `cnpg_collector_up{cnpg_cluster_backup_expected!="false"} unless on (namespace, pod) barman_cloud_cloudnative_pg_io_last_available_backup_timestamp`, because a cluster with no backups has no backup series and `CnpgBackupTooOld` read it as healthy. Values `alerts.backupNotConfigured.enabled` (`true`) and `.for` (`1h`), following `alerts.selector`. An install that renders the alerts gains one rule; set `enabled: false` to keep the old set.
- **Feature:** `cnpg-cluster` can declare that a cluster is deliberately not backed up: `backup.expected` (default `true`) and `backup.notExpectedReason`. `expected: false` with an empty reason fails the render. It adds the pod label `cnpg-cluster/backup-expected: "false"` via `spec.inheritedMetadata.labels` (applied to running pods in place, no restart) and `podTargetLabels` on the `PodMonitor`, so the series carry `cnpg_cluster_backup_expected="false"` and the new alert skips the cluster. A default render is unchanged. See `docs/reference.md`.

## v2.4.0

- **Behaviour change:** with `replication.enabled`, the chart-issued replication `Certificate` now writes Secret `<clusterName>-replication-tls` (and is named the same), not `<clusterName>-replication`; `spec.certificates.replicationTLSSecret` follows. `<clusterName>-replication`, `-ca` and `-server` are the names CloudNativePG generates itself when it manages certificates, and cert-manager never overwrites a Secret it did not issue, so adopting a Cluster the operator used to manage left the Certificate stuck in `IncorrectIssuer` while the Cluster, already on the per-database client CA, failed with `x509: certificate signed by unknown authority`. The other chart Secrets (`<clusterName>-client-ca`, `-server-tls`, `-server-ca`) do not collide and are unchanged. New value `replication.secretName` (default empty = `<clusterName>-replication-tls`). A cluster already adopted under the old name keeps working only if the operator Secret `<clusterName>-replication` was replaced by the cert-manager one; to keep that Secret, set `replication.secretName: <clusterName>-replication` (for `app-db`: `app-db-replication`), which renders exactly as before. Otherwise expect a new Secret and one reload of the instances. After adoption, the unused operator Secrets may be deleted once the Cluster is Ready; see `docs/adoption.md`.
- **Feature:** `cnpg-cluster` renders its `PodMonitor` by default. `monitoring.podMonitor.enabled` is now `true`, but the object is rendered only when the cluster serves the `monitoring.coreos.com/v1` `PodMonitor` API (`.Capabilities.APIVersions`), so a cluster without the Prometheus-operator CRDs installs unchanged; `helm template` needs `--api-versions monitoring.coreos.com/v1/PodMonitor` to show it. Set `enabled: false` to opt out. Where the CRD is served, the render gains one `PodMonitor` (job `<namespace>/<clusterName>`) and nothing else.
- **Feature:** the default `PodMonitor` drops the `cnpg_pg_settings_*` family (roughly 500-700 series per instance) before storage, except the eight settings the upstream CloudNativePG Grafana dashboard reads. New values `monitoring.podMonitor.dropPgSettings` (`true`) and `keepPgSettings`; your `metricRelabelings` are rendered after the drop and keep working. Set `dropPgSettings: false` to keep every series.
- **Docs:** no `cluster` label is added by the scrape. The exporter already emits `cluster="<clusterName>"` on its own series, which is what the upstream dashboard's `cluster` variable reads; a target label of that name would turn the exporter's into `exported_cluster`. See `docs/reference.md`.
- **Feature:** `cnpg-cluster` can render an ingress `NetworkPolicy` for the metrics port: `monitoring.networkPolicy.from` (NetworkPolicyPeer list, default `[]`). It is rendered, for TCP 9187 on this cluster's instance pods, only when `from` is non-empty; `monitoring.networkPolicy.enabled: true` with an empty `from` fails the render, because an empty peer list means allow-all.
- **Feature:** `cnpg-platform` baseline alerts guard against silent absence: `CnpgInstanceExporterDown` (`cnpg_collector_up == 0`) and `CnpgInstanceScrapeDown` (`up{container="postgres",job=~".+/.+"} == 0`, `alerts.scrapeDown.jobRegex`), each with its own `enabled` and `for`, both following `alerts.selector`. They are on by default, so an install that renders the alerts gains two rules; set `alerts.exporterDown.enabled` / `alerts.scrapeDown.enabled` to `false` to keep the old set. Golden renders and the rulecheck gate cover them.

## v2.3.0

- **Feature:** `cnpg-cluster` can use an existing server TLS Secret and server CA Secret by name. New optional values `serverTLS.existingSecret` (a `kubernetes.io/tls` Secret) and `serverTLS.existingCASecret` (a Secret holding `ca.crt`), both empty by default: when set, the Cluster gets `spec.certificates.serverTLSSecret` / `serverCASecret` with those names and the chart renders no `Certificate`, `Issuer` or CA `Secret` for the server side, so a cluster whose clients already verify an existing CA keeps that CA. The render fails when only one of the two is set, or when they are combined with `serverTLS.issuerRef`. The chart does not own these Secrets: their producer must label them `cnpg.io/reload`, or CloudNativePG does not serve a renewed certificate until the instance restarts. A default render is byte-identical. See `docs/reference.md`.

## v2.2.1

- **Fix:** `CnpgBackupTooOld` in `cnpg-platform` read `cnpg_collector_last_available_backup_timestamp`, which CloudNativePG deprecated in 1.26 and which only moves for the in-core Barman Cloud backup or volume snapshots; with the barman-cloud plugin (what `examples/operator/` installs) it stays 0, so the rule fired permanently and could never detect a stale backup. It now reads `barman_cloud_cloudnative_pg_io_last_available_backup_timestamp`, the plugin sidecar's own metric (plugin-barman-cloud v0.13.0, chart 0.7.0). A cluster that backs up another way should set `alerts.backupAge.enabled=false`. Every other rule is unchanged, and each keeps its own `enabled`, threshold and `for` inputs.
- **Test:** golden renders for the PrometheusRule and VMRule variants (all rules on, moved thresholds, single rule), and a `rulecheck` recipe and CI job that parses every rendered VMRule expression with the real VictoriaMetrics binary (truvity/observability `rulecheck` v0.19.0).

## v2.2.0

- **Feature:** new command `cnpgctl` (`cmd/cnpgctl`, archives for linux and darwin, amd64 and arm64, attached to each release; also `go run github.com/truvity/cnpg/v2/cmd/cnpgctl@<tag>`). `cnpgctl verify` runs read-only assertions against a live cluster, each printed PASS/FAIL with a reason, non-zero exit on any FAIL, `--output json` for machines: phase, ready instances and primary; the ContinuousArchiving condition and recoverability window; last successful backup within `--max-backup-age`; server CA, client CA and replication certificates labelled `cnpg.io/reload` and valid for `--min-cert-validity`; the `cnpg.io/reload` label on every user-provided Secret the Cluster names; and pg_hba sanity (no `trust`, every `map=` has pg_ident rows, the catch-all is last). The logic is the reusable package `pkg/verify`. See `docs/cnpgctl.md`. Nothing changes for the charts except that `cnpg-cluster` and `cnpg-database` now commit `appVersion: 0.0.0` like the other two, because the repository now builds a binary and the release stamps `appVersion` from the tag (the field was the upstream operator's version and no template reads it).
- **Test:** a kind conformance suite, `conformance/` (`just conformance`, and `.github/workflows/conformance.yaml` on changes to the charts, weekly, on tags and on demand). It installs cert-manager with its own approver disabled, approver-policy, trust-manager, the upstream CloudNativePG operator with `examples/operator/` values, then `cnpg-platform`, `cnpg-cluster` (trust objects on), `cnpg-database` (two roles with client certificates) and a pod using the `cnpg-client` helpers, and asserts: verify-full login with a role certificate; refusal of the same common name from another CA; approver-policy refusing another namespace and a common name outside the allow-list; the admission guard refusing a superuser `DatabaseRole`; healthy streaming replication with a key-less client CA; a renewed server certificate served without an instance restart; no password fallback for a certificate-only role; and, opt-in, a barman-cloud backup with a point-in-time restore. Gated by `CNPG_CONFORMANCE`, so `just check` and `go test ./...` stay free of docker and a cluster. See `docs/conformance.md`. No chart changes.
- **Feature:** new library chart `cnpg-client`, for application charts that connect to a cluster with a client certificate. Named templates `cnpg-client.volumes`, `cnpg-client.volumeMounts`, `cnpg-client.env` (libpq, plus an optional `postgresql://` or JDBC URL variable) and `cnpg-client.networkPolicy`; it refuses a missing cluster or role, a `pg_` role and any `sslmode` but `verify-full`. Contract: client certificate Secret `<cluster>-role-<role>`, server CA Secret `<cluster>-server-ca`. See `docs/connecting.md`. Nothing changes for existing charts.
- **Feature:** `cnpg-database` is the chart a product installs: besides `Database` objects it renders unprivileged `DatabaseRole` objects and a cert-manager client `Certificate` per role that asks for one (Secret `{cluster}-role-{role}`, `rotationPolicy: Always`, the `cnpg.io/reload` label, ECDSA P-256 by default, optional DER output, issuer `cnpg-{namespace}-{cluster}` unless overridden), behind ONE render-time guard that replaces per-product copies: cluster name, release-namespace match, database and owner shape, optional `expect.*` assertions, and refusal of `superuser`/`replication`/`bypassrls`/`createrole`/`createdb` and of any `pg_*` role name or membership. The default render is byte-identical to v2.1.1; `namespace` must now equal the release namespace and `databaseName`/`owner` are shape-checked (see `docs/adoption.md`).
- **Feature:** `cnpg-cluster` can give every database its own client CA. New optional values, all off by default (a default render is byte-identical): `trust.ca` (a self-signed root, a CA in cert-manager's namespace and ClusterIssuer `cnpg-<namespace>-<cluster>`), `trust.policy` (an approver-policy `CertificateRequestPolicy`, admitting only the database namespace, client-auth, the listed role CNs plus `streaming_replica`, ECDSA, with its RBAC), `trust.bundle` (a trust-manager `Bundle` delivering `<cluster>-client-ca`), `replication` (a `<cluster>-replication` certificate plus `certificates.clientCASecret` and `replicationTLSSecret` on the Cluster) and `people` (a `people` pg_ident map with an hba line before the catch-all). See `docs/authentication.md` and `docs/decisions/0004-per-database-ca.md`.
- **Fix:** `postgresql.extra_pg_hba` lines were appended after the catch-all `hostssl all all all cert` and so matched nothing (hba is first-match). The key is unchanged, for compatibility, and documented as reaching nothing; the new `postgresql.pgHba.beforeCatchAll` places lines where they can match. A `map=` with no pg_ident rows, and `pg_`-prefixed role names under `people` or `trust.policy.roles`, fail the render.
- **Feature:** new chart `cnpg-platform`, the cluster-wide platform add-ons that upstream's charts lack: optional StorageClasses, a metrics NetworkPolicy, baseline alert rules (PrometheusRule or VMRule) and a ValidatingAdmissionPolicy that refuses privileged `DatabaseRole`s. The CloudNativePG operator itself stays upstream's `cloudnative-pg` chart (and `plugin-barman-cloud`), installed directly and tracked by renovate; this repository ships only recommended values for them under `examples/operator/`. Everything is off by default and nothing is an estate default. The chart ships no subcharts. `cnpg-cluster` and `cnpg-database` render byte-identical to v2.1.1.
- **Change:** the repository was renamed from `truvity/cnpg-cluster` to `truvity/cnpg` (GitHub redirects the old name); the Go module path is `github.com/truvity/cnpg/v2` from the next release, and the GoReleaser `project_name` is now `cnpg`. No Go package imports it; chart OCI paths are chart-name based and do not change.
- First `docs/decisions/` records: `0001` (absorb and rename, charts by owner), `0002` (the operator chart), `0003` (the platform chart is `cnpg-platform`).

## v2.1.1

- **Fix:** both `values.schema.json` files admit `global`. Helm hands `global` to every subchart, and the strict schema refused it (`additional properties 'global' not allowed`), so v2.0.0 to v2.1.0 could not be embedded as a dependency at all. Render diff: none; a consumer that pins the chart as a subchart can move to this release.

## v2.1.0

- **Feature:** `monitoring.podMonitor.enabled` (default `false`) renders a `monitoring.coreos.com/v1` `PodMonitor` for the cluster's instance pods (port `metrics`, `/metrics`), with optional `interval`, `metricRelabelings` and `labels`. The operator's own `spec.monitoring.enablePodMonitor` is deprecated upstream, so the chart renders the object itself. With the value at its default the render is byte-identical to v2.0.0; nothing to do on upgrade.

## v2.0.1

- **Fix:** with `serverTLS.issuerRef` set, the server `Certificate` now carries `secretTemplate.labels: {cnpg.io/reload: "true"}` and the `-server-ca` Secret carries the same label. CloudNativePG reloads a user-provided server Secret only when it has that label; without it a cert-manager renewal was not served until the instance restarted, so a client using `sslmode=verify-full` would fail once the old certificate expired. Render diff: the label on those two objects, nothing else. Charts that never set `serverTLS.issuerRef` are unchanged.

## v2.0.0

- **Breaking:** the `database` nodeSelector default and the unconditional `arch` toleration are gone; `scheduling.databasePool` defaults to empty and `scheduling.tolerations` to `[]`. Estates that relied on them set the values shown in `docs/adoption.md`.
- Both charts gain `values.schema.json`; negative Go tests cover rejected values.
- `appVersion` aligned to `1.30.0` for both charts.
- Repository brought onto the component template: `renovate.json` extends the shared preset, `.envrc`, `.editorconfig`, template recipe names (`charts`, `package`) with the old names kept as aliases, `docs/adoption.md` and `docs/reference.md`, README in the contract's heading order.

## v1.2.1

- No chart change. Routine CI dependency maintenance (ci-workflows pin
  bumps, a shared import-ban lint rule).

## v1.2.0

- **Backups and recovery can target any S3-compatible object store**,
  not only AWS. `backup.endpoint` (and `bootstrap.recovery.source.endpoint`)
  points the `ObjectStore` at Cloudflare R2, MinIO or Ceph RGW;
  `backup.existingSecret` supplies static keys where there is no pod
  identity to inherit; `backup.encryption: ""` omits the
  `x-amz-server-side-encryption` header for stores that reject it (R2
  among them). With every new value at its default the render is
  byte-identical to v1.1.8 — an AWS install sees no diff on upgrade.
- Documentation rework: the README gained a "Backups on an S3-compatible
  store" section and a public-consumer-facing pass over the rest.

## v1.1.8

- No chart change. CI dependency bump only.

## v1.1.7

- No chart change. CI dependency bump only.

## v1.1.6

- **Optional server certificate from a cert-manager issuer.** Setting
  `serverTLS.issuerRef.name` moves the cluster's server certificate to a
  named issuer; the client CA, replication and `pg_hba` are unaffected.
  Unset, the render is unchanged from v1.1.5 — the operator keeps
  minting its own CA.

## v1.1.5

- No chart change. CI dependency bump only.

## v1.1.4

- No chart change. CI and release-automation moves only: renovate and
  the devbox-update job now run from the shared fleet caller instead of
  a per-repo workflow, and auto-release mints its own token instead of
  holding a long-lived key.

## v1.1.3

- No chart change. Devbox package alignment.

## v1.1.2

- No chart change. Devbox package alignment and CI dependency bumps.

## v1.1.1

- No chart change. CI unified on the shared `ci-workflows` release lane
  (a security-labelled merge releases same-day instead of waiting for
  the weekly cron); the Go toolchain moved to a pinned 1.27 triad.

## v1.1.0

- **Profile-aware pool selector.** `scheduling.databasePool` becomes
  settable on the `devel` profile too, not only `prod`: an explicit
  value pins either profile to that Karpenter node pool; left unset,
  `prod` still defaulted to the `database` pool and `devel` rode the
  cluster's default pools (the pre-1.1.0 behaviour); an empty string
  opted out on either profile.

  (Superseded in the current chart: `scheduling.databasePool` no longer
  carries a profile-aware default at all — see `docs/adoption.md` for
  the migration from this release's behaviour.)

## v1.0.0

- Initial release. `charts/cnpg-cluster` (a CNPG `Cluster` with the
  devel/prod profile model, roles, declared databases, backup
  `ObjectStore`s and `ScheduledBackup`s) and `charts/cnpg-database` (a
  logical `Database` inside an existing cluster), extracted from their
  maintainers' internal estate.
