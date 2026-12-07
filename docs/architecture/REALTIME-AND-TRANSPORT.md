# Real-Time Transport (`NgGoRPC v2.0.0`), Outbox & Multi-Tab Sync

## 1. Hybrid Transport Architecture

Browser sandboxes and third-party apps need two distinct transport shapes:

1. **`NgGoRPC v2.0.0` (`github.com/helios57/NgGoRPC/wsgrpc/v2` + `nggorpc@2.0.0`)** carries **100% of interactive application traffic**: unary queries/commands, server-streaming live updates, client-streaming batch imports, and resilient reconnect catch-up over **a single multiplexed WebSocket (or HTTP/3 WebTransport)** per browser origin.
2. **Go `net/http` Sidecar** (mounted on the exact same `http.Server` port as `srv.HandleWebSocket`) serves **only browser-native HTTP endpoints** where HTTP semantics are mandatory:
   - `POST /auth/login`, `POST /auth/magic-link/*`, `GET /auth/oauth/{provider}/*`, `POST /auth/logout`, `POST /auth/ws-ticket`
   - `GET /api/v1/invoices/{id}/qr.pdf` and `GET /api/v1/documents/{id}` (`Content-Disposition` binary downloads)
   - `POST /api/v1/accounting/camt054` and `POST /api/v1/documents` (streaming multipart uploads)
   - `GET /ical/v1/{token}.ics` (RFC 5545 calendar subscriptions for Apple/Google/Outlook)
   - `GET /healthz` and `GET /metrics` (Prometheus exposition including `wsgrpc` `Server.Stats()`)

### Leveraging `NgGoRPC v2.0.0` Native Capabilities

Schulkern relies directly on the hardening features built into `NgGoRPC v2.0.0` (Protocol 1.2):

- **Two-Layer Backpressure & Memory Bounds:**
  - Per-stream `WINDOW_UPDATE` (`0x80`) credit windows (`StreamWindowBytes: 64 KiB` client→server, `streamWindowSize: 256 KiB` server→client) prevent a large stream from starving concurrent unary calls.
  - Per-connection byte limits (`MaxSendQueueBytes: 4 MiB`, `MaxRecvQueueBytes: 4 MiB` tuned for minimal-hardware footprint) + `WriteTimeout: 30s` + `SlowConsumerPolicy: wsgrpc.SlowConsumerResetStream` ensure a stalled rural tablet resets only its stalled stream (`RST_STREAM RESOURCE_EXHAUSTED`) and never grows Go heap unboundedly.
  - `EnableCompression: false` (default) prevents per-connection zlib memory overhead and CRIME/BREACH side channels on sensitive student payloads.
- **Opt-In HTTP/3 WebTransport:** When UDP `:443` reaches the binary directly, `wsgrpc/v2/webtransport` + `provideNgGoRpc({ webTransport: true })` upgrades roaming tablets seamlessly to QUIC while falling back to WebSocket within 2 seconds on restrictive firewalls.
- **Coordinated Graceful Shutdown:** On `SIGTERM`/`SIGINT`, `schulkern` calls `wsgrpcSrv.Shutdown(ctx)` (refusing new handshakes with HTTP 503 without consuming tickets, resetting active streams with `RST_STREAM UNAVAILABLE` so clients automatically resume, and closing sockets with `1001`) alongside `httpSrv.Shutdown(ctx)`.

---

## 2. Lossless Commit-Ordered Outbox & RBAC Fan-Out

### Avoiding the PostgreSQL `IDENTITY` Out-of-Order Commit Trap

A naive outbox using `seq BIGINT GENERATED ALWAYS AS IDENTITY` with `WHERE seq > last_seen_seq` silently loses events whenever Transaction B (`seq = 102`) commits milliseconds before Transaction A (`seq = 101`). Schulkern eliminates this race completely:

```mermaid
sequenceDiagram
    participant Handler as Go RPC Handler (pgx.Tx)
    participant PG as PostgreSQL 18
    participant Relay as Outbox Relay (Single Leader)
    participant Hub as In-Memory RBAC EventHub
    participant Client as Angular Tab Leader (nggorpc)

    Handler->>PG: Write domain tables + INSERT domain_events (published_seq = NULL)
    Handler->>PG: SELECT pg_notify('outbox_wakeup', '') + COMMIT
    PG-->>Relay: Notification wakeup (or 1s fallback tick)
    Relay->>PG: Claim committed rows (FOR UPDATE SKIP LOCKED)\nStamp published_seq = nextval('domain_events_pub_seq')
    PG-->>Relay: Strictly commit-ordered batch (pub_seq 501, 502...)
    Relay->>Hub: Publish batch
    Hub->>Client: Non-blocking enqueue to matching scope channels -> SendMsg
    Note over Client: Updates lastSeenPubSeq = 502\nSignals update DOM immediately (0 reload)
```

