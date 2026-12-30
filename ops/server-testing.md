# Dedicated Ubuntu test server

**Note (2026-12-30): the current test host also runs production**
(Compose project `falcn`). Its address is deliberately not written here. Test work there must stay in `lochin-testing` and
must not restart, rebuild or remove `falcn` containers or volumes. The host has
2 CPUs and about 2 GB RAM, so heavy tests slow production. The addresses and
sizes below are history from earlier hosts.

The owner authorized a dedicated Ubuntu test server for Docker and project
testing on 2026-12-03. On 2026-12-11 the originally authorized host was
unreachable (ping/TCP 22 timeouts) and the owner supplied
`ubuntu@18.192.122.16` as the current test server,
verified the same day (see
[the verification record](../docs/verification/2026-12-11-app-server-verification.md)).
Source directory: `/home/ubuntu/lochin-testing`.
Compose project: `lochin-testing`. No cloud resources or inbound rules are needed.

Use the user-supplied PEM from outside the repository. Do not copy the key into
the source archive, `.env`, Docker context, container, logs, or version control.
If OpenSSH rejects its Windows ACLs, use a temporary copy in an owner-only
directory; keep host verification enabled and remove the temporary copy after use.

The server was initially Ubuntu 24.04, x86-64, 2 CPUs, approximately 8 GB RAM and
154 GB root storage, with no existing Docker workloads. Docker Engine and Compose
were installed through Docker's signed official Ubuntu package repository.
The `ubuntu` account uses `sudo docker`; no broad Docker-group grant is required.

Upload an explicitly allow-listed source archive. Never archive the entire
working directory: it may contain `.venv`, session files or credentials.
Maintain the same source paths as the local checkout. Do not overwrite server
data volumes when synchronizing source.

On the server:

```sh
cd /home/ubuntu/lochin-testing
sudo docker compose -p lochin-testing --profile platform config --quiet
sudo docker compose -p lochin-testing --profile platform up -d --build --wait --wait-timeout 180
sudo docker compose -p lochin-testing exec -T postgres psql -v ON_ERROR_STOP=1 -U lochin -d lochin < tests/integration/postgres_constraints.sql
sudo docker compose -p lochin-testing --profile platform ps
sudo bash ops/check-foundation.sh lochin-testing
```

All service ports bind to server loopback, including the gateway. To inspect it
from a workstation, use an SSH tunnel:

```sh
ssh -o StrictHostKeyChecking=yes -i <path-to-private-key> -N -L 18080:127.0.0.1:8080 ubuntu@18.192.122.16
```

Then open `http://127.0.0.1:18080/v1/status`. This is an isolated test foundation,
not a production deployment. Source credentials, live ingest, remote CI deploys,
TLS/domain setup, AWS IAM/security groups, cloud hosting and legal sign-off have
not been configured by this test-server setup.

To stop this project's containers while retaining test data:

```sh
sudo docker compose -p lochin-testing --profile platform down
```

The server and Docker installation remain available for later work.

## Measured hybrid SSH option

The 2026-12-04 crypto review observed that the workstation's system Windows
OpenSSH 9.5p2 lists no hybrid KEX. The installed Git OpenSSH 10.2p1 successfully
negotiated `sntrup761x25519-sha512@openssh.com` with this server. For current
verification use an appropriately maintained hybrid-capable client and retain
known-host checking. A scoped Windows command is:

```powershell
& 'C:\Program Files\Git\usr\bin\ssh.exe' -i <external-owner-only-key> -o BatchMode=yes -o IdentitiesOnly=yes -o StrictHostKeyChecking=yes -o UserKnownHostsFile=C:/Users/hamro/.ssh/known_hosts -o KexAlgorithms=mlkem768x25519-sha256,sntrup761x25519-sha512,sntrup761x25519-sha512@openssh.com ubuntu@18.192.122.16
```

Use the corresponding Git `scp.exe` with the same options for source packages.
An incompatible peer must fail this restricted command; do not silently retry
with weaker KEX or disable host verification. No global SSH setting, host key,
authentication key or server daemon change is required for this measured option.
The observed host signature is Ed25519, so this is hybrid key-agreement evidence
and does not claim post-quantum authentication. See
[the inventory](../docs/security/cryptography-inventory.md).
