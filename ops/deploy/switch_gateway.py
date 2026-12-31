#!/usr/bin/env python3
"""Candidate-tested switch for the Compose-managed gateway container.

Run ON the server by ops/deploy/remote-deploy.sh (invoked from the
GitHub Actions deploy workflow). Stdlib only. Env values are copied
server-side into a 0600 env file and never printed.

Contract:
  IMAGE     full image tag to roll out (required), e.g.
            falcn-gateway:20261229-abc1234

The running gateway container is discovered by its Compose service
label (project/service/working_dir). A candidate starts on
127.0.0.1:18080 with the same env/network; it must answer health
plus an empty search POST (any HTTP code — a gateway-signed answer,
not a socket error) before the switch. The switch retags images
(prev tag retained) and recreates only the gateway service via
Compose; failure rolls back by retagging the previous image.
"""

import json
import os
import subprocess
import sys
import time
import urllib.error
import urllib.request

IMAGE = os.environ.get("IMAGE", "")
TAG = IMAGE.rsplit(":", 1)[-1] if ":" in IMAGE else "deploy"
CANDIDATE = "falcn-gateway-candidate"
CANDIDATE_PORT = 18080


def run(args, timeout=180, cwd=None):
    return subprocess.run(args, capture_output=True, text=True, timeout=timeout, cwd=cwd)


def sudo(*a, **kw):
    return run(["sudo", "-n", "docker", *a], **kw)


def http_code(url, timeout=25):
    try:
        req = urllib.request.Request(url, headers={"User-Agent": "falcn-deploy-check"})
        with urllib.request.urlopen(req, timeout=timeout) as r:
            return r.status
    except urllib.error.HTTPError as e:
        return e.code
    except Exception:
        return "ERR"


def search_answered(port, api_key):
    """True when the gateway returns any signed HTTP response to an
    empty search (200 or an honest 503) rather than dropping the
    socket (write-timeout class of failure)."""
    body = json.dumps({"page": {"limit": 5}}).encode()
    req = urllib.request.Request(
        f"http://127.0.0.1:{port}/v1/items:search",
        data=body,
        method="POST",
        headers={"Content-Type": "application/json", "X-API-Key": api_key},
    )
    start = time.time()
    try:
        with urllib.request.urlopen(req, timeout=90) as r:
            print(f"search code={r.status} ms={int((time.time()-start)*1000)}")
            return True
    except urllib.error.HTTPError as e:
        print(f"search code={e.code} ms={int((time.time()-start)*1000)}")
        return True
    except Exception as e:
        print(f"search ERROR {type(e).__name__} ms={int((time.time()-start)*1000)}")
        return False


