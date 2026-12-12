# 0014 — Authorization model: roles, groups and grants

Status: **accepted**
Proposed and accepted: 2026-12-12 by the tech lead under D-089, recorded as D-143 (#1544)
Related: #227 (W7-03), ADR 0006 (`sid`), ADR 0011 (row-level security), ADR 0015 (typed
tokens), D-140 (operator key), #1034, #1525, #1526, #1433

> The slice issues #1534 to #1543 were filed on 2026-11-27 pointing at "decision D-131".
> That number was already taken by #1520 (approver references). The decision for this ADR
> is **D-143**; the slices are corrected to point at it.

## Context

Today a member's access in an organisation is decided by three overlapping things, read at
login and copied into the access token:

1. `organization_members.role` (`root`, `admin`, `user`). `root` and `admin` get the `*`
   wildcard (`OrganizationMember.EffectivePermissions`, `backend/internal/domain/membership.go`).
2. `organization_members.business_role`, one of eleven least-privilege presets
   (`rssi`, `dsi`, `risk_manager`, `auditor`, `compliance_officer`, `internal_control`,
   `asset_owner`, `risk_owner`, `security_analyst`, `executive`, `viewer`) that expand to
   keys of `PermissionCatalog` (`backend/internal/domain/business_roles.go`).
3. A legacy `Profile` whose `resource:action` rules are unioned in.

The resulting list is embedded in the JWT `permissions` claim and checked by
`RequirePermission`. Beside it:

- About sixty administration routes (billing, MFA policy, telemetry, teams, exports,
  organisation deletion, governance and integration settings) check the role name through
  `RequireRole("admin", "root")`, `RequireRole("admin")` alone, or `RoleGuard`, not a
  catalog key. Administration is all
  or nothing: nobody can be given billing, or member management, without the whole tenant.
- A second, decorative model lives behind `/rbac/{users,roles,tenants}` (`domain/rbac.go`,
  `role_service.go`, `permission_service.go`, `middleware/permission.go`). It decides
  nothing, and `SeedRBAC` gives every member its `Admin` role. It is a latent over-grant.
- A member holds one role and one business role. An administrator cannot give two
  presets, cannot build a role of their own, and cannot grant to several people at once.
- The token lives 15 minutes. Demoting or deactivating someone takes up to 15 minutes to
  bite, and the cookie grows with every new key.
- The MFA policy decides who is "privileged" from role names (`domain/mfa_policy.go`).

The owner asked for access that an administrator grants step by step, to one person or to a
group, from roles built on a fixed list of permissions, and where nobody becomes an
administrator by accident (ISO 27001 A.5.15, A.5.18, A.8.2).

## Decision

### D1 — Vocabulary

- A **permission** is a key of `PermissionCatalog`. The list is fixed by code, never created
  by a tenant. There is no wildcard: `*` is not a key and is never granted.
- A **role** is a named set of permissions. A **system role** is defined by code and is the
  same in every tenant; a **custom role** belongs to one tenant.
- A **group** is a named set of members of one tenant. Groups are flat: a group never
  contains a group.
- A **grant** gives one role to one principal (a member or a group) in one tenant, and
  records who granted it and when.
- A member's **effective permissions** are the union of the keys of every role granted to
  them directly and every role granted to a group they belong to.
- The **owner** is the member whose `role` is `root`. The owner holds every key implicitly,
  without a grant, and cannot be demoted by a grant operation.

### D2 — Six tables

All six carry `tenant_id uuid NOT NULL`. The database itself refuses a reference that
crosses tenants, whatever the application does:

- `rbac_roles` and `rbac_groups` carry `UNIQUE (tenant_id, id)`, and every reference to them
  is a composite foreign key on `(tenant_id, role_id)` or `(tenant_id, group_id)`.
- A principal `user_id` (in `rbac_role_assignments` and `rbac_group_members`) is a composite
  foreign key `(tenant_id, user_id)` to `organization_members (organization_id, user_id)`,
  `ON DELETE CASCADE`. #1534 adds the unique key it needs on `organization_members` if it is
  missing. A grant can therefore never name someone who is not, or no longer, a member, and
  a hard-deleted membership leaves no orphan grant.
- `rbac_invitation_grants` references `(tenant_id, invitation_id)` of its invitation,
  `ON DELETE CASCADE`.

| Table | Holds |
|---|---|
| `rbac_roles` | custom roles: `id`, `tenant_id`, `name`, `description`, `created_by`, timestamps; `UNIQUE (tenant_id, name)` |
| `rbac_role_permissions` | `(tenant_id, role_id, permission_key)`; the key is checked against the catalog by the application |
| `rbac_groups` | `id`, `tenant_id`, `name`, `description`, `created_by`, timestamps; `UNIQUE (tenant_id, name)` |
| `rbac_group_members` | `(tenant_id, group_id, user_id)`; the user must be an active member of the same tenant |
| `rbac_role_assignments` | one grant: `tenant_id`, principal (`user_id` **or** `group_id`, exactly one, `CHECK`), role (`system_role` key **or** `role_id`, exactly one, `CHECK`), `granted_by`, `granted_at` |
| `rbac_invitation_grants` | the roles and groups an invitation will give at acceptance |

