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

// runMonthlyCopy makes sure the destination archive holds one base backup of
// the month with its WAL. It fails, so that its Job fails, while it does not.
func runMonthlyCopy(ctx context.Context, args []string, stdout, stderr io.Writer, store monthly.Store) error {
	fs := flag.NewFlagSet("monthly-copy", flag.ContinueOnError)
	fs.SetOutput(stderr)
	var (
		source      = fs.String("source", "", "s3://<bucket>/<path> of the source archive (required)")
		destination = fs.String("destination", "", "s3://<bucket>/<path> of the long-kept archive (required)")
		serverName  = fs.String("server-name", "", "barman server name, generation suffix included (required)")
		month       = fs.String("month", "", "month to keep, YYYY-MM (default: the current one, UTC)")
		region      = fs.String("region", "", "region of the buckets (default: AWS_REGION)")
		endpoint    = fs.String("endpoint-url", "", "S3 endpoint URL (default: AWS)")
	)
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
	o := monthly.Options{Month: *month}
	if o.Month == "" {
		o.Month = now.Format("2006-01")
	}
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
	res, err := monthly.Run(ctx, store, o, now)
	if err != nil {
		return fmt.Errorf("monthly copy of %s: %w", o.Month, err)
	}
	state := "copied"
	if res.AlreadyPresent {
		state = "already present and complete"
	}
	_, _ = fmt.Fprintf(stdout, "monthly copy of %s %s: backup %s, WAL %s to %s, %d objects, %d bytes\n",
		o.Month, state, res.Manifest.BackupID, res.Manifest.BeginWAL, res.Manifest.EndWAL, len(res.Manifest.Objects), res.Manifest.Bytes)
	return nil
}
