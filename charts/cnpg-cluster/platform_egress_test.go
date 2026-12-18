// Copyright 2026 Truvity B.V.. All rights reserved.
// SPDX-License-Identifier: MIT

package chart_test

import (
	"fmt"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// platformEgressPolicy is the egress policy of the render, or nil.
func platformEgressPolicy(t *testing.T, values map[string]any) map[string]any {
	t.Helper()
	docs, err := renderDocs(t, values)
	require.NoError(t, err)
	for _, np := range docs["NetworkPolicy"] {
		if np["metadata"].(map[string]any)["name"] == "primary-pg-platform-egress" {
			return np
		}
	}
	return nil
}

func egressBase(extra map[string]any) map[string]any {
	v := map[string]any{"clusterName": "primary-pg", "profile": "devel", "namespace": "url-shortener"}
	for k, x := range extra {
		v[k] = x
	}
	return v
}

// TestPlatformEgress: off by default; on, one NetworkPolicy on the instances
// lists Egress alone and names the cluster's own instances (5432, 8000) and
// TCP 443 outside the default private and link-local ranges, and nothing
// else (DNS and the API server are the namespace baseline's).
func TestPlatformEgress(t *testing.T) {
	assert.Nil(t, platformEgressPolicy(t, egressBase(nil)), "off by default")

	np := platformEgressPolicy(t, egressBase(map[string]any{"platformEgress": map[string]any{"enabled": true}}))
	require.NotNil(t, np)
	spec := np["spec"].(map[string]any)
	assert.Equal(t, "url-shortener", np["metadata"].(map[string]any)["namespace"])
	assert.Equal(t, map[string]any{"cnpg.io/cluster": "primary-pg"}, spec["podSelector"].(map[string]any)["matchLabels"])
	assert.Equal(t, []any{"Egress"}, spec["policyTypes"])

	rules := spec["egress"].([]any)
	require.Len(t, rules, 2)

	peers := rules[0].(map[string]any)
	assert.Equal(t, []any{map[string]any{"podSelector": map[string]any{"matchLabels": map[string]any{"cnpg.io/cluster": "primary-pg"}}}}, peers["to"])
	// The decoder's integer type is its own: compare the printed form.
	assert.Equal(t, "[map[port:5432 protocol:TCP] map[port:8000 protocol:TCP]]", fmt.Sprint(peers["ports"]))

	store := rules[1].(map[string]any)
	assert.Equal(t, []any{map[string]any{"ipBlock": map[string]any{
		"cidr":   "0.0.0.0/0",
		"except": []any{"10.0.0.0/8", "172.16.0.0/12", "192.168.0.0/16", "169.254.0.0/16"},
	}}}, store["to"])
	assert.Equal(t, "[map[port:443 protocol:TCP]]", fmt.Sprint(store["ports"]))
}

// TestPlatformEgressExcept: the operator narrows `except`, an empty list
// leaves the field out, and a value that is not an IPv4 range is refused.
func TestPlatformEgressExcept(t *testing.T) {
	np := platformEgressPolicy(t, egressBase(map[string]any{"platformEgress": map[string]any{
		"enabled": true, "except": []any{"169.254.169.254/32"},
	}}))
	require.NotNil(t, np)
	block := np["spec"].(map[string]any)["egress"].([]any)[1].(map[string]any)["to"].([]any)[0].(map[string]any)["ipBlock"].(map[string]any)
	assert.Equal(t, []any{"169.254.169.254/32"}, block["except"])

	np = platformEgressPolicy(t, egressBase(map[string]any{"platformEgress": map[string]any{"enabled": true, "except": []any{}}}))
	require.NotNil(t, np)
	block = np["spec"].(map[string]any)["egress"].([]any)[1].(map[string]any)["to"].([]any)[0].(map[string]any)["ipBlock"].(map[string]any)
	_, has := block["except"]
	assert.False(t, has, "an empty except list renders no except")

	_, err := renderDocs(t, egressBase(map[string]any{"platformEgress": map[string]any{
		"enabled": true, "except": []any{"s3.amazonaws.com"},
	}}))
	assert.Error(t, err, "a host name is not a range")
}