System roles are not rows: they are referenced by their key, so a code change to a preset
reaches every tenant without a data migration. The six tables are registered with the
tenant guard and the isolation registry (#1534).

### D3 — System roles

- `administrator`: every catalog key. It replaces what `admin` gives through `*` today.
- The eleven business-role presets, unchanged, under their current keys.

System roles are read-only and can be cloned into a custom role. The pure function
`authz.Effective(membership, directGrants, groupGrants)` in `internal/domain/authz`
returns the union for an active membership, the empty set for an inactive one, and every
key for the owner. That package imports neither GORM nor Fiber.

### D4 — Escalation guards

Every grant, revocation, role edit, role deletion, group edit, group deletion,
group-membership change and membership status change (rule 8) passes these rules in the
use case, before any write. A refusal is `ErrForbidden` (403).

1. **Capability.** The actor holds the management key of the operation
   (`organization:roles:manage`, `organization:members:grant`, `organization:groups:manage`).
2. **Subset.** The actor can only grant, revoke, create, edit or delete a role whose keys
   are all among their own effective keys, and can only add a member to, or remove a member
   from, a group whose grants are all within their own keys. Nobody hands out, or takes
   away, what they do not hold.
3. **Self-modification.** An actor cannot grant to or revoke from themselves, cannot add
   themselves to a group, and cannot grant to or revoke from a group they belong to.
4. **Owner protection.** No grant operation targets the owner. Ownership is not a role and
   cannot be granted; its transfer is a separate design (D9).
5. **Last administrator.** A revocation or deletion that would leave the tenant with no
   active member able to manage grants, the owner included, is refused.
6. **No machine credential.** A personal access token is refused on every grant-management
   route, on member status changes and on the invitation routes, whatever its scopes.
   Granting access is a human act under a session.
7. **Management keys.** The keys that administer access or the organisation
   (`organization:*` of D7, billing, MFA policy, deletion, integration settings) form the
   management set. A member whose effective keys meet that set is *privileged* for the MFA
   policy (#1538), instead of the role-name test of today. Every path that changes a
   member's effective keys invalidates their MFA decision and, when they become
   privileged, starts their MFA grace period.
8. **Membership lifecycle is a grant operation.** Deactivating, revoking, reactivating a
   member, or reinstating one through an invitation, is refused unless the target's
   effective keys, computed as if the membership were active, are within the actor's own
   keys. A revocation (terminal) deletes the member's direct grants and group memberships
   in the same transaction. A reinstatement through an invitation replaces the member's
   grants with the invitation's checked grants and never revives earlier rows. The
   last-administrator rule (5) counts holders of `administrator`, not the `role` column.

Invitations are checked against the inviter's rights when sent and again at acceptance; a
grant the inviter no longer holds is dropped and audited, and the acceptance succeeds.
With no role chosen, a new member holds no key (least privilege at entry, #1538).

### D5 — Resolution on the server, on every request

The auth middleware resolves the member's effective keys on every authenticated request,
JWT and PAT alike, through one SQL query in which every join filters on `tenant_id`. It
stamps the explicit keys on the request context. Keys carried in an incoming token are
ignored. A membership that is inactive, or missing in the token's tenant, answers 401 on
the next request.

For a personal access token, the stamped set is the resolved set **intersected** with the
token's scopes: a `*` scope means the resolved set, a `resource:*` scope is expanded
against the catalog, and the owner's implicit keys never reach beyond the token's scopes.
This keeps the intersection that `effectivePATPermissions` (`middleware/pat_middleware.go`)
does today, the fix of GHSA-92r7-7fhw-45gg; a PAT scoped `risks:read` stays read-only
after the administration routes move to catalog keys (#1539). `GET /me/permissions`
returns the session's keys and the owner flag; the frontend reads its rights there and
stops decoding the token (#1535, #1540).

### D6 — Audit in the same transaction

Each grant, revocation, role or group change writes its `audit_events` row in the same
transaction as the change. If the audit write fails, nothing is granted.

### D7 — Catalog keys and the resolution cache

New keys, FR and EN labels included, kept in sync by the catalog-sync test:

- `organization:roles:read`, `organization:roles:manage`;
- `organization:groups:read`, `organization:groups:manage`;
- `organization:members:grant`;
- one key per administration area that `RequireRole` guards today (billing, MFA policy,
  telemetry, teams, exports, deletion, governance and integration settings). Their exact
  names are fixed by #1534 with the route table of #1539.

The resolver caches a member's resolution in Redis under a per-tenant epoch counter:

- The key names the tenant, the user and the catalog version:
  `authz:{tenant_id}:{user_id}:{catalog_version}`. A switch of organisation never reads
  another tenant's entry, and a release that changes a preset or the catalog starts cold.
- The entry stores `{epoch, active, owner, keys}`.
- The resolver reads the tenant's epoch **before** it reads Postgres and stores the result
  under that epoch, so a change committed during the read is never cached as current.
- A missing or unreadable epoch is a cache miss, never epoch 0.
- An entry whose epoch differs from the tenant's counter is never served.
- Every entry has a hard TTL of 60 seconds or less. It bounds the exposure when a bump is
  lost.
- Every committed write that changes an input of the resolution bumps the epoch after
  commit: grants and revocations, membership status, the `role` and `business_role`
  columns, role edits and deletions, group deletions and group membership, invitation
  acceptance and the backfill. A failed bump is retried and logged.

Redis down: the resolver reads Postgres. Postgres down: 503.

### D8 — Migration: expand, then contract

1. **Expand** (#1534, #1535): the tables, then a boot backfill that runs **once per
   tenant**, in one transaction per tenant: `admin` gets an `administrator` grant, a
   business role its preset grant, a profile becomes a custom role; an unmapped rule is
   logged, not granted. The same transaction stamps a per-tenant marker, and a tenant that
   carries it is never backfilled again: a restart must not re-create a grant that was
   revoked since. A parity check
   compares, for every member, the resolved keys with today's `EffectivePermissions()`
   (`*` expanded to the catalog); a mismatch logs the member and the key diff and leaves
   that tenant untouched.
2. **Use** (#1536 to #1540): endpoints, groups, invitations, route gates, screens.
   Until the contract release, the two representations are kept equal in **both**
   directions, in the same transaction:
   - `PUT /organization/members/:memberId/role` becomes a shim that writes grants and
     keeps the old columns up to date;
   - granting or revoking `administrator` or a preset through the new routes writes
     `role` and `business_role` back;
   - the `org_roles` claim and every remaining `RequireRole` check for the active tenant
     read "admin" from the resolver (the member holds `administrator`), not from the
     column, so a revoked administrator loses the role-gated routes on the next request.
3. **Release N** (#1541): the legacy `/rbac/{users,roles,tenants}` routes and services go,
   `SeedRBAC` stops the Admin-for-all mirror. The legacy tables stay.
4. **Release N+1, contract** (#1542): after release N has run in production with a clean
   parity report, a migration drops `roles`, `permissions`, `role_permissions`,
   `user_tenants`, `tenants`, `profiles`, `profile_permissions`,
   `organization_members.business_role` and `profile_id`, and the invitation role columns.
   It checks its own precondition and aborts otherwise. Tokens stop carrying `permissions`
   and `org_roles`. This drop is irreversible and ships only after the owner has seen the
   parity report.

### D9 — Not in this ADR

ABAC and resource-scoped grants, nested groups, IdP and SCIM group mapping, time-bound
grants, service accounts, an organisation hierarchy, and ownership transfer. Each needs its
own design under #227. The governance delegations (`domain.Delegation`) are unchanged.

## Delivery

| Slice | Issue | What |
|---|---|---|
| S0 | #1034 | role checks read the active organisation (closed) |
| S1 | #1534 | domain policy, six tables, catalog keys |
| S2 | #1535 | server resolver, cache, backfill, parity, `GET /me/permissions` |
| S3 | #1536 | custom roles, member grants, role-change shim |
| S4 | #1537 | groups |
| S5 | #1538 | least privilege at entry, MFA from management keys |
| S6 | #1539 | admin routes check catalog keys |
| S7 | #1540 | Roles, Groups and member grants screens |
| S8 | #1541 | retire the legacy `/rbac` model (release N) |
| S9 | #1542 | contract release (N+1) |
| S10 | #1543 | live cross-tenant and escalation suites |
| PURGE | #1533 | organisation purge no longer depends on `TenantService` (closed) |

## Consequences

- One place decides access: the grant tables, read on the server at each request. A
  demotion bites on the next request instead of within 15 minutes.
- An administrator can delegate one area (billing, members, compliance settings) through a
  custom role, without making anyone a full administrator.
- The escalation surface moves into the eight rules of D4, which a live suite (#1543)
  must break one by one.
- The hot path gains a query or a cache read per request; the epoch cache keeps it to one
  Redis read in the common case.
- Until release N+1 two representations coexist. The shim and the parity check keep them
  equal; the contract migration refuses to run if they are not.

## Status of the capability

**Planned, not delivered.** No code of this ADR exists on `develop` at its acceptance. The
access model in production is the one described under Context.
