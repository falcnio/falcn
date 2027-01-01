"""Validate the real gateway's HTTP responses against the embedded OpenAPI.

Run from the repository root: python -m unittest discover -s tests/contract -v
"""

import json
import os
from pathlib import Path
import socket
import subprocess
import tempfile
import time
import unittest
import urllib.error
import urllib.request

from jsonschema import Draft202012Validator, FormatChecker
from openapi_spec_validator import validate

ROOT = Path(__file__).resolve().parents[2]


class APIContract(unittest.TestCase):
    @classmethod
    def setUpClass(cls):
        cls.spec = json.loads((ROOT / "api/openapi.json").read_text(encoding="utf-8"))
        validate(cls.spec)
        cls.temp = tempfile.TemporaryDirectory(prefix="lochin-contract-")
        cls.addClassCleanup(cls.temp.cleanup)
        binary = Path(cls.temp.name) / ("gateway.exe" if os.name == "nt" else "gateway")
        subprocess.run(
            ["go", "build", "-o", str(binary), "./services/api-gateway/cmd/gateway"],
            cwd=ROOT, check=True, timeout=120,
        )
        with socket.socket() as sock:
            sock.bind(("127.0.0.1", 0))
            port = sock.getsockname()[1]
        cls.base = f"http://127.0.0.1:{port}"
        cls.process = subprocess.Popen(
            [str(binary), "-addr", f"127.0.0.1:{port}"], cwd=ROOT,
            env={**os.environ, "LOCHIN_ALLOW_INSECURE_NO_AUTH": "1"},
            stdout=subprocess.DEVNULL, stderr=subprocess.DEVNULL,
            creationflags=subprocess.CREATE_NO_WINDOW if os.name == "nt" else 0,
        )
        cls.addClassCleanup(cls.stop_process)
        for _ in range(100):
            if cls.process.poll() is not None:
                raise RuntimeError("gateway exited during startup")
            try:
                with urllib.request.urlopen(cls.base + "/health/live", timeout=1):
                    return
            except urllib.error.URLError:
                time.sleep(0.05)
        raise RuntimeError("gateway failed to become live")

    @classmethod
    def stop_process(cls):
        cls.process.terminate()
        try:
            cls.process.wait(timeout=5)
        except subprocess.TimeoutExpired:
            cls.process.kill()
            cls.process.wait(timeout=5)

    def fetch(self, path, method="GET", headers=None, data=None):
        req = urllib.request.Request(self.base + path, method=method, headers=headers or {}, data=data)
        try:
            response = urllib.request.urlopen(req, timeout=5)
        except urllib.error.HTTPError as error:
            response = error
        with response:
            return response.status, response.headers, response.read()

    def validate_response(self, path, status, headers, body, method="get"):
        operation = self.spec["paths"][path][method]
        responses = operation["responses"]
        response = responses[str(status)] if str(status) in responses else responses["default"]
        for name, header in response.get("headers", {}).items():
            if name.lower() == "retry-after" and status != 503:
                continue
            self.assertIn(name, headers)
        media_type = headers["Content-Type"].split(";", 1)[0]
        schema = response["content"][media_type]["schema"]
        root = {"components": self.spec["components"], **schema}
        Draft202012Validator(root, format_checker=FormatChecker()).validate(json.loads(body))

    def test_live_responses_match_spec(self):
        for path, expected in {
            "/health/live": 200, "/health/ready": 503,
            "/v1/status": 200, "/v1/coverage": 503, "/v1/collections:grid": 503, "/v1/collections/1/original": 503,
        }.items():
            with self.subTest(path=path):
                status, headers, body = self.fetch(path)
                self.assertEqual(status, expected)
                spec_path = "/v1/collections/{id}/original" if path.endswith("/original") else path
                self.validate_response(spec_path, status, headers, body)

    def test_refresh_validation_and_unavailable_source(self):
        path = "/v1/items:refreshTelegram"
        for data, expected in [(b'{"collection":"gift-1","limit":24,"model":["Alpha"]}', 503),
                               (b'{"collection":"gift-1","limit":24,"market":"other"}', 400),
                               (b'{"collection":"gift-1","limit":0}', 400)]:
            status, headers, body = self.fetch(path, "POST", {"Content-Type": "application/json"}, data)
            self.assertEqual(status, expected)
            self.validate_response(path, status, headers, body, "post")

    def test_purchase_lookup_validation_and_unavailable_source(self):
        for path, template, expected in [("/v1/usernames/fixtureuser/purchase", "/v1/usernames/{username}/purchase", 503),
                                         ("/v1/numbers/88800001314/purchase", "/v1/numbers/{number}/purchase", 503),
                                         ("/v1/numbers/12345/purchase", "/v1/numbers/{number}/purchase", 400)]:
            status, headers, body = self.fetch(path)
            self.assertEqual(status, expected)
            self.validate_response(template, status, headers, body)

    def test_unowned_search_validation_and_unavailable_source(self):
        for query, expected in [("fixtureuser", 503), ("ab", 400), ("bad%20name", 400)]:
            status, headers, body = self.fetch("/v1/usernames:unowned?q=" + query)
            self.assertEqual(status, expected)
            self.validate_response("/v1/usernames:unowned", status, headers, body)

    def test_username_search_validation_and_unavailable_source(self):
        for query, expected in [("q=fixtureuser", 503), ("status=auction", 503), ("q=ab", 400), ("", 400),
                                ("status=taken", 400), ("q=fixtureuser&status=owned", 400)]:
            status, headers, body = self.fetch("/v1/usernames:search?" + query)
            self.assertEqual(status, expected)
            self.validate_response("/v1/usernames:search", status, headers, body)

    def test_username_page_validation_and_unavailable_source(self):
        for name, expected in [("fixtureuser", 503), ("ab", 400)]:
            status, headers, body = self.fetch("/v1/usernames/" + name + "/fragment")
            self.assertEqual(status, expected)
            self.validate_response("/v1/usernames/{username}/fragment", status, headers, body)

    def test_stored_username_list_validation_and_unavailable_store(self):
        for query, expected in [("", 503), ("status=auction&limit=5", 503), ("status=owned", 400), ("limit=0", 400)]:
            status, headers, body = self.fetch("/v1/usernames:stored?" + query)
            self.assertEqual(status, expected)
            self.validate_response("/v1/usernames:stored", status, headers, body)

    def test_number_fragment_routes_validation_and_unavailable_source(self):
        for path, template, expected in [("/v1/numbers:search?q=88801920168", "/v1/numbers:search", 503),
                                         ("/v1/numbers:search?status=sold", "/v1/numbers:search", 503),
                                         ("/v1/numbers:search?q=5327", "/v1/numbers:search", 400),
                                         ("/v1/numbers:search?status=taken", "/v1/numbers:search", 400),
                                         ("/v1/numbers:stored", "/v1/numbers:stored", 503),
                                         ("/v1/numbers:stored?status=taken", "/v1/numbers:stored", 400),
                                         ("/v1/numbers/88801920168/fragment", "/v1/numbers/{number}/fragment", 503),
                                         ("/v1/numbers/12345/fragment", "/v1/numbers/{number}/fragment", 400)]:
            status, headers, body = self.fetch(path)
            self.assertEqual(status, expected, path)
            self.validate_response(template, status, headers, body)

    def test_gift_fragment_route_without_a_database(self):
        status, headers, body = self.fetch("/v1/items/FixtureBloom-1/fragment")
        self.assertEqual(status, 503)
        self.validate_response("/v1/items/{slug}/fragment", status, headers, body)

    def test_gift_ownership_route_without_a_database(self):
        status, headers, body = self.fetch("/v1/items/FixtureBloom-1/ownership")
        self.assertEqual(503, status)
        self.validate_response("/v1/items/{slug}/ownership", status, headers, body)

    def test_unimplemented_and_disallowed_requests_are_problems(self):
        for path, method, expected in [("/v1/items", "GET", 503), ("/v1/status", "POST", 405)]:
            status, headers, body = self.fetch(path, method)
            self.assertEqual(status, expected)
            root = {"components": self.spec["components"], "$ref": "#/components/schemas/Problem"}
            Draft202012Validator(root, format_checker=FormatChecker()).validate(json.loads(body))
            self.assertEqual(headers["Content-Type"], "application/problem+json")

    def test_embedded_schema_etag_and_head(self):
        status, headers, body = self.fetch("/v1/schema")
        self.assertEqual(status, 200)
        self.assertEqual(json.loads(body), self.spec)
        status, _, body = self.fetch("/v1/schema", headers={"If-None-Match": headers["ETag"]})
        self.assertEqual((status, body), (304, b""))
        for path in self.spec["paths"]:
            with self.subTest(path=path):
                status, headers, body = self.fetch(path, method="HEAD")
                self.assertEqual(body, b"")
                self.assertIn("Falcn-Request-Id", headers)

    def test_metrics_are_real_and_do_not_contain_query_identifiers(self):
        self.fetch("/unknown-private-peer")
        status, headers, body = self.fetch("/metrics")
        self.assertEqual(status, 200)
        self.assertIn(b"lochin_http_requests_total", body)
        self.assertNotIn(b"unknown-private-peer", body)
        self.assertIn("text/plain", headers["Content-Type"])


if __name__ == "__main__":
    unittest.main()
