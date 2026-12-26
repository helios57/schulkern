package people

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/proto"

	"github.com/helios57/schulkern/backend/internal/core/audit"
	"github.com/helios57/schulkern/backend/internal/core/auth"
	"github.com/helios57/schulkern/backend/internal/core/events"
	"github.com/helios57/schulkern/backend/internal/core/notify"
	"github.com/helios57/schulkern/backend/internal/core/session"
	"github.com/helios57/schulkern/backend/internal/core/settings"
	corev1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/core/v1"
)

// Who may collect a child, and the pickup restrictions of a court or the KESB (slice 9B.2; REQ-CUST-SAFE-012; UJ-10.S2, S3). The school
// admin records, changes and ends them in one form; there is no exception, not even for a day. Whoever a restriction names never reads that
// it exists, in no role she has: every query here leaves out what names the caller.

// KeptEventType is the type of the event that tells the stream of an account that who is kept from it changed (events.Service.WithKept). It is not the one
// of a change to her children: a new coach or other rights are read by the pages that show them, and nothing else loads again.
var KeptEventType = string((&corev1.KeptChildrenChanged{}).ProtoReflect().Descriptor().FullName())

// EventPickup is the type of the live event of a change to who may collect a child (payload PickupChanged, scopes office and care).
var EventPickup = string((&corev1.PickupChanged{}).ProtoReflect().Descriptor().FullName())

const (
	maxReference  = 200
	maxPersonName = 120
	maxQuery      = 100
	maxOthers     = 50
)

// notNamed keeps the restrictions that name the reader ($1) out of what she reads.
const notNamed = `r.user_id IS DISTINCT FROM $1::uuid AND NOT EXISTS (SELECT 1 FROM guardians me WHERE me.guardian_id = r.guardian_id AND me.user_id = $1::uuid)`

// restrictionColumns are what a PickupRestriction shows; $2 is today.
const restrictionColumns = `
	SELECT r.restriction_id::text, r.student_id::text, s.first_name || ' ' || s.last_name, coalesce(r.guardian_id::text, ''),
	       coalesce(u.first_name || ' ' || u.last_name, r.person_name), r.reference, lower(r.valid_period), upper(r.valid_period),
	       CASE WHEN r.ended_at IS NOT NULL OR upper(r.valid_period) <= $2::date THEN 3 WHEN lower(r.valid_period) > $2::date THEN 2 ELSE 1 END,
	       coalesce(b.first_name || ' ' || b.last_name, ''), r.recorded_at, r.row_version,
	       coalesce(r.user_id::text, ''), r.other_users::text[], r.mistaken, coalesce(r.end_reason, ''),
	       r.calendar_ended AND r.ended_at IS NULL AND NOT EXISTS (SELECT 1 FROM ical_feeds f WHERE f.kind = 'STUDENT' AND (f.student_id = s.student_id OR f.user_id = s.user_id))
	FROM pickup_restrictions r JOIN students s USING (student_id)
	LEFT JOIN guardians g ON g.guardian_id = r.guardian_id LEFT JOIN users u ON u.user_id = g.user_id
	LEFT JOIN users b ON b.user_id = r.recorded_by
	WHERE ` + notNamed

func scanRestriction(row pgx.CollectableRow) (*corev1.PickupRestriction, error) {
	out := &corev1.PickupRestriction{}
	var from, at time.Time
	var until *time.Time
	var state int32
	if err := row.Scan(&out.Id, &out.StudentId, &out.StudentName, &out.GuardianId, &out.PersonName, &out.Reference, &from, &until, &state,
		&out.RecordedByName, &at, &out.RowVersion, &out.UserId, &out.OtherUserIds, &out.Mistaken, &out.EndReason, &out.CalendarEnded); err != nil {
		return nil, err
	}
	out.ValidFrom, out.RecordedAt, out.State = dateProto(&from), timeProto(&at), corev1.PickupRestrictionState(state)
	if until != nil {
		last := until.AddDate(0, 0, -1)
		out.ValidUntil = dateProto(&last)
	}
	return out, nil
}

