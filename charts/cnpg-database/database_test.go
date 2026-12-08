// Copyright 2026 Truvity B.V.. All rights reserved.
// SPDX-License-Identifier: MIT

// Package chart_test renders the cnpg-database chart. This chart has no
// posture logic of its own (chart_test.go's territory in cnpg-cluster);
// these tests only prove the minimum-values render and that
// values.schema.json (component contract C2) rejects a bad values file
// (C3's negative-fixture requirement for a repo using Go tests instead
// of golden renders).
package chart_test

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"sigs.k8s.io/yaml"
)

func renderDatabase(t *testing.T, values map[string]any) (map[string]any, error) {
	t.Helper()

	raw, err := yaml.Marshal(values)
	require.NoError(t, err)

	file := filepath.Join(t.TempDir(), "values.yaml")
	require.NoError(t, os.WriteFile(file, raw, 0o600))

	out, err := exec.CommandContext(t.Context(), "helm", "template", "db", ".", "-f", file).CombinedOutput()
	if err != nil {
		return nil, &renderError{out: string(out)}
	}

	for _, doc := range strings.Split(string(out), "\n---") {
		var obj map[string]any
		if err := yaml.Unmarshal([]byte(doc), &obj); err != nil || obj == nil {
			continue
		}
		if obj["kind"] == "Database" {
			return obj, nil
		}
	}

	require.FailNow(t, "render produced no Database object:\n"+string(out))
	return nil, nil
}

type renderError struct{ out string }

func (e *renderError) Error() string { return e.out }

func field(obj map[string]any, path ...string) any {
	var cur any = obj
	for _, key := range path {
		m, _ := cur.(map[string]any)
		cur = m[key]
	}
	return cur
}

// TestDatabase_MinimumValues: the minimum values (clusterName, databaseName) render a Database CR owned by the default
// owner "app".
func TestDatabase_MinimumValues(t *testing.T) {
	obj, err := renderDatabase(t, map[string]any{
		"databaseName": "app",
		"clusterName":  "pg",
		"namespace":    "default",
	})
	require.NoError(t, err)

	assert.Equal(t, "pg-app", field(obj, "metadata", "name"))
	assert.Equal(t, "app", field(obj, "spec", "name"))
	assert.Equal(t, "app", field(obj, "spec", "owner"), "owner defaults to app")
	assert.Equal(t, "pg", field(obj, "spec", "cluster", "name"))
}

// TestDatabase_OwnerOverride: an explicit owner replaces the default.
func TestDatabase_OwnerOverride(t *testing.T) {
	obj, err := renderDatabase(t, map[string]any{
		"databaseName": "app",
		"clusterName":  "pg",
		"namespace":    "default",
		"owner":        "us-owner",
	})
	require.NoError(t, err)

	assert.Equal(t, "us-owner", field(obj, "spec", "owner"))
}

// TestSchema_RejectsWrongType: owner is a string in the schema; a
// number would otherwise render an owner role name Postgres rejects at
// apply time rather than at render time.
func TestSchema_RejectsWrongType(t *testing.T) {
	_, err := renderDatabase(t, map[string]any{
		"databaseName": "app",
		"clusterName":  "pg",
		"namespace":    "default",
		"owner":        123,
	})
	require.Error(t, err)
	assert.Contains(t, err.Error(), "owner")
}

// TestSchema_RejectsMissingRequired: clusterName is required by both the
// schema and the guard; the schema catches it first.
func TestSchema_RejectsMissingRequired(t *testing.T) {
	_, err := renderDatabase(t, map[string]any{
		"databaseName": "app",
		"namespace":    "default",
	})
	require.Error(t, err)
}

// renderAll renders the chart and returns every object, keyed "Kind/name".
func renderAll(t *testing.T, values map[string]any) map[string]map[string]any {
	t.Helper()

	raw, err := yaml.Marshal(values)
	require.NoError(t, err)

	file := filepath.Join(t.TempDir(), "values.yaml")
	require.NoError(t, os.WriteFile(file, raw, 0o600))

	out, err := exec.CommandContext(t.Context(), "helm", "template", "db", ".", "-f", file).CombinedOutput()
	require.NoError(t, err, string(out))

	objs := map[string]map[string]any{}
	for _, doc := range strings.Split(string(out), "\n---") {
		var obj map[string]any
		if err := yaml.Unmarshal([]byte(doc), &obj); err != nil || obj == nil {
			continue
		}
		objs[obj["kind"].(string)+"/"+field(obj, "metadata", "name").(string)] = obj
	}
	return objs
}

