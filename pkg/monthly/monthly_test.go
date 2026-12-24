// Copyright 2026 Truvity B.V.. All rights reserved.
// SPDX-License-Identifier: MIT

package monthly

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"
)

type memStore struct {
	objects map[string]string // "bucket/key" -> body
	copies  []string
	failOn  string
}

func (m *memStore) List(_ context.Context, bucket, prefix string) ([]Object, error) {
	var out []Object

	for k, v := range m.objects {
		if rest, ok := strings.CutPrefix(k, bucket+"/"); ok && strings.HasPrefix(rest, prefix) {
			out = append(out, Object{Key: rest, Size: int64(len(v))})
		}
	}

	slices.SortFunc(out, func(a, b Object) int { return strings.Compare(a.Key, b.Key) })

	return out, nil
}

func (m *memStore) Head(_ context.Context, bucket, key string) (int64, error) {
	v, ok := m.objects[bucket+"/"+key]
	if !ok {
		return 0, ErrNotFound
	}

	return int64(len(v)), nil
}

func (m *memStore) Get(_ context.Context, bucket, key string) ([]byte, error) {
	v, ok := m.objects[bucket+"/"+key]
	if !ok {
		return nil, ErrNotFound
	}

	return []byte(v), nil
}

func (m *memStore) Put(_ context.Context, bucket, key string, body []byte) error {
	m.objects[bucket+"/"+key] = string(body)

	return nil
}

func (m *memStore) Copy(_ context.Context, sb, sk, db, dk string, _ int64) error {
	if m.failOn != "" && strings.Contains(sk, m.failOn) {
		return errors.New("refused")
	}

	m.objects[db+"/"+dk] = m.objects[sb+"/"+sk]
	m.copies = append(m.copies, dk)

	return nil
}

const srcDir = "src/ns/pg/pg-g1/"

func info(status, begin, end string) string {
	return "status=" + status + "\nbegin_wal=" + begin + "\nend_wal=" + end + "\nxlog_segment_size=16777216\n"
}

// archive has a failed backup on the 1st, a good one on the 2nd and another on
// the 3rd, with WAL that crosses a log boundary.
func archive() *memStore {
	m := &memStore{objects: map[string]string{}}
	add := func(k, v string) { m.objects[srcDir+k] = v }

	add("base/20261101T020000/data.tar", "partial")
	add("base/20261102T020000/data.tar", "data-2")
	add("base/20261102T020000/backup.info", info("DONE", "0000000200000000000000FF", "000000020000000100000000"))
	add("base/20261103T020000/data.tar", "data-3")
	add("base/20261103T020000/backup.info", info("DONE", "000000020000000100000003", "000000020000000100000003"))
	add("wals/0000000200000000/0000000200000000000000FE.gz", "before")
	add("wals/0000000200000000/0000000200000000000000FF.gz", "w1")
	add("wals/0000000200000000/0000000200000000000000FF.00000028.backup", "label")
	add("wals/0000000200000001/000000020000000100000000", "w2")
	add("wals/0000000200000001/000000020000000100000001", "after")
	add("wals/00000002.history", "history")

	return m
}

func options(month string) Options {
	return Options{
		Source:      Location{Bucket: "src", Path: "ns/pg", ServerName: "pg-g1"},
		Destination: Location{Bucket: "dst", Path: "ns/pg", ServerName: "pg-g1"},
		Month:       month,
	}
}

// srcStore serves the "src" bucket from keys written as "src/ns/...".
func run(t *testing.T, m *memStore, month string) (*Result, error) {
	t.Helper()

	return Run(context.Background(), m, options(month), time.Date(2026, 11, 2, 6, 0, 0, 0, time.UTC))
}

func TestCopiesTheFirstCompletedBackupWithItsWALOnly(t *testing.T) {
	m := archive()

	res, err := run(t, m, "2026-11")
	if err != nil {
		t.Fatal(err)
	}

	want := []string{
		"ns/pg/pg-g1/wals/0000000200000000/0000000200000000000000FF.gz",
		"ns/pg/pg-g1/wals/0000000200000001/000000020000000100000000",
		"ns/pg/pg-g1/wals/00000002.history",
		"ns/pg/pg-g1/base/20261102T020000/data.tar",
		"ns/pg/pg-g1/base/20261102T020000/backup.info",
	}
	if !slices.Equal(m.copies, want) {
		t.Fatalf("copied %v, want %v (backup.info last)", m.copies, want)
	}

	if res.AlreadyPresent || res.Manifest.BackupID != "20261102T020000" {
		t.Fatalf("result %+v", res)
	}

	m.copies = nil

	again, err := run(t, m, "2026-11")
	if err != nil || !again.AlreadyPresent || len(m.copies) != 0 {
		t.Fatalf("second run: %+v %v, copies %v", again, err, m.copies)
	}
}

