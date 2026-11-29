// Copyright 2026 Truvity B.V.. All rights reserved.
// SPDX-License-Identifier: MIT

package dbgrants_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/truvity/cnpg/v2/pkg/dbgrants"
)

func TestStatements(t *testing.T) {
	got, err := dbgrants.Statements("keycloak_primary", []string{"keycloak_primary_owner", "keycloak_primary_app", "keycloak_primary_app"})
	require.NoError(t, err)
	assert.Equal(t, []string{
		`REVOKE CONNECT, TEMPORARY ON DATABASE "keycloak_primary" FROM PUBLIC`,
		`GRANT CONNECT ON DATABASE "keycloak_primary" TO "keycloak_primary_app", "keycloak_primary_owner"`,
	}, got, "the roles are deduplicated and sorted, every name quoted")
}

func TestStatements_Quoting(t *testing.T) {
	got, err := dbgrants.Statements(`odd"name`, []string{"a-b"})
	require.NoError(t, err)
	assert.Contains(t, got[0], `"odd""name"`)
	assert.Contains(t, got[1], `"a-b"`)
}

func TestStatements_Refusals(t *testing.T) {
	for name, tc := range map[string]struct {
		db    string
		roles []string
	}{
		"no database":  {"", []string{"a"}},
		"no roles":     {"d", nil},
		"empty role":   {"d", []string{""}},
		"public":       {"d", []string{"PUBLIC"}},
		"public lower": {"d", []string{"public"}},
	} {
		t.Run(name, func(t *testing.T) {
			_, err := dbgrants.Statements(tc.db, tc.roles)
			assert.Error(t, err)
		})
	}
}

type fakeConn struct {
	missing [][]string // one answer per MissingRoles call; the last repeats
	calls   int
	execs   []string
	execErr error
}

func (f *fakeConn) MissingRoles(context.Context, []string) ([]string, error) {
	i := min(f.calls, len(f.missing)-1)
	f.calls++

	return f.missing[i], nil
}

func (f *fakeConn) Exec(_ context.Context, sql string, _ ...any) (any, error) {
	f.execs = append(f.execs, sql)

	return nil, f.execErr
}

func TestApply_WaitsForRoles(t *testing.T) {
	c := &fakeConn{missing: [][]string{{"d_app"}, {"d_app"}, nil}}
	err := dbgrants.Apply(t.Context(), c, "d", []string{"d_owner", "d_app"}, dbgrants.Options{Timeout: time.Second, Interval: time.Millisecond})
	require.NoError(t, err)
	assert.Equal(t, 3, c.calls, "it checks until the operator has created the roles")
	assert.Len(t, c.execs, 2)
}

func TestApply_TimesOut(t *testing.T) {
	c := &fakeConn{missing: [][]string{{"d_app"}}}
	err := dbgrants.Apply(t.Context(), c, "d", []string{"d_owner", "d_app"}, dbgrants.Options{Timeout: 5 * time.Millisecond, Interval: time.Millisecond})
	require.ErrorIs(t, err, dbgrants.ErrRolesMissing)
	assert.Contains(t, err.Error(), "d_app")
	assert.Empty(t, c.execs, "nothing is granted while a role is missing")
}

func TestApply_ExecError(t *testing.T) {
	c := &fakeConn{missing: [][]string{nil}, execErr: errors.New("permission denied")}
	err := dbgrants.Apply(t.Context(), c, "d", []string{"d_owner"}, dbgrants.Options{Timeout: time.Second})
	require.Error(t, err)
	assert.Contains(t, err.Error(), "REVOKE")
	assert.Len(t, c.execs, 1, "it stops at the first failing statement")
}
