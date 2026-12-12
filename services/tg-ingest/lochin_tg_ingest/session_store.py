"""Encrypted Telegram session persistence via the loopback custody broker.

The session string is sealed broker-side (libs/privacy, scope
``telegram-session``). This module only ever writes the resulting
ciphertext envelope to disk; plaintext exists in worker memory between
project and Telethon ``StringSession`` construction. The interactive
probe flow in ops/probe_sources.py intentionally stays memory-only;
production pollers consume this store instead.

Hardening: the custody token is mandatory, requests are pinned to a
loopback HTTP origin and re-validated per request, redirects and
proxies are disabled in the default opener so credentials can never
be diverted off-loopback, and the envelope file is created atomically
with 0600 permissions inside a 0700 directory (enforced on POSIX,
the custody deployment target).
"""

import json
import os
import re
import secrets
import stat
import urllib.error
import urllib.parse
import urllib.request
from pathlib import Path

SCOPE = "telegram-session"
_UUID4 = re.compile(r"^[0-9a-f]{8}-[0-9a-f]{4}-4[0-9a-f]{3}-[89ab][0-9a-f]{3}-[0-9a-f]{12}$")
_ENVELOPE_KEYS = {"schema_version", "algorithm", "scope", "subject_id", "key_ref", "ciphertext"}
_MAX_ENVELOPE_BYTES = 4096
_MAX_SESSION_CHARS = 1024
_LOOPBACK_HOSTS = ("127.0.0.1", "localhost", "::1")


class SessionStoreError(ValueError):
    def __init__(self):
        super().__init__("Telegram session custody unavailable; no session material disclosed")


class _NoRedirectHandler(urllib.request.HTTPRedirectHandler):
    """Refuse every redirect: a 3xx must never carry the custody token
    or a session string to another origin."""

    def redirect_request(self, req, fp, code, msg, headers, newurl):
        return None


def _split_ok(url, base=False):
    if not isinstance(url, str) or not url:
        return False
    if any(c.isspace() or ord(c) < 0x20 or ord(c) == 0x7f for c in url):
        return False
    try:
        parts = urllib.parse.urlsplit(url)
        parts.port  # malformed ports raise ValueError here
    except ValueError:
        return False
    if parts.scheme != "http" or parts.username is not None or parts.password is not None:
        return False
    if parts.hostname not in _LOOPBACK_HOSTS:
        return False
    if base and (parts.path not in ("", "/") or parts.query or parts.fragment):
        return False
    return True


def _loopback_ok(base_url):
    return _split_ok(base_url, base=True)


def _pinned_ok(url):
    return _split_ok(url)


def _token_ok(token):
    return (isinstance(token, str) and bool(token) and len(token) <= 512
            and not any(c.isspace() or ord(c) < 0x20 or ord(c) == 0x7f for c in token))


def _session_string_ok(value):
    return (isinstance(value, str) and bool(value) and len(value) <= _MAX_SESSION_CHARS
            and not any(c.isspace() or ord(c) < 0x20 or ord(c) == 0x7f for c in value))


def _ensure_private_parent(parent):
    """Create ``parent`` if needed and tighten it to 0700.

    A pre-existing directory is tightened too; if 0700 cannot be
    achieved (POSIX), fail closed instead of storing an envelope in
    a group/world-accessible directory.
    """
    try:
        parent.mkdir(parents=True, exist_ok=True, mode=0o700)
    except OSError:
        raise SessionStoreError() from None
    if os.name != "posix":
        # Windows ACLs are not represented by mode bits; directory
        # creation above is best-effort there.
        return
    try:
        if stat.S_IMODE(parent.stat().st_mode) & 0o077:
            os.chmod(parent, 0o700)
        mode = stat.S_IMODE(parent.stat().st_mode)
    except OSError:
        raise SessionStoreError() from None
    if mode & 0o077:
        raise SessionStoreError()