func TestADamagedCopyFails(t *testing.T) {
	m := archive()
	if _, err := run(t, m, "2026-11"); err != nil {
		t.Fatal(err)
	}

	delete(m.objects, "dst/ns/pg/pg-g1/base/20261102T020000/data.tar")

	if _, err := run(t, m, "2026-11"); err == nil || !strings.Contains(err.Error(), "damaged") {
		t.Fatalf("err = %v", err)
	}
}

func TestNoBackupInTheMonthFails(t *testing.T) {
	if _, err := run(t, archive(), "2026-12"); err == nil || !strings.Contains(err.Error(), "no completed base backup") {
		t.Fatalf("err = %v", err)
	}
}

func TestAMissingSegmentFailsAndCopiesNothing(t *testing.T) {
	m := archive()
	delete(m.objects, srcDir+"wals/0000000200000001/000000020000000100000000")

	if _, err := run(t, m, "2026-11"); err == nil || !strings.Contains(err.Error(), "not archived") {
		t.Fatalf("err = %v", err)
	}

	if len(m.copies) != 0 {
		t.Fatalf("copied %v", m.copies)
	}
}

func TestAFailedCopyLeavesNoManifestAndNoBackupInfo(t *testing.T) {
	m := archive()
	m.failOn = "data.tar"

	if _, err := run(t, m, "2026-11"); err == nil {
		t.Fatal("want an error")
	}

	for k := range m.objects {
		if strings.HasPrefix(k, "dst/") && (strings.HasSuffix(k, "backup.info") || strings.HasSuffix(k, ".json")) {
			t.Fatalf("%s written after a failed copy", k)
		}
	}
}

func TestRefusesTheSourceAsDestination(t *testing.T) {
	o := options("2026-11")
	o.Destination = o.Source

	if _, err := Run(context.Background(), archive(), o, time.Now()); err == nil {
		t.Fatal("want an error")
	}
}

// timeline3 is an archive on timeline 3 with no history file at all.
func timeline3() *memStore {
	m := &memStore{objects: map[string]string{}}
	add := func(k, v string) { m.objects[srcDir+k] = v }

	add("base/20261102T020000/data.tar", "data")
	add("base/20261102T020000/backup.info", info("DONE", "000000030000000000000001", "000000030000000000000001"))
	add("wals/0000000300000000/000000030000000000000001", "w")

	return m
}

// A history file is not needed to restore: a backup without one is copied,
// with a warning, and the source's is copied when it is there.
func TestABackupWithoutItsHistoryFileIsCopied(t *testing.T) {
	m := timeline3()

	var logged []string

	o := options("2026-11")
	o.Logf = func(f string, a ...any) { logged = append(logged, fmt.Sprintf(f, a...)) }

	res, err := Run(context.Background(), m, o, time.Date(2026, 11, 3, 6, 0, 0, 0, time.UTC))
	if err != nil {
		t.Fatal(err)
	}

	if len(res.Manifest.Objects) != 3 || len(logged) != 1 || !strings.Contains(logged[0], "timeline 3 has no history file") {
		t.Fatalf("objects %+v, logged %v", res.Manifest.Objects, logged)
	}

	m = timeline3()
	m.objects[srcDir+"wals/00000003.history.gz"] = "history"

	if _, err := run(t, m, "2026-11"); err != nil {
		t.Fatal(err)
	}

	if want := "ns/pg/pg-g1/wals/00000003.history.gz"; !slices.Contains(m.copies, want) {
		t.Fatalf("copied %v", m.copies)
	}
}

// The destination's history file from an earlier month is named again, and its
// later expiry does not damage the month.
func TestAHistoryFileTheDestinationKeeps(t *testing.T) {
	m := timeline3()
	kept := "dst/ns/pg/pg-g1/wals/00000003.history.gz"
	m.objects[kept] = "history"

	res, err := run(t, m, "2026-11")
	if err != nil {
		t.Fatal(err)
	}

	if len(res.Manifest.Objects) != 4 {
		t.Fatalf("objects %+v", res.Manifest.Objects)
	}

	delete(m.objects, kept)

	if again, err := run(t, m, "2026-11"); err != nil || !again.AlreadyPresent {
		t.Fatalf("after the history file expired: %+v %v", again, err)
	}
}

