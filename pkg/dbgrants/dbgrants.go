// Copyright 2026 Truvity B.V.. All rights reserved.
// SPDX-License-Identifier: MIT

// Package dbgrants applies the database-level grants of one database in a
// cluster several databases share: no role may connect to it, or create
// temporary objects in it, unless it is one of the database's own roles.
//
// PostgreSQL gives CONNECT and TEMPORARY on every new database to PUBLIC,
// so in a shared cluster every login role could otherwise open every other
// database. The statements are idempotent and are run by the database's
// owner, which holds those privileges with grant option; no superuser is
// needed. Schema-level grants (tables, sequences, default privileges) are
// not this package's: they belong to the application's own migration.
package dbgrants

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
)

// Conn is the part of a pgx connection Apply uses.
type Conn interface {
	Exec(ctx context.Context, sql string, args ...any) (any, error)
	MissingRoles(ctx context.Context, roles []string) ([]string, error)
}

// Statements are the grants of database for its own roles, in order: the
// REVOKE from PUBLIC, then one GRANT CONNECT naming every role. Names are
// quoted identifiers; roles are deduplicated and sorted so the output is
// stable.
func Statements(database string, roles []string) ([]string, error) {
	if database == "" {
		return nil, errors.New("a database is required")
	}

	if len(roles) == 0 {
		return nil, errors.New("at least one role is required: a database nobody may connect to is a mistake, not a grant")
	}

	own := slices.Clone(roles)
	slices.Sort(own)
	own = slices.Compact(own)

	quoted := make([]string, 0, len(own))

	for _, r := range own {
		if r == "" {
			return nil, errors.New("a role name is empty")
		}

		if strings.EqualFold(r, "public") {
			return nil, errors.New("PUBLIC is not one of a database's own roles")
		}

		quoted = append(quoted, pgx.Identifier{r}.Sanitize())
	}

	db := pgx.Identifier{database}.Sanitize()

	return []string{
		fmt.Sprintf("REVOKE CONNECT, TEMPORARY ON DATABASE %s FROM PUBLIC", db),
		fmt.Sprintf("GRANT CONNECT ON DATABASE %s TO %s", db, strings.Join(quoted, ", ")),
	}, nil
}

// Options bound Apply's wait for the roles.
type Options struct {
	// Timeout is how long Apply waits for every role to exist.
	Timeout time.Duration
	// Interval is the pause between two checks.
	Interval time.Duration
}

// ErrRolesMissing is returned when the roles did not all appear in time.
var ErrRolesMissing = errors.New("roles still missing")

// Apply waits until every role exists (the operator reconciles DatabaseRole
// objects on its own schedule), then runs the statements.
func Apply(ctx context.Context, c Conn, database string, roles []string, o Options) error {
	stmts, err := Statements(database, roles)
	if err != nil {
		return err
	}

	if o.Interval <= 0 {
		o.Interval = 5 * time.Second
	}

	deadline := time.Now().Add(o.Timeout)

	for {
		missing, err := c.MissingRoles(ctx, roles)
		if err != nil {
			return fmt.Errorf("listing roles: %w", err)
		}

		if len(missing) == 0 {
			break
		}

		if !time.Now().Before(deadline) {
			return fmt.Errorf("%w after %s: %s", ErrRolesMissing, o.Timeout, strings.Join(missing, ", "))
		}

		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(o.Interval):
		}
	}

	for _, s := range stmts {
		if _, err := c.Exec(ctx, s); err != nil {
			return fmt.Errorf("%s: %w", s, err)
		}
	}

	return nil
}

// PGConn adapts a pgx connection to Conn.
type PGConn struct{ *pgx.Conn }

// Exec runs one statement.
func (p PGConn) Exec(ctx context.Context, sql string, args ...any) (any, error) {
	return p.Conn.Exec(ctx, sql, args...)
}

// MissingRoles lists the roles that do not exist yet, sorted.
func (p PGConn) MissingRoles(ctx context.Context, roles []string) ([]string, error) {
	rows, err := p.Query(ctx, "SELECT rolname FROM pg_roles WHERE rolname = ANY($1)", roles)
	if err != nil {
		return nil, err
	}

	found, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		return nil, err
	}

	var missing []string

	for _, r := range roles {
		if !slices.Contains(found, r) {
			missing = append(missing, r)
		}
	}

	slices.Sort(missing)

	return slices.Compact(missing), nil
}
