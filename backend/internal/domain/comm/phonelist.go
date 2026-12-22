package comm

import (
	"context"
	"errors"
	"slices"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/helios57/schulkern/backend/internal/clock"
	"github.com/helios57/schulkern/backend/internal/core/audit"
	"github.com/helios57/schulkern/backend/internal/core/jobs"
	"github.com/helios57/schulkern/backend/internal/core/session"
	commv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/comm/v1"
	corev1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/core/v1"
)

// PhoneListService implements the service of the same name (slice 8A.10). A list holds only numbers whose owners agreed; it is read by
// the guardians of a child in the class who may also come to a conference about it (may_confer: never an information-only one), and by
// nobody else.
type PhoneListService struct {
	commv1.UnimplementedPhoneListServiceServer
	*Service
}

// phoneText is the version of the text a guardian agrees to (comm.phones.agree in the dictionaries): what the list shows and who reads it.
// When the text comes to mean something else it goes up, and everybody is asked again.
const phoneText = 1

// openPhone joins the link sg of a guardian with the number she agreed to share for that child, while it is hers.
const openPhone = ` JOIN phone_list_consents pc ON pc.guardian_id = sg.guardian_id AND pc.student_id = sg.student_id AND pc.ended_on IS NULL
	JOIN guardian_phones ph ON ph.guardian_id = pc.guardian_id AND ph.kind = pc.kind AND ph.number = pc.number`

// listedChild is a child of the caller with its class, and the number the caller shares with it. The class is empty in the holidays, while the
// office has not entered where the child goes in the coming school year.
type listedChild struct{ student, first, full, class, name, shares string }

// ownClasses are the children the caller is on a list for, with their classes on the school day; in the holidays also those who were at school
// to the end of the last year and have no class in the coming one yet.
func ownClasses(ctx context.Context, tx pgx.Tx, now time.Time, userID string) ([]listedChild, error) {
	day, err := schoolDay(ctx, tx, dayOf(now))
	if err != nil {
		return nil, err
	}
	free, err := holidays(ctx, tx, dayOf(now))
	if err != nil {
		return nil, err
	}
	rows, err := tx.Query(ctx, `
		SELECT s.student_id::text, s.first_name, s.first_name || ' ' || s.last_name, coalesce(c.class_id::text, ''), coalesce(c.name, ''), coalesce(ph.number, '')
		FROM student_guardians sg JOIN guardians g USING (guardian_id) JOIN students s ON s.student_id = sg.student_id
		LEFT JOIN student_enrollments e ON e.student_id = sg.student_id AND e.active_period @> $2::date LEFT JOIN classes c ON c.class_id = e.class_id`+
		strings.ReplaceAll(openPhone, "JOIN ", "LEFT JOIN ")+`
		WHERE g.user_id = $1::uuid AND sg.valid_period @> $3::date AND may_confer($1::uuid, sg.student_id, $3::date)
		  AND (e.student_id IS NOT NULL OR ($4 AND EXISTS (SELECT 1 FROM student_enrollments o WHERE o.student_id = s.student_id
			AND upper(o.active_period) >= (SELECT max(upper(period)) FROM academic_years WHERE upper(period) <= $3::date))))
		ORDER BY s.birth_date DESC NULLS LAST, s.first_name, s.student_id`, userID, iso(day), iso(dayOf(now)), free)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (x listedChild, err error) {
		err = r.Scan(&x.student, &x.first, &x.full, &x.class, &x.name, &x.shares)
		return x, err
	})
}

