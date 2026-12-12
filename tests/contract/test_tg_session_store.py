"""Encrypted Telegram session store contracts (synthetic files only).

No live broker, session or credential is used: a fake opener stands in
for the custody sidecar and returns closed-shape envelope fixtures.
"""

import io
import json
import os
import stat
import sys
import tempfile
import threading
import unittest
import urllib.error
from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer
from pathlib import Path
from unittest import mock

ROOT = Path(__file__).resolve().parents[2]
sys.path.insert(0, str(ROOT / "services/tg-ingest"))

from lochin_tg_ingest.session_store import (
    EncryptedSessionFile,
    SessionStore,
    SessionStoreError,
)

SUBJECT = "123e4567-e89b-42d3-a456-426614174000"
SESSION = "1synthetic-session-string-value"
ENVELOPE = {
    "schema_version": 1,
    "algorithm": "AES-256-GCM-RANDOM-NONCE",
    "scope": "telegram-session",
    "subject_id": SUBJECT,
    "key_ref": "123e4567-e89b-42d3-a456-426614174001",
    "ciphertext": "c2VhbGVkLWZpeHR1cmUtdmFsdWUtd2l0aC1lbm91Z2gtbGVuZ3Ro",
}


class FakeResponse(io.BytesIO):
    def __enter__(self):
        return self

    def __exit__(self, *_exc):
        self.close()


class FakeBroker:
    """Records requests; answers the session endpoints by path."""

    def __init__(self, tamper=False):
        self.requests = []
        self.tamper = tamper

    def __call__(self, request, timeout=None):
        body = json.loads(request.data.decode())
        self.requests.append((request.full_url, body, request.headers.get("X-custody-token")))
        if request.full_url.endswith("/v1/session/protect"):
            self.assert_no_plaintext(body)
            envelope = dict(ENVELOPE)
            if self.tamper:
                envelope["scope"] = "synthetic-test"
            return FakeResponse(json.dumps(envelope).encode())
        if request.full_url.endswith("/v1/session/project"):
            return FakeResponse(json.dumps({"session_string": SESSION}).encode())
        if request.full_url.endswith("/v1/forget"):
            return FakeResponse(json.dumps({"forgotten": True}).encode())
        raise AssertionError(request.full_url)

    def assert_no_plaintext(self, body):
        # The fake broker asserts the request shape, never stores values.
        assert set(body) == {"binding", "session_string"}
        assert body["binding"] == {"scope": "telegram-session", "subject_id": SUBJECT}


