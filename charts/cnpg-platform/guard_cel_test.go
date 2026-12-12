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
// render the chart, take the policy's variables and validations and the
// parameter ConfigMap exactly as rendered, and evaluate them with cel-go
// against DatabaseRoles, the way the API server does: `object`, `params`
// (the ConfigMap), `namespaceObject` and `variables` are bound. cel-go's
// standard environment with the strings extension is what the API server's
// CEL is built from, but it is not the API server's environment (no
// Kubernetes type checking, no cost budget): what these tests prove is the
// logic of the expressions and that the chart's ConfigMap feeds them. The
// kind conformance suite is the check on a real API server.

type guardRender struct {
	policy struct {
		Spec struct {
			ParamKind  map[string]any `json:"paramKind"`
			Variables  []expression   `json:"variables"`
			Validation []expression   `json:"validations"`
		} `json:"spec"`
	}
	binding map[string]any
	params  map[string]any
}

type expression struct {
	Name       string `json:"name"`
	Expression string `json:"expression"`
	Message    string `json:"message"`
}

func renderValues(t *testing.T, values map[string]any) []map[string]any {
	t.Helper()

	raw, err := yaml.Marshal(values)
	require.NoError(t, err)

	file := filepath.Join(t.TempDir(), "values.yaml")
	require.NoError(t, os.WriteFile(file, raw, 0o600))

	out, err := exec.CommandContext(t.Context(), "helm", "template", "x", ".", "--namespace", "platform", "-f", file).CombinedOutput()
	require.NoErrorf(t, err, "helm template failed:\n%s", out)

	var docs []map[string]any

	for _, d := range strings.Split(string(out), "\n---") {
		var m map[string]any
		if yaml.Unmarshal([]byte(d), &m) == nil && len(m) > 0 {
			docs = append(docs, m)
		}
	}

	return docs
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

	var r guardRender

	for _, d := range renderValues(t, map[string]any{"admission": map[string]any{"databaseRoleGuard": g}}) {
		raw, err := yaml.Marshal(d)
		require.NoError(t, err)

		switch d["kind"] {
		case "ValidatingAdmissionPolicy":
			require.NoError(t, yaml.Unmarshal(raw, &r.policy))
		case "ValidatingAdmissionPolicyBinding":
			r.binding = d
		case "ConfigMap":
			r.params = d
		}
	}

	return r
}

// verdict evaluates every validation for one DatabaseRole in one namespace
// and returns the messages of those that refuse it.
func (g guardRender) verdict(t *testing.T, ns string, object map[string]any) []string {
	t.Helper()

	env, err := cel.NewEnv(ext.Strings(),
		cel.Variable("object", cel.DynType),
		cel.Variable("params", cel.DynType),
		cel.Variable("namespaceObject", cel.DynType),
		cel.Variable("variables", cel.MapType(cel.StringType, cel.DynType)),
	)
	require.NoError(t, err)

	vars := map[string]any{}
	activation := func() map[string]any {
		a := map[string]any{
			"object":          object,
			"namespaceObject": map[string]any{"metadata": map[string]any{"name": ns}},
			"variables":       vars,
		}
		if g.params != nil {
			a["params"] = g.params
		}

		return a
	}

	eval := func(src string) ref.Val {
		ast, iss := env.Compile(src)
		require.NoError(t, iss.Err(), src)

		prg, err := env.Program(ast)
		require.NoError(t, err)

		out, _, err := prg.Eval(activation())
		require.NoError(t, err, src)

		return out
	}

	for _, v := range g.policy.Spec.Variables {
		vars[v.Name] = eval(v.Expression)
	}

	var refused []string

	for _, v := range g.policy.Spec.Validation {
		allowed, ok := eval(v.Expression).Value().(bool)
		require.True(t, ok, v.Expression)

		if !allowed {
			refused = append(refused, v.Message)
		}
	}

	return refused
}

