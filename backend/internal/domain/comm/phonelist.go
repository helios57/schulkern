package comm

import (
	"cmp"
	"context"
	"errors"
	"maps"
	"slices"
	"time"

	"github.com/jackc/pgx/v5"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"github.com/helios57/schulkern/backend/internal/clock"
	"github.com/helios57/schulkern/backend/internal/core/attending"
	"github.com/helios57/schulkern/backend/internal/core/audit"
	"github.com/helios57/schulkern/backend/internal/core/authz"
	"github.com/helios57/schulkern/backend/internal/core/events"
	"github.com/helios57/schulkern/backend/internal/core/jobs"
	"github.com/helios57/schulkern/backend/internal/core/notify"
	"github.com/helios57/schulkern/backend/internal/core/people"
	"github.com/helios57/schulkern/backend/internal/core/session"
	commv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/comm/v1"
)

// phoneText is the version of the text a guardian agrees to (comm.phones.agree in the dictionaries): what the list shows, who reads it and that she can
// withdraw. When the text comes to mean something else it goes up, and everybody is asked again.
const phoneText = 2

// MaxPhoneLabel is the longest label, in characters.
const MaxPhoneLabel = 30

// maxConfirmed is the most entries one confirmation names: more than a family can have.
const maxConfirmed = 100

// keepsNumbers tells for which of the children the person may enter and withdraw numbers, and whether she does it as the office: a guardian with custody and
// not for information only; the office for every child but those it reads about only as a guardian. Nobody for a child a pickup restriction keeps from her.
func keepsNumbers(ctx context.Context, db querier, p session.Principal, today time.Time, students []string) (may, asOffice map[string]bool, err error) {
	may, asOffice = map[string]bool{}, map[string]bool{}
	banned, err := people.RestrictedFor(ctx, db, people.Days{From: today}, p.UserID)
	if err != nil {
		return nil, nil, err
	}
	rows, err := db.Query(ctx, `
		SELECT sg.student_id::text, sg.custody AND NOT sg.info_only FROM student_guardians sg JOIN guardians g USING (guardian_id)
		WHERE g.user_id = $1::uuid AND sg.valid_period @> $2::date AND sg.student_id = ANY($3::uuid[])`, p.UserID, iso(today), students)
	if err != nil {
		return nil, nil, err
	}
	linked := map[string]bool{}
	var id string
	var custody bool
	if _, err := pgx.ForEachRow(rows, []any{&id, &custody}, func() error {
		linked[id] = true
		may[id] = custody && !banned[id] && p.Roles.Has(authz.RoleGuardian)
		return nil
	}); err != nil {
		return nil, nil, err
	}
	for _, id := range students {
		if isOffice(p) && !linked[id] && !banned[id] {
			may[id], asOffice[id] = true, true
		}
	}
	return may, asOffice, nil
}

// SavePhoneEntry releases a number or changes an entry. The answer is empty: an answer is kept for a retry (processed_commands), and a number is not.
func (s PhoneListService) SavePhoneEntry(ctx context.Context, req *commv1.SavePhoneEntryRequest) (*commv1.SavePhoneEntryResponse, error) {
	out := &commv1.SavePhoneEntryResponse{}
	return out, s.command(ctx, req.GetIdempotencyKey(), "SavePhoneEntry", out, func(tx pgx.Tx, p session.Principal, now time.Time) error {
		return s.enter(ctx, tx, p, now, req)
	})
}

