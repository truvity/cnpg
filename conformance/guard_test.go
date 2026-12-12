// Copyright 2026 Truvity B.V.. All rights reserved.
// SPDX-License-Identifier: MIT

package conformance_test

import (
	"fmt"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestGuardNamespaces runs the DatabaseRole guard's name and membership rules
// on a real API server: the CEL, the parameter ConfigMap keyed by namespace
// name, and the binding's parameter reference. The shop namespace has an
// entry (conformance/fixtures/platform.values.yaml): prefix shop_, people
// scope shop_people, one platform name that is also an owner. The product
// namespace has none, and TestApproval/4 keeps showing the attribute pins
// hold there.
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

	admitted := func(t *testing.T, manifest, objectName string) {
		t.Helper()

		out, err := s.apply(manifest)
		require.NoError(t, err, "the role was refused:\n%s", out)
		t.Cleanup(func() {
			_, _ = s.run(t.Context(), "", "kubectl", "delete", "databaserole", objectName, "-n", shopNS, "--ignore-not-found", "--wait=false")
		})
	}

	refused := func(t *testing.T, manifest, objectName, want string) {
		t.Helper()

		out, err := s.apply(manifest)
		if err == nil {
			_, _ = s.run(t.Context(), "", "kubectl", "delete", "databaserole", objectName, "-n", shopNS, "--ignore-not-found", "--wait=false")
		}

		require.Error(t, err, "the role was admitted:\n%s", out)
		assert.Contains(t, err.Error(), "cnpg-database-role-guard")
		assert.Contains(t, err.Error(), want)
	}

	t.Run("a role under the prefix is admitted", func(t *testing.T) {
		admitted(t, role("shop-x-owner", "shop_x_owner", ""), "shop-x-owner")
		admitted(t, role("shop-x-app", "shop_x_app", "  inRoles: [shop_x_owner]\n"), "shop-x-app")
	})

	t.Run("a role outside the prefix is refused", func(t *testing.T) {
		refused(t, role("other-x-owner", "other_x_owner", ""), "other-x-owner", "role prefix")
	})

	t.Run("membership of a role outside the prefix is refused", func(t *testing.T) {
		refused(t, role("shop-y-app", "shop_y_app", "  inRoles: [postgres]\n"), "shop-y-app", "role prefix")
		refused(t, role("shop-z-app", "shop_z_app", "  inRoles: [shop_platform]\n"), "shop-z-app", "role prefix")
		refused(t, role("shop-w-app", "shop_w_app", "  inRoles: [pg_read_all_data]\n"), "shop-w-app", "role prefix")
	})

	t.Run("the exact people read role is exempt on its canonical object only", func(t *testing.T) {
		canonical := pgName + "-shop-people-read"

		admitted(t, role(canonical, "shop_people_read", "  inRoles: [pg_read_all_data]\n"), canonical)
		refused(t, role("my-read", "shop_people_read", "  inRoles: [pg_read_all_data]\n"), "my-read", "role prefix")
		refused(t, role(pgName+"-shop-people-admin", "shop_people_admin", "  inRoles: [pg_read_all_data]\n"), pgName+"-shop-people-admin", "role prefix")
	})

	t.Run("a platform name is valid on its canonical object only", func(t *testing.T) {
		canonical := pgName + "-shop-platform"

		admitted(t, role(canonical, "shop_platform", ""), canonical)
		refused(t, role("shop-platform-copy", "shop_platform", ""), "shop-platform-copy", "role prefix")
	})

	t.Run("the attribute pins hold in an opted-in namespace", func(t *testing.T) {
		refused(t, role("shop-su", "shop_su", "  superuser: true\n"), "shop-su", "superuser")
	})
}
