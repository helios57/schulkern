-- The schema `audit` (ADR-08, REQ-TECH-SEC-006; OPERATIONS-AND-DEPLOYMENT §1): the access log of the health data. Applied as superuser by
-- `schulkern bootstrap` (version 2), never by the app's migrations. Everything belongs to schulkern_audit_owner, who never signs in; the
-- app's role may only execute append, read_for_dpo, verify_chain, export_since and prune, not settle, and has no right on a table.
--
-- An entry names who, when, what (field names, never a content), which student and what for. Entry n carries the SHA-256 of the
-- hash of entry n-1 and of its own columns, so a changed, removed or inserted entry breaks the chain at that place. The row in head
-- remembers the newest entry, so a cut end is found too, and a checkpoint remembers the last entry the retention removed.
CREATE SCHEMA audit AUTHORIZATION schulkern_audit_owner;
REVOKE ALL ON SCHEMA audit FROM PUBLIC;
SET LOCAL ROLE schulkern_audit_owner;

CREATE TABLE audit.entries (
    entry_no   bigint      PRIMARY KEY CHECK (entry_no > 0),
    at         timestamptz NOT NULL,
    -- The person, NULL for the system (retention, key rotation) and for a paired device; the role she acted in.
    actor_id   uuid,
    actor_role text        NOT NULL CHECK (actor_role ~ '^[A-Z_|]{1,200}$'),
    -- The paired device, NULL for a person's own session.
    device_id  uuid,
    action     text        NOT NULL CHECK (action IN ('CREATE', 'UPDATE', 'READ', 'DELETE', 'DENIED', 'FAILED', 'EXPORT')),
    -- The student, NULL for an entry about the log itself.
    student_id uuid,
    -- The names of the fields, never what they hold: nothing but such a name fits.
    fields     text[]      NOT NULL CHECK (array_to_string(fields, ',', '?') ~ '^[a-z_,]*$'),
    purpose    text        NOT NULL CHECK (purpose ~ '^[A-Z_]{1,40}$'),
    -- The reason a school admin gives for a single case.
    reason     text        CHECK (char_length(reason) BETWEEN 1 AND 500),
    -- The entry this one adds to: the name entered after a device opened a card.
    refers_to  bigint,
    entry_hash bytea       NOT NULL CHECK (octet_length(entry_hash) = 32)
);
COMMENT ON TABLE audit.entries IS 'retention: AUDIT_HEALTH';
CREATE INDEX entries_student_idx ON audit.entries (student_id, entry_no DESC);

CREATE TABLE audit.head (
    only_row  boolean PRIMARY KEY DEFAULT true CHECK (only_row),
    last_no   bigint  NOT NULL,
    last_hash bytea   NOT NULL,
    -- How many incidents the operator closed (settle): it stays when the entries about them are gone.
    incidents integer NOT NULL DEFAULT 0
);
COMMENT ON TABLE audit.head IS 'retention: NONE (no personal data)';
INSERT INTO audit.head (last_no, last_hash) VALUES (0, sha256('schulkern'::bytea));

CREATE TABLE audit.checkpoint (
    only_row  boolean PRIMARY KEY DEFAULT true CHECK (only_row),
    last_no   bigint  NOT NULL,
    last_hash bytea   NOT NULL
);
COMMENT ON TABLE audit.checkpoint IS 'retention: NONE (no personal data)';
INSERT INTO audit.checkpoint (last_no, last_hash) SELECT last_no, last_hash FROM audit.head;

-- What the operator has settled after an incident (settle): the entries that did not fit and the numbers that were missing, as they were found then. The
-- check passes over them as long as they stay so; found is the digest of what stood there, empty for a missing number.
CREATE TABLE audit.settled (
    entry_no bigint PRIMARY KEY,
    found    bytea  NOT NULL
);
COMMENT ON TABLE audit.settled IS 'retention: NONE (no personal data)';

