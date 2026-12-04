# OpenRisk API Reference

**Version**: 1.0.0 | **Base URL**: `/api/v1` | **Auth**: Bearer JWT

## Endpoints

### Health
- `GET /health` - Health check

### Authentication
- `POST /auth/login` - Login (email, password)
- `GET /users/me` - Current user profile

### Risks
- `GET /risks` - List risks (query: page, limit, sort_by)
- `POST /risks` - Create risk
- `GET /risks/{id}` - Get risk
- `PATCH /risks/{id}` - Update risk
- `DELETE /risks/{id}` - Delete risk

### Mitigations
- `POST /risks/{id}/mitigations` - Add mitigation
- `PATCH /mitigations/{mitigationId}` - Update mitigation
- `PATCH /mitigations/{mitigationId}/toggle` - Toggle status (PLANNED↔DONE)

### Mitigation Sub-Actions
- `POST /mitigations/{id}/subactions` - Create sub-action
- `PATCH /mitigations/{id}/subactions/{subactionId}/toggle` - Toggle completion
- `DELETE /mitigations/{id}/subactions/{subactionId}` - Delete sub-action
- `GET /mitigations/recommended` - Get recommended mitigations

### Assets
- `GET /assets` - List assets
- `POST /assets` - Create asset

### Statistics
- `GET /stats` - Dashboard stats
- `GET /stats/risk-matrix` - Risk matrix (impact vs probability)
- `GET /stats/trends` - Risk trends

### Export
- `GET /export/pdf` - Export risks to PDF

### Gamification
- `GET /gamification/me` - User gamification profile

---

## Request/Response Examples

See `docs/openapi.yaml` for complete OpenAPI 3.0 specification with detailed schemas, validation rules, and examples.

## Authentication

All protected endpoints require:
```
Authorization: Bearer {token}
```

Obtain token via `POST /auth/login` (valid for 72 hours).

## Error Format

```json
{
  "error": "Error message",
  "code": 400,
  "details": {}
}
```

Common codes: 400 (Bad Request), 401 (Unauthorized), 404 (Not Found), 500 (Server Error)

---

<a id="deprecated-endpoints"></a>

## Removed endpoints

These three server-sent-event endpoints were **deprecated by #347** and **removed by #527** after
their sunset date, Wed, 02 Dec 2026 00:00:00 GMT. They ship for the last time in 1.1.0-rc.9; the
first release cut after that date no longer has them, and they now answer **404**. See the
`### Removed` entry of that release in [`CHANGELOG.md`](../CHANGELOG.md).

While they existed, every response carried the announcement on the wire, per
[RFC 8594](https://www.rfc-editor.org/rfc/rfc8594), and the `Link` header pointed here:

```
Deprecation: true
Sunset: Wed, 02 Dec 2026 00:00:00 GMT
Link: <the replacement path>; rel="successor-version",
      <.../API_REFERENCE.md#deprecated-endpoints>; rel="deprecation"
```

| Removed | Use instead | Streaming? | Why it went |
| --- | --- | --- | --- |
| `GET /mitigations/events` | `GET /realtime/events?aggregates=mitigation` | **Yes** | Accepted the access token as a **query parameter**, because `EventSource` cannot set an `Authorization` header. A credential in a URL reaches access logs, proxy logs, browser history and any leaked `Referer`. The replacement authenticates with the HttpOnly session cookie. |
| `GET /scanner/events` | `GET /scanner/jobs` | No — polling | Required a `Bearer` header no browser `EventSource` can send, so nothing in the console ever consumed it. |
| `GET /reports/{reportId}/progress` | `GET /reports/{reportId}` | No — polling | One connection per report, predating the shared hub. The polling endpoint returns the same `progress`, `step` and `run_state` the stream pushed. |

**Read the "Streaming?" column before you migrate.** Only the mitigation stream has a like-for-like
replacement. The realtime catalog carries `mitigation.*` events but **no `scan.*` and no
`report.*`** — see `GET /realtime/catalog` for the authoritative list — so a consumer of the other
two moves from push to poll and loses latency. Nobody reported a consumer of either before the
sunset date. If your deployment needs push for scans or reports, open an issue: adding those
events to the realtime hub is the way back, not restoring these endpoints.

**What the mitigation replacement gives you**: one connection per tab instead of one per feature,
a single reconnect strategy, resumption from a cursor via `Last-Event-ID`, and the canonical event
envelope so a redelivery after a reconnect can be de-duplicated on `id`.

**Not removed**: `GET /scanner/agent/stream`. That is the Agent's own job channel, a different
endpoint with a different credential, and it is unaffected.

**Compatibility window.** These endpoints were never published in
[`openapi.yaml`](./openapi.yaml), so nothing about them was promised in the contract. They were
announced on the wire from 1.1.0-rc.4 (#528) until the sunset date above.

---

**Full specification**: [openapi.yaml](./openapi.yaml)  
**Last updated**: December 2, 2026
