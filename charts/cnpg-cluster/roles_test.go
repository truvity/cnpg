// Copyright 2026 Truvity B.V.. All rights reserved.
// SPDX-License-Identifier: MIT

package chart_test

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"sigs.k8s.io/yaml"
)

func TestRoles_PeopleRolesHaveNoCredential(t *testing.T) {
	docs, err := renderDocs(t, map[string]any{
		"clusterName": "pg",
		"profile":     "devel",
		"namespace":   "ns",
		"roles": []any{
			map[string]any{"name": "people_read_all", "auth": "none", "inRoles": []any{"pg_read_all_data"}},
			map[string]any{"name": "people_grp", "auth": "none", "login": false},
		},
		"people": []any{map[string]any{"email": "ada@example.com", "role": "people_read_all"}},
	})
	require.NoError(t, err)

	byName := map[string]map[string]any{}
	for _, d := range docs["DatabaseRole"] {
		byName[d["metadata"].(map[string]any)["name"].(string)] = d["spec"].(map[string]any)
	}

	require.Contains(t, byName, "pg-people-read-all")
	assert.Equal(t, "people_read_all", byName["pg-people-read-all"]["name"])
	assert.Equal(t, true, byName["pg-people-read-all"]["login"])
	assert.NotContains(t, byName["pg-people-read-all"], "passwordSecret")
	assert.NotContains(t, byName["pg-people-read-all"], "clientCertificate")
	assert.Equal(t, []any{"pg_read_all_data"}, byName["pg-people-read-all"]["inRoles"])

	require.Contains(t, byName, "pg-people-grp")
	assert.Equal(t, false, byName["pg-people-grp"]["login"])
}

func TestRoles_PeopleProjectConvention(t *testing.T) {
	docs, err := renderDocs(t, map[string]any{
		"clusterName":   "dms-pg",
		"profile":       "devel",
		"namespace":     "dms",
		"peopleProject": "dms",
		"bootstrap":     map[string]any{"initdb": map[string]any{"database": "dms", "owner": "dms"}},
	})
	require.NoError(t, err)

	got := map[string]map[string]any{}
	for _, d := range docs["DatabaseRole"] {
		spec := d["spec"].(map[string]any)
		got[spec["name"].(string)] = spec
	}

	for _, n := range []string{"dms_admin", "dms_observer", "dms_read"} {
		require.Contains(t, got, n)
		assert.Equal(t, true, got[n]["login"], n)
		assert.NotContains(t, got[n], "passwordSecret")
	}

	// The ddl level is gone: no object for it (v2.18.2).
	assert.NotContains(t, got, "dms_ddl")
	assert.Equal(t, "present", got["dms_read"]["ensure"])

	assert.Equal(t, []any{"dms"}, got["dms_admin"]["inRoles"])
	assert.Equal(t, []any{"pg_read_all_data"}, got["dms_read"]["inRoles"])

	pg := docs["Cluster"][0]["spec"].(map[string]any)["postgresql"].(map[string]any)
	hba := pg["pg_hba"].([]any)
	people := "hostssl all dms_admin,dms_observer,dms_read all cert clientname=DN map=people"
	assert.Contains(t, hba, people)
	assert.Less(t, indexOf(hba, people), indexOf(hba, "hostssl all all all cert"))
	// Both DN orders (PostgreSQL 18 prints CN first, 17 OU first).
	assert.Equal(t, []any{
		`people "/^CN=[^,\\]+,OU=(dms_admin|dms_observer|dms_read)$" \1`,
		`people "/^OU=(dms_admin|dms_observer|dms_read),CN=[^,\\]+$" \1`,
	}, pg["pg_ident"])
}

// The incident of 2.17.0: the people line used a regex that matched dms_app
// and sat before the caller's own line. It must name only the three roles and
// come after the caller's beforeCatchAll lines.
func TestRoles_PeopleLineNamesThreeRolesAfterCallerLines(t *testing.T) {
	docs, err := renderDocs(t, map[string]any{
		"clusterName":   "dms-pg",
		"profile":       "devel",
		"namespace":     "dms",
		"peopleProject": "dms",
		"bootstrap":     map[string]any{"initdb": map[string]any{"database": "dms", "owner": "dms"}},
		"postgresql":    map[string]any{"pgHba": map[string]any{"beforeCatchAll": []any{"hostssl all dms_app all scram-sha-256"}}},
	})
	require.NoError(t, err)
	hba := docs["Cluster"][0]["spec"].(map[string]any)["postgresql"].(map[string]any)["pg_hba"].([]any)
	people := "hostssl all dms_admin,dms_observer,dms_read all cert clientname=DN map=people"
	assert.Equal(t, []any{
		"hostssl all dms all scram-sha-256",
		"hostssl all dms_app all scram-sha-256",
		people,
		"hostssl all all all cert",
	}, hba)
	for _, l := range hba {
		assert.NotContains(t, l, "/^")
	}
}

func TestRoles_PeopleProjectRefusesCollidingRole(t *testing.T) {
	base := func() map[string]any {
		return map[string]any{
			"clusterName":   "dms-pg",
			"profile":       "devel",
			"namespace":     "dms",
			"peopleProject": "dms",
			"bootstrap":     map[string]any{"initdb": map[string]any{"database": "dms", "owner": "dms"}},
		}
	}
	v := base()
	v["roles"] = []any{map[string]any{"name": "dms-read", "auth": "cert"}}
	_, err := renderDocs(t, v)
	require.ErrorContains(t, err, "dms_read")

	v = base()
	v["postgresql"] = map[string]any{"pgHba": map[string]any{"beforeCatchAll": []any{"hostssl all dms_observer all scram-sha-256"}}}
	_, err = renderDocs(t, v)
	require.ErrorContains(t, err, "dms_observer")

	v = base()
	v["bootstrap"] = map[string]any{"initdb": map[string]any{"database": "dms", "owner": "dms_admin"}}
	_, err = renderDocs(t, v)
	require.ErrorContains(t, err, "dms_admin")
}

