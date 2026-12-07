# User Journey `UJ-01`: Invite Onboarding, Multi-Method Login & Session Revocation

- **Actors:** `UP-09` (School Admin), `UP-01` (Parent Mirjam), `UP-02` (Separated Parents Reto & Sandra), `UP-03` (OS Student Nora), `UP-04` (Teacher Lukas)
- **Requirements:** `REQ-CUST-ACAD-001`, `REQ-CUST-GOV-001`, `REQ-CUST-GOV-024`, `REQ-CUST-GOV-025`, `REQ-TECH-RPC-004`, `REQ-TECH-RPC-008`, `REQ-TECH-SEC-001`–`REQ-TECH-SEC-004`
- **Features:** core only. Phase 0: S6, E2–E4, E6, E7 (sign-in link, session, socket; the first admin invitation is `UJ-12.S1`). Phase 1: everything else. Passkey and password are added to the method list of S5 in Phase 3 (`UJ-11.S14`).
- **Preconditions:** *Spiel-Schule*, `AllowedOrigins = ["https://app.schulkern.test"]`; `UP-09` signed in (sign-in link + TOTP); Mailpit and a local OAuth2/JWKS test IdP (Google, Microsoft; school tenant `tid-school`). Sign-in settings: Microsoft and Google on, own login from grade 7 (`UJ-17.S22`). All invited people exist from the roster (`UJ-13.S1`).
- **Phone (390 px):** S5, S6, S8, S9 also run in the phone project (boards `Invite`, `LoginSent`, `Login`, `Totp`).

"Live" means within 2 s without reload (AGENTS.md §6).

## Scenarios

### `UJ-01.S1` — Invitation & Scanner-Safe Link
1. **Action:** `UP-09` selects guardian Mirjam Keller (`mirjam@example.ch`, status *Noch nicht eingeladen*) in the people list and sends the invitation (screens: `People`). The test sends `HEAD` and `GET` to the invitation URL from the email (mail-scanner prefetch).
2. **Expected:** Status *Eingeladen*; one email in Mailpit; the token is stored hashed and single-use. `HEAD`/`GET` render the invitation page only; the token stays unused and no session exists.
3. **Action:** `UP-01` clicks *Einladung annehmen* (`POST`, same origin) and finishes with the default method (screens: `Invite`); the SPA fetches a WS ticket and connects.
4. **Expected:** `__Host-session` (15 min) + `__Host-refresh` (7 d) set; the 30 s ticket is consumed once; connection state `connected`; status *Aktiv*; Leo and Nora are listed as her children.

### `UJ-01.S2` — Google Login with PKCE (`UP-02` Reto)
1. **Action:** Invited Reto (`reto@example.ch`) clicks *Mit Google anmelden* (screens: `Login`).
2. **Expected:** `state`, `nonce` and PKCE `S256` checked; the ID token is verified via JWKS; `email_verified` is required; `(google, sub)` is linked to Reto's invited user; session open, Mael visible.

### `UJ-01.S3` — Mandatory Staff MFA (`UP-04`)
1. **Action:** Invited teacher `UP-04` accepts his invitation with a sign-in link (screens: `Invite`, `Totp`).
2. **Expected:** Session state `MFA_SETUP_REQUIRED`; the page *Zweiten Faktor einrichten* is the only reachable route; `POST /auth/ws-ticket` returns `403` and no RPC works until a second factor is active (`UJ-01.S8`).

### `UJ-01.S4` — Locked Account: Multi-Tab Sign-Out (`1008`)
1. **Action:** `UP-04` has 3 tabs (one leader socket, two followers). `UP-09` opens his person page and locks the account (*Konto sperren*) (screens: `PersonDetail`).
2. **Expected:** Live, all 3 tabs show `auth_failed`, stores are cleared, no reconnect attempts, redirect to the login page. The server deleted his tickets and closed the socket with `1008`. His status reads *Gesperrt*; one audit row. Mailpit holds the neutral email *Konto gesperrt* for him (no reason given; whom to contact).

### `UJ-01.S5` — Invitation: Language and Next Sign-In Method
1. **Action:** Guardian Carla Bianchi (`carla.bianchi@example.ch`, mother of Luca) opens her invitation, switches the language to *FR*, clicks *Einladung annehmen* and keeps *Anmeldelink per E-Mail* (screens: `Invite`, `MyWeek`).
2. **Expected:** Step 1 shows who invited her (*Dr. Karin Tobler, Schulleitung*), her role *Elternteil*, her child (*Luca Bianchi, OS 8*), her account email and *Gültig bis* (7 days after sending). Step 2 offers *Anmeldelink per E-Mail* and *Google-Konto* for guardians (a student gets *Schulkonto (Microsoft)* first). *Fertig* opens Luca's week in French; `users.preferred_locale = fr-CH`, and the next email to her is French.

### `UJ-01.S6` — Sign-In Link: Sent, Confirm, Signed In
1. **Action:** `UP-01` (active account) enters `mirjam@example.ch` on the login page and clicks *Anmeldelink senden*; she opens the link from the email and clicks *Anmelden* (screens: `Login`, `LoginSent`).
2. **Expected:** The page *Schau in dein Postfach* names the address, the 10 minutes and single use. The link opens the confirm page *Anmelden als Mirjam Keller*; only the click (`POST`) creates the session, on the device that opened the link. *Link erneut senden* sends a second email and shows *"Neuer Link gesendet … Noch 1 Link in dieser Stunde."*; *Andere E-Mail-Adresse verwenden* returns to the login page.

