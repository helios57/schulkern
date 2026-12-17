# User Journey `UJ-11`: Account, Devices, Step-Up Auth, Staff Recovery, Offboarding & Theme

- **Actors:** `UP-01` (Parent Mirjam), `UP-02` (Parent Reto), `UP-03` (OS Student Nora), `UP-04` (Teacher Lukas), `UP-05` (Kitchen Elena), `UP-09` (School Admin), `UP-10` (DPO Marc), `UP-12` (Secretary Andrea), `UP-11` (Substitute Sarah), `UP-15` (Operator Ivo)
- **Requirements:** `REQ-CUST-COMM-005`, `REQ-CUST-COMM-009`–`REQ-CUST-COMM-011`, `REQ-CUST-COMM-012`, `REQ-CUST-GOV-001`, `REQ-CUST-GOV-012`, `REQ-CUST-GOV-013`, `REQ-CUST-GOV-015`, `REQ-CUST-GOV-016`, `REQ-CUST-GOV-020`, `REQ-CUST-GOV-022`, `REQ-CUST-GOV-023`, `REQ-CUST-GOV-027`, `REQ-CUST-GOV-031`, `REQ-TECH-RPC-004`, `REQ-TECH-RPC-008`, `REQ-TECH-RPC-009`, `REQ-TECH-RPC-012`, `REQ-TECH-RPC-014`, `REQ-TECH-DB-010`, `REQ-TECH-SEC-001`–`REQ-TECH-SEC-004`, `REQ-TECH-SEC-009`–`REQ-TECH-SEC-011`, `REQ-TECH-SEC-014`
- **Features:** core for every step; S6/E6 use `meals`; S10, S11 and E10 use `epochs` (its notification category and timetable). Phase 1: S1, S2, S8, S9, S12, S13, S14, S16, S17, S19–S22, E3, E9, E11, E12–E15, E18–E25 (password sign-in comes right after the sign-in link, owner 2026-12-08; further sign-in addresses and linked accounts and the personal API keys, milestone 1D). Phase 2: S10, S11, E10. Phase 3: S6, E6 (the kitchen tablet, with `meals`). Phase 5: S3–S5, S7, S15, S18, E1, E2, E4, E5, E7, E8, E16, E17 (the school theme by the admin and passkeys are Phase 5; tokens, the default theme and personal appearance are Phase 1).
- **Preconditions:** `UP-01` is signed in on an iPhone (home-screen app), desktop Chrome and an iPad last used 3 days ago; no second factor. School theme: preset *Aare*, soft corners, font Inter, default scheme *Wie das Gerät*. `UP-04`: TOTP (from Phase 5 also a passkey). `UP-09`: last second factor 25 min ago. Sign-in settings and the local OAuth2/JWKS test IdP as in `UJ-01` (Google and Microsoft on); Reto's Google account (`reto@example.ch`) is linked to his account (`UJ-01.S2`).
- **Phone (390 px):** S1, S8, S10, S11, S13, S15, S17, S19, S22 also run in the phone project (boards `Account`, `Appearance`, `ThemeStudio`, `Notifications`, `ApiAccess`).

"Live" means within 2 s without reload (AGENTS.md §6). A step without `(screens: …)` is a Go integration test on the real binary; a clause marked *(Go)* is asserted by a Go test with the same step tag ([matrix](00-TRACEABILITY-MATRIX.md)).

## Scenarios

### `UJ-11.S1` — Device List & Remote Sign-Out
1. **Action:** `UP-01` opens *Konto → Geräte und Sitzungen* and signs the iPad out (screens: `Account`).
2. **Expected:** The list shows device label, browser and last activity, with *Dieses Gerät* on the current one. The iPad's session (and its push subscription, once Web Push is on) is gone and its socket closes (`1008`); the other two devices keep working; email *"Ein Gerät wurde abgemeldet"*.

