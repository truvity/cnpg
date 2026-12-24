{{/* The cluster's prefix: its own, or <namespace>/<name>/. */}}
{{- define "cnpg-backup-access.prefix" -}}
{{- if .prefix -}}{{ .prefix }}{{- else -}}{{ printf "%s/%s/" .namespace .name }}{{- end -}}
{{- end -}}

{{/* The archive ServiceAccount: the cluster's own, named like the cluster. */}}
{{- define "cnpg-backup-access.archiveSA" -}}
{{- if and .archive .archive.serviceAccount -}}{{ .archive.serviceAccount }}{{- else -}}{{ .name }}{{- end -}}
{{- end -}}

{{/* Restore access is on unless the entry says restore.enabled: false. */}}
{{- define "cnpg-backup-access.restoreOn" -}}
{{- if or (not .restore) (not (hasKey .restore "enabled")) .restore.enabled -}}true{{- end -}}
{{- end -}}

{{/* The default <rolePrefix>-<cluster>-archive|restore Roles are rendered
unless the entry says roleNames.defaultRoles: false (a cluster born on its
explicit names only). */}}
{{- define "cnpg-backup-access.defaultRoles" -}}
{{- if or (not .roleNames) (not (hasKey .roleNames "defaultRoles")) .roleNames.defaultRoles -}}true{{- end -}}
{{- end -}}

{{- define "cnpg-backup-access.restoreSA" -}}
{{- if and .restore .restore.serviceAccount -}}{{ .restore.serviceAccount }}{{- else -}}{{ printf "%s-restore" .name }}{{- end -}}
{{- end -}}

{{- define "cnpg-backup-access.restoreNamespace" -}}
{{- if and .restore .restore.namespace -}}{{ .restore.namespace }}{{- else -}}{{ .namespace }}{{- end -}}
{{- end -}}

{{/* The identity policy of one tenant role, as the compact JSON that
backupstore.TenantRolePolicy renders: the same statements, Sids, actions and
conditions, keys in sorted order (Go sorts map keys, so does toJson). A test
compares the two byte for byte.

Without bucket.kms: an SSE-S3, SingleProject bucket (the AES256 condition on
s3:PutObject, the unprefixed s3:ListBucket, no KMS statement).
With bucket.kms: TenantRolePolicyArgs.VaultKey, a bucket in another account
that encrypts by default with SSE-KMS by that key (S3 Bucket Key on). No
encryption condition on s3:PutObject (the client sends no header, the bucket's
default key applies), s3:ListBucket limited with StringLikeIfExists (a
HeadBucket carries no prefix), and Kms1<Purpose> on the key by alias, through
S3 in the region, for this bucket only (with Bucket Key on, the encryption
context is the bucket ARN).

Called with (dict "bucket" name "partition" p "prefix" prefix "purpose"
"archive"|"restore" "kms" bucket.kms "region" global.region). The tenant is
always the first and only one, so the Sid number is 1. */}}
{{- define "cnpg-backup-access.policy" -}}
{{- $arn := printf "arn:%s:s3:::%s" .partition .bucket }}
{{- $res := printf "%s/%s*" $arn .prefix }}
{{- $n := printf "1%s" (title .purpose) }}
{{- $vault := include "cnpg-backup-access.vaultOn" .kms }}
{{- $stmts := list }}
{{- if eq .purpose "archive" }}
{{- if $vault }}
{{- $stmts = append $stmts (dict "Sid" (printf "Put%s" $n) "Effect" "Allow" "Action" (list "s3:PutObject") "Resource" $res) }}
{{- else }}
{{- $stmts = append $stmts (dict "Sid" (printf "Put%s" $n) "Effect" "Allow" "Action" (list "s3:PutObject") "Resource" $res "Condition" (dict "StringEquals" (dict "s3:x-amz-server-side-encryption" "AES256"))) }}
{{- end }}
{{- $stmts = append $stmts (dict "Sid" (printf "Object%s" $n) "Effect" "Allow" "Action" (list "s3:AbortMultipartUpload" "s3:ListMultipartUploadParts" "s3:GetObject" "s3:PutObjectTagging") "Resource" $res) }}
{{- else }}
{{- $stmts = append $stmts (dict "Sid" (printf "Object%s" $n) "Effect" "Allow" "Action" (list "s3:GetObject") "Resource" $res) }}
{{- end }}
{{- if $vault }}
{{- $stmts = append $stmts (dict "Sid" (printf "List%s" $n) "Effect" "Allow" "Action" (list "s3:ListBucket") "Resource" $arn "Condition" (dict "StringLikeIfExists" (dict "s3:prefix" (list (printf "%s*" .prefix))))) }}
{{- $actions := ternary (list "kms:GenerateDataKey*" "kms:Decrypt") (list "kms:Decrypt") (eq .purpose "archive") }}
{{- $suffix := ternary "amazonaws.com.cn" "amazonaws.com" (eq .partition "aws-cn") }}
{{- $stmts = append $stmts (dict "Sid" (printf "Kms%s" $n) "Effect" "Allow" "Action" $actions
  "Resource" (printf "arn:%s:kms:%s:%s:key/*" .partition .region .kms.accountID)
  "Condition" (dict
    "ForAnyValue:StringEquals" (dict "kms:ResourceAliases" .kms.keyAlias)
    "StringEquals" (dict "kms:ViaService" (printf "s3.%s.%s" .region $suffix) "kms:EncryptionContext:aws:s3:arn" $arn))) }}
{{- with .kms.previousKeyAliases }}
{{- $previous := ternary $actions (list "kms:Decrypt") (eq $.kms.previousKeyAccess "write") }}
{{- $stmts = append $stmts (dict "Sid" (printf "KmsPrevious%s" $n) "Effect" "Allow" "Action" $previous
  "Resource" (printf "arn:%s:kms:%s:%s:key/*" $.partition $.region $.kms.accountID)
  "Condition" (dict
    "ForAnyValue:StringEquals" (dict "kms:ResourceAliases" .)
    "StringEquals" (dict "kms:ViaService" (printf "s3.%s.%s" $.region $suffix) "kms:EncryptionContext:aws:s3:arn" $arn))) }}
{{- end }}
{{- else }}
{{- $stmts = append $stmts (dict "Sid" (printf "List%s" $n) "Effect" "Allow" "Action" (list "s3:ListBucket") "Resource" $arn) }}
{{- end }}
{{- /* restore.monthlyCopy: the restore role also writes (and reads back) one
prefix of a second bucket, the long-kept monthly copies (chart
cnpg-monthly-copy). No delete, no retention and no bypass action. That bucket
is SSE-KMS by default with its own key, admitted by alias through S3 for this
bucket only. */}}
{{- with .copy }}
{{- $carn := printf "arn:%s:s3:::%s" $.partition .bucket }}
{{- $stmts = append $stmts (dict "Sid" "Copy1Object" "Effect" "Allow" "Action" (list "s3:PutObject" "s3:GetObject" "s3:AbortMultipartUpload" "s3:ListMultipartUploadParts" "s3:PutObjectTagging") "Resource" (printf "%s/%s*" $carn .prefix)) }}
{{- $stmts = append $stmts (dict "Sid" "Copy1List" "Effect" "Allow" "Action" (list "s3:ListBucket") "Resource" $carn "Condition" (dict "StringLikeIfExists" (dict "s3:prefix" (list (printf "%s*" .prefix))))) }}
{{- $suffix := ternary "amazonaws.com.cn" "amazonaws.com" (eq $.partition "aws-cn") }}
{{- $stmts = append $stmts (dict "Sid" "Copy1Kms" "Effect" "Allow" "Action" (list "kms:GenerateDataKey*" "kms:Decrypt")
  "Resource" (printf "arn:%s:kms:%s:%s:key/*" $.partition $.region .kms.accountID)
  "Condition" (dict
    "ForAnyValue:StringEquals" (dict "kms:ResourceAliases" .kms.keyAlias)
    "StringEquals" (dict "kms:ViaService" (printf "s3.%s.%s" $.region $suffix) "kms:EncryptionContext:aws:s3:arn" $carn))) }}
{{- end }}
{{- dict "Version" "2012-10-17" "Statement" $stmts | toJson -}}
{{- end -}}