// enter releases a number or changes an entry in the name of p.
func (s PhoneListService) enter(ctx context.Context, tx pgx.Tx, p session.Principal, now time.Time, req *commv1.SavePhoneEntryRequest) error {
	student := req.GetStudentId()
	switch {
	case !isUUID(student):
		return invalid("student_id")
	case req.GetEntryId() != "" && !isUUID(req.GetEntryId()):
		return invalid("entry_id")
	}
	office, err := s.holdPupil(ctx, tx, p, now, student)
	if err != nil {
		return err
	}
	e := phoneEntry{student: student, label: line(req.GetLabel())}
	if e.label == "" || tooLong(e.label, MaxPhoneLabel) {
		return invalid("label")
	}
	var ok bool
	if e.number, ok = people.NormalizePhone(req.GetNumber()); !ok {
		return invalid("number")
	}
	// The school that changes its lists at this moment ends this entry too, or she is refused.
	r, err := readRules(ctx, tx, " FOR SHARE")
	if err != nil {
		return err
	}
	switch {
	case !r.phoneList:
		return refused("not_offered")
	case req.GetTextVersion() != phoneText || req.GetPer() != phonePers[r.phonePer]:
		return errStale() // she read another text than the one that holds now
	}
	all, err := phoneEntries(ctx, tx, dayOf(now), []string{student})
	if err != nil {
		return err
	}
	there := all[student]
	var was phoneEntry
	if req.GetEntryId() != "" {
		at := slices.IndexFunc(there, func(x phoneEntry) bool { return x.id == req.GetEntryId() })
		switch {
		case at < 0:
			return missing("entry")
		case there[at].version != req.GetVersion():
			return errStale()
		}
		was = there[at]
	}
	if was.number == e.number {
		// Another label does not make it somebody else's number.
		e.owner, e.numberBy = was.owner, was.numberBy
	} else {
		if !office {
			e.numberBy = p.UserID
		}
		if err := tx.QueryRow(ctx, `
				SELECT coalesce((SELECT ph.guardian_id::text FROM guardian_phones ph JOIN student_guardians sg USING (guardian_id)
				WHERE ph.number = $1 AND sg.student_id = $2::uuid AND sg.valid_period @> $3::date ORDER BY ph.guardian_id LIMIT 1), '')`,
			e.number, student, iso(dayOf(now))).Scan(&e.owner); err != nil {
			return err
		}
	}
	hides, err := phoneBans(ctx, tx, dayOf(now), []string{student})
	if err != nil {
		return err
	}
	if hides(e) || was.hidden && was.number == e.number {
		return refused("restricted")
	}
	if slices.ContainsFunc(there, func(x phoneEntry) bool { return x.number == e.number && x.id != req.GetEntryId() }) {
		return status.Error(codes.AlreadyExists, "number")
	}
	action, what := "RELEASED", entryNew
	if req.GetEntryId() == "" {
		if len(there) >= r.phoneMost {
			return refused("full")
		}
		err = tx.QueryRow(ctx, `
				INSERT INTO phone_entries (student_id, label, number, owner_id, number_by, text_version, by_office, released_by, released_at)
				VALUES ($1::uuid, $2, $3, NULLIF($4, '')::uuid, NULLIF($5, '')::uuid, $6, $7, $8::uuid, $9) RETURNING entry_id::text`,
			student, e.label, e.number, e.owner, e.numberBy, phoneText, office, p.UserID, now).Scan(&e.id)
	} else {
		action, what, e.id = "CHANGED", entryChanged, was.id
		if was.label == e.label && was.number == e.number {
			return nil
		}
		_, err = tx.Exec(ctx, `
				WITH unread AS (DELETE FROM phone_entry_seen WHERE entry_id = $1::uuid)
				UPDATE phone_entries SET label = $2, number = $3, owner_id = NULLIF($4, '')::uuid, number_by = NULLIF($5, '')::uuid, text_version = $6, by_office = $7,
				       released_by = $8::uuid, released_at = $9, row_version = row_version + 1 WHERE entry_id = $1::uuid`,
			e.id, e.label, e.number, e.owner, e.numberBy, phoneText, office, p.UserID, now)
	}
	if err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `INSERT INTO phone_entry_log (entry_id, student_id, action, done_at, done_by) VALUES ($1::uuid, $2::uuid, $3, $4, $5::uuid)`,
		e.id, student, action, now, p.UserID); err != nil {
		return err
	}
	if err := tellPhones(ctx, tx, now, p.UserID, what, []string{student}); err != nil {
		return err
	}
	return phonesLater(ctx, tx, now)
}

