// Copyright 2026 Truvity B.V.. All rights reserved.
// SPDX-License-Identifier: MIT

package chart_test

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const egressDrill = `
defaults:
  storageClass: example-delete
drills:
  - namespace: shop
    cluster: shop-pg
`

// TestPlatformEgress: off by default; on, one egress policy for the recovery
// Job's pod (TCP 443 outside the private and link-local ranges) and one for
// the runners (5432 of the drill instances), and nothing for the exporter.
func TestPlatformEgress(t *testing.T) {
	assert.Empty(t, kind(render(t, egressDrill), "NetworkPolicy"), "off by default")

	nps := kind(render(t, egressDrill+"platformEgress:\n  enabled: true\n"), "NetworkPolicy")
	require.Len(t, nps, 2)

	byName := map[string]map[string]any{}
	for _, np := range nps {
		byName[get(np, "metadata", "name").(string)] = np
		assert.Equal(t, []any{"Egress"}, get(np, "spec", "policyTypes"))
	}

	recovery := byName["x-recovery-egress"]
	require.NotNil(t, recovery)
	assert.Equal(t, "full-recovery", get(recovery, "spec", "podSelector", "matchLabels", "cnpg.io/jobRole"))
	rules := get(recovery, "spec", "egress").([]any)
	require.Len(t, rules, 1)
	assert.Equal(t, []any{map[string]any{"ipBlock": map[string]any{
		"cidr":   "0.0.0.0/0",
		"except": []any{"10.0.0.0/8", "172.16.0.0/12", "192.168.0.0/16", "169.254.0.0/16"},
	}}}, rules[0].(map[string]any)["to"])
	assert.Equal(t, []any{map[string]any{"port": float64(443), "protocol": "TCP"}}, rules[0].(map[string]any)["ports"])

	runner := byName["x-runner-egress"]
	require.NotNil(t, runner)
	assert.Equal(t, "runner", get(runner, "spec", "podSelector", "matchLabels", "app.kubernetes.io/component"))
	rules = get(runner, "spec", "egress").([]any)
	require.Len(t, rules, 1)
	assert.Equal(t, []any{map[string]any{"port": float64(5432), "protocol": "TCP"}}, rules[0].(map[string]any)["ports"])
	to := rules[0].(map[string]any)["to"].([]any)
	require.Len(t, to, 1)
	assert.Nil(t, to[0].(map[string]any)["ipBlock"], "instances are named by label, not by range")
	// The whole selector, exactly: the runners connect through the Service
	// <drill>-rw, whose own selector has no cnpg.io/podRole, and a rule that
	// asks for a label the Service does not select on can leave the ClusterIP
	// out (see the template).
	assert.Equal(t, map[string]any{"matchExpressions": []any{map[string]any{
		"key":      "cnpg.io/cluster",
		"operator": "In",
		"values":   []any{"shop-pg-restore"},
	}}}, to[0].(map[string]any)["podSelector"])
}
