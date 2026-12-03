// Copyright 2026 Truvity B.V.. All rights reserved.
// SPDX-License-Identifier: MIT

// Package chart_test renders the cnpg-cluster chart and asserts the
// profile postures. The defects that matter here
// render as valid YAML — CNPG defaults enablePDB to TRUE, so merely
// omitting the field on devel silently ships a primary PDB with 0
// allowed disruptions that blocks Karpenter node drains — so the tests
// assert the field is emitted explicitly, not that the manifest parses.
package chart_test

import (
	"os/exec"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"sigs.k8s.io/yaml"
)

// cluster is the sliver of the rendered Cluster these tests assert on.
type (
	cluster struct {
		Kind string `json:"kind"`
		Spec struct {
			Instances         int            `json:"instances"`
			EnablePDB         *bool          `json:"enablePDB"`
			PrimaryLease      map[string]int `json:"primaryLease"`
			SmartShutdown     *int           `json:"smartShutdownTimeout"`
			InheritedMetadata *struct {
				Annotations map[string]string `json:"annotations"`
			} `json:"inheritedMetadata"`
			Affinity struct {
				NodeSelector        map[string]string        `json:"nodeSelector"`
				PodAntiAffinityType string                   `json:"podAntiAffinityType"`
				Tolerations         []map[string]interface{} `json:"tolerations"`
			} `json:"affinity"`
		} `json:"spec"`
	}
)

func renderCluster(t *testing.T, sets ...string) cluster {
	t.Helper()

	args := []string{"template", "pg", ".", "-n", "test", "--set", "clusterName=test-pg", "--set", "namespace=test"}
	for _, s := range sets {
		args = append(args, "--set", s)
	}

	out, err := exec.CommandContext(t.Context(), "helm", args...).CombinedOutput()
	require.NoErrorf(t, err, "helm template failed:\n%s", out)

	for _, doc := range strings.Split(string(out), "\n---") {
		var c cluster
		if err := yaml.Unmarshal([]byte(doc), &c); err != nil {
			continue // helm's leading comments and empty docs
		}

		if c.Kind == "Cluster" {
			return c
		}
	}

	require.FailNow(t, "render produced no Cluster object:\n"+string(out))

	return cluster{}
}

// TestProfilePDB_ExplicitOnBothPostures: enablePDB must be EMITTED on
// both profiles, never omitted — CNPG's server-side default is true, so
// an omitted field on devel resurrects the drain-blocking primary PDB
// this assertion exists to prevent.
func TestProfilePDB_ExplicitOnBothPostures(t *testing.T) {
	devel := renderCluster(t, "profile=devel")
	require.NotNil(t, devel.Spec.EnablePDB, "devel must emit enablePDB explicitly — omission means CNPG's default (true) and a PDB that blocks node drains")
	assert.False(t, *devel.Spec.EnablePDB, "devel posture is no-PDB: a 1-instance cluster has nowhere to fail over, the PDB only stalls node maintenance")
	assert.Equal(t, 1, devel.Spec.Instances)

	prod := renderCluster(t, "profile=prod")
	require.NotNil(t, prod.Spec.EnablePDB, "prod must emit enablePDB explicitly")
	assert.True(t, *prod.Spec.EnablePDB, "prod posture keeps the PDB: 3 instances make eviction survivable via switchover")
	assert.Equal(t, 3, prod.Spec.Instances)
}

// TestKarpenterDoNotDisrupt_DefaultOff: karpenter.doNotDisrupt is off by
// default on BOTH profiles (a prod cluster used to carry the annotation
// unconditionally), so a Karpenter drift or expiry drain evicts the
// instances through the operator's PodDisruptionBudgets after its
// switchover; true puts the annotation back on either profile, and the
// schema refuses anything but a boolean.
func TestKarpenterDoNotDisrupt_DefaultOff(t *testing.T) {
	const key = "karpenter.sh/do-not-disrupt"

	for _, profile := range []string{"devel", "prod"} {
		def := renderCluster(t, "profile="+profile)
		if def.Spec.InheritedMetadata != nil {
			assert.NotContains(t, def.Spec.InheritedMetadata.Annotations, key, "%s: no do-not-disrupt by default", profile)
		}

		on := renderCluster(t, "profile="+profile, "karpenter.doNotDisrupt=true")
		require.NotNil(t, on.Spec.InheritedMetadata, "%s: doNotDisrupt=true renders inheritedMetadata", profile)
		assert.Equal(t, "true", on.Spec.InheritedMetadata.Annotations[key], "%s: doNotDisrupt=true puts the annotation on the instance pods", profile)
	}

	out, err := exec.CommandContext(t.Context(), "helm", "template", "pg", ".", "-n", "test",
		"--set", "clusterName=test-pg", "--set", "namespace=test", "--set", "profile=prod",
		"--set-string", "karpenter.doNotDisrupt=yes").CombinedOutput()
	require.Errorf(t, err, "a non-boolean doNotDisrupt must be refused by the schema:\n%s", out)

	out, err = exec.CommandContext(t.Context(), "helm", "template", "pg", ".", "-n", "test",
		"--set", "clusterName=test-pg", "--set", "namespace=test", "--set", "profile=prod",
		"--set", "karpenter.bogus=true").CombinedOutput()
	require.Errorf(t, err, "an unknown karpenter key must be refused by the schema:\n%s", out)
}