// holdPupil holds the child, so two people who enter a number at once follow each other, and returns whether the caller decides as the office;
// PERMISSION_DENIED for a child she does not decide for or who is not at the school.
func (s PhoneListService) holdPupil(ctx context.Context, tx pgx.Tx, p session.Principal, now time.Time, student string) (office bool, err error) {
	if err := people.LockStudents(ctx, tx, []string{student}); err != nil {
		return false, err
	}
	// Her rights stay until this commits: whoever changes them holds the same row before the entries are looked at (PeopleChanged). The student comes first
	// in every change that locks both.
	if _, err := tx.Exec(ctx, `SELECT 1 FROM guardians WHERE user_id = $1::uuid FOR SHARE`, p.UserID); err != nil {
		return false, err
	}
	may, asOffice, err := keepsNumbers(ctx, tx, p, dayOf(now), []string{student})
	if err != nil {
		return false, err
	}
	here, _, err := attending.At(ctx, tx, dayOf(now), student)
	if err != nil {
		return false, err
	}
	if _, there := here[student]; !there || !may[student] {
		return false, denied("student")
	}
	return asOffice[student], nil
}

// RemovePhoneEntry withdraws an entry.
func (s PhoneListService) RemovePhoneEntry(ctx context.Context, req *commv1.RemovePhoneEntryRequest) (*commv1.RemovePhoneEntryResponse, error) {
	out := &commv1.RemovePhoneEntryResponse{}
	return out, s.command(ctx, req.GetIdempotencyKey(), "RemovePhoneEntry", out, func(tx pgx.Tx, p session.Principal, now time.Time) error {
		return s.withdraw(ctx, tx, p, now, req)
	})
}

// withdraw ends an entry in the name of p.
func (s PhoneListService) withdraw(ctx context.Context, tx pgx.Tx, p session.Principal, now time.Time, req *commv1.RemovePhoneEntryRequest) error {
	if !isUUID(req.GetEntryId()) {
		return invalid("entry_id")
	}
	var student string
	err := tx.QueryRow(ctx, `SELECT student_id::text FROM phone_entries WHERE entry_id = $1::uuid`, req.GetEntryId()).Scan(&student)
	if errors.Is(err, pgx.ErrNoRows) {
		return missing("entry")
	}
	if err != nil {
		return err
	}
	if _, err := s.holdPupil(ctx, tx, p, now, student); err != nil {
		return err
	}
	n, err := endEntries(ctx, tx, now, "WITHDRAWN", p.UserID, `entry_id = $4::uuid`, req.GetEntryId())
	if err != nil || n == 0 {
		return cmp.Or(err, missing("entry")) // somebody else withdrew it meanwhile
	}
	return tellPhones(ctx, tx, now, p.UserID, entryGone, []string{student})
}

// ConfirmPhoneEntries keeps that the caller has read what the office entered for her children: the entries she names, as they were when she read them. One
// that was changed or added meanwhile stays new.
func (s PhoneListService) ConfirmPhoneEntries(ctx context.Context, req *commv1.ConfirmPhoneEntriesRequest) (*commv1.ConfirmPhoneEntriesResponse, error) {
	out := &commv1.ConfirmPhoneEntriesResponse{}
	return out, s.command(ctx, req.GetIdempotencyKey(), "ConfirmPhoneEntries", out, func(tx pgx.Tx, p session.Principal, now time.Time) error {
		if len(req.GetEntries()) > maxConfirmed {
			return invalid("entries")
		}
		ids, versions := make([]string, 0, len(req.GetEntries())), make([]int64, 0, len(req.GetEntries()))
		for _, e := range req.GetEntries() {
			if !isUUID(e.GetId()) {
				return invalid("entries")
			}
			ids, versions = append(ids, e.GetId()), append(versions, e.GetVersion())
		}
		// FOR SHARE: a change of the entry at this moment is waited for, and then this is no longer the version she read.
		if _, err := tx.Exec(ctx, `
			WITH read AS (SELECT e.entry_id FROM phone_entries e JOIN unnest($3::uuid[], $4::bigint[]) AS x (id, version) ON x.id = e.entry_id AND x.version = e.row_version
			              WHERE e.by_office AND EXISTS (SELECT 1 FROM student_guardians sg JOIN guardians g USING (guardian_id)
			                    WHERE sg.student_id = e.student_id AND g.user_id = $1::uuid AND sg.valid_period @> $2::date)
			              ORDER BY e.entry_id FOR SHARE OF e)
			INSERT INTO phone_entry_seen (entry_id, user_id) SELECT entry_id, $1::uuid FROM read ON CONFLICT DO NOTHING`,
			p.UserID, iso(dayOf(now)), ids, versions); err != nil {
			return err
		}
		return announce(ctx, tx, now, audit.SchoolID, &commv1.PhoneListChanged{}, []string{p.UserID})
	})
}

