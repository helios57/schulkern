# Technical Requirements — Transport, Realtime & Frontend (`REQ-TECH-RPC`)

| ID | Prio | Requirement & Verification |
| :--- | :--- | :--- |
| `REQ-TECH-RPC-001` | MUST | **NgGoRPC v2 baseline:** all RPCs and streams in `.proto` (`protoc-gen-go`, `protoc-gen-go-grpc`, `ts-proto`), served by `wsgrpc/v2` on the shared `http.ServeMux`, consumed by `nggorpc` ≥ 2 over WebSocket; only enabled features register services ([ADR-05](../../DECISIONS.md)). |
| `REQ-TECH-RPC-002` | MUST | **Flow control:** `StreamWindowBytes 64 KiB`, `MaxSendQueueBytes`/`MaxRecvQueueBytes 4 MiB`, `WriteTimeout 30s`, `SlowConsumerResetStream`, compression off; EventHub channels `cap 64`. A stalled client is reset and never delays others. |
| `REQ-TECH-RPC-004` | MUST | **Multi-tab:** `provideNgGoRpcMultiTab()` shares one socket per browser (Web Locks + `BroadcastChannel`) with leader failover. |
| `REQ-TECH-RPC-005` | MUST | **Lossless resume:** `resilientStream` with `lastSeenPubSeq` replays missed events in order (lag ≤ 500); beyond that `SnapshotRequired` reloads the affected stores. |
| `REQ-TECH-RPC-006` | MUST | **Zoneless signals:** Angular 22 without `zone.js`; state in signals, `rpcSignal()` and Signal Forms ([ADR-04](../../DECISIONS.md)). |
| `REQ-TECH-RPC-007` | MUST | **Graceful shutdown:** `SIGTERM`/`SIGINT` → `wsgrpcSrv.Shutdown` + `httpSrv.Shutdown`; running jobs drain within a bounded timeout. |
| `REQ-TECH-RPC-008` | MUST | **UX baseline:** no overflow at `320 px`, `>= 44 px` targets, `>= 16 px` inputs, Pointer Events, high-contrast theme, `data-e2e` selectors, WCAG 2.2 AA; locales `de-CH`, `fr-CH`, `it-CH`, `en` ([ADR-15](../../DECISIONS.md)). |
| `REQ-TECH-RPC-009` | SHOULD | **Web Push:** VAPID + `aes128gcm` with stdlib `crypto/ecdh`, `crypto/hkdf`, `crypto/ecdsa`; per-device subscriptions deleted on `404/410`, logout or revocation; PII-free payloads; iOS needs a home-screen install ([ADR-12](../../DECISIONS.md)). |
| `REQ-TECH-RPC-010` | SHOULD | **Offline vault:** the encrypted IndexedDB cache of `REQ-TECH-SEC-007` as one core service for bus, evacuation and excursion lists, always rebuildable from the server ([ADR-13](../../DECISIONS.md)). |
| `REQ-TECH-RPC-011` | SHOULD | **New-version reload:** on a new bundle hash the client offers a reload and keeps unsent drafts in `sessionStorage` (never health data). |