// restrictions reads the restrictions the reader may see: of one student, of the whole school with "", and with heldOnly those that hold today.
func restrictions(ctx context.Context, db Querier, today time.Time, reader, studentID string, heldOnly bool) ([]*corev1.PickupRestriction, error) {
	rows, err := db.Query(ctx, restrictionColumns+`
		  AND ($3 = '' OR r.student_id = NULLIF($3, '')::uuid) AND (NOT $4 OR r.ended_at IS NULL AND r.valid_period @> $2::date)
		ORDER BY r.ended_at IS NOT NULL OR upper(r.valid_period) <= $2::date, s.first_name COLLATE "und-x-icu", s.last_name COLLATE "und-x-icu",
		         r.recorded_at DESC, r.restriction_id`, reader, today.Format(time.DateOnly), studentID, heldOnly)
	if err != nil {
		return nil, fmt.Errorf("people: reading the pickup restrictions: %w", err)
	}
	out, err := pgx.CollectRows(rows, scanRestriction)
	if err != nil {
		return nil, fmt.Errorf("people: reading the pickup restrictions: %w", err)
	}
	return out, nil
}

// pickupChanged tells the open lists of who may collect a child that they changed; the event names nobody.
func pickupChanged(ctx context.Context, tx pgx.Tx, now time.Time) error {
	payload, err := proto.Marshal(&corev1.PickupChanged{})
	if err != nil {
		return err
	}
	return events.Append(ctx, tx, now, events.New{Scopes: []string{events.ScopeOffice, events.ScopeCare}, Type: EventPickup, EntityID: audit.SchoolID,
		RowVersion: 1, Payload: payload})
}

// Pickup implements PickupService.
type Pickup struct {
	corev1.UnimplementedPickupServiceServer
	people *Service
}

// Pickup returns the PickupService of the same installation.
func (s *Service) Pickup() *Pickup { return &Pickup{people: s} }

// ListPickupRestrictions lists the restrictions of the school or of one child.
func (x *Pickup) ListPickupRestrictions(ctx context.Context, req *corev1.ListPickupRestrictionsRequest) (*corev1.ListPickupRestrictionsResponse, error) {
	p, err := principal(ctx)
	if err != nil {
		return nil, err
	}
	if id := req.GetStudentId(); id != "" && !isUUID(id) {
		return nil, status.Error(codes.InvalidArgument, "student_id")
	}
	list, err := restrictions(ctx, x.people.pool, x.people.today(), p.UserID, req.GetStudentId(), false)
	if err != nil {
		return nil, x.people.internal("the pickup restrictions", err)
	}
	if err := openNamesakes(ctx, x.people.pool, x.people.today(), p.UserID, list); err != nil {
		return nil, x.people.internal("the pickup restrictions", err)
	}
	return &corev1.ListPickupRestrictionsResponse{Restrictions: list}, nil
}

// FindPickupPersons names the accounts that may be a person.
func (x *Pickup) FindPickupPersons(ctx context.Context, req *corev1.FindPickupPersonsRequest) (*corev1.FindPickupPersonsResponse, error) {
	p, err := principal(ctx)
	if err != nil {
		return nil, err
	}
	name := strings.TrimSpace(req.GetName())
	if name == "" || utf8.RuneCountInString(name) > maxPersonName {
		return nil, status.Error(codes.InvalidArgument, "name")
	}
	found, err := namesakes(ctx, x.people.pool, x.people.today(), p.UserID, []string{name})
	if err != nil {
		return nil, x.people.internal("the accounts with a similar name", err)
	}
	return &corev1.FindPickupPersonsResponse{Matches: found[name]}, nil
}

// restriction is a stored restriction, held for a change. account is the account chosen for a person who is no guardian of the child, user the
// one the restriction names either way, others those that are somebody else.
type restriction struct {
	student, guardian, account, user, person, reference string
	accountName                                         string
	others                                              []string
	from, until                                         time.Time
	version                                             int64
	ended                                               bool
}

// shorter reports whether r holds on fewer days from today on than before.
func (r restriction) shorter(before restriction, today time.Time) bool {
	now, ok := r.days(today)
	was, held := before.days(today)
	return held && (!ok || now.From.After(was.From) || !now.To.IsZero() && (was.To.IsZero() || now.To.Before(was.To)))
}

// text is the restriction for the audit trail.
func (r restriction) text() string {
	out := r.reference + " · " + r.from.Format(time.DateOnly) + "|"
	if !r.until.IsZero() {
		out += r.until.AddDate(0, 0, -1).Format(time.DateOnly)
	}
	if r.person != "" {
		out += " · " + r.person
	}
	if r.accountName != "" {
		out += " (" + r.accountName + ")"
	}
	return out
}

