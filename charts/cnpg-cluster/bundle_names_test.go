// Copyright 2026 Truvity B.V.. All rights reserved.
// SPDX-License-Identifier: MIT

package chart_test

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestClientCABundle_NamespacedNames: the client-CA Bundle is cluster-scoped
// and its target Secret takes its name. By default both are
// <clusterName>-client-ca (unchanged for every existing cluster). With
// trust.bundle.namespaced they are cnpg-<namespace>-<clusterName>-client-ca, so
// two clusters of one name in different namespaces (a shared primary-pg) no
// longer fight over one Bundle; the Cluster's clientCASecret follows.
func TestClientCABundle_NamespacedNames(t *testing.T) {
	bundleAndCA := func(v map[string]any) (string, string) {
		t.Helper()
		docs, err := renderDocs(t, v)
		require.NoError(t, err)
		require.Len(t, docs["Bundle"], 1)
		require.Len(t, docs["Cluster"], 1)
		name, _ := field(docs["Bundle"][0], "metadata", "name").(string)
		ca, _ := field(docs["Cluster"][0], "spec", "certificates", "clientCASecret").(string)
		return name, ca
	}

	v := postureValues()
	cluster, _ := v["clusterName"].(string)
	ns, _ := v["namespace"].(string)

	name, ca := bundleAndCA(v)
	assert.Equal(t, cluster+"-client-ca", name, "default name unchanged")
	assert.Equal(t, name, ca, "the Cluster reads the Bundle's target")

	names := map[string]bool{}
	for _, n := range []string{ns, "dms", "eudi", "url-shortener"} {
		v = postureValues()
		v["namespace"] = n
		v["clusterName"] = "primary-pg"
		trust, _ := v["trust"].(map[string]any)
		if trust == nil {
			trust = map[string]any{}
		}
		bundle, _ := trust["bundle"].(map[string]any)
		if bundle == nil {
			bundle = map[string]any{}
		}
		bundle["namespaced"] = true
		trust["bundle"] = bundle
		v["trust"] = trust

		name, ca = bundleAndCA(v)
		assert.Equal(t, "cnpg-"+n+"-primary-pg-client-ca", name)
		assert.Equal(t, name, ca, "the Cluster reads the namespaced Secret")
		assert.False(t, names[name], "two namespaces got the same Bundle name %q", name)
		names[name] = true
	}

	// Over 63 characters is refused, never cut.
	v = postureValues()
	v["namespace"] = strings.Repeat("n", 40)
	v["clusterName"] = "primary-pg"
	trust, _ := v["trust"].(map[string]any)
	if trust == nil {
		trust = map[string]any{}
	}
	trust["bundle"] = map[string]any{"enabled": true, "namespaced": true}
	v["trust"] = trust
	_, err := renderDocs(t, v)
	require.ErrorContains(t, err, "over 63")
}
