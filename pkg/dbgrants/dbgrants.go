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
	"io"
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

// ACLReader is implemented by a Conn that can read a database's access
// privileges (pg_database.datacl). Apply logs them before and after the
// statements, and their difference, so a run's log shows whether it changed
// any privilege. PGConn implements it.
type ACLReader interface {
	// DatabaseACL returns the database's aclitem entries as text. A NULL
	// datacl (never granted or revoked) is returned as PostgreSQL's default
	// for a database, so a first run's difference is the real one.
	DatabaseACL(ctx context.Context, database string) ([]string, error)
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
	// Log receives one line per statement, before it runs, and the
	// database's ACL before and after with its difference. Nil discards.
	Log io.Writer
}

// ErrRolesMissing is returned when the roles did not all appear in time.
var ErrRolesMissing = errors.New("roles still missing")

// Apply waits until every role exists (the operator reconciles DatabaseRole
// objects on its own schedule), then runs the statements. When c is also an
// ACLReader, it reads the database's ACL before and after and logs the
// difference, or "changed: none" when the statements changed no privilege.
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

	log := o.Log
	if log == nil {
		log = io.Discard
	}

	reader, canRead := c.(ACLReader)

	var before []string

	if canRead {
		if before, err = reader.DatabaseACL(ctx, database); err != nil {
			return fmt.Errorf("reading the ACL of %s before the grants: %w", database, err)
		}

		_, _ = fmt.Fprintf(log, "acl before: %s\n", FormatACL(before))
	}

	for _, s := range stmts {
		_, _ = fmt.Fprintf(log, "sql: %s\n", s)

		if _, err := c.Exec(ctx, s); err != nil {
			return fmt.Errorf("%s: %w", s, err)
		}
	}

	if !canRead {
		_, _ = fmt.Fprintln(log, "acl: not read (the connection cannot read pg_database)")

		return nil
	}

	after, err := reader.DatabaseACL(ctx, database)
	if err != nil {
		return fmt.Errorf("reading the ACL of %s after the grants: %w", database, err)
	}

	_, _ = fmt.Fprintf(log, "acl after: %s\n", FormatACL(after))
	_, _ = fmt.Fprintf(log, "changed: %s\n", FormatDiff(DiffACL(before, after)))

	return nil
}

// ACLDiff is the difference of two ACLs: the aclitem entries only in the
// second (Added) and only in the first (Removed), each sorted. An entry whose
// privileges changed shows as one removed and one added.
type ACLDiff struct {
	Added   []string
	Removed []string
}

// Empty reports whether the two ACLs held the same entries.
func (d ACLDiff) Empty() bool { return len(d.Added) == 0 && len(d.Removed) == 0 }

// DiffACL compares two ACLs as sets of aclitem text, ignoring order and
// duplicates.
func DiffACL(before, after []string) ACLDiff {
	b := sortedSet(before)
	a := sortedSet(after)

	var d ACLDiff

	for _, x := range a {
		if _, found := slices.BinarySearch(b, x); !found {
			d.Added = append(d.Added, x)
		}
	}

	for _, x := range b {
		if _, found := slices.BinarySearch(a, x); !found {
			d.Removed = append(d.Removed, x)
		}
	}

	return d
}

// FormatACL renders an ACL as its sorted entries, or "(empty)".
func FormatACL(acl []string) string {
	s := sortedSet(acl)
	if len(s) == 0 {
		return "(empty)"
	}

	return strings.Join(s, " ")
}

// FormatDiff renders a difference as "none", or as "+<item>" and "-<item>"
// entries, added first.
func FormatDiff(d ACLDiff) string {
	if d.Empty() {
		return "none"
	}

	parts := make([]string, 0, len(d.Added)+len(d.Removed))

	for _, x := range d.Added {
		parts = append(parts, "+"+x)
	}

	for _, x := range d.Removed {
		parts = append(parts, "-"+x)
	}

	return strings.Join(parts, " ")
}

func sortedSet(xs []string) []string {
	s := slices.Clone(xs)
	slices.Sort(s)

	return slices.Compact(s)
}

// PGConn adapts a pgx connection to Conn.
type PGConn struct{ *pgx.Conn }

// Exec runs one statement.
func (p PGConn) Exec(ctx context.Context, sql string, args ...any) (any, error) {
	return p.Conn.Exec(ctx, sql, args...)
}

// DatabaseACL reads pg_database.datacl of database as text, with a NULL
// datacl replaced by PostgreSQL's default for a database (acldefault).
func (p PGConn) DatabaseACL(ctx context.Context, database string) ([]string, error) {
	var acl []string

	err := p.QueryRow(ctx,
		"SELECT coalesce(datacl, acldefault('d', datdba))::text[] FROM pg_database WHERE datname = $1",
		database).Scan(&acl)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, fmt.Errorf("database %s not found", database)
	}

	return acl, err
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
