# User Journey `UJ-01`: Invite Onboarding, Multi-Method Login & Instant Session Revocation

- **Primary Actors:** `UP-09` (School Admin), `UP-01` (Parent Mirjam), `UP-02` (Separated Parents Reto & Sandra), `UP-04` (Teacher Lukas)
- **Covered Customer Requirements:** `REQ-CUST-GOV-001`
- **Covered Technical Requirements:** `REQ-TECH-SEC-001`, `REQ-TECH-SEC-002`, `REQ-TECH-SEC-003`, `REQ-TECH-SEC-004`, `REQ-TECH-RPC-004`

---

## Preconditions (Test Seed)
1. Tenant *Freie Schule Aare* exists with exact `AllowedOrigins = ["https://app.schulkern.test"]`.
2. `UP-09` is authenticated with Passkey MFA.
3. Mailpit SMTP server and local OAuth2/JWKS test IdP (simulating Google & Microsoft) are running with zero mocks.

---

## Happy-Path Scenarios

### `UJ-01.S1` — Invitation Onboarding & Corporate Mail-Scanner-Safe Magic Link + Passkey Upgrade
1. **Action:** `UP-09` creates guardian `UP-01` (`mirjam@example.ch`) linked to Leo & Nora and triggers invitation.
2. **Expected System State:** `users` row in `INVITED` state; single-use SHA-256 invite token stored; invitation email captured in Mailpit.
3. **Action (Scanner Simulation):** Automated test performs `HEAD` and `GET` on the Magic Link / Invite URL (simulating Microsoft Defender Safe Links prefetch) without submitting the confirmation form.
4. **Expected Invariant:** Token remains **unconsumed** (`GET` renders static confirmation form; zero state mutation on `GET`).
5. **Action:** `UP-01` clicks *"Sign in"* (`POST` with `Origin` + `Sec-Fetch-Site: same-origin`), activates account, receives the `__Host-session` (15m) + `__Host-refresh` (7d) cookies, enrolls a Passkey via WebAuthn virtual authenticator, and SPA opens `NgGoRPC v2` via `POST /auth/ws-ticket` → `WSS` upgrade.
6. **Expected Result:** `TicketStore.Redeem` atomically deletes the 30s ticket; `client.connectionState()` becomes `'connected'`; `UP-01` sees Leo & Nora immediately.

### `UJ-01.S2` — Google OAuth2 + PKCE Account Linking (`UP-02` Reto)
1. **Action:** Invited guardian Reto (`reto@example.ch`) clicks *"Continue with Google"*.
2. **Expected System State:** Backend generates `state`, `nonce`, and `PKCE S256` verifier, redirects to OAuth2 provider, exchanges code via stdlib `net/http`, verifies ID token JWKS signature and `email_verified == true`, links `(google, sub)` to Reto's invited school user, and opens session.

### `UJ-01.S3` — Mandatory Staff MFA Enforcement (`UP-04` Teacher Lukas)
1. **Action:** Newly invited teacher `UP-04` signs in via Magic Link (or Microsoft OAuth2).
2. **Expected Result:** Session stays in `MFA_SETUP_REQUIRED` / `MFA_CHALLENGE_REQUIRED` step—`POST /auth/ws-ticket` returns `403` and all RPCs are blocked until `UP-04` completes TOTP (RFC 6238) or Passkey registration/verification.

### `UJ-01.S4` — Multi-Tab Logout & Admin Role Revocation (`1008` Socket Cut)
1. **Action:** `UP-04` opens 3 browser tabs (`Tab 1` elected Web Locks leader via `provideNgGoRpcMultiTab`, `Tab 2` & `Tab 3` followers). `UP-09` revokes `UP-04`'s active session (or demotes role).
2. **Expected System & Live UI Result:** Backend deletes session, calls `TicketStore.RevokeWhere`, and invokes `wsgrpcSrv.CloseConnectionsWhere(..., 1008, "session revoked")`. Leader socket closes with `1008`; all 3 tabs transition instantly to `ConnectionState.AuthFailed` (`'auth_failed'`), clear Signal stores, make **zero** reconnect attempts, and redirect to `/login`.

---

## Edge, Security & Error Cases

| Case ID | Trigger / Attack Simulation | Expected System & UI Behavior |
| :--- | :--- | :--- |
| `UJ-01.E1` | Uninvited external user attempts Google/Microsoft OAuth2 login (`stranger@gmail.com`) or email enumeration on Magic Link form. | OAuth2 login rejected with generic *"Account not invited"* notice (zero user row created). Magic Link endpoint returns identical HTTP 200 timing/message for unknown vs. known emails. |
| `UJ-01.E2` | Attacker replays an already-redeemed or >30s expired WebSocket ticket in `Sec-WebSocket-Protocol`. | `TicketStore.Redeem` returns `ErrTicketInvalid`; handshake rejected with HTTP 401 before upgrade; `Stats().AuthRejected` increments by 1. |
| `UJ-01.E3` | Cross-Site WebSocket Hijacking (CSWSH): WebSocket upgrade sent with `Origin: https://evil.example` and valid cookie/ticket. | `wsgrpc` `AllowedOrigins` rejects with **HTTP 403** before `Authenticate` runs (ticket not even checked); `Stats().ConnectionsRejected` increments by 1. |
| `UJ-01.E4` | Cross-origin / sibling-subdomain `POST /auth/ws-ticket` with `Sec-Fetch-Site: cross-site` or `same-site`. | Rejected with HTTP 403 CSRF violation; no ticket minted. |
| `UJ-01.E5` | Replay of the exact same 6-digit TOTP code within the same 30-second window. | Rejected (`last_used_totp_step` check prevents TOTP replay). |
