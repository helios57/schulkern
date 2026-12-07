# Technical Requirements — Transport, Realtime & Frontend (`REQ-TECH-RPC`)

| ID | Prio | Requirement & Verification |
| :--- | :--- | :--- |
| `REQ-TECH-RPC-001` | MUST | **NgGoRPC v2 baseline:** all interactive RPCs and streams are defined in `.proto` (`protoc-gen-go`, `protoc-gen-go-grpc`, `ts-proto`), served by `wsgrpc/v2` on the shared `http.ServeMux` and consumed by `nggorpc` ≥ 2.0 over WebSocket ([ADR-05](../../DECISIONS.md)). |
| `REQ-TECH-RPC-002` | MUST | **Flow control:** `StreamWindowBytes 64 KiB`, `MaxSendQueueBytes`/`MaxRecvQueueBytes 4 MiB`, `WriteTimeout 30s`, `SlowConsumerResetStream`, compression off. EventHub subscribers use bounded channels (`cap 64`). A stalled client is reset and never delays others. |
| `REQ-TECH-RPC-004` | MUST | **Multi-tab:** `provideNgGoRpcMultiTab()` shares one socket per browser (Web Locks leader + `BroadcastChannel`), with failover when the leader tab closes. |
| `REQ-TECH-RPC-005` | MUST | **Lossless resume:** `resilientStream` with `lastSeenPubSeq` replays missed events in order (lag ≤ 500). A larger lag yields `SnapshotRequired` and a clean reload of the affected stores. |
| `REQ-TECH-RPC-006` | MUST | **Zoneless signals:** Angular 22 zoneless (no `zone.js`). State lives in signals, `rpcSignal()` and Signal Forms ([ADR-04](../../DECISIONS.md)). |
| `REQ-TECH-RPC-007` | MUST | **Graceful shutdown:** on `SIGTERM`/`SIGINT`, `wsgrpcSrv.Shutdown` + `httpSrv.Shutdown`, and running jobs drain within a bounded timeout. |
| `REQ-TECH-RPC-008` | MUST | **UX baseline:** no horizontal overflow at `320 px`, `>= 44 px` targets, `>= 16 px` inputs, Pointer Events, high-contrast theme, `data-e2e` selectors, WCAG 2.2 AA. Locales `de-CH`, `fr-CH`, `it-CH`, `en` ([ADR-15](../../DECISIONS.md)). |
| `REQ-TECH-RPC-009` | SHOULD | **Web Push:** VAPID + `aes128gcm` with stdlib `crypto/ecdh`, `crypto/hkdf`, `crypto/ecdsa`. Subscriptions are per device and deleted on `404/410`, logout or revocation. Payloads are PII-free. iOS requires a home-screen install ([ADR-12](../../DECISIONS.md)). |
| `REQ-TECH-RPC-010` | SHOULD | **Offline vault:** the encrypted IndexedDB cache from `REQ-TECH-SEC-007` is one reusable service (`core/offline-vault`) for bus, evacuation and excursion lists. It is always rebuildable from the server ([ADR-13](../../DECISIONS.md)). |
| `REQ-TECH-RPC-011` | SHOULD | **New-version reload:** on a changed bundle hash, the client offers a reload and keeps unsent drafts in `sessionStorage` (never health data). |
