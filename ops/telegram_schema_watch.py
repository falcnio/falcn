"""Pin and compare Telegram's public machine-readable schema, not user data.

verify is offline. check fetches once unless --input supplies a recorded schema.
Drift writes a review candidate; it never silently accepts a new active pin.
"""

import argparse
import datetime as dt
import hashlib
import json
from pathlib import Path
import re
import sys
import urllib.error
import urllib.parse
import urllib.request

ROOT = Path(__file__).resolve().parents[1]
WATCHLIST = ROOT / "api/upstream/telegram-watchlist.json"
PIN = ROOT / "api/upstream/telegram-schema-pin.json"
SOURCE_URL = "https://core.telegram.org/schema/json"
MAX_BYTES = 8 * 1024 * 1024
NAME = re.compile(r"^[A-Za-z][A-Za-z0-9_.]*$")
HASH = re.compile(r"^[0-9a-f]{64}$")


class SchemaError(ValueError):
    pass


def utc_now():
    return dt.datetime.now(dt.UTC).isoformat(timespec="seconds").replace("+00:00", "Z")


def canonical(value):
    return json.dumps(value, sort_keys=True, separators=(",", ":"), ensure_ascii=False).encode("utf-8")


def digest(value):
    return hashlib.sha256(canonical(value)).hexdigest()


def unique_object(pairs):
    value = {}
    for key, item in pairs:
        if key in value:
            raise SchemaError("Duplicate JSON keys in schema input")
        value[key] = item
    return value


def parse_json(data):
    if len(data) > MAX_BYTES:
        raise SchemaError("Schema exceeds the byte budget")
    try:
        return json.loads(data.decode("utf-8"), object_pairs_hook=unique_object)
    except (UnicodeError, json.JSONDecodeError, RecursionError) as error:
        raise SchemaError("Invalid machine-readable schema JSON") from error


def read_json(path):
    return parse_json(read_bytes(path))


def read_bytes(path):
    with Path(path).open("rb") as stream:
        data = stream.read(MAX_BYTES + 1)
    if len(data) > MAX_BYTES:
        raise SchemaError("Schema exceeds the byte budget")
    return data


def write_json(path, value):
    path = Path(path)
    path.parent.mkdir(parents=True, exist_ok=True)
    temporary = path.with_name(path.name + ".tmp")
    temporary.write_text(json.dumps(value, indent=2, ensure_ascii=False) + "\n", encoding="utf-8", newline="\n")
    temporary.replace(path)


def load_watchlist(path=WATCHLIST):
    config = read_json(path)
    required = {"schema_version", "source_url", "methods", "constructors", "result_types", "excluded_constructors", "required_fields"}
    if not isinstance(config, dict) or set(config) != required or config["schema_version"] != 1 or config["source_url"] != SOURCE_URL:
        raise SchemaError("Invalid watchlist configuration")
    for key in ["methods", "constructors", "result_types"]:
        values = config[key]
        if not isinstance(values, list) or not values or len(values) > 100 or any(not isinstance(v, str) or not NAME.fullmatch(v) for v in values) or len(set(values)) != len(values):
            raise SchemaError("Invalid or duplicate schema selectors")
    exclusions = config["excluded_constructors"]
    if not isinstance(exclusions, dict) or any(not NAME.fullmatch(name) or not isinstance(reason, str) or not reason.strip() for name, reason in exclusions.items()):
        raise SchemaError("Every excluded constructor needs a reason")
    if set(config["constructors"]) & set(exclusions):
        raise SchemaError("A constructor cannot be both required and excluded")
    if not isinstance(config["required_fields"], dict):
        raise SchemaError("Invalid required-field contracts")
    for symbol, fields in config["required_fields"].items():
        parts = symbol.split(":")
        if len(parts) != 2 or parts[0] not in {"constructor", "method"} or not NAME.fullmatch(parts[1]) or not isinstance(fields, dict) or not fields:
            raise SchemaError("Invalid required-field symbol")
        if any(not NAME.fullmatch(name) or not isinstance(kind, str) or not kind or len(kind) > 256 for name, kind in fields.items()):
            raise SchemaError("Invalid required-field definition")
    return config


def normalize_definition(value, kind):
    name_key = "predicate" if kind == "constructor" else "method"
    if not isinstance(value, dict) or not isinstance(value.get(name_key), str) or not NAME.fullmatch(value[name_key]):
        raise SchemaError("Invalid schema symbol")
    raw_id = value.get("id")
    if isinstance(raw_id, bool) or not isinstance(raw_id, (str, int)) or not re.fullmatch(r"-?(0|[1-9][0-9]*)", str(raw_id)):
        raise SchemaError("Invalid constructor/method ID")
    number = int(raw_id)
    if number < -(1 << 31) or number > (1 << 32) - 1:
        raise SchemaError("Constructor/method ID exceeds 32 bits")
    result_type = value.get("type")
    params = value.get("params")
    if not isinstance(result_type, str) or not result_type or len(result_type) > 256 or not isinstance(params, list) or len(params) > 256:
        raise SchemaError("Invalid schema definition shape")
    normalized = []
    seen = set()
    for param in params:
        if not isinstance(param, dict) or set(param) != {"name", "type"} or not isinstance(param["name"], str) or not NAME.fullmatch(param["name"]) or param["name"] in seen or not isinstance(param["type"], str) or not param["type"] or len(param["type"]) > 256:
            raise SchemaError("Invalid or duplicate schema parameter")
        seen.add(param["name"])
        normalized.append({"name": param["name"], "type": param["type"]})
    return {"kind": kind, "name": value[name_key], "id": f"{number & 0xffffffff:08x}", "result_type": result_type, "params": normalized}