// days are the days on which it holds from today on; ok is false when there is none.
func (r restriction) days(today time.Time) (d Days, ok bool) {
	d = Days{From: r.from, To: r.until}
	if d.From.Before(today) {
		d.From = today
	}
	return d, !r.ended && (d.To.IsZero() || d.To.After(d.From))
}

// holdRestriction locks a restriction the caller may see, after the child's row. ErrNotFound for any other, settings.ErrStale when it
// changed since the version or was ended.
func holdRestriction(ctx context.Context, tx pgx.Tx, caller, id string, version int64) (restriction, error) {
	var r restriction
	if !isUUID(id) {
		return r, ErrNotFound
	}
	err := tx.QueryRow(ctx, `SELECT r.student_id::text FROM pickup_restrictions r WHERE r.restriction_id = $2::uuid AND `+notNamed, caller, id).Scan(&r.student)
	if errors.Is(err, pgx.ErrNoRows) {
		return r, ErrNotFound
	}
	if err != nil {
		return r, fmt.Errorf("people: reading a pickup restriction: %w", err)
	}
	if err := LockStudents(ctx, tx, []string{r.student}); err != nil {
		return r, err
	}
	var until *time.Time
	var user *string
	err = tx.QueryRow(ctx, `
		SELECT coalesce(r.guardian_id::text, ''), coalesce(r.user_id::text, ''), coalesce((SELECT user_id FROM guardians g WHERE g.guardian_id = r.guardian_id), r.user_id)::text,
		       coalesce((SELECT u.first_name || ' ' || u.last_name FROM users u WHERE u.user_id = r.user_id), ''), r.other_users::text[], coalesce(r.person_name, ''), r.reference, lower(r.valid_period), upper(r.valid_period), r.row_version, r.ended_at IS NOT NULL
		FROM pickup_restrictions r WHERE r.restriction_id = $1::uuid FOR UPDATE OF r`, id).
		Scan(&r.guardian, &r.account, &user, &r.accountName, &r.others, &r.person, &r.reference, &r.from, &until, &r.version, &r.ended)
	if err != nil {
		return r, fmt.Errorf("people: reading a pickup restriction: %w", err)
	}
	if until != nil {
		r.until = *until
	}
	if user != nil {
		r.user = *user
	}
	if r.ended || r.version != version {
		return r, settings.ErrStale
	}
	return r, nil
}

