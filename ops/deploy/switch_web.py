#!/usr/bin/env python3
"""Blue/green switch for the falcn-web container on the test server.

Run ON the server by ops/deploy/remote-deploy.sh (invoked from the
GitHub Actions deploy workflow). Stdlib only.

Contract:
  IMAGE       full image tag to roll out (required), e.g. falcn-web:20261229-abc1234
  CONTAINER   container name (default: falcn-web)
  PUBLIC_URL  public base URL for final verification
              (default: https://lochin.trqsh.uz)

Behaviour: copy the running container's env server-side into a 0600
env file (values are never printed), start a candidate on the next
port (PORT+1 in host-network mode, host-port+1 otherwise), verify
/ and /status (200) plus /search (200 or 307 auth redirect) on the
candidate, then stop+rename the old container to <name>-prev-<tag>
and start the new one with the old env/restart/network. Any failure
before the switch leaves the old container untouched; failure after
it rolls back to the renamed previous container. The previous
container stays stopped afterwards as an instant manual rollback.
"""

import json
import os
import subprocess
import sys
import time

IMAGE = os.environ.get("IMAGE", "")
CONTAINER = os.environ.get("CONTAINER", "falcn-web")
PUBLIC_URL = os.environ.get("PUBLIC_URL", "https://lochin.trqsh.uz").rstrip("/")
EXTRA_ENV_FILE = os.environ.get("EXTRA_ENV_FILE", "")
TAG = IMAGE.rsplit(":", 1)[-1] if ":" in IMAGE else "deploy"
CANDIDATE = f"{CONTAINER}-candidate"
PREV = f"{CONTAINER}-prev-{TAG}"


def run(args, timeout=180):
    return subprocess.run(args, capture_output=True, text=True, timeout=timeout)


def sudo(*a, **kw):
    return run(["sudo", "-n", "docker", *a], **kw)


def code(url, timeout=40):
    r = run(["curl", "-s", "-m", str(timeout), "-o", "/dev/null", "-w", "%{http_code}", url],
            timeout=timeout + 15)
    return (r.stdout or "").strip() or "ERR"


def write_env(path, items):
    fd = os.open(path, os.O_WRONLY | os.O_CREAT | os.O_TRUNC, 0o600)
    with os.fdopen(fd, "w") as f:
        f.write("\n".join(items) + "\n")


def with_overrides(items, overrides):
    out, seen = [], set()
    for e in items:
        k = e.split("=", 1)[0]
        if k in overrides:
            out.append(f"{k}={overrides[k]}")
            seen.add(k)
        else:
            out.append(e)
    for k, v in overrides.items():
        if k not in seen:
            out.append(f"{k}={v}")
    return out


def env_value(envs, key, default=None):
    for e in envs:
        if e.startswith(key + "="):
            return e.split("=", 1)[1]
    return default


def read_extra_env(path):
    overrides = {}
    if not path or not os.path.isfile(path):
        return overrides
    with open(path, "r", encoding="utf-8") as f:
        for raw in f:
            line = raw.rstrip("\r\n")
            if not line or line.startswith("#") or "=" not in line:
                continue
            k, v = line.split("=", 1)
            k = k.strip()
            if k:
                overrides[k] = v
    return overrides