def select_symbols(schema, config):
    if not isinstance(schema, dict) or not isinstance(schema.get("constructors"), list) or not isinstance(schema.get("methods"), list):
        raise SchemaError("Incomplete upstream schema")
    indexes = {}
    for kind, group in [("constructor", "constructors"), ("method", "methods")]:
        index = {}
        for raw in schema[group]:
            entry = normalize_definition(raw, kind)
            if entry["name"] in index:
                raise SchemaError("Duplicate upstream symbol")
            index[entry["name"]] = entry
        indexes[kind] = index
    selected = {}
    for entry in indexes["constructor"].values():
        if entry["name"] not in config["excluded_constructors"] and (entry["name"] in config["constructors"] or entry["result_type"] in config["result_types"]):
            selected["constructor:" + entry["name"]] = entry
    for name in config["methods"]:
        if name in indexes["method"]:
            selected["method:" + name] = indexes["method"][name]
    return dict(sorted(selected.items()))


def contract_errors(symbols, config):
    errors = []
    for kind, selector in [("method", "methods"), ("constructor", "constructors")]:
        for name in config[selector]:
            if f"{kind}:{name}" not in symbols:
                errors.append({"symbol": f"{kind}:{name}", "reason": "missing_symbol"})
    for name in config["result_types"]:
        if not any(value["kind"] == "constructor" and value["result_type"] == name for value in symbols.values()):
            errors.append({"symbol": name, "reason": "missing_result_type"})
    for name, fields in config["required_fields"].items():
        entry = symbols.get(name)
        if entry is None:
            errors.append({"symbol": name, "reason": "missing_field_contract_symbol"})
            continue
        actual = {field["name"]: field["type"] for field in entry["params"]}
        for field, expected in fields.items():
            if actual.get(field) != expected:
                errors.append({"symbol": name, "field": field, "reason": "required_field_changed", "expected": expected, "actual": actual.get(field)})
    return errors


def make_pin(data, config, retrieved_at=None):
    symbols = select_symbols(parse_json(data), config)
    return {"schema_version": 1, "source_url": SOURCE_URL, "retrieved_at": retrieved_at or utc_now(), "source_sha256": hashlib.sha256(data).hexdigest(), "watchlist_sha256": digest(config), "selection_sha256": digest(symbols), "symbols": symbols}


def verify_pin(pin, config):
    keys = {"schema_version", "source_url", "retrieved_at", "source_sha256", "watchlist_sha256", "selection_sha256", "symbols"}
    if not isinstance(pin, dict) or set(pin) != keys or pin["schema_version"] != 1 or pin["source_url"] != SOURCE_URL or not isinstance(pin["symbols"], dict) or not pin["symbols"]:
        raise SchemaError("Invalid schema pin")
    if any(not isinstance(pin[key], str) or not HASH.fullmatch(pin[key]) for key in ["source_sha256", "watchlist_sha256", "selection_sha256"]):
        raise SchemaError("Invalid schema pin digest")
    try:
        when = dt.datetime.fromisoformat(pin["retrieved_at"].replace("Z", "+00:00"))
        if when.utcoffset() != dt.timedelta():
            raise ValueError("UTC required")
    except (ValueError, TypeError, AttributeError) as error:
        raise SchemaError("Invalid schema pin timestamp") from error
    if pin["watchlist_sha256"] != digest(config) or pin["selection_sha256"] != digest(pin["symbols"]):
        raise SchemaError("Pin/watchlist integrity mismatch; review and regenerate the pin together")
    for key, value in pin["symbols"].items():
        if not isinstance(value, dict) or set(value) != {"kind", "name", "id", "result_type", "params"} or not isinstance(value["kind"], str) or value["kind"] not in {"constructor", "method"} or not isinstance(value["name"], str) or not NAME.fullmatch(value["name"]) or not isinstance(value["id"], str) or not re.fullmatch(r"[0-9a-f]{8}", value["id"]) or key != f"{value['kind']}:{value['name']}":
            raise SchemaError("Invalid pinned symbol")
        name_key = "predicate" if value["kind"] == "constructor" else "method"
        rebuilt = normalize_definition({name_key: value["name"], "id": str(int(value["id"], 16)), "type": value["result_type"], "params": value["params"]}, value["kind"])
        if rebuilt != value:
            raise SchemaError("Invalid pinned definition")
        if value["kind"] == "constructor" and (value["name"] in config["excluded_constructors"] or value["name"] not in config["constructors"] and value["result_type"] not in config["result_types"]):
            raise SchemaError("Unselected constructor found in pin")
        if value["kind"] == "method" and value["name"] not in config["methods"]:
            raise SchemaError("Unselected method found in pin")
    violations = contract_errors(pin["symbols"], config)
    if violations:
        raise SchemaError("Pinned definitions violate required symbol/field contracts")


