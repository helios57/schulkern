# Realtime & Transport

Rationale: [ADR-05, ADR-24](../DECISIONS.md). Requirements: `REQ-TECH-RPC-*`, `REQ-TECH-DB-003`.

## 1. Two Surfaces on One `http.ServeMux`

1. **NgGoRPC v2 (`wsgrpc/v2` + `nggorpc`):** all interactive traffic (unary, live stream, batches) over one WebSocket per browser, shared across tabs. Send and receive queues are `512 << 10` bytes each per socket and a frame is at most `256 << 10`; the full option list (subprotocol, ticket authenticator, stream limits) and shutdown are in [AGENTS.md §5](../../AGENTS.md). The WebSocket handshake offers `nggorpc.v1` plus `nggorpc.ticket.<ticket>` as subprotocols; the server must echo `nggorpc.v1` or Chromium fails the handshake. The socket path is `/rpc`; a handshake that does not offer `nggorpc.v1` gets 400 before the ticket is redeemed, so the ticket is not used up.
2. **Plain HTTP**, only where HTTP semantics are needed:
   - core: `POST /auth/*` (login flows, `ws-ticket`), `GET /auth/oauth/{provider}/callback`, `GET /theme.css` and `GET /logo.png` (public, `ETag`), `GET /api/v1/documents/{id}`, `GET /api/v1/print/{list}`, `POST /api/v1/uploads/{kind}` (streamed, size-capped), `GET /ical/v1/{file}` (the file is `<token>.ics`; a `ServeMux` wildcard must be a whole path segment, so the handler strips the suffix), `GET /healthz`, `/readyz`;
   - core, only when `SCHULKERN_ENV` is `test` or `development` (production answers 404 to `GET` and `POST`; the disabled routes name their methods so they do not clash with `GET /`): `GET /feedback/export`, `POST /feedback/{id}/close?ref=<commit>` and `GET /feedback/{id}/image`, all behind the bearer token `SCHULKERN_FEEDBACK_TOKEN`;
   - features (registered only when enabled; a disabled feature's RPCs answer `UNIMPLEMENTED` before authorization): `GET /api/v1/invoices/{id}/qr.pdf` (`finance`), `GET|POST /inquiry` (`admissions`).

`/metrics` is served only on a loopback listener, never through the ingress. State-changing HTTP routes are wrapped in `http.CrossOriginProtection`.

## 2. Facts, Handlers and the Commit-Ordered Outbox

Two mechanisms, with separate jobs:

**In-transaction fact handlers (business effects).** Core declares facts such as `StudentAbsenceChanged` (IDs and dates, no reason text). Enabled features register `func(ctx, tx, ev)` handlers at startup; core calls them inside the source transaction, so the absence and its meal, bus and care overrides commit or roll back together, with no consumer cursor and no lost effect. Slow or external effects (email, Graph, exports) are `background_jobs` enqueued in the same transaction.

**Outbox relay (live updates to clients only).** It never runs business logic. `WHERE seq > last_seen` over an `IDENTITY` column loses events when transactions commit out of order. Instead:

1. In the business transaction: write domain rows, `INSERT INTO domain_events (event_id uuidv7, created_at, published_seq NULL, scopes text[], type, entity_id, row_version, payload bytea)`, `pg_notify('outbox_wakeup','')`. `created_at` is the instant from `clock.Clock`, passed as a parameter like every business timestamp (never SQL `now()`).
2. One relay (session advisory lock on a dedicated connection) stamps committed rows in batches, numbering them in order:
   ```sql
   WITH claimed AS (
     SELECT event_id, row_number() OVER (ORDER BY created_at, event_id) AS rn
     FROM (SELECT event_id, created_at FROM domain_events
           WHERE published_seq IS NULL
           ORDER BY created_at, event_id LIMIT 256
           FOR UPDATE SKIP LOCKED) c),
   base AS (
     UPDATE outbox_cursor SET last_seq = last_seq + (SELECT count(*) FROM claimed)
     RETURNING last_seq - (SELECT count(*) FROM claimed) AS start)
   UPDATE domain_events e SET published_seq = base.start + claimed.rn
   FROM claimed, base WHERE e.event_id = claimed.event_id
   RETURNING e.published_seq, e.scopes, e.type, e.entity_id, e.row_version, e.payload;
   ```
3. **Envelope:** clients receive `Event{published_seq, type, entity_id, row_version, bytes payload}`. The payload is decoded by the lazy store of the owning feature, so the shell never loads feature messages. A store drops an event whose `row_version` is not newer than the one it holds.
4. **Fan-out:** event `scopes` (`school`, `guardian:<id>`, `student:<id>`, `class:<id>`, `offering:<id>` (its teachers), `coach:<user_id>` (plans and requests of the coach's students), `user:<id>` (the person's own notification list), `staff`, `teachers` (users with the role teacher), `office` (secretary and school admin: changes to the people of the school, IDs only), `admin`, `kitchen`, `bus_route:<id>`, `care`, `finance`, `admissions`, `safety:<class>`, `evacuation:<event>`, `dpo`, `device:<id>`, `grid:<grid_id>:<academic_year_id>` (the students who see that time grid in that school year, and their guardians with custody or academic view)) are matched against each stream's server-verified scopes. `PlanChanged` (IDs only) also goes to the scope `teachers` (users with the role teacher; not kitchen, bus, care or finance staff), because every teacher may read every plan ([ADR-27](../DECISIONS.md)). **Offering events and the grid a student sees** (`REQ-CUST-ACAD-042`): a released offering that is not personal goes to `teachers`, `office`, `offering:<id>` and `grid:<its grid>:<the school year of its epoch>`, plus the `user:` scopes of the circles of its enrolled students (they keep seeing their own enrolments), never to `school`; a personal offering goes to `teachers`, `office`, `offering:<id>` and the `user:` scopes of its student's circle, never to a `grid:` scope. A student's and a guardian's stream holds a `grid:` scope for each school year with an enrollment of the student that has not ended: her own grid of that year ([DATA-MODEL §2](DATA-MODEL.md), *A student's grid*) and each grid in her `student_grid_unlocks` rows of that year; a guardian's stream holds those of each linked child she may act for. This is the existing scope mechanism (scopes computed when the stream subscribes and revised by `AuthzFactsChanged`, §3), chosen over a visibility check at every delivery, which would query the database per event and subscriber. A payload must be safe for every scope it is sent to; health-tier events carry IDs only. Each subscriber has a bounded channel (`cap 64` batches: one slot per stamping of the relay, which the stream sends in messages of at most 64 events); a full channel resets only that stream (`RESOURCE_EXHAUSTED` → resync).
5. **Resume:** `resilientStream` sends `lastSeenPubSeq`: `0` is a fresh start (no replay; the stores load via unary RPCs), `-1` is "connected before, no position known" (the log was empty, so `0` would lose an event published while the stream was down) and, like a value above the server's head, is answered with `SnapshotRequired`. Otherwise the server replays up to 500 missed authorized events, else sends `SnapshotRequired` and the stores reload via unary RPCs. Published events older than 7 days are pruned (not built yet; open in PLAN §9).
6. **Heartbeat:** `wsgrpc` cancels a stream without traffic for `IdleTimeout` (default 5 min), and `resilientStream` retries only on `UNAVAILABLE`. `EventService.Subscribe` therefore sends an empty batch every 60 s; a Go test with a short `IdleTimeout` proves a quiet stream survives. **Open calls:** a connection holds eight streams (`MaxConcurrentStreams`), one of them `Subscribe`; the server refuses the ninth. A page with many cards shares a load or starts one after another: on `/settings` with every feature on, the calls of the page and `Subscribe` stay at eight. A slow list of notifications or a new snapshot can still ask for a ninth, until the transport queues what is over the limit ([#383](https://github.com/helios57/schulkern/issues/383)).

## 3. Rights Changes While Connected

Changes to guardian links, roles, substitutions, a coach's deputy or device pairings emit `AuthzFactsChanged{user_ids}`, and so do creating, changing or ending a student's enrollment (its coach, class or dates) and changing a class's class teacher, for the student's coach before and after the change and their deputies of the day ([ADR-27](../DECISIONS.md) *Coach*). So does every change of the grid a student sees, for the student and her guardians: `SetGridUnlock` (an unlock or its removal), `UnlockGridForStudents`, `SetStudentLevel` (a level by hand or its reset; a stream holds the grid scopes of every epoch that is not over, so a level from a later day needs no event on that day), a change of her enrollment's class or grade, and a change of the site of her class; a change of the levels' grades, of a time grid's site or level, or of the grades that also see a grid (`SaveGridGradeRules`) in the settings emits it for every student and guardian with an account. The hub rebuilds those sessions' facts and closes only streams no longer allowed; the whole socket closes with `1008` only when the session is revoked. The effect is live (`UJ-10.S3`). Facts with a time limit (substitution, trip window, a student's coach, [ADR-27](../DECISIONS.md) *Coach*) carry `valid_until`, and those that start later (the coach of a later enrollment) also carry that first day; the hub checks both at every delivery, so they start and expire without an event. A coach's deputy (`REQ-CUST-GOV-030`) has no scope of her own (no `coach:<coach>` scope): the live events of the coachees' plans go to the scope `teachers`, which every teacher's stream holds, and carry the student's ID only (every teacher reads every plan, ADR-27), so nothing of them depends on her period and nothing is checked at their delivery; her rights are checked at every call with the day of `clock.Clock` (the `authz` fact `Coachees`, read with `acts_as_coach`, DATA-MODEL), and an appointment, change or removal sends `PeopleChanged` to her and the coach, so *In Stellvertretung für …* follows live.

## 4. Frontend Wiring

- `provideNgGoRpcMultiTab({ pingInterval: 20000 }, { channelName: 'schulkern-rpc' })`: one leader tab holds the socket; others proxy via `BroadcastChannel`.
- Stores are `@Injectable` classes with `signal`/`computed`, `rpcSignal()` and `injectConnection()`, one per feature, created only when its lazy route loads.
- `SchoolThemeChanged` makes every tab swap its `/theme.css` link ([FRONTEND §3](FRONTEND-AND-UX.md)).
- `1008` → every tab enters `auth_failed`, clears its stores and goes to `/login` (no reconnect storm).
