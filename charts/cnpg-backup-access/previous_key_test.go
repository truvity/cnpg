package chart_test

import (
	"fmt"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/truvity/cnpg/v2/pkg/aws/backupstore"
)

const previousAlias = "alias/vault/prod/example-old"

// TestPreviousKeyAliasesAllowDecryptOnly: with previousKeyAliases every Role
// may decrypt with the older keys, and nothing more; the policy stays equal
// to TenantRolePolicy.
func TestPreviousKeyAliasesAllowDecryptOnly(t *testing.T) {
	objs := render(t, `
global: {accountID: "`+account+`", eksClusterName: example-eks, region: eu-west-1, rolePrefix: example}
bucket: {name: `+bucket+`, kms: {keyAlias: `+vaultAlias+`, accountID: "`+vaultAccount+`", previousKeyAliases: [`+previousAlias+`]}}
clusters:
  - {name: app-pg, namespace: app}
`)

	seen := 0

	for _, o := range objs {
		if o["kind"] != "Role" {
			continue
		}

		purpose := backupstore.PurposeArchive
		if strings.HasSuffix(name(o), "-restore") {
			purpose = backupstore.PurposeRestore
		}

		expected, err := backupstore.TenantRolePolicy(backupstore.TenantRolePolicyArgs{
			BucketARN: "arn:aws:s3:::" + bucket,
			VaultKey: &backupstore.VaultKey{
				Alias: vaultAlias, AccountID: vaultAccount, Region: "eu-west-1",
				PreviousAliases: []string{previousAlias},
			},
			Tenants: []backupstore.Tenant{{
				RoleARN: fmt.Sprintf("arn:aws:iam::%s:role/%s", account, name(o)),
				Prefix:  "app/app-pg/", Purpose: purpose,
			}},
		})
		require.NoError(t, err)

		got, ok := spec(o)["inlinePolicies"].(map[string]any)["cnpg-backup-"+string(purpose)].(string)
		require.True(t, ok)
		assert.Equal(t, expected, got, name(o))

		_, previous, found := strings.Cut(got, `"Sid":"KmsPrevious1`)
		require.True(t, found, name(o))
		assert.NotContains(t, previous, "kms:GenerateDataKey")
		assert.Contains(t, got, `"kms:ResourceAliases":["`+previousAlias+`"]`)

		seen++
	}

	assert.Equal(t, 2, seen)
}