// TestRole_GeneratedPassword: the opt-in renders the generator, a once-only
// ExternalSecret and the DatabaseRole that reads the Secret, under exactly
// the names and labels the caller passes.
func TestRole_GeneratedPassword(t *testing.T) {
	objs := renderAll(t, map[string]any{
		"clusterName": "pg",
		"roles": []any{map[string]any{
			"name":                      "shop_app",
			"objectName":                "shop-role-shop-app",
			"labels":                    map[string]any{"app.kubernetes.io/name": "shop-infra"},
			"inherit":                   true,
			"connectionLimit":           -1,
			"databaseRoleReclaimPolicy": "retain",
			"generatedPassword":         map[string]any{"secretName": "shop-app-credentials"},
		}},
	})
	require.Len(t, objs, 3)

	role := objs["DatabaseRole/shop-role-shop-app"]
	require.NotNil(t, role)
	assert.Equal(t, "shop-app-credentials", field(role, "spec", "passwordSecret", "name"))
	assert.Equal(t, "shop-infra", field(role, "metadata", "labels", "app.kubernetes.io/name"))
	assert.EqualValues(t, -1, field(role, "spec", "connectionLimit"))

	gen := objs["Password/shop-app-credentials"]
	require.NotNil(t, gen)
	assert.Equal(t, "generators.external-secrets.io/v1alpha1", gen["apiVersion"])
	assert.EqualValues(t, 32, field(gen, "spec", "length"))
	assert.EqualValues(t, 5, field(gen, "spec", "digits"))
	assert.EqualValues(t, 0, field(gen, "spec", "symbols"), "no symbols: the password goes into a connection string")
	assert.Equal(t, "shop-infra", field(gen, "metadata", "labels", "app.kubernetes.io/name"))

	es := objs["ExternalSecret/shop-app-credentials"]
	require.NotNil(t, es)
	assert.Equal(t, "0", field(es, "spec", "refreshInterval"), "generated once: a refresh would lock out running pods")
	assert.Equal(t, "kubernetes.io/basic-auth", field(es, "spec", "target", "template", "type"))
	assert.Equal(t, "shop_app", field(es, "spec", "target", "template", "data", "username"))
	assert.Equal(t, "{{ .password }}", field(es, "spec", "target", "template", "data", "password"))
	assert.Equal(t, "shop-app-credentials", field(es, "spec", "target", "name"))
}

// TestRole_NoGeneratedPassword: without the opt-in nothing of External
// Secrets is rendered, so a cluster without its CRDs installs as before.
func TestRole_NoGeneratedPassword(t *testing.T) {
	objs := renderAll(t, map[string]any{
		"clusterName": "pg",
		"roles":       []any{map[string]any{"name": "svc_a", "passwordSecret": "svc-a-password"}},
	})
	require.Len(t, objs, 1)
	assert.NotNil(t, objs["DatabaseRole/pg-role-svc-a"])
}

func shopRole(extra map[string]any) map[string]any {
	role := map[string]any{
		"name":              "shop_app",
		"labels":            map[string]any{"app.kubernetes.io/name": "shop-infra"},
		"generatedPassword": map[string]any{"secretName": "shop-app-credentials"},
	}
	for k, v := range extra {
		role[k] = v
	}
	return role
}

