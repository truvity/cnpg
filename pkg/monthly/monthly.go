// Copyright 2026 Truvity B.V.. All rights reserved.
// SPDX-License-Identifier: MIT

// Package monthly copies ONE completed base backup of a barman-cloud archive,
// with exactly the WAL that makes it consistent, into a second archive that is
// kept for years. The copy is a barman archive of its own (base/<id>/, wals/),
// so a restore from it needs nothing from the source: recovery replays the WAL
// up to the backup's end and stops there.
//
// Only backups and WAL already written are read; nothing is deleted, and the
// writer needs no delete right. See docs/monthly-copy.md.
package monthly

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"path"
	"slices"
	"strconv"
	"strings"
	"time"
)

// Object is one object of a store.
type Object struct {
	Key  string `json:"key"`
	Size int64  `json:"size"`
}

// ErrNotFound is returned by Store.Head and Store.Get for an absent object.
var ErrNotFound = errors.New("object not found")

// Store is the object storage a copy reads and writes. Copy is a server-side
// copy, so the bytes never pass through the caller.
type Store interface {
	// List returns every object under prefix, at any depth.
	List(ctx context.Context, bucket, prefix string) ([]Object, error)
	// Head returns the size of one object, or ErrNotFound.
	Head(ctx context.Context, bucket, key string) (int64, error)
	Get(ctx context.Context, bucket, key string) ([]byte, error)
	Put(ctx context.Context, bucket, key string, body []byte) error
	Copy(ctx context.Context, srcBucket, srcKey, dstBucket, dstKey string, size int64) error
}

// Location is a barman server directory: s3://Bucket/Path/ServerName/.
type Location struct {
	Bucket     string
	Path       string
	ServerName string
}

func (l Location) dir() string { return path.Join(l.Path, l.ServerName) + "/" }

// Options of one run.
type Options struct {
	Source      Location
	Destination Location
	// Month is the calendar month (UTC) whose first restorable completed base
	// backup is kept, as YYYY-MM. RunDue sets it itself.
	Month string
	// Accepted are months (YYYY-MM) whose missing copy no longer fails RunDue.
	Accepted []string
	// Logf receives why a backup was passed over, and warnings (default:
	// discarded).
	Logf func(format string, args ...any)
}

func (o Options) logf(format string, args ...any) {
	if o.Logf != nil {
		o.Logf(format, args...)
	}
}

// errNotRestorable marks a completed backup whose copy would not restore. The
// month's next completed backup is tried instead.
var errNotRestorable = errors.New("not restorable")

// Manifest is what a finished copy records, at
// <server>/monthly/<YYYY-MM>.json of the destination.
type Manifest struct {
	Month    string    `json:"month"`
	BackupID string    `json:"backupID"`
	BeginWAL string    `json:"beginWAL"`
	EndWAL   string    `json:"endWAL"`
	Objects  []Object  `json:"objects"`
	Bytes    int64     `json:"bytes"`
	CopiedAt time.Time `json:"copiedAt"`
}

// Result says what a run did.
type Result struct {
	Manifest Manifest
	// AlreadyPresent is true when the month's copy was there and only checked.
	AlreadyPresent bool
}

// ManifestKey is the key of a month's manifest in the destination.
func ManifestKey(dst Location, month string) string {
	return dst.dir() + "monthly/" + month + ".json"
}

// DueMonths are the months a copy is wanted for: every month up to the current
// one, from the oldest base backup the source still holds or the first month
// the destination knows of, whichever is earlier. held is the first month the
// source still holds: an earlier month can no longer be copied.
func DueMonths(ctx context.Context, s Store, o Options, now time.Time) (months []string, held string, err error) {
	base := o.Source.dir() + "base/"

	objects, err := s.List(ctx, o.Source.Bucket, base)
	if err != nil {
		return nil, "", fmt.Errorf("list base backups: %w", err)
	}

	current := time.Date(now.UTC().Year(), now.UTC().Month(), 1, 0, 0, 0, 0, time.UTC)
	oldest := current

	for _, o := range objects {
		rel := strings.TrimPrefix(o.Key, base)
		if len(rel) < 6 {
			continue
		}

		if m, err := time.Parse("200601", rel[:6]); err == nil && m.Before(oldest) {
			oldest = m
		}
	}

	held = oldest.Format("2006-01")

	first, ok, err := firstKnownMonth(ctx, s, o.Destination)
	if err != nil {
		return nil, "", err
	}

	if ok && first.Before(oldest) {
		oldest = first
	}

	for m := oldest; !m.After(current); m = m.AddDate(0, 1, 0) {
		months = append(months, m.Format("2006-01"))
	}

	return months, held, nil
}