-- The hash of an entry: every column as "<length in bytes>:<text>", "-" for NULL, so no two different entries have the same text.
-- Instants are microseconds since 1970, whatever the time zone of the session.
CREATE FUNCTION audit.part(value text) RETURNS text
    LANGUAGE sql IMMUTABLE SET search_path = pg_catalog, pg_temp
    AS $$ SELECT coalesce(octet_length(convert_to(value, 'UTF8')) || ':' || value, '-') $$;

CREATE FUNCTION audit.hash_of(previous bytea, e audit.entries) RETURNS bytea
    LANGUAGE sql IMMUTABLE SET search_path = pg_catalog, pg_temp
    AS $$
    SELECT sha256(previous || convert_to(
        audit.part(e.entry_no::text) || audit.part(((extract(epoch FROM e.at) * 1000000)::bigint)::text)
        || audit.part(e.actor_id::text) || audit.part(e.actor_role) || audit.part(e.device_id::text) || audit.part(e.action)
        || audit.part(e.student_id::text) || audit.part(cardinality(e.fields)::text)
        || coalesce((SELECT string_agg(audit.part(f), '' ORDER BY n) FROM unnest(e.fields) WITH ORDINALITY AS u (f, n)), '')
        || audit.part(e.purpose) || audit.part(e.reason) || audit.part(e.refers_to::text), 'UTF8'))
    $$;

-- The clock of the database. Business time comes from the app (the instants of the entries), but the two limits below must hold against the app itself:
-- how far ahead an entry may stand and what the retention may remove. The databases of the tests replace this one function, because their clock is set.
CREATE FUNCTION audit.database_time() RETURNS timestamptz
    LANGUAGE sql VOLATILE SET search_path = pg_catalog, pg_temp
    AS $$ SELECT clock_timestamp() $$;

-- append adds an entry and returns its number. The row of head is locked until the caller's transaction ends, so the entries stand
-- in the order of their commits without a gap: a caller appends last and keeps the transaction short.
CREATE FUNCTION audit.append(p_at timestamptz, p_actor uuid, p_role text, p_device uuid, p_action text, p_student uuid, p_fields text[],
                             p_purpose text, p_reason text, p_refers_to bigint) RETURNS bigint
    LANGUAGE plpgsql SECURITY DEFINER SET search_path = pg_catalog, pg_temp
    AS $$
DECLARE
    h audit.head;
    e audit.entries;
BEGIN
    IF p_at IS NULL OR p_role IS NULL OR p_action IS NULL OR p_purpose IS NULL THEN
        RAISE EXCEPTION 'audit.append: an entry needs its instant, role, action and purpose' USING ERRCODE = 'null_value_not_allowed';
    END IF;
    -- An entry from the future would lift the floor of the retention above entries that have to stay.
    IF p_at > audit.database_time() + interval '1 day' THEN
        RAISE EXCEPTION 'audit.append: the instant lies ahead of the clock of the database' USING ERRCODE = 'datetime_field_overflow';
    END IF;
    SELECT * INTO STRICT h FROM audit.head FOR UPDATE;
    e := ROW (h.last_no + 1, p_at, p_actor, p_role, p_device, p_action, p_student, coalesce(p_fields, '{}'), p_purpose, p_reason, p_refers_to, NULL);
    e.entry_hash := audit.hash_of(h.last_hash, e);
    INSERT INTO audit.entries SELECT e.*;
    UPDATE audit.head SET last_no = e.entry_no, last_hash = e.entry_hash;
    RETURN e.entry_no;
END $$;

-- read_for_dpo lists entries, newest first, below the number p_below (NULL: from the newest). The look is an entry of its own, written first
-- and not part of the answer.
CREATE FUNCTION audit.read_for_dpo(p_at timestamptz, p_reader uuid, p_students uuid[], p_actions text[], p_from timestamptz, p_to timestamptz,
                                   p_below bigint, p_limit integer) RETURNS SETOF audit.entries
    LANGUAGE plpgsql SECURITY DEFINER SET search_path = pg_catalog, pg_temp
    AS $$
DECLARE
    own bigint;
