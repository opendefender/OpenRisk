# 0015 — Scanner credentials are typed tokens, and a session is granted only to an access token

Status: **accepted**
Proposed and accepted: 2026-12-08 by the tech lead under D-089, recorded as D-138 (#1052)
Related: #944 (typed MFA tokens), ADR 0006 (`sid`), #1048, #575

## Context

Every OpenRisk JWT is RS256-signed with one key. Today three kinds of token are told apart
only by their `Type` claim:

- the user access token, with an empty `Type`;
- `MFA_REQUIRED`;
- `MFA_ENROLLMENT`.

Since #944, `ValidateAccessToken` refuses any non-empty `Type`, and so does `Protected`.
`ValidateToken`, which skips the type check, has a frozen caller list
(`typed_token_route_ratchet_test.go`).

The scanner's two credentials sit outside that taxonomy. `MintRegistrationToken` (24 h,
embedded in the agent download) and `MintAgentToken` (7 days, stored on the scanned host)
call `GenerateAccessToken`. They are therefore access tokens, and their only marker is a
`scanner:*` permission. As a result:

1. `Protected` gives them a session. Every route without a `RequirePermission` answers them.
   The issue's live audit got `GET /export/pdf` (the risk register as a PDF) and
   `GET /stats/risk-matrix` to answer 200 with a registration token obtained through the
   real flow. `MFAEnrollmentMiddleware` and `OptionalAuth` also accept them.
2. `ValidateScannerToken` uses the wildcard `HasPermission`. A user token holding `*` or
   `scanner:*` passes it. `RegisterAgent` then enrols an agent with the user's id as its
   config id. `authenticateAgent` closes this for stream, push, inventory and heartbeat,
   because no user token's hash is ever stored as an agent's. Nothing closes it for
   registration.

The question is what tells a scanner credential apart from a session. The other choices
were a separate audience, or guarding all 84 unguarded routes.

## Decision

1. **A session is granted only to a token whose `Type` is `TokenTypeAccess`.** Every other
   RS256 credential carries a non-empty `Type`, and each type has exactly one validator:
   - `MFA_REQUIRED` → `MFATokenMiddleware`;
   - `MFA_ENROLLMENT` → `MFAEnrollmentMiddleware`;
   - `SCANNER_REGISTRATION` and `SCANNER_AGENT` → `scanner.ValidateScannerToken`.

   A future non-session credential gets its own type. It never gets a permission marker on
   an access token.
2. **Two scanner types, not one.** `SCANNER_REGISTRATION` carries exactly
   `[scanner:register]`. `SCANNER_AGENT` carries exactly `[scanner:stream, scanner:push]`.
   The validator requires the type that matches the scope it is asked for. It also requires:
   - the scope matched exactly (wildcards never satisfy a scanner scope);
   - no `org_roles` and no `sid`;
   - a non-nil `tenant_id` and `sub`.
3. **The legacy shape is refused as a session immediately.** An untyped token with no `sid`,
   no `org_roles`, and permissions exactly equal to one of the two scanner scope sets is a
   scanner token minted before this ADR. `ValidateAccessToken` refuses it,
   `MFAEnrollmentMiddleware` refuses it, and `Protected` repeats the check where the session
   is granted.
4. **The scanner endpoints accept the legacy shape for one release.** It expires on its own
   within 7 days of the deploy (24 h for a registration token), because nothing mints it any
   more. The legacy branch is removed in the release after the one that ships this ADR.
5. **No audience change.** `aud` stays `openrisk-api` on every token. Nothing verifies it, and
   this ADR does not start to.

## Consequences

Easier:
- A new route behind `Protected` is closed to scanner credentials on the day it is added.
  The every-gated-route test in `typed_token_route_ratchet_test.go` proves it for each
  route, with no per-route guard to remember.
- A leaked agent download, or a compromised scanned host, yields a credential that reaches
  the scanner endpoints and nothing else.
- Reading a token's `Type` says what it is. Reading its permissions is no longer needed.

Harder:
- `scanner.ValidateScannerToken` becomes a caller of the type-agnostic `ValidateToken`, so
  the ratchet's frozen list grows by one file. That is the intended review point.
- The legacy branch is debt with an expiry. It needs a tracked follow-up, or it outlives its
  reason.
- Any external tool that hand-minted scanner-shaped access tokens stops working. None is
  known: the signing key never leaves the server.

## Alternatives rejected

- **One `SCANNER` type.** The scopes would still separate registration from agent use, but
  then a single scope check is the only thing standing between a leaked download and an
  agent credential. Two types cost one constant.
- **A separate audience (`openrisk-scanner`).** This makes two discriminators for one
  question. Audience verification would have to be turned on for every existing token, and
  every middleware would have to check both. Today none checks `aud`.
- **`RequirePermission` on all 84 unguarded routes.** It does not cover the next route. It
  leaves `MFAEnrollmentMiddleware` and `OptionalAuth` open. It turns a credential-design
  defect into an authorization-coverage chore.
- **A hard cut-over.** Every enrolled agent would get a 401 on deploy day, read it as
  revocation, and exit for good. Each host would need a re-enrolment, for nothing: the
  legacy shape is already refused as a session from the first request.
- **Ending the dual-accept window on an `iat` date in code.** The deploy date is unknown at
  merge, and natural expiry bounds the window anyway.
