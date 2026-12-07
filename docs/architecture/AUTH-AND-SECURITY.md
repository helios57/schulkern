# In-House Authentication (`lernja` Pattern), Security & Swiss Compliance

## 1. Why We Write Authentication In-House

External Identity Providers (Keycloak, Authentik, ZITADEL) add gigabytes of RAM, extra databases/Redis, opaque flow engines, and fragile invitation/account-linking workarounds. Following our proven **`lernja` architecture**, `internal/auth` implements all authentication and OAuth2/OIDC flows directly in ~600 lines of clean, dependency-minimal Go backed by PostgreSQL 18:

- **Zero external containers, zero Redis, zero license traps.**
- **Atomic onboarding & role checks** inside the exact same PostgreSQL 18 transactions as school master data.
- **100% deterministic E2E testing** against lightweight local HTTP test servers (`httptest` / mock-free local OIDC test server + Mailpit).

---

## 2. Onboarding & Supported Login Methods

### Strict Invitation-Only Onboarding (No Public Self-Signup)
A private school is a closed trust boundary. Accounts are created by school administration (or imported at enrollment) in `INVITED` state. An invitation link (`/auth/invite/{token}`) validates a single-use SHA-256 hashed token and lets the user activate their chosen credential(s).

### Five Unified Login Flows → One Session Engine

| Method | Implementation (`internal/auth`) | Security Controls |
| :--- | :--- | :--- |
| **1. Email Magic Link** | `crypto/rand` 256-bit token; only `SHA-256(token)` stored in `auth_magic_links` (`expires_at = now() + 10m`, `consumed_at`). | **Mail-Scanner Safe:** `GET /auth/magic-link/{token}` renders a lightweight confirmation button; only `POST /auth/magic-link/redeem` consumes the token atomically (`DELETE ... RETURNING`), preventing Microsoft Defender Safe Links / corporate scanners from burning links. Constant-time generic response prevents email enumeration. **Never bypasses required MFA.** |
| **2. Email + Password** | `golang.org/x/crypto/argon2` (`Argon2id`, `m=64MiB, t=3, p=2`, 16-byte salt). | Per-IP and per-account token-bucket rate limiting; full password-manager & paste compatibility; breach-length rules (min 12 chars, no arbitrary composition rules per NIST SP 800-63B). |
| **3. TOTP MFA & Recovery Codes** | ~45 lines of Go stdlib (`crypto/hmac`, `crypto/sha1`, RFC 6238, `±1` 30s step skew, replay-tracking of last used time-step) + 8 Argon2id/SHA-256 recovery codes. | **Mandatory** for Teachers, School Leadership, Administration, Finance, and DPO roles; **optional** for Parents and OS Students. |
| **4. Passkeys (WebAuthn / FIDO2)** | Minimal Go `crypto/ecdsa` (P-256) / `crypto/ed25519` assertion & registration verifier (`attestation: "none"`, RP ID bound to school domain, sign-count clone warning). | Proactively offered right after a successful Magic Link or Password login so daily mobile logins become 1-tap phishing-resistant FaceID/TouchID. |
| **5. Google & Microsoft OAuth2** | ~150 lines of Go stdlib `net/http` implementing Authorization Code + **PKCE (`S256`)**, `state`, `nonce`, and cached JWKS ID-token verification (`lernja` port). | **Anti-Account-Takeover:** Never auto-creates unknown users. Links `(provider, sub)` to a school account only if `email_verified == true`, email matches an active/invited school record, and MFA policy is satisfied. |

---

## 3. Session, CSRF & WebSocket Ticket Hardening

```mermaid
sequenceDiagram
    participant Browser as Angular 22 SPA
    participant HTTP as net/http Sidecar (/auth)
    participant PG as PostgreSQL 18 (TicketStore)
    participant WS as NgGoRPC v2 (wsgrpc/v2)

    Browser->>HTTP: Login (Magic Link / Passkey / Password+TOTP / OAuth2)
    HTTP->>PG: INSERT auth_sessions (SHA-256 session token)
    HTTP-->>Browser: Set-Cookie: __Host-schulkern_sid (HttpOnly, Secure, SameSite=Lax)
    Browser->>HTTP: POST /auth/ws-ticket (Cookie + Sec-Fetch-Site/Origin check)
    HTTP->>PG: TicketStore.Issue (256-bit, 30s TTL, bound to session + tenant + roles)
    HTTP-->>Browser: { "ticket": "..." }
    Browser->>WS: WSS Upgrade (Origin + Sec-WebSocket-Protocol: nggorpc.v1, nggorpc.ticket.<t>)
    WS->>PG: TicketStore.Redeem (DELETE ... WHERE hash=$1 AND expires_at > now() RETURNING *)
    WS-->>Browser: 101 Switching Protocols (Sec-WebSocket-Protocol: nggorpc.v1)
    Note over HTTP,WS: On Logout or Role Revocation:
    HTTP->>PG: Delete session + TicketStore.RevokeWhere(session_id)
    HTTP->>WS: srv.CloseConnectionsWhere(session_id, 1008, "session revoked")
    WS-->>Browser: Close 1008 -> Client enters 'auth_failed' (no reconnect storm)
```