BEGIN
    IF p_reader IS NULL THEN
        RAISE EXCEPTION 'audit.read_for_dpo: the reader is missing' USING ERRCODE = 'null_value_not_allowed';
    END IF;
    own := audit.append(p_at, p_reader, 'DPO_AUDITOR', NULL, 'READ', NULL, '{access_log}', 'ACCESS_LOG', NULL, NULL);
    RETURN QUERY SELECT x.* FROM audit.entries x
        WHERE x.entry_no < least(own, coalesce(p_below, own))
          AND (p_students IS NULL OR x.student_id = ANY (p_students))
          AND (p_actions IS NULL OR x.action = ANY (p_actions))
          AND (p_from IS NULL OR x.at >= p_from) AND (p_to IS NULL OR x.at < p_to)
        ORDER BY x.entry_no DESC LIMIT least(coalesce(p_limit, 50), 200);
END $$;

-- verify_chain computes every hash again from the checkpoint on and names every entry that does not fit (changed) and the first number of every gap (missing).
-- After a break it goes on from what stands there, so later breaks are found too; at the end it compares with head. checked is how many entries fit, last_no the
-- number of the newest entry ever written with its hash, incidents how many the operator closed. STABLE: the entries and head are those of one snapshot, also while
-- others append.
-- The arrays are ends of the chain that were seen before (by a check or a backup): the number, the hash and how many incidents had been closed then. Each one since the
-- last incident must still stand in the log; the first that does not is missing: an older or another log stands there, however whole its own chain is and however
-- long it has grown. lost_incidents is how many more incidents were known. An end from before the last incident says nothing any more.
CREATE FUNCTION audit.verify_chain(p_no bigint[], p_hash bytea[], p_incidents integer[], OUT checked bigint, OUT last_no bigint, OUT last_hash bytea,
                                   OUT changed bigint[], OUT missing bigint[], OUT incidents integer, OUT lost_incidents integer)
    LANGUAGE plpgsql STABLE SECURITY DEFINER SET search_path = pg_catalog, pg_temp
    AS $$
DECLARE
    h audit.head;
    c audit.checkpoint;
    e audit.entries;
    reached_no bigint;
    reached_hash bytea;
    -- What the hash of a changed entry should be: when only that hash was changed, the next entry still fits it and is not named.
    should bytea;
    gone bigint;
BEGIN
    checked := 0; changed := '{}'; missing := '{}';
    SELECT * INTO h FROM audit.head;
    SELECT * INTO c FROM audit.checkpoint;
    reached_no := coalesce(c.last_no, 0); reached_hash := c.last_hash;
    last_no := coalesce(h.last_no, 0); incidents := coalesce(h.incidents, 0);
    FOR e IN SELECT * FROM audit.entries x WHERE x.entry_no > reached_no ORDER BY x.entry_no LOOP
        IF e.entry_no > reached_no + 1 THEN
            -- Nobody knows the hash this entry was built on; a settled gap keeps what stood behind it.
            IF NOT EXISTS (SELECT 1 FROM audit.settled s WHERE s.entry_no = reached_no + 1 AND s.found = ''::bytea) THEN
                missing := missing || (reached_no + 1);
            ELSIF NOT EXISTS (SELECT 1 FROM audit.settled s WHERE s.entry_no = e.entry_no AND s.found = audit.hash_of(e.entry_hash, e)) THEN
                changed := changed || e.entry_no;
            END IF;
            should := NULL;
        ELSIF e.entry_hash = audit.hash_of(reached_hash, e) OR e.entry_hash = audit.hash_of(should, e) THEN
            checked := checked + 1;
            should := NULL;
        ELSE
            IF NOT EXISTS (SELECT 1 FROM audit.settled s WHERE s.entry_no = e.entry_no AND s.found = audit.hash_of(e.entry_hash, e)) THEN
                changed := changed || e.entry_no;
            END IF;
            should := audit.hash_of(reached_hash, e);
        END IF;
        reached_no := e.entry_no; reached_hash := e.entry_hash;
    END LOOP;
    last_no := greatest(last_no, reached_no); last_hash := h.last_hash;
    IF h.last_no IS DISTINCT FROM reached_no OR h.last_hash IS DISTINCT FROM reached_hash THEN
        IF h.last_no > reached_no THEN
            missing := missing || (reached_no + 1);
        ELSIF NOT (least(coalesce(h.last_no, 0) + 1, greatest(reached_no, 1)) = ANY (changed)) THEN
            changed := changed || least(coalesce(h.last_no, 0) + 1, greatest(reached_no, 1));
        END IF;
    END IF;
    SELECT greatest(max(k.i) - incidents, 0) INTO lost_incidents FROM unnest(p_incidents) AS k (i);
    lost_incidents := coalesce(lost_incidents, 0);
    SELECT min(k.n) INTO gone FROM unnest(p_no, p_hash, p_incidents) AS k (n, hash, i)
        LEFT JOIN audit.entries x ON x.entry_no = k.n
        WHERE k.i >= incidents AND NOT k.n = ANY (changed) AND (k.n > verify_chain.last_no OR x.entry_hash <> k.hash);
    IF gone IS NOT NULL THEN
        missing := missing || gone;
    END IF;
