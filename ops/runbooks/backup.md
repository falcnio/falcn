# Database backup and restore test

Plan §15.5. This covers the PostgreSQL database only.

## Nightly dump

`falcn-backup.timer` runs `ops/backup/backup.sh` at 02:30 UTC. Install:

```sh
install -m 700 ops/backup/backup.sh /home/ubuntu/falcn-backups/backup.sh
sudo install -m 644 ops/systemd/falcn-backup.service ops/systemd/falcn-backup.timer /etc/systemd/system/
sudo systemctl daemon-reload
sudo systemctl enable --now falcn-backup.timer
```

Dumps are `falcn-<UTC>.dump` (custom format) with a `.sha256` file, mode 0600.
The newest five are kept. The script refuses to start with under 8 GB free.

Check: `systemctl list-timers falcn-backup.timer` and
`journalctl -u falcn-backup -n 5`. Nothing alerts on failure yet.

## Restore test

Run monthly and after every migration. It creates a throwaway database in the
`lochin-testing` project, restores, runs the rollback-only constraint checks,
then removes only its own container and volume. It needs about 7 GB free and
adds load to the host.

```sh
bash restore-test.sh /home/ubuntu/falcn-backups/falcn-<UTC>.dump postgres_constraints.sql
```

`restore-test.compose.yaml` must sit beside the script.

## Restoring production

Not automated. Stop the gateway, projector and ingest workers first, restore
into a new database, verify, then switch. Never restore over the live database
and never remove its volume.

## Not covered

- **Off-host copy.** Dumps sit on the same disk as the database, so losing the
  server loses both.
- **Custody master key, key store and session envelopes.** Back them up
  separately from the dumps (ADR 0038).