// endEntries deletes the entries for which the condition holds (its arguments begin with $4) and keeps that they ended, without a label and a number.
func endEntries(ctx context.Context, tx pgx.Tx, now time.Time, action, by, where string, args ...any) (int64, error) {
	tag, err := tx.Exec(ctx, `WITH gone AS (DELETE FROM phone_entries WHERE `+where+` RETURNING entry_id, student_id)
		INSERT INTO phone_entry_log (entry_id, student_id, action, done_at, done_by)
		SELECT entry_id, student_id, $1::text, $2::timestamptz, NULLIF($3::text, '')::uuid FROM gone`, append([]any{action, now, by}, args...)...)
	return tag.RowsAffected(), err
}

// The notice of an entry says what happened to it (Params.Before). It names the child and never the label or the number.
const (
	KindPhoneEntry = "comm.phone_entry"
	entryNew       = "new"
	entryChanged   = "changed"
	entryGone      = "gone"
	entryStopped   = "stopped" // the school changed whom its lists are for, or stopped them
)

// tellPhones tells the guardians who decide for the children, but whoever did it, and lets the open lists follow.
func tellPhones(ctx context.Context, tx pgx.Tx, now time.Time, actor, what string, students []string) error {
	rows, err := tx.Query(ctx, `
		SELECT DISTINCT g.user_id::text, sg.student_id::text FROM student_guardians sg JOIN guardians g USING (guardian_id)
		WHERE sg.student_id = ANY($1::uuid[]) AND sg.valid_period @> $2::date AND sg.custody AND NOT sg.info_only AND g.user_id::text <> $3
		  AND NOT pickup_restricted(sg.student_id, g.user_id, daterange($2::date, NULL)) ORDER BY 2, 1`, students, iso(dayOf(now)), actor)
	if err != nil {
		return err
	}
	to, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (x recipient, err error) { return x, r.Scan(&x.user, &x.student) })
	if err != nil {
		return err
	}
	if err := send(ctx, tx, now, actor, KindPhoneEntry, audit.SchoolID, notify.Params{Before: what}, to); err != nil {
		return err
	}
	return phoneListLive(ctx, tx, now)
}

// stopPhones ends every entry, because the school offers no list any more or one for other readers: whoever agreed is asked again.
func stopPhones(ctx context.Context, tx pgx.Tx, now time.Time, by string) error {
	students, err := column(ctx, tx, `SELECT DISTINCT student_id::text FROM phone_entries ORDER BY 1`)
	if err != nil {
		return err
	}
	if _, err := endEntries(ctx, tx, now, "ENDED", by, `true`); err != nil {
		return err
	}
	return tellPhones(ctx, tx, now, by, entryStopped, students)
}

// noCustody is the condition on phone_entries for one of a guardian who does not decide for the child any more on the day $4.
const noCustody = `number_by IS NOT NULL AND NOT EXISTS (SELECT 1 FROM student_guardians sg JOIN guardians g USING (guardian_id)
	WHERE g.user_id = phone_entries.number_by AND sg.student_id = phone_entries.student_id AND sg.valid_period @> $4::date AND sg.custody AND NOT sg.info_only)`

// PhonesChanged does nothing: the numbers of the list are kept apart from the contact data (people.ContactObserver).
func (s *Service) PhonesChanged(context.Context, pgx.Tx, time.Time, string) error { return nil }

