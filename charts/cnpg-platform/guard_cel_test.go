// Copyright 2026 Truvity B.V.. All rights reserved.
// SPDX-License-Identifier: MIT

package chart_test

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"cel.dev/cel-go/cel"
	"cel.dev/cel-go/common/types/ref"
	"cel.dev/cel-go/ext"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"sigs.k8s.io/yaml"
)

// The guard's expressions are CEL, which helm cannot evaluate. These tests
// render the chart, take each policy's variables and validations and the
// parameter ConfigMap exactly as rendered, and evaluate them with cel-go,
// binding `object`, `params`, `namespaceObject` and `variables` as the API
// server does. It is not the API server's environment (no Kubernetes type
// checking, no cost budget): these prove the logic and the chart-to-ConfigMap
// path. The kind conformance suite is the check on a real API server.

type expression struct {
	Name       string `json:"name"`
	Expression string `json:"expression"`
	Message    string `json:"message"`
}

type policy struct {
	Metadata struct {
		Name string `json:"name"`
	} `json:"metadata"`
	Spec struct {
		ParamKind        map[string]any `json:"paramKind"`
		MatchConstraints map[string]any `json:"matchConstraints"`
		Variables        []expression   `json:"variables"`
		Validations      []expression   `json:"validations"`
	} `json:"spec"`
}

type guardRender struct {
	policies map[string]policy // by the resource it matches
	bindings []map[string]any
	params   map[string]any
}

func renderGuard(t *testing.T, guard map[string]any) guardRender {
	t.Helper()

	g := map[string]any{
		"enabled":           true,
		"namespaceSelector": map[string]any{"matchLabels": map[string]any{"a": "b"}},
	}
	for k, v := range guard {
		g[k] = v
	}

	raw, err := yaml.Marshal(map[string]any{"admission": map[string]any{"databaseRoleGuard": g}})
	require.NoError(t, err)

	file := filepath.Join(t.TempDir(), "values.yaml")
	require.NoError(t, os.WriteFile(file, raw, 0o600))

	out, err := exec.CommandContext(t.Context(), "helm", "template", "x", ".", "--namespace", "platform", "-f", file).CombinedOutput()
	require.NoErrorf(t, err, "helm template failed:\n%s", out)

	r := guardRender{policies: map[string]policy{}}

	for _, d := range strings.Split(string(out), "\n---") {
		var m map[string]any
		if yaml.Unmarshal([]byte(d), &m) != nil || len(m) == 0 {
			continue
		}

		switch m["kind"] {
		case "ValidatingAdmissionPolicy":
			var p policy
			require.NoError(t, yaml.Unmarshal([]byte(d), &p))

			rules := p.Spec.MatchConstraints["resourceRules"].([]any)
			resource := rules[0].(map[string]any)["resources"].([]any)[0].(string)
			r.policies[resource] = p
		case "ValidatingAdmissionPolicyBinding":
			r.bindings = append(r.bindings, m)
		case "ConfigMap":
			r.params = m
		}
	}

	return r
}

// verdict evaluates every validation of the policy for the object's resource
// and returns the messages of those that refuse it.
func (g guardRender) verdict(t *testing.T, ns string, object map[string]any) []string {
	t.Helper()

	resource := strings.ToLower(object["kind"].(string)) + "s"

	p, ok := g.policies[resource]
	if !ok {
		return nil
	}

	env, err := cel.NewEnv(ext.Strings(),
		cel.Variable("object", cel.DynType),
		cel.Variable("params", cel.DynType),
		cel.Variable("namespaceObject", cel.DynType),
		cel.Variable("variables", cel.MapType(cel.StringType, cel.DynType)),
	)
	require.NoError(t, err)

	vars := map[string]any{}

	eval := func(src string) ref.Val {
		ast, iss := env.Compile(src)
		require.NoError(t, iss.Err(), src)

		prg, err := env.Program(ast)
		require.NoError(t, err)

		activation := map[string]any{
			"object":          object,
			"namespaceObject": map[string]any{"metadata": map[string]any{"name": ns}},
			"variables":       vars,
		}
		if g.params != nil {
			activation["params"] = g.params
		}

		out, _, err := prg.Eval(activation)
		require.NoError(t, err, src)

		return out
	}

	for _, v := range p.Spec.Variables {
		vars[v.Name] = eval(v.Expression)
	}

	var refused []string

	for _, v := range p.Spec.Validations {
		allowed, ok := eval(v.Expression).Value().(bool)
		require.True(t, ok, v.Expression)

		if !allowed {
			refused = append(refused, v.Message)
		}
	}

	return refused
}

