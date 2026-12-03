"""Prevent credential routing mistakes and source payloads escaping a smoke check."""

import json
import sys
from types import ModuleType, SimpleNamespace
import unittest
from unittest.mock import AsyncMock, MagicMock, patch

from ops import probe_sources as probe


class SourceProbeTests(unittest.TestCase):
    def setUp(self):
        self.config = {"chain": {"provider": "toncenter", "api_key": "synthetic_key_for_tests_only"}}

    def test_one_fixed_host_request_and_aggregate_output(self):
        connection = MagicMock()
        response = connection.getresponse.return_value
        response.status = 200
        response.read.return_value = json.dumps({"nft_transfers": [{"old_owner": "PRIVATE", "custom_payload": "PRIVATE"}],
                                                  "metadata": {"PRIVATE": "PRIVATE"}}).encode()
        with patch.object(probe.http.client, "HTTPSConnection", return_value=connection) as factory:
            result = probe.probe_toncenter(self.config)
        factory.assert_called_once_with("toncenter.com", timeout=15)
        connection.request.assert_called_once()
        self.assertEqual(connection.request.call_args.args, ("GET", probe.TONCENTER_PATH))
        self.assertEqual(result["status"], "connected")
        self.assertEqual(result["row_count"], 1)
        self.assertNotIn("PRIVATE", json.dumps(result))
        self.assertNotIn(self.config["chain"]["api_key"], json.dumps(result))
        connection.close.assert_called_once()

    def test_wrong_provider_never_sends_key(self):
        self.config["chain"]["provider"] = "tonapi"
        with patch.object(probe.http.client, "HTTPSConnection") as factory:
            with self.assertRaises(probe.ProbeError):
                probe.probe_toncenter(self.config)
        factory.assert_not_called()

    def test_errors_redirects_malformed_and_oversized_responses_do_not_retry(self):
        for status, body in [(401, b"PRIVATE"), (302, b"PRIVATE"), (429, b"PRIVATE"),
                             (200, b"bad json"), (200, b"x" * (probe.MAX_RESPONSE_BYTES + 1)),
                             (200, b'{"nft_transfers": [null]}')]:
            with self.subTest(status=status, size=len(body)):
                connection = MagicMock()
                response = connection.getresponse.return_value
                response.status, response.read.return_value = status, body
                with patch.object(probe.http.client, "HTTPSConnection", return_value=connection):
                    result = probe.probe_toncenter(self.config)
                self.assertEqual(result["status"], "unavailable")
                self.assertNotIn("PRIVATE", json.dumps(result))
                connection.request.assert_called_once()
                if status != 200:
                    response.read.assert_not_called()


class TelegramProbeTests(unittest.IsolatedAsyncioTestCase):
    async def exercise_login(self, failure=None, observer_failure=False):
        client = AsyncMock()
        client.send_code_request.return_value = SimpleNamespace(phone_code_hash="PRIVATE")
        client.return_value = SimpleNamespace(gifts=["PRIVATE", "PRIVATE"])
        client.log_out.return_value = True
        session = MagicMock()
        factory = MagicMock(return_value=client)
        rpc_error = type("RPCError", (Exception,), {})
        errors = SimpleNamespace(RPCError=rpc_error,
                                 FloodWaitError=type("FloodWaitError", (rpc_error,), {}),
                                 SessionPasswordNeededError=type("SessionPasswordNeededError", (rpc_error,), {}))
        if failure:
            client.sign_in.side_effect = type(failure, (rpc_error,), {})("PRIVATE PHONE/CODE")
        telethon = ModuleType("telethon")
        telethon.TelegramClient, telethon.errors = factory, errors
        request = MagicMock(return_value="SYNTHETIC_REQUEST")
        telethon.functions = SimpleNamespace(payments=SimpleNamespace(GetStarGiftsRequest=request))
        sessions = ModuleType("telethon.sessions")
        sessions.MemorySession = MagicMock(return_value=session)
        tl = ModuleType("telethon.tl.alltlobjects")
        tl.LAYER = 1
        config = {"telegram": {"api_id": "1234", "api_hash": "a" * 32}}
        modules = {"telethon": telethon, "telethon.sessions": sessions, "telethon.tl.alltlobjects": tl}
        with patch.dict(sys.modules, modules), patch.object(sys.stdin, "isatty", return_value=True), \
                patch.object(probe.getpass, "getpass", side_effect=["PRIVATE_PHONE", "PRIVATE_CODE"]):
            async def observer(client, catalog):
                error = RuntimeError if observer_failure == "unexpected" else rpc_error
                raise error("PRIVATE PHONE/CODE/RAW RESPONSE")
            result = await probe.probe_telegram(config, after_catalog=observer if observer_failure else None)
        return result, client, session, request, factory

    async def test_transient_login_discards_payload_and_logs_out(self):
        result, client, session, request, factory = await self.exercise_login()
        self.assertEqual(result["status"], "connected")
        self.assertEqual(result["catalog_count"], 2)
        self.assertEqual(result["logout"], "confirmed")
        self.assertNotIn("PRIVATE", json.dumps(result))
        self.assertFalse(session.save_entities)
        session.save.assert_not_called()
        request.assert_called_once_with(hash=0)
        client.assert_awaited_once_with("SYNTHETIC_REQUEST")
        client.log_out.assert_awaited_once()
        client.disconnect.assert_awaited_once()
        options = factory.call_args.kwargs
        self.assertEqual(options["request_retries"], 0)
        self.assertEqual(options["flood_sleep_threshold"], 0)
        self.assertFalse(options["receive_updates"])

    async def test_login_failure_exposes_only_allowlisted_error_and_stage(self):
        for error, expected in [("PhoneCodeInvalidError", "login_code_invalid"),
                                ("PhoneCodeExpiredError", "login_code_expired"),
                                ("UnexpectedPrivateClass", "telegram_rpc_error")]:
            with self.subTest(error=error):
                result, client, session, request, factory = await self.exercise_login(error)
                self.assertEqual(result["status"], "unavailable")
                self.assertEqual(result["error_code"], expected)
                self.assertEqual(result["stage"], "sign_in")
                self.assertEqual(result["catalog_request_count"], 0)
                self.assertNotIn("PRIVATE", json.dumps(result))
                self.assertNotIn("UnexpectedPrivateClass", json.dumps(result))
                client.assert_not_awaited()
                client.log_out.assert_not_awaited()
                client.disconnect.assert_awaited_once()

    async def test_capture_failure_cannot_report_connected_from_catalog_alone(self):
        for failure in (True, "unexpected"):
            result, client, session, request, factory = await self.exercise_login(observer_failure=failure)
            self.assertEqual(result["status"], "unavailable")
            self.assertEqual(result["stage"], "sanitize_capture")
            self.assertEqual(result["logout"], "confirmed")
            self.assertNotIn("PRIVATE", json.dumps(result))


if __name__ == "__main__":
    unittest.main()