### `UJ-11.S2` — Step-Up Re-Authentication for a Sensitive Action
1. **Action:** `UP-09` (second factor 25 min old) saves a role change for Petra Lang (screens: `PersonDetail`, `Totp`).
2. **Expected:** `STEP_UP_REQUIRED`; the prompt *Bestätige, dass du es bist* opens in place; after the code the same command commits without re-entering the form; no further prompt for 10 min.

### `UJ-11.S3` — Lost Phone: Four-Eyes Staff Recovery
1. **Action:** `UP-04` lost passkey and TOTP and has no recovery codes. `UP-12` opens a recovery after an in-person check; `UP-09` approves.
2. **Expected:** His sessions and credentials are revoked; a single-use 15-min link goes to his email; nothing works until he sets up a new second factor and recovery codes. The audit shows opener, approver and reason. Opened but not approved, it stays pending and changes nothing.

### `UJ-11.S4` — Staff Offboarding with Successor Handover
1. **Action:** `UP-04` leaves on `2027-07-31`; `UP-09` clicks *Austritt planen* with successor `UP-11` (screens: `PersonDetail`).
2. **Expected:** At `2027-07-31 23:59` his sessions end; threads, coachees, module offerings, slots and duties move to `UP-11`; families see the new contact live; `UP-11`, the families of his coachees (*Coach: Lukas Meier → …*) and the students enrolled in his offerings with their guardians and coaches (new teacher) each get a notice; history keeps *"Lukas Meier"* as author. A guardian role would stay.

### `UJ-11.S5` — Multi-Role User Switching Context
1. **Action:** A teacher who is also a guardian logs in.
2. **Expected:** One account, a role switcher (*Lehrperson* / *Elternteil*), MFA enforced. Guardian data never appears in teacher lists and vice versa (authorization matrix test).

### `UJ-11.S6` — Pairing the Kitchen Tablet
1. **Action:** The kitchen tablet shows *Pair this device* with code `K7Q-4MXD`; `UP-09` enters it under *Devices → Pair*, scope `kitchen`, confirms with her second factor.
2. **Expected:** The tablet shows the live kitchen view without personal login and survives restarts (90-day refresh); listed as *Kitchen tablet*, audited. Revoking closes its socket live and returns it to the pairing screen.

### `UJ-11.S7` — School Theme by the Administrator
1. **Action:** `UP-09` opens *Einstellungen → Erscheinungsbild*, picks the preset *Wald*, corners *Rund*, uploads the school logo (the studio turns the chosen SVG or PNG into a PNG in the browser, 40 KB) and saves. `UP-01` (phone) and `UP-04` (desktop) have the app open (screens: `ThemeStudio`).
2. **Expected:** Before saving, the preview shows the theme in light and dark side by side and *Lesbarkeit* reads *AA erfüllt* for both. After saving (*"Gespeichert · bei allen aktiv"*), both open clients restyle live without reload; `GET /theme.css` has a new `ETag`; the login page and the next email carry the logo and colour; one admin audit row (before, after).

### `UJ-11.S8` — Personal Appearance on Every Device
1. **Action:** On her phone `UP-01` sets *Dunkel*, *Hoher Kontrast* and text size *Sehr gross* (`125 %`) (screens: `Appearance`).
2. **Expected:** Applied at once (*"Gespeichert und sofort angewendet"*), also in the preview card; her open desktop session switches live; after signing in on a fresh browser the same appearance loads with her account. `axe-core` passes with contrast `>= 7:1`, and there is no horizontal overflow at `320 px` with `125 %`. Other users and the school colours are unaffected; the paired kitchen tablet keeps its own setting (checked from the device pairing slice of Phase 3, the first paired device).

### `UJ-11.S9` — Sign Out Everywhere
1. **Action:** `UP-01` clicks *Überall abmelden* and confirms (screens: `Account`, `Login`).
2. **Expected:** All three sessions end, the current one included; every open tab shows the login page live (`1008`); the refresh cookies no longer work.