class SessionStoreTests(unittest.TestCase):
    def make_store(self, opener=None, **kw):
        return SessionStore("http://127.0.0.1:8091", SUBJECT, token="test-token",
                            opener=opener or FakeBroker(), **kw)

    def test_loopback_and_subject_gates(self):
        for url in ["http://203.0.113.9:8091", "https://127.0.0.1:8091", "http://127.0.0.1:8091/x",
                    "http://user@127.0.0.1:8091", "http://127.0.0.1:8091?debug=1",
                    "http://127.0.0.1:8091#frag", "http://127.0.0.1:notaport"]:
            with self.subTest(url=url), self.assertRaises(SessionStoreError):
                SessionStore(url, SUBJECT, token="test-token")
        with self.assertRaises(SessionStoreError):
            SessionStore("http://127.0.0.1:8091", "not-a-uuid", token="test-token")
        # A loopback origin with a trailing slash remains accepted.
        SessionStore("http://127.0.0.1:8091/", SUBJECT, token="test-token", opener=FakeBroker())

    def test_token_required_and_clean(self):
        for token in ["", "has space", "bad\ntoken", "x" * 513]:
            with self.subTest(token=token[:12]), self.assertRaises(SessionStoreError):
                SessionStore("http://127.0.0.1:8091", SUBJECT, token=token, opener=FakeBroker())

    def test_default_opener_disables_redirects_and_proxies(self):
        # With a bogus env proxy set, a default ProxyHandler would be
        # added carrying it; ours must route nowhere (direct loopback).
        bogus = "http://127.0.0.1:9"
        with mock.patch.dict(os.environ, {"http_proxy": bogus, "HTTP_PROXY": bogus}):
            store = SessionStore("http://127.0.0.1:8091", SUBJECT, token="test-token")
        director = store.opener.__self__
        names = [type(handler).__name__ for handler in director.handlers]
        self.assertIn("_NoRedirectHandler", names)
        self.assertNotIn("HTTPRedirectHandler", names)
        proxies = [h for h in director.handlers if type(h).__name__ == "ProxyHandler"]
        for proxy_handler in proxies:
            self.assertEqual(proxy_handler.proxies, {})
        routed = [p for h in proxies for p in h.proxies.values()]
        self.assertNotIn(bogus, routed)
        handler = next(h for h in director.handlers if type(h).__name__ == "_NoRedirectHandler")
        self.assertIsNone(handler.redirect_request(
            None, None, 302, "Found", {}, "http://203.0.113.9/steal"))

    def test_redirect_never_followed_with_token(self):
        hits = []

        class Target(BaseHTTPRequestHandler):
            def do_POST(self):
                length = int(self.headers.get("Content-Length") or 0)
                self.rfile.read(length)
                hits.append((self.path, self.headers.get("X-Custody-Token")))
                body = b'{"forgotten": true}'
                self.send_response(200)
                self.send_header("Content-Length", str(len(body)))
                self.end_headers()
                self.wfile.write(body)

            def log_message(self, *_args):
                pass

        target = ThreadingHTTPServer(("127.0.0.1", 0), Target)
        target_url = "http://127.0.0.1:%d/v1/session/protect" % target.server_address[1]

        class Redirector(BaseHTTPRequestHandler):
            def do_POST(self):
                length = int(self.headers.get("Content-Length") or 0)
                self.rfile.read(length)
                self.send_response(302)
                self.send_header("Location", target_url)
                self.send_header("Content-Length", "0")
                self.end_headers()

            def log_message(self, *_args):
                pass

        redirector = ThreadingHTTPServer(("127.0.0.1", 0), Redirector)
        threads = [threading.Thread(target=s.serve_forever, daemon=True)
                   for s in (target, redirector)]
        for thread in threads:
            thread.start()
        try:
            store = SessionStore(
                "http://127.0.0.1:%d" % redirector.server_address[1],
                SUBJECT, token="test-token")
            with self.assertRaises(SessionStoreError):
                store.protect(SESSION)
            self.assertEqual(hits, [])
        finally:
            redirector.shutdown()
            target.shutdown()
            redirector.server_close()
            target.server_close()

    def test_tampered_base_url_refused_before_send(self):
        broker = FakeBroker()
        store = self.make_store(broker)
        store.base_url = "http://203.0.113.9:8091"
        with self.assertRaises(SessionStoreError):
            store.protect(SESSION)
        self.assertEqual(broker.requests, [])

    def test_protect_project_roundtrip_shape(self):
        broker = FakeBroker()
        store = self.make_store(broker)
        envelope = store.protect(SESSION)
        self.assertEqual(envelope["scope"], "telegram-session")
        self.assertNotIn(SESSION, json.dumps(envelope))
        self.assertEqual(store.project(envelope), SESSION)
        self.assertEqual(broker.requests[0][2], "test-token")
        with self.assertRaises(SessionStoreError):
            store.protect("has space")
        with self.assertRaises(SessionStoreError):
            store.protect("")

    def test_wrong_scope_envelope_rejected(self):
        store = self.make_store(FakeBroker(tamper=True))
        with self.assertRaises(SessionStoreError):
            store.protect(SESSION)

    def test_encrypted_session_file_never_contains_plaintext(self):
        with tempfile.TemporaryDirectory() as folder:
            path = Path(folder) / "session-envelope.json"
            store = self.make_store()
            sealed = EncryptedSessionFile(store, path)
            sealed.save(SESSION)
            on_disk = path.read_text()
            self.assertNotIn(SESSION, on_disk)
            self.assertEqual(json.loads(on_disk)["scope"], "telegram-session")
            with self.assertRaises(SessionStoreError):
                sealed.save(SESSION)  # refuse overwrite
            self.assertEqual(sealed.load(), SESSION)
            sealed.forget()
            self.assertFalse(path.exists())

    def test_save_uses_no_fixed_tmp_name_and_leaves_no_leftovers(self):
        with tempfile.TemporaryDirectory() as folder:
            folder_path = Path(folder)
            sentinel = folder_path / "session-envelope.json.tmp"
            sentinel.write_text("sentinel")
            path = folder_path / "session-envelope.json"
            EncryptedSessionFile(self.make_store(), path).save(SESSION)
            self.assertEqual(sentinel.read_text(), "sentinel")
            self.assertEqual(json.loads(path.read_text())["scope"], "telegram-session")
            self.assertEqual(sorted(p.name for p in folder_path.iterdir()),
                             ["session-envelope.json", "session-envelope.json.tmp"])
            # A failed save (broker unreachable) leaves no temp file behind.
            def broken(request, timeout=None):
                raise urllib.error.URLError("synthetic outage")
            with self.assertRaises(SessionStoreError):
                EncryptedSessionFile(self.make_store(opener=broken),
                                     folder_path / "failed.json").save(SESSION)
            self.assertEqual(sorted(p.name for p in folder_path.iterdir()),
                             ["session-envelope.json", "session-envelope.json.tmp"])

    def test_replace_failure_removes_temp_file(self):
        with tempfile.TemporaryDirectory() as folder:
            folder_path = Path(folder)
            path = folder_path / "session-envelope.json"
            with mock.patch("os.replace", side_effect=OSError("synthetic")):
                with self.assertRaises(SessionStoreError):
                    EncryptedSessionFile(self.make_store(), path).save(SESSION)
            self.assertEqual(list(folder_path.iterdir()), [])

    def test_parent_file_fails_closed(self):
        with tempfile.TemporaryDirectory() as folder:
            blocker = Path(folder) / "blocker"
            blocker.write_text("x")
            with self.assertRaises(SessionStoreError):
                EncryptedSessionFile(self.make_store(),
                                     blocker / "session-envelope.json").save(SESSION)
            self.assertEqual(blocker.read_text(), "x")

    @unittest.skipUnless(os.name == "posix", "POSIX permission bits")
    def test_posix_modes_and_chmod_failure_is_loud(self):
        with tempfile.TemporaryDirectory() as folder:
            sub = Path(folder) / "private"
            sub.mkdir()
            os.chmod(sub, 0o755)
            path = sub / "session-envelope.json"
            with mock.patch("os.chmod", side_effect=OSError("synthetic")):
                with self.assertRaises(SessionStoreError):
                    EncryptedSessionFile(self.make_store(), path).save(SESSION)
            self.assertFalse(path.exists())
            self.assertEqual(list(sub.iterdir()), [])
            EncryptedSessionFile(self.make_store(), path).save(SESSION)
            self.assertEqual(stat.S_IMODE(path.stat().st_mode), 0o600)
            self.assertEqual(stat.S_IMODE(sub.stat().st_mode), 0o700)

    def test_error_messages_never_echo_values(self):
        store = self.make_store()
        try:
            store.project({"scope": "telegram-session", "subject_id": SUBJECT,
                           "extra": SESSION})
        except SessionStoreError as exc:
            self.assertNotIn(SESSION, str(exc))
        else:
            self.fail("malformed envelope accepted")


if __name__ == "__main__":
    unittest.main()