// RunDue runs every one of DueMonths, the oldest first (it expires first). A
// month that fails does not stop the others; the error names each, so the Job
// fails while any month has no copy, also after the source has dropped it. A
// month in Options.Accepted is still tried but does not fail the run.
func RunDue(ctx context.Context, s Store, o Options, now time.Time) ([]*Result, error) {
	months, held, err := DueMonths(ctx, s, o, now)
	if err != nil {
		return nil, err
	}

	var (
		results []*Result
		errs    []error
	)

	for _, month := range months {
		o.Month = month

		res, err := Run(ctx, s, o, now)
		if err == nil {
			results = append(results, res)

			continue
		}

		if slices.Contains(o.Accepted, month) {
			o.logf("month %s: accepted as missing: %v", month, err)

			continue
		}

		if markErr := markMissed(ctx, s, o.Destination, month, err); markErr != nil {
			errs = append(errs, markErr)
		}

		if month < held {
			err = fmt.Errorf("the source no longer holds it, so no copy can be made any more (accept the loss with --accept-missing=%s): %w", month, err)
		}

		errs = append(errs, fmt.Errorf("month %s: %w", month, err))
	}

	return results, errors.Join(errs...)
}

// Run makes sure the destination holds the month's copy: it checks the one that
// is there, or makes it, going on from whatever an interrupted run left there.
// It fails when the source has no completed base backup of the month that can
// be restored.
func Run(ctx context.Context, s Store, o Options, now time.Time) (*Result, error) {
	if _, err := time.Parse("2006-01", o.Month); err != nil {
		return nil, fmt.Errorf("month %q: want YYYY-MM", o.Month)
	}

	switch {
	case o.Source.Bucket == "" || o.Destination.Bucket == "":
		return nil, errors.New("a source and a destination bucket are required")
	case o.Source.ServerName == "" || o.Destination.ServerName == "":
		return nil, errors.New("a server name is required")
	case o.Source.Bucket == o.Destination.Bucket && o.Source.dir() == o.Destination.dir():
		return nil, errors.New("the destination is the source")
	}

	if m, err := check(ctx, s, o.Destination, o.Month); err == nil {
		return &Result{Manifest: *m, AlreadyPresent: true}, nil
	} else if !errors.Is(err, ErrNotFound) {
		return nil, fmt.Errorf("check the copy of %s: %w", o.Month, err)
	}

	b, objects, err := selectBackup(ctx, s, o)
	if err != nil {
		return nil, err
	}

	m := Manifest{Month: o.Month, BackupID: b.id, BeginWAL: b.beginWAL, EndWAL: b.endWAL, CopiedAt: now.UTC()}

	for _, src := range objects {
		rel := strings.TrimPrefix(src.Key, o.Source.dir())
		dst := o.Destination.dir() + rel

		if err := copyOnce(ctx, s, o, src, dst); err != nil {
			return nil, fmt.Errorf("copy %s: %w", rel, err)
		}

		m.Objects = append(m.Objects, Object{Key: dst, Size: src.Size})
		m.Bytes += src.Size
	}

	// A history file the source has expired may be in the destination from an
	// earlier month.
	for _, tl := range b.lostHistory {
		name := historyName(o.Destination, tl)

		kept, err := s.List(ctx, o.Destination.Bucket, name)
		if err != nil {
			return nil, fmt.Errorf("list %s: %w", name, err)
		}

		m.Objects = append(m.Objects, kept...)
		for _, k := range kept {
			m.Bytes += k.Size
		}

		if len(kept) == 0 && tl == b.timeline {
			o.logf("warning: timeline %d has no history file in the source or the destination; the copy restores without it", tl)
		}
	}

	if err := verify(ctx, s, o.Destination.Bucket, m.Objects, false); err != nil {
		return nil, fmt.Errorf("verify the copy: %w", err)
	}

	body, err := json.Marshal(m)
	if err != nil {
		return nil, fmt.Errorf("manifest: %w", err)
	}

	if err := s.Put(ctx, o.Destination.Bucket, ManifestKey(o.Destination, o.Month), body); err != nil {
		return nil, fmt.Errorf("write the manifest: %w", err)
	}

	return &Result{Manifest: m}, nil
}