// TestPoolSelector_PlainInput: scheduling.databasePool is a plain input
// with NO profile-aware default (C13: estate facts — a pool name is
// one platform's shape — are inputs, never defaults). Both profiles
// render no nodeSelector until a pool is set; an explicit value pins
// either profile identically.
func TestPoolSelector_PlainInput(t *testing.T) {
	prodDefault := renderCluster(t, "profile=prod")
	assert.Empty(t, prodDefault.Spec.Affinity.NodeSelector, "no default pool on prod — it is an estate fact, an input only")
	assert.Equal(t, "required", prodDefault.Spec.Affinity.PodAntiAffinityType)

	develDefault := renderCluster(t, "profile=devel")
	assert.Empty(t, develDefault.Spec.Affinity.NodeSelector, "devel default has no pool either")
	assert.Empty(t, develDefault.Spec.Affinity.PodAntiAffinityType, "anti-affinity is a prod posture")

	prodPinned := renderCluster(t, "profile=prod", "scheduling.databasePool=database")
	assert.Equal(t, "database", prodPinned.Spec.Affinity.NodeSelector["karpenter.sh/nodepool"], "an explicit pool pins prod")

	develPinned := renderCluster(t, "profile=devel", "scheduling.databasePool=durable")
	assert.Equal(t, "durable", develPinned.Spec.Affinity.NodeSelector["karpenter.sh/nodepool"], "an explicit pool pins the devel profile too")
	assert.Empty(t, develPinned.Spec.Affinity.PodAntiAffinityType, "pinning a pool must not smuggle in the prod anti-affinity")
}

// TestPrimaryLease_SlowByDefault: the primary lease renews every 15 s, not
// every 2 s, to keep the API server's audit log small; null leaves the
// operator's own defaults, and the timings can be set per cluster.
func TestPrimaryLease_SlowByDefault(t *testing.T) {
	want := map[string]int{"leaseDurationSeconds": 60, "renewDeadlineSeconds": 40, "retryPeriodSeconds": 15}
	assert.Equal(t, want, renderCluster(t, "profile=devel").Spec.PrimaryLease)
	assert.Equal(t, want, renderCluster(t, "profile=prod").Spec.PrimaryLease)
	assert.Empty(t, renderCluster(t, "profile=devel", "primaryLease=null").Spec.PrimaryLease, "null renders no primaryLease")

	custom := renderCluster(t, "profile=prod", "primaryLease.leaseDurationSeconds=30", "primaryLease.renewDeadlineSeconds=20", "primaryLease.retryPeriodSeconds=5")
	assert.Equal(t, map[string]int{"leaseDurationSeconds": 30, "renewDeadlineSeconds": 20, "retryPeriodSeconds": 5}, custom.Spec.PrimaryLease)
}

// TestSmartShutdownTimeout_UnsetByDefault: no smartShutdownTimeout unless a
// cluster sets one (the operator's 180 s applies), and a set value renders as
// given, so an install can bound a switchover's time without a writer.
func TestSmartShutdownTimeout_UnsetByDefault(t *testing.T) {
	assert.Nil(t, renderCluster(t, "profile=devel").Spec.SmartShutdown, "unset renders none")
	assert.Nil(t, renderCluster(t, "profile=prod").Spec.SmartShutdown, "unset renders none")

	got := renderCluster(t, "profile=prod", "smartShutdownTimeout=15").Spec.SmartShutdown
	if assert.NotNil(t, got) {
		assert.Equal(t, 15, *got)
	}
}

// TestHardSpread_OverridesProfile: scheduling.hardSpread forces the hard
// placement on devel and the soft one on prod; unset follows the profile.
func TestHardSpread_OverridesProfile(t *testing.T) {
	assert.Equal(t, "required", renderCluster(t, "profile=devel", "instances=3", "scheduling.hardSpread=true").Spec.Affinity.PodAntiAffinityType)
	assert.Empty(t, renderCluster(t, "profile=prod", "scheduling.hardSpread=false").Spec.Affinity.PodAntiAffinityType)
	assert.Equal(t, "required", renderCluster(t, "profile=prod").Spec.Affinity.PodAntiAffinityType)
	assert.Empty(t, renderCluster(t, "profile=devel").Spec.Affinity.PodAntiAffinityType)
}

// TestTolerations_PlainInput: no toleration is hard-coded (C13) — the
// arch taint a previous version always emitted is now something an
// estate opts into via scheduling.tolerations. Setting
// scheduling.databasePool still adds its own matching toleration
// automatically, since that is a mechanical consequence of the pool
// value the caller supplied, not a default this chart invents.
func TestTolerations_PlainInput(t *testing.T) {
	bare := renderCluster(t, "profile=prod")
	assert.Empty(t, bare.Spec.Affinity.Tolerations, "no hard-coded toleration — estate facts are inputs only")

	withPool := renderCluster(t, "profile=prod", "scheduling.databasePool=database")
	require.Len(t, withPool.Spec.Affinity.Tolerations, 1)
	assert.Equal(t, "database", withPool.Spec.Affinity.Tolerations[0]["key"])
	assert.Equal(t, "Equal", withPool.Spec.Affinity.Tolerations[0]["operator"])

	withExtra := renderCluster(t, "profile=prod",
		"scheduling.databasePool=database",
		"scheduling.tolerations[0].key=arch",
		"scheduling.tolerations[0].operator=Exists")
	require.Len(t, withExtra.Spec.Affinity.Tolerations, 2, "the estate's own toleration plus the pool's own")
	assert.Equal(t, "arch", withExtra.Spec.Affinity.Tolerations[0]["key"], "scheduling.tolerations comes first")
	assert.Equal(t, "database", withExtra.Spec.Affinity.Tolerations[1]["key"], "the pool's own toleration is appended after")
}