// TestRole_GeneratedPasswordLabels: generatedPassword.labels replaces the
// role's labels on the Password and ExternalSecret only; unset keeps the
// role's labels (the behaviour before the option existed).
func TestRole_GeneratedPasswordLabels(t *testing.T) {
	base := renderAll(t, map[string]any{"clusterName": "pg", "roles": []any{shopRole(nil)}})

	gp := map[string]any{
		"secretName": "shop-app-credentials",
		"labels":     map[string]any{"app.kubernetes.io/name": "shop-credentials"},
	}
	got := renderAll(t, map[string]any{"clusterName": "pg", "roles": []any{shopRole(map[string]any{"generatedPassword": gp})}})

	require.Len(t, got, 3)
	assert.Equal(t, base["DatabaseRole/pg-role-shop-app"], got["DatabaseRole/pg-role-shop-app"], "DatabaseRole keeps the role labels")
	for _, key := range []string{"Password/shop-app-credentials", "ExternalSecret/shop-app-credentials"} {
		assert.Equal(t, "shop-infra", field(base[key], "metadata", "labels", "app.kubernetes.io/name"))
		assert.Equal(t, "shop-credentials", field(got[key], "metadata", "labels", "app.kubernetes.io/name"))
		assert.Equal(t, field(base[key], "spec"), field(got[key], "spec"), "only the labels differ")
	}

	// Generator labels without any role labels still render.
	noLabels := shopRole(map[string]any{"generatedPassword": gp})
	delete(noLabels, "labels")
	only := renderAll(t, map[string]any{"clusterName": "pg", "roles": []any{noLabels}})
	assert.Nil(t, field(only["DatabaseRole/pg-role-shop-app"], "metadata", "labels"))
	assert.Equal(t, "shop-credentials", field(only["Password/shop-app-credentials"], "metadata", "labels", "app.kubernetes.io/name"))
}

// TestRole_DatabaseRoleFalse: no DatabaseRole, and the Password and
// ExternalSecret are exactly the ones the default renders.
func TestRole_DatabaseRoleFalse(t *testing.T) {
	with := renderAll(t, map[string]any{"clusterName": "pg", "roles": []any{shopRole(nil)}})
	without := renderAll(t, map[string]any{"clusterName": "pg", "roles": []any{shopRole(map[string]any{"databaseRole": false})}})

	require.Len(t, without, 2)
	assert.Nil(t, without["DatabaseRole/pg-role-shop-app"])
	for _, key := range []string{"Password/shop-app-credentials", "ExternalSecret/shop-app-credentials"} {
		require.NotNil(t, without[key])
		assert.Equal(t, with[key], without[key])
	}

	explicit := renderAll(t, map[string]any{"clusterName": "pg", "roles": []any{shopRole(map[string]any{"databaseRole": true})}})
	assert.Equal(t, with, explicit, "databaseRole: true is the default")
}

// TestRole_DatabaseRoleFalseGuard: databaseRole: false needs
// generatedPassword and refuses what only configures a DatabaseRole.
func TestRole_DatabaseRoleFalseGuard(t *testing.T) {
	cases := map[string]map[string]any{
		"needs generatedPassword":  {"name": "r", "databaseRole": false},
		"refuses clientCert":       shopRole(map[string]any{"databaseRole": false, "clientCertificate": map[string]any{"enabled": true}}),
		"refuses passwordSecret":   shopRole(map[string]any{"databaseRole": false, "passwordSecret": "shop-app-credentials"}),
		"refuses objectName":       shopRole(map[string]any{"databaseRole": false, "objectName": "x"}),
		"refuses connectionLimit":  shopRole(map[string]any{"databaseRole": false, "connectionLimit": 5}),
		"refuses disablePassword":  shopRole(map[string]any{"databaseRole": false, "disablePassword": false}),
		"refuses a non-bool value": shopRole(map[string]any{"databaseRole": "no"}),
	}
	for name, role := range cases {
		t.Run(name, func(t *testing.T) {
			if role["generatedPassword"] == nil {
				delete(role, "labels")
			}
			_, err := renderDatabase(t, map[string]any{"clusterName": "pg", "databaseName": "shop", "roles": []any{role}})
			require.Error(t, err)
		})
	}
}

