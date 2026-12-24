// Copyright 2026 Truvity B.V.. All rights reserved.
// SPDX-License-Identifier: MIT

package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"time"

	"github.com/truvity/cnpg/v2/pkg/guard"
	"github.com/truvity/cnpg/v2/pkg/monthly"
)

// runMonthlyCopy makes sure the destination archive holds one base backup with
// its WAL for --month, or, without it, for every month from the source's oldest
// base backup to the current one. It fails, so that its Job fails, while any of
// them is missing.
func runMonthlyCopy(ctx context.Context, args []string, stdout, stderr io.Writer, store monthly.Store) error {
	fs := flag.NewFlagSet("monthly-copy", flag.ContinueOnError)
	fs.SetOutput(stderr)
	var (
		source      = fs.String("source", "", "s3://<bucket>/<path> of the source archive (required)")
		destination = fs.String("destination", "", "s3://<bucket>/<path> of the long-kept archive (required)")
		serverName  = fs.String("server-name", "", "barman server name, generation suffix included (required)")
		month       = fs.String("month", "", "only this month, YYYY-MM (default: every month since the source's oldest base backup)")
		region      = fs.String("region", "", "region of the buckets (default: AWS_REGION)")
		endpoint    = fs.String("endpoint-url", "", "S3 endpoint URL (default: AWS)")
	)
	var accepted []string
	fs.Func("accept-missing", "a month, YYYY-MM, whose missing copy no longer fails the run (repeatable)", func(v string) error {
		if _, err := time.Parse("2006-01", v); err != nil {
			return fmt.Errorf("want YYYY-MM, got %q", v)
		}
		accepted = append(accepted, v)
		return nil
	})
	if err := fs.Parse(args); err != nil {
		return err
	}
	if fs.NArg() > 0 {
		return fmt.Errorf("unexpected arguments: %v", fs.Args())
	}
	if *source == "" || *destination == "" || *serverName == "" {
		return errors.New("--source, --destination and --server-name are required")
	}
	now := time.Now().UTC()
	o := monthly.Options{Month: *month, Accepted: accepted, Logf: func(format string, args ...any) {
		_, _ = fmt.Fprintf(stderr, format+"\n", args...)
	}}
	for _, l := range []struct {
		url string
		to  *monthly.Location
	}{{*source, &o.Source}, {*destination, &o.Destination}} {
		bucket, path, err := guard.ParseDestination(l.url)
		if err != nil {
			return err
		}
		*l.to = monthly.Location{Bucket: bucket, Path: path, ServerName: *serverName}
	}
	if store == nil {
		s, err := monthly.NewS3Store(ctx, *region, *endpoint)
		if err != nil {
			return err
		}
		store = s
	}
	var results []*monthly.Result
	var err error
	if o.Month == "" {
		results, err = monthly.RunDue(ctx, store, o, now)
	} else {
		var res *monthly.Result
		if res, err = monthly.Run(ctx, store, o, now); err == nil {
			results = append(results, res)
		} else {
			err = fmt.Errorf("month %s: %w", o.Month, err)
		}
	}
	for _, res := range results {
		state := "copied"
		if res.AlreadyPresent {
			state = "already present and complete"
		}
		m := res.Manifest
		_, _ = fmt.Fprintf(stdout, "monthly copy of %s %s: backup %s, WAL %s to %s, %d objects, %d bytes\n",
			m.Month, state, m.BackupID, m.BeginWAL, m.EndWAL, len(m.Objects), m.Bytes)
	}
	if err != nil {
		return fmt.Errorf("monthly copy: %w", err)
	}
	return nil
}
