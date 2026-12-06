package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/truvity/cnpg/v2/pkg/dbgrants"
)

// grantsConnect opens the connection `grants` runs on; tests replace it.
// The connection settings are libpq's environment (PGHOST, PGPORT,
// PGDATABASE, PGUSER, PGPASSWORD, PGSSLMODE, PGSSLROOTCERT, PGSSLCERT,
// PGSSLKEY), which the cnpg-database chart's Job sets.
var grantsConnect = func(ctx context.Context) (dbgrants.Conn, func(), error) {
	cfg, err := pgx.ParseConfig("")
	if err != nil {
		return nil, nil, fmt.Errorf("connection settings from the PG* environment: %w", err)
	}

	conn, err := pgx.ConnectConfig(ctx, cfg)
	if err != nil {
		return nil, nil, err
	}

	return dbgrants.PGConn{Conn: conn}, func() { _ = conn.Close(context.Background()) }, nil
}

// runGrants applies the database-level grants of one database: CONNECT and
// TEMPORARY revoked from PUBLIC, CONNECT granted to the database's own
// roles. It runs as the database's owner and retries the connection while
// the database or the owner role does not exist yet.
func runGrants(ctx context.Context, args []string, stdout, stderr io.Writer) error {
	fs := flag.NewFlagSet("grants", flag.ContinueOnError)
	fs.SetOutput(stderr)

	var roles phaseList

	var (
		database = fs.String("database", "", "the database (required)")
		timeout  = fs.Duration("timeout", 10*time.Minute, "how long to wait for the database and its roles")
		interval = fs.Duration("interval", 5*time.Second, "the pause between two attempts")
	)

	fs.Var(&roles, "connect", "a role that may connect (repeatable; at least one)")

	if err := fs.Parse(args); err != nil {
		return err
	}

	if *database == "" {
		return errors.New("--database is required")
	}

	if len(roles) == 0 {
		return errors.New("--connect is required: name the database's own roles")
	}

	deadline := time.Now().Add(*timeout)

	var (
		conn      dbgrants.Conn
		closeConn func()
		err       error
	)

	for {
		conn, closeConn, err = grantsConnect(ctx)
		if err == nil {
			break
		}

		if !time.Now().Before(deadline) {
			return fmt.Errorf("connecting to %s for %s: %w", *database, *timeout, err)
		}

		_, _ = fmt.Fprintf(stderr, "not connected yet (%v); retrying\n", err)

		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(*interval):
		}
	}
	defer closeConn()

	if err := dbgrants.Apply(ctx, conn, *database, roles, dbgrants.Options{Timeout: time.Until(deadline), Interval: *interval, Log: stdout}); err != nil {
		return err
	}

	_, _ = fmt.Fprintf(stdout, "grants applied: %s, CONNECT for %v only\n", *database, []string(roles))

	return nil
}
