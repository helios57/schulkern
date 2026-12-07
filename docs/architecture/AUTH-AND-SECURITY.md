# In-House Authentication (`lernja` Port), Security & Swiss Compliance

## 1. Direct Reuse Map from `C:\workspace\lernja`

External Identity Providers (Keycloak, Authentik, ZITADEL) add gigabytes of RAM, extra databases/Redis, opaque flow engines, and fragile invitation/account-linking workarounds. Schulkern ports and adapts our battle-tested Go authentication, session, crypto, and security-header packages directly from **`C:\workspace\lernja`**:

| `lernja` Source Path | Target in `schulkern` | Key Production Fixes Carried Over |
| :--- | :--- | :--- |
| `lernja-proto/sdk/go/passwords/argon2id.go` | `backend/internal/auth/passwords` | **OWASP 2024 `m=19456 KiB (19 MiB), t=2, p=1`** + `MigrateOnLogin` + bounded concurrency semaphore (`cap = 4`). Avoids the `m=64 MiB` container OOM-kill & 62s latency spike seen under concurrent classroom logins (`2026-07` post-mortem). |
| `lernja-identity/internal/handlers/{magic_link,password,totp,recovery,guardian_invite}.go` + `store/teacher_invite.go` | `backend/internal/auth/` | `CITEXT` email normalization; `SHA-256` single-use `email_tokens` (`magic_link` 10m, `password_reset` 15m, `invite` 7d); `OR`-bitmask role upsert on multi-role users (`TEACHER \| GUARDIAN`); zero raw token logging (`W-identity-03`). |
| `lernja-identity/internal/handlers/oauth.go` + `store/oauth_state.go` | `backend/internal/auth/oauth.go` | Server-side **PKCE (`S256`)** where the SPA never sees `code_verifier`, persisted in PostgreSQL (`auth_oauth_states`) and consumed atomically via `DELETE ... RETURNING` (`10 min` TTL). |
| `lernja-identity/internal/handlers/passkey.go` + `store/passkey_ceremony.go` | `backend/internal/auth/passkey.go` | W3C WebAuthn Passkeys (`PreferNoAttestation`, `ResidentKeyRequired`, `VerificationRequired`) with ceremony sessions persisted in PostgreSQL (`DELETE ... RETURNING`, `5 min` TTL). |
| `lernja-gateway/internal/cookies/cookies.go` + `restauth/restauth.go` | `backend/internal/httpapi/auth.go` | `__Host-session` (`15m` sliding) + `__Host-refresh` (`7d`) `HttpOnly; Secure; SameSite=Strict; Path=/` cookies (`ReadSessionID` fallback fix `LERNJ-1196`), **sharded per-session refresh mutex** preventing concurrent-tab refresh races, and **NAT-safe per-account rate limiting** (never locking out a shared school IP). |
| `lernja-gateway/internal/middleware/security_headers.go` | `backend/internal/httpapi/headers.go` | Maximal-lockdown `CSP` (`script-src 'self'`, `connect-src 'self' wss:`, `frame-ancestors 'none'`), `HSTS`, `X-Content-Type-Options`, `Permissions-Policy`, `COOP`, and `CORP`. |
| `lernja-proto/sdk/go/crypto/aesgcm.go` | `backend/internal/crypto/aesgcm.go` | Extended in Schulkern with **mandatory `AAD` (`tenant_id:student_id:field`)** and **`key_version`** envelope prefix for online key rotation. |
| `lernja-identity/internal/handlers/{guardian_link_revoke,erasure,export_subject_data}.go` | `backend/internal/auth/` + `internal/domain/compliance/` | Instant guardian-link revocation with session/socket cut; erasure and subject-data export flows as the basis for `REQ-CUST-GOV-010`, `-014` and `REQ-CUST-GOV-005`. |
| `lernja-proto/sdk/go/testing/testdb/testdb.go` + `clock/clock.go` | `backend/internal/testfx/` | Zero-dependency PostgreSQL 18 `CREATE DATABASE ... TEMPLATE` cloner using `pgx.ConnectConfig` (preventing template pollution) + fail-closed `SCHULKERN_TEST_DB_UNAVAILABLE` guard + deterministic `clock.Clock`. |

---

## 2. Onboarding & Supported Login Methods

### Strict Invitation-Only Onboarding (No Public Self-Signup)
Accounts are created by school administration (individual entry or validated Day-1 CSV import) in `INVITED` state. An invitation link (`/auth/invite/{token}`, 7-day TTL) validates a single-use SHA-256 hashed token and lets the user activate their chosen credential(s). If an invited teacher is already registered as a school parent, `OR`-upserting the role bitmask grants `TEACHER | GUARDIAN` on the single account cleanly.

### Five Unified Login Flows → One Session Engine

