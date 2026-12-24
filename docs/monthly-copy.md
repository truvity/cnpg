# Monthly copies kept for years

A daily base backup plus continuous WAL gives a point-in-time restore for the
archive's retention (for example 180 days). Some data must also exist years
later, where a restore to any second is not needed. This keeps **one restorable
copy per database per month** in a second bucket with its own, long retention.

## What is kept

For each month, the month's **first completed base backup** and exactly the WAL
from its `begin_wal` to its `end_wal`, plus the timeline history files. Nothing
else: there is **no point-in-time restore** in the long-kept copies. The copy is
a barman-cloud archive of its own, so restoring it needs nothing from the source.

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
- Chart `cnpg-monthly-copy`: one CronJob per source cluster, daily. A run that
  finds the month's manifest only checks that every object is still there with
  its size; otherwise it makes the copy. A missed or failed day is retried the
  next.
- Chart `cnpg-backup-access`, `restore.monthlyCopy`: the cluster's **restore**
  role may also write and read back one prefix of the second bucket. No delete
  and no retention-bypass right, and no new role.

The order of the copy is WAL, history, data files, `backup.info` last. barman
lists a backup by its `backup.info`, so a copy that stops half way is never seen
as a backup. After the copy every object is read back by `HEAD`, then the
manifest `<server>/monthly/<YYYY-MM>.json` is written. A month whose manifest
names a missing or resized object fails the run rather than being copied over.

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

## Alert

A run succeeds only while the current month's copy is complete. With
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
    # schedule: quarterly; checks: maxRecoveryPointAge of at least 45 days
```

Run it as a release of its own and watch the CronJob's last success.
