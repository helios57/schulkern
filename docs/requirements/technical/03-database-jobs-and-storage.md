# Technical Requirements — Database, Jobs & Storage (`REQ-TECH-DB`)

| ID | Prio | Requirement & Verification |
| :--- | :--- | :--- |
| `REQ-TECH-DB-001` | MUST | **Temporal keys:** half-open `daterange` with `WITHOUT OVERLAPS` keys (`btree_gist`), and `PERIOD` FKs to `student_enrollments` (`NO ACTION`, `DEFERRABLE INITIALLY DEFERRED`; the referenced key itself is not deferrable). Withdrawal truncates child periods, then the enrollment, in one transaction ([ADR-06](../../DECISIONS.md)). |
| `REQ-TECH-DB-002` | MUST | **Schema invariants:** `halfdays_mask bit(10) NOT NULL CHECK (bit_count(halfdays_mask) >= 5 OR override_reason IS NOT NULL)`. Prerequisite cycles are rejected via `WITH RECURSIVE … CYCLE`. Bookings use `EXCLUDE USING gist (…) WHERE (status = 'CONFIRMED')` per teacher slot. |
| `REQ-TECH-DB-003` | MUST | **Commit-ordered outbox:** each mutating transaction inserts `domain_events` (`published_seq NULL`) + `pg_notify`. A single-leader relay (`pg_try_advisory_lock`, `FOR UPDATE SKIP LOCKED`) stamps `published_seq = nextval('domain_events_pub_seq')`. Clients never read by `IDENTITY` order. |
| `REQ-TECH-DB-004` | MUST | **Job queue:** `background_jobs` + `FOR UPDATE SKIP LOCKED` + `LISTEN/NOTIFY`, with idempotency keys, exponential backoff and a dead-letter state (~100 lines, no library). |
| `REQ-TECH-DB-006` | MUST | **Blob store:** content-addressed files under one directory (opened via `os.Root`), with SHA-256 verified on read. Finalized vouchers are immutable. |
| `REQ-TECH-DB-007` | MUST | **Idempotency & mail tracking:** `processed_commands (idempotency_key)` deduplicates commands in the same transaction. `email_delivery_status` records delivery and bounces (no bodies, no tokens). `@example.ch` / `@demo.schulkern.test` are never sent. |
| `REQ-TECH-DB-008` | MUST | **Retention job:** every personal-data table has a retention category (`retention_policies`). The nightly job deletes or anonymises in batches, removes orphaned blobs and writes a report. Deleted data leaves the backups by rotation (≤ 35 days). |
| `REQ-TECH-DB-009` | MUST | **Compatible migrations:** each schema works with the previous binary (add now, drop next release). `lock_timeout = '2s'`, and large indexes use `CONCURRENTLY`. |
| `REQ-TECH-DB-010` | MUST | **Admin audit table:** `admin_audit_log` is `INSERT`-only for the app role and written in the same transaction as the change (actor, role, action, entity, before/after, reason). It never contains health data. |
