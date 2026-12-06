package main

import (
	"bytes"
	"context"
	"errors"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/truvity/cnpg/v2/pkg/dbgrants"
)

type grantsFake struct{ execs []string }

func (g *grantsFake) Exec(_ context.Context, sql string, _ ...any) (any, error) {
	g.execs = append(g.execs, sql)

	return nil, nil
}

func (g *grantsFake) MissingRoles(context.Context, []string) ([]string, error) { return nil, nil }

func (g *grantsFake) DatabaseACL(context.Context, string) ([]string, error) {
	return []string{"d_owner=CTc/d_owner"}, nil
}

func withGrantsConnect(t *testing.T, f func(context.Context) (dbgrants.Conn, func(), error)) {
	t.Helper()

	old := grantsConnect
	grantsConnect = f

	t.Cleanup(func() { grantsConnect = old })
}

func TestGrants_Flags(t *testing.T) {
	var out, errb bytes.Buffer
	assert.Error(t, run(t.Context(), []string{"grants"}, &out, &errb, deps{}), "--database is required")
	assert.Error(t, run(t.Context(), []string{"grants", "--database", "d"}, &out, &errb, deps{}), "--connect is required")
}

func TestGrants_RetriesTheConnection(t *testing.T) {
	fake := &grantsFake{}
	attempts := 0

	withGrantsConnect(t, func(context.Context) (dbgrants.Conn, func(), error) {
		attempts++
		if attempts < 3 {
			return nil, nil, errors.New("database \"d\" does not exist")
		}

		return fake, func() {}, nil
	})

	var out, errb bytes.Buffer
	err := run(t.Context(), []string{"grants", "--database", "d", "--connect", "d_owner", "--connect", "d_app", "--interval", "1ms"}, &out, &errb, deps{})
	require.NoError(t, err)
	assert.Equal(t, 3, attempts)
	assert.Len(t, fake.execs, 2)
	assert.Contains(t, out.String(), "grants applied")
	assert.Contains(t, out.String(), "sql: REVOKE CONNECT, TEMPORARY ON DATABASE \"d\" FROM PUBLIC\n")
	assert.Contains(t, out.String(), "acl before: d_owner=CTc/d_owner\n")
	assert.Contains(t, out.String(), "changed: none\n")
	assert.Contains(t, errb.String(), "retrying")
}

func TestGrants_GivesUp(t *testing.T) {
	withGrantsConnect(t, func(context.Context) (dbgrants.Conn, func(), error) {
		return nil, nil, errors.New("connection refused")
	})

	var out, errb bytes.Buffer
	err := run(t.Context(), []string{"grants", "--database", "d", "--connect", "d_owner", "--timeout", "5ms", "--interval", "1ms"}, &out, &errb, deps{})
	require.Error(t, err)
	assert.Contains(t, err.Error(), "connection refused")
}