| Method | Implementation (`internal/auth`) | Security Controls |
| :--- | :--- | :--- |
| **1. Email Magic Link** | `crypto/rand` 256-bit token; only `SHA-256(token)` stored in `auth_email_tokens` (`kind='magic_link'`, `10m` TTL, max 3/hour/email). | **Mail-Scanner Safe:** `GET /auth/magic/{token}` renders a lightweight confirmation button (`Referrer-Policy: no-referrer`); only `POST /auth/magic/redeem` consumes the token atomically (`DELETE ... RETURNING`), preventing corporate mail scanners (Defender Safe Links) from burning links. Constant-time generic response prevents email enumeration. **Never bypasses required MFA.** |
| **2. Email + Password** | `Argon2id` (`m=19456 KiB, t=2, p=1`, 16-byte salt, PHC string format, `MigrateOnLogin`) guarded by a process-wide Argon2 semaphore (`cap = 4`) to cap peak RAM at `<= 76 MiB`. | Per-account failed-login lockout (progressive `1m, 5m, 15m, 1h`; transient DB errors never increment counter) so shared school NAT IPs are never blocked; min 12 chars; password-manager & paste friendly. |
| **3. TOTP MFA & Recovery Codes** | RFC 6238 (`SHA1`, 6 digits, 30s period, `±1` step skew, `last_used_step` replay guard, secret encrypted at rest with `AES-256-GCM`) + 10 single-use `Argon2id`-hashed recovery codes. | **Mandatory** for Teachers, Substitutes, School Leadership, Administration, Finance, Kitchen, Bus, Care, and DPO roles (`HTTP 428` + `auth_mfa_sessions` 5m handle); **optional** for Parents and OS Students. |
| **4. Passkeys (WebAuthn / FIDO2)** | `go-webauthn/webauthn` (`PreferNoAttestation`, `VerificationRequired`, `ResidentKeyRequired`, PostgreSQL `auth_passkey_ceremonies`). | Satisfies both primary + MFA (`amr = ["passkey"]`) in 1 tap; proactively offered after first Magic Link or Password login. |
| **5. Google & Microsoft OAuth2** | Authorization Code + server-side **PKCE (`S256`)** (`auth_oauth_states` in PostgreSQL) + verified email extraction. | **Anti-Hijack:** Rejects unknown emails (`no open signup`). If an account already has a password and isn't linked yet, requires explicit authenticated linking (`FEDERATION_CONFLICT`) rather than silent auto-takeover, and still enforces mandatory staff MFA. |

---

## 3. Session Cookies, Refresh Serialization & WebSocket Tickets

```mermaid
sequenceDiagram
    participant Browser as Angular 22 SPA
    participant HTTP as net/http Sidecar (/auth)
    participant PG as PostgreSQL 18 (Sessions + TicketStore)
    participant WS as NgGoRPC v2 (wsgrpc/v2)

    Browser->>HTTP: Login (Magic Link / Passkey / Password+TOTP / OAuth2)
    HTTP->>PG: INSERT auth_sessions (SHA-256 session ID, AMR, roles)
    HTTP-->>Browser: Set-Cookie: __Host-session (15m) + __Host-refresh (7d) [HttpOnly, Secure, SameSite=Strict]
    Browser->>HTTP: POST /auth/ws-ticket (Cookie + Origin + Sec-Fetch-Site: same-origin)
    HTTP->>PG: TicketStore.Issue (256-bit, 30s TTL, bound to session + tenant + roles)
    HTTP-->>Browser: { "ticket": "..." }
    Browser->>WS: WSS Upgrade (Origin + Sec-WebSocket-Protocol: nggorpc.v1, nggorpc.ticket.<t>)
    WS->>PG: TicketStore.Redeem (DELETE ... WHERE hash=$1 AND expires_at > now() RETURNING *)
    WS-->>Browser: 101 Switching Protocols (Sec-WebSocket-Protocol: nggorpc.v1)
    Note over HTTP,WS: On Logout, Password Reset, or Role Revocation:
    HTTP->>PG: Revoke session + TicketStore.RevokeWhere(session_id)
    HTTP->>WS: srv.CloseConnectionsWhere(session_id, 1008, "session revoked")
    WS-->>Browser: Close 1008 -> All tabs enter 'auth_failed' (zero reconnect storm)
```

- **Cookies & OAuth Callback Bridge:** `__Host-session` (`15m`) and `__Host-refresh` (`7d`) use `SameSite=Strict; HttpOnly; Secure; Path=/`. Because OAuth2 provider redirects (`GET /auth/oauth/callback/{provider}`) arrive cross-site, the callback validates the server-stored `state` parameter, sets `__Host-session` + `__Host-refresh` on the `303 See Other` response redirecting to `/`, and subsequent same-origin requests carry the `SameSite=Strict` cookies cleanly.
- **PostgreSQL `wsgrpc.TicketStore`:** Implements `wsgrpc.TicketStore` directly in PostgreSQL (`auth_ws_tickets`) via atomic `DELETE ... RETURNING`.

---

## 4. PostgreSQL 18 Row-Level Security (`pgx` Transaction Rule) & Swiss nDSG / DSV