{{/* The vault mode is on when bucket.kms names a key (either field set;
_validate.tpl refuses a half-set one). Called with bucket.kms. */}}
{{- define "cnpg-backup-access.vaultOn" -}}
{{- if and . (or .keyAlias .accountID) -}}true{{- end -}}
{{- end -}}

{{/* The trust policy: EKS Pod Identity, pinned to the source account, the
EKS cluster (aws:SourceArn) and the session tags of the role's one binding
(namespace and ServiceAccount), as cnpg-projects' backupAccess pins them.
Called with (dict "g" global "ns" namespace "sa" serviceAccount). */}}
{{- define "cnpg-backup-access.trust" -}}
{{- $g := .g }}
{{- dict "Version" "2012-10-17" "Statement" (list (dict "Effect" "Allow" "Principal" (dict "Service" "pods.eks.amazonaws.com") "Action" (list "sts:AssumeRole" "sts:TagSession") "Condition" (dict
  "StringEquals" (dict "aws:SourceAccount" $g.accountID "aws:RequestTag/kubernetes-namespace" .ns "aws:RequestTag/kubernetes-service-account" .sa)
  "ArnEquals" (dict "aws:SourceArn" (printf "arn:%s:eks:%s:%s:cluster/%s" ($g.partition | default "aws") $g.region $g.accountID $g.eksClusterName))))) | toJson -}}
{{- end -}}

{{/* metadata of an ACK object: name, namespace, common labels and
annotations. Called with (dict "root" $ "name" n "namespace" ns "annotations" a). */}}
{{- define "cnpg-backup-access.metadata" -}}
name: {{ .name }}
namespace: {{ .namespace }}
{{- with .root.Values.commonLabels }}
labels:
  {{- toYaml . | nindent 2 }}
{{- end }}
{{- with .annotations }}
annotations:
  {{- toYaml . | nindent 2 }}
{{- end }}
{{- end -}}
