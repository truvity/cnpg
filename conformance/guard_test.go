// Copyright 2026 Truvity B.V.. All rights reserved.
// SPDX-License-Identifier: MIT

package conformance_test

import (
	"fmt"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestGuardNamespaces runs the guard's name, membership and ownership rules on
// a real API server: the CEL of both policies, the parameter ConfigMap keyed
// by namespace name and the bindings' parameter reference. The shop namespace
// has an entry (conformance/fixtures/platform.values.yaml). The product
// namespace has none, and TestApproval/4 keeps showing the attribute pins hold
// there.
func TestGuardNamespaces(t *testing.T) {
	s := gate(t)
	t.Cleanup(func() { s.diagnostics(t) })

	role := func(objectName, roleName, extra string) string {
		return fmt.Sprintf(`apiVersion: postgresql.cnpg.io/v1
kind: DatabaseRole
metadata: {name: %s, namespace: %s}
spec:
  cluster: {name: %s}
  name: %s
  ensure: present
  login: true
%s`, objectName, shopNS, pgName, roleName, extra)
	}

	database := func(objectName, dbName, owner string) string {
		return fmt.Sprintf(`apiVersion: postgresql.cnpg.io/v1
kind: Database
metadata: {name: %s, namespace: %s}
spec:
  cluster: {name: %s}
  name: %s
  owner: %s
`, objectName, shopNS, pgName, dbName, owner)
	}

	remove := func(kind, objectName string) {
		_, _ = s.run(t.Context(), "", "kubectl", "delete", kind, objectName, "-n", shopNS, "--ignore-not-found", "--wait=false")
	}

	admitted := func(t *testing.T, manifest, kind, objectName string) {
		t.Helper()

		out, err := s.apply(manifest)
		require.NoError(t, err, "refused:\n%s", out)
		t.Cleanup(func() { remove(kind, objectName) })
	}

	refused := func(t *testing.T, manifest, kind, objectName, want string) {
		t.Helper()

		out, err := s.apply(manifest)
		if err == nil {
			remove(kind, objectName)
		}

		require.Error(t, err, "admitted:\n%s", out)
		assert.Contains(t, err.Error(), "cnpg-database-role-guard")
		assert.Contains(t, err.Error(), want)
	}

	const dr, db = "databaserole", "database.postgresql.cnpg.io"

	t.Run("a role under the prefix", func(t *testing.T) {
		admitted(t, role("shop-x-owner", "shop_x_owner", ""), dr, "shop-x-owner")
		admitted(t, role("shop-x-app", "shop_x_app", "  inRoles: [shop_x_owner]\n"), dr, "shop-x-app")
	})

	t.Run("a role outside the prefix, or joining one", func(t *testing.T) {
		refused(t, role("other-x-owner", "other_x_owner", ""), dr, "other-x-owner", "role prefix")
		refused(t, role("shop-y-app", "shop_y_app", "  inRoles: [postgres]\n"), dr, "shop-y-app", "role prefix")
		refused(t, role("shop-z-app", "shop_z_app", "  inRoles: [shop_platform]\n"), dr, "shop-z-app", "role prefix")
		refused(t, role("shop-w-app", "shop_w_app", "  inRoles: [pg_read_all_data]\n"), dr, "shop-w-app", "role prefix")
		refused(t, role("shop-su", "shop_su", "  superuser: true\n"), dr, "shop-su", "superuser")
	})

	t.Run("the platform's names on their objects only", func(t *testing.T) {
		people := pgName + "-shop-people-read"
		admitted(t, role(people, "shop_people_read", "  inRoles: [pg_read_all_data]\n"), dr, people)
		refused(t, role("my-read", "shop_people_read", "  inRoles: [pg_read_all_data]\n"), dr, "my-read", "the platform renders")

		slot := pgName + "-role-shop-platform"
		admitted(t, role(slot, "shop_platform", ""), dr, slot)
		refused(t, role("shop-platform-copy", "shop_platform", ""), dr, "shop-platform-copy", "the platform renders")
	})

	t.Run("databases", func(t *testing.T) {
		admitted(t, database("shop-extra", "shop_extra", "shop_x_owner"), db, "shop-extra")
		admitted(t, database(pgName+"-shop-main", "shop_main", "shop_platform"), db, pgName+"-shop-main")
		refused(t, database("shop-main-copy", "shop_main", "shop_platform"), db, "shop-main-copy", "spec.name must start")
		refused(t, database("other-db", "other_db", "shop_x_owner"), db, "other-db", "spec.name must start")
		refused(t, database("shop-pg", "shop_pg", "postgres"), db, "shop-pg", "spec.owner must be")
		refused(t, database("shop-taken", "shop_taken", "shop_platform"), db, "shop-taken", "spec.owner must be")
	})
}
