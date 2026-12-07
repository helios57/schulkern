# Technical Requirements — Database, Jobs & Storage (`REQ-TECH-DB`)

| ID | Prio | Requirement & Verification |
| :--- | :--- | :--- |
| `REQ-TECH-DB-001` | MUST | **Temporal keys:** half-open `daterange` with `WITHOUT OVERLAPS` (`btree_gist`); `PERIOD` FKs to `student_enrollments` (`NO ACTION DEFERRABLE INITIALLY DEFERRED`; the referenced key is not deferrable). Withdrawal truncates child periods, then the enrollment, in one transaction ([ADR-06](../../DECISIONS.md)). |
| `REQ-TECH-DB-002` | MUST | **Schema invariants:** `halfdays_mask bit(10) NOT NULL CHECK (bit_count(halfdays_mask) >= 5 OR override_reason IS NOT NULL)`; prerequisite cycles rejected via `WITH RECURSIVE … CYCLE`; `EXCLUDE USING gist (…) WHERE (status = 'CONFIRMED')` per teacher slot. |
| `REQ-TECH-DB-003` | MUST | **Commit-ordered outbox:** each mutating transaction inserts `domain_events` (`published_seq NULL`) + `pg_notify`; a single-leader relay (`pg_try_advisory_lock`, `FOR UPDATE SKIP LOCKED`) stamps `published_seq`. Never read by `IDENTITY` order. |
| `REQ-TECH-DB-004` | MUST | **Job queue:** `background_jobs` + `FOR UPDATE SKIP LOCKED` + `LISTEN/NOTIFY`, idempotency keys, exponential backoff, dead-letter state (~100 lines, no library); disabled features' jobs never start. |
| `REQ-TECH-DB-006` | MUST | **Blob store:** content-addressed files under one directory (`os.Root`), SHA-256 verified on read; finalized vouchers immutable. |
| `REQ-TECH-DB-007` | MUST | **Idempotency & mail tracking:** `processed_commands (idempotency_key)` in the same transaction; `email_delivery_status` records delivery and bounces (no bodies, no tokens); `@example.ch`/`@demo.schulkern.test` are never sent. |
| `REQ-TECH-DB-008` | MUST | **Retention job:** every personal-data table has a category in `retention_policies`; the nightly job deletes or anonymises in batches, removes orphaned blobs and reports. Backups age out by rotation (≤ 35 days). |
| `REQ-TECH-DB-009` | MUST | **Compatible migrations:** each schema works with the previous binary (add now, drop next release); `lock_timeout = '2s'`, large indexes `CONCURRENTLY`. |
| `REQ-TECH-DB-010` | MUST | **Admin audit table:** `admin_audit_log` is `INSERT`-only for the app role, written in the same transaction (actor, role, action, entity, before/after, reason); never health data. |
