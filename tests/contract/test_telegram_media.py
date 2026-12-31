"""Gift art copying (offline fakes only; no Telegram, broker or network)."""

import asyncio
import json
import sys
import tempfile
import unittest
from pathlib import Path

ROOT = Path(__file__).resolve().parents[2]
sys.path.insert(0, str(ROOT / "services/tg-ingest"))
sys.path.insert(0, str(ROOT / "ops"))

from falcn_tg_ingest.media_mirror import MediaMirror
from falcn_tg_ingest.resale_adapter import ResaleFloodWaitError
from telegram_refresh import RefreshWorker

TGS = b"\x1f\x8b" + b"animation"
WEBP = b"RIFF\x00\x00\x00\x00WEBPpicture"


def fake(kind, /, **fields):
    """An object whose type carries a Telegram constructor's name."""
    value = type(kind, (), {})()
    value.__dict__.update(fields)
    return value


def sticker(document_id, mime="application/x-tgsticker"):
    return fake("Document", id=document_id, mime_type=mime, size=100,
                thumbs=[fake("PhotoPathSize", type="j"), fake("PhotoSize", type="m", w=128, h=128)])


class FloodWaitError(Exception):
    seconds = 40


class Client:
    def __init__(self):
        self.calls = []
        self.fail = None

    async def fetch_catalog(self):
        self.calls.append("catalog")
        plain = fake("StarGift", id=7, sticker=sticker(70), title=None, stars=15, limited=False,
                     sold_out=False, upgrade_stars=None, upgrade_variants=None)
        upgradable = fake("StarGift", id=8, sticker=sticker(80), title="Fixture Bloom", stars=250,
                          limited=True, sold_out=True, upgrade_stars=25, upgrade_variants=None)
        return fake("StarGifts", gifts=[plain, upgradable])

    async def fetch_upgrade_attributes(self, gift_id):
        self.calls.append(f"attributes {gift_id}")
        return fake("StarGiftUpgradeAttributes", attributes=[
            fake("StarGiftAttributeModel", name="Durov\u2019s Choice", document=sticker(81)),
            fake("StarGiftAttributePattern", name="Stars", document=sticker(82)),
            fake("StarGiftAttributeBackdrop", name="Blue")])

    async def download(self, document, thumb=None):
        if self.fail:
            raise self.fail
        self.calls.append(f"{'image' if thumb else 'file'} {document.id}")
        return WEBP if thumb else TGS


class Bucket:
    async def wait(self):
        pass


class MediaMirrorTests(unittest.TestCase):
    def setUp(self):
        self.folder = tempfile.TemporaryDirectory()
        self.root = Path(self.folder.name)
        self.client = Client()
        self.now = 1000.0
        self.mirror = MediaMirror(self.root, self.client, Bucket(), clock=lambda: self.now,
                                  free_bytes=lambda path: 10 ** 12)

    def tearDown(self):
        self.folder.cleanup()

    def drain(self):
        async def run():
            steps = 0
            while await self.mirror.step():
                steps += 1
                self.assertLess(steps, 50)
        asyncio.run(run())

    def read(self, name):
        return json.loads((self.root / "index" / name).read_text())

    def test_copies_art_once_and_publishes_only_what_exists(self):
        self.drain()
        self.assertEqual((self.root / "files/81.tgs").read_bytes(), TGS)
        self.assertEqual((self.root / "files/82.webp").read_bytes(), WEBP)
        gifts = self.read("gifts.json")["gifts"]
        self.assertEqual([(g["gift_id"], g["file"], g["image"]) for g in gifts], [("7", "70", "webp"), ("8", "80", "webp")])
        traits = self.read("8.json")
        self.assertEqual(traits["model"], [{"name": "Durov\u2019s Choice", "file": "81", "image": "webp"}])
        self.assertEqual(traits["pattern"], [{"name": "Stars", "file": "82", "image": "webp"}])
        self.assertNotIn("attributes 7", self.client.calls)
        # The next cycle asks for the lists again and downloads nothing.
        self.client.calls.clear()
        self.now += 7 * 3600
        self.drain()
        self.assertEqual(self.client.calls, ["catalog", "attributes 8"])

    def test_website_models_are_copied_before_everything_else(self):
        self.mirror.first_models = {8: "Durov\u2019s Choice"}
        self.drain()
        self.assertEqual(self.client.calls[:4], ["catalog", "attributes 8", "file 81", "image 81"])
        # The rest of that collection still follows in its turn, once each.
        self.assertEqual(self.client.calls.count("file 81"), 1)
        self.assertEqual(self.client.calls[-3:], ["attributes 8", "file 82", "image 82"])
        self.assertEqual(len(self.read("8.json")["model"]), 1)

    def test_takedown_list_and_full_disk(self):
        (self.root / "blocked.txt").write_text("81\n")
        self.drain()
        self.assertFalse((self.root / "files/81.tgs").exists())
        self.assertEqual(self.read("8.json")["model"], [])
        full = MediaMirror(self.root, self.client, Bucket(), clock=lambda: self.now, free_bytes=lambda path: 0)
        self.client.calls.clear()
        self.assertFalse(asyncio.run(full.step()))
        self.assertEqual(self.client.calls, [])

    def test_a_broken_file_is_skipped_and_a_flood_wait_parks_the_account(self):
        self.client.fail = ValueError("broken")

        async def one_bad_file():
            await self.mirror.step()
            await self.mirror.step()
        asyncio.run(one_bad_file())
        self.assertTrue(self.mirror.queue)
        self.client.fail = FloodWaitError()
        with self.assertRaises(ResaleFloodWaitError):
            asyncio.run(self.mirror.step())

        park = self.root / "park"
        worker = RefreshWorker(None, park)
        self.now += 3600
        asyncio.run(self.mirror.step())
        asyncio.run(worker.mirror_once(self.mirror))
        self.assertGreater(worker.parked_until, 0)
        self.assertTrue(park.exists())

    def test_live_requests_come_first(self):
        worker = RefreshWorker(None, self.root / "park")
        worker.pending["busy"] = object()
        asyncio.run(worker.mirror_once(self.mirror))
        self.assertEqual(self.client.calls, [])


if __name__ == "__main__":
    unittest.main()
