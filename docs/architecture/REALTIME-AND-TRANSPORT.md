# Realtime & Transport

Rationale: [ADR-05](../DECISIONS.md). Requirements: `REQ-TECH-RPC-*`, `REQ-TECH-DB-003`.

## 1. Two Surfaces on One `http.ServeMux`

1. **NgGoRPC v2 (`wsgrpc/v2` + `nggorpc`)** carries all interactive traffic: unary commands and queries, the live event stream and batch commands. It runs over one WebSocket per browser (multi-tab shared).
2. **Plain HTTP** serves only what needs HTTP semantics:
   - `POST /auth/*` (login flows, `ws-ticket`), `GET /auth/oauth/{provider}/callback`
   - `GET /api/v1/invoices/{id}/qr.pdf`, `GET /api/v1/documents/{id}`, `GET /api/v1/print/{list}` (streamed downloads)
   - `POST /api/v1/uploads/{kind}` (camt, CSV, documents; streamed, size-capped)
   - `GET /ical/v1/{token}.ics`, `GET|POST /inquiry`, `GET /healthz`, `/readyz`, `/metrics`

State-changing HTTP routes are wrapped in `http.CrossOriginProtection`.

**Server options:** exact `AllowedOrigins`, `StreamWindowBytes 64 KiB`, `MaxSendQueueBytes`/`MaxRecvQueueBytes 4 MiB`, `WriteTimeout 30s`, `SlowConsumerResetStream`, compression off. Shutdown calls both `wsgrpcSrv.Shutdown` and `httpSrv.Shutdown`. Clients resume automatically.

## 2. Commit-Ordered Outbox

A naive `WHERE seq > last_seen` over an `IDENTITY` column loses events when transactions commit out of order. Instead:

1. In the business transaction: write domain rows, then `INSERT INTO domain_events (event_id uuidv7, published_seq NULL, scopes text[], entity_type, entity_id, payload bytea)`, then `pg_notify('outbox_wakeup','')`.
2. A single relay (session advisory lock on a dedicated connection) claims committed rows and stamps them in batches:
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
3. **EventHub fan-out:** each event's `scopes` (`school`, `guardian:<id>`, `student:<id>`, `kitchen`, `bus_route:<id>`, `care`, `staff`, `finance`, `admissions`, `safety:<class>`, `evacuation:<event>`, `dpo`, `device:<id>`) are matched against each stream's server-verified scopes. Each subscriber has a bounded channel (`cap 64`). A full channel resets that stream only (`RESOURCE_EXHAUSTED` → client resync).
4. **Resume:** `resilientStream` sends `lastSeenPubSeq`. The server replays up to 500 missed authorized events, otherwise it sends `SnapshotRequired` and stores reload via unary RPCs. Published events older than 7 days are pruned.

## 3. Rights Changes While Connected

Changes to guardian links, roles, substitution/trip windows or device pairings emit `AuthzFactsChanged{user_ids}`. The hub rebuilds those sessions' facts, closes only the streams that are no longer allowed (client refetches under new rights), and closes the whole socket with `1008` only when the session itself is revoked. Effect: under 1 s (`UJ-10.S3`).

## 4. Frontend Wiring

- `provideNgGoRpcMultiTab({ pingInterval: 20000 }, { channelName: 'schulkern-rpc' })`: one leader tab holds the socket, and the other tabs proxy via `BroadcastChannel`.
- Feature stores are `@Injectable` classes with `signal`/`computed`, `rpcSignal()` and `injectConnection()`.
- `1008` → every tab enters `auth_failed`, clears its stores and goes to `/login` (no reconnect storm).
