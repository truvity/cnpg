# Monthly copies kept for years

A daily base backup plus continuous WAL gives a point-in-time restore for the
archive's retention (for example 180 days). Some data must also exist years
later, where a restore to any second is not needed. This keeps **one restorable
copy per database per month** in a second bucket with its own, long retention.

## What is kept

For each month, the month's **first completed base backup that can be restored**
and exactly the WAL from its `begin_wal` to its `end_wal`, plus whatever
timeline history files the archive holds. A completed backup with a missing
segment or data file is passed over for the month's next one, and the log says
why. Nothing else: there is **no point-in-time restore** in the long-kept
copies. The copy is a barman-cloud archive of its own, so restoring it needs
nothing from the source.

**A history file is not required.** A base backup starts in a segment of its
own timeline, and PostgreSQL recovers it without the file: the conformance suite
restores such an archive. That matters because an archive whose lifecycle
expires every object after its retention expires the history file too, long
after the last failover, and a server directory begun by recovery never had the
older ones. Without one anywhere the run logs a warning and copies.

A history file is shared by every month of its timeline and written to the
destination once, so **its lock and its expiry count from the first month that
used it**: it can be gone while later months of that timeline are still kept.
Those restore without it, and the check of a month does not miss it.

## Design choice

S3 lifecycle rules select by prefix, tag, size and age. None of them can say
"the first base backup of each month and the WAL it needs", so something has to
put the monthly set where a long rule applies.

| Option | What it is | Verdict |
|---|---|---|
| A second monthly CNPG `ScheduledBackup` into another `ObjectStore` | The operator takes a base backup into a long-kept prefix | **No.** WAL is archived to the store of the `Cluster`'s archiver only, so a base backup written elsewhere arrives without the WAL that makes it consistent. It would still need something to copy the WAL. |
| **A small job that copies one completed base backup and its WAL** | Server-side S3 copy between two buckets | **Chosen.** No database access, no load on the database, the bytes never pass through the job, and the result is restored with the same tools as any other backup. |
| A monthly logical dump | `pg_dump` into the long-kept bucket | Not chosen. It needs database credentials and network access for every database, a list of databases to keep current, and it loads the database. Its advantage is that a dump restores into a newer PostgreSQL major version. |

The cost of the choice: a physical copy restores only with the **same PostgreSQL
major version** and architecture. A copy taken five years ago needs an image of
that major version, or a restore followed by an upgrade.

## The pieces

- `cnpgctl monthly-copy --source=s3://<bucket>/<prefix> --server-name=<name>
  --destination=s3://<bucket>/<prefix> --region=<region> [--month=YYYY-MM]`.
- Chart `cnpg-monthly-copy`: one CronJob per source cluster, daily. A run goes
  over every month up to the current one, from the source's oldest base backup
  or the first month the destination knows of. A month with a manifest is only
  checked: every object still there with its size. A month without one is
  copied. It fails while any of them has no copy, and names each.
- **A missed month stays missed.** A month a run could not copy leaves a marker,
  `<server>/monthly/<YYYY-MM>.missed`, and a gap between copied months counts as
  well. So the job keeps failing after the source has dropped that month, when
  no copy can be made any more; it does not turn green over it. Once the loss is
  recorded where your records are kept, list the month in
  `copies[].acceptedMissing` (`--accept-missing=YYYY-MM`): it no longer fails the
  job, and the alert can fire again for the next one. One alert covers all
  months of a cluster, so a second missing month shows in the log, not as a
  second alert. A month from before the cluster's first backup is not expected.
- Chart `cnpg-backup-access`, `restore.monthlyCopy`: the cluster's **restore**
  role may also write and read back one prefix of the second bucket, so it is no
  longer a read-only role. No delete and no retention-bypass right, and no new
  role.

