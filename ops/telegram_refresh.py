"""Host-only, broker-backed first-page reads over a private Unix socket."""

import argparse
import asyncio
import json
import os
import time
from pathlib import Path

from run_backfill import _build_source, build_parser, ResaleFloodWaitError

# Purchase lookups share the account with live resale checks.
COLLECTIBLES_PER_MINUTE = 20
# Pause between art downloads, so live requests keep most of the budget.
MIRROR_PAUSE = 1.0


class RefreshWorker:
    def __init__(self, source, park):
        self.source = source
        self.park = park
        self.pending = {}
        self.serial = asyncio.Lock()
        self.parked_until = 0
        self.lookups = []

    def take_lookup(self):
        now = time.monotonic()
        self.lookups = [at for at in self.lookups if now - at < 60]
        if len(self.lookups) >= COLLECTIBLES_PER_MINUTE:
            return False
        self.lookups.append(now)
        return True

    def park_for(self, seconds):
        self.parked_until = int(time.time()) + seconds + 30
        self.park.write_text(str(self.parked_until))

    async def mirror_once(self, mirror):
        """One art step, only while nobody is waiting on the account."""
        if self.pending or time.time() < self.parked_until:
            return
        async with self.serial:
            try:
                await mirror.step()
            except ResaleFloodWaitError as exc:
                self.park_for(exc.seconds)
            except Exception:
                # Never log provider errors; the next cycle tries again.
                pass

    async def mirror(self, mirror):
        while True:
            await asyncio.sleep(MIRROR_PAUSE)
            await self.mirror_once(mirror)

    async def fetch(self, request, waiters):
        key = json.dumps(request, sort_keys=True)
        async with self.serial:
            # Only share work that has not started. A later click needs a new read.
            self.pending.pop(key, None)
            if time.time() < self.parked_until or all(writer.is_closing() for writer in waiters):
                raise ValueError("session parked or no remaining callers")
            try:
                if "collectible" in request:
                    info = await self.source.collectible_info(request["collectible"], request["value"])
                    return {"found": False} if info is None else {"found": True, **info}
                page = await self.source.checked_resale_page(**request)
            except ResaleFloodWaitError as exc:
                self.park_for(exc.seconds)
                raise
            observed = page["gifts"][0]["observed_at"] if page["gifts"] else self.source.observed_at()
            return {"observed_at": observed, "gifts": page["gifts"],
                    "listings": page["listings"], "has_more": page["has_more"]}

    async def handle(self, reader, writer):
        try:
            raw = await asyncio.wait_for(reader.readline(), 2)
            request = json.loads(raw)
            if isinstance(request, dict) and set(request) == {"collectible", "value"}:
                lookup = True
            elif (not isinstance(request, dict) or set(request) != {"gift_id", "filters", "limit"}
                    or type(request["limit"]) is not int or not 1 <= request["limit"] <= 50):
                raise ValueError("invalid request")
            else:
                lookup = False
            key = json.dumps(request, sort_keys=True)
            pending = self.pending.get(key)
            if pending is None:
                # Lookups never take the last slot from a resale check.
                if len(self.pending) >= (2 if lookup else 3) or lookup and not self.take_lookup():
                    raise ValueError("queue full")
                waiters = []
                task = asyncio.create_task(self.fetch(request, waiters))
                # Disconnected callers may leave the task without an awaiting reader.
                task.add_done_callback(lambda done: None if done.cancelled() else done.exception())
                self.pending[key] = (task, waiters)
            else:
                task, waiters = pending
            waiters.append(writer)
            closed = asyncio.create_task(reader.read(1))
            try:
                await asyncio.wait((closed, task), return_when=asyncio.FIRST_COMPLETED)
                if closed.done() and not task.done():
                    return
                result = task.result()
            finally:
                closed.cancel()
            writer.write(json.dumps(result, separators=(",", ":")).encode() + b"\n")
            await writer.drain()
        except Exception:
            # Never forward provider errors, credentials or raw envelopes.
            pass
        finally:
            writer.close()


async def serve(args):
    directory = args.socket.parent.resolve()
    if not directory.is_dir() or directory.stat().st_mode & 0o007:
        raise ValueError("private socket directory required")
    park = args.envelope_path.with_suffix(".refresh-park")
    if park.exists():
        await asyncio.sleep(max(0, int(park.read_text()) - time.time()))
    source = _build_source(args, os.environ)
    worker = RefreshWorker(source, park)
    try:
        await source.connect()
        if args.socket.is_socket():
            args.socket.unlink()
        server = await asyncio.start_unix_server(worker.handle, path=args.socket, limit=16384)
        async with server:
            os.chmod(args.socket, 0o660)
            # Art copying is off unless a directory is configured.
            directory = os.environ.get("LOCHIN_MEDIA_DIR")
            copier = asyncio.create_task(worker.mirror(source.media_mirror(directory))) if directory else None
            try:
                await server.serve_forever()
            finally:
                if copier:
                    copier.cancel()
    finally:
        await source.aclose()


def main():
    import fcntl

    parser = argparse.ArgumentParser()
    parser.add_argument("--socket", type=Path, required=True)
    parser.add_argument("--envelope-path", type=Path, required=True)
    args = parser.parse_args(namespace=build_parser().parse_args([]))
    args.session = "broker"
    args.envelope_path = args.envelope_path.resolve()
    if args.envelope_path.is_relative_to(Path(__file__).resolve().parents[1]):
        parser.error("use an external broker envelope")
    if os.environ.get("LOCHIN_REFRESH_CONFIRM") != "1":
        parser.error("LOCHIN_REFRESH_CONFIRM=1 and a dedicated broker session are required")
    os.umask(0o007)
    if args.socket.parent.resolve() == args.envelope_path.parent:
        parser.error("socket directory must be separate from the broker envelope")
    try:
        with args.envelope_path.with_suffix(".refresh-lock").open("a") as lock:
            fcntl.flock(lock, fcntl.LOCK_EX | fcntl.LOCK_NB)
            asyncio.run(serve(args))
    except Exception:
        raise SystemExit("Telegram refresh worker unavailable") from None


if __name__ == "__main__":
    main()