def compare(pin, candidate, config):
    changes = []
    before, after = pin["symbols"], candidate["symbols"]
    for symbol in sorted(before.keys() | after.keys()):
        if symbol not in before:
            changes.append({"symbol": symbol, "change": "added", "after": after[symbol]})
        elif symbol not in after:
            changes.append({"symbol": symbol, "change": "removed", "before": before[symbol]})
        elif before[symbol] != after[symbol]:
            changed = [key for key in ["id", "result_type", "params"] if before[symbol][key] != after[symbol][key]]
            changes.append({"symbol": symbol, "change": "changed", "fields": changed, "before": before[symbol], "after": after[symbol]})
    violations = contract_errors(after, config)
    return {"schema_version": 1, "status": "drift" if changes or violations else "unchanged", "checked_at": utc_now(), "source_url": SOURCE_URL, "pinned_selection_sha256": pin["selection_sha256"], "current_selection_sha256": candidate["selection_sha256"], "current_source_sha256": candidate["source_sha256"], "symbol_count": len(after), "changes": changes, "contract_violations": violations}


class SameOriginRedirect(urllib.request.HTTPRedirectHandler):
    def redirect_request(self, request, response, code, message, headers, new_url):
        target = urllib.parse.urlsplit(new_url)
        if target.scheme != "https" or target.hostname != "core.telegram.org" or target.port not in (None, 443) or target.username or target.password:
            raise SchemaError("Cross-origin schema redirect refused")
        return super().redirect_request(request, response, code, message, headers, new_url)


def fetch_schema():
    request = urllib.request.Request(SOURCE_URL, headers={"Accept": "application/json", "User-Agent": "Lochin-Schema-Watch/1"})
    opener = urllib.request.build_opener(SameOriginRedirect())
    with opener.open(request, timeout=30) as response:
        data = response.read(MAX_BYTES + 1)
        if len(data) > MAX_BYTES:
            raise SchemaError("Upstream schema exceeds the byte budget")
        return data


def run(args):
    config = load_watchlist(args.watchlist)
    if args.command == "verify":
        pin = read_json(args.pin)
        verify_pin(pin, config)
        return {"status": "verified", "symbol_count": len(pin["symbols"]), "selection_sha256": pin["selection_sha256"]}, 0
    data = read_bytes(args.input) if args.input else fetch_schema()
    candidate = make_pin(data, config)
    if args.command == "pin":
        verify_pin(candidate, config)
        write_json(args.pin, candidate)
        return {"status": "pinned", "symbol_count": len(candidate["symbols"]), "selection_sha256": candidate["selection_sha256"]}, 0
    pin = read_json(args.pin)
    verify_pin(pin, config)
    report = compare(pin, candidate, config)
    if args.report:
        write_json(args.report, report)
    if report["status"] == "drift" and args.candidate:
        if Path(args.candidate).resolve() == Path(args.pin).resolve():
            raise SchemaError("A check cannot overwrite its active pin")
        write_json(args.candidate, candidate)
    return report, 1 if report["status"] == "drift" else 0


def validate_paths(args):
    # Check before any read, network request or error-report write.
    protected = {Path(args.pin).resolve(), Path(args.watchlist).resolve()}
    if args.input:
        protected.add(Path(args.input).resolve())
    outputs = [Path(path).resolve() for path in [args.report, args.candidate] if path]
    if len(outputs) != len(set(outputs)) or any(path in protected for path in outputs):
        raise SchemaError("Report/candidate paths must be distinct from all inputs")


def main(argv=None):
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("command", choices=["verify", "check", "pin"])
    parser.add_argument("--watchlist", type=Path, default=WATCHLIST)
    parser.add_argument("--pin", type=Path, default=PIN)
    parser.add_argument("--input", type=Path)
    parser.add_argument("--candidate", type=Path)
    parser.add_argument("--report", type=Path)
    args = parser.parse_args(argv)
    try:
        validate_paths(args)
    except (SchemaError, OSError):
        print(json.dumps({"status": "unavailable", "detail": "Output paths must not overwrite inputs."}))
        return 2
    try:
        result, status = run(args)
    except (SchemaError, OSError, urllib.error.URLError):
        result, status = {"schema_version": 1, "status": "unavailable", "detail": "Schema input, pin integrity or network check failed; the active pin was not updated."}, 2
        if args.report:
            write_json(args.report, result)
    print(json.dumps(result, indent=2))
    return status


if __name__ == "__main__":
    sys.exit(main())
