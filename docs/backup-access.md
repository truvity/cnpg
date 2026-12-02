# Backup access (ACK)

`oci://ghcr.io/truvity/charts/cnpg-backup-access`

The source-account half of the per-cluster backup model in
[backupstore.md](backupstore.md). `backupstore` (Pulumi) makes the project's
bucket in the backup account and admits, per CNPG cluster, two roles by exact
ARN: `archive` and `restore`. This chart makes those roles and binds them to
ServiceAccounts, as AWS Controllers for Kubernetes objects, so a cluster's
access is declared next to the cluster:

| Object | Per | What |
| --- | --- | --- |
| `iam.services.k8s.aws/v1alpha1` `Role` `<rolePrefix>-<cluster>-archive` | cluster | Pod Identity trust (`sts:AssumeRole`, `sts:TagSession`, pinned to the source account, the EKS cluster ARN and the binding's namespace and ServiceAccount), the archive inline policy, optional permissions boundary, tags |
| `Role` `<rolePrefix>-<cluster>-restore` | cluster with restore on | the same trust, the restore inline policy |
| `eks.services.k8s.aws/v1alpha1` `PodIdentityAssociation` (archive) | cluster | EKS cluster + namespace + the cluster's own ServiceAccount (named like the cluster) to the archive role |
| `PodIdentityAssociation` (restore) | cluster with restore on | EKS cluster + restore namespace + `<cluster>-restore` to the restore role |
| `v1` `ServiceAccount` `<cluster>-restore` | cluster with `restore.createServiceAccount` | the drill/restore ServiceAccount, in the restore namespace |

## Values

```yaml
global:
  accountID: "<source-account-id>"      # required: where the Roles live; aws:SourceAccount
  partition: aws
  region: <region>                      # required: EKS cluster region (aws:SourceArn); also services.k8s.aws/region
  eksClusterName: <eks-cluster>         # required
  rolePrefix: <prefix>                  # required (unless every cluster sets roleNames.defaultRoles: false): Role names <prefix>-<cluster>-archive|restore
  permissionsBoundaryARN: ""            # optional
  objectNamespace: ""                   # where the ACK objects live (default: the release namespace)
  useRoleRef: false                     # association by roleRef instead of the computed roleARN
  adoptAssociations: false              # true: adopt-or-create on the associations too (Roles always adopt)
  tags: {}                              # on every Role and association
bucket:
  name: <bucket>                        # required: the project's bucket in the backup account
  kms:                                  # optional vault mode: both or neither (see below)
    keyAlias: alias/vault/<env>/<name>  # the vault key's alias (never alias/aws/...)
    accountID: "<vault-account-id>"     # the account the key lives in
clusters:
  - name: <cluster>                     # required; Role names derive from it, so unique
    namespace: <namespace>              # required
    prefix: <namespace>/<cluster>/      # default; must end in /
    archive:
      serviceAccount: <cluster>         # default: the cluster name
      association: true                 # false: the Role only, no PodIdentityAssociation (cutover period)
    roleNames:                          # optional: ADDITIONAL roles under explicit names, beside the defaults
      archive: <name>                   # e.g. prod-acme-shop-eu.pg-archive (lower case, digits, - and ., at most 64)
      restore: <name>                   # needs restore on
      bindExplicit: false               # true: the associations move to the explicit roles
      defaultRoles: true                # false: NO default-named Role, the explicit ones only (see below)
    restore:
      enabled: true                     # default
      serviceAccount: <cluster>-restore # default
      namespace: <namespace>            # default: the cluster's; a drill namespace is typical
      createServiceAccount: false       # render the ServiceAccount too
```

The render is refused (`templates/_validate.tpl`, fixtures in
`tests/invalid/cnpg-backup-access/`) for: an empty bucket, source account, region, EKS
cluster or role prefix; a cluster named twice; a prefix that does not end in
`/`, starts with `/` or holds a glob; a prefix used by two clusters; a
ServiceAccount bound to two roles; an IAM role name over 64 characters; a bad
`roleNames` (below); a half-set `bucket.kms` (an alias without the account or
the reverse), an alias that is not `alias/<name>` or is AWS-managed
(`alias/aws/...`), a vault account that is not 12 digits; an unknown key
(schema).

## Two name shapes during an overlap: `roleNames`

The default Role names are `<rolePrefix>-<cluster>-archive|restore`. A tenant
role can also carry a second shape, such as
`<env>-<vendor>-<project>-<customer>[-<part>].pg-archive|.pg-restore`
(`backupnaming.TenantRoleName`). `clusters[].roleNames.archive` and `.restore`
render **one more Role** per purpose under that exact name, beside the default
one: the same trust policy, the same inline policy and the same ServiceAccount
binding, so an old and a new name of one tenant role coexist from one release.
Without `roleNames` the render is exactly as before.

EKS allows one Pod Identity association per (EKS cluster, namespace,
ServiceAccount), so the associations stay on the default Roles until you set
`roleNames.bindExplicit: true`: each ServiceAccount is then bound to the
explicit Role of its purpose, and the default Role is rendered without an
association (a purpose with no explicit name keeps its default association).
Drop `roleNames` in a later release, once nothing uses the old names. The bucket
(and, in KMS mode, the key) must admit both names meanwhile: give
`backupstore.ProjectCluster` the same names in `ExtraArchiveRoleNames` and
`ExtraRestoreRoleNames` ([backupstore.md](backupstore.md)).

The render is refused for an explicit name that is over 64 characters, is not
lower case letters, digits, `-` and `.`, repeats a default name or another
cluster's, is set for restore while `restore.enabled: false`, or for
`bindExplicit` without any explicit name.

## Explicit names only: `roleNames.defaultRoles: false`

A cluster born on the explicit names never needs the default ones. With
`roleNames.defaultRoles: false` the entry renders **no**
`<rolePrefix>-<cluster>-archive|restore` Role: the explicit Role is the only
Role of its purpose, with the same trust and policy a default Role would have,
and the associations bind it. The entry must set `roleNames.archive`,
`roleNames.restore` when restore is on, and `roleNames.bindExplicit: true`;
the render is refused otherwise. `archive.association: false` still renders the
archive Role without its association, so the roles can be made before the
cluster and its namespace exist. `global.rolePrefix` is required only while
some cluster renders default Roles. The default is `true`: without the key the
render is exactly as before.

```yaml
clusters:
  - name: <cluster>
    namespace: <namespace>
    archive: {association: false}       # roles first; true once the cluster's ServiceAccount is due
    roleNames:
      archive: <env>-<vendor>-<project>-<customer>.pg-archive
      restore: <env>-<vendor>-<project>-<customer>.pg-restore
      bindExplicit: true
      defaultRoles: false
```

Setting it on an entry that already rendered default Roles removes those Role
objects from the release; what happens to the IAM roles then is the ACK
controller's deletion policy, so move an existing cluster through
`bindExplicit` first and drop the defaults only once nothing uses them.

## The trust policy

Per role, as `cnpg-projects`' `backupAccess` pins it: `sts:AssumeRole` and
`sts:TagSession` for `pods.eks.amazonaws.com`, with `StringEquals`
`aws:SourceAccount`, `aws:RequestTag/kubernetes-namespace` and
`aws:RequestTag/kubernetes-service-account` (the namespace and ServiceAccount
of that role's association), and `ArnEquals` `aws:SourceArn`
`arn:<partition>:eks:<region>:<account>:cluster/<eksClusterName>`.

## The policies equal the library's

The inline policies are built in the template (bucket name, prefix, partition)
and are **byte for byte** the output of `backupstore.TenantRolePolicy` for an
SSE-S3, `SingleProject` bucket: the same Sids, statements, `AES256` condition
on `s3:PutObject`, the unprefixed `s3:ListBucket`, and no delete. The Go test
`charts/cnpg-backup-access/chart_test.go` renders the chart and compares each
Role's policy with the library's, so a change to one without the other fails
CI. Without `bucket.kms` the chart is SSE-S3 only (no KMS statement); with it,
the policies are the library's vault mode (`TenantRolePolicyArgs.VaultKey`),
below, compared the same way.

## A vault bucket with its own KMS key: `bucket.kms`

For a bucket in **another account** (a vault) whose default encryption is
SSE-KMS by a dedicated customer-managed key, with S3 Bucket Key on, set
`bucket.kms.keyAlias` and `bucket.kms.accountID` (the key's account). Both or
neither: with both empty the render is byte for byte the SSE-S3 one. The key's
region is `global.region`. Each Role's policy then is:

| Purpose | Statements |
| --- | --- |
| `archive` | `Put1Archive`: `s3:PutObject` on `<bucket>/<prefix>*` with **no** encryption condition; `Object1Archive`: `s3:AbortMultipartUpload`, `s3:ListMultipartUploadParts`, `s3:GetObject`, `s3:PutObjectTagging` on the prefix; `List1Archive`: `s3:ListBucket` on the bucket with `StringLikeIfExists` `s3:prefix` = `<prefix>*`; `Kms1Archive`: `kms:GenerateDataKey*`, `kms:Decrypt` |
| `restore` | `Object1Restore`: `s3:GetObject` on the prefix; `List1Restore` as above; `Kms1Restore`: `kms:Decrypt` |

The `Kms1*` statement's resource is `arn:<partition>:kms:<region>:<kms.accountID>:key/*`,
narrowed by conditions to the one key and the one use:
`ForAnyValue:StringEquals` `kms:ResourceAliases` = the alias,
`StringEquals` `kms:ViaService` = `s3.<region>.amazonaws.com` (`.com.cn` in
`aws-cn`) and `kms:EncryptionContext:aws:s3:arn` = the bucket ARN (with Bucket
Key on, S3 sends the bucket ARN as the context, not the object's).

Why no condition on the put: the client sends no
`x-amz-server-side-encryption` header and the bucket's default key applies.
Requiring `aws:kms` without naming the key would let S3 pick the AWS-managed
`aws/s3` key. So the `ObjectStore` must send **no** encryption setting:
`backup.encryption: ""` in `cnpg-cluster` (or a `cnpg-projects` entry), or
`encryption: ""` on a `cnpg-project-platform` `objectStores[]` entry; each omits
`data.encryption` and `wal.encryption`. `IfExists` on the list matters:
barman-cloud's `HeadBucket` carries no `s3:prefix` and must pass.

The vault's bucket policy and key policy (in the vault account) must admit the
same role ARNs; they are not made here. The trust policy and the associations
do not change.

## The authority chain

The chart is hops 3 to 5 of the chain in [backupstore.md](backupstore.md#the-authority-chain):

1. the EKS cluster and namespace of the Postgres cluster, and its ServiceAccount (the cluster renders the ServiceAccount; `cnpg-cluster` names it like the cluster);
2. the **PodIdentityAssociation** maps (EKS cluster, namespace, ServiceAccount) to one role, and EKS stamps the session tags `eks-cluster-name`, `kubernetes-namespace` and `kubernetes-service-account`;
3. the **Role** carries the identity policy that allows only the cluster's prefix;
4. the bucket policy (from `backupstore` with the same role ARNs and, optionally, the session tags) admits exactly that role and denies it everything else.

Give `backupstore.Args.Tenants` the same role ARNs this chart creates:
`arn:<partition>:iam::<source-account-id>:role/<rolePrefix>-<cluster>-archive`
(`restore` for the other), prefix `<namespace>/<cluster>/`, and `SessionTags`
equal to the association (EKS cluster, namespace, ServiceAccount).

## Before the cutover: `archive.association: false`

EKS allows one Pod Identity association per (EKS cluster, namespace,
ServiceAccount). While a database's ServiceAccount is still bound to a legacy
role, `archive.association: false` renders the archive `Role` (so the bucket
and its policy can be prepared and the role named) but not the association.
Flip it to `true` in the sync that moves the ServiceAccount; the order is in
[moving-to-a-new-backup-bucket.md](moving-to-a-new-backup-bucket.md).

## With cnpg-cluster's ObjectStore

Point the barman-cloud `ObjectStore` (`cnpg-cluster`, `cnpg-project-platform`)
at `s3://<bucket>/<namespace>/<cluster>` with `s3Credentials.inheritFromIAMRole:
true` and `encryption: AES256` (the archive role's `s3:PutObject` is
conditioned on it; with `bucket.kms`, `encryption: ""` instead), leave `retentionPolicy` unset (`backup.retentionDays: 0`;
the role cannot delete, the bucket lifecycle expires objects), and tag
`cnpg-backup-retention: managed` (`backup.tags`) and `keep` on the history files
(`backup.historyTags`), per backupstore.md. A restore or drill reads the archive prefix with the
`<cluster>-restore` ServiceAccount. The scheduled drills of `cnpg-restore-drill` run as it too: the drill
`Cluster` is named `<cluster>-restore`, so CloudNativePG and the barman-cloud
plugin run its recovery as exactly that ServiceAccount, in the chart's release
namespace, which must therefore be `restore.namespace`
([restore-drill.md](restore-drill.md#identity)).

`cnpg-cluster`'s empty-bootstrap guard (`guards.emptyBootstrap`, on by default
with `backup.mode: perProjectBucket`) runs its pre-sync hook `Job` as that
same ServiceAccount: the restore role's `s3:ListBucket` is all it needs from
the bucket, and the chart's hook `Role` adds a `get` on the one `Cluster`. So
render the ServiceAccount (`restore.createServiceAccount: true`) in the
cluster's namespace, which is the default `restore.namespace`. With a restore
namespace of its own, set `guards.emptyBootstrap.namespace` to it (the `Job`
runs there); with restore off, set `guards.emptyBootstrap.serviceAccount` to
another identity that may list the prefix, or turn the guard off. A missing
ServiceAccount fails the sync at the `Job`'s deadline (five minutes by default).

## ACK mechanics

- The Roles carry `services.k8s.aws/adoption-policy: adopt-or-create` (the
  ACK controllers need the `ResourceAdoption` feature gate): a role name is
  unique, so adopting an existing role of that name is safe. The
  PodIdentityAssociations carry **no** adoption policy by default. An
  association is identified in AWS by (EKS cluster, namespace, ServiceAccount),
  not by the object: with adoption, a new object adopts the existing
  association of that triple, and when the legacy object that also owns it is
  pruned its controller deletes the association in AWS, leaving the database
  with none while the new object still reports Synced. Without adoption the
  create is refused while another association holds the triple, which is the
  cue to remove that one first (docs/moving-to-a-new-backup-bucket.md).
  `global.adoptAssociations: true` stamps `adopt-or-create` on the
  associations too. `commonAnnotations` add to either.
- Create the objects in a namespace the controllers' own identity serves
  (`global.objectNamespace`), not a project namespace.
- `roleARN` is computed (`arn:<partition>:iam::<account>:role/<name>`), the
  pattern `cnpg-projects` uses, so the association does not wait for the Role to
  sync. `useRoleRef: true` writes `roleRef` (the ACK EKS CRD supports it)
  instead; ACK then resolves the ARN once the Role is ready.

## Proving the identity before the release (cnpg-projects)

A Pod Identity association is `Synced` seconds before EKS's pod-admission
webhook can see it, and credentials are injected only when a pod is admitted.
A database pod created in that gap archives nothing for its whole life, and
restarting its containers does not admit it again. `cnpg-projects` can run the
platform's standard check (`service-lib.identityCheck` from truvity/policy,
image `ghcr.io/truvity/k8s/identity-check`, pinned by digest in `images`) per
cluster row, as a `pre-install,pre-upgrade` hook Job that asks STS who it is,
as the Cluster's ServiceAccount, until the answer is the expected role:

```yaml
clusters:
  - values: {clusterName: example-pg, namespace: example, profile: prod}
    identityCheck:
      enabled: true                  # default false: nothing is rendered
      expectRole: <rolePrefix>-example-pg-archive   # required when enabled: the role NAME
      serviceAccount: example-pg     # default: values.clusterName
      expectAccount: "<account-id>"  # optional, see below
```

- **The ServiceAccount is the operator's.** CloudNativePG creates and owns the
  ServiceAccount named like the Cluster; the chart renders none. A hook runs
  before anything else in the release, so enable the check for a row only once
  its Cluster exists (a first install with the check on can never pass). The
  usual order is: apply the Cluster and the associations, wait for the
  Cluster, then set `identityCheck.enabled` on its row.
- **Network.** The check pod needs egress to the cloud API (STS). A namespace
  that denies egress by default needs a policy for it; the chart renders none.
  The pod is labelled `app.kubernetes.io/name: cnpg-projects-identity-check`
  and `app.kubernetes.io/component: <cluster>-identity-check`, which no CNPG
  (`cnpg.io/cluster`) or application selector matches.
- **`expectAccount`** (12 digits, quoted, optional) is forwarded to service-lib,
  which passes `-expect-account` to the check: it fails unless the pod runs in
  that AWS account, not only under that role name. It needs
  `images.identity-check` from truvity/k8s v0.34.0 or later (pinned in the
  chart). Anything but 12 digits is refused at render time.
- Running pods are checked by the other half: `cnpgctl verify
  --check-identity` ([cnpgctl.md](cnpgctl.md)).