func object(kind, name string, spec map[string]any) map[string]any {
	return map[string]any{
		"apiVersion": "postgresql.cnpg.io/v1",
		"kind":       kind,
		"metadata":   map[string]any{"name": name},
		"spec":       spec,
	}
}

// role is a DatabaseRole on the cluster primary-pg; extra is merged into spec.
func role(objectName, name string, extra map[string]any, inRoles ...string) map[string]any {
	spec := map[string]any{"cluster": map[string]any{"name": "primary-pg"}, "name": name, "login": true}
	for k, v := range extra {
		spec[k] = v
	}

	if len(inRoles) > 0 {
		l := make([]any, len(inRoles))
		for i, r := range inRoles {
			l[i] = r
		}

		spec["inRoles"] = l
	}

	return object("DatabaseRole", objectName, spec)
}

// database is a Database on primary-pg; schemaOwners adds one schema each.
func database(objectName, name, owner string, schemaOwners ...string) map[string]any {
	spec := map[string]any{"cluster": map[string]any{"name": "primary-pg"}, "name": name, "owner": owner}

	if len(schemaOwners) > 0 {
		var s []any
		for _, o := range schemaOwners {
			s = append(s, map[string]any{"name": "app", "owner": o})
		}

		spec["schemas"] = s
	}

	return object("Database", objectName, spec)
}

const (
	ruleAttribute = "that attribute is the platform's to grant"
	ruleBlanket   = "pg_* predefined role"
	ruleName      = "DatabaseRole's spec.name must start with"
	ruleMember    = "may be a member of roles under"
	ruleDBName    = "Database's spec.name must start with"
	ruleDBOwner   = "Database's spec.owner must be"
	ruleSchema    = "a schema's owner"
)

var shopGuard = map[string]any{
	"forbidPredefinedRoles": true,
	"namespaces": map[string]any{
		"shop": map[string]any{
			"prefixes":          []any{"shop_", "cart_"},
			"people":            "shared_shop_internal",
			"platformRoles":     []any{"shop_query"},
			"platformSlotRoles": []any{"shop_primary_owner", "shop_primary_app"},
			"platformDatabases": []any{"shop_primary", "placeholder"},
			"ownerNames":        []any{"shop_primary_owner", "placeholder"},
		},
		"billing": map[string]any{"prefixes": []any{"billing_"}},
	},
}

type verdictCase struct {
	name   string
	ns     string
	object map[string]any
	want   []string // a fragment of each refusing rule's message; none = admitted
}

func checkVerdicts(t *testing.T, r guardRender, cases []verdictCase) {
	t.Helper()

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			refused := r.verdict(t, tc.ns, tc.object)
			require.Len(t, refused, len(tc.want), "refused by %v", refused)

			for i, frag := range tc.want {
				assert.Contains(t, refused[i], frag)
			}
		})
	}
}

func TestGuardNamespaces_RenderShape(t *testing.T) {
	t.Run("no entry", func(t *testing.T) {
		r := renderGuard(t, map[string]any{"forbidPredefinedRoles": true})
		assert.Nil(t, r.params)
		require.Len(t, r.policies, 1)
		require.Len(t, r.bindings, 1)
		assert.Empty(t, r.policies["databaseroles"].Spec.ParamKind)
		assert.Empty(t, r.policies["databaseroles"].Spec.Variables)
		assert.NotContains(t, r.bindings[0]["spec"], "paramRef")

		for _, v := range r.policies["databaseroles"].Spec.Validations {
			assert.NotContains(t, v.Expression, "variables.")
		}
	})

	t.Run("entries", func(t *testing.T) {
		r := renderGuard(t, shopGuard)
		require.Len(t, r.policies, 2)
		require.Len(t, r.bindings, 2)

		for _, b := range r.bindings {
			assert.Equal(t, map[string]any{"name": "cnpg-database-role-guard-params", "namespace": "platform", "parameterNotFoundAction": "Deny"},
				b["spec"].(map[string]any)["paramRef"])
		}

		assert.Equal(t, "platform", r.params["metadata"].(map[string]any)["namespace"])
		assert.Equal(t, "shop_,cart_", r.params["data"].(map[string]any)["shop.prefixes"])
	})
}