### `UJ-11.S10` — Notification Choice per Topic
1. **Action:** `UP-01` sets *Module und Einschreibung* from *Sofort* to *Portal*. Coach `UP-04` then confirms Nora's plan (`UJ-02.S10`) (screens: `Account`).
2. **Expected:** *"Gespeichert: Module und Einschreibung · Nur im Portal"*. The portal shows the notification *Plan bestätigt* live; Mailpit gets no email for `UP-01`. Nora (still *Sofort*) gets the neutral email at once. Only topics of enabled features are listed.

### `UJ-11.S11` — Family Calendar from the Account Page
1. **Action:** `UP-01` downloads *.ics herunterladen* under *Kalender exportieren*, then creates the subscription link, fetches it, clicks *Link erneuern* and fetches both links (screens: `Account`).
2. **Expected:** The file holds the confirmed modules of Leo and Nora for the weeks of the epoch, each entry prefixed with the child's first name; titles, times and rooms only. The link is shown once (*"Wir zeigen ihn nur jetzt an"*) and *Link kopieren* copies it. After renewing, the old URL answers `404` and the new one `200` with the same events.

### `UJ-11.S12` — Optional Second Factor for a Guardian
1. **Action:** `UP-01` clicks *Einrichten* next to *Zweiter Faktor (Authenticator-App)*, activates TOTP and signs in again; then she clicks *Überall abmelden* (screens: `Account`, `Totp`).
2. **Expected:** 10 recovery codes are shown once; the account page reads *Aktiv*, and an email *Neue Anmeldemethode: zweiter Faktor* tells her about it (without the secret). Her next sign-in asks for the code, and *Überall abmelden* now asks for it first (step-up). Guardians and students without a second factor are never asked. A session opened more than 10 minutes ago sets up a factor only with a current password set before it opened, else she signs in again: a stolen older session cannot lock her out, nor give itself a first password to do it.

### `UJ-11.S13` — Language Follows the User
1. **Action:** `UP-01` switches the language to *IT* under *Darstellung* (screens: `Appearance`, `Account`).
2. **Expected:** The whole UI is Italian at once, on her other open device too; dates stay `dd.MM.yyyy` (checked from slice 1C.3, whose session list on `Account` is the first screen with such a date that she sees). The next email to her and the next PDF she exports are Italian (the PDF from the first PDF export, the epoch report of Phase 2). Other users are unaffected.

### `UJ-11.S14` — Set a Password from the Account Page
1. **Action:** `UP-01` sets a password of 14 characters under *Konto → Anmeldung*, signs out and signs in with *Mit Passwort anmelden* (screens: `Account`, `Login`, `Invite`).
2. **Expected:** *Passwort* reads *Aktiv*; the sign-in works with her email address and the password (Argon2id, `MigrateOnLogin`), a staff member is then asked for the second factor as after a sign-in link. An email tells her about the new method. From this slice the invitation's method step also offers *Passwort* (`UJ-01.S5`).

### `UJ-11.S15` — Theme Details: Colour, Shape, Font, Default Scheme
1. **Action:** `UP-09` sets the hue to `300`, intensity *Kräftig*, accent *Türkis*, corners *Eckig*, font *Atkinson* and *Standard für neue Konten: Dunkel*, and saves (screens: `ThemeStudio`).
2. **Expected:** The preview follows every control before saving. After saving, `/theme.css` carries the five values; open clients restyle live and load only the Atkinson font file. A person who accepts an invitation afterwards starts in the dark scheme; existing users keep their own choice.

### `UJ-11.S16` — Locked-Out Sole Admin: `recover-admin`
1. **Action:** `UP-09` is the only admin and has lost her second factor. `UP-15` runs `schulkern recover-admin --email admin@demo.schulkern.test` as a one-off Job.
2. **Expected:** Her sessions, password and second factors are revoked (the old password signs in no more; she may set a new one on the way); a single-use link goes to her email; she must set up a new second factor before anything works. One `admin_audit_log` row (actor *operator*), an email to the DPO `UP-10`; the Job output shows no personal data, and the operator gets no session.