func indexOf(l []any, v string) int {
	for i, x := range l {
		if x == v {
			return i
		}
	}

	return -1
}

// TestRoles_PeopleOwners: in a cluster several databases share, the people
// admin role is a member of every database owner, and every people role
// carries the label a platform's admission policy may exempt.
func TestRoles_PeopleOwners(t *testing.T) {
	docs, err := renderDocs(t, map[string]any{
		"clusterName":   "primary-pg",
		"profile":       "devel",
		"namespace":     "shared-sso-csb",
		"peopleProject": "shared_sso_csb", // per namespace: <vendor>_<project>_<customer>
		"peopleOwners":  []any{"keycloak_primary_owner", "haven_primary_owner"},
		"bootstrap":     map[string]any{"initdb": map[string]any{"database": "placeholder", "owner": "placeholder"}},
	})
	require.NoError(t, err)

	got := map[string]map[string]any{}
	labels := map[string]any{}
	for _, d := range docs["DatabaseRole"] {
		spec := d["spec"].(map[string]any)
		got[spec["name"].(string)] = spec
		if l, ok := d["metadata"].(map[string]any)["labels"].(map[string]any); ok {
			labels[spec["name"].(string)] = l["cnpg-cluster/people"]
		}
	}

	assert.Equal(t, []any{"keycloak_primary_owner", "haven_primary_owner"}, got["shared_sso_csb_admin"]["inRoles"])
	assert.Equal(t, map[string]any{"shared_sso_csb_admin": "admin", "shared_sso_csb_observer": "observer", "shared_sso_csb_read": "read"}, labels)

	_, err = renderDocs(t, map[string]any{
		"clusterName": "primary-pg", "profile": "devel", "namespace": "ns",
		"peopleProject": "sso", "peopleOwners": []any{"pg_write_all_data"},
	})
	assert.Error(t, err, "a pg_* owner is refused")
}

// TestPlatformIngress: off by default; on, one NetworkPolicy on the
// instances admits the operator (8000, 5432), the instances themselves and
// cnpg-database's grants Jobs, so a product's own ingress policy on a shared
// cluster cannot cut the platform off.
func TestPlatformIngress(t *testing.T) {
	base := map[string]any{"clusterName": "primary-pg", "profile": "devel", "namespace": "shared-sso-csb"}

	docs, err := renderDocs(t, base)
	require.NoError(t, err)
	for _, np := range docs["NetworkPolicy"] {
		assert.NotEqual(t, "primary-pg-platform-ingress", np["metadata"].(map[string]any)["name"], "off by default")
	}

	on := map[string]any{}
	for k, v := range base {
		on[k] = v
	}
	on["platformIngress"] = map[string]any{"enabled": true}

	docs, err = renderDocs(t, on)
	require.NoError(t, err)

	var found map[string]any
	for _, np := range docs["NetworkPolicy"] {
		if np["metadata"].(map[string]any)["name"] == "primary-pg-platform-ingress" {
			found = np
		}
	}
	require.NotNil(t, found)

	raw, err := yaml.Marshal(found)
	require.NoError(t, err)
	s := string(raw)
	assert.Contains(t, s, "cnpg.io/cluster: primary-pg")
	assert.Contains(t, s, "kubernetes.io/metadata.name: cnpg-system")
	assert.Contains(t, s, "port: 8000")
	assert.Contains(t, s, "app.kubernetes.io/name: cnpg-database-grants")
}

// TestRoles_PeopleAdminRender: peopleAdmin.render false skips the admin
// DatabaseRole alone (a cluster whose admin another release declares); the
// hba line and the pg_ident rules still name it, the observer and read roles
// are unchanged, and the default renders all three.
func TestRoles_PeopleAdminRender(t *testing.T) {
	base := func(admin map[string]any) map[string]any {
		v := map[string]any{
			"clusterName":   "primary-pg",
			"profile":       "devel",
			"namespace":     "shared-x",
			"peopleProject": "shared_x",
			"peopleOwners":  []any{"x_primary_owner"},
			"bootstrap":     map[string]any{"initdb": map[string]any{"database": "placeholder", "owner": "placeholder"}},
		}
		if admin != nil {
			v["peopleAdmin"] = admin
		}

		return v
	}

	names := func(docs map[string][]map[string]any) []string {
		var got []string
		for _, d := range docs["DatabaseRole"] {
			got = append(got, d["spec"].(map[string]any)["name"].(string))
		}

		return got
	}

	for name, admin := range map[string]map[string]any{"unset": nil, "empty": {}, "true": {"render": true}} {
		docs, err := renderDocs(t, base(admin))
		require.NoError(t, err, name)
		assert.Equal(t, []string{"shared_x_admin", "shared_x_observer", "shared_x_read"}, names(docs), name)
	}

	docs, err := renderDocs(t, base(map[string]any{"render": false}))
	require.NoError(t, err)
	assert.Equal(t, []string{"shared_x_observer", "shared_x_read"}, names(docs))

	hba := field(docs["Cluster"][0], "spec", "postgresql", "pg_hba").([]any)
	assert.Contains(t, hba, "hostssl all shared_x_admin,shared_x_observer,shared_x_read all cert clientname=DN map=people")

	_, err = renderDocs(t, base(map[string]any{"render": "no"}))
	require.Error(t, err, "a non-boolean is refused by the schema")
}
