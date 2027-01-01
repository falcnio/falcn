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
```

Then `sudo systemctl daemon-reload && sudo systemctl start lochin-backfill@0`.
Listing and gap turns alternate. Gap journals are in
`~/lochin-backfill/journal-gaps0` and are never archived. `BACKFILL_MAX_PROBES`
(3000) bounds one batch. Delete the drop-in to return to listing sweeps only.
Watch `~/lochin-backfill/worker0.log`, disk space and flood waits.
