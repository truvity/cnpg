package backupstore_test

import (
	"strings"
	"testing"

	"github.com/truvity/cnpg/v2/pkg/aws/backupstore"
)

const (
	vaultAccount = "111111111111"
	vaultAlias   = "alias/vault/prod/example-pg"
	vaultBucket  = "arn:aws:s3:::example-vault-backup"
)

func vaultKey() *backupstore.VaultKey {
	return &backupstore.VaultKey{Alias: vaultAlias, AccountID: vaultAccount, Region: "eu-west-1"}
}

func vaultPolicy(t *testing.T, tenants ...backupstore.Tenant) string {
	t.Helper()

	doc, err := backupstore.TenantRolePolicy(backupstore.TenantRolePolicyArgs{
		BucketARN: vaultBucket, VaultKey: vaultKey(), Tenants: tenants,
	})
	if err != nil {
		t.Fatal(err)
	}

	return doc
}

// The archive role of a vault bucket: no encryption condition on the put (the
// bucket's default SSE-KMS key applies), a prefix-limited list that admits a
// HeadBucket (IfExists), and the vault key by alias, through S3, for this
// bucket only.
func TestVaultKeyArchivePolicy(t *testing.T) {
	got := vaultPolicy(t, backupstore.Tenant{RoleARN: role("pg-archive"), Prefix: "ns/pg/", Purpose: backupstore.PurposeArchive})

	want := `{"Statement":[` +
		`{"Action":["s3:PutObject"],"Effect":"Allow","Resource":"arn:aws:s3:::example-vault-backup/ns/pg/*","Sid":"Put1Archive"},` +
		`{"Action":["s3:AbortMultipartUpload","s3:ListMultipartUploadParts","s3:GetObject","s3:PutObjectTagging"],"Effect":"Allow","Resource":"arn:aws:s3:::example-vault-backup/ns/pg/*","Sid":"Object1Archive"},` +
		`{"Action":["s3:ListBucket"],"Condition":{"StringLikeIfExists":{"s3:prefix":["ns/pg/*"]}},"Effect":"Allow","Resource":"arn:aws:s3:::example-vault-backup","Sid":"List1Archive"},` +
		`{"Action":["kms:GenerateDataKey*","kms:Decrypt"],"Condition":{"ForAnyValue:StringEquals":{"kms:ResourceAliases":"alias/vault/prod/example-pg"},` +
		`"StringEquals":{"kms:EncryptionContext:aws:s3:arn":"arn:aws:s3:::example-vault-backup","kms:ViaService":"s3.eu-west-1.amazonaws.com"}},` +
		`"Effect":"Allow","Resource":"arn:aws:kms:eu-west-1:111111111111:key/*","Sid":"Kms1Archive"}` +
		`],"Version":"2012-10-17"}`

	if got != want {
		t.Errorf("archive policy\n got %s\nwant %s", got, want)
	}
}

func TestVaultKeyRestorePolicy(t *testing.T) {
	got := vaultPolicy(t, backupstore.Tenant{RoleARN: role("pg-restore"), Prefix: "ns/pg/", Purpose: backupstore.PurposeRestore})

	want := `{"Statement":[` +
		`{"Action":["s3:GetObject"],"Effect":"Allow","Resource":"arn:aws:s3:::example-vault-backup/ns/pg/*","Sid":"Object1Restore"},` +
		`{"Action":["s3:ListBucket"],"Condition":{"StringLikeIfExists":{"s3:prefix":["ns/pg/*"]}},"Effect":"Allow","Resource":"arn:aws:s3:::example-vault-backup","Sid":"List1Restore"},` +
		`{"Action":["kms:Decrypt"],"Condition":{"ForAnyValue:StringEquals":{"kms:ResourceAliases":"alias/vault/prod/example-pg"},` +
		`"StringEquals":{"kms:EncryptionContext:aws:s3:arn":"arn:aws:s3:::example-vault-backup","kms:ViaService":"s3.eu-west-1.amazonaws.com"}},` +
		`"Effect":"Allow","Resource":"arn:aws:kms:eu-west-1:111111111111:key/*","Sid":"Kms1Restore"}` +
		`],"Version":"2012-10-17"}`

	if got != want {
		t.Errorf("restore policy\n got %s\nwant %s", got, want)
	}

	for _, w := range []string{"s3:PutObject", "kms:GenerateDataKey", "Delete", "x-amz-server-side-encryption", "kms:DescribeKey"} {
		if strings.Contains(got, w) {
			t.Errorf("restore policy holds %s", w)
		}
	}
}

