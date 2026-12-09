# OpenRisk Scanner Agent

A single, tiny (< 15 MB), dependency-free executable that runs on-premise and
performs the scans the SaaS can never run itself (nmap / osquery). It is the
**only** supported way to scan on-prem / hybrid infrastructure.

- Enrols with a 24h **registration token** issued by the SaaS (Infrastructure →
  Deploy Agent).
- Runs continuously in the background (systemd / Windows Service / launchd).
- Holds an SSE stream for jobs, heartbeats to stay `online`, and on a job runs
  **nmap** (`-sV -O --script vuln`, `-O` when root) and **osquery** (if present)
  **locally**, then pushes results back over an **RS256 (scoped `scanner`) + HMAC-SHA256**
  signed channel.
- **Stateless w.r.t. scan data**: only its own credentials are persisted
  (owner-only `state.json`); scan output is discarded after each push.
- Targets are refused if wider than **/24** (scope guard), mirroring the SaaS.
- **Renews its own credential**: the agent token lives 7 days and the agent
  rotates it at half that (every 3.5 days) with no user action. A revoked agent
  is refused and cannot renew itself.
- Checks GitHub Releases every 24h and logs when a newer version is available.

The SaaS pipeline never writes assets/risks: results land in a Redis **preview**
(48h) that a user imports or ignores from the Scan Preview page.

## Build

```sh
cd agent
go build -ldflags="-s -w" -o openrisk-agent .   # ~6.5 MB, stdlib only
# cross-compile, e.g. Windows:
GOOS=windows GOARCH=amd64 go build -ldflags="-s -w" -o openrisk-agent.exe .
```

## Run (first enrolment)

```sh
./openrisk-agent -server https://app.openrisk.io -token <REGISTRATION_TOKEN>
```

The token is single-use for enrolment (valid 24h). After the first run the agent
saves its scoped credentials to the state file and no longer needs `-token`.

| Flag/env | Default | Meaning |
|---|---|---|
| `-server` / `OPENRISK_SERVER` | `http://localhost:8080` | SaaS base URL |
| `-token` / `OPENRISK_TOKEN` | — | 24h registration token (first run; also used to re-enrol if the credential is refused) |
| `-name` | hostname | Agent display name |
| `-state` | OS config dir `/openrisk-agent/state.json` | Credentials file (0600) |
| `-install` | | Print a systemd unit and exit |
| `-version` | | Print version and exit |

## Install as a service

**Linux (systemd):**
```sh
./openrisk-agent -install > /etc/systemd/system/openrisk-agent.service
# edit ExecStart to add -token <TOKEN> for the first boot, then:
sudo systemctl daemon-reload && sudo systemctl enable --now openrisk-agent
```
The unit carries `RestartPreventExitStatus=78`: the agent exits with status 78
when its credentials were refused and cannot be renewed (revoked, or offline for
more than 7 days). systemd then leaves it stopped instead of looping. See
[Credential rotation](#credential-rotation-and-recovery).

Grant `AmbientCapabilities=CAP_NET_RAW` to enable nmap OS-detection (`-O`).

**Windows:** run once with `-token` to enrol, then register the binary as a
service (e.g. `sc create OpenRiskAgent binPath= "C:\openrisk-agent.exe -server …"`).

**macOS:** wrap in a `launchd` plist under `~/Library/LaunchAgents`.

**Docker:**
```sh
docker run -d --network host -e OPENRISK_SERVER=https://app.openrisk.io \
  -e OPENRISK_TOKEN=<TOKEN> -v openrisk-agent:/root/.config \
  opendefender/openrisk-agent:latest
```

## Requirements on the host

- **nmap** in `PATH` (required for network scans). `--script vuln` provides CVE
  matching; `-O` (OS detection) needs root / `CAP_NET_RAW`.
- **osquery** (`osqueryi`) **required for the software inventory** (#910). The
  agent reads the packages installed on *this* host (deb, rpm, apk, Windows
  programs) so OpenRisk can find their known vulnerabilities. Without it, an
  inventory job reports `osquery_missing` and the console shows "osquery requis"
  for the host. Network scans still work without it. Install it from the
  official packages at <https://osquery.io/downloads>: the `.deb` on
  Debian/Ubuntu, the `.rpm` on RHEL/Rocky/Alma, the `.msi` on Windows. The
  inventory sends package names, versions and the OS release to your OpenRisk
  server. With online lookup enabled for your organisation, the server sends
  only package names, versions and ecosystem to OSV (Linux) and NVD (Windows),
  and never hostnames or IPs.

## Security

- The agent holds **no cloud credentials** — only its own scoped `scanner` token
  (7 days, renewed by the agent itself every 3.5 days) and a per-agent HMAC push
  secret (not rotated).
- Every push is HMAC-SHA256 signed; the SaaS verifies it before ingesting.
- Revoking the agent from the SaaS invalidates its token immediately: the next
  heartbeat, push or stream call gets 401, the agent's rotation attempt is
  refused too, and it exits with status 78. Revoking one agent no longer stops
  the other agents of the tenant.

## Credential rotation and recovery

The agent token is valid for 7 days. Every 30 s heartbeat tick, once half of that
has passed on the agent's own clock, the agent calls
`POST /api/v1/scanner/agent/token/rotate` (a JSON body with the agent id and the
local time, signed with the push secret, so a token captured on the wire cannot
be renewed), writes the new token to `state.json`
(atomically, mode 0600) and only then uses it. The previous token keeps working
until the new one is first used, so a lost response never strands the agent.
Failures other than a 401 (429, 5xx, network) keep the current token and retry
after 1 minute, doubling up to 1 hour. The signed timestamp must be within 5
minutes of the server's clock: a host whose clock is further off logs
`this host's clock differs from the server's by more than 5 minutes` and keeps
retrying with its current token, which still works. Fix the clock (NTP).

If both a request and a rotation are refused with 401, the agent re-enrols when
`-token` / `OPENRISK_TOKEN` is set. Otherwise it writes `revoked: true` to the
state file, logs `revoked or expired (offline > 7 days): re-enrol with -token
<registration token>` and exits with status 78. Start it again with a fresh
registration token (Infrastructure → Deploy Agent):

```sh
./openrisk-agent -server https://app.openrisk.io -token <REGISTRATION_TOKEN>
```

**Revoking an agent that started with `-token`.** An agent started with
`-token` / `OPENRISK_TOKEN` re-enrols itself after it is revoked, as long as that
registration token is within its 24 h life. If you revoke within 24 h of the
install, also remove the token from the unit file or environment.

### Upgrading agents that are already deployed (1.0.0)

Agents before 1.1.0 never renew their token, so each one stops 7 days after it
was enrolled. No server change can rescue them:

1. **Replace the binary within 7 days of the last enrolment.** The state file is
   kept: the 1.1.0 agent resumes from it and schedules its first rotation from
   the token's own issue and expiry dates.
2. **An agent that has already stopped needs a fresh registration token.** Run
   the new binary once with `-token <REGISTRATION_TOKEN>`.
3. **For a 1.0.0 binary, delete `state.json` first** (default
   `~/.config/openrisk-agent/state.json`, or the path given with `-state`): a
   1.0.0 binary resumes from its state file and ignores `-token`.
