-- 0008_auth_demo_personas: which account plays which persona of the demo seed (REQ-TECH-QA-011,
-- REQ-TECH-QA-012; UJ-13.S6). `schulkern demo-reset` fills it and finds a persona's account here
-- first, so a persona keeps its account (and its sender's feedback) when SCHULKERN_TESTERS drops a
-- tester or changes her address. The previous binary neither reads nor writes it; its reset still
-- runs, and a row goes with its account.
CREATE TABLE demo_personas (
    persona text PRIMARY KEY CHECK (persona <> ''),
    user_id uuid NOT NULL UNIQUE REFERENCES users (user_id) ON DELETE CASCADE
);

COMMENT ON TABLE demo_personas IS 'retention: NONE (a demo persona''s account; the row goes with the account)';
