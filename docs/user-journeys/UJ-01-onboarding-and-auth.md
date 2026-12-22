# User Journey `UJ-01`: Invite Onboarding, Multi-Method Login & Session Revocation

- **Actors:** `UP-09` (School Admin), `UP-01` (Parent Mirjam), `UP-02` (Separated Parents Reto & Sandra), `UP-03` (OS Student Nora), `UP-04` (Teacher Lukas)
- **Requirements:** `REQ-CUST-ACAD-001`, `REQ-CUST-GOV-001`, `REQ-CUST-GOV-024`, `REQ-CUST-GOV-025`, `REQ-TECH-RPC-004`, `REQ-TECH-RPC-008`, `REQ-TECH-RPC-018`, `REQ-TECH-SEC-001`–`REQ-TECH-SEC-004`
- **Features:** core only. Phase 0: S3, S6, S8–S10, E2–E7, E9 (sign-in link, session, socket, staff second factor; the first admin invitation is `UJ-12.S1`). Phase 1: S1, S2, S4, S5, S7, S11, S12, E1, E8, E10, E12. `epochs` (Phase 2): S13 (start pages). Phase 5: E11 (switching a sign-in provider off). The password is added to the method list of S5 in Phase 1 (`UJ-11.S14`), the passkey in Phase 5 (`UJ-11.S18`).
- **Preconditions:** *Spiel-Schule*, `AllowedOrigins = ["https://app.schulkern.test"]`; `UP-09` signed in (sign-in link + TOTP); Mailpit and a local OAuth2/JWKS test IdP (Google, Microsoft; school tenant `tid-school`). Sign-in settings: Microsoft and Google on, own login from grade 7 (`UJ-17.S22`). The invited people exist from the demo seed (Phase 0) and from the roster (`UJ-13.S1`, Phase 1).
- **Phone (390 px):** S5, S6, S8, S9 also run in the phone project (boards `Invite`, `LoginSent`, `Login`, `Totp`).

"Live" means within 2 s without reload (AGENTS.md §6). A step without `(screens: …)` is a Go integration test on the real binary; a clause marked *(Go)* is asserted by a Go test with the same step tag ([matrix](00-TRACEABILITY-MATRIX.md)).

## Scenarios

