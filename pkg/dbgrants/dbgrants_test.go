// Copyright 2026 Truvity B.V.. All rights reserved.
// SPDX-License-Identifier: MIT

package dbgrants_test

import (
	"bytes"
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

func TestDiffACL(t *testing.T) {
	for name, tc := range map[string]struct {
		before, after []string
		want          dbgrants.ACLDiff
		text          string
	}{
		"equal":           {[]string{"a=c/o", "o=CTc/o"}, []string{"a=c/o", "o=CTc/o"}, dbgrants.ACLDiff{}, "none"},
		"order and dupes": {[]string{"o=CTc/o", "a=c/o"}, []string{"a=c/o", "a=c/o", "o=CTc/o"}, dbgrants.ACLDiff{}, "none"},
		"both empty":      {nil, nil, dbgrants.ACLDiff{}, "none"},
		"first run": {
			[]string{"=Tc/o", "o=CTc/o"}, []string{"o=CTc/o", "o_app=c/o", "o_owner=c/o"},
			dbgrants.ACLDiff{Added: []string{"o_app=c/o", "o_owner=c/o"}, Removed: []string{"=Tc/o"}},
			"+o_app=c/o +o_owner=c/o -=Tc/o",
		},
		"privileges changed": {
			[]string{"a=c/o"}, []string{"a=Tc/o"},
			dbgrants.ACLDiff{Added: []string{"a=Tc/o"}, Removed: []string{"a=c/o"}},
			"+a=Tc/o -a=c/o",
		},
	} {
		t.Run(name, func(t *testing.T) {
			d := dbgrants.DiffACL(tc.before, tc.after)
			assert.Equal(t, tc.want, d)
			assert.Equal(t, tc.text, dbgrants.FormatDiff(d))
		})
	}
}

func TestFormatACL(t *testing.T) {
	assert.Equal(t, "(empty)", dbgrants.FormatACL(nil))
	assert.Equal(t, "=Tc/o o=CTc/o", dbgrants.FormatACL([]string{"o=CTc/o", "=Tc/o", "o=CTc/o"}))
}

// aclConn is a fakeConn that also reads the ACL: one answer per call.
type aclConn struct {
	fakeConn
	acls  [][]string
	reads int
	err   error
}

func (a *aclConn) DatabaseACL(context.Context, string) ([]string, error) {
	if a.err != nil {
		return nil, a.err
	}

	acl := a.acls[min(a.reads, len(a.acls)-1)]
	a.reads++

	return acl, nil
}

func TestApply_LogsStatementsAndACLDiff(t *testing.T) {
	c := &aclConn{
		fakeConn: fakeConn{missing: [][]string{nil}},
		acls: [][]string{
			{"=Tc/d_owner", "d_owner=CTc/d_owner"},
			{"d_app=c/d_owner", "d_owner=CTc/d_owner", "d_owner=c/d_owner"},
		},
	}

	var log bytes.Buffer
	err := dbgrants.Apply(t.Context(), c, "d", []string{"d_owner", "d_app"}, dbgrants.Options{Timeout: time.Second, Log: &log})
	require.NoError(t, err)
	assert.Equal(t, 2, c.reads, "the ACL is read before and after")
	assert.Equal(t, `acl before: =Tc/d_owner d_owner=CTc/d_owner
sql: REVOKE CONNECT, TEMPORARY ON DATABASE "d" FROM PUBLIC
sql: GRANT CONNECT ON DATABASE "d" TO "d_app", "d_owner"
acl after: d_app=c/d_owner d_owner=CTc/d_owner d_owner=c/d_owner
changed: +d_app=c/d_owner +d_owner=c/d_owner -=Tc/d_owner
`, log.String())
	t.Log("\n" + log.String())
}

func TestApply_ResyncChangedNone(t *testing.T) {
	acl := []string{"d_app=c/d_owner", "d_owner=CTc/d_owner"}
	c := &aclConn{fakeConn: fakeConn{missing: [][]string{nil}}, acls: [][]string{acl, acl}}

	var log bytes.Buffer
	require.NoError(t, dbgrants.Apply(t.Context(), c, "d", []string{"d_owner", "d_app"}, dbgrants.Options{Timeout: time.Second, Log: &log}))
	assert.Contains(t, log.String(), "\nchanged: none\n")
	t.Log("\n" + log.String())
}

func TestApply_ACLReadError(t *testing.T) {
	c := &aclConn{fakeConn: fakeConn{missing: [][]string{nil}}, err: errors.New("permission denied")}
	err := dbgrants.Apply(t.Context(), c, "d", []string{"d_owner"}, dbgrants.Options{Timeout: time.Second})
	require.Error(t, err)
	assert.Contains(t, err.Error(), "before the grants")
	assert.Empty(t, c.execs, "nothing runs when the ACL cannot be read")
}

func TestApply_WithoutACLReaderStillLogsStatements(t *testing.T) {
	c := &fakeConn{missing: [][]string{nil}}

	var log bytes.Buffer
	require.NoError(t, dbgrants.Apply(t.Context(), c, "d", []string{"d_owner"}, dbgrants.Options{Timeout: time.Second, Log: &log}))
	assert.Contains(t, log.String(), "sql: REVOKE")
	assert.Contains(t, log.String(), "sql: GRANT")
	assert.Contains(t, log.String(), "acl: not read")
}
