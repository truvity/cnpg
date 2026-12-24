package chart_test

import (
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/truvity/cnpg/v2/pkg/aws/backupstore"
)

const previousAlias = "alias/vault/prod/example-old"

// TestPreviousKeyAccess: with previousKeyAliases, "write" gives every Role on
// the older keys what it has on the current one and "decrypt" only decrypt;
// the policy stays equal to TenantRolePolicy.
func TestPreviousKeyAccess(t *testing.T) {
	for access, archiveActions := range map[backupstore.PreviousKeyAccess][]string{
		backupstore.PreviousKeyWrite:   {"kms:GenerateDataKey*", "kms:Decrypt"},
		backupstore.PreviousKeyDecrypt: {"kms:Decrypt"},
	} {
		t.Run(string(access), func(t *testing.T) {
			objs := render(t, `
global: {accountID: "`+account+`", eksClusterName: example-eks, region: eu-west-1, rolePrefix: example}
bucket: {name: `+bucket+`, kms: {keyAlias: `+vaultAlias+`, accountID: "`+vaultAccount+`", previousKeyAliases: [`+previousAlias+`], previousKeyAccess: `+string(access)+`}}
clusters:
  - {name: app-pg, namespace: app}
`)

			seen := 0

			for _, o := range objs {
				if o["kind"] != "Role" {
					continue
				}

				purpose, actions := backupstore.PurposeArchive, archiveActions
				if strings.HasSuffix(name(o), "-restore") {
					purpose, actions = backupstore.PurposeRestore, []string{"kms:Decrypt"}
				}

				expected, err := backupstore.TenantRolePolicy(backupstore.TenantRolePolicyArgs{
					BucketARN: "arn:aws:s3:::" + bucket,
					VaultKey: &backupstore.VaultKey{
						Alias: vaultAlias, AccountID: vaultAccount, Region: "eu-west-1",
						PreviousAliases: []string{previousAlias}, PreviousAccess: access,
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

				var doc struct {
					Statement []struct {
						Sid    string
						Action any
					}
				}
				require.NoError(t, json.Unmarshal([]byte(got), &doc))

				found := false

				for _, st := range doc.Statement {
					if !strings.HasPrefix(st.Sid, "KmsPrevious") {
						continue
					}

					found = true

					assert.ElementsMatch(t, actions, anyStrings(st.Action), name(o))
				}

				assert.True(t, found, name(o))
				assert.Contains(t, got, `"kms:ResourceAliases":["`+previousAlias+`"]`)

				seen++
			}

			assert.Equal(t, 2, seen)
		})
	}
}

// anyStrings is an IAM Action, a string or a list of strings, as a sorted list.
func anyStrings(v any) []string {
	if s, ok := v.(string); ok {
		return []string{s}
	}

	var out []string

	list, _ := v.([]any)
	for _, i := range list {
		s, _ := i.(string)
		out = append(out, s)
	}

	slices.Sort(out)

	return out
}

// TestPreviousKeyAccessIsRequired: the library refuses aliases without the
// access, the access without aliases, and any other value.
func TestPreviousKeyAccessIsRequired(t *testing.T) {
	for what, key := range map[string]backupstore.VaultKey{
		"aliases without access": {PreviousAliases: []string{previousAlias}},
		"access without aliases": {PreviousAccess: backupstore.PreviousKeyWrite},
		"unknown access":         {PreviousAliases: []string{previousAlias}, PreviousAccess: "full"},
	} {
		key.Alias, key.AccountID, key.Region = vaultAlias, vaultAccount, "eu-west-1"

		_, err := backupstore.TenantRolePolicy(backupstore.TenantRolePolicyArgs{
			BucketARN: "arn:aws:s3:::" + bucket, VaultKey: &key,
			Tenants: []backupstore.Tenant{{
				RoleARN: "arn:aws:iam::" + account + ":role/x", Prefix: "app/app-pg/", Purpose: backupstore.PurposeArchive,
			}},
		})
		assert.ErrorContains(t, err, "PreviousAccess", what)
	}
}