// copyOnce copies one object unless the destination already holds it with the
// same size: every write there is a new version kept under its lock for years,
// and an interrupted run goes on instead of starting over. The size is what is
// compared, because a server-side copy of an encrypted or multipart object does
// not keep the ETag. An archive never rewrites a finished object.
func copyOnce(ctx context.Context, s Store, o Options, src Object, dst string) error {
	size, err := s.Head(ctx, o.Destination.Bucket, dst)

	switch {
	case err == nil && size == src.Size:
		return nil
	case err != nil && !errors.Is(err, ErrNotFound):
		return fmt.Errorf("look at the destination: %w", err)
	}

	return s.Copy(ctx, o.Source.Bucket, src.Key, o.Destination.Bucket, dst, src.Size)
}

// check reads a month's manifest and proves every object it names is there with
// its size. ErrNotFound means there is no manifest; an object the manifest
// names and the bucket lacks is an error of its own.
func check(ctx context.Context, s Store, dst Location, month string) (*Manifest, error) {
	body, err := s.Get(ctx, dst.Bucket, ManifestKey(dst, month))
	if err != nil {
		return nil, err
	}

	var m Manifest
	if err := json.Unmarshal(body, &m); err != nil {
		return nil, fmt.Errorf("manifest: %w", err)
	}

	if m.Month != month || len(m.Objects) == 0 {
		return nil, fmt.Errorf("manifest of %s is empty or names another month (%q)", month, m.Month)
	}

	// A history file is shared by every month of its timeline and written
	// once, so it expires before the later months that name it; a restore
	// does not need it.
	if err := verify(ctx, s, dst.Bucket, m.Objects, true); err != nil {
		// Not ErrNotFound: the caller must not copy over a damaged month
		// silently.
		return nil, fmt.Errorf("damaged copy: %v", err)
	}

	return &m, nil
}

func verify(ctx context.Context, s Store, bucket string, objects []Object, historyMayBeGone bool) error {
	for _, o := range objects {
		size, err := s.Head(ctx, bucket, o.Key)
		if errors.Is(err, ErrNotFound) && historyMayBeGone && strings.Contains(path.Base(o.Key), ".history") {
			continue
		}

		if err != nil {
			return fmt.Errorf("%s: %w", o.Key, err)
		}

		if size != o.Size {
			return fmt.Errorf("%s: %d bytes, want %d", o.Key, size, o.Size)
		}
	}

	return nil
}

type backup struct {
	id       string
	beginWAL string
	endWAL   string
	timeline uint32
	segSize  uint64
	files    []Object
	// lostHistory are the timelines whose history file the source lacks.
	lostHistory []uint32
}

