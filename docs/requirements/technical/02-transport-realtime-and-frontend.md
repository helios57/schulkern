# Technical Requirements: Real-Time Transport (`NgGoRPC v2.0.0`) & Zoneless Frontend

Each requirement carries a unique identifier (`REQ-TECH-RPC-*`).

---

| ID | Priority | Technical Requirement & Verification Criteria |
| :--- | :--- | :--- |
| `REQ-TECH-RPC-001` | MUST | **`NgGoRPC v2.0.0` Contract & Transport Baseline:** All interactive RPCs and live streams MUST be defined in `.proto` contracts compiled with `protoc-gen-go`, `protoc-gen-go-grpc`, and `ts-proto`, served by `github.com/helios57/NgGoRPC/wsgrpc/v2` (`srv.HandleWebSocket` mounted on the shared `http.ServeMux`) and consumed by `nggorpc@2.0.0`. |
| `REQ-TECH-RPC-002` | MUST | **Two-Layer Flow Control & Slow-Consumer Isolation:** Server options MUST enforce per-stream `WINDOW_UPDATE` flow control (`StreamWindowBytes: 64 KiB`), byte-bounded connection queues (`MaxSendQueueBytes: 4 MiB`, `MaxRecvQueueBytes: 4 MiB`), `WriteTimeout: 30s`, `SlowConsumerPolicy: wsgrpc.SlowConsumerResetStream`, and `EnableCompression: false`. In-memory `EventHub` fan-out MUST use non-blocking bounded per-subscriber channels (`cap = 64`) so one stalled client never delays other subscribers. |
| `REQ-TECH-RPC-003` | MUST | **Opt-In HTTP/3 WebTransport with 2s WS Fallback:** When configured on UDP `:443`, `wsgrpc/v2/webtransport` and `provideNgGoRpc({ webTransport: true })` MUST advertise HTTP/3 WebTransport for resilient Wi-Fi/cellular roaming while automatically falling back to WebSocket within 2 seconds whenever UDP is blocked. |
| `REQ-TECH-RPC-004` | MUST | **Multi-Tab Socket Sharing (`nggorpc/multi-tab`):** The Angular app MUST use `provideNgGoRpcMultiTab()` so multiple open browser tabs share a single leader WebSocket/WebTransport connection via Web Locks leader election and `BroadcastChannel`, automatically failing over if the leader tab closes. |
| `REQ-TECH-RPC-005` | MUST | **Lossless Reconnect Resumption (`resilientStream`):** Live event subscriptions MUST use `transport.resilientStream()` passing `{ lastSeenPubSeq }`. On reconnect or graceful server restart (`RST_STREAM UNAVAILABLE`), missed authorized events (`<= 500` lag) replay in exact order; larger gaps emit `SnapshotRequired` to trigger clean unary state refresh. |
| `REQ-TECH-RPC-006` | MUST | **100% Zoneless Signal Reactivity:** Angular 22 MUST run completely zoneless (`provideZonelessChangeDetection()`, zero `zone.js` polyfill). All RPC states and streams bind to templates exclusively through Angular Signals (`signal`, `computed`, Signal Forms, `rpcSignal()`, `injectConnection()`). |
| `REQ-TECH-RPC-007` | MUST | **Coordinated Graceful Shutdown:** On `SIGTERM`/`SIGINT`, the server MUST execute `wsgrpcSrv.Shutdown(ctx)` (HTTP 503 pre-auth, `RST_STREAM UNAVAILABLE`, socket close `1001`) alongside `httpSrv.Shutdown(ctx)` and drain running background jobs cleanly within a bounded timeout. |