func renderSlot(t *testing.T, values map[string]any) ([]map[string]any, error) {
	t.Helper()

	raw, err := yaml.Marshal(values)
	require.NoError(t, err)

	file := filepath.Join(t.TempDir(), "values.yaml")
	require.NoError(t, os.WriteFile(file, raw, 0o600))

	out, err := exec.CommandContext(t.Context(), "helm", "template", "db", ".", "--namespace", "ns", "-f", file).CombinedOutput()
	if err != nil {
		return nil, &renderError{out: string(out)}
	}

	var objs []map[string]any
	for _, doc := range strings.Split(string(out), "\n---") {
		var obj map[string]any
		if err := yaml.Unmarshal([]byte(doc), &obj); err == nil && obj != nil {
			objs = append(objs, obj)
		}
	}

	return objs, nil
}

func byKind(objs []map[string]any, kind string) []map[string]any {
	var out []map[string]any
	for _, o := range objs {
		if o["kind"] == kind {
			out = append(out, o)
		}
	}

	return out
}

// TestSlot_Locale: slot.locale renders the Database's locale on template0
// (CREATE DATABASE needs template0 for a locale other than template1's), and
// unset renders neither, so every other slot is unchanged. A value that is
// not a locale name is refused.
func TestSlot_Locale(t *testing.T) {
	slot := func(locale string) map[string]any {
		s := map[string]any{"component": "wallet", "lane": "primary"}
		if locale != "" {
			s["locale"] = locale
		}

		return map[string]any{"clusterName": "primary-pg", "slot": s}
	}

	objs, err := renderSlot(t, slot("en_US.UTF-8"))
	require.NoError(t, err)

	dbs := byKind(objs, "Database")
	require.Len(t, dbs, 1)
	assert.Equal(t, "en_US.UTF-8", field(dbs[0], "spec", "locale"))
	assert.Equal(t, "template0", field(dbs[0], "spec", "template"))

	objs, err = renderSlot(t, slot(""))
	require.NoError(t, err)

	dbs = byKind(objs, "Database")
	require.Len(t, dbs, 1)
	assert.Nil(t, field(dbs[0], "spec", "locale"))
	assert.Nil(t, field(dbs[0], "spec", "template"))

	_, err = renderSlot(t, slot("en US;DROP"))
	require.Error(t, err)
}

// TestSlot_DerivesEveryName: a platform database release names the database,
// both roles and their credentials from the component and the lane alone.
func TestSlot_DerivesEveryName(t *testing.T) {
	objs, err := renderSlot(t, map[string]any{
		"clusterName":   "primary-pg",
		"slot":          map[string]any{"component": "keycloak", "lane": "primary"},
		"reclaimPolicy": "retain",
	})
	require.NoError(t, err)

	dbs := byKind(objs, "Database")
	require.Len(t, dbs, 1)
	assert.Equal(t, "primary-pg-keycloak-primary", field(dbs[0], "metadata", "name"))
	assert.Equal(t, "keycloak_primary", field(dbs[0], "spec", "name"))
	assert.Equal(t, "keycloak_primary_owner", field(dbs[0], "spec", "owner"))
	assert.Equal(t, "retain", field(dbs[0], "spec", "databaseReclaimPolicy"))

	roles := byKind(objs, "DatabaseRole")
	require.Len(t, roles, 2)
	names := []any{field(roles[0], "spec", "name"), field(roles[1], "spec", "name")}
	assert.ElementsMatch(t, []any{"keycloak_primary_owner", "keycloak_primary_app"}, names)
	for _, r := range roles {
		assert.Equal(t, "retain", field(r, "spec", "databaseRoleReclaimPolicy"))
		assert.Nil(t, field(r, "spec", "inRoles"), "no role is a member of anything, pg_* least of all")
	}

	certs := byKind(objs, "Certificate")
	require.Len(t, certs, 2, "certificate auth by default")
	secrets := []any{field(certs[0], "spec", "secretName"), field(certs[1], "spec", "secretName")}
	assert.ElementsMatch(t, []any{"primary-pg-role-keycloak-primary-owner", "primary-pg-role-keycloak-primary-app"}, secrets)
}