// GetPhoneList lists the numbers shared with a class.
func (s PhoneListService) GetPhoneList(ctx context.Context, req *commv1.GetPhoneListRequest) (*commv1.GetPhoneListResponse, error) {
	out := &commv1.GetPhoneListResponse{}
	return out, s.read(ctx, "reading the phone list", func(tx pgx.Tx, p session.Principal, now time.Time) error {
		class := req.GetClassId()
		if class != "" && !isUUID(class) {
			return invalid("class_id")
		}
		mine, err := ownClasses(ctx, tx, now, p.UserID)
		if err != nil {
			return err
		}
		// In the holidays a child may have no class yet.
		listed := slices.DeleteFunc(slices.Clone(mine), func(x listedChild) bool { return x.class == "" })
		if class == "" && len(listed) > 0 {
			class = listed[0].class
		}
		if class == "" && len(mine) > 0 {
			r, err := readRules(ctx, tx, "")
			out.Offered, out.Waiting = r.phoneList, r.phoneList
			return err
		}
		mine = listed
		if !slices.ContainsFunc(mine, func(x listedChild) bool { return x.class == class }) {
			return denied("class")
		}
		r, err := readRules(ctx, tx, "")
		if err != nil || !r.phoneList {
			return err
		}
		out.Offered, out.ClassId = true, class
		for _, x := range mine {
			i := slices.IndexFunc(out.Classes, func(c *commv1.PhoneListClass) bool { return c.Class.Id == x.class })
			if i < 0 {
				i = len(out.Classes)
				out.Classes = append(out.Classes, &commv1.PhoneListClass{Class: &commv1.AudienceOption{Id: x.class, Name: x.name}})
			}
			out.Classes[i].Children = append(out.Classes[i].Children, x.first)
		}
		day, err := schoolDay(ctx, tx, dayOf(now))
		if err != nil {
			return err
		}
		rows, err := tx.Query(ctx, `
			SELECT u.first_name || ' ' || u.last_name, array_agg(s.first_name || ' ' || s.last_name ORDER BY s.last_name, s.first_name), ph.number, g.user_id = $4::uuid
			FROM student_enrollments e JOIN students s USING (student_id) JOIN student_guardians sg USING (student_id) JOIN guardians g USING (guardian_id)`+openPhone+`
			JOIN users u ON u.user_id = g.user_id
			WHERE e.class_id = $1::uuid AND e.active_period @> $2::date AND sg.valid_period @> $3::date AND may_confer(g.user_id, s.student_id, $3::date) AND u.status <> 'LOCKED'
			GROUP BY g.guardian_id, u.first_name, u.last_name, ph.number, g.user_id ORDER BY g.user_id = $4::uuid DESC, min(s.last_name || ' ' || s.first_name), u.last_name, u.first_name`,
			class, iso(day), iso(dayOf(now)), p.UserID)
		if err != nil {
			return err
		}
		if out.Entries, err = pgx.CollectRows(rows, func(r pgx.CollectableRow) (*commv1.PhoneListEntry, error) {
			x := &commv1.PhoneListEntry{}
			return x, r.Scan(&x.Name, &x.Children, &x.Number, &x.Own)
		}); err != nil {
			return err
		}
		if len(out.Entries) > 0 && out.Entries[0].Own {
			out.OwnNumber = out.Entries[0].Number
		}
		return nil
	})
}

var phoneKinds = map[string]corev1.PhoneKind{
	"MOBILE": corev1.PhoneKind_PHONE_KIND_MOBILE, "PRIVATE": corev1.PhoneKind_PHONE_KIND_PRIVATE, "WORK": corev1.PhoneKind_PHONE_KIND_WORK,
}

// GetPhoneShare reads what the caller shares.
func (s PhoneListService) GetPhoneShare(ctx context.Context, _ *commv1.GetPhoneShareRequest) (*commv1.GetPhoneShareResponse, error) {
	out := &commv1.GetPhoneShareResponse{TextVersion: phoneText}
	return out, s.read(ctx, "reading the shared number", func(tx pgx.Tx, p session.Principal, now time.Time) error {
		r, err := readRules(ctx, tx, "")
		if err != nil {
			return err
		}
		mine, err := ownClasses(ctx, tx, now, p.UserID)
		if err != nil {
			return err
		}
		if out.Offered = r.phoneList && len(mine) > 0; !out.Offered {
			return nil
		}
		for _, x := range mine {
			out.Children = append(out.Children, &commv1.PhoneShareChild{StudentId: x.student, FirstName: x.first, Name: x.full, ClassName: x.name, Number: x.shares})
		}
		rows, err := tx.Query(ctx, `
			SELECT ph.kind, ph.number FROM guardians g JOIN guardian_phones ph USING (guardian_id) WHERE g.user_id = $1::uuid
			ORDER BY array_position(ARRAY['MOBILE', 'PRIVATE', 'WORK'], ph.kind)`, p.UserID)
		if err != nil {
			return err
		}
		out.Phones, err = pgx.CollectRows(rows, func(r pgx.CollectableRow) (*corev1.Phone, error) {
			var kind string
			x := &corev1.Phone{}
			err := r.Scan(&kind, &x.Number)
			x.Kind = phoneKinds[kind]
			return x, err
		})
		return err
	})
}