### `UJ-11.S17` — The Notification List: What Changed, Who Did It
1. **Action:** `UP-01` and `UP-03` are signed in. `UP-09` moves Nora from coach Lukas Meier to Petra Lang and adds the message *"Lukas Meier übernimmt die Basisstufe."* (`UJ-17.S18`). `UP-01` opens the bell, then the entry (screens: `Classes`, `Notifications`).
2. **Expected:** Before saving, the form names who will be told (*"Nora, ihre Eltern und beide Coaches werden informiert."*). Live, the bells of `UP-01` and `UP-03` count 1 unread. The entry reads *"Coach von Nora: Lukas Meier → Petra Lang"* with *Karin Tobler (Schulleitung)*, the time and the message, and links to the child's overview; opening it marks it read and the count drops. Lukas Meier and Petra Lang each have their own entry; `UP-09`, who made the change, has none. Mailpit holds one neutral email per recipient who has *Sofort* (topic and link; no child and no coach named). The list is sorted newest first and keeps read entries.

### `UJ-11.S18` — Passkey from the Account Page
1. **Action:** From Phase 5, `UP-01` adds a passkey (virtual authenticator) (screens: `Account`, `Login`).
2. **Expected:** The passkey reads *Aktiv* and works on the login page (passkey prompt); it is listed with its label and date and can be removed. An email tells her about the new method (connecting a Google account from this page is `UJ-11.S20`). From this phase the invitation's method step also offers *Passkey*, and the second-factor pages offer a passkey instead of the code.

### `UJ-11.S19` — A Second Sign-In Address
1. **Action:** `UP-01`, signed in 5 minutes ago, enters `mirjam.keller@example.ch` under *Konto → Anmeldung → Weitere E-Mail-Adresse* and clicks *Bestätigungslink senden*; she opens the link from the email at that address and clicks *Adresse bestätigen*. The next day she requests a sign-in link for `mirjam.keller@example.ch` on the login page and opens it (screens: `Account`, `LoginSent`, `Login`).
2. **Expected:** *"Wir haben einen Link an mirjam.keller@example.ch gesendet. Erst nach der Bestätigung kannst du dich damit anmelden."* Opening the link (`GET`) shows *«mirjam.keller@example.ch» zu Mirjam Kellers Konto hinzufügen?* with the button *Adresse bestätigen* and changes nothing; after the click *Anmeldung* lists `mirjam@example.ch` as *Von der Schule hinterlegt* (no *Entfernen*) and `mirjam.keller@example.ch` with *Entfernen*. An email *Neue Anmeldeadresse* goes to `mirjam@example.ch` (the address she had before), with what to do if it was not her. The sign-in link to the new address opens her own account with Leo and Nora. School emails keep going to `mirjam@example.ch` only. *(Go)* Once she has a password, it signs her in with either address; the roster's guardian match and the office's known-email check look only at `mirjam@example.ch`, so a roster row with the new address is `email_taken`.

### `UJ-11.S20` — A Google Account with Another Address
1. **Action:** `UP-01`, signed in 5 minutes ago, clicks *Google-Konto verbinden* under *Konto → Anmeldung* and signs in at the test IdP as `mirjam.privat@example.ch` (`email_verified = true`); the next day she clicks *Mit Google anmelden* on the login page (screens: `Account`, `Login`).
2. **Expected:** `(google, sub)` is linked to Mirjam's account although its address is neither of hers; *Anmeldung* lists *Google-Konto (mirjam.privat@example.ch)* with *Entfernen*. The Google sign-in opens her account. An email *Neue Anmeldemethode: Google-Konto* goes to each of her two sign-in addresses, `mirjam@example.ch` and `mirjam.keller@example.ch`, and to nobody else.