// TestSlot_EphemeralDelete: an ephemeral lane's names take "-" as "_", and
// reclaimPolicy delete reaches the Database and both roles.
func TestSlot_EphemeralDelete(t *testing.T) {
	objs, err := renderSlot(t, map[string]any{
		"clusterName":   "test-pg",
		"slot":          map[string]any{"component": "url-shortener", "lane": "ci-4711", "auth": "password"},
		"reclaimPolicy": "delete",
	})
	require.NoError(t, err)

	dbs := byKind(objs, "Database")
	require.Len(t, dbs, 1)
	assert.Equal(t, "url_shortener_ci_4711", field(dbs[0], "spec", "name"))
	assert.Equal(t, "delete", field(dbs[0], "spec", "databaseReclaimPolicy"))
	for _, r := range byKind(objs, "DatabaseRole") {
		assert.Equal(t, "delete", field(r, "spec", "databaseRoleReclaimPolicy"))
	}
	assert.Len(t, byKind(objs, "ExternalSecret"), 2, "password auth generates one basic-auth Secret per role")
	assert.Empty(t, byKind(objs, "Certificate"))
}

// TestSlot_Refusals: a name over 63 characters is refused, never cut, and
// the slot excludes a hand-set database name.
func TestSlot_Refusals(t *testing.T) {
	for name, values := range map[string]map[string]any{
		"too long": {"clusterName": "test-pg", "slot": map[string]any{"component": "a-very-long-component-name-for-testing-xy", "lane": "ci-1234567890123"}},
		"no lane":  {"clusterName": "test-pg", "slot": map[string]any{"component": "keycloak"}},
		"upper":    {"clusterName": "test-pg", "slot": map[string]any{"component": "keycloak", "lane": "Primary"}},
		"both":     {"clusterName": "test-pg", "slot": map[string]any{"component": "keycloak", "lane": "primary"}, "databaseName": "x"},
		"auth":     {"clusterName": "test-pg", "slot": map[string]any{"component": "keycloak", "lane": "primary", "auth": "none"}},
		"grants":   {"clusterName": "test-pg", "databaseName": "x", "grants": map[string]any{"enabled": true}},
	} {
		t.Run(name, func(t *testing.T) {
			_, err := renderSlot(t, values)
			assert.Error(t, err)
		})
	}
}

// TestGrants_Job: the grants Job runs as the slot's owner, verifies the
// server, and lets connect only the release's login roles plus extraConnect.
func TestGrants_Job(t *testing.T) {
	for _, auth := range []string{"certificate", "password"} {
		t.Run(auth, func(t *testing.T) {
			objs, err := renderSlot(t, map[string]any{
				"clusterName": "primary-pg",
				"slot":        map[string]any{"component": "haven", "lane": "primary", "auth": auth},
				"grants":      map[string]any{"enabled": true, "extraConnect": []any{"sso_admin"}},
			})
			require.NoError(t, err)

			jobs := byKind(objs, "Job")
			require.Len(t, jobs, 1)
			raw, err := yaml.Marshal(jobs[0])
			require.NoError(t, err)
			job := string(raw)

			assert.Contains(t, job, "post-install,post-upgrade")
			assert.Contains(t, job, "--database=haven_primary")
			assert.Contains(t, job, "--connect=haven_primary_owner")
			assert.Contains(t, job, "--connect=haven_primary_app")
			assert.Contains(t, job, "--connect=sso_admin")
			assert.Contains(t, job, "value: haven_primary_owner", "it runs as the owner")
			assert.Contains(t, job, "value: verify-full")
			assert.Contains(t, job, "primary-pg-rw.ns.svc.cluster.local")
			assert.Contains(t, job, "primary-pg-server-ca")
			assert.Contains(t, job, "automountServiceAccountToken: false")
			if auth == "password" {
				assert.Contains(t, job, "PGPASSWORD")
			} else {
				assert.Contains(t, job, "PGSSLCERT")
				assert.NotContains(t, job, "PGPASSWORD")
			}
		})
	}
}