// One role with two tenants: one Kms statement per tenant, numbered like the
// tenant's other statements, with that tenant's actions.
func TestVaultKeyOneRoleTwoTenants(t *testing.T) {
	got := vaultPolicy(t,
		backupstore.Tenant{RoleARN: role("pg"), Prefix: "a/pg/", Purpose: backupstore.PurposeArchive},
		backupstore.Tenant{RoleARN: role("pg"), Prefix: "b/old/", Purpose: backupstore.PurposeRestore},
	)

	for _, w := range []string{`"Sid":"Kms1Archive"`, `"Sid":"Kms2Restore"`, `"s3:prefix":["b/old/*"]`} {
		if !strings.Contains(got, w) {
			t.Errorf("policy lacks %s: %s", w, got)
		}
	}

	if strings.Contains(got, "UseBackupKey") {
		t.Error("the same-account key statement is in a vault policy")
	}
}

func TestVaultKeyPartitionSuffix(t *testing.T) {
	doc, err := backupstore.TenantRolePolicy(backupstore.TenantRolePolicyArgs{
		BucketARN: "arn:aws-cn:s3:::example-vault-backup",
		VaultKey:  &backupstore.VaultKey{Alias: vaultAlias, AccountID: vaultAccount, Region: "cn-north-1"},
		Tenants:   []backupstore.Tenant{{RoleARN: role("pg"), Prefix: "ns/pg/", Purpose: backupstore.PurposeRestore}},
	})
	if err != nil {
		t.Fatal(err)
	}

	for _, w := range []string{`"arn:aws-cn:kms:cn-north-1:111111111111:key/*"`, `"s3.cn-north-1.amazonaws.com.cn"`} {
		if !strings.Contains(doc, w) {
			t.Errorf("policy lacks %s: %s", w, doc)
		}
	}
}

func TestVaultKeyRefuses(t *testing.T) {
	tenant := backupstore.Tenant{RoleARN: role("pg"), Prefix: "ns/pg/", Purpose: backupstore.PurposeArchive}

	for _, tc := range []struct {
		name string
		args backupstore.TenantRolePolicyArgs
		want []string
	}{
		{"bad key", backupstore.TenantRolePolicyArgs{
			BucketARN: vaultBucket, Tenants: []backupstore.Tenant{tenant},
			VaultKey: &backupstore.VaultKey{Alias: "vault/prod/pg", AccountID: "1234"},
		}, []string{"VaultKey.Alias", "VaultKey.AccountID", "VaultKey.Region"}},
		{"AWS-managed alias", backupstore.TenantRolePolicyArgs{
			BucketARN: vaultBucket, Tenants: []backupstore.Tenant{tenant},
			VaultKey: &backupstore.VaultKey{Alias: "alias/aws/s3", AccountID: vaultAccount, Region: "eu-west-1"},
		}, []string{"AWS-managed"}},
		{"SSE-S3", backupstore.TenantRolePolicyArgs{
			BucketARN: vaultBucket, Tenants: []backupstore.Tenant{tenant}, VaultKey: vaultKey(),
			Encryption: backupstore.EncryptionSSES3,
		}, []string{"VaultKey needs Encryption"}},
		{"both keys", backupstore.TenantRolePolicyArgs{
			BucketARN: vaultBucket, Tenants: []backupstore.Tenant{tenant}, VaultKey: vaultKey(), KMSKeyARN: "<key-arn>",
		}, []string{"both set"}},
		{"single project", backupstore.TenantRolePolicyArgs{
			BucketARN: vaultBucket, Tenants: []backupstore.Tenant{tenant}, VaultKey: vaultKey(), SingleProject: true,
		}, []string{"SingleProject"}},
		{"bucket ARN", backupstore.TenantRolePolicyArgs{
			BucketARN: "arn:aws:s3:::b/key", Tenants: []backupstore.Tenant{tenant}, VaultKey: vaultKey(),
		}, []string{"BucketARN"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, err := backupstore.TenantRolePolicy(tc.args)
			if err == nil {
				t.Fatal("accepted")
			}

			for _, w := range tc.want {
				if !strings.Contains(err.Error(), w) {
					t.Errorf("error lacks %q: %v", w, err)
				}
			}
		})
	}
}
