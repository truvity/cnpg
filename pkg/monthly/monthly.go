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
	// Month is the calendar month (UTC) whose first completed base backup is
	// kept, as YYYY-MM.
	Month string
}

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

// Run makes sure the destination holds the month's copy: it checks the one that
// is there, or makes it. It fails when the source has no completed base backup
// of the month, or when a WAL segment the backup needs is missing.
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

	b, err := selectBackup(ctx, s, o.Source, o.Month)
	if err != nil {
		return nil, err
	}

	wal, err := walObjects(ctx, s, o.Source, b)
	if err != nil {
		return nil, fmt.Errorf("WAL of backup %s: %w", b.id, err)
	}

	history, err := historyObjects(ctx, s, o.Source, b.timeline)
	if err != nil {
		return nil, fmt.Errorf("timeline history of backup %s: %w", b.id, err)
	}

	// The WAL first and backup.info last: barman lists a backup by its
	// backup.info, so a copy that stops half way is never seen as a backup.
	info := o.Source.dir() + "base/" + b.id + "/backup.info"
	objects := slices.Concat(wal, history)

	var infoObject *Object

	for i := range b.files {
		if b.files[i].Key == info {
			infoObject = &b.files[i]

			continue
		}

		objects = append(objects, b.files[i])
	}

	if infoObject == nil {
		return nil, fmt.Errorf("backup %s: no backup.info", b.id)
	}

	objects = append(objects, *infoObject)

	m := Manifest{Month: o.Month, BackupID: b.id, BeginWAL: b.beginWAL, EndWAL: b.endWAL, CopiedAt: now.UTC()}

	for _, src := range objects {
		rel := strings.TrimPrefix(src.Key, o.Source.dir())
		dst := o.Destination.dir() + rel

		if err := s.Copy(ctx, o.Source.Bucket, src.Key, o.Destination.Bucket, dst, src.Size); err != nil {
			return nil, fmt.Errorf("copy %s: %w", rel, err)
		}

		m.Objects = append(m.Objects, Object{Key: dst, Size: src.Size})
		m.Bytes += src.Size
	}

	if err := verify(ctx, s, o.Destination.Bucket, m.Objects); err != nil {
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

	if err := verify(ctx, s, dst.Bucket, m.Objects); err != nil {
		// Not ErrNotFound: the caller must not copy over a damaged month
		// silently.
		return nil, fmt.Errorf("damaged copy: %v", err)
	}

	return &m, nil
}

func verify(ctx context.Context, s Store, bucket string, objects []Object) error {
	for _, o := range objects {
		size, err := s.Head(ctx, bucket, o.Key)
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
}

// selectBackup returns the earliest completed base backup whose id (barman's
// YYYYMMDDTHHMMSS start time) lies in the month.
func selectBackup(ctx context.Context, s Store, src Location, month string) (*backup, error) {
	base := src.dir() + "base/"
	want := strings.ReplaceAll(month, "-", "")

	objects, err := s.List(ctx, src.Bucket, base+want)
	if err != nil {
		return nil, fmt.Errorf("list base backups: %w", err)
	}

	byID := map[string][]Object{}

	for _, o := range objects {
		id, _, ok := strings.Cut(strings.TrimPrefix(o.Key, base), "/")
		if ok {
			byID[id] = append(byID[id], o)
		}
	}

	ids := make([]string, 0, len(byID))
	for id := range byID {
		ids = append(ids, id)
	}

	slices.Sort(ids)

	for _, id := range ids {
		body, err := s.Get(ctx, src.Bucket, base+id+"/backup.info")
		if errors.Is(err, ErrNotFound) {
			continue // still being written, or failed
		}

		if err != nil {
			return nil, fmt.Errorf("read backup.info of %s: %w", id, err)
		}

		info := parseInfo(string(body))
		if info["status"] != "DONE" {
			continue
		}

		b := &backup{id: id, beginWAL: info["begin_wal"], endWAL: info["end_wal"], files: byID[id], segSize: 16 << 20}

		if v, err := strconv.ParseUint(info["xlog_segment_size"], 10, 64); err == nil && v > 0 {
			b.segSize = v
		}

		if len(b.beginWAL) != 24 || len(b.endWAL) != 24 {
			return nil, fmt.Errorf("backup %s: begin_wal %q and end_wal %q are not WAL segment names", id, b.beginWAL, b.endWAL)
		}

		if b.beginWAL[:8] != b.endWAL[:8] {
			return nil, fmt.Errorf("backup %s spans a timeline switch (%s to %s)", id, b.beginWAL, b.endWAL)
		}

		tl, err := strconv.ParseUint(b.beginWAL[:8], 16, 32)
		if err != nil {
			return nil, fmt.Errorf("backup %s: timeline of %q: %w", id, b.beginWAL, err)
		}

		b.timeline = uint32(tl)

		return b, nil
	}

	return nil, fmt.Errorf("no completed base backup in %s", month)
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
		return nil, err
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
			return nil, fmt.Errorf("segment %s is not archived: the copy would not be restorable", seg)
		}

		out = append(out, o)
	}

	return out, nil
}

// historyObjects are the timeline history files up to the backup's timeline,
// which recovery reads to follow it.
func historyObjects(ctx context.Context, s Store, src Location, timeline uint32) ([]Object, error) {
	var out []Object

	for tl := uint32(2); tl <= timeline; tl++ {
		name := fmt.Sprintf("%swals/%08X.history", src.dir(), tl)

		objects, err := s.List(ctx, src.Bucket, name)
		if err != nil {
			return nil, fmt.Errorf("list %s: %w", name, err)
		}

		if len(objects) == 0 {
			return nil, fmt.Errorf("timeline %d has no history file", tl)
		}

		out = append(out, objects...)
	}

	return out, nil
}