def main():
    if not IMAGE:
        print("IMAGE env is required", file=sys.stderr)
        return 1
    inspect = sudo("inspect", CONTAINER)
    if inspect.returncode != 0:
        print(f"cannot inspect running container {CONTAINER}", file=sys.stderr)
        return 1
    old = json.loads(inspect.stdout)[0]
    envs = list(old.get("Config", {}).get("Env") or [])
    extra_env = read_extra_env(EXTRA_ENV_FILE)
    if extra_env:
        envs = with_overrides(envs, extra_env)
        print("extra_env_keys_applied=", len(extra_env))
    network_mode = (old.get("HostConfig") or {}).get("NetworkMode") or ""
    restart = ((old.get("HostConfig") or {}).get("RestartPolicy") or {}).get("Name") or "unless-stopped"
    container_port = int(env_value(envs, "PORT", "3000") or "3000")
    bindings = (old.get("HostConfig") or {}).get("PortBindings") or {}
    host_port = container_port
    if bindings:
        first = next(iter(bindings.values()), [])
        if first:
            host_port = int(first[0].get("HostPort") or container_port)

    final_env = f"/tmp/{CONTAINER}-env-final"
    cand_env = f"/tmp/{CONTAINER}-env-candidate"
    env_files = [final_env, cand_env]
    try:
        sudo("rm", "-f", CANDIDATE)
        if PREV in (sudo("ps", "-a", "--format", "{{.Names}}").stdout or ""):
            sudo("rm", "-f", PREV)
        write_env(final_env, envs)
        cand_args = ["run", "-d", "--name", CANDIDATE, "--restart=no", "--env-file", cand_env]
        if network_mode == "host":
            write_env(cand_env, with_overrides(envs, {"PORT": str(container_port + 1), "HOSTNAME": "127.0.0.1"}))
            cand_args += ["--network", "host"]
            cand_base = f"http://127.0.0.1:{container_port + 1}"
        else:
            write_env(cand_env, envs)
            if network_mode:
                cand_args += ["--network", network_mode]
            cand_args += ["-p", f"127.0.0.1:{host_port + 1}:{container_port}"]
            cand_base = f"http://127.0.0.1:{host_port + 1}"
        cand_args.append(IMAGE)
        r = sudo(*cand_args)
        print("candidate_start_rc=", r.returncode)
        ok = False
        for _ in range(16):
            if code(f"{cand_base}/") == "200":
                ok = True
                break
            time.sleep(2.5)
        cand_root = code(f"{cand_base}/")
        cand_status = code(f"{cand_base}/status")
        cand_search = code(f"{cand_base}/search")
        print("candidate_root=", cand_root)
        print("candidate_status=", cand_status)
        print("candidate_search=", cand_search)
        ok = ok and cand_root == "200" and cand_status == "200" and cand_search in ("200", "307")
        if not ok:
            print("CANDIDATE_FAILED_OLD_UNTOUCHED")
            logs = sudo("logs", "--tail", "15", CANDIDATE)
            print("candidate_logs_tail:\n", ((logs.stdout or "") + (logs.stderr or ""))[-1500:])
            return 1

        print("CANDIDATE_OK_SWITCHING")
        sudo("stop", CONTAINER)
        r = sudo("rename", CONTAINER, PREV)
        if r.returncode != 0:
            print("rename failed; restarting old container", file=sys.stderr)
            sudo("start", CONTAINER)
            return 1
        final_args = ["run", "-d", "--name", CONTAINER, "--restart", restart,
                      "--env-file", final_env]
        if network_mode == "host":
            final_args += ["--network", "host"]
        else:
            if network_mode:
                final_args += ["--network", network_mode]
            final_args += ["-p", f"127.0.0.1:{host_port}:{container_port}"]
        final_args.append(IMAGE)
        r = sudo(*final_args)
        print("final_start_rc=", r.returncode)
        loop_base = f"http://127.0.0.1:{container_port if network_mode == 'host' else host_port}"
        final_ok = False
        for _ in range(16):
            if code(f"{loop_base}/") == "200":
                final_ok = True
                break
            time.sleep(2.5)
        final_loop_root = code(f"{loop_base}/")
        final_loop_search = code(f"{loop_base}/search")
        final_pub_root = code(f"{PUBLIC_URL}/")
        final_pub_status = code(f"{PUBLIC_URL}/status")
        final_pub_search = code(f"{PUBLIC_URL}/search")
        print("final_loopback=", final_loop_root)
        print("final_search_loopback=", final_loop_search)
        print("final_public=", final_pub_root)
        print("final_public_status=", final_pub_status)
        print("final_public_search=", final_pub_search)
        if not (final_ok and final_pub_root == "200" and final_pub_status == "200" and final_pub_search in ("200", "307")):
            print("FINAL_FAILED_ROLLING_BACK")
            sudo("rm", "-f", CONTAINER)
            sudo("rename", PREV, CONTAINER)
            sudo("start", CONTAINER)
            time.sleep(3)
            print("rollback_loopback=", code(f"{loop_base}/"))
            return 2
        sudo("rm", "-f", CANDIDATE)
        print("SWITCH_OK")
        ps = sudo("ps", "-a", "--filter", f"name={CONTAINER}",
                 "--format", "{{.Names}} | {{.Status}} | {{.Image}}")
        print(ps.stdout)
        return 0
    finally:
        for p in env_files:
            try:
                os.remove(p)
            except OSError:
                pass


if __name__ == "__main__":
    sys.exit(main())