### `UJ-01.S7` — Microsoft School Account (`UP-03`)
1. **Action:** Invited student Nora (`nora.keller@example.ch`) accepts her invitation and chooses *Schulkonto (Microsoft)* → *Mit Microsoft verbinden*. The next day she clicks *Mit Schulkonto anmelden (Microsoft)* on the login page (screens: `Invite`, `Login`, `MyWeek`).
2. **Expected:** Issuer and `tid` equal the configured school tenant (no `email_verified` claim is relied on); `(microsoft, sub)` is linked to Nora's invited user; she lands on *Meine Woche*. The second sign-in needs no email.

### `UJ-01.S8` — Second Factor Set Up with Recovery Codes (`UP-04`)
1. **Action:** In state `MFA_SETUP_REQUIRED` (`UJ-01.S3`) `UP-04` reads the secret under *Oder den Schlüssel von Hand eingeben*, enters the current 6-digit code and clicks *Code prüfen und aktivieren* (screens: `Totp`, `TeacherWeek`).
2. **Expected:** *Zweiter Faktor aktiv*; 10 recovery codes are shown once; the session becomes full, `POST /auth/ws-ticket` returns `200`, and he lands on *Meine Woche* (teacher). The people list shows *TOTP* as his second factor.

### `UJ-01.S9` — Sign-In with the Second Factor (`UP-04`)
1. **Action:** `UP-04` signs in with a sign-in link and enters the current code on *Code eingeben* (screens: `LoginSent`, `Totp`).
2. **Expected:** Without the code no socket opens (`403` on the ticket). With it: *"Bestätigt. Du wirst angemeldet."*, full session.

### `UJ-01.S10` — Sign-In with a Recovery Code
1. **Action:** `UP-04` clicks *Wiederherstellungscode verwenden* and enters one of his 10 codes (screens: `Totp`).
2. **Expected:** Signed in; that code is used up (9 left, shown in the account page). Entering the same code at the next sign-in fails with the error text of `UJ-01.E9`.

### `UJ-01.S11` — Role Change Ends Open Sessions
1. **Action:** Teacher Petra Lang has 2 tabs open. `UP-09` adds the role *Sekretariat* to her (step-up, `UJ-11.S2`) (screens: `PersonDetail`).
2. **Expected:** Live, her tickets are deleted and both tabs show `auth_failed` (`1008`) and the login page. After signing in again she has the role switcher *Lehrperson* / *Sekretariat* and finds the notice *"Rollen: Lehrperson → Lehrperson, Sekretariat"* with who changed them; Mailpit holds the neutral email (it cannot be muted). One audit row (before, after).

### `UJ-01.S12` — Login Page in Four Languages
1. **Action:** A visitor opens the login page and switches *DE → FR → IT → EN* (screens: `Login`).
2. **Expected:** Every label, hint and button changes with the switch, without reload; `lang` on the page follows; the school logo and short name stay. The choice is kept on the *link sent* page. *Datenschutz* opens the school's privacy notice without signing in. `axe-core` passes in all four.

## Edge Cases

| Case ID | Trigger | Expected |
| :--- | :--- | :--- |
| `UJ-01.E1` | Uninvited Google login (`stranger@gmail.com`), or email probing on the sign-in form (screens: `Login`, `LoginSent`). | Generic *"Account not invited"*, no user row. The sign-in form answers identically (status, text *"Wenn es zu … ein Konto gibt, ist ein Anmeldelink unterwegs"*, timing) for known and unknown emails. |
| `UJ-01.E2` | A used or > 30 s old ticket is replayed. | HTTP 401 before upgrade; `AuthRejected` +1. |
| `UJ-01.E3` | Upgrade with `Origin: https://evil.example` and a valid cookie/ticket. | HTTP 403 before the ticket is checked; `ConnectionsRejected` +1. |
| `UJ-01.E4` | `POST /auth/ws-ticket` with `Sec-Fetch-Site: cross-site` or `same-site`. | HTTP 403; no ticket minted. |
| `UJ-01.E5` | The same TOTP code is replayed within its 30 s window. | Rejected (`last_used_totp_step`). |
| `UJ-01.E6` | A sign-in link is opened 11 minutes after sending (`clock.Clock`), or a second time after use (screens: `LoginSent`). | Page *Dieser Link gilt nicht mehr* with *Neuen Link anfordern*; no session. |
| `UJ-01.E7` | A fourth sign-in link is requested for one address within an hour (screens: `LoginSent`). | No fourth email; the page says from when links are available again (*"Weitere Links gibt es wieder ab …"*). An unknown address gets the same answer. |
| `UJ-01.E8` | An invitation link is opened 8 days after sending, or again after acceptance. `UP-09` then resends it (`UJ-17.S15`) (screens: `Invite`, `Invitations`). | Generic *"Diese Einladung gilt nicht mehr. Melde dich bei der Schule."*, no account data shown. The resent link works once; the old one stays invalid. |
| `UJ-01.E9` | `UP-04` enters a wrong 6-digit code (screens: `Totp`). | *"Dieser Code stimmt nicht oder wurde schon benutzt."*; no session; the per-account rate limit counts the attempt. |
| `UJ-01.E10` | A Microsoft account from another tenant (`tid-other`) with an invited email tries *Mit Schulkonto anmelden* (screens: `Login`). | Generic *"Account not invited"*; nothing is linked. |
| `UJ-01.E11` | `UP-09` switches *Google-Konto* off in the sign-in settings (screens: `SettingsSchool`, `Login`, `Invite`). | The Google button is gone from the login page and from step 2 of the invitation; `GET /auth/oauth/google/start` answers `404`. *Link per E-Mail* cannot be switched off. Reto, linked to Google, signs in with a sign-in link; he and every other user linked to Google got a notice and the neutral email that the Google sign-in is off and the sign-in link works. |
