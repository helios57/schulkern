-- 0009_infra_demo_limits: the limits of the public demo instance (REQ-TECH-QA-011, REQ-TECH-QA-012;
-- UJ-13.S5, S6, S9, S11). Every timestamp is an instant from clock.Clock passed as a parameter
-- (REQ-TECH-SYS-007).

-- A feedback item remembers whether an anonymous demo visitor sent it (a session of method DEMO):
-- the export lists those items apart as untrusted, the visitor's list shows only the items of her
-- own session (visitors share a persona's account), and demo-reset deletes them after 7 days. The
-- previous binary neither reads nor writes the columns; its items are not from_demo.
ALTER TABLE feedback_items ADD COLUMN from_demo boolean NOT NULL DEFAULT false;
-- The DEMO session that sent the item; no reference, the session ends long before the item goes.
ALTER TABLE feedback_items ADD COLUMN demo_session_id uuid;
ALTER TABLE feedback_items ADD CONSTRAINT feedback_items_demo_session_check CHECK (from_demo OR demo_session_id IS NULL);
CREATE INDEX feedback_items_demo_session_idx ON feedback_items (demo_session_id, number DESC) WHERE demo_session_id IS NOT NULL;

-- A demo sign-in keeps at most 200 DEMO sessions, the newest; this index finds the oldest.
CREATE INDEX auth_sessions_demo_idx ON auth_sessions (created_at DESC, session_id DESC) WHERE method = 'DEMO';