- **Cookies & CSRF:** Session cookies use the `__Host-` prefix (`Secure; HttpOnly; Path=/; SameSite=Lax`). Every state-changing HTTP sidecar endpoint (`POST /auth/*`, `POST /api/v1/*`) validates `Origin` against the exact school origin allowlist plus `Sec-Fetch-Site: same-origin` to block cross-site and sibling-subdomain CSRF.
- **PostgreSQL `wsgrpc.TicketStore`:** Implements `wsgrpc.TicketStore` directly in PostgreSQL (`auth_ws_tickets`) using atomic `DELETE ... RETURNING`, supporting single-binary and rolling-restart deployments without Redis.
- **Exact Origin Check:** `wsgrpc.ServerOption.AllowedOrigins` enforces exact `scheme://host[:port]` matching pre-upgrade (HTTP 403 on mismatch).

---

## 4. Defense-in-Depth Data Protection & Swiss nDSG / DSV Compliance

Swiss private schools fall directly under the federal **Data Protection Act (nDSG, SR 235.1)** and **Ordinance (DSV, SR 235.11)**:

1. **Tenant & Role Isolation (PostgreSQL 18 RLS):** Every multi-tenant table enables `FORCE ROW LEVEL SECURITY`. Every `pgx` transaction sets `SET LOCAL app.tenant_id = ...`, ensuring a missing `WHERE` clause in application code can never leak records across school mandates.
2. **Health & Allergy Encryption (`AES-256-GCM` + AAD):** Sensitive medical data (Art. 5 lit. c nDSG) lives exclusively in `student_health_profiles`. Payloads are encrypted in Go with `AES-256-GCM` using **Additional Authenticated Data `AAD = tenant_id || ":" || student_id || ":" || field_name`** and `key_version SMALLINT`. Binding AAD makes ciphertext cut-and-paste attacks across student rows cryptographically impossible.
3. **Strict Data Minimization by Role:**
   - **Kitchen View:** Receives only `(student_name, menu_preference, dietary_allergy_tags, anaphylaxis_severity)` — zero general diagnoses or psychological/learning notes.
   - **School Bus Offline Cache:** Stores only active-trip stop manifests. Emergency phone numbers cached for cellular dead zones are encrypted in IndexedDB with a non-extractable in-memory WebCrypto `CryptoKey` destroyed when the trip ends or on `1008` socket revocation.
   - **Emails & iCal Feeds:** Absence reasons, health details, and confidential thread bodies are **never** placed in SMTP emails or `.ics` feeds (`SUMMARY: Abgemeldet`). iCal tokens are stored as `SHA-256` hashes, served with `Cache-Control: private, no-store`, and redacted from HTTP access logs.
4. **Art. 4 Abs. 5 DSV Separated Tamper-Evident Audit Log:**
   - Statutory compliance requires storing sensitive-data processing logs (`READ`, `CREATE`, `UPDATE`, `DELETE`, `EXPORT`) for **≥ 1 year separated from the production data system** and restricted to DPO/audit personnel.
   - On minimal hardware, `internal/audit` writes append-only JSONL records signed with an **HMAC/SHA-256 hash chain** (`prev_hash -> entry_hash`) to an isolated filesystem path owned by a separate OS permissions boundary (with optional daily shipping to an S3 Object-Lock WORM bucket). Neither the PostgreSQL DBA nor normal application admins can alter historical entries undetected.
5. **Subject Rights & Retention:** Automated JSON + PDF export satisfies **Art. 25 nDSG** (access request) and **Art. 28 nDSG** (data portability), while configurable per-school retention schedules enforce **Art. 958f OR / GeBüV** (10-year financial archive) and cantonal private-school record retention rules.