END $$;

-- settle closes an incident: the superuser alone runs it, never the app. What does not fit now is remembered as it is, and an entry says which entries, who
-- closed it and why, so the check and the retention go on from there. The arrays are those of verify_chain: an older log goes on after the highest number that
-- was seen, so the loss is a gap and no number is used twice. It returns the number of that entry and the numbers of the breaks.
CREATE FUNCTION audit.settle(p_at timestamptz, p_by text, p_reason text, p_no bigint[], p_hash bytea[], p_incidents integer[], OUT settled_by bigint, OUT broken bigint[])
    LANGUAGE plpgsql SECURITY DEFINER SET search_path = pg_catalog, pg_temp
    AS $$
DECLARE
    v record;
    w record;
    e audit.entries;
BEGIN
    INSERT INTO audit.head (last_no, last_hash) SELECT 0, sha256('schulkern'::bytea) WHERE NOT EXISTS (SELECT 1 FROM audit.head);
    PERFORM 1 FROM audit.head FOR UPDATE;
    SELECT * INTO v FROM audit.verify_chain(p_no, p_hash, p_incidents);
    IF cardinality(v.changed || v.missing) = 0 AND v.lost_incidents = 0 THEN
        RAISE EXCEPTION 'audit.settle: the chain is whole' USING ERRCODE = 'object_not_in_prerequisite_state';
    END IF;
    -- Numbers are never used twice: a cut end stays a gap, and only an end that was moved back is set forward again.
    SELECT * INTO e FROM audit.entries x ORDER BY x.entry_no DESC LIMIT 1;
    UPDATE audit.head h SET last_no = e.entry_no, last_hash = e.entry_hash WHERE h.last_no <= e.entry_no;
    UPDATE audit.head h SET last_no = greatest(h.last_no, (SELECT max(k.n) FROM unnest(p_no) AS k (n))),
        incidents = greatest(h.incidents, (SELECT max(k.i) FROM unnest(p_incidents) AS k (i)));
    SELECT * INTO w FROM audit.verify_chain(NULL, NULL, NULL); -- with the gap behind the end that was moved
    broken := ARRAY(SELECT DISTINCT u.n FROM unnest(v.changed || v.missing || w.changed || w.missing) AS u (n) ORDER BY u.n);
    UPDATE audit.head h SET incidents = h.incidents + 1;
    settled_by := audit.append(p_at, NULL, 'OPERATOR', NULL, 'UPDATE', NULL, '{access_log}', 'CHAIN_SETTLED',
        left(array_to_string(broken[1:20], ', ') || CASE WHEN cardinality(broken) > 20 THEN ', …' ELSE '' END || ': ' || p_by || ': ' || p_reason, 500), NULL);
    -- The entry behind a gap is remembered too: its hash cannot be computed any more.
    INSERT INTO audit.settled (entry_no, found)
        SELECT b.n, coalesce((SELECT audit.hash_of(x.entry_hash, x) FROM audit.entries x WHERE x.entry_no = b.n), ''::bytea)
        FROM (SELECT u.n FROM unnest(broken) AS u (n)
              UNION SELECT (SELECT min(x.entry_no) FROM audit.entries x WHERE x.entry_no > m.n) FROM unnest(v.missing || w.missing) AS m (n)) AS b (n)
        WHERE b.n IS NOT NULL
        ON CONFLICT (entry_no) DO UPDATE SET found = EXCLUDED.found;