func databaseRole(name, objectName string, extra map[string]any) map[string]any {
	spec := map[string]any{
		"cluster":  map[string]any{"name": "primary-pg"},
		"name":     name,
		"ensure":   "present",
		"login":    true,
		"inRoles":  nil,
		"password": nil,
	}
	delete(spec, "inRoles")
	delete(spec, "password")

	for k, v := range extra {
		spec[k] = v
	}

	return map[string]any{
		"apiVersion": "postgresql.cnpg.io/v1",
		"kind":       "DatabaseRole",
		"metadata":   map[string]any{"name": objectName, "namespace": "shop"},
		"spec":       spec,
	}
}

func inRoles(roles ...string) map[string]any {
	l := make([]any, len(roles))
	for i, r := range roles {
		l[i] = r
	}

	return map[string]any{"inRoles": l}
}

const (
	ruleAttribute = "that attribute is the platform's to grant"
	ruleBlanket   = "pg_* predefined role"
	ruleName      = "spec.name must start with"
	ruleMember    = "may be a member of roles under"
)

var shopGuard = map[string]any{
	"forbidPredefinedRoles": true,
	"namespaces": map[string]any{
		"shop": map[string]any{
			"prefix":        "shop_",
			"people":        "shared_shop_internal",
			"platformNames": []any{"primary_owner", "shop_primary_owner"},
			"ownerNames":    []any{"primary_owner"},
		},
		"billing": map[string]any{"prefix": "billing_"},
	},
	"params": map[string]any{"name": "pg-role-guard-params", "namespace": "platform"},
}

func TestGuardNamespaces_RenderShape(t *testing.T) {
	t.Run("no entry: nothing new renders", func(t *testing.T) {
		r := renderGuard(t, map[string]any{"forbidPredefinedRoles": true})
		assert.Nil(t, r.params, "no ConfigMap")
		assert.Empty(t, r.policy.Spec.ParamKind)
		assert.Empty(t, r.policy.Spec.Variables)
		assert.NotContains(t, r.binding["spec"], "paramRef")

		for _, v := range r.policy.Spec.Validation {
			assert.NotContains(t, v.Expression, "variables.", "the rules are the ones they were")
		}
	})

	t.Run("entries render the ConfigMap and the parameter reference and two rules", func(t *testing.T) {
		r := renderGuard(t, shopGuard)

		assert.Equal(t, map[string]any{"apiVersion": "v1", "kind": "ConfigMap"}, r.policy.Spec.ParamKind)
		assert.Equal(t, map[string]any{"name": "pg-role-guard-params", "namespace": "platform", "parameterNotFoundAction": "Deny"},
			r.binding["spec"].(map[string]any)["paramRef"], "a missing ConfigMap denies")

		assert.Equal(t, "pg-role-guard-params", r.params["metadata"].(map[string]any)["name"])
		assert.Equal(t, "platform", r.params["metadata"].(map[string]any)["namespace"])
		assert.Equal(t, map[string]any{
			"billing.prefix": "billing_",
			"shop.prefix":    "shop_",
			"shop.people":    "shared_shop_internal",
			"shop.platform":  "primary_owner,shop_primary_owner",
			"shop.owners":    "primary_owner",
		}, r.params["data"], "keyed by namespace name")

		// 5 attributes, the blanket rule, the name rule and the membership rule.
		assert.Len(t, r.policy.Spec.Validation, 8)
	})

	t.Run("the ConfigMap goes to the release namespace unless told", func(t *testing.T) {
		g := map[string]any{"namespaces": map[string]any{"shop": map[string]any{"prefix": "shop_"}}}
		r := renderGuard(t, g)
		assert.Equal(t, "platform", r.params["metadata"].(map[string]any)["namespace"])
		assert.Equal(t, "cnpg-database-role-guard-params", r.params["metadata"].(map[string]any)["name"])
	})
}

