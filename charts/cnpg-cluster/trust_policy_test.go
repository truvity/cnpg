// Copyright 2026 Truvity B.V.. All rights reserved.
// SPDX-License-Identifier: MIT

package chart_test

import (
	"testing"

	"cel.dev/cel-go/cel"
	"cel.dev/cel-go/ext"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// policyValues is a cluster with the approver policy on, the way a platform
// installs it, and the given extra trust.policy keys.
func policyValues(policy map[string]any) map[string]any {
	p := map[string]any{"enabled": true, "roles": []any{"my-app", "app_owner"}}
	for k, v := range policy {
		p[k] = v
	}

	return map[string]any{
		"clusterName": "pg",
		"namespace":   "app",
		"profile":     "devel",
		"bootstrap":   map[string]any{"initdb": map[string]any{"database": "app", "owner": "app-owner"}},
		"trust":       map[string]any{"policy": p},
	}
}

// commonNameRule returns the one commonName validation of the rendered
// CertificateRequestPolicy: its CEL rule and its message.
func commonNameRule(t *testing.T, values map[string]any) (rule, message string) {
	t.Helper()

	docs, err := renderDocs(t, values)
	require.NoError(t, err)
	require.Len(t, docs["CertificateRequestPolicy"], 1)

	vals, ok := field(docs["CertificateRequestPolicy"][0], "spec", "allowed", "commonName", "validations").([]any)
	require.True(t, ok)
	require.Len(t, vals, 1)

	v, ok := vals[0].(map[string]any)
	require.True(t, ok)

	return v["rule"].(string), v["message"].(string)
}

// approves evaluates a commonName rule the way approver-policy does: CEL with
// the common name bound to `self`.
func approves(t *testing.T, rule, cn string) bool {
	t.Helper()

	env, err := cel.NewEnv(ext.Strings(), cel.Variable("self", cel.StringType))
	require.NoError(t, err)

	ast, iss := env.Compile(rule)
	require.NoError(t, iss.Err(), rule)

	prg, err := env.Program(ast)
	require.NoError(t, err)

	out, _, err := prg.Eval(map[string]any{"self": cn})
	require.NoError(t, err)

	b, ok := out.Value().(bool)
	require.True(t, ok)

	return b
}

// TestTrustPolicy_RolePrefixes: a prefix adds one anchored `||` branch to the
// commonName rule (never commonName.value, which the policy ANDs with it), and
// no prefix is the rule it always was.
func TestTrustPolicy_RolePrefixes(t *testing.T) {
	t.Run("no prefix: the rule and its message are unchanged", func(t *testing.T) {
		rule, message := commonNameRule(t, policyValues(nil))
		assert.Equal(t, "self in ['my-app', 'app_owner', 'streaming_replica']", rule)
		assert.Equal(t, "the common name must be one of the declared roles or streaming_replica", message)

		rule, _ = commonNameRule(t, policyValues(map[string]any{"rolePrefixes": []any{}}))
		assert.Equal(t, "self in ['my-app', 'app_owner', 'streaming_replica']", rule)
	})

	t.Run("one prefix", func(t *testing.T) {
		rule, message := commonNameRule(t, policyValues(map[string]any{"rolePrefixes": []any{"url_shortener_"}}))
		assert.Equal(t, "self in ['my-app', 'app_owner', 'streaming_replica'] || self.matches('^url_shortener_[a-z0-9_]+_(owner|app)$')", rule)
		assert.Contains(t, message, "url_shortener_")

		for cn, want := range map[string]bool{
			// today's allow-list is untouched, streaming_replica included
			"my-app":              true,
			"app_owner":           true,
			"streaming_replica":   true,
			"postgres":            false,
			"app_admin":           false,
			"url_shortener_owner": false,
			// the roles a slot declares: <database>_owner and <database>_app
			"url_shortener_atom_primary_owner": true,
			"url_shortener_atom_primary_app":   true,
			"url_shortener_x1_owner":           true,
			// the prefix admits the two role kinds and nothing else
			"url_shortener_atom_primary_admin":    false,
			"url_shortener_atom_primary_replica":  false,
			"url_shortener_atom_primary_owner_x":  false,
			"shared_url_shortener_internal_admin": false,
			"shared_url_shortener_x_owner":        false,
			"Url_shortener_x_owner":               false,
			"url_shortener_X_owner":               false,
			"url_shortener_a-b_owner":             false,
			"other_x_owner":                       false,
			"":                                    false,
		} {
			assert.Equal(t, want, approves(t, rule, cn), "common name %q", cn)
		}
	})

	t.Run("two prefixes", func(t *testing.T) {
		rule, _ := commonNameRule(t, policyValues(map[string]any{"rolePrefixes": []any{"a_b_", "c_"}}))
		assert.Equal(t, "self in ['my-app', 'app_owner', 'streaming_replica'] || self.matches('^a_b_[a-z0-9_]+_(owner|app)$') || self.matches('^c_[a-z0-9_]+_(owner|app)$')", rule)

		assert.True(t, approves(t, rule, "a_b_x_owner"))
		assert.True(t, approves(t, rule, "c_x_app"))
		assert.False(t, approves(t, rule, "a_x_owner"), "a prefix is a whole prefix, not its first words")
		assert.False(t, approves(t, rule, "c_x_admin"))
	})

	t.Run("platform posture still derives roles", func(t *testing.T) {
		v := map[string]any{
			"clusterName": "pg", "namespace": "app", "profile": "devel", "posture": "platform",
			"bootstrap": map[string]any{"initdb": map[string]any{"database": "app", "owner": "app_owner"}},
			"trust":     map[string]any{"policy": map[string]any{"rolePrefixes": []any{"x_"}}},
		}
		rule, _ := commonNameRule(t, v)
		assert.Equal(t, "self in ['app_owner', 'streaming_replica'] || self.matches('^x_[a-z0-9_]+_(owner|app)$')", rule)
	})
}

// TestTrustPolicy_RolePrefixesRefused: a prefix the policy cannot honour is a
// render error, not a silently narrower or wider rule.
func TestTrustPolicy_RolePrefixesRefused(t *testing.T) {
	for name, tc := range map[string]struct {
		policy map[string]any
		want   string
	}{
		"pg_ is PostgreSQL's":      {map[string]any{"rolePrefixes": []any{"pg_write_"}}, "pg_"},
		"no trailing underscore":   {map[string]any{"rolePrefixes": []any{"url_shortener"}}, "rolePrefixes"},
		"upper case":               {map[string]any{"rolePrefixes": []any{"Url_"}}, "rolePrefixes"},
		"a quote":                  {map[string]any{"rolePrefixes": []any{"a'_"}}, "rolePrefixes"},
		"a duplicate":              {map[string]any{"rolePrefixes": []any{"a_", "a_"}}, "rolePrefixes"},
		"the policy is off":        {map[string]any{"enabled": false, "rolePrefixes": []any{"a_"}}, "enabled is false"},
		"the policy is not turned": {map[string]any{"enabled": nil, "rolePrefixes": []any{"a_"}}, "enabled is false"},
	} {
		t.Run(name, func(t *testing.T) {
			_, err := renderDocs(t, policyValues(tc.policy))
			require.Error(t, err)
			assert.Contains(t, err.Error(), tc.want)
		})
	}
}
