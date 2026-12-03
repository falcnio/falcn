"""Opt-in source checks; default reports are aggregate-only, capture hooks filter public facts."""

import argparse
import asyncio
import datetime as dt
import getpass
import http.client
import json
import logging
import os
from pathlib import Path
import re
import sys
import time

ROOT = Path(__file__).resolve().parents[1]
TONCENTER_PATH = "/api/v3/nft/transfers?limit=1&sort=desc"
MAX_RESPONSE_BYTES = 1024 * 1024
RPC_FAILURES = {
    "PhoneCodeInvalidError": "login_code_invalid",
    "PhoneCodeEmptyError": "login_code_empty",
    "PhoneCodeExpiredError": "login_code_expired",
    "PhoneNumberInvalidError": "phone_number_invalid",
    "PhoneNumberBannedError": "phone_number_banned",
    "PhoneNumberFloodError": "phone_login_limited",
    "PhonePasswordFloodError": "two_factor_limited",
    "PasswordHashInvalidError": "two_factor_password_invalid",
    "SessionPasswordNeededError": "two_factor_required",
    "ApiIdInvalidError": "app_credentials_rejected",
    "ApiIdPublishedFloodError": "app_credentials_limited",
    "AuthRestartError": "login_restart_required",
    "AuthKeyUnregisteredError": "session_not_authorized",
    "SessionRevokedError": "session_revoked",
    "SessionExpiredError": "session_expired",
    "UserDeactivatedError": "account_unavailable",
    "UserDeactivatedBanError": "account_unavailable",
}
WAIT_ERRORS = ("FloodWaitError", "FloodPremiumWaitError", "FloodTestPhoneWaitError", "SlowModeWaitError")


def telegram_wait_seconds(error, errors):
    classes = tuple(getattr(errors, name) for name in WAIT_ERRORS if isinstance(getattr(errors, name, None), type))
    seconds = getattr(error, "seconds", None) if isinstance(error, classes) else None
    return seconds if type(seconds) is int and 0 <= seconds <= 2147483647 else None


class ProbeError(ValueError):
    pass


def default_credentials():
    base = Path(os.environ["LOCALAPPDATA"]) / "Lochin" if os.environ.get("LOCALAPPDATA") else Path.home() / ".config/lochin"
    return base / "secrets/dev-credentials.json"


def load_credentials(path):
    if Path(path).resolve().is_relative_to(ROOT):
        raise ProbeError("Credentials must live outside the source checkout")
    with Path(path).open("rb") as stream:
        raw = stream.read(65537)
    if len(raw) > 65536:
        raise ProbeError("Credential file exceeds the byte budget")
    try:
        config = json.loads(raw)
    except (ValueError, UnicodeError) as error:
        raise ProbeError("Invalid credential configuration") from error
    if not isinstance(config, dict) or config.get("schema_version") != 1:
        raise ProbeError("Invalid credential configuration")
    return config


def probe_toncenter(config):
    chain = config.get("chain")
    if not isinstance(chain, dict) or chain.get("provider") != "toncenter" or not isinstance(chain.get("api_key"), str) or not re.fullmatch(r"[A-Za-z0-9_-]{16,256}", chain["api_key"]):
        raise ProbeError("Toncenter credentials are unavailable")
    connection = http.client.HTTPSConnection("toncenter.com", timeout=15)
    started = time.perf_counter()
    result = {"provider": "toncenter", "method": "GET", "path": TONCENTER_PATH,
              "request_count": 1, "status": "unavailable"}
    try:
        connection.request("GET", TONCENTER_PATH, headers={"X-API-Key": chain["api_key"],
                           "Accept": "application/json", "User-Agent": "Lochin-Connection-Probe/1"})
        response = connection.getresponse()
        result["http_status"] = response.status
        # No redirect, retry, response-body log or raw fixture write, including errors.
        if response.status != 200:
            return result
        data = response.read(MAX_RESPONSE_BYTES + 1)
        if len(data) > MAX_RESPONSE_BYTES:
            return result
        payload = json.loads(data)
        transfers = payload.get("nft_transfers") if isinstance(payload, dict) else None
        if not isinstance(transfers, list) or len(transfers) > 1 or any(not isinstance(row, dict) for row in transfers):
            return result
        result.update(status="connected", row_count=len(transfers))
        return result
    except (OSError, ValueError, RecursionError, http.client.HTTPException):
        return result
    finally:
        result["elapsed_ms"] = round((time.perf_counter() - started) * 1000, 2)
        connection.close()