The order of the copy is WAL, history, data files, `backup.info` last. barman
lists a backup by its `backup.info`, so a copy that stops half way is never seen
as a backup. An object the destination already holds with the same size is not
written again (every write is a new version kept under the lock), so a run that
was stopped, by the Job's deadline for one, goes on where it left off. After the
copy every object's **size is verified** by `HEAD` (not a checksum: a
server-side copy does not keep the ETag), then the manifest
`<server>/monthly/<YYYY-MM>.json` is written. A month whose manifest names a
missing or resized object fails the run rather than being copied over.

To backfill one month the source still holds, run `cnpgctl monthly-copy` with
`--month=YYYY-MM`.

## Identity and prefixes

The CronJob runs as the restore ServiceAccount, `<cluster>-restore`, in the
release namespace. It must exist on its own: set `restore.createServiceAccount:
true` in `cnpg-backup-access` (otherwise it exists only while a `Cluster` of that
name, such as a drill, does).

`source.prefix` defaults to `<release namespace>/<cluster>/`. When
`restore.namespace` is not the cluster's namespace, the archive is still under
`<cluster namespace>/<cluster>/`: set `source.prefix` to that, and leave
`destination.prefix` to follow it.

## The bucket

The chart does not create it. It needs:

- versioning and an S3 Object Lock in **governance** mode for the period to
  keep (five years = 1,827 days), and a lifecycle rule that expires the objects
  after it;
- the encryption key you already use for recovery; grant the writer
  `GenerateDataKey` and `Decrypt` through S3 only;
- a bucket policy that lets only the writer roles write, each under its own
  prefix, and denies delete and retention bypass to them;
- a replica in a second region, if the source archive has one.

## Network

A copy pod talks to the object store only (TCP 443), plus DNS and, on EKS, the
Pod Identity agent. In a namespace whose baseline policy already allows the
last two but denies other egress, `platformEgress.enabled: true` renders the
NetworkPolicy `<release>-platform-egress`: TCP 443 outside
`platformEgress.except` (by default the private and link-local ranges, so an
object store reached through a private endpoint needs a narrower list).

## Alert

A run succeeds only while every due month has a complete copy or is accepted as missing. With
`alerts.enabled`, the chart renders `CnpgMonthlyCopyMissing`: no successful run
for `maxAgeSeconds` (three days), or no CronJob at all.

## Restore

Recover with a CNPG `bootstrap.recovery` from an `ObjectStore` that points at
the monthly bucket, with the same `serverName`.

- The newest month: no recovery target; the newest backup is restored.
- An older month: `recoveryTarget` with `backupID: <id>` (from the month's
  manifest) and `targetImmediate: true`. Without a target the newest backup is
  restored, and replay cannot cross the gap to the next month's WAL.

## Restore test

The chart `cnpg-restore-drill` takes a second entry for the same source cluster
with its own `jobName`, pointed at the monthly bucket:

```yaml
exporter:
  enabled: false          # required: results are labelled by drillName
drills:
  - cluster: shop-pg
    jobName: shop-pg-monthly-restore
    # source: the MONTHLY bucket and prefix, the same serverName
    # schedule: quarterly; checks: databases, maxRecoveryPointAgeHours (below)
```

Run it as a release of its own and watch the CronJob's last success.

**List `checks.databases`**, as for the drill of the archive: a database that
vanished is then noticed. Without it this drill expects a user table in every
database the restore holds except `postgres`, so an empty one (such as the
database `initdb` creates and nothing uses) fails it unless
`checks.minRows` gives it `0`. With the list, a database added since the newest
copy was taken fails one run, until the next month's copy holds it.

**What the drill proves.** It restores the newest copy only. To make it fail
when the current month's copy is missing, set `maxRecoveryPointAgeHours` below
the age of the previous month's copy on the drill's day (on day 10 to 13, `480`).
A hand run late in a month then fails on age although the copy is right. Older
months are never restored by the drill: each was checked by size on every run,
and is restored by hand when needed.

Both drills of a cluster create the `Cluster` `<cluster>-restore` (it is the
restore identity), so **their schedules must not overlap**. The derived default
times differ by `jobName`; check them, and leave more than the drill's timeout
between them. A run that finds another's objects ends as "already running",
and each run deletes only what it created.