// newRestriction reads the child and the person of a restriction to record, and locks the child.
func (s *Service) newRestriction(ctx context.Context, tx pgx.Tx, caller string, req *corev1.SavePickupRestrictionRequest) (restriction, error) {
	r := restriction{student: req.GetStudentId(), guardian: req.GetGuardianId(), person: strings.TrimSpace(req.GetPersonName()), from: s.today()}
	if !isUUID(r.student) {
		return r, invalid("student_id")
	}
	if err := LockStudents(ctx, tx, []string{r.student}); err != nil {
		return r, err
	}
	var known bool
	if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM students WHERE student_id = $1::uuid)`, r.student).Scan(&known); err != nil {
		return r, fmt.Errorf("people: reading a student: %w", err)
	}
	if !known {
		return r, invalid("student_id")
	}
	if (r.guardian == "") == (r.person == "") || utf8.RuneCountInString(r.person) > maxPersonName {
		return r, invalid("person")
	}
	if r.guardian == "" {
		return r, nil
	}
	if !isUUID(r.guardian) {
		return r, invalid("person")
	}
	// Nobody records one about herself: she must not read it either.
	err := tx.QueryRow(ctx, `
		SELECT g.user_id::text FROM guardians g WHERE g.guardian_id = $2::uuid AND g.user_id <> $3::uuid
		  AND EXISTS (SELECT 1 FROM student_guardians sg WHERE sg.guardian_id = g.guardian_id AND sg.student_id = $1::uuid)`,
		r.student, r.guardian, caller).Scan(&r.user)
	if errors.Is(err, pgx.ErrNoRows) {
		return r, invalid("person")
	}
	if err != nil {
		return r, fmt.Errorf("people: reading a guardian: %w", err)
	}
	return r, nil
}

// who sets who the person of a restriction without a guardian is: the account the school admin chose, or none of those with a similar name.
// errSimilar while she has not decided about one of them.
func (s *Service) who(ctx context.Context, tx pgx.Tx, caller string, r *restriction, account string, others []string) error {
	if r.guardian != "" {
		if account != "" {
			return invalid("person")
		}
		return nil
	}
	if account != "" && account != r.account {
		// Nobody records one about herself, and a child is not somebody who collects a child.
		if !isUUID(account) || account == caller {
			return invalid("person")
		}
		err := tx.QueryRow(ctx, `SELECT u.first_name || ' ' || u.last_name FROM users u WHERE u.user_id = $1::uuid AND NOT EXISTS (SELECT 1 FROM students s WHERE s.user_id = u.user_id)`,
			account).Scan(&r.accountName)
		if errors.Is(err, pgx.ErrNoRows) {
			return invalid("person")
		}
		if err != nil {
			return fmt.Errorf("people: reading an account: %w", err)
		}
	}
	r.account, r.user = account, account
	if account != "" {
		return nil
	}
	r.accountName = ""
	if slices.ContainsFunc(others, func(id string) bool { return !isUUID(id) }) || len(others) > maxOthers {
		return invalid("other_user_ids")
	}
	for _, id := range others {
		if !slices.Contains(r.others, id) {
			r.others = append(r.others, id)
		}
	}
	found, err := namesakes(ctx, tx, s.today(), caller, []string{r.person})
	if err != nil {
		return err
	}
	if slices.ContainsFunc(found[r.person], func(m *corev1.PickupPersonMatch) bool { return !slices.Contains(r.others, m.UserId) }) {
		return errSimilar
	}
	return nil
}

// SavePickupRestriction records a restriction or changes a recorded one.
func (x *Pickup) SavePickupRestriction(ctx context.Context, req *corev1.SavePickupRestrictionRequest) (*corev1.SavePickupRestrictionResponse, error) {
	s := x.people
	p, err := principal(ctx)
	if err != nil {
		return nil, err
	}
	if err := requireAdmin(p); err != nil {
		return nil, err
	}
	reference := strings.TrimSpace(req.GetReference())
	if reference == "" || utf8.RuneCountInString(reference) > maxReference {
		return nil, status.Error(codes.InvalidArgument, "reference")
	}
	span, err := spanOf(req.GetValidFrom(), req.GetValidUntil())
	if err != nil {
		return nil, err
	}
	var named, freed string
	out := &corev1.SavePickupRestrictionResponse{}
	err = s.command(ctx, p, req.GetIdempotencyKey(), "SavePickupRestriction", out, func(tx pgx.Tx, now time.Time) error {
		var before, r restriction
		var err error
		id := req.GetRestrictionId()
		if id == "" {
			r, err = s.newRestriction(ctx, tx, p.UserID, req)
		} else {
			before, err = holdRestriction(ctx, tx, p.UserID, id, req.GetRowVersion())
			r = before
		}
		if err != nil {
			return err
		}
		if !span.From.IsZero() {
			r.from = span.From
		}
		r.reference, r.until = reference, span.Until
		if err := s.who(ctx, tx, p.UserID, &r, req.GetUserId(), req.GetOtherUserIds()); err != nil {
			return err
		}
		// One that would be over already helps nobody: the last day is today or later.
		if !r.until.IsZero() && (!r.until.After(r.from) || !r.until.After(s.today())) {
			return invalid("period")
		}
		action, was := audit.PickupRestrictionRecorded, ""
		if id == "" {
			err = tx.QueryRow(ctx, `
				INSERT INTO pickup_restrictions (student_id, guardian_id, person_name, reference, valid_period, recorded_by, recorded_at, user_id, other_users)
				VALUES ($1::uuid, NULLIF($2, '')::uuid, NULLIF($3, ''), $4, daterange($5::date, $6::date), $7::uuid, $8, NULLIF($9, '')::uuid, coalesce($10::uuid[], '{}'))
				RETURNING restriction_id::text`,
				r.student, r.guardian, r.person, r.reference, dateArg(r.from), dateArg(r.until), p.UserID, now, r.account, r.others).Scan(&id)
		} else {
			action, was = audit.PickupRestrictionChanged, before.text()
			if was == r.text() && before.account == r.account && len(before.others) == len(r.others) {
				out.RestrictionId = id
				return nil
			}
			// Fewer days, or somebody else than the account that was named: the child is less guarded than before.
			if r.shorter(before, s.today()) || before.user != "" && before.user != r.user {
				if err := auth.StepUp(ctx, tx, p.SessionID, now); err != nil {
					return err
				}
			}
			_, err = tx.Exec(ctx, `
				UPDATE pickup_restrictions SET reference = $2, valid_period = daterange($3::date, $4::date), user_id = NULLIF($5, '')::uuid,
				       other_users = coalesce($6::uuid[], '{}'), row_version = row_version + 1
				WHERE restriction_id = $1::uuid`, id, r.reference, dateArg(r.from), dateArg(r.until), r.account, r.others)
		}
		if err != nil {
			return fmt.Errorf("people: writing a pickup restriction: %w", err)
		}
		out.RestrictionId, named = id, r.user
		if action == audit.PickupRestrictionRecorded || before.user != r.user && r.user != "" {
			if err := endCalendarLinks(ctx, tx, r.student, id); err != nil {
				return err
			}
		}
		if before.user != "" && before.user != r.user {
			// Another account is the person now: the one before reads everything again.
			if err := s.namedAgain(ctx, tx, now, r.student, before.user); err != nil {
				return err
			}
			freed = before.user
		}
		return s.restrictionChanged(ctx, tx, now, p, r, action, was, r.text(), "")
	})
	if err != nil {
		return nil, s.commandError(err, "saving a pickup restriction")
	}
	s.facts(named, freed)
	return out, nil
}

// endCalendarLinks ends the child's own calendar link: whoever is named may have it from before, and it says where the child is without asking who
// reads. The restriction says so, for the office to hand out a new one.
func endCalendarLinks(ctx context.Context, tx pgx.Tx, student, restriction string) error {
	_, err := tx.Exec(ctx, `
		WITH ended AS (DELETE FROM ical_feeds f USING students s WHERE s.student_id = $1::uuid AND f.kind = 'STUDENT' AND (f.student_id = s.student_id OR f.user_id = s.user_id) RETURNING 1)
		UPDATE pickup_restrictions SET calendar_ended = true WHERE restriction_id = $2::uuid AND EXISTS (SELECT 1 FROM ended)`, student, restriction)
	if err != nil {
		return fmt.Errorf("people: ending the calendar link of a child: %w", err)
	}
	return nil
}

// EndPickupRestriction ends a restriction the authority lifted, or one that was recorded by mistake.
func (x *Pickup) EndPickupRestriction(ctx context.Context, req *corev1.EndPickupRestrictionRequest) (*corev1.EndPickupRestrictionResponse, error) {
	s := x.people
	p, err := principal(ctx)
	if err != nil {
		return nil, err
	}
	if err := requireAdmin(p); err != nil {
		return nil, err
	}
	reason, err := cleanReason(req.GetReason())
	if err != nil || req.GetMistaken() && reason == "" {
		return nil, status.Error(codes.InvalidArgument, "reason")
	}
	var named string
	out := &corev1.EndPickupRestrictionResponse{}
	err = s.command(ctx, p, req.GetIdempotencyKey(), "EndPickupRestriction", out, func(tx pgx.Tx, now time.Time) error {
		r, err := holdRestriction(ctx, tx, p.UserID, req.GetRestrictionId(), req.GetRowVersion())
		if err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `
			UPDATE pickup_restrictions SET ended_at = $2, ended_by = $3::uuid, mistaken = $4, end_reason = NULLIF($5, ''), row_version = row_version + 1
			WHERE restriction_id = $1::uuid`, req.GetRestrictionId(), now, p.UserID, req.GetMistaken(), reason); err != nil {
			return fmt.Errorf("people: ending a pickup restriction: %w", err)
		}
		// The rows are locked: her session must still be there, within the step-up, or nothing is written.
		if err := auth.StepUp(ctx, tx, p.SessionID, now); err != nil {
			return err
		}
		r.ended, named = true, r.user
		return s.restrictionChanged(ctx, tx, now, p, r, audit.PickupRestrictionEnded, r.text(), "", reason)
	})
	if err != nil {
		return nil, s.commandError(err, "ending a pickup restriction")
	}
	s.facts(named)
	return out, nil
}

// restrictionChanged is what follows a restriction that was recorded, changed or ended: one audit row, and the open pages. Nobody is told
// (PROFILES §3). The person it names gets empty events that say so to her stream alone. They come first: with the first of them her
// stream asks again who is kept from her (events.Service.WithKept) and lets all her pages load again, so none keeps the child, and what follows
// about the child does not reach her any more.
func (s *Service) restrictionChanged(ctx context.Context, tx pgx.Tx, now time.Time, p session.Principal, r restriction, action audit.Action, before, after, reason string) error {
	if err := audit.Append(ctx, tx, now, audit.Entry{ActorUserID: p.UserID, ActorRoles: p.Roles, Action: action, SubjectKind: audit.KindStudent,
		SubjectID: r.student, RelatedID: r.guardian, Field: "pickup_restriction", NamedID: r.user, Before: before, After: after, Reason: reason}); err != nil {
		return err
	}
	if r.user != "" {
		if err := s.namedAgain(ctx, tx, now, r.student, r.user); err != nil {
			return err
		}
		if days, ok := r.days(s.today()); ok {
			if err := s.hooks.pickupRestricted(ctx, tx, now, actorOf(p), r.student, r.user, days); err != nil {
				return err
			}
		}
		if err := s.hooks.PeopleChanged(ctx, tx, now, r.student, r.user); err != nil {
			return err
		}
	}
	if err := pickupChanged(ctx, tx, now); err != nil {
		return err
	}
	return changed(ctx, tx, now, r.student)
}

// namedAgain lets the open pages of the person a restriction names load again: what she finds there changed.
func (s *Service) namedAgain(ctx context.Context, tx pgx.Tx, now time.Time, student, user string) error {
	if err := auth.DropTickets(ctx, tx, user); err != nil {
		return err
	}
	payload, err := proto.Marshal(&corev1.KeptChildrenChanged{})
	if err != nil {
		return err
	}
	if err := events.Append(ctx, tx, now, events.New{Scopes: []string{events.UserScope(user)}, Type: KeptEventType, EntityID: student, RowVersion: 1, Payload: payload}); err != nil {
		return err
	}
	return notify.ListChanged(ctx, tx, now, user)
}

// mayCollect is the rule who may collect a child today (sg a link of today, g its guardian): with the pickup right, or with custody and not
// for information only; never somebody whom a restriction names.
const mayCollect = `(sg.pickup OR sg.custody AND NOT sg.info_only) AND NOT pickup_restricted(sg.student_id, g.user_id, daterange($2::date, $2::date + 1))`

// NewCollector is how many days somebody who may collect a child is marked as new.
const NewCollector = 30

// Collectors are the guardians who may collect a child on the day, by the same rule as the list of the care staff.
func Collectors(ctx context.Context, db Querier, day time.Time, studentID string) (map[string]bool, error) {
	rows, err := db.Query(ctx, `SELECT g.guardian_id::text FROM student_guardians sg JOIN guardians g USING (guardian_id)
		WHERE sg.student_id = $1::uuid AND sg.valid_period @> $2::date AND `+mayCollect, studentID, day.Format(time.DateOnly))
	if err != nil {
		return nil, fmt.Errorf("people: reading who may collect: %w", err)
	}
	ids, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		return nil, fmt.Errorf("people: reading who may collect: %w", err)
	}
	out := map[string]bool{}
	for _, id := range ids {
		out[id] = true
	}
	return out, nil
}

// GetPickupList lists the children with who may collect them.
func (x *Pickup) GetPickupList(ctx context.Context, req *corev1.GetPickupListRequest) (*corev1.GetPickupListResponse, error) {
	s := x.people
	p, err := principal(ctx)
	if err != nil {
		return nil, err
	}
	query := strings.TrimSpace(req.GetQuery())
	if utf8.RuneCountInString(query) > maxQuery {
		return nil, status.Error(codes.InvalidArgument, "query")
	}
	out := &corev1.GetPickupListResponse{}
	err = pgx.BeginTxFunc(ctx, s.pool, pgx.TxOptions{IsoLevel: pgx.RepeatableRead, AccessMode: pgx.ReadOnly}, func(tx pgx.Tx) error {
		return s.pickupList(ctx, tx, p, query, out)
	})
	if err != nil {
		return nil, s.internal("the pickup list", err)
	}
	return out, nil
}

func (s *Service) pickupList(ctx context.Context, tx pgx.Tx, p session.Principal, query string, out *corev1.GetPickupListResponse) error {
	today := s.today()
	day := today.Format(time.DateOnly)
	rows, err := tx.Query(ctx, `
		SELECT s.student_id::text, s.first_name || ' ' || s.last_name, coalesce(c.name, ''),
		       `+foundSQL("$3", `s.first_name || ' ' || s.last_name || ' ' || coalesce(c.name, '')`)+`
		FROM students s JOIN student_enrollments e ON e.student_id = s.student_id AND e.active_period @> $2::date
		LEFT JOIN classes c ON c.class_id = e.class_id
		WHERE NOT pickup_restricted(s.student_id, $1::uuid, daterange($2::date, NULL))
		ORDER BY s.last_name COLLATE "und-x-icu", s.first_name COLLATE "und-x-icu", s.student_id`, p.UserID, day, patterns(query))
	if err != nil {
		return err
	}
	at := map[string]*corev1.PickupChild{}
	ids := []string{}
	var id, name, class string
	var match bool
	if _, err := pgx.ForEachRow(rows, []any{&id, &name, &class, &match}, func() error {
		out.Total++
		if match {
			c := &corev1.PickupChild{StudentId: id, Name: name, ClassName: class}
			at[id], ids, out.Children = c, append(ids, id), append(out.Children, c)
		}
		return nil
	}); err != nil {
		return err
	}
	notTo, err := NotToEach(ctx, tx, On(today), ids)
	if err != nil {
		return err
	}
	// Since when somebody may collect her: the day of the last change that gave the right (the bits of Flags.Mask).
	rows, err = tx.Query(ctx, `
		SELECT sg.student_id::text, g.guardian_id::text, u.first_name || ' ' || u.last_name,
		       (SELECT coalesce(h.valid_from, (h.changed_at AT TIME ZONE 'Europe/Zurich')::date) FROM guardian_link_history h
		        WHERE h.student_id = sg.student_id AND h.guardian_id = sg.guardian_id AND h.changed_by IS NOT NULL
		          AND (h.flags_after & 8 <> 0 OR h.flags_after & 33 = 1) AND NOT coalesce(h.flags_before & 8 <> 0 OR h.flags_before & 33 = 1, false)
		        ORDER BY h.changed_at DESC, h.history_id DESC LIMIT 1)
		FROM student_guardians sg JOIN guardians g USING (guardian_id) JOIN users u ON u.user_id = g.user_id
		WHERE sg.student_id = ANY($1::uuid[]) AND sg.valid_period @> $2::date AND `+mayCollect+`
		ORDER BY u.first_name COLLATE "und-x-icu", u.last_name COLLATE "und-x-icu", g.guardian_id`, ids, day)
	if err != nil {
		return err
	}
	collectors := map[string][]*corev1.PickupPerson{}
	guardians := []string{}
	var guardian string
	var since *time.Time
	if _, err := pgx.ForEachRow(rows, []any{&id, &guardian, &name, &since}, func() error {
		if slices.ContainsFunc(notTo[id], func(n NotTo) bool { return n.Is(guardian, name) }) {
			return nil // never allowed below a banner that says her name
		}
		x := &corev1.PickupPerson{Name: name}
		if since != nil && !since.After(today) && since.AddDate(0, 0, NewCollector).After(today) {
			x.Since = dateProto(since)
		}
		at[id].Allowed = append(at[id].Allowed, x)
		collectors[guardian], guardians = append(collectors[guardian], x), append(guardians, guardian)
		return nil
	}); err != nil {
		return err
	}
	contacts, err := contactOf(ctx, tx, guardians)
	if err != nil {
		return err
	}
	for g, list := range collectors {
		for _, x := range list {
			x.Phones = phonesProto(contacts[g].Phones)
		}
	}
	held, err := restrictions(ctx, tx, today, p.UserID, "", true)
	if err != nil {
		return err
	}
	for _, r := range held {
		if c := at[r.StudentId]; c != nil {
			c.Restrictions = append(c.Restrictions, r)
		}
	}
	return nil
}