// PeopleChanged deletes the entries of a child who left and those a guardian released who does not decide for the child any more, and lets the open
// lists follow the class, the level and the rights (people.ContactObserver). The consents of comm follow them too.
func (s *Service) PeopleChanged(ctx context.Context, tx pgx.Tx, now time.Time, ids ...string) error {
	// The rows of the guardians concerned, as every decision about a consent holds them: what one does at this moment is seen here, or she is refused.
	if _, err := tx.Exec(ctx, `
		SELECT 1 FROM guardians WHERE guardian_id = ANY($1::uuid[]) OR user_id = ANY($1::uuid[]) OR guardian_id IN (SELECT guardian_id FROM student_guardians WHERE student_id = ANY($1::uuid[]))
		ORDER BY guardian_id FOR NO KEY UPDATE`, ids); err != nil {
		return err
	}
	if err := s.consentsFollow(ctx, tx, now, ids); err != nil {
		return err
	}
	if err := s.readersFollow(ctx, tx, now, ids); err != nil {
		return err
	}
	if err := endPhonesOfNobody(ctx, tx, now); err != nil {
		return err
	}
	return phoneListLive(ctx, tx, now)
}

// endPhonesOfNobody deletes the entries of the children who left and of the guardians who do not decide any more. Who has left is
// for attending.At to say: what is deleted here cannot be brought back.
func endPhonesOfNobody(ctx context.Context, tx pgx.Tx, now time.Time) error {
	_, left, err := attending.At(ctx, tx, dayOf(now))
	if err != nil {
		return err
	}
	if _, err := endEntries(ctx, tx, now, "ENDED", "", `student_id = ANY($4::uuid[])`, slices.Collect(maps.Keys(left))); err != nil {
		return err
	}
	_, err = endEntries(ctx, tx, now, "ENDED", "", noCustody, iso(dayOf(now)))
	return err
}

// JobPhones looks at the entries every morning while there are any.
const JobPhones = "comm.phones"

func phonesLater(ctx context.Context, tx pgx.Tx, now time.Time) error {
	z := now.In(clock.Zurich)
	next := time.Date(z.Year(), z.Month(), z.Day()+1, followHour, 0, 0, 0, clock.Zurich)
	return jobs.Enqueue(ctx, tx, now, jobs.New{Feature: Name, Kind: JobPhones, RunAt: next, IdempotencyKey: JobPhones + ":" + iso(dayOf(next))})
}

// phonesJob deletes the entries of the children whose last day has passed and of the guardians whose right has ended, and forgets who released what a
// year after the entry has gone. What is left of the list of a class (0233) ends: the readers of this list are others, so nobody agreed to it.
func (s *Service) phonesJob(ctx context.Context, _ jobs.Job) error {
	err := pgx.BeginFunc(ctx, s.Pool, func(tx pgx.Tx) error {
		now := s.Clock.Now()
		if err := endPhonesOfNobody(ctx, tx, now); err != nil {
			return err
		}
		today := dayOf(now)
		if _, err := tx.Exec(ctx, `DELETE FROM phone_entry_log l WHERE NOT EXISTS (SELECT 1 FROM phone_entries e WHERE e.entry_id = l.entry_id)
			AND NOT EXISTS (SELECT 1 FROM phone_entry_log x WHERE x.entry_id = l.entry_id AND x.done_at >= $1)`, now.AddDate(-1, 0, 0)); err != nil {
			return err
		}
		for _, sql := range []string{`UPDATE phone_list_consents SET ended_on = greatest(granted_on, $1::date), number = NULL WHERE ended_on IS NULL`,
			`DELETE FROM phone_list_consents WHERE ended_on < ($1::date - interval '1 year')::date`} {
			if _, err := tx.Exec(ctx, sql, iso(today)); err != nil {
				return err
			}
		}
		var left bool
		if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM phone_entries) OR EXISTS (SELECT 1 FROM phone_entry_log) OR EXISTS (SELECT 1 FROM phone_list_consents)`).
			Scan(&left); err != nil || !left {
			return err
		}
		return phonesLater(ctx, tx, now)
	})
	if err != nil {
		return jobs.Classify("database", err)
	}
	return nil
}

// phoneListLive tells the open lists of the families, the teachers and the office that something changed. The event says nothing: whoever has a list
// open reads it again.
func phoneListLive(ctx context.Context, tx pgx.Tx, now time.Time) error {
	return announce(ctx, tx, now, audit.SchoolID, &commv1.PhoneListChanged{}, nil, events.ScopeSchool)
}
