# Gift coverage: measurement and one-by-one reads

## Measurement

`ops/measure_gift_coverage.py` reads resale pages and random gift numbers, then
any profiles their owners allow, and writes counts only. On the server it uses a
saved session and never logs it out. Hold that account's worker lock:

```sh
sudo systemd-run --pipe --wait --collect -p User=ubuntu \
  -p EnvironmentFile=/home/ubuntu/falcn/.env -p WorkingDirectory=/home/ubuntu/falcn \
  /usr/bin/flock -n /home/ubuntu/lochin-backfill/worker0.lock \
  .venv/bin/python ops/measure_gift_coverage.py \
  --envelope-path /home/ubuntu/lochin-secrets/session-envelope-acct1.json \
  --output /home/ubuntu/gift-report.json
```

The server has no `jsonschema`; check the file elsewhere with `--check`.
Result on 2027-01-01: no Telegram account id on 560 gifts, so no profiles.

## One-by-one reads

Set for the account 1 worker (`lochin-backfill@0`):

```ini
# /etc/systemd/system/lochin-backfill@0.service.d/gaps.conf
[Service]
Environment=BACKFILL_GAPS=1
Environment=BACKFILL_GAP_SHARD_COUNT=1
Environment=BACKFILL_SHARD_COUNT=1
```

Then `sudo systemctl daemon-reload && sudo systemctl restart lochin-backfill@0`.
Listing and gap turns alternate. The last line lets account 1 sweep every
collection while account 2 serves live checks. Gap journals are in
`~/lochin-backfill/journal-gaps0` and are never archived. `BACKFILL_MAX_PROBES`
(1500) bounds one gap batch. Delete the drop-in to return to listing sweeps of
half the catalog only. Watch `~/lochin-backfill/worker0.log`, disk space and
flood waits.

## Short pauses

A flood wait of up to `BACKFILL_PAUSE_LONGEST` (60) seconds is served in place
and the turn goes on, up to `BACKFILL_PAUSES_PER_HOUR` (20). Gap reads start
1.1 s apart, spread further after each pause and ease back after 300 clean
reads; the spacing is kept in `~/lochin-backfill/pace0.json`. A longer wait, or
too many, ends the turn, and the older rules stop the worker (over 300 s, or
more than 3 such endings in an hour). `BACKFILL_PAUSE_LONGEST=0` restores the
old behaviour.

## Removing sold listings

A listing is removed after two complete sweeps of its collection do not see it.
A sweep is complete when it saw at least 95% of Telegram's reported count, in
one run, with nothing skipped. A collection where more than 20% of listings are
unseen keeps them all (the mass-miss guard), and the batch summary counts it in
`mass_miss_guard_collections`.

To clear removals that piled up, the guard can be switched off until a date
(owner approved one week from 2027-01-01). Add to the drop-in above and restart:

```ini
Environment=LOCHIN_LISTING_GUARD_OFF_UNTIL=2027-01-08T12:00:00Z
```

The guard is back by itself at that time. Meanwhile the summary counts those
collections in `mass_miss_guard_off_collections`. Removal still takes two
complete sweeps. A short answer from Telegram on both would remove real
listings until they are seen again.