1. **PostgreSQL 18 RLS Execution Rule (`LERNJ-194` Lesson):**
   - PostgreSQL 18 rejects prepared `$1` placeholders in literal `SET LOCAL` statements, and calling `set_config(..., true)` in `pgxpool.PrepareConn` (outside an explicit `BEGIN`) discards the setting immediately when the implicit statement transaction ends!
   - Therefore, **every tenant-scoped repository call MUST run through `db.InTenantTx(ctx, pool, tenantID, fn)`**, which opens `BEGIN`, executes `SELECT set_config('app.tenant_id', $1, true)` inside the transaction, and runs queries against tables protected by `ENABLE ROW LEVEL SECURITY` + `FORCE ROW LEVEL SECURITY`.
2. **Health & Allergy Encryption (`AES-256-GCM` + AAD + Key Versioning):**
   - Sensitive medical data (Art. 5 lit. c nDSG) in `student_health_profiles` is encrypted in Go with `AES-256-GCM` using **`AAD = tenant_id || ":" || student_id || ":" || field_name`** and prefixed with `key_version SMALLINT`.
3. **Separated, Hash-Chained Sensitive-Access Log ([D-04](../DECISIONS.md)):**
   - Every `READ`, `CREATE`, `UPDATE`, `DELETE`, and `EXPORT` of health-tier data calls `audit.append(...)`, a `SECURITY DEFINER` function in the `audit` schema owned by a separate DB role. The application role cannot read, change or delete entries. Entries are SHA-256 hash-chained, retained `>= 1 year`, and exported daily off-host with the backup (details in [OPERATIONS-AND-DEPLOYMENT.md §1](OPERATIONS-AND-DEPLOYMENT.md)).
4. **Typed Subject Data Export (Art. 25 / Art. 28 nDSG):**
   - Produces a ZIP with machine-readable JSON (an external boundary, so JSON is allowed), a human-readable PDF summary and the person's documents, within the 30-day statutory deadline.

---

## 5. Roles, Relationship Facts & the Central `authz` Package

Authorization is **role bitmask + relationship facts**, evaluated in exactly one place (`internal/authz`, `REQ-TECH-SEC-009`):

| Role Bit | Holders | Notes |
| :--- | :--- | :--- |
| `GUARDIAN` | Parents, legal guardians, info-only parents | Scope narrowed per child by `student_guardians` flags (`custody`, `academic_view`, `billing`, `pickup`, `consent_authority`, `info_only`). |
| `STUDENT_OS` | Students from `OS` upward | Own data only; Kindergarten/Primary students have no accounts. |
| `TEACHER`, `MENTOR` | Teaching staff | Scope = assigned classes/modules/mentor groups + active `staff_substitutions` windows. |
| `SECRETARY` | Front office | Proxy absences, admissions, contact changes, escalation tasks. |
| `KITCHEN_STAFF`, `BUS_DRIVER`, `CARE_STAFF` | Operations staff | Scope = minimised projections; bus/excursion data only inside active windows. |
| `FINANCE_ADMIN` | Bursar | Finance only; no health, no pedagogical notes. |
| `SCHOOL_ADMIN`, `LEADERSHIP` | Principal, administration | Broad operational scope; never the DSV audit content. |
| `DPO_AUDITOR` | Data protection officer | Read/verify audits, DSAR, retention, breach tools; no operational writes. |
| *(applicant link)* | Applicant families | Not a user role: a scoped, expiring capability token for one applicant record. |
| *(operator)* | Hosting operator | Not an application role at all: CLI on the host only (`REQ-TECH-SEC-011`). |

- **Relationship facts** (guardian links, assignments, substitution windows, trip/event windows) are loaded per session into an immutable snapshot. Any change emits a `domain_events` entry `AuthzFactsChanged{user_ids}`, so that the `EventHub` drops affected subscriptions and the client re-fetches a snapshot under the new rights within one second (`UJ-10.S3`).
- **Deny by default:** a missing matrix row means `PERMISSION_DENIED`. The human-readable matrix lives in [PROFILES.md §3](../user-profiles/PROFILES.md), and the generated test lives in `REQ-TECH-QA-008`.

## 6. Step-Up Re-Authentication & Assisted Recovery

- Sessions carry `amr` and `auth_time` for the last second factor. Sensitive actions (health/support-plan views, DSAR export, bank import, refunds, role grants, recovery approval, revoke-all) require `auth_time` ≤ 10 minutes, and otherwise return `FAILED_PRECONDITION: STEP_UP_REQUIRED`. The SPA then runs a passkey/TOTP prompt in place and retries the same command with the same `idempotency_key`.
- **Four-eyes staff recovery** (`REQ-CUST-GOV-012`): `recovery_requests` needs two distinct approvers (one of them `SCHOOL_ADMIN`). Approval revokes all credentials and sessions, then sends a 15-minute single-use recovery link, and the user must re-enrol a passkey and new recovery codes before any RPC works.
- **Login email change:** confirmation goes to both addresses, the old address can object within 24 h, and all other sessions are revoked on completion.