### `UJ-11.S21` — Removing a Sign-In Method
1. **Action:** `UP-01` has the address of `UJ-11.S19` and the Google account of `UJ-11.S20` and is signed in on her desktop (5 minutes ago) and her iPhone. On the desktop she clicks *Entfernen* next to *Google-Konto (mirjam.privat@example.ch)* and confirms (screens: `Account`, `Login`).
2. **Expected:** The entry is gone; *Mit Google anmelden* with that Google account answers *Account not invited*. Her iPhone session ends and shows the login page live (`1008`); the desktop session stays. An email *Anmeldemethode entfernt: Google-Konto* goes to both her sign-in addresses. *(Go)* Removing `mirjam.keller@example.ch` works the same way: a sign-in link requested for it afterwards gets the generic answer and no email, and a link requested before the removal and opened after it shows *Dieser Link gilt nicht mehr*.

### `UJ-11.S22` — A Personal API Key, Shown Once
1. **Action:** On `2027-01-11 08:00` (`clock.Clock`), with the school's API access on *Alle Rollen* (`UJ-17.S86`), `UP-09` (second factor 25 min old) opens *Konto › API-Zugang* and clicks *Schlüssel erstellen*; she enters the name *Claude Datenübernahme*, keeps 30 days and *Lesen und ändern* with all her roles, reads the privacy notice, clicks *Schlüssel erstellen*, enters her code, copies the key and clicks *Fertig*; she reloads the page, then clicks *Widerrufen* on the key and confirms (screens: `ApiAccess`, `Totp`).
2. **Expected:** The step-up prompt *Bestätige, dass du es bist* opens (`UJ-11.S2`); after the code the key stands there once, `skt_` and 52 characters, with *Kopieren* and *"Kopiere den Schlüssel jetzt. Er wird nicht wieder angezeigt."*. The list reads *Claude Datenübernahme · Lesen und ändern · alle Rollen · läuft ab 10.02.2027 · noch nie benutzt*; after the reload the value is nowhere on the page. An email *"Ein API-Schlüssel wurde erstellt"* goes to her (the name, the expiry, and what to do if it was not her). A call with the key works until *Widerrufen*; after it the key is gone from the list, and a call with it answers `401`.

## Edge Cases

