"""Copies gift artwork from Telegram into a directory the gateway serves.

Only catalog art is read: plain gift stickers and the model and pattern
stickers of collectibles. No gift, owner or account data is touched. Each
``step`` makes at most one Telegram call, so live lookups can run between
steps. Files are named by Telegram's document id and never change.
"""

import json
import os
import shutil
import time
from collections import deque
from pathlib import Path

from .resale_adapter import ResaleFloodWaitError

REFRESH_SECONDS = 6 * 3600
RETRY_SECONDS = 15 * 60
MIN_FREE_BYTES = 2 * 1024 ** 3
MAX_ANIMATION_BYTES = 2 * 1024 ** 2
MAX_IMAGE_BYTES = 1024 ** 2
STICKER_MIME = "application/x-tgsticker"
# The website's first screen shows these models (web/components/GiftAnimation.tsx),
# so they are copied before everything else.
FIRST_MODELS = {
    5936013938331222567: "Cozy Galaxy",
    5915521180483191380: "Artwork",
    5868659926187901653: "Scrooge",
    5868455043362980631: "Turtles",
    5936043693864651359: "Day Trader",
}


def image_extension(data):
    if data[:4] == b"RIFF" and data[8:12] == b"WEBP":
        return "webp"
    if data[:8] == b"\x89PNG\r\n\x1a\n":
        return "png"
    if data[:3] == b"\xff\xd8\xff":
        return "jpg"
    return None


def still_of(document):
    """The largest real picture among a sticker's thumbnails, if any."""
    stills = [t for t in (getattr(document, "thumbs", None) or [])
              if type(t).__name__ in ("PhotoSize", "PhotoCachedSize")]
    return max(stills, key=lambda t: t.w, default=None)


class MediaMirror:
    def __init__(self, directory, client, bucket, *, clock=time.monotonic,
                 free_bytes=lambda path: shutil.disk_usage(path).free,
                 first_models=FIRST_MODELS):
        self.root = Path(directory)
        self.client = client
        self.bucket = bucket
        self.clock = clock
        self.free_bytes = free_bytes
        self.first_models = first_models
        self.queue = deque()
        self.next_cycle = 0
        self.failures = 0
        self.gifts = []
        for folder in (self.root, self.root / "files", self.root / "index"):
            folder.mkdir(parents=True, exist_ok=True)
            os.chmod(folder, 0o755)

    async def step(self):
        """Do one unit of work. False means there is nothing to do yet."""
        if not self.queue:
            if self.clock() < self.next_cycle:
                return False
            task = self._catalog
        else:
            task = self.queue.popleft()
        if self.free_bytes(self.root) < MIN_FREE_BYTES:
            self._pause()
            return False
        await self.bucket.wait()
        try:
            await task()
            self.failures = 0
        except Exception as exc:
            seconds = getattr(exc, "seconds", None)
            if type(exc).__name__.startswith("FloodWait") and seconds is not None:
                self._pause()
                raise ResaleFloodWaitError(seconds) from None
            # One broken file is skipped until the next cycle; a run of
            # failures means the connection or account is unwell.
            self.failures += 1
            if task == self._catalog or self.failures >= 20:
                self._pause()
        if not self.queue and self.next_cycle <= self.clock():
            self.next_cycle = self.clock() + REFRESH_SECONDS
        return True

    def _pause(self):
        self.queue.clear()
        self.failures = 0
        self.next_cycle = self.clock() + RETRY_SECONDS

    async def _catalog(self):
        self.next_cycle = 0
        raw = await self.client.fetch_catalog()
        gifts, first, upgrades, downloads = [], [], [], []
        for gift in raw.gifts:
            sticker = getattr(gift, "sticker", None)
            if type(gift).__name__ != "StarGift" or sticker is None:
                continue
            gifts.append({
                "gift_id": str(gift.id), "title": gift.title or "", "stars": str(gift.stars),
                "limited": bool(gift.limited), "sold_out": bool(gift.sold_out),
                "document_id": str(sticker.id)})
            downloads += self._wanted(sticker, self._publish_gifts)
            if gift.upgrade_stars or gift.upgrade_variants:
                upgrades.append(self._upgrade_task(gift.id))
                if gift.id in self.first_models:
                    first.append(self._upgrade_task(gift.id, only=self.first_models[gift.id]))
        self.gifts = gifts
        self._publish_gifts()
        self.queue.extend(first + downloads + upgrades)

    def _upgrade_task(self, gift_id, only=None):
        """Copy one collection's art, or just its model named ``only``."""
        async def task():
            raw = await self.client.fetch_upgrade_attributes(gift_id)
            traits = {"model": [], "pattern": []}
            for attribute in raw.attributes:
                kind = {"StarGiftAttributeModel": "model",
                        "StarGiftAttributePattern": "pattern"}.get(type(attribute).__name__)
                if kind:
                    traits[kind].append((attribute.name, attribute.document))

            def publish():
                self._write(f"index/{int(gift_id)}.json", {
                    kind: [dict(name=name, **files) for name, document in entries
                           if (files := self._files(document.id))]
                    for kind, entries in traits.items()})

            publish()
            downloads = []
            for kind, entries in traits.items():
                for name, document in entries:
                    if only is None or (kind == "model" and name == only):
                        downloads += self._wanted(document, publish)
            # Finish one collection before asking for the next.
            self.queue.extendleft(reversed(downloads))
        return task

    def _files(self, document_id):
        """The stored files of one document; empty until its animation exists."""
        if not (self.root / "files" / f"{document_id}.tgs").is_file():
            return {}
        found = {"file": str(document_id)}
        for extension in ("webp", "png", "jpg"):
            if (self.root / "files" / f"{document_id}.{extension}").is_file():
                found["image"] = extension
                break
        return found

    def _wanted(self, document, publish):
        if document.mime_type != STICKER_MIME or self._blocked(document.id):
            return []
        have = self._files(document.id)
        tasks = []
        if not have and document.size <= MAX_ANIMATION_BYTES:
            tasks.append(self._animation_task(document, publish))
        still = still_of(document)
        if still is not None and "image" not in have:
            tasks.append(self._image_task(document, still, publish))
        return tasks

    def _animation_task(self, document, publish):
        async def task():
            data = await self.client.download(document)
            if not data or data[:2] != b"\x1f\x8b" or len(data) > MAX_ANIMATION_BYTES:
                raise ValueError("not an animated sticker")
            self._store(f"files/{document.id}.tgs", data)
            publish()
        return task

    def _image_task(self, document, still, publish):
        async def task():
            data = await self.client.download(document, thumb=still)
            extension = image_extension(data or b"")
            if extension is None or len(data) > MAX_IMAGE_BYTES:
                raise ValueError("not a picture")
            self._store(f"files/{document.id}.{extension}", data)
            publish()
        return task

    def _blocked(self, document_id):
        """Takedown list: one document id a line."""
        try:
            return str(document_id) in (self.root / "blocked.txt").read_text().split()
        except FileNotFoundError:
            return False

    def _publish_gifts(self):
        self._write("index/gifts.json", {"gifts": [
            {**{k: v for k, v in gift.items() if k != "document_id"}, **files}
            for gift in self.gifts if (files := self._files(gift["document_id"]))]})

    def _write(self, name, value):
        value["observed_at"] = time.strftime("%Y-%m-%dT%H:%M:%SZ", time.gmtime())
        self._store(name, json.dumps(value, separators=(",", ":")).encode())

    def _store(self, name, data):
        path = self.root / name
        temporary = path.with_name(path.name + ".tmp")
        temporary.write_bytes(data)
        os.chmod(temporary, 0o644)
        os.replace(temporary, path)