// A month that was never copied keeps failing the run after the source has
// dropped it, until it is accepted; the other months go on being copied.
func TestAMissedMonthStaysFailingUntilAccepted(t *testing.T) {
	m := archive()
	// October has a backup that never completed.
	m.objects[srcDir+"base/20261005T020000/data.tar"] = "partial"
	now := time.Date(2026, 11, 4, 6, 0, 0, 0, time.UTC)

	_, err := RunDue(context.Background(), m, options(""), now)
	if err == nil || !strings.Contains(err.Error(), "month 2026-10") {
		t.Fatalf("err = %v", err)
	}

	// The source's retention drops October.
	delete(m.objects, srcDir+"base/20261005T020000/data.tar")

	res, err := RunDue(context.Background(), m, options(""), now)
	if err == nil || !strings.Contains(err.Error(), "month 2026-10") ||
		!strings.Contains(err.Error(), "--accept-missing=2026-10") || len(res) != 1 {
		t.Fatalf("after the source dropped it: %v, results %+v", err, res)
	}

	o := options("")
	o.Accepted = []string{"2026-10"}

	if _, err := RunDue(context.Background(), m, o, now); err != nil {
		t.Fatalf("accepted: %v", err)
	}
}

// A gap between two copied months is a failure even without a marker.
func TestAGapBetweenCopiedMonthsFails(t *testing.T) {
	m := archive()
	m.objects["dst/ns/pg/pg-g1/monthly/2026-09.json"] = `{"month":"2026-09","objects":[{"key":"ns/x","size":1}]}`
	m.objects["dst/ns/x"] = "x"

	_, err := RunDue(context.Background(), m, options(""), time.Date(2026, 11, 4, 6, 0, 0, 0, time.UTC))
	if err == nil || !strings.Contains(err.Error(), "month 2026-10") || strings.Contains(err.Error(), "month 2026-09") {
		t.Fatalf("err = %v", err)
	}
}

func TestAResumedRunCopiesOnlyWhatIsNotThere(t *testing.T) {
	m := archive()
	m.failOn = "data.tar"

	if _, err := run(t, m, "2026-11"); err == nil {
		t.Fatal("want an error")
	}

	m.failOn, m.copies = "", nil

	res, err := run(t, m, "2026-11")
	if err != nil {
		t.Fatal(err)
	}

	want := []string{
		"ns/pg/pg-g1/base/20261102T020000/data.tar",
		"ns/pg/pg-g1/base/20261102T020000/backup.info",
	}
	if !slices.Equal(m.copies, want) {
		t.Fatalf("copied %v, want %v", m.copies, want)
	}

	if len(res.Manifest.Objects) != 5 {
		t.Fatalf("the manifest must name the skipped objects too: %+v", res.Manifest.Objects)
	}
}

func TestTheNextBackupWhenTheFirstMissesASegment(t *testing.T) {
	m := archive()
	delete(m.objects, srcDir+"wals/0000000200000001/000000020000000100000000")
	m.objects[srcDir+"wals/0000000200000001/000000020000000100000003"] = "w3"

	var logged []string

	o := options("2026-11")
	o.Logf = func(f string, a ...any) { logged = append(logged, fmt.Sprintf(f, a...)) }

	res, err := Run(context.Background(), m, o, time.Date(2026, 11, 4, 6, 0, 0, 0, time.UTC))
	if err != nil {
		t.Fatal(err)
	}

	if res.Manifest.BackupID != "20261103T020000" || len(logged) != 1 || !strings.Contains(logged[0], "not archived") {
		t.Fatalf("backup %s, logged %v", res.Manifest.BackupID, logged)
	}
}

func TestEveryMonthTheSourceStillHoldsIsDue(t *testing.T) {
	m := archive()
	now := time.Date(2027, 1, 2, 6, 0, 0, 0, time.UTC)

	// Born in November: nothing before it is due. December has no backup and
	// January does: December fails the run, the other two are still copied.
	m.objects[srcDir+"base/20270101T020000/data.tar"] = "data-jan"
	m.objects[srcDir+"base/20270101T020000/backup.info"] = info("DONE", "000000020000000100000001", "000000020000000100000001")

	res, err := RunDue(context.Background(), m, options(""), now)
	if err == nil || !strings.Contains(err.Error(), "month 2026-12") || strings.Contains(err.Error(), "2026-10") {
		t.Fatalf("err = %v", err)
	}

	if len(res) != 2 || res[0].Manifest.Month != "2026-11" || res[1].Manifest.Month != "2027-01" {
		t.Fatalf("results %+v", res)
	}
}

func TestSegmentsOfAnotherSegmentSize(t *testing.T) {
	got, err := Segments("00000001000000000000003F", "000000010000000100000000", 64<<20)
	if err != nil {
		t.Fatal(err)
	}

	if want := []string{"00000001000000000000003F", "000000010000000100000000"}; !slices.Equal(got, want) {
		t.Fatalf("got %v", got)
	}
}

func TestCopySourceEscapes(t *testing.T) {
	if got := copySource("b", "a b/c+d"); got != "b/a%20b/c%2Bd" {
		t.Fatalf("got %q", got)
	}
}