// SetPhoneShare shares a number with the class of a child, or withdraws it. The answer is empty: an answer is kept for a retry
// (processed_commands), and a number is not.
func (s PhoneListService) SetPhoneShare(ctx context.Context, req *commv1.SetPhoneShareRequest) (*commv1.SetPhoneShareResponse, error) {
	out := &commv1.SetPhoneShareResponse{}
	return out, s.command(ctx, req.GetIdempotencyKey(), "SetPhoneShare", out, func(tx pgx.Tx, p session.Principal, now time.Time) error {
		// Her own row, which a change of her numbers holds too, so that two tabs and the office follow each other.
		var guardian string
		err := tx.QueryRow(ctx, `SELECT guardian_id::text FROM guardians WHERE user_id = $1::uuid FOR UPDATE`, p.UserID).Scan(&guardian)
		if errors.Is(err, pgx.ErrNoRows) {
			return denied("phone_list")
		}
		if err != nil {
			return err
		}
		if !isUUID(req.GetStudentId()) {
			return invalid("student_id")
		}
		if req.GetKind() == corev1.PhoneKind_PHONE_KIND_UNSPECIFIED {
			_, err = endPhones(ctx, tx, now, `guardian_id = $2::uuid AND student_id = $3::uuid`, guardian, req.GetStudentId())
		} else {
			err = shareNumber(ctx, tx, p, now, guardian, req)
		}
		if err != nil {
			return err
		}
		return phoneListLive(ctx, tx, now, guardian)
	})
}

func shareNumber(ctx context.Context, tx pgx.Tx, p session.Principal, now time.Time, guardian string, req *commv1.SetPhoneShareRequest) error {
	mine, err := ownClasses(ctx, tx, now, p.UserID)
	if err != nil {
		return err
	}
	if !slices.ContainsFunc(mine, func(x listedChild) bool { return x.student == req.GetStudentId() && x.class != "" }) {
		return denied("phone_list")
	}
	// The school that ends its lists at this moment ends this consent too.
	r, err := readRules(ctx, tx, " FOR SHARE")
	if err != nil {
		return err
	}
	switch {
	case !r.phoneList:
		return refused("not_offered")
	case req.GetTextVersion() != phoneText:
		// She read another text than the one that holds now.
		return errStale()
	}
	name := ""
	for k, v := range phoneKinds {
		if v == req.GetKind() {
			name = k
		}
	}
	if _, err := endPhones(ctx, tx, now, `guardian_id = $2::uuid AND student_id = $3::uuid`, guardian, req.GetStudentId()); err != nil {
		return err
	}
	var number string
	err = tx.QueryRow(ctx, `SELECT number FROM guardian_phones WHERE guardian_id = $1::uuid AND kind = $2`, guardian, name).Scan(&number)
	switch {
	case errors.Is(err, pgx.ErrNoRows) && req.GetNumber() == "":
		return invalid("kind")
	case err != nil && !errors.Is(err, pgx.ErrNoRows):
		return err
	case number != req.GetNumber():
		// The office stored another one since, or removed it: she agrees to the number she saw, and to no other.
		return errStale()
	}
	if _, err := tx.Exec(ctx, `
		INSERT INTO phone_list_consents (guardian_id, student_id, kind, number, text_version, granted_on) VALUES ($1::uuid, $2::uuid, $3, $4, $5, $6::date)`,
		guardian, req.GetStudentId(), name, number, phoneText, iso(dayOf(now))); err != nil {
		return err
	}
	return phonesLater(ctx, tx, now)
}

// endPhones ends the open consents for which the condition holds (its arguments begin with $2) and forgets their numbers.
func endPhones(ctx context.Context, tx pgx.Tx, now time.Time, where string, args ...any) (int64, error) {
	tag, err := tx.Exec(ctx, `UPDATE phone_list_consents SET ended_on = $1::date, number = NULL WHERE ended_on IS NULL AND `+where, append([]any{iso(dayOf(now))}, args...)...)
	return tag.RowsAffected(), err
}

// PhonesChanged ends the consents for a number that a guardian does not have any more (people.ContactObserver): she agreed to that one, and
// is asked again for another, also when the old one comes back. Her own open pages show the numbers she has, whatever she shares.
func (s *Service) PhonesChanged(ctx context.Context, tx pgx.Tx, now time.Time, guardian string) error {
	n, err := endPhones(ctx, tx, now, `guardian_id = $2::uuid AND NOT EXISTS (SELECT 1 FROM guardian_phones ph
		WHERE ph.guardian_id = phone_list_consents.guardian_id AND ph.kind = phone_list_consents.kind AND ph.number = phone_list_consents.number)`, guardian)
	if err != nil {
		return err
	}
	if n > 0 {
		return phoneListLive(ctx, tx, now, guardian)
	}
	own, err := column(ctx, tx, `SELECT user_id::text FROM guardians WHERE guardian_id = $1::uuid`, guardian)
	if err != nil {
		return err
	}
	return announce(ctx, tx, now, audit.SchoolID, &commv1.PhoneListChanged{}, own)
}