| Case | Trigger | Expected |
| :--- | :--- | :--- |
| `UJ-11.E1` | A stolen refresh cookie is used after the session was revoked. | Refresh fails; no new cookie. |
| `UJ-11.E2` | The admin who opened a recovery also approves it (second tab). | Rejected: opener and approver must be different people (security). |
| `UJ-11.E3` | Wrong passwords for `UP-12` from 3 IPs behind the school NAT. | Lockout for that account only; others on the IP unaffected. |
| `UJ-11.E4` | The offboarded teacher's open tab sends a request at `2027-08-01 00:00:05`. | Socket closed `1008`; `auth_failed`, no reconnects. |
| `UJ-11.E5` | Passkey enrolment without user verification. | Rejected with an explanation; TOTP offered. |
| `UJ-11.E6` | The kitchen tablet requests a health profile, finance or messaging. | `PERMISSION_DENIED`; *Sign in personally* offered (own login + MFA). |
| `UJ-11.E7` | `UP-09` uploads a 1 MB logo (screens: `ThemeStudio`). | Warning naming the 200 KB limit; the old logo stays and nothing else in the form is lost. |
| `UJ-11.E8` | `UP-09` changes the preset to *Beere* without saving, then clicks *Zurücksetzen* (screens: `ThemeStudio`). | While unsaved (*"Nicht gespeichert …"*) only her preview changes; `UP-01`'s open client and `/theme.css` stay as they were. *Zurücksetzen* restores the saved values; no audit row. |
| `UJ-11.E9` | `UP-01` keeps *Wie das Gerät*; the browser's `prefers-color-scheme` switches from light to dark (screens: `Appearance`). | The app follows without reload. With *Hell* chosen it stays light. |
| `UJ-11.E10` | `UP-01` sets *Module und Einschreibung* to *Täglich*; two of Nora's pending enrolments are decided at `10:00` and `14:00` (screens: `Account`). | No email at those times; one digest at `18:00` (`clock.Clock`) lists both as *Einschreibung*, naming no child and no module. The portal showed both live. |
| `UJ-11.E11` | `UP-01` sets a password of 11 characters (screens: `Account`). | Field error naming the minimum of 12; nothing saved. |
| `UJ-11.E12` | In the step-up prompt `UP-09` enters a wrong code, then clicks *Abbrechen* (screens: `Totp`). | The error text of `UJ-01.E9`; after *Abbrechen* the role change is not saved and the form keeps her input. |
| `UJ-11.E13` | Info-only father `UP-14` (Daniel) is signed in when `UP-09` changes Lina's coach (screens: `Notifications`). | Daniel gets no entry and no email about Lina; Anna gets both. No entry and no email contains a health detail or an absence reason. |
| `UJ-11.E14` | `UP-09` removes the link of a guardian linked to Elin by mistake (`UJ-17.S49`), who has two entries about Elin in the list (screens: `Notifications`). | The unlinked guardian finds only the entry about the removed link; the two about Elin are no longer listed, and their addresses answer as not found. |
| `UJ-11.E15` | `UP-03` calls `ListNotifications` and `MarkNotificationsRead` for `UP-01`'s entries via raw RPC. | `UP-03` gets only her own entries; marking another person's entry answers `PERMISSION_DENIED`. |
| `UJ-11.E16` | `UP-09` saves hue `95` at intensity *Kräftig* (screens: `ThemeStudio`). | The hue is saved, never rejected: the server adjusts lightness so text contrast stays `>= 4.5:1` in both schemes (`axe-core` passes on the restyled pages). |
| `UJ-11.E17` | `UP-04` calls `SetTheme` via raw RPC. | `PERMISSION_DENIED`; `/theme.css` is unchanged. |
| `UJ-11.E18` | `UP-01` is signed in when `UP-09` adds Milan Kovac by hand with Mirjam's email as his second guardian (`UJ-17.S7`) (screens: `Notifications`). | Mirjam's bell counts 1 unread live; the entry reads that Milan Kovac is now linked to her account, with her rights (*Sorgerecht*, *Schulisches*) and *Karin Tobler (Schulleitung)*. Jana Kovac, new and not invited, gets no entry and no email; `UP-09` gets none. |
| `UJ-11.E19` | `UP-01`, signed in 5 minutes ago, enters `reto@example.ch`, Reto's sign-in address, as a further address and clicks *Bestätigungslink senden*; then she asks for a free address and for `reto@example.ch` until the hourly limit is used up (screens: `Account`). | The same answer as in `UJ-11.S19` (*"Wir haben einen Link an reto@example.ch gesendet …"*), naming nobody; no email goes to `reto@example.ch`, nothing is added and Reto's account is unchanged. Status and code path are those of a free address *(Go)*. *(Go)* Failed passwords through a further address and through the school address share one lockout count: with `UP-01`'s further address confirmed, the fifth failure in total, however split between the two, locks both addresses (`429`), and an unknown address keeps its own count. With 5 further addresses already confirmed, a sixth add gets the same refusal as the hourly limit *(Go)*. Every call counts toward the limit of 3 per hour and account: the fourth within the hour gets the same refusal (429, the same page text) for a free and for a taken address *(Go)*. |
| `UJ-11.E20` | `UP-01`, signed in 5 minutes ago, adds `mirjam.keller@example.ch` without confirming it, requests a sign-in link for it on the login page, and 25 hours later (`clock.Clock`) opens the confirmation link (screens: `Account`, `Login`, `LoginSent`). | The login page gives the generic answer of `UJ-01.E1` and no sign-in link is sent to the address. The confirmation link shows *Dieser Link gilt nicht mehr*; the address is not added and *Anmeldung* lists only `mirjam@example.ch`. |
| `UJ-11.E21` | `UP-04`, second factor 25 min old, enters `l.meier@example.ch` and clicks *Bestätigungslink senden*; then he looks for *Entfernen* next to `lukas.meier@example.ch` (screens: `Account`, `Totp`). | The step-up prompt *Bestätige, dass du es bist* opens (`UJ-11.S2`); after the code the link is sent without re-entering the address. `lukas.meier@example.ch` reads *Von der Schule hinterlegt* and has no *Entfernen*; removing it via raw RPC answers `FAILED_PRECONDITION` *(Go)*, so the account keeps a way to sign in. |
| `UJ-11.E22` | `UP-01`, signed in 5 minutes ago, clicks *Google-Konto verbinden* with Reto's Google account (`reto@example.ch`, linked to Reto), then with a Google account whose `email_verified` is `false` (screens: `Account`). | Both answer *"Dieses Google-Konto kann nicht verbunden werden."*, naming nobody; nothing is linked, Reto's link stays, and nobody gets an email. |
| `UJ-11.E23` | `UP-09`, with the API access on *Alle Rollen*, enters 91 days for a new key, then clears the name; with the access on *Nur Mitarbeitende* `UP-01` opens *Konto › API-Zugang*; with the access *Aus* `UP-04` opens it (screens: `ApiAccess`). | *"Höchstens 90 Tage."* next to the expiry, then *"Bitte einen Namen angeben."* next to the name; no key is created and no email is sent. Mirjam reads *"Die Schule hat den API-Zugang für Eltern und Schülerinnen nicht eingeschaltet."* and Lukas *"Die Schule hat den API-Zugang nicht eingeschaltet."*, both without *Schlüssel erstellen* and with the list of their keys, if any. |
| `UJ-11.E24` | With the access on *Alle Rollen*, `UP-04` calls `MasterDataService/CreateStudent` with his key; `UP-09` calls `ListPeople` and `CreateStudent` with a *Nur lesen* key, and `ListPeople` with a key of hers that holds only the role *Lehrperson*; `UP-12` (secretary) calls `ListPeople` with her key, then `UP-09` takes the role *Sekretariat* from her and gives her *Lehrperson*, and she calls `ListPeople` again. | Lukas: `403` `{code: PERMISSION_DENIED}`, as over `wsgrpc`, and nothing is created. The *Nur lesen* key: `ListPeople` answers the people, `CreateStudent` `403` `PERMISSION_DENIED` `read_only_key`. The *Lehrperson* key: `ListPeople` `403`. Andrea's first call answers the people, her next one is decided with her new roles: `403`. |
| `UJ-11.E25` | With the access on *Alle Rollen*, `UP-09` calls with her key of 30 days `MasterDataService/SetRoles` for `UP-04`, `AccountService/CreateApiKey`, `EventService/Subscribe` and `SettingsService/SaveSchoolSettings` for the API access, then a body of 600 KiB, and with another key 41 calls without a pause; she switches the access to *Aus* and back; she locks `UP-04`'s account and unlocks it; `UP-12` clicks *Alle Sitzungen abmelden*; then the clock moves 30 days on (`clock.Clock`). Each time the key concerned calls `WhoAmI`. | Access *Aus*: `403` `api_disabled` with the way forward. Locked: `401`, and `UP-04`'s key stays dead after the unlock. Signed out everywhere: `UP-12`'s key `401`. After 30 days: `401`. `SetRoles`: `412` `FAILED_PRECONDITION` `step_up_required` with `next_step` *do it in the browser*, nothing changed. `CreateApiKey`, `Subscribe` and the API access: `403` `PERMISSION_DENIED` `browser_only`. *(Go)* The operator's `recover-admin` revokes the account's keys like a lock; a new password ends the sessions only. The 41st call: `429` `RESOURCE_EXHAUSTED` with `retry_after`. The large body: `413`, nothing runs. No key, body, name or reason is in the log (log scanner). |