// TestGrants_NetworkPolicy: the Job gets egress to its cluster's instances
// and to DNS only; dnsTo narrows DNS; enabled false drops the policy.
func TestGrants_NetworkPolicy(t *testing.T) {
	base := map[string]any{
		"clusterName": "primary-pg",
		"slot":        map[string]any{"component": "haven", "lane": "primary"},
	}

	objs, err := renderSlot(t, merged(base, map[string]any{"grants": map[string]any{"enabled": true}}))
	require.NoError(t, err)
	nps := byKind(objs, "NetworkPolicy")
	require.Len(t, nps, 1)
	raw, err := yaml.Marshal(nps[0])
	require.NoError(t, err)
	np := string(raw)
	assert.Contains(t, np, "cnpg.io/cluster: primary-pg")
	assert.Contains(t, np, "app.kubernetes.io/name: cnpg-database-grants")
	assert.Contains(t, np, "port: 5432")
	assert.Contains(t, np, "port: 53")
	assert.NotContains(t, np, "helm.sh/hook", "a plain resource, present before the post-install Job")

	objs, err = renderSlot(t, merged(base, map[string]any{"grants": map[string]any{
		"enabled":       true,
		"networkPolicy": map[string]any{"dnsTo": []any{map[string]any{"ipBlock": map[string]any{"cidr": "192.0.2.0/24"}}}},
	}}))
	require.NoError(t, err)
	raw, err = yaml.Marshal(byKind(objs, "NetworkPolicy")[0])
	require.NoError(t, err)
	assert.Contains(t, string(raw), "cidr: 192.0.2.0/24")

	objs, err = renderSlot(t, merged(base, map[string]any{"grants": map[string]any{
		"enabled": true, "networkPolicy": map[string]any{"enabled": false},
	}}))
	require.NoError(t, err)
	assert.Empty(t, byKind(objs, "NetworkPolicy"))
}

// TestGrants_ServiceAccount: unset leaves the Job on the namespace default
// (no serviceAccountName, no ServiceAccount object); create renders a
// token-less ServiceAccount named <stem>-grants (or name) and runs the Job as
// it; a name alone uses that existing ServiceAccount and renders none.
func TestGrants_ServiceAccount(t *testing.T) {
	base := map[string]any{
		"clusterName": "primary-pg",
		"slot":        map[string]any{"component": "haven", "lane": "primary"},
	}

	jobSA := func(objs []map[string]any) any {
		jobs := byKind(objs, "Job")
		require.Len(t, jobs, 1)
		spec := jobs[0]["spec"].(map[string]any)["template"].(map[string]any)["spec"].(map[string]any)

		return spec["serviceAccountName"]
	}

	objs, err := renderSlot(t, merged(base, map[string]any{"grants": map[string]any{"enabled": true}}))
	require.NoError(t, err)
	assert.Nil(t, jobSA(objs), "unset: the namespace default, as before")
	assert.Empty(t, byKind(objs, "ServiceAccount"))

	objs, err = renderSlot(t, merged(base, map[string]any{"grants": map[string]any{
		"enabled": true, "serviceAccount": map[string]any{"create": true},
	}}))
	require.NoError(t, err)
	assert.Equal(t, "primary-pg-haven-primary-grants", jobSA(objs))
	sas := byKind(objs, "ServiceAccount")
	require.Len(t, sas, 1)
	assert.Equal(t, "primary-pg-haven-primary-grants", sas[0]["metadata"].(map[string]any)["name"])
	assert.Equal(t, false, sas[0]["automountServiceAccountToken"])
	assert.NotContains(t, sas[0]["metadata"], "annotations", "a plain resource, present before the post-install Job")

	objs, err = renderSlot(t, merged(base, map[string]any{"grants": map[string]any{
		"enabled": true, "serviceAccount": map[string]any{"create": true, "name": "db-grants"},
	}}))
	require.NoError(t, err)
	assert.Equal(t, "db-grants", jobSA(objs))
	assert.Equal(t, "db-grants", byKind(objs, "ServiceAccount")[0]["metadata"].(map[string]any)["name"])

	objs, err = renderSlot(t, merged(base, map[string]any{"grants": map[string]any{
		"enabled": true, "serviceAccount": map[string]any{"name": "existing"},
	}}))
	require.NoError(t, err)
	assert.Equal(t, "existing", jobSA(objs))
	assert.Empty(t, byKind(objs, "ServiceAccount"), "a name alone renders no ServiceAccount")

	_, err = renderSlot(t, merged(base, map[string]any{"grants": map[string]any{
		"enabled": true, "serviceAccount": map[string]any{"name": "Not_Valid"},
	}}))
	require.Error(t, err, "the schema refuses a name that is not a DNS label")
}