// PeopleChanged ends the consents of a guardian whose link to the child ended or became information-only, and lets the open lists follow her,
// her account and her child (people.ContactObserver). The consents of comm follow her rights and the class too.
func (s *Service) PeopleChanged(ctx context.Context, tx pgx.Tx, now time.Time, ids ...string) error {
	// The rows of the guardians concerned, as SetPhoneShare and every decision about a consent hold them: what one does at this moment is seen
	// here, or she is refused.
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
	var listed bool
	if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM phone_list_consents WHERE ended_on IS NULL AND `+ofPeople+`)`, ids).Scan(&listed); err != nil || !listed {
		return err
	}
	if _, err := endPhones(ctx, tx, now, strings.ReplaceAll(ofPeople, "$1", "$2")+` AND `+noLink, ids); err != nil {
		return err
	}
	return phoneListLive(ctx, tx, now, ids...)
}

// Conditions on phone_list_consents: ofPeople are those of the students, guardians or accounts in $1; noLink those of a guardian who does not
// look after the child any more on the day $1 (may_confer).
const (
	ofPeople = `(student_id = ANY($1::uuid[]) OR guardian_id = ANY($1::uuid[]) OR guardian_id IN (SELECT guardian_id FROM guardians WHERE user_id = ANY($1::uuid[])))`
	noLink   = `NOT EXISTS (SELECT 1 FROM guardians g WHERE g.guardian_id = phone_list_consents.guardian_id AND may_confer(g.user_id, phone_list_consents.student_id, $1::date))`
)

// JobPhones looks at the consents every morning while there are any.
const JobPhones = "comm.phones"

func phonesLater(ctx context.Context, tx pgx.Tx, now time.Time) error {
	z := now.In(clock.Zurich)
	next := time.Date(z.Year(), z.Month(), z.Day()+1, followHour, 0, 0, 0, clock.Zurich)
	return jobs.Enqueue(ctx, tx, now, jobs.New{Feature: Name, Kind: JobPhones, RunAt: next, IdempotencyKey: JobPhones + ":" + iso(dayOf(next))})
}

// phonesJob ends the consents of a guardian who no longer looks after the child and of a child who left the school, and forgets a consent a
// year after its end. In the holidays nobody has left.
func (s *Service) phonesJob(ctx context.Context, _ jobs.Job) error {
	err := pgx.BeginFunc(ctx, s.Pool, func(tx pgx.Tx) error {
		now := s.Clock.Now()
		free, err := holidays(ctx, tx, dayOf(now))
		if err != nil {
			return err
		}
		if _, err := endPhones(ctx, tx, now, `(`+noLink+` OR NOT $2 AND NOT EXISTS (
			SELECT 1 FROM student_enrollments e WHERE e.student_id = phone_list_consents.student_id AND e.active_period @> $1::date))`, free); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `DELETE FROM phone_list_consents WHERE ended_on < ($1::date - interval '1 year')::date`, iso(dayOf(now))); err != nil {
			return err
		}
		var left bool
		if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM phone_list_consents)`).Scan(&left); err != nil || !left {
			return err
		}
		return phonesLater(ctx, tx, now)
	})
	if err != nil {
		return jobs.Classify("database", err)
	}
	return nil
}

// phoneListLive tells the people (students, guardians or accounts) themselves and the open lists of every class their children are in or left
// that a row changed. The event says nothing: whoever has a list open reads it again.
func phoneListLive(ctx context.Context, tx pgx.Tx, now time.Time, ids ...string) error {
	day, err := schoolDay(ctx, tx, dayOf(now))
	if err != nil {
		return err
	}
	accounts, err := column(ctx, tx, `
		WITH own AS (SELECT guardian_id, user_id FROM guardians WHERE guardian_id = ANY($1::uuid[]) OR user_id = ANY($1::uuid[])),
		     kids AS (SELECT unnest($1::uuid[]) AS student_id UNION SELECT student_id FROM student_guardians JOIN own USING (guardian_id))
		SELECT user_id::text FROM own UNION
		SELECT g.user_id::text FROM kids JOIN student_enrollments me ON me.student_id = kids.student_id
		JOIN student_enrollments e ON e.class_id = me.class_id AND e.active_period @> $2::date JOIN student_guardians sg ON sg.student_id = e.student_id
		JOIN guardians g ON g.guardian_id = sg.guardian_id
		WHERE may_confer(g.user_id, e.student_id, $3::date) ORDER BY 1`, ids, iso(day), iso(dayOf(now)))
	if err != nil {
		return err
	}
	return announce(ctx, tx, now, audit.SchoolID, &commv1.PhoneListChanged{}, accounts)
}
