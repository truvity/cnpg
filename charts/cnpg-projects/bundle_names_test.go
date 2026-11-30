// Copyright 2026 Truvity B.V.. All rights reserved.
// SPDX-License-Identifier: MIT

package chart_test

import (
	"fmt"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestSharedClustersAcrossNamespaces: three rows of one cluster name
// (primary-pg) in three namespaces, as kernel's shared clusters render them.
// With trust.bundle.namespaced each gets its own cluster-scoped Bundle and its
// Cluster reads its own client-CA Secret; every other cluster-scoped object
// (ClusterIssuer, CertificateRequestPolicy, ClusterRole) is already named
// after the namespace-unique trust name. Without it, the three rows render
// one Bundle name, the collision T3 hit on devel.
func TestSharedClustersAcrossNamespaces(t *testing.T) {
	row := func(ns string, namespaced bool) string {
		return fmt.Sprintf(`
  - values:
      clusterName: primary-pg
      namespace: %s
      profile: devel
      posture: platform
      peopleProject: %s
      bootstrap: {initdb: {database: placeholder, owner: placeholder}}
      roles: [{name: placeholder_app, auth: password, external: true}]
      trust: {bundle: {namespaced: %t}}`, ns, strings.ReplaceAll(ns, "-", "_"), namespaced)
	}
	nss := []string{"dms", "eudi", "url-shortener"}

	render := func(namespaced bool) map[string]map[string]any {
		var b strings.Builder
		b.WriteString("clusters:")
		for _, ns := range nss {
			b.WriteString(row(ns, namespaced))
		}
		return objects(t, ".", b.String()+"\n")
	}

	objs := render(true)
	for _, ns := range nss {
		name := "cnpg-" + ns + "-primary-pg-client-ca"
		require.NotNil(t, objs["Bundle/"+name], "namespace %s has its own Bundle", ns)
		for _, kind := range []string{"ClusterIssuer", "CertificateRequestPolicy"} {
			assert.NotNil(t, objs[kind+"/cnpg-"+ns+"-primary-pg"], "%s of %s is namespace-unique", kind, ns)
		}
		assert.NotNil(t, objs["ClusterRole/cnpg-"+ns+"-primary-pg-policy-use"])
	}
	bundles := 0
	for k := range objs {
		if strings.HasPrefix(k, "Bundle/") {
			bundles++
		}
	}
	assert.Equal(t, len(nss), bundles, "one Bundle per namespace")

	// The default (off) keeps today's name, which three namespaces share.
	off := render(false)
	assert.NotNil(t, off["Bundle/primary-pg-client-ca"], "default name unchanged")
}