// TestGrants_NameOver63: the grants Job and NetworkPolicy share the name
// <stem>-grants; at 63 characters it renders, at 64 the render is refused.
func TestGrants_NameOver63(t *testing.T) {
	// "primary-pg-" (11) + component + "-" + lane + "-grants" (7).
	slot := func(component string) map[string]any {
		return map[string]any{
			"clusterName": "primary-pg",
			"slot":        map[string]any{"component": component, "lane": "primary"},
			"grants":      map[string]any{"enabled": true},
		}
	}
	// 11 + c + 1 + 7 + 7 = 63 when c = 37.
	fits := "a" + strings.Repeat("b", 36)
	objs, err := renderSlot(t, slot(fits))
	require.NoError(t, err)
	require.Len(t, byKind(objs, "Job"), 1)
	assert.Len(t, byKind(objs, "Job")[0]["metadata"].(map[string]any)["name"], 63)

	_, err = renderSlot(t, slot(fits+"c"))
	require.Error(t, err)
	assert.Contains(t, err.Error(), "over 63")
}

func merged(a, b map[string]any) map[string]any {
	out := map[string]any{}
	for k, v := range a {
		out[k] = v
	}
	for k, v := range b {
		out[k] = v
	}

	return out
}

// TestReclaimPolicy_Default: reclaimPolicy fills the roles that set none and
// leaves a role's own value alone; unset, nothing changes.
func TestReclaimPolicy_Default(t *testing.T) {
	objs, err := renderSlot(t, map[string]any{
		"clusterName":   "pg",
		"databaseName":  "app",
		"reclaimPolicy": "delete",
		"roles": []any{
			map[string]any{"name": "a"},
			map[string]any{"name": "b", "databaseRoleReclaimPolicy": "retain"},
		},
	})
	require.NoError(t, err)

	got := map[any]any{}
	for _, r := range byKind(objs, "DatabaseRole") {
		got[field(r, "spec", "name")] = field(r, "spec", "databaseRoleReclaimPolicy")
	}
	assert.Equal(t, map[any]any{"a": "delete", "b": "retain"}, got)

	objs, err = renderSlot(t, map[string]any{"clusterName": "pg", "databaseName": "app"})
	require.NoError(t, err)
	assert.Nil(t, field(byKind(objs, "Database")[0], "spec", "databaseReclaimPolicy"), "unset reclaimPolicy renders nothing")
}

// TestClientCertificate_EncodingFollowsDER: asking for DER output makes the
// role keys PKCS#8 (pgjdbc reads only PKCS#8 DER; a SEC1 key.der fails with
// "overrun"); an explicit encoding wins; without DER nothing changes.
func TestClientCertificate_EncodingFollowsDER(t *testing.T) {
	encodings := func(values map[string]any) []any {
		t.Helper()

		objs, err := renderSlot(t, values)
		require.NoError(t, err)

		var out []any
		for _, c := range byKind(objs, "Certificate") {
			pk := c["spec"].(map[string]any)["privateKey"].(map[string]any)
			out = append(out, pk["encoding"])
		}

		require.NotEmpty(t, out)

		return out
	}
	slot := map[string]any{"component": "wallet", "lane": "primary"}

	for _, e := range encodings(map[string]any{"clusterName": "primary-pg", "slot": slot}) {
		assert.Nil(t, e, "without DER the encoding stays cert-manager's default")
	}

	for _, e := range encodings(map[string]any{"clusterName": "primary-pg", "slot": slot,
		"clientCertificate": map[string]any{"additionalOutputFormats": []any{"DER"}}}) {
		assert.Equal(t, "PKCS8", e)
	}

	for _, e := range encodings(map[string]any{"clusterName": "primary-pg", "slot": slot,
		"clientCertificate": map[string]any{"additionalOutputFormats": []any{"DER"}, "encoding": "PKCS1"}}) {
		assert.Equal(t, "PKCS1", e, "an explicit encoding wins")
	}
}
