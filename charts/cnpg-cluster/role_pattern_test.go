// Copyright 2026 Truvity B.V.. All rights reserved.
// SPDX-License-Identifier: MIT

package chart_test

import (
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"sigs.k8s.io/yaml"
)

// rolePatternExample is the shape a test cluster uses for roles its lanes
// create at runtime: <scope>_(emp_<lane>|ci_<n>)_(owner|app).
const rolePatternExample = `^[a-z][a-z0-9_]*_(emp_[a-z][a-z0-9]{1,11}|ci_[0-9]{1,12})_(owner|app)$`

// policyValues is a cluster with the client approver policy on, plus the
// given trust.policy keys.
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
		"roles":       []any{map[string]any{"name": "my-app", "auth": "cert"}},
		"trust":       map[string]any{"policy": p},
	}
}

// renderRaw returns helm's output byte for byte, to compare two renders.
func renderRaw(t *testing.T, values map[string]any) (string, error) {
	t.Helper()

	raw, err := yaml.Marshal(values)
	require.NoError(t, err)

	file := filepath.Join(t.TempDir(), "values.yaml")
	require.NoError(t, os.WriteFile(file, raw, 0o600))

	out, err := exec.CommandContext(t.Context(), "helm", "template", "pg", ".", "-f", file).CombinedOutput()
	if err != nil {
		return string(out), &renderError{out: string(out)}
	}

	return string(out), nil
}

func policyOf(t *testing.T, values map[string]any) map[string]any {
	t.Helper()

	docs, err := renderDocs(t, values)
	require.NoError(t, err)
	require.Len(t, docs["CertificateRequestPolicy"], 1)

	return docs["CertificateRequestPolicy"][0]
}

func cnRule(t *testing.T, policy map[string]any) (string, string) {
	t.Helper()

	vals, ok := field(policy, "spec", "allowed", "commonName", "validations").([]any)
	require.True(t, ok)
	require.Len(t, vals, 1)

	v, _ := vals[0].(map[string]any)
	rule, _ := v["rule"].(string)
	msg, _ := v["message"].(string)

	return rule, msg
}

// TestRolePattern_UnsetIsByteIdentical: no rolePattern and no maxDuration
// (omitted, or the empty defaults) renders exactly the policy a chart
// without those keys rendered: the static rule and its message, and no
// spec.constraints.maxDuration.
func TestRolePattern_UnsetIsByteIdentical(t *testing.T) {
	omitted, err := renderRaw(t, policyValues(nil))
	require.NoError(t, err)

	explicit, err := renderRaw(t, policyValues(map[string]any{"rolePattern": "", "maxDuration": ""}))
	require.NoError(t, err)
	assert.Equal(t, omitted, explicit, "explicit empty values change nothing")

	rule, msg := cnRule(t, policyOf(t, policyValues(nil)))
	assert.Equal(t, "self in ['my-app', 'app_owner', 'streaming_replica']", rule)
	assert.Equal(t, "the common name must be one of the declared roles or streaming_replica", msg)
	assert.Nil(t, field(policyOf(t, policyValues(nil)), "spec", "constraints", "maxDuration"))
	assert.NotContains(t, omitted, "rolePattern")
	assert.NotContains(t, omitted, "matches(")
}

// TestRolePattern_RendersTheRule: a set pattern appends one disjunct to the
// static rule: not pg_*, at most 63 bytes, and the pattern as a CEL raw
// string. streaming_replica stays in the static list, and the message
// names the pattern only now.
func TestRolePattern_RendersTheRule(t *testing.T) {
	rule, msg := cnRule(t, policyOf(t, policyValues(map[string]any{"rolePattern": rolePatternExample})))

	assert.Equal(t,
		"self in ['my-app', 'app_owner', 'streaming_replica'] || "+
			"(!self.startsWith('pg_') && size(bytes(self)) <= 63 && self.matches(r'^(?:"+rolePatternExample+")$'))",
		rule)
	assert.Equal(t, "the common name must be one of the declared roles, streaming_replica, or match trust.policy.rolePattern", msg)

	// With no static roles the list is just streaming_replica.
	v := policyValues(map[string]any{"rolePattern": rolePatternExample, "roles": []any{}})
	rule, _ = cnRule(t, policyOf(t, v))
	assert.Equal(t, "self in ['streaming_replica'] || (!self.startsWith('pg_') && size(bytes(self)) <= 63 && self.matches(r'^(?:"+rolePatternExample+")$'))", rule)
}

