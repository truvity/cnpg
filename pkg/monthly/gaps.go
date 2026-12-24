// Copyright 2026 Truvity B.V.. All rights reserved.
// SPDX-License-Identifier: MIT

package monthly

import (
	"context"
	"errors"
	"fmt"
	"path"
	"strings"
	"time"
)

// A month that was wanted and has no copy must stay visible after its base
// backups have left the source: otherwise the run would turn green over a copy
// that never existed. The destination itself remembers: a manifest per copied
// month, and a marker per month a run failed to copy.

const (
	manifestSuffix = ".json"
	missedSuffix   = ".missed"
)

// MissedKey is the marker of a month that a run could not copy. A later
// manifest of the month supersedes it.
func MissedKey(dst Location, month string) string {
	return dst.dir() + "monthly/" + month + missedSuffix
}

// firstKnownMonth is the earliest month the destination has a manifest or a
// marker of; false when it has none.
func firstKnownMonth(ctx context.Context, s Store, dst Location) (time.Time, bool, error) {
	dir := dst.dir() + "monthly/"

	objects, err := s.List(ctx, dst.Bucket, dir)
	if err != nil {
		return time.Time{}, false, fmt.Errorf("list the copies: %w", err)
	}

	var (
		first time.Time
		found bool
	)

	for _, o := range objects {
		name := strings.TrimPrefix(o.Key, dir)

		ext := path.Ext(name)
		if ext != manifestSuffix && ext != missedSuffix {
			continue
		}

		m, err := time.Parse("2006-01", strings.TrimSuffix(name, ext))
		if err != nil {
			continue
		}

		if !found || m.Before(first) {
			first, found = m, true
		}
	}

	return first, found, nil
}

// markMissed records, once, that the month could not be copied.
func markMissed(ctx context.Context, s Store, dst Location, month string, cause error) error {
	key := MissedKey(dst, month)

	_, err := s.Head(ctx, dst.Bucket, key)
	if err == nil {
		return nil
	}

	if !errors.Is(err, ErrNotFound) {
		return fmt.Errorf("look at the marker of %s: %w", month, err)
	}

	if err := s.Put(ctx, dst.Bucket, key, []byte(cause.Error()+"\n")); err != nil {
		return fmt.Errorf("write the marker of %s: %w", month, err)
	}

	return nil
}
