# User Journey `UJ-01`: Invite Onboarding, Multi-Method Login & Session Revocation

- **Actors:** `UP-09` (School Admin), `UP-01` (Parent Mirjam), `UP-02` (Separated Parents Reto & Sandra), `UP-04` (Teacher Lukas)
- **Requirements:** `REQ-CUST-ACAD-001`, `REQ-CUST-GOV-001`, `REQ-TECH-RPC-004`, `REQ-TECH-SEC-001`–`REQ-TECH-SEC-004`
- **Features:** core only. Phase 1 covers every step with magic link, TOTP and Google/Microsoft login; passkey enrolment and password login are added to the same steps in Phase 3.
- **Preconditions:** *Freie Schule Aare*, `AllowedOrigins = ["https://app.schulkern.test"]`; `UP-09` signed in (magic link + TOTP); Mailpit and a local OAuth2/JWKS test IdP (Google, Microsoft).

## Scenarios

### `UJ-01.S1` — Invitation & Scanner-Safe Magic Link
1. **Action:** `UP-09` invites guardian `UP-01` (`mirjam@example.ch`), linked to Leo and Nora. The test sends `HEAD` and `GET` to the invite URL (mail-scanner prefetch).
2. **Expected:** User `INVITED`, hashed single-use token, email in Mailpit. `HEAD`/`GET` render a confirm form only; the token stays unused.
3. **Action:** `UP-01` clicks *Sign in* (`POST`, same origin); the SPA fetches a WS ticket and connects. From Phase 3 she also enrols a passkey (virtual authenticator).
4. **Expected:** `__Host-session` (15 min) + `__Host-refresh` (7 d) set; the 30 s ticket is consumed once; connection state `connected`; Leo and Nora visible.

### `UJ-01.S2` — Google & Microsoft Login with PKCE (`UP-02` Reto, `UP-04`)
1. **Action:** Invited Reto (`reto@example.ch`) clicks *Continue with Google*. Invited teacher `UP-04` clicks *Continue with Microsoft* (school tenant); a second Microsoft account from another tenant tries the same.
2. **Expected:** `state`, `nonce` and PKCE `S256` checked; ID tokens verified via JWKS. Google: `email_verified` required; `(google, sub)` linked to Reto's invited user; session open. Microsoft: issuer and `tid` must be the configured school tenant (no `email_verified` claim is relied on); `(microsoft, sub)` linked to `UP-04`, who continues with `UJ-01.S3`. The foreign-tenant account gets the generic *"Account not invited"*.

### `UJ-01.S3` — Mandatory Staff MFA (`UP-04`)
1. **Action:** Invited teacher `UP-04` signs in with a magic link (or Microsoft).
2. **Expected:** Session state `MFA_SETUP_REQUIRED`; `POST /auth/ws-ticket` returns `403` and no RPC works until TOTP (from Phase 3 also a passkey) is registered and verified.

### `UJ-01.S4` — Multi-Tab Logout & Role Revocation (`1008`)
1. **Action:** `UP-04` has 3 tabs (one leader socket, two followers). `UP-09` revokes his session (or demotes his role).
2. **Expected:** Within 2 s all 3 tabs show `auth_failed`, stores are cleared, no reconnect attempts, redirect to `/login`. The server deleted his tickets and closed the socket with `1008`.

## Edge Cases

| Case ID | Trigger | Expected |
| :--- | :--- | :--- |
| `UJ-01.E1` | Uninvited Google login (`stranger@gmail.com`), or email probing on the magic-link form. | Generic *"Account not invited"*, no user row. Magic link answers identically (status, text, timing) for known and unknown emails. |
| `UJ-01.E2` | A used or > 30 s old ticket is replayed. | HTTP 401 before upgrade; `AuthRejected` +1. |
| `UJ-01.E3` | Upgrade with `Origin: https://evil.example` and a valid cookie/ticket. | HTTP 403 before the ticket is checked; `ConnectionsRejected` +1. |
| `UJ-01.E4` | `POST /auth/ws-ticket` with `Sec-Fetch-Site: cross-site` or `same-site`. | HTTP 403; no ticket minted. |
| `UJ-01.E5` | The same TOTP code is replayed within its 30 s window. | Rejected (`last_used_totp_step`). |