func TestGuardNamespaces_Verdicts(t *testing.T) {
	r := renderGuard(t, shopGuard)

	canonical := func(name string) string {
		return "primary-pg-" + strings.ReplaceAll(name, "_", "-")
	}

	for _, tc := range []struct {
		name   string
		ns     string
		object map[string]any
		want   []string // a fragment of each refusing rule's message; none = admitted
	}{
		// What a product declares: the slot roles under its prefix.
		{"a slot owner role", "shop", databaseRole("shop_atom_primary_owner", "any-name", nil), nil},
		{"a slot app role that is a member of its owner", "shop", databaseRole("shop_atom_primary_app", "x", inRoles("shop_atom_primary_owner")), nil},
		{"login false and attributes unset", "shop", databaseRole("shop_x_app", "x", map[string]any{"login": false, "superuser": false}), nil},

		// The prefix rule.
		{"a name outside the prefix", "shop", databaseRole("other_x_owner", "x", nil), []string{ruleName}},
		{"another namespace's prefix", "shop", databaseRole("billing_x_owner", "x", nil), []string{ruleName}},
		{"the prefix is a whole prefix", "shop", databaseRole("shopx_owner", "x", nil), []string{ruleName}},
		{"a platform's own name outside the list", "shop", databaseRole("postgres", "x", nil), []string{ruleName}},

		// The membership rule.
		{"member of postgres", "shop", databaseRole("shop_x_app", "x", inRoles("postgres")), []string{ruleMember}},
		{"member of one good and one foreign role", "shop", databaseRole("shop_x_app", "x", inRoles("shop_x_owner", "postgres")), []string{ruleMember}},
		{"a product role in a platform owner", "shop", databaseRole("shop_x_app", "x", inRoles("primary_owner")), []string{ruleMember}},
		{"a product role in a platform role under its own prefix", "shop", databaseRole("shop_x_app", "x", inRoles("shop_primary_owner")), []string{ruleMember}},
		{"member of a pg_ role", "shop", databaseRole("shop_x_app", "x", inRoles("pg_read_all_data")), []string{ruleMember}},
		{"member of pg_write_all_data", "shop", databaseRole("shop_x_app", "x", inRoles("pg_write_all_data")), []string{ruleMember}},

		// The exact people names are exempt, on their canonical object.
		{"people read on its canonical object", "shop", databaseRole("shared_shop_internal_read", canonical("shared_shop_internal_read"), inRoles("pg_read_all_data")), nil},
		{"people read on another object", "shop", databaseRole("shared_shop_internal_read", "mine", inRoles("pg_read_all_data")), []string{ruleName}},
		{"people observer", "shop", databaseRole("shared_shop_internal_observer", canonical("shared_shop_internal_observer"), nil), nil},
		{"people admin in the owners", "shop", databaseRole("shared_shop_internal_admin", canonical("shared_shop_internal_admin"), inRoles("primary_owner", "shop_atom_primary_owner")), nil},
		{"people admin in pg_read_all_data", "shop", databaseRole("shared_shop_internal_admin", canonical("shared_shop_internal_admin"), inRoles("pg_read_all_data")), []string{ruleMember}},
		{"people observer in pg_read_all_data", "shop", databaseRole("shared_shop_internal_observer", canonical("shared_shop_internal_observer"), inRoles("pg_read_all_data")), []string{ruleMember}},
		{"people admin in postgres", "shop", databaseRole("shared_shop_internal_admin", canonical("shared_shop_internal_admin"), inRoles("postgres")), []string{ruleMember}},
		{"a made-up people name", "shop", databaseRole("shared_shop_internal_root", canonical("shared_shop_internal_root"), nil), []string{ruleName}},

		// A platform name is valid on its canonical object only (admission
		// cannot tell the platform's object from a product's).
		{"a platform name on its canonical object", "shop", databaseRole("primary_owner", canonical("primary_owner"), nil), nil},
		{"a platform name on another object", "shop", databaseRole("primary_owner", "shop-owner", nil), []string{ruleName}},
		{"a platform name under the prefix on another object", "shop", databaseRole("shop_primary_owner", "mine", nil), []string{ruleName}},
		{"a platform name under the prefix, canonical", "shop", databaseRole("shop_primary_owner", canonical("shop_primary_owner"), nil), nil},

		// The attribute pins stay universal: opted in or not.
		{"superuser, opted in", "shop", databaseRole("shop_x_owner", "x", map[string]any{"superuser": true}), []string{ruleAttribute}},
		{"createdb, opted in", "shop", databaseRole("shop_x_owner", "x", map[string]any{"createdb": true}), []string{ruleAttribute}},
		{"superuser, no entry", "other", databaseRole("anything", "x", map[string]any{"superuser": true}), []string{ruleAttribute}},
		{"bypassrls, no entry", "other", databaseRole("anything", "x", map[string]any{"bypassrls": true}), []string{ruleAttribute}},

		// No entry: no name rule, no membership rule; the blanket pg_ rule stays.
		{"no entry: any name", "other", databaseRole("anything_at_all", "x", nil), nil},
		{"no entry: member of postgres", "other", databaseRole("anything", "x", inRoles("postgres")), nil},
		{"no entry: member of a pg_ role", "other", databaseRole("anything", "x", inRoles("pg_read_all_data")), []string{ruleBlanket}},

		// A namespace with a bare prefix entry.
		{"a bare entry: its prefix", "billing", databaseRole("billing_x_owner", "x", nil), nil},
		{"a bare entry: no people exemption", "billing", databaseRole("shared_shop_internal_read", "x", inRoles("pg_read_all_data")), []string{ruleName, ruleMember}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			refused := r.verdict(t, tc.ns, tc.object)

			if len(tc.want) == 0 {
				assert.Empty(t, refused)

				return
			}

			require.Len(t, refused, len(tc.want), "refused by %v", refused)

			for i, frag := range tc.want {
				assert.Contains(t, refused[i], frag)
			}
		})
	}
}