def main():
    if not IMAGE:
        print("IMAGE env is required", file=sys.stderr)
        return 1
    # Discover the running gateway container via the compose service name.
    ps = sudo("ps", "--filter", "label=com.docker.compose.service=gateway",
             "--format", "{{.Names}}", "--no-trunc")
    names = [n.strip() for n in (ps.stdout or "").splitlines() if n.strip()]
    if not names:
        print("no running gateway container found by compose label", file=sys.stderr)
        return 1
    container = names[0]
    inspect = sudo("inspect", container)
    if inspect.returncode != 0:
        print(f"cannot inspect {container}", file=sys.stderr)
        return 1
    old = json.loads(inspect.stdout)[0]
    cfg = old.get("Config") or {}
    labels = cfg.get("Labels") or {}
    project = labels.get("com.docker.compose.project", "falcn")
    service = labels.get("com.docker.compose.service", "gateway")
    workdir = labels.get("com.docker.compose.project.working_dir", "/home/ubuntu/falcn")
    image_base = (cfg.get("Image") or "falcn-gateway").split(":")[0].split("@")[0]
    envs = list(cfg.get("Env") or [])
    env_map = dict(e.split("=", 1) if "=" in e else (e, "") for e in envs)
    api_key = (env_map.get("LOCHIN_API_KEYS") or "").split(",")[0].strip()
    network_mode = (old.get("HostConfig") or {}).get("NetworkMode") or ""
    bindings = (old.get("HostConfig") or {}).get("PortBindings") or {}
    host_port = 8080
    if bindings:
        first = next(iter(bindings.values()), [])
        if first:
            host_port = int(first[0].get("HostPort") or 8080)

    env_path = "/tmp/falcn-gateway-env"
    fd = os.open(env_path, os.O_WRONLY | os.O_CREAT | os.O_TRUNC, 0o600)
    with os.fdopen(fd, "w") as f:
        f.write("\n".join(envs) + "\n")

    refresh_dir = "/home/ubuntu/lochin-refresh"
    refresh_socket = "/run/telegram-refresh/worker.sock"
    refresh = os.path.isdir(refresh_dir)
    # Creating this directory turns gift art copies on; removing it turns
    # them off at the next deploy.
    media_dir = "/home/ubuntu/lochin-media"
    media = os.path.isdir(media_dir)

    def compose_up(enable_refresh):
        files, variables = [], []
        if enable_refresh:
            files += ["-f", "ops/compose.telegram-refresh.yaml"]
            variables.append(f"LOCHIN_REFRESH_SOCKET_DIR={refresh_dir}")
        if media:
            files += ["-f", "ops/compose.media.yaml"]
            variables.append(f"LOCHIN_MEDIA_HOST_DIR={media_dir}")
        command = ["sudo", "-n", "docker", "compose", "-p", project]
        if files:
            command = ["sudo", "-n", "env", *variables, "docker", "compose", "-p", project,
                       "-f", "compose.yaml", *files]
        return run(command + ["up", "-d", "--no-deps", service], cwd=workdir, timeout=300)

    try:
        sudo("rm", "-f", CANDIDATE)
        cand_args = ["run", "-d", "--name", CANDIDATE, "--restart=no",
                     "--env-file", env_path, "-p", f"127.0.0.1:{CANDIDATE_PORT}:8080"]
        if network_mode and network_mode != "host":
            cand_args += ["--network", network_mode]
        if refresh:
            cand_args += ["-e", f"LOCHIN_TELEGRAM_REFRESH_SOCKET={refresh_socket}",
                          "--mount", f"type=bind,src={refresh_dir},dst=/run/telegram-refresh,readonly"]
        if media:
            cand_args += ["-e", "LOCHIN_MEDIA_DIR=/run/media",
                          "--mount", f"type=bind,src={media_dir},dst=/run/media,readonly"]
        cand_args.append(IMAGE)
        r = sudo(*cand_args)
        print("gw_candidate_start_rc=", r.returncode)
        ok = False
        for _ in range(12):
            if http_code(f"http://127.0.0.1:{CANDIDATE_PORT}/health/live") == 200:
                ok = True
                break
            time.sleep(2)
        answered = search_answered(CANDIDATE_PORT, api_key) if ok else False
        print("gw_candidate_health_ok=", ok, "search_answered=", answered)
        if not (ok and answered):
            print("GW_CANDIDATE_FAILED_NO_SWITCH")
            logs = sudo("logs", "--tail", "15", CANDIDATE)
            print("candidate_logs_tail:\n", ((logs.stdout or "") + (logs.stderr or ""))[-1200:])
            return 1

        prev_tag = f"{image_base}:prev-{TAG}"
        sudo("tag", f"{image_base}:latest", prev_tag)
        sudo("tag", IMAGE, f"{image_base}:latest")
        r = compose_up(refresh)
        print("compose_up_rc=", r.returncode)
        if r.returncode != 0:
            print("compose stderr tail:", (r.stderr or "")[-800:])
        final_ok = False
        for _ in range(15):
            if http_code(f"http://127.0.0.1:{host_port}/health/live") == 200:
                final_ok = True
                break
            time.sleep(2)
        print("gw_final_health_ok=", final_ok)
        search_answered(host_port, api_key)
        if not final_ok:
            print("GW_FINAL_FAILED_ROLLING_BACK")
            sudo("tag", prev_tag, f"{image_base}:latest")
            compose_up(bool(env_map.get("LOCHIN_TELEGRAM_REFRESH_SOCKET")))
            time.sleep(3)
            print("rollback_health=", http_code(f"http://127.0.0.1:{host_port}/health/live"))
            return 2
        sudo("rm", "-f", CANDIDATE)
        print("GW_SWITCH_OK")
        ps = sudo("ps", "--filter", f"name={container}",
                  "--format", "{{.Names}} | {{.Status}} | {{.Image}}")
        print(ps.stdout)
        return 0
    finally:
        try:
            os.remove(env_path)
        except OSError:
            pass


if __name__ == "__main__":
    sys.exit(main())