func TestGuardNamespaces_Roles(t *testing.T) {
	const people = "primary-pg-shared-shop-internal-"

	checkVerdicts(t, renderGuard(t, shopGuard), []verdictCase{
		// A product's own roles.
		{"under the prefix", "shop", role("x", "shop_api", nil), nil},
		{"under the second prefix", "shop", role("x", "cart_api", nil), nil},
		{"member of its own role", "shop", role("x", "shop_api", nil, "shop_api_group", "cart_group"), nil},
		{"attributes set to false", "shop", role("x", "shop_api", map[string]any{"superuser": false, "createdb": false}), nil},
		{"a test run's role", "shop", role("primary-pg-role-shop-ci-7-app", "shop_ci_7_app", nil), nil},

		// The prefix rule.
		{"outside the prefix", "shop", role("x", "other_api", nil), []string{ruleName}},
		{"another namespace's prefix", "shop", role("x", "billing_api", nil), []string{ruleName}},
		{"the prefix is a whole prefix", "shop", role("x", "shopx_api", nil), []string{ruleName}},
		{"postgres by name", "shop", role("x", "postgres", nil), []string{ruleName}},
		{"an owner name as a role", "shop", role("x", "placeholder", nil), []string{ruleName}},

		// inRoles.
		{"member of postgres", "shop", role("x", "shop_api", nil, "postgres"), []string{ruleMember}},
		{"one good and one foreign", "shop", role("x", "shop_api", nil, "shop_g", "billing_g"), []string{ruleMember}},
		{"member of a pg_ role", "shop", role("x", "shop_api", nil, "pg_read_all_data"), []string{ruleMember}},
		{"member of the platform's owner", "shop", role("x", "shop_api", nil, "shop_primary_owner"), []string{ruleMember}},
		{"member of a people role", "shop", role("x", "shop_api", nil, "shared_shop_internal_admin"), []string{ruleMember}},

		// Names the platform renders.
		{"a slot role on the platform's object", "shop", role("primary-pg-role-shop-primary-owner", "shop_primary_owner", nil), nil},
		{"a slot role on another object", "shop", role("mine", "shop_primary_owner", nil), []string{ruleName}},
		{"a slot role on the cluster-chart form", "shop", role("primary-pg-shop-primary-app", "shop_primary_app", nil), []string{ruleName}},
		{"a slot role made to join another", "shop", role("primary-pg-role-shop-primary-app", "shop_primary_app", nil, "shop_other"), []string{ruleMember}},
		{"a cluster role on the platform's object", "shop", role("primary-pg-shop-query", "shop_query", nil), nil},
		{"a cluster role on another object", "shop", role("primary-pg-role-shop-query", "shop_query", nil), []string{ruleName}},

		// People roles: exact names on their object, whatever the labels say.
		{"people read", "shop", role(people+"read", "shared_shop_internal_read", nil, "pg_read_all_data"), nil},
		{"people observer", "shop", role(people+"observer", "shared_shop_internal_observer", nil), nil},
		{"people admin", "shop", role(people+"admin", "shared_shop_internal_admin", nil, "shop_primary_owner"), nil},
		{"people admin of a test cluster", "shop", role(people+"admin", "shared_shop_internal_admin", nil, "placeholder"), nil},
		{"people read on another object", "shop", role("mine", "shared_shop_internal_read", nil, "pg_read_all_data"), []string{ruleName}},
		{"people admin with pg_read_all_data", "shop", role(people+"admin", "shared_shop_internal_admin", nil, "pg_read_all_data"), []string{ruleMember}},
		{"people admin in postgres", "shop", role(people+"admin", "shared_shop_internal_admin", nil, "postgres"), []string{ruleMember}},
		{"a made-up people name", "shop", role(people+"root", "shared_shop_internal_root", nil), []string{ruleName}},

		// Attributes, with and without an entry.
		{"superuser", "shop", role("x", "shop_api", map[string]any{"superuser": true}), []string{ruleAttribute}},
		{"createrole", "shop", role("x", "shop_api", map[string]any{"createrole": true}), []string{ruleAttribute}},
		{"createdb", "shop", role("x", "shop_api", map[string]any{"createdb": true}), []string{ruleAttribute}},
		{"replication", "shop", role("x", "shop_api", map[string]any{"replication": true}), []string{ruleAttribute}},
		{"bypassrls", "shop", role("x", "shop_api", map[string]any{"bypassrls": true}), []string{ruleAttribute}},
		{"superuser, no entry", "other", role("x", "anything", map[string]any{"superuser": true}), []string{ruleAttribute}},

		// No entry: the attribute pins and the blanket rule only.
		{"no entry: any name and membership", "other", role("x", "anything", nil, "postgres"), nil},
		{"no entry: a pg_ role", "other", role("x", "anything", nil, "pg_read_all_data"), []string{ruleBlanket}},
		{"a bare entry: no people exemption", "billing", role("x", "shared_shop_internal_read", nil, "pg_read_all_data"), []string{ruleName, ruleMember}},
	})
}