// TestGuardNamespaces_EntryIsKeyedByNamespaceName: an object whose own
// labels, annotations or namespace-looking fields claim an entry gets none of
// it; only the namespace's name selects an entry.
func TestGuardNamespaces_EntryIsKeyedByNamespaceName(t *testing.T) {
	r := renderGuard(t, shopGuard)

	role := databaseRole("shop_x_app", "x", inRoles("postgres"))
	role["metadata"].(map[string]any)["labels"] = map[string]any{"platform.truvity.io/project": "shop", "tenancy.truvity.io/project": "shop"}

	assert.Empty(t, r.verdict(t, "unlisted", role), "an unlisted namespace has no entry whatever the labels say")
	assert.NotEmpty(t, r.verdict(t, "shop", role))
}

// TestGuardNamespaces_ParametersWithoutData: a ConfigMap with no data (every
// entry removed) must not make the rules refuse everything.
func TestGuardNamespaces_ParametersWithoutData(t *testing.T) {
	r := renderGuard(t, shopGuard)
	r.params = map[string]any{"apiVersion": "v1", "kind": "ConfigMap", "metadata": map[string]any{"name": "pg-role-guard-params"}}

	assert.Empty(t, r.verdict(t, "shop", databaseRole("anything", "x", inRoles("postgres"))))
	assert.NotEmpty(t, r.verdict(t, "shop", databaseRole("anything", "x", inRoles("pg_read_all_data"))), "the blanket rule still holds")
}

// TestGuardNamespaces_NoPredefinedRuleOffByDefault: without
// forbidPredefinedRoles the pg_ membership of an opted-in namespace is still
// refused (nothing under the prefix starts with pg_).
func TestGuardNamespaces_NoPredefinedRuleOffByDefault(t *testing.T) {
	g := map[string]any{}
	for k, v := range shopGuard {
		g[k] = v
	}

	delete(g, "forbidPredefinedRoles")

	r := renderGuard(t, g)
	assert.Len(t, r.policy.Spec.Validation, 7, "no blanket rule")

	refused := r.verdict(t, "shop", databaseRole("shop_x_app", "x", inRoles("pg_read_all_data")))
	require.Len(t, refused, 1)
	assert.Contains(t, refused[0], ruleMember)
}