async def probe_telegram(config, after_catalog=None):
    # Import only for an explicitly requested interactive probe.
    from telethon import TelegramClient, errors, functions
    from telethon.sessions import MemorySession
    from telethon.tl.alltlobjects import LAYER

    telegram = config.get("telegram")
    if not isinstance(telegram, dict) or not re.fullmatch(r"[1-9][0-9]{0,9}", str(telegram.get("api_id", ""))) or not isinstance(telegram.get("api_hash"), str) or not re.fullmatch(r"[0-9a-f]{32}", telegram["api_hash"]):
        raise ProbeError("Telegram app credentials are unavailable")
    if not sys.stdin.isatty():
        raise ProbeError("Telegram login requires an interactive terminal")
    # No SQLite file, exported session, entity cache, updates or automatic flood sleeping.
    logger = logging.getLogger("lochin.probe.telegram")
    logger.handlers = [logging.NullHandler()]
    logger.propagate = False
    session = MemorySession()
    session.save_entities = False
    client = TelegramClient(session, int(telegram["api_id"]), telegram["api_hash"],
                            receive_updates=False, request_retries=0, connection_retries=0,
                            auto_reconnect=False, flood_sleep_threshold=0, timeout=15,
                            base_logger=logger)
    result = {"provider": "telegram", "method": "payments.getStarGifts", "client_layer": LAYER,
              "status": "unavailable", "catalog_request_count": 0, "logout": "not_needed",
              "stage": "connect"}
    authenticated = False
    try:
        await asyncio.wait_for(client.connect(), 30)
        result["stage"] = "request_login_code"
        phone = getpass.getpass("Dedicated Telegram phone with country code (hidden): ").strip()
        sent = await asyncio.wait_for(client.send_code_request(phone), 30)
        result["stage"] = "sign_in"
        code = getpass.getpass("Latest Telegram login code (hidden): ").strip()
        try:
            await asyncio.wait_for(client.sign_in(phone, code, phone_code_hash=sent.phone_code_hash), 30)
        except errors.SessionPasswordNeededError:
            result["stage"] = "two_factor"
            password = getpass.getpass("Telegram 2FA password (hidden): ")
            await asyncio.wait_for(client.sign_in(password=password), 30)
        authenticated = True
        result["stage"] = "catalog"
        started = time.perf_counter()
        result["catalog_request_count"] = 1
        catalog = await asyncio.wait_for(client(functions.payments.GetStarGiftsRequest(hash=0)), 30)
        result["elapsed_ms"] = round((time.perf_counter() - started) * 1000, 2)
        gifts = getattr(catalog, "gifts", None)
        if isinstance(gifts, list):
            result.update(status="connected", catalog_count=len(gifts), stage="completed")
            if after_catalog is not None:
                result.update(status="unavailable", stage="sanitize_capture")
                result.update(await after_catalog(client, catalog))
                if result["status"] == "connected":
                    result["stage"] = "completed"
    except errors.RPCError as error:
        # Never stringify exceptions: they may include phone/request/account values.
        wait = telegram_wait_seconds(error, errors)
        if wait is not None:
            result.update(status="flood_wait", error_code="flood_wait", wait_seconds=wait)
        else:
            result["error_code"] = RPC_FAILURES.get(type(error).__name__, "telegram_rpc_error")
    except asyncio.TimeoutError:
        result["error_code"] = "timeout"
    except OSError:
        result["error_code"] = "connection_failed"
    except Exception:
        # SDK decoder errors may include remaining raw bytes in their text.
        # Keep that text out of terminal reports as well as persistent logs.
        result.update(status="unavailable", error_code="unsupported_client_response")
    finally:
        if authenticated:
            result["logout"] = "unconfirmed"
            try:
                if await asyncio.wait_for(client.log_out(), 15):
                    result["logout"] = "confirmed"
            except Exception:
                pass
        try:
            await client.disconnect()
        except Exception:
            result["disconnect"] = "unconfirmed"
    return result


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("provider", choices=["toncenter", "telegram"])
    parser.add_argument("--credentials", type=Path, default=default_credentials())
    parser.add_argument("--report", type=Path, help="Optional aggregate-only result")
    args = parser.parse_args()
    if args.report and (args.report.resolve() == args.credentials.resolve() or args.report.resolve().is_relative_to(ROOT / "api")):
        parser.error("Report must not overwrite credentials or API contracts")
    try:
        config = load_credentials(args.credentials)
        result = probe_toncenter(config) if args.provider == "toncenter" else asyncio.run(probe_telegram(config))
    except (ProbeError, OSError, ValueError, ImportError):
        result = {"provider": args.provider, "status": "unavailable", "detail": "Configuration, dependency or connection unavailable; no secret details are logged."}
    except (KeyboardInterrupt, EOFError):
        result = {"provider": args.provider, "status": "cancelled"}
    result.update(schema_version=1, checked_at=dt.datetime.now(dt.UTC).isoformat(timespec="seconds").replace("+00:00", "Z"),
                  scope="connection_smoke_only")
    output = json.dumps(result, indent=2) + "\n"
    if args.report:
        args.report.write_text(output, encoding="utf-8", newline="\n")
    print(output, end="")
    return 0 if result["status"] == "connected" else 2


if __name__ == "__main__":
    sys.exit(main())