func TestGuardNamespaces_Databases(t *testing.T) {
	checkVerdicts(t, renderGuard(t, shopGuard), []verdictCase{
		{"a product database", "shop", database("x", "shop_extra", "shop_api"), nil},
		{"with its own schema owner", "shop", database("x", "cart_extra", "cart_api", "cart_api"), nil},
		{"a test run's database", "shop", database("primary-pg-shop-ci-7", "shop_ci_7", "shop_ci_7_owner"), nil},

		// The platform's databases, on their objects.
		{"the slot database", "shop", database("primary-pg-shop-primary", "shop_primary", "shop_primary_owner", "shop_primary_owner"), nil},
		{"the placeholder", "shop", database("primary-pg-placeholder", "placeholder", "placeholder"), nil},
		{"the slot database on another object", "shop", database("mine", "shop_primary", "shop_primary_owner"), []string{ruleDBName}},
		{"the slot database taken over", "shop", database("primary-pg-shop-primary", "shop_primary", "shop_api"), []string{ruleDBOwner}},
		{"a schema of it given away", "shop", database("primary-pg-shop-primary", "shop_primary", "shop_primary_owner", "shop_api"), []string{ruleSchema}},

		// Names.
		{"outside the prefix", "shop", database("x", "billing_x", "shop_api"), []string{ruleDBName}},
		{"postgres", "shop", database("x", "postgres", "shop_api"), []string{ruleDBName}},

		// spec.owner.
		{"owned by postgres", "shop", database("x", "shop_extra", "postgres"), []string{ruleDBOwner}},
		{"owned by another project's role", "shop", database("x", "shop_extra", "billing_api"), []string{ruleDBOwner}},
		{"owned by a platform role", "shop", database("x", "shop_extra", "shop_primary_owner"), []string{ruleDBOwner}},
		{"owned by a people role", "shop", database("x", "shop_extra", "shared_shop_internal_admin"), []string{ruleDBOwner}},
		{"a schema owned by postgres", "shop", database("x", "shop_extra", "shop_api", "postgres"), []string{ruleSchema}},

		{"no entry: anything", "other", database("x", "anything", "postgres"), nil},
		{"a bare entry", "billing", database("x", "billing_x", "billing_api"), nil},
		{"a bare entry: foreign owner", "billing", database("x", "billing_x", "shop_api"), []string{ruleDBOwner}},
	})
}

// A label or anything else on the object changes nothing: only the
// namespace's name selects an entry.
func TestGuardNamespaces_LabelsExemptNothing(t *testing.T) {
	r := renderGuard(t, shopGuard)

	o := role("mine", "shared_shop_internal_read", nil, "pg_read_all_data")
	o["metadata"].(map[string]any)["labels"] = map[string]any{"cnpg-cluster/people": "read"}

	assert.NotEmpty(t, r.verdict(t, "shop", o))

	for _, b := range r.bindings {
		assert.NotContains(t, b["spec"].(map[string]any)["matchResources"], "objectSelector")
	}
}

// A ConfigMap with no data must not refuse everything.
func TestGuardNamespaces_ParametersWithoutData(t *testing.T) {
	r := renderGuard(t, shopGuard)
	r.params = map[string]any{"apiVersion": "v1", "kind": "ConfigMap"}

	assert.Empty(t, r.verdict(t, "shop", role("x", "anything", nil, "postgres")))
	assert.Empty(t, r.verdict(t, "shop", database("x", "anything", "postgres")))
	assert.NotEmpty(t, r.verdict(t, "shop", role("x", "anything", nil, "pg_read_all_data")), "the blanket rule still holds")
}
