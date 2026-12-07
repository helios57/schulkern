# Realtime & Transport

Rationale: [ADR-05](../DECISIONS.md). Requirements: `REQ-TECH-RPC-*`, `REQ-TECH-DB-003`.

## 1. Two Surfaces on One `http.ServeMux`

1. **NgGoRPC v2 (`wsgrpc/v2` + `nggorpc`):** all interactive traffic (unary, live stream, batches) over one WebSocket per browser, shared across tabs.
2. **Plain HTTP**, only where HTTP semantics are needed:
   - core: `POST /auth/*` (login flows, `ws-ticket`), `GET /auth/oauth/{provider}/callback`, `GET /api/v1/documents/{id}`, `GET /api/v1/print/{list}`, `POST /api/v1/uploads/{kind}` (streamed, size-capped), `GET /healthz`, `/readyz`, `/metrics`; `POST /api/v1/feedback` in test builds only;
   - features (registered only when enabled): `GET /api/v1/invoices/{id}/qr.pdf` (`finance`), `GET /ical/v1/{token}.ics` (`comm`), `GET|POST /inquiry` (`admissions`).

State-changing HTTP routes are wrapped in `http.CrossOriginProtection`. Server options and shutdown: [AGENTS.md §5](../../AGENTS.md).

## 2. Commit-Ordered Outbox

`WHERE seq > last_seen` over an `IDENTITY` column loses events when transactions commit out of order. Instead:

1. In the business transaction: write domain rows, `INSERT INTO domain_events (event_id uuidv7, published_seq NULL, scopes text[], entity_type, entity_id, payload bytea)`, `pg_notify('outbox_wakeup','')`.
2. One relay (session advisory lock on a dedicated connection) stamps committed rows in batches:
   ```sql
   WITH claimed AS (
     SELECT event_id FROM domain_events
     WHERE published_seq IS NULL
     ORDER BY created_at, event_id LIMIT 256
     FOR UPDATE SKIP LOCKED)
   UPDATE domain_events e SET published_seq = nextval('domain_events_pub_seq')
   FROM claimed c WHERE e.event_id = c.event_id
   RETURNING e.published_seq, e.scopes, e.entity_type, e.entity_id, e.payload;
   ```
3. **Fan-out:** event `scopes` (`school`, `guardian:<id>`, `student:<id>`, `class:<id>`, `module:<id>`, `staff`, `kitchen`, `bus_route:<id>`, `care`, `finance`, `admissions`, `safety:<class>`, `evacuation:<event>`, `dpo`, `device:<id>`) are matched against each stream's server-verified scopes. Each subscriber has a bounded channel (`cap 64`); a full channel resets only that stream (`RESOURCE_EXHAUSTED` → resync).
4. **Cross-feature consumers:** the same relay feeds in-process handlers of enabled features (e.g. `AbsenceReported` → `meals`, `bus`, `care`), each idempotent by `event_id`. Effects that must be atomic with the source (the absence cascade) run in the source transaction only for enabled features.
5. **Resume:** `resilientStream` sends `lastSeenPubSeq`; the server replays up to 500 missed authorized events, else sends `SnapshotRequired` and the stores reload via unary RPCs. Published events older than 7 days are pruned.

## 3. Rights Changes While Connected

Changes to guardian links, roles, substitution/trip windows or device pairings emit `AuthzFactsChanged{user_ids}`. The hub rebuilds those sessions' facts and closes only streams no longer allowed; the whole socket closes with `1008` only when the session is revoked. Effect: under 1 s (`UJ-10.S3`).

## 4. Frontend Wiring

- `provideNgGoRpcMultiTab({ pingInterval: 20000 }, { channelName: 'schulkern-rpc' })`: one leader tab holds the socket; others proxy via `BroadcastChannel`.
- Stores are `@Injectable` classes with `signal`/`computed`, `rpcSignal()` and `injectConnection()`, one per feature, created only when its lazy route loads.
- `1008` → every tab enters `auth_failed`, clears its stores and goes to `/login` (no reconnect storm).