// selectBackup returns the earliest completed base backup whose id (barman's
// YYYYMMDDTHHMMSS start time) lies in the month and whose copy would restore,
// with the objects to copy in the order to copy them: the WAL first and
// backup.info last. barman lists a backup by its backup.info, so a copy that
// stops half way is never seen as a backup.
func selectBackup(ctx context.Context, s Store, o Options) (*backup, []Object, error) {
	src := o.Source
	base := src.dir() + "base/"
	want := strings.ReplaceAll(o.Month, "-", "")

	objects, err := s.List(ctx, src.Bucket, base+want)
	if err != nil {
		return nil, nil, fmt.Errorf("list base backups: %w", err)
	}

	byID := map[string][]Object{}

	for _, object := range objects {
		id, _, ok := strings.Cut(strings.TrimPrefix(object.Key, base), "/")
		if ok {
			byID[id] = append(byID[id], object)
		}
	}

	ids := make([]string, 0, len(byID))
	for id := range byID {
		ids = append(ids, id)
	}

	slices.Sort(ids)

	var passed []error

	for _, id := range ids {
		body, err := s.Get(ctx, src.Bucket, base+id+"/backup.info")
		if errors.Is(err, ErrNotFound) {
			continue // still being written, or failed
		}

		if err != nil {
			return nil, nil, fmt.Errorf("read backup.info of %s: %w", id, err)
		}

		info := parseInfo(string(body))
		if info["status"] != "DONE" {
			continue
		}

		b := &backup{id: id, beginWAL: info["begin_wal"], endWAL: info["end_wal"], files: byID[id], segSize: 16 << 20}

		if v, err := strconv.ParseUint(info["xlog_segment_size"], 10, 64); err == nil && v > 0 {
			b.segSize = v
		}

		list, err := backupObjects(ctx, s, src, b)
		if errors.Is(err, errNotRestorable) {
			o.logf("backup %s passed over: %v", id, err)
			passed = append(passed, fmt.Errorf("backup %s: %w", id, err))

			continue
		}

		if err != nil {
			return nil, nil, fmt.Errorf("backup %s: %w", id, err)
		}

		return b, list, nil
	}

	if len(passed) > 0 {
		return nil, nil, fmt.Errorf("no completed base backup in %s can be restored: %w", o.Month, errors.Join(passed...))
	}

	return nil, nil, fmt.Errorf("no completed base backup in %s", o.Month)
}

// backupObjects lists what a restorable copy of one completed backup holds, in
// copy order, and sets the backup's timeline.
func backupObjects(ctx context.Context, s Store, src Location, b *backup) ([]Object, error) {
	if len(b.beginWAL) != 24 || len(b.endWAL) != 24 {
		return nil, fmt.Errorf("%w: begin_wal %q and end_wal %q are not WAL segment names", errNotRestorable, b.beginWAL, b.endWAL)
	}

	if b.beginWAL[:8] != b.endWAL[:8] {
		return nil, fmt.Errorf("%w: it spans a timeline switch (%s to %s)", errNotRestorable, b.beginWAL, b.endWAL)
	}

	tl, err := strconv.ParseUint(b.beginWAL[:8], 16, 32)
	if err != nil {
		return nil, fmt.Errorf("%w: timeline of %q: %v", errNotRestorable, b.beginWAL, err)
	}

	b.timeline = uint32(tl)
	dir := src.dir() + "base/" + b.id + "/"

	var (
		files []Object
		info  *Object
		data  bool
	)

	for i := range b.files {
		name := strings.TrimPrefix(b.files[i].Key, dir)
		if name == "backup.info" {
			info = &b.files[i]

			continue
		}

		data = data || strings.HasPrefix(name, "data")
		files = append(files, b.files[i])
	}

	if info == nil || !data {
		return nil, fmt.Errorf("%w: backup.info or the data files are missing", errNotRestorable)
	}

	wal, err := walObjects(ctx, s, src, b)
	if err != nil {
		return nil, fmt.Errorf("WAL: %w", err)
	}

	history, lost, err := historyObjects(ctx, s, src, b.timeline)
	b.lostHistory = lost

	if err != nil {
		return nil, fmt.Errorf("timeline history: %w", err)
	}

	return append(slices.Concat(wal, history, files), *info), nil
}

// parseInfo reads barman's key=value backup.info.
func parseInfo(body string) map[string]string {
	out := map[string]string{}
	sc := bufio.NewScanner(strings.NewReader(body))
	// The tablespace and file lists are single long lines.
	sc.Buffer(make([]byte, 64<<10), 8<<20)

	for sc.Scan() {
		if k, v, ok := strings.Cut(sc.Text(), "="); ok {
			out[k] = v
		}
	}

	return out
}