1. **Atomic Write:** Inside the business `pgx.Tx`, the repository writes domain rows, inserts into `domain_events (event_id UUID DEFAULT uuidv7(), published_seq BIGINT NULL, tenant_id UUID, scopes TEXT[], entity_type TEXT, entity_id UUID, payload BYTEA, created_at TIMESTAMPTZ)`, and calls `SELECT pg_notify('outbox_wakeup', '')`.
2. **Commit-Ordered Stamping:** A dedicated Go outbox relay loop acquires a session-level PostgreSQL advisory lock (`pg_try_advisory_lock`) and stamps committed rows in strict visibility order:
   ```sql
   WITH claimed AS (
       SELECT event_id
       FROM domain_events
       WHERE published_seq IS NULL
       ORDER BY created_at, event_id
       LIMIT 256
       FOR UPDATE SKIP LOCKED
   )
   UPDATE domain_events e
   SET published_seq = nextval('domain_events_pub_seq')
   FROM claimed c
   WHERE e.event_id = c.event_id
   RETURNING e.published_seq, e.tenant_id, e.scopes, e.entity_type, e.entity_id, e.payload;
   ```
3. **Non-Blocking RBAC Fan-Out:** `EventHub` evaluates each event's `(tenant_id, scopes)` against each active stream's server-verified session scopes (`school:<id>`, `guardian:<id>`, `student:<id>`, `kitchen`, `bus_route:<id>`, `care`, `staff`, `finance`, `admissions`, `safety:<class_id>`, `evacuation:<event_id>`, `dpo`). Each subscriber owns a bounded Go channel (`cap = 64`). If a subscriber channel fills up, `EventHub` never blocks other users—it closes that subscriber channel so the stream handler returns `codes.ResourceExhausted`, triggering a clean client resync.
4. **Seamless Reconnect via `resilientStream()`:** On the frontend, `LiveSyncService` subscribes via `transport.resilientStream(EventService, EventService.methods.subscribe, ({ attempt }) => ({ lastSeenPubSeq }))`:
   - If `current_pub_seq - lastSeenPubSeq <= 500`, the server replays every authorized missed delta from `domain_events WHERE published_seq > $1 ORDER BY published_seq` and switches seamlessly to live tailing.
   - If the client was offline longer (or `published_seq` rows older than 7 days were compacted), the server sends `SnapshotRequired`, prompting active Signal stores to reload their current snapshot via unary RPC.

---

## 3. Zoneless Angular Signals & Multi-Tab Connection Sharing

- **One Connection per Browser Origin:** The Angular app registers `provideNgGoRpcMultiTab({ pingInterval: 20000, webTransport: true }, { channelName: 'schulkern-rpc' })`. Through the browser Web Locks API, one tab becomes the `leader` holding the single WebSocket/WebTransport socket while `follower` tabs proxy RPCs and receive live streams over `BroadcastChannel`. On a staff desktop with 6 open tabs, server socket count drops by 83%.
- **Pure Signal Reactivity:** Every feature store is a lightweight `@Injectable({ providedIn: 'root' })` class holding `signal()` / `computed()` state, using `rpcSignal()` and `injectConnection()` from `nggorpc/signals`. Zero `Zone.js`, zero `@ngrx/signals` boilerplate.
- **Cross-Tab Auth Hygiene:** When a user logs out in any tab—or the server revokes the session (`CloseConnectionsWhere` with code `1008`)—`MultiTabRpcClient` mirrors `ConnectionState.AuthFailed` (`'auth_failed'`) to every tab immediately, clearing all in-memory Signal stores and navigating all tabs to `/login`.

## 4. Rights Changes While Connected

When guardian links, roles, substitution windows or trip/event windows change, the writing transaction emits `AuthzFactsChanged{user_ids}`. On receipt, the `EventHub`:

1. rebuilds the affected sessions' relationship snapshot from PostgreSQL,
2. closes **only** the streams whose scopes are no longer allowed (`codes.PermissionDenied` → client re-fetches a snapshot under the new rights), and
3. closes the whole connection with `1008` only if the session itself was revoked.

This lets a custody restriction (`UJ-10.S3`) take effect in under a second without logging the user out.