class SessionStore:
    """Client for the custody sidecar session endpoints.

    ``base_url`` is pinned to a loopback HTTP origin and re-validated
    on every request before the token or any session material is
    sent. The default opener disables redirects and proxies; an
    injected ``opener`` (tests) is used as supplied.
    """

    def __init__(self, base_url, subject_id, token="", timeout=10, opener=None):
        if not _loopback_ok(base_url):
            raise SessionStoreError()
        if not isinstance(subject_id, str) or not _UUID4.fullmatch(subject_id):
            raise SessionStoreError()
        if not _token_ok(token):
            raise SessionStoreError()
        self.base_url = base_url.rstrip("/")
        self.subject_id = subject_id
        self.token = token
        self.timeout = timeout
        if opener is not None:
            self.opener = opener
        else:
            # An empty ProxyHandler suppresses the env-based default
            # proxy handler and registers no proxy methods itself, so
            # requests always go directly to the pinned loopback URL.
            self.opener = urllib.request.build_opener(
                urllib.request.ProxyHandler({}), _NoRedirectHandler()).open

    def _binding(self):
        return {"scope": SCOPE, "subject_id": self.subject_id}

    def _post(self, path, payload):
        url = self.base_url + path
        if not _pinned_ok(url):
            raise SessionStoreError()
        body = json.dumps(payload).encode("utf-8")
        request = urllib.request.Request(
            url, data=body, method="POST",
            headers={"Content-Type": "application/json", "X-Custody-Token": self.token},
        )
        try:
            with self.opener(request, timeout=self.timeout) as response:
                geturl = getattr(response, "geturl", None)
                if callable(geturl):
                    try:
                        final_url = geturl()
                    except (ValueError, AttributeError, OSError):
                        raise SessionStoreError() from None
                    if final_url and not _pinned_ok(final_url):
                        raise SessionStoreError()
                status = getattr(response, "status", None)
                if isinstance(status, int) and status != 200:
                    raise SessionStoreError()
                raw = response.read(_MAX_ENVELOPE_BYTES + 1)
        except SessionStoreError:
            raise
        except (urllib.error.URLError, TimeoutError, OSError, ValueError):
            raise SessionStoreError() from None
        if len(raw) > _MAX_ENVELOPE_BYTES:
            raise SessionStoreError()
        try:
            return json.loads(raw.decode("utf-8"))
        except (ValueError, UnicodeError):
            raise SessionStoreError() from None

    @staticmethod
    def _check_envelope(value, subject_id):
        if not isinstance(value, dict) or set(value) != _ENVELOPE_KEYS:
            raise SessionStoreError()
        if value["scope"] != SCOPE or value["subject_id"] != subject_id or value["schema_version"] != 1:
            raise SessionStoreError()
        return value

    def protect(self, session_string):
        """Seal a session string; returns the ciphertext envelope dict."""
        if not _session_string_ok(session_string):
            raise SessionStoreError()
        envelope = self._post("/v1/session/protect", {
            "binding": self._binding(), "session_string": session_string,
        })
        return self._check_envelope(envelope, self.subject_id)

    def project(self, envelope):
        """Reveal a sealed session string into memory for StringSession use."""
        self._check_envelope(envelope, self.subject_id)
        result = self._post("/v1/session/project", {
            "binding": self._binding(), "envelope": envelope,
        })
        if not isinstance(result, dict) or set(result) != {"session_string"}:
            raise SessionStoreError()
        value = result["session_string"]
        if not _session_string_ok(value):
            raise SessionStoreError()
        return value

    def forget(self):
        """Destroy the subject's key material broker-side (crypto-shredding)."""
        result = self._post("/v1/forget", {"binding": self._binding()})
        if result != {"forgotten": True}:
            raise SessionStoreError()


class EncryptedSessionFile:
    """Envelope-only on-disk form of one sealed Telegram session.

    The file contains ciphertext plus routing metadata, never the
    session string. ``save`` refuses to overwrite unless ``replace``;
    ``load`` projects through the broker at call time, so a forgotten
    subject fails closed instead of reviving old material. The temp
    file is created atomically (``O_CREAT|O_EXCL|O_WRONLY``, 0600,
    random name in the same directory) and permission failures are
    fatal, never ignored.
    """

    def __init__(self, store, path):
        self.store = store
        self.path = Path(path)

    def save(self, session_string, replace=False):
        if self.path.exists() and not replace:
            raise SessionStoreError()
        envelope = self.store.protect(session_string)
        data = (json.dumps(envelope, indent=2) + "\n").encode("utf-8")
        parent = self.path.parent
        if str(parent) not in ("", "."):
            _ensure_private_parent(parent)
        tmp_path = None
        fd = None
        try:
            for _attempt in range(5):
                candidate = parent / (".%s.%s.tmp" % (self.path.name, secrets.token_hex(8)))
                try:
                    fd = os.open(candidate, os.O_CREAT | os.O_EXCL | os.O_WRONLY, 0o600)
                except FileExistsError:
                    continue
                tmp_path = candidate
                break
            if fd is None:
                raise SessionStoreError()
            stream = os.fdopen(fd, "wb")
            fd = None
            with stream:
                if os.name == "posix":
                    os.fchmod(stream.fileno(), 0o600)
                stream.write(data)
                stream.flush()
                os.fsync(stream.fileno())
            os.replace(tmp_path, self.path)
            tmp_path = None
        except SessionStoreError:
            raise
        except OSError:
            raise SessionStoreError() from None
        finally:
            if fd is not None:
                try:
                    os.close(fd)
                except OSError:
                    pass
            if tmp_path is not None:
                try:
                    tmp_path.unlink()
                except OSError:
                    pass

    def load(self):
        try:
            raw = self.path.read_bytes()
        except OSError:
            raise SessionStoreError() from None
        if len(raw) > _MAX_ENVELOPE_BYTES + 64:
            raise SessionStoreError()
        try:
            envelope = json.loads(raw.decode("utf-8"))
        except (ValueError, UnicodeError):
            raise SessionStoreError() from None
        return self.store.project(envelope)

    def forget(self):
        self.store.forget()
        try:
            self.path.unlink()
        except FileNotFoundError:
            pass
        except OSError:
            raise SessionStoreError() from None