### `UJ-01.S1` — Invitation & Scanner-Safe Link
1. **Action:** `UP-09` selects guardian Hélène Favre (`helene.favre@example.ch`, mother of Chloé, French, status *Noch nicht eingeladen*; Mirjam's account is active since Phase 0) in the people list and clicks *Einladung senden (1)* (screens: `People`). The test sends `HEAD` and `GET` to the invitation URL from the email (mail-scanner prefetch).
2. **Expected:** *1 Einladung gesendet*, status *Eingeladen*; one email in Mailpit, in French (the language the school has for her). `HEAD`/`GET` render the invitation page only and set no cookie; the invitation stays open and no session exists. The token is stored hashed *(Go)*.
3. **Action:** Hélène opens the link (the page is in French) and clicks *Accepter l'invitation* (`POST`, same origin), then *Terminé* with the default method, while `UP-09` has *Übersicht* open (screens: `Invite`, `Dashboard`); the SPA fetches a WS ticket and connects.
4. **Expected:** `__Host-session` (15 min) + `__Host-refresh` (7 d) set; one 30 s ticket is fetched and consumed by the socket; connection state `connected`; Chloé is listed as her child; her status reads *Aktiv*. On `UP-09`'s dashboard the count of invitations not yet accepted drops by 1 live (moved here from `UJ-17.S1`).

### `UJ-01.S2` — Google Login with PKCE (`UP-02` Reto)
1. **Action:** Invited Reto (`reto@example.ch`) accepts his invitation and chooses *Google-Konto* on step 2 → *Mit Google verbinden*; the next day he clicks *Mit Google anmelden* (screens: `Invite`, `Login`).
2. **Expected:** Step 2 offers *Anmeldelink per E-Mail* and *Google-Konto* for guardians (a student gets *Schulkonto (Microsoft)* first, `UJ-01.S7`); neither provider is offered while the school has it switched off. `state`, `nonce` and PKCE `S256` checked; the ID token is verified via JWKS; `email_verified` is required; `(google, sub)` is linked to Reto's invited user; session open, Mael visible.

### `UJ-01.S3` — Mandatory Staff MFA (`UP-04`)
1. **Action:** Invited teacher `UP-04` accepts his invitation with a sign-in link (screens: `Invite`, `Totp`). In Phase 0 he is seeded active and signs in with a sign-in link instead; the invitation arrives in slice 1A.6.
2. **Expected:** Session state `MFA_SETUP_REQUIRED`; the page *Zweiten Faktor einrichten* is the only reachable route; `POST /auth/ws-ticket` returns `403` and no RPC works until a second factor is active (`UJ-01.S8`).

### `UJ-01.S4` — Locked Account: Multi-Tab Sign-Out (`1008`)
1. **Action:** `UP-04` has 3 tabs (one leader socket, two followers). `UP-09` opens his person page and locks the account (*Konto sperren*) (screens: `PersonDetail`).
2. **Expected:** Live, all 3 tabs show `auth_failed`, stores are cleared, no reconnect attempts, redirect to the login page. The server deleted his tickets and closed the socket with `1008`. His status reads *Gesperrt*; one audit row. Mailpit holds the neutral email *Konto gesperrt* for him (no reason given; whom to contact).

### `UJ-01.S5` — Invitation: Language and Next Sign-In Method
1. **Action:** Guardian Carla Bianchi (`carla.bianchi@example.ch`, mother of Luca) opens her invitation, switches the language to *FR*, clicks *Einladung annehmen* and keeps *Anmeldelink per E-Mail* (screens: `Invite`, `Home`).
2. **Expected:** Step 1 shows who invited her (*Karin Tobler, Schulleitung*), her role *Elternteil*, her child (*Luca Bianchi (OS 8)*), her account email and *Gültig bis* (*18.01.2027*, 7 days after sending); the language starts as the one the school has for her and switches the page at once. Step 2 offers *Anmeldelink per E-Mail*, already chosen (the providers on this step are `UJ-01.S2` and `UJ-01.S7`). *Fertig* opens her start page in French: the child overview with Luca, his class and his coach. The next email to her is French.

### `UJ-01.S6` — Sign-In Link: Sent, Confirm, Signed In
1. **Action:** `UP-01` (active account) enters `mirjam@example.ch` on the login page and clicks *Anmeldelink senden*; she opens the link from the email and clicks *Anmelden* (screens: `Login`, `LoginSent`).
2. **Expected:** The page *Schau in dein Postfach* names the address, the 10 minutes and single use. The link opens the confirm page *Anmelden als Mirjam Keller*; only the click (`POST`) creates the session, on the device that opened the link. *Link erneut senden* sends a second email and shows *"Neuer Link gesendet … Noch 1 Link in dieser Stunde."*; *Andere E-Mail-Adresse verwenden* returns to the login page. When Mirjam signs in again in a second tab, her first one goes on with what she has typed. When Sandra (`UP-02`) signs in in a second tab of a browser in which Mirjam is signed in, the tab shows Sandra's start page, and Mirjam's session in that browser ends: her tab shows nothing of her any more. A tab whose connection comes back later is loaded anew for Sandra; it never goes on with Mirjam's page. What such a page still sends (a password typed in the meantime) reaches neither account, and the page says that somebody else is signed in now.

### `UJ-01.S7` — Microsoft School Account (`UP-03`)
1. **Action:** Invited student Nora (`nora.keller@example.ch`) accepts her invitation and chooses *Schulkonto (Microsoft)* → *Mit Microsoft verbinden*. The next day she clicks *Mit Schulkonto anmelden (Microsoft)* on the login page (screens: `Invite`, `Login`, `Account`).
2. **Expected:** Issuer and `tid` equal the configured school tenant (no `email_verified` claim is relied on); `(microsoft, sub)` is linked to Nora's invited user; she lands on her start page, and her account page lists *Schulkonto (Microsoft)* as her sign-in method. The second sign-in needs no email.

### `UJ-01.S8` — Second Factor Set Up with Recovery Codes (`UP-04`)
1. **Action:** In state `MFA_SETUP_REQUIRED` (`UJ-01.S3`) `UP-04` sees the QR code and reads the same secret under *Oder den Schlüssel von Hand eingeben*, enters the current 6-digit code and clicks *Code prüfen und aktivieren* (screens: `Totp`).
2. **Expected:** The QR code is a server-rendered image of the `otpauth` address; the secret is stored encrypted *(Go)*. After the code: *Zweiter Faktor aktiv*; 10 recovery codes are shown once; the session becomes full, `POST /auth/ws-ticket` returns `200`, and he lands on his start page with his name and role in the header.

### `UJ-01.S9` — Sign-In with the Second Factor (`UP-04`)
1. **Action:** `UP-04` signs in with a sign-in link and enters the current code on *Code eingeben* (screens: `LoginSent`, `Totp`).
2. **Expected:** Without the code no socket opens (`403` on the ticket). With it: *"Bestätigt. Du wirst angemeldet."*, full session.

### `UJ-01.S10` — Sign-In with a Recovery Code
1. **Action:** `UP-04` clicks *Wiederherstellungscode verwenden* and enters one of his 10 codes (screens: `Totp`).
2. **Expected:** Signed in; that code is used up: entering the same code at the next sign-in fails with the error text of `UJ-01.E9`, and another of the remaining 9 works.

### `UJ-01.S11` — Role Change Ends Open Sessions
1. **Action:** Teacher Petra Lang has 2 tabs open. `UP-09` adds the role *Sekretariat* to her (step-up, `UJ-11.S2`) (screens: `PersonDetail`).
2. **Expected:** Live, her tickets are deleted and both tabs show `auth_failed` (`1008`) and the login page. After signing in again she has the role switcher *Lehrperson* / *Sekretariat* and finds the notice *"Rollen: Lehrperson → Lehrperson, Sekretariat"* with who changed them; Mailpit holds the neutral email (it cannot be muted). One audit row (before, after).

### `UJ-01.S12` — Login Page in Four Languages
1. **Action:** A visitor opens the login page and switches *DE → FR → IT → EN* (screens: `Login`).
2. **Expected:** Every label, hint and button changes with the switch, without reload; `lang` on the page follows; the school logo and short name stay. The choice is kept on the *link sent* page. With a privacy notice address set (`UJ-17.S19`), *Datenschutz* links to it in a new tab without signing in; without one the link is not shown. `axe-core` passes in all four.

### `UJ-01.S13` — Start Pages with `epochs`
1. **Action:** With `epochs` enabled, guardian `UP-01`, student `UP-03` and teacher `UP-04` each sign in (screens: `MyWeek`, `TeacherWeek`).
2. **Expected:** *Start* opens *Meine Woche*: for `UP-01` the week of her first child with the child switcher, for `UP-03` her own week, for `UP-04` the teacher's week with his to-dos. The navigation has *Module* (and *Coachees* for the teacher). Without `epochs` the same accounts land on the core start pages of `UJ-01.S5`, `UJ-01.S7` and `UJ-01.S8`.

## Edge Cases

| Case ID | Trigger | Expected |
| :--- | :--- | :--- |
| `UJ-01.E1` | Uninvited Google login (`stranger@gmail.com`), or email probing on the sign-in form (screens: `Login`, `LoginSent`). | Generic *"Account not invited"*, no user row. The sign-in form answers identically (status and the text *"Wenn es zu … ein Konto gibt, ist ein Anmeldelink unterwegs"*) for known and unknown emails; both take the same code path *(Go)*. |
| `UJ-01.E2` | A used or > 30 s old ticket is replayed. | HTTP 401 before upgrade; `AuthRejected` +1. |
| `UJ-01.E3` | Upgrade with `Origin: https://evil.example` and a valid cookie/ticket. | HTTP 403 before the ticket is checked; `ConnectionsRejected` +1. |
| `UJ-01.E4` | `POST /auth/ws-ticket` with `Sec-Fetch-Site: cross-site` or `same-site`. | HTTP 403; no ticket minted. |
| `UJ-01.E5` | The same TOTP code is replayed within its 30 s window. | Rejected (`last_used_totp_step`). |
| `UJ-01.E6` | A sign-in link is opened 11 minutes after sending (`clock.Clock`), or a second time after use (screens: `LoginSent`). | Page *Dieser Link gilt nicht mehr* with *Neuen Link anfordern*; no session. |
| `UJ-01.E7` | A fourth sign-in link is requested for one address within an hour (screens: `LoginSent`). | No fourth email; the page says from when links are available again (*"Weitere Links gibt es wieder ab …"*). An unknown address gets the same answer. |
| `UJ-01.E8` | An invitation link is opened 8 days after sending, or again after acceptance. `UP-09` then sends it again from the people list (*Einladung senden*; the wave list's *Erneut senden* of `UJ-17.S15` does the same) (screens: `Invite`, `People`). | Generic *"Diese Einladung gilt nicht mehr. Melde dich bei der Schule."*, no account data shown. The resent link works once; the old one stays invalid. |
| `UJ-01.E9` | `UP-04` enters a wrong 6-digit code (screens: `Totp`). | *"Dieser Code stimmt nicht oder wurde schon benutzt."*; no session; the per-account rate limit counts the attempt. |
| `UJ-01.E10` | A Microsoft account from another tenant (`tid-other`) whose subject is already linked (Nora, school tenant `tid-school`) tries *Mit Schulkonto anmelden* (screens: `Login`). | Generic *"Account not invited"*; no session; the school tenant still signs her in. |
| `UJ-01.E11` | `UP-09` switches *Google-Konto* off in the sign-in settings (screens: `SettingsSchool`, `Login`, `Invite`, `Notifications`). | Before saving, the form says how many people have linked a Google account and that they are told. The Google button is gone from the login page and from step 2 of the invitation; `GET /auth/oauth/google/start` answers `404`. *Link per E-Mail* cannot be switched off. Reto, linked to Google, signs in with a sign-in link; he and every other user linked to Google got a notice and the neutral email that the Google sign-in is off and the sign-in link works. |
| `UJ-01.E12` | `UP-01` confirms her sign-in link, and the start page cannot be loaded (screens: `LoginSent`). | *"Die Seite hat sich nicht geöffnet. Du bleibst hier. Versuch es noch einmal."* instead of *Deine Übersicht wird geöffnet*. The link is spent and she is signed in: *Nochmals öffnen* loads her start page, without a new link. The code prompt, the invitation, the demo and a notice say the same. |