END $$;

-- export_since returns the log as lines of JSON for the backup: first where it starts (the checkpoint) and ends (head), then the entries after
-- p_after in their order. Hashes are hex, instants microseconds since 1970.
CREATE FUNCTION audit.export_since(p_after bigint) RETURNS SETOF text
    LANGUAGE sql STABLE SECURITY DEFINER SET search_path = pg_catalog, pg_temp
    AS $$
    SELECT x.line FROM (
        SELECT 0::bigint AS n, json_build_object('checkpoint_no', c.last_no, 'checkpoint_hash', encode(c.last_hash, 'hex'),
            'head_no', h.last_no, 'head_hash', encode(h.last_hash, 'hex'), 'incidents', h.incidents,
            'settled', (SELECT coalesce(json_object_agg(s.entry_no, encode(s.found, 'hex')), '{}') FROM audit.settled s))::text AS line FROM audit.head h, audit.checkpoint c
        UNION ALL
        SELECT e.entry_no, json_build_object('entry_no', e.entry_no, 'at', (extract(epoch FROM e.at) * 1000000)::bigint, 'actor_id', e.actor_id,
            'actor_role', e.actor_role, 'device_id', e.device_id, 'action', e.action, 'student_id', e.student_id, 'fields', to_json(e.fields),
            'purpose', e.purpose, 'reason', e.reason, 'refers_to', e.refers_to, 'entry_hash', encode(e.entry_hash, 'hex'))::text
        FROM audit.entries e WHERE e.entry_no > coalesce(p_after, 0)) x ORDER BY x.n
    $$;

-- prune removes the oldest entries from before p_before, never one of the last year by the clock of the database or before the newest entry (kept at
-- least one year, REQ-TECH-SEC-006): the caller cannot move that floor. It leaves the checkpoint and writes an entry of its own. It returns how many it removed.
CREATE FUNCTION audit.prune(p_at timestamptz, p_before timestamptz) RETURNS bigint
    LANGUAGE plpgsql SECURITY DEFINER SET search_path = pg_catalog, pg_temp
    AS $$
DECLARE
    before timestamptz;
    first_kept bigint;
    removed bigint;
BEGIN
    PERFORM 1 FROM audit.head FOR UPDATE;
    SELECT least(p_before, max(x.at) - interval '1 year', audit.database_time() - interval '1 year') INTO before FROM audit.entries x;
    SELECT coalesce(min(x.entry_no) FILTER (WHERE x.at >= before), 0) INTO first_kept FROM audit.entries x;
    IF before IS NULL OR first_kept = 0 THEN
        RETURN 0;
    END IF;
    UPDATE audit.checkpoint SET last_no = x.entry_no, last_hash = x.entry_hash FROM audit.entries x
        WHERE x.entry_no = (SELECT max(y.entry_no) FROM audit.entries y WHERE y.entry_no < first_kept); -- the number before may be a settled gap
    DELETE FROM audit.entries x WHERE x.entry_no < first_kept;
    GET DIAGNOSTICS removed = ROW_COUNT;
    IF removed > 0 THEN
        PERFORM audit.append(p_at, NULL, 'SYSTEM', NULL, 'DELETE', NULL, '{access_log}', 'RETENTION', NULL, NULL);
    END IF;
    RETURN removed;
END $$;

REVOKE ALL ON ALL TABLES IN SCHEMA audit FROM PUBLIC;
REVOKE ALL ON ALL FUNCTIONS IN SCHEMA audit FROM PUBLIC;
GRANT USAGE ON SCHEMA audit TO schulkern_app;
GRANT EXECUTE ON FUNCTION audit.append, audit.read_for_dpo, audit.verify_chain, audit.export_since, audit.prune TO schulkern_app;
RESET ROLE;
