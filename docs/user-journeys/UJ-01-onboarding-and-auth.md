# User Journey `UJ-01`: Invite Onboarding, Multi-Method Login & Session Revocation

- **Actors:** `UP-09` (School Admin), `UP-01` (Parent Mirjam), `UP-02` (Separated Parents Reto & Sandra), `UP-04` (Teacher Lukas)
- **Requirements:** `REQ-CUST-GOV-001`, `REQ-TECH-SEC-001`, `REQ-TECH-SEC-002`, `REQ-TECH-SEC-003`, `REQ-TECH-SEC-004`, `REQ-TECH-RPC-004`
- **Preconditions:**
  1. *Freie Schule Aare* with `AllowedOrigins = ["https://app.schulkern.test"]`.
  2. `UP-09` signed in with Passkey MFA.
  3. Mailpit and a local OAuth2/JWKS test IdP (Google, Microsoft) running.

## Scenarios

### `UJ-01.S1` — Invitation, Scanner-Safe Magic Link & Passkey
1. **Action:** `UP-09` creates guardian `UP-01` (`mirjam@example.ch`) linked to Leo & Nora and invites her.
2. **Expected:** `users` row `INVITED`; single-use SHA-256 invite token stored; email in Mailpit.
3. **Action:** Test sends `HEAD` and `GET` to the invite URL (Safe Links prefetch), no form submit.
4. **Expected:** Token unconsumed; `GET` renders a static confirmation form, no state change.
5. **Action:** `UP-01` clicks *"Sign in"* (`POST` with `Origin` + `Sec-Fetch-Site: same-origin`), activates the account, gets `__Host-session` (15m) + `__Host-refresh` (7d), enrolls a Passkey (virtual authenticator); SPA calls `POST /auth/ws-ticket` and upgrades to `WSS`.
6. **Expected:** `TicketStore.Redeem` atomically deletes the 30s ticket; `client.connectionState()` is `'connected'`; Leo & Nora visible.

### `UJ-01.S2` — Google OAuth2 + PKCE Linking (`UP-02` Reto)
1. **Action:** Invited Reto (`reto@example.ch`) clicks *"Continue with Google"*.
2. **Expected:** `state`, `nonce`, `PKCE S256` verifier generated; redirect, code exchange, ID token verified via JWKS with `email_verified == true`; `(google, sub)` linked to Reto's invited user; session opened.

### `UJ-01.S3` — Mandatory Staff MFA (`UP-04`)
1. **Action:** Invited teacher `UP-04` signs in via Magic Link (or Microsoft OAuth2).
2. **Expected:** Session stays `MFA_SETUP_REQUIRED` / `MFA_CHALLENGE_REQUIRED`; `POST /auth/ws-ticket` returns `403`, all RPCs blocked until TOTP (RFC 6238) or Passkey is registered/verified.

### `UJ-01.S4` — Multi-Tab Logout & Role Revocation (`1008`)
1. **Action:** `UP-04` has 3 tabs (`Tab 1` Web Locks leader via `provideNgGoRpcMultiTab`, `Tab 2`/`Tab 3` followers). `UP-09` revokes `UP-04`'s session (or demotes the role).
2. **Expected:** Session deleted, `TicketStore.RevokeWhere` and `wsgrpcSrv.CloseConnectionsWhere(..., 1008, "session revoked")` called. Leader socket closes `1008`; within 2 s all 3 tabs are `ConnectionState.AuthFailed` (`'auth_failed'`), Signal stores cleared, zero reconnect attempts, redirect to `/login`.

## Edge Cases

| Case ID | Trigger | Expected |
| :--- | :--- | :--- |
| `UJ-01.E1` | Uninvited OAuth2 login (`stranger@gmail.com`), or email enumeration on the Magic Link form. | Generic *"Account not invited"*, no user row. Magic Link returns identical HTTP 200 message and timing for known and unknown emails. |
| `UJ-01.E2` | Redeemed or >30s expired ticket replayed in `Sec-WebSocket-Protocol`. | `ErrTicketInvalid`; HTTP 401 before upgrade; `Stats().AuthRejected` +1. |
| `UJ-01.E3` | Upgrade with `Origin: https://evil.example` and valid cookie/ticket. | HTTP 403 from `AllowedOrigins` before `Authenticate` (ticket unchecked); `Stats().ConnectionsRejected` +1. |
| `UJ-01.E4` | `POST /auth/ws-ticket` with `Sec-Fetch-Site: cross-site` or `same-site`. | HTTP 403; no ticket minted. |
| `UJ-01.E5` | Same TOTP code replayed in the same 30-second window. | Rejected via `last_used_totp_step`. |