// TestRolePattern_Refused: CEL matches() is an unanchored search, so an
// unanchored pattern would admit any name that contains a match; a quote
// ends the raw string; a line break is not allowed in it. All refused at
// render time, naming the key.
func TestRolePattern_Refused(t *testing.T) {
	for name, pattern := range map[string]string{
		"no start anchor":    `[a-z]+_app$`,
		"no end anchor":      `^[a-z]+_app`,
		"neither anchor":     `[a-z]+_app`,
		"escaped dollar end": `^[a-z]+_app\$`,
		"single quote":       `^[a-z]+'_app$`,
		"line break":         "^[a-z]+\n_app$",
	} {
		t.Run(name, func(t *testing.T) {
			_, err := renderRaw(t, policyValues(map[string]any{"rolePattern": pattern}))
			require.Error(t, err)
			assert.Contains(t, err.Error(), "trust.policy.rolePattern")
		})
	}

	// An escaped backslash before the anchor is still an anchor.
	_, err := renderRaw(t, policyValues(map[string]any{"rolePattern": `^[a-z]+\\$`}))
	require.NoError(t, err)
}

// TestPolicyMaxDuration: set, it renders spec.constraints.maxDuration beside
// the key constraints; unset, nothing is rendered.
func TestPolicyMaxDuration(t *testing.T) {
	got := policyOf(t, policyValues(map[string]any{"maxDuration": "24h"}))
	assert.Equal(t, "24h", field(got, "spec", "constraints", "maxDuration"))
	assert.Equal(t, "ECDSA", field(got, "spec", "constraints", "privateKey", "algorithm"))

	unset := policyOf(t, policyValues(nil))
	_, has := field(unset, "spec", "constraints").(map[string]any)["maxDuration"]
	assert.False(t, has)
}

// TestRolePattern_RenderedRegexIsAnchoredPerBranch compiles the regex exactly
// as the rendered CEL rule carries it (RE2, the engine CEL matches() uses) and
// checks what it admits. The pg_ prefix is refused by the rule's separate
// !self.startsWith('pg_') clause, not by the regex, so the regex alone still
// matches a pg_ name.
func TestRolePattern_RenderedRegexIsAnchoredPerBranch(t *testing.T) {
	re := regexp.MustCompile(`self\.matches\(r'(.*)'\)\)$`)

	compiled := func(pattern string) *regexp.Regexp {
		t.Helper()

		rule, _ := cnRule(t, policyOf(t, policyValues(map[string]any{"rolePattern": pattern})))
		m := re.FindStringSubmatch(rule)
		require.Len(t, m, 2, "rule: %s", rule)

		return regexp.MustCompile(m[1])
	}

	check := func(r *regexp.Regexp, want map[string]bool) {
		t.Helper()

		for name, ok := range want {
			assert.Equal(t, ok, r.MatchString(name), "%q against %s", name, r)
		}
	}

	check(compiled(rolePatternExample), map[string]bool{
		"us_ci_42_owner": true,
		// "xus_ci_42_owner" is a legitimate match: [a-z][a-z0-9_]* takes "xus".
		// A leading character outside that class is what an unanchored search
		// would have skipped over.
		"xus_ci_42_owner":  true,
		"-us_ci_42_owner":  false,
		"us_ci_42_owner-x": false,
		"us_ci_42_ownerx":  false,
		// matches the regex; the CEL !startsWith('pg_') clause refuses it.
		"pg_x_ci_1_app": true,
	})

	// A bare top-level alternation: RE2 reads ^a|b$ as (^a)|(b$), which
	// alone would admit xb and ax. The chart's wrapper anchors both branches.
	check(compiled(`^a|b$`), map[string]bool{"a": true, "b": true, "xb": false, "ax": false})
}