// Segments names every WAL segment from begin to end, both included, on one
// timeline.
func Segments(begin, end string, segSize uint64) ([]string, error) {
	if segSize == 0 || (1<<32)%segSize != 0 {
		return nil, fmt.Errorf("WAL segment size %d", segSize)
	}

	perLog := uint64(1<<32) / segSize

	number := func(name string) (uint64, error) {
		if len(name) != 24 {
			return 0, fmt.Errorf("%q is not a WAL segment name", name)
		}

		log, err := strconv.ParseUint(name[8:16], 16, 32)
		if err != nil {
			return 0, fmt.Errorf("%q: %w", name, err)
		}

		seg, err := strconv.ParseUint(name[16:], 16, 32)
		if err != nil || seg >= perLog {
			return 0, fmt.Errorf("%q is not a segment of size %d", name, segSize)
		}

		return log*perLog + seg, nil
	}

	first, err := number(begin)
	if err != nil {
		return nil, err
	}

	last, err := number(end)
	if err != nil {
		return nil, err
	}

	// A base backup that needs more than this is not one to copy blindly.
	const most = 100_000
	if last < first || last-first >= most || begin[:8] != end[:8] {
		return nil, fmt.Errorf("WAL range %s to %s", begin, end)
	}

	out := make([]string, 0, last-first+1)
	for n := first; n <= last; n++ {
		out = append(out, fmt.Sprintf("%s%08X%08X", begin[:8], n/perLog, n%perLog))
	}

	return out, nil
}

// walObjects finds every segment of the backup, compressed or not.
func walObjects(ctx context.Context, s Store, src Location, b *backup) ([]Object, error) {
	segments, err := Segments(b.beginWAL, b.endWAL, b.segSize)
	if err != nil {
		return nil, fmt.Errorf("%w: %v", errNotRestorable, err)
	}

	listed := map[string]map[string]Object{}
	out := make([]Object, 0, len(segments))

	for _, seg := range segments {
		dir := src.dir() + "wals/" + seg[:16] + "/"

		if listed[dir] == nil {
			objects, err := s.List(ctx, src.Bucket, dir)
			if err != nil {
				return nil, fmt.Errorf("list %s: %w", dir, err)
			}

			m := map[string]Object{}

			for _, o := range objects {
				name := strings.TrimPrefix(o.Key, dir)
				stem, ext, _ := strings.Cut(name, ".")
				// <segment>.<offset>.backup and <segment>.partial are not the
				// segment.
				if len(stem) == 24 && !strings.Contains(ext, ".") && ext != "partial" && ext != "backup" {
					m[stem] = o
				}
			}

			listed[dir] = m
		}

		o, ok := listed[dir][seg]
		if !ok {
			return nil, fmt.Errorf("%w: segment %s is not archived", errNotRestorable, seg)
		}

		out = append(out, o)
	}

	return out, nil
}

func historyName(l Location, timeline uint32) string {
	return fmt.Sprintf("%swals/%08X.history", l.dir(), timeline)
}

// historyObjects are the timeline history files the source holds up to the
// backup's timeline, and the timelines it holds none of. None is required: a
// backup starts in a segment of its own timeline, and PostgreSQL recovers it
// without a history file (conformance, TestBackupAndRestore). A server
// directory that began by recovery never held the older ones, and an
// archive's lifecycle expires a history file like any other object.
func historyObjects(ctx context.Context, s Store, src Location, timeline uint32) ([]Object, []uint32, error) {
	var (
		out  []Object
		lost []uint32
	)

	for tl := uint32(2); tl <= timeline; tl++ {
		name := historyName(src, tl)

		objects, err := s.List(ctx, src.Bucket, name)
		if err != nil {
			return nil, nil, fmt.Errorf("list %s: %w", name, err)
		}

		if len(objects) == 0 {
			lost = append(lost, tl)
		}

		out = append(out, objects...)
	}

	return out, lost, nil
}
