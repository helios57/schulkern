package letters

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"slices"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"google.golang.org/grpc"
	"google.golang.org/protobuf/types/known/timestamppb"

	"github.com/helios57/schulkern/backend/internal/core/attending"
	"github.com/helios57/schulkern/backend/internal/core/command"
	"github.com/helios57/schulkern/backend/internal/core/households"
	"github.com/helios57/schulkern/backend/internal/core/lists"
	"github.com/helios57/schulkern/backend/internal/core/notify"
	"github.com/helios57/schulkern/backend/internal/core/people"
	"github.com/helios57/schulkern/backend/internal/core/schoolyear"
	"github.com/helios57/schulkern/backend/internal/core/session"
	corev1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/core/v1"
	"github.com/helios57/schulkern/backend/internal/i18n"
	"github.com/helios57/schulkern/backend/internal/pdf"
)

// The kinds of a confirmation as they are stored.
const (
	kindSchool = "SCHOOL"
	kindExit   = "EXIT"
)

// maxItems is the most confirmations that are finished at once.
const maxItems = 500

// confirmation is one that is due, or that was decided.
type confirmation struct {
	id                   string // of one that was decided
	student, first, last string
	kind                 string
	year                 schoolyear.Year
	lastDay, birth       time.Time // zero without one
	commune, communeName string
	entry, own           bool
	sent                 *time.Time // when it went to the commune; nil: not yet
	sentBy               string
}

// name tells a confirmation from the others.
func (c *confirmation) name() string {
	return strings.Join([]string{c.student, c.kind, c.year.ID, dateText(c.lastDay)}, " ")
}

func dateText(t time.Time) string {
	if t.IsZero() {
		return ""
	}
	return command.ISO(t)
}

// fingerprint is what it says, so nobody finishes something else than she saw.
func (c *confirmation) fingerprint() string {
	h := sha256.Sum256([]byte(strings.Join([]string{c.name(), c.first, c.last, c.year.Name, dateText(c.birth), c.commune, c.communeName}, "\x00")))
	return hex.EncodeToString(h[:])
}

var kindProtos = map[string]corev1.ConfirmationKind{kindSchool: corev1.ConfirmationKind_CONFIRMATION_KIND_SCHOOL, kindExit: corev1.ConfirmationKind_CONFIRMATION_KIND_EXIT}

func (c *confirmation) proto() *corev1.Confirmation {
	x := &corev1.Confirmation{StudentId: c.student, Kind: kindProtos[c.kind], YearId: c.year.ID, LastDay: command.WireDay(c.lastDay), Fingerprint: c.fingerprint(), ChildName: c.first + " " + c.last,
		YearName: c.year.Name, BirthDate: command.WireDay(c.birth), Entry: c.entry, Own: c.own, CommuneName: c.communeName, SentBy: c.sentBy}
	if c.sent != nil {
		x.SentAt = timestamppb.New(*c.sent)
	}
	return x
}

// asked reads which confirmation a request names; INVALID_ARGUMENT "items".
func asked(x *corev1.Confirmation) (*confirmation, error) {
	c := &confirmation{student: command.Canonical(x.GetStudentId()), year: schoolyear.Year{ID: command.Canonical(x.GetYearId())}}
	switch x.GetKind() {
	case corev1.ConfirmationKind_CONFIRMATION_KIND_SCHOOL:
		c.kind = kindSchool
	case corev1.ConfirmationKind_CONFIRMATION_KIND_EXIT:
		c.kind = kindExit
		c.lastDay, _ = command.Day(x.GetLastDay())
	}
	if c.student == "" || c.year.ID == "" || c.kind == "" || (c.kind == kindExit) == c.lastDay.IsZero() || c.kind == kindSchool && x.GetLastDay() != nil {
		return nil, command.Invalid("items")
	}
	return c, nil
}

// dueFor is the day of the preparation for a school year: the latest one that is two months or more before its end. So it lies in the year, and one in the summer belongs to the
// school year that comes.
func (r rules) dueFor(y schoolyear.Year) time.Time {
	for year := y.Last.Year(); ; year-- {
		month := time.Date(year, time.Month(r.month), 1, 0, 0, 0, 0, y.Last.Location())
		day := month.AddDate(0, 0, min(int(r.day), month.AddDate(0, 1, -1).Day())-1)
		if !day.After(y.Last.AddDate(0, -2, 0)) {
			return day
		}
	}
}

// running are the released school years that are not over, and when the confirmations of each were prepared (zero: not yet).
func running(ctx context.Context, tx pgx.Tx, today time.Time) ([]schoolyear.Year, map[string]time.Time, error) {
	all, err := schoolyear.All(ctx, tx)
	if err != nil {
		return nil, nil, err
	}
	var out []schoolyear.Year
	for _, y := range all {
		if y.Released && !y.Last.Before(today) {
			out = append(out, y.Year)
		}
	}
	rows, err := tx.Query(ctx, `SELECT academic_year_id::text, prepared_on FROM commune_preparations`)
	if err != nil {
		return nil, nil, err
	}
	prepared := map[string]time.Time{}
	var id string
	var on time.Time
	_, err = pgx.ForEachRow(rows, []any{&id, &on}, func() error { prepared[id] = on; return nil })
	return out, prepared, err
}

// dueNow computes what is due, by the names of the children; nothing of it is stored (REQ-CUST-COMM-036, -038).
func dueNow(ctx context.Context, tx pgx.Tx, today time.Time, r rules) ([]*confirmation, error) {
	if !r.on() {
		return nil, nil
	}
	years, prepared, err := running(ctx, tx, today)
	if err != nil {
		return nil, err
	}
	var out []*confirmation
	for _, y := range years {
		more, err := schoolDue(ctx, tx, today, r, y, prepared[y.ID])
		if err != nil {
			return nil, err
		}
		out = append(out, more...)
	}
	more, err := exitDue(ctx, tx, today, r)
	if err != nil {
		return nil, err
	}
	out = append(out, more...)
	ids := make([]string, len(out))
	for i, c := range out {
		ids[i] = c.student
	}
	rows, err := tx.Query(ctx, `SELECT student_id::text FROM students WHERE student_id = ANY($1::uuid[]) ORDER BY last_name COLLATE "und-x-icu", first_name COLLATE "und-x-icu", student_id`, ids)
	if err != nil {
		return nil, err
	}
	sorted, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		return nil, err
	}
	place := make(map[string]int, len(sorted))
	for i, id := range sorted {
		place[id] = i
	}
	slices.SortStableFunc(out, func(a, b *confirmation) int { return place[a.student] - place[b.student] })
	return out, nil
}

// schoolDue are the confirmations of school of a year: once it was prepared, those of every child of the year, also of one who came later; where the day was already over when the
// school set it, only of the children who enter from then on. While the preparation is still ahead it will take everybody along.
func schoolDue(ctx context.Context, tx pgx.Tx, today time.Time, r rules, y schoolyear.Year, prepared time.Time) ([]*confirmation, error) {
	if prepared.IsZero() && !r.dueFor(y).Before(r.since) {
		return nil, nil
	}
	day := today
	if y.First.After(day) {
		day = y.First
	}
	here, _, err := attending.At(ctx, tx, day)
	if err != nil {
		return nil, err
	}
	students, days := attending.Days(here)
	rows, err := tx.Query(ctx, `
		SELECT s.student_id::text, s.first_name, s.last_name, s.birth_date, coalesce(m.commune_id::text, ''), coalesce(m.name, ''),
		       greatest((SELECT min(lower(n.active_period)) FROM student_enrollments n JOIN classes d USING (class_id) WHERE n.student_id = s.student_id AND d.academic_year_id = $3::uuid), s.entered_on, w.first_day),
		       (s.created_at AT TIME ZONE 'Europe/Zurich')::date
		FROM unnest($1::uuid[], $2::date[]) h (id, day) JOIN student_enrollments e ON e.student_id = h.id AND e.active_period @> h.day JOIN classes c ON c.class_id = e.class_id
		JOIN students s ON s.student_id = h.id LEFT JOIN student_entries w ON w.student_id = s.student_id
		LEFT JOIN student_communes k ON k.student_id = s.student_id LEFT JOIN communes m ON m.commune_id = k.commune_id
		WHERE c.academic_year_id = $3::uuid
		  AND NOT EXISTS (SELECT 1 FROM commune_confirmations x WHERE x.student_id = s.student_id AND x.kind = 'SCHOOL' AND x.academic_year_id = $3::uuid)`, students, days, y.ID)
	if err != nil {
		return nil, err
	}
	var out []*confirmation
	var birth *time.Time
	var starts, recorded time.Time
	var c confirmation
	_, err = pgx.ForEachRow(rows, []any{&c.student, &c.first, &c.last, &birth, &c.commune, &c.communeName, &starts, &recorded}, func() error {
		x := c
		x.kind, x.year = kindSchool, y
		if birth != nil {
			x.birth = *birth
		}
		x.entry = prepared.IsZero() || starts.After(prepared) && starts.After(y.First) || recorded.After(prepared)
		// Somebody whose first day is still ahead is no child of the school yet.
		if starts.After(day) || prepared.IsZero() && (starts.Before(r.since) || !starts.After(y.First)) {
			return nil
		}
		out = append(out, &x)
		return nil
	})
	return out, err
}

// exitDue are the confirmations of leaving: of a child with a last school day that somebody entered, and of one who did not come back after the end of a school year, but for one who
// left the last grade with it. A child with a later enrolment, in another class or still ahead, is not leaving: only the latest one counts. A last day before the school sent anything to communes, or longer than a year ago, is no concern of it.
func exitDue(ctx context.Context, tx pgx.Tx, today time.Time, r rules) ([]*confirmation, error) {
	_, left, err := attending.At(ctx, tx, today)
	if err != nil {
		return nil, err
	}
	school, err := schoolyear.ReadSettings(ctx, tx)
	if err != nil {
		return nil, err
	}
	gone := make([]string, 0, len(left))
	for id := range left {
		gone = append(gone, id)
	}
	from := today.AddDate(-1, 0, 0)
	if r.since.After(from) {
		from = r.since
	}
	rows, err := tx.Query(ctx, `
		WITH latest AS (SELECT DISTINCT ON (e.student_id) e.student_id, c.academic_year_id AS year, lower(e.active_period) AS since, upper(e.active_period) AS until, e.grade
		                FROM student_enrollments e JOIN classes c USING (class_id) ORDER BY e.student_id, lower(e.active_period) DESC)
		SELECT s.student_id::text, s.first_name, s.last_name, s.birth_date, coalesce(m.commune_id::text, ''), coalesce(m.name, ''), l.until - 1,
		       a.academic_year_id::text, a.name, lower(a.period), upper(a.period) - 1
		FROM latest l JOIN attending_years() y ON y.year = l.year JOIN released_years a ON a.academic_year_id = l.year JOIN students s ON s.student_id = l.student_id
		LEFT JOIN student_communes k ON k.student_id = s.student_id LEFT JOIN communes m ON m.commune_id = k.commune_id
		WHERE l.since <= $1::date AND (l.until < y.until OR l.student_id = ANY($2::uuid[]) AND (l.grade IS NULL OR l.grade < $3::int)) AND l.until - 1 >= $4::date
		  AND NOT EXISTS (SELECT 1 FROM commune_confirmations x WHERE x.student_id = s.student_id AND x.kind = 'EXIT' AND x.last_day = l.until - 1)`,
		command.ISO(today), gone, school.LastGrade, command.ISO(from))
	if err != nil {
		return nil, err
	}
	var out []*confirmation
	var birth *time.Time
	c := confirmation{kind: kindExit}
	_, err = pgx.ForEachRow(rows, []any{&c.student, &c.first, &c.last, &birth, &c.commune, &c.communeName, &c.lastDay, &c.year.ID, &c.year.Name, &c.year.First, &c.year.Last}, func() error {
		x := c
		if birth != nil {
			x.birth = *birth
		}
		out = append(out, &x)
		return nil
	})
	return out, err
}

// decided reads the confirmations that were finished or discarded, by sending ("" for the discarded ones), each by the names of the children.
func decided(ctx context.Context, tx pgx.Tx) (map[string][]*confirmation, error) {
	rows, err := tx.Query(ctx, `
		SELECT x.confirmation_id::text, coalesce(x.sending_id::text, ''), x.kind, x.last_day, s.student_id::text, s.first_name, s.last_name, s.birth_date, a.academic_year_id::text, a.name, coalesce(m.name, ''),
		       x.sent_at, coalesce(u.first_name || ' ' || u.last_name, '')
		FROM commune_confirmations x JOIN students s USING (student_id) JOIN academic_years a USING (academic_year_id)
		LEFT JOIN student_communes k ON k.student_id = s.student_id LEFT JOIN communes m ON m.commune_id = k.commune_id LEFT JOIN users u ON u.user_id = x.sent_by
		ORDER BY s.last_name COLLATE "und-x-icu", s.first_name COLLATE "und-x-icu", x.confirmation_id`)
	if err != nil {
		return nil, err
	}
	out := map[string][]*confirmation{}
	var sending string
	var last, birth *time.Time
	var c confirmation
	_, err = pgx.ForEachRow(rows, []any{&c.id, &sending, &c.kind, &last, &c.student, &c.first, &c.last, &birth, &c.year.ID, &c.year.Name, &c.communeName, &c.sent, &c.sentBy}, func() error {
		x := c
		if last != nil {
			x.lastDay = *last
		}
		if birth != nil {
			x.birth = *birth
		}
		out[sending] = append(out[sending], &x)
		return nil
	})
	return out, err
}

// markOwn marks what the caller may not work on.
func markOwn(ctx context.Context, tx pgx.Tx, now time.Time, p session.Principal, lists ...[]*confirmation) error {
	var ids []string
	for _, l := range lists {
		for _, c := range l {
			ids = append(ids, c.student)
		}
	}
	kept, err := people.KeptFromAhead(ctx, tx, command.Today(now), ids)
	for _, l := range lists {
		for _, c := range l {
			c.own = kept[c.student][p.UserID]
		}
	}
	return err
}

// ListConfirmations lists what is due, finished and discarded.
func (s *Communes) ListConfirmations(ctx context.Context, _ *corev1.ListConfirmationsRequest) (*corev1.ListConfirmationsResponse, error) {
	p, err := command.Principal(ctx)
	if err != nil {
		return nil, err
	}
	out := &corev1.ListConfirmationsResponse{}
	return out, s.run.Read(ctx, "listing the confirmations", func(tx pgx.Tx, now time.Time) error {
		r, err := readRules(ctx, tx, false)
		if err != nil {
			return err
		}
		today := command.Today(now)
		if out.On = r.on(); out.On {
			years, prepared, err := running(ctx, tx, today)
			if err != nil {
				return err
			}
			var next time.Time
			for _, y := range years {
				if day := r.dueFor(y); prepared[y.ID].IsZero() && day.After(today) && (next.IsZero() || day.Before(next)) {
					next = day
				}
			}
			out.NextDay = command.WireDay(next)
		}
		due, err := dueNow(ctx, tx, today, r)
		if err != nil {
			return err
		}
		done, err := decided(ctx, tx)
		if err != nil {
			return err
		}
		lists := [][]*confirmation{due}
		for _, l := range done {
			lists = append(lists, l)
		}
		if err := markOwn(ctx, tx, now, p, lists...); err != nil {
			return err
		}
		for _, c := range done[""] {
			out.Discarded = append(out.Discarded, c.proto())
		}
		communes, err := readCommunes(ctx, tx)
		if err != nil {
			return err
		}
		group := func(id, name string) *corev1.CommuneConfirmations {
			at := slices.IndexFunc(out.Communes, func(g *corev1.CommuneConfirmations) bool { return g.CommuneId == id && g.Name == name })
			if at < 0 {
				at, out.Communes = len(out.Communes), append(out.Communes, &corev1.CommuneConfirmations{CommuneId: id, Name: name})
			}
			return out.Communes[at]
		}
		group("", "")
		for _, c := range communes {
			group(c.id, c.name)
		}
		for _, c := range due {
			g := group(c.commune, c.communeName)
			g.Due = append(g.Due, c.proto())
		}
		rows, err := tx.Query(ctx, `SELECT d.sending_id::text, coalesce(c.commune_id::text, ''), coalesce(c.name, d.commune_name), d.finished_at,
			coalesce(u.first_name || ' ' || u.last_name, '') FROM commune_sendings d LEFT JOIN communes c USING (commune_id) LEFT JOIN users u ON u.user_id = d.finished_by ORDER BY d.finished_at DESC, d.sending_id DESC`)
		if err != nil {
			return err
		}
		var id, commune, name, by string
		var finished time.Time
		if _, err := pgx.ForEachRow(rows, []any{&id, &commune, &name, &finished, &by}, func() error {
			if len(done[id]) == 0 { // every child of it is kept from the reader
				return nil
			}
			x := &corev1.CommuneSending{Id: id, FinishedAt: timestamppb.New(finished), FinishedBy: by}
			for _, c := range done[id] {
				x.Confirmations = append(x.Confirmations, c.proto())
			}
			g := group(commune, name)
			g.Sendings = append(g.Sendings, x)
			return nil
		}); err != nil {
			return err
		}
		out.Communes = slices.DeleteFunc(out.Communes, func(g *corev1.CommuneConfirmations) bool { return len(g.Due)+len(g.Sendings) == 0 })
		return nil
	})
}

// pick finds what the caller saw among what is due; ABORTED "stale" for something else.
func pick(due []*confirmation, items []*corev1.Confirmation) ([]*confirmation, error) {
	out := make([]*confirmation, 0, len(items))
	for _, x := range items {
		want, err := asked(x)
		if err != nil {
			return nil, err
		}
		at := slices.IndexFunc(due, func(c *confirmation) bool { return c.name() == want.name() })
		if at < 0 || due[at].fingerprint() != x.GetFingerprint() || slices.Contains(out, due[at]) {
			return nil, command.Stale()
		}
		out = append(out, due[at])
	}
	return out, nil
}

// letterTo puts the letter of a confirmation together: for the commune, or with a household the copy for the parents.
func (s *Service) letterTo(ctx context.Context, tx pgx.Tx, now time.Time, p session.Principal, r rules, c *confirmation, to *commune, home households.Household) (*draft, error) {
	d, err := s.compose(ctx, tx, now, p, &corev1.GetLetterDraftRequest{StudentId: c.student, TemplateId: r.template(c.kind), YearId: c.year.ID, GuardianIds: guardianIDs(home.Guardians)}, confirming{c, to})
	if err != nil {
		return nil, err
	}
	switch open := d.answer.Open; {
	case slices.Contains(open, "signer"):
		return nil, command.Refused("signer")
	case slices.Contains(open, "values") || slices.Contains(open, "address"):
		return nil, command.Refused("missing")
	}
	return d, nil
}

// FinishConfirmations finishes confirmations of one commune: from now on nothing changes the letters.
func (s *Communes) FinishConfirmations(ctx context.Context, req *corev1.FinishConfirmationsRequest) (*corev1.FinishConfirmationsResponse, error) {
	if n := len(req.GetItems()); n == 0 || n > maxItems {
		return nil, command.Invalid("items")
	}
	out := &corev1.FinishConfirmationsResponse{}
	return out, s.change(ctx, req.GetIdempotencyKey(), "FinishConfirmations", out, func(tx pgx.Tx, now time.Time, p session.Principal) error {
		if s.keys == nil {
			return errKeys
		}
		r, err := readRules(ctx, tx, true)
		if err != nil {
			return err
		}
		communes, err := readCommunes(ctx, tx)
		if err != nil {
			return err
		}
		at := slices.IndexFunc(communes, func(c commune) bool { return c.id == command.Canonical(req.GetCommuneId()) })
		if at < 0 {
			return command.Missing("commune")
		}
		to := communes[at]
		today := command.Today(now)
		due, err := dueNow(ctx, tx, today, r)
		if err != nil {
			return err
		}
		list, err := pick(due, req.GetItems())
		if err != nil {
			return err
		}
		if err := tx.QueryRow(ctx, `INSERT INTO commune_sendings (commune_id, commune_name, letters, finished_at, finished_by)
			VALUES ($1::uuid, $2, $3, $4, $5::uuid) RETURNING sending_id::text`, to.id, to.name, len(list), now, p.UserID).Scan(&out.SendingId); err != nil {
			return err
		}
		for _, c := range list {
			if c.commune != to.id {
				return command.Refused("missing")
			}
			var id string
			if err := tx.QueryRow(ctx, `INSERT INTO commune_confirmations (student_id, kind, academic_year_id, last_day, sending_id, decided_at, decided_by)
				VALUES ($1::uuid, $2, $3::uuid, nullif($4, '')::date, $5::uuid, $6, $7::uuid) RETURNING confirmation_id::text`,
				c.student, c.kind, c.year.ID, dateText(c.lastDay), out.SendingId, now, p.UserID).Scan(&id); err != nil {
				return err
			}
			d, err := s.letterTo(ctx, tx, now, p, r, c, &to, households.Household{})
			if err != nil {
				return err
			}
			if _, err := s.store(ctx, tx, now, p, d, id); err != nil {
				return err
			}
			homes, err := households.Of(ctx, tx, today, c.student)
			if err != nil {
				return err
			}
			for _, h := range homes {
				if d, err = s.letterTo(ctx, tx, now, p, r, c, nil, h); err != nil {
					return err
				}
				if _, err := s.store(ctx, tx, now, p, d, id); err != nil {
					return err
				}
			}
			if err := logConfirmation(ctx, tx, now, p, c.student, "confirmation_finished", "", to.name); err != nil {
				return err
			}
		}
		return changed(ctx, tx, now)
	})
}

// takeBack makes the confirmations of a condition on c (commune_confirmations) and d (commune_sendings) due again as long as they are not sent, with their letters but for a copy that
// somebody has already. The caller holds the rules, under which something is noted as sent too.
func takeBack(ctx context.Context, tx pgx.Tx, where string, args ...any) error {
	rows, err := tx.Query(ctx, `SELECT c.confirmation_id::text, d.sending_id::text FROM commune_confirmations c JOIN commune_sendings d USING (sending_id) WHERE c.sent_at IS NULL AND `+where, args...)
	if err != nil {
		return err
	}
	var id, sending string
	var ids, sendings []string
	if _, err := pgx.ForEachRow(rows, []any{&id, &sending}, func() error {
		ids, sendings = append(ids, id), append(sendings, sending)
		return nil
	}); err != nil || len(ids) == 0 {
		return err
	}
	for _, x := range []struct {
		sql  string
		args []string
	}{
		{`DELETE FROM letters l WHERE l.confirmation_id = ANY($1::uuid[]) AND NOT EXISTS (SELECT 1 FROM letter_recipients r WHERE r.letter_id = l.letter_id AND r.sent_at IS NOT NULL)`, ids},
		{`DELETE FROM commune_confirmations WHERE confirmation_id = ANY($1::uuid[])`, ids},
		{`DELETE FROM commune_sendings d WHERE d.sending_id = ANY($1::uuid[]) AND NOT EXISTS (SELECT 1 FROM commune_confirmations c WHERE c.sending_id = d.sending_id)`, sendings},
		{`UPDATE commune_sendings d SET letters = (SELECT count(*) FROM commune_confirmations c WHERE c.sending_id = d.sending_id) WHERE d.sending_id = ANY($1::uuid[])`, sendings},
	} {
		if _, err := tx.Exec(ctx, x.sql, x.args); err != nil {
			return err
		}
	}
	return nil
}

// MarkConfirmationsSent notes that the office sent a sending, or the confirmation of one child in it, and gives the parents their copies. Nothing goes to the commune from here.
func (s *Communes) MarkConfirmationsSent(ctx context.Context, req *corev1.MarkConfirmationsSentRequest) (*corev1.MarkConfirmationsSentResponse, error) {
	var only *confirmation
	if req.Item != nil {
		var err error
		if only, err = asked(req.Item); err != nil {
			return nil, err
		}
	}
	out := &corev1.MarkConfirmationsSentResponse{}
	return out, s.change(ctx, req.GetIdempotencyKey(), "MarkConfirmationsSent", out, func(tx pgx.Tx, now time.Time, p session.Principal) error {
		if _, err := readRules(ctx, tx, true); err != nil {
			return err
		}
		id := command.Canonical(req.GetSendingId())
		var commune string
		if err := tx.QueryRow(ctx, `SELECT commune_name FROM commune_sendings WHERE sending_id = nullif($1, '')::uuid`, id).Scan(&commune); errors.Is(err, pgx.ErrNoRows) {
			return command.Missing("sending")
		} else if err != nil {
			return err
		}
		all, err := decided(ctx, tx)
		if err != nil {
			return err
		}
		list := all[id]
		if only != nil {
			if list = slices.DeleteFunc(list, func(c *confirmation) bool { return c.name() != only.name() }); len(list) == 0 {
				return command.Stale()
			}
		}
		if list = slices.DeleteFunc(list, func(c *confirmation) bool { return c.sent != nil }); len(list) == 0 {
			return command.Refused("out")
		}
		if err := markOwn(ctx, tx, now, p, list); err != nil {
			return err
		}
		if slices.ContainsFunc(list, func(c *confirmation) bool { return c.own }) {
			return errDenied
		}
		return s.sent(ctx, tx, now, p, commune, list)
	})
}

// sent notes that confirmations of a sending are with the commune, by whom and when, and gives the parents their copies.
func (s *Service) sent(ctx context.Context, tx pgx.Tx, now time.Time, p session.Principal, commune string, list []*confirmation) error {
	var ids, students []string
	for _, c := range list {
		ids, students = append(ids, c.id), append(students, c.student)
		if err := logConfirmation(ctx, tx, now, p, c.student, "confirmation_sent", "", commune); err != nil {
			return err
		}
	}
	if _, err := tx.Exec(ctx, `UPDATE commune_confirmations SET sent_at = $2, sent_by = nullif($3, '')::uuid WHERE confirmation_id = ANY($1::uuid[])`, ids, now, p.UserID); err != nil {
		return err
	}
	copies, err := read(ctx, tx, `NOT l.for_commune AND l.confirmation_id = ANY($1::uuid[])`, ids)
	if err != nil {
		return err
	}
	slices.Sort(students)
	may, err := readers(ctx, tx, now, slices.Compact(students)...)
	if err != nil {
		return err
	}
	_, err = deliver(ctx, tx, now, p, may, copies...)
	return err
}

// SettleConfirmation discards a confirmation that is due, or makes one due again.
func (s *Communes) SettleConfirmation(ctx context.Context, req *corev1.SettleConfirmationRequest) (*corev1.SettleConfirmationResponse, error) {
	want, err := asked(req.GetItem())
	if err != nil {
		return nil, err
	}
	out := &corev1.SettleConfirmationResponse{}
	return out, s.change(ctx, req.GetIdempotencyKey(), "SettleConfirmation", out, func(tx pgx.Tx, now time.Time, p session.Principal) error {
		r, err := readRules(ctx, tx, true)
		if err != nil {
			return err
		}
		if err := keeps(ctx, tx, now, p, about{student: want.student}); err != nil {
			return err
		}
		field, values := "confirmation_discarded", []any{want.student, want.kind, want.year.ID, dateText(want.lastDay)}
		if req.GetRestore() {
			field = "confirmation_restored"
			var id, sending string
			var sent bool
			err := tx.QueryRow(ctx, `SELECT x.confirmation_id::text, coalesce(x.sending_id::text, ''), x.sent_at IS NOT NULL FROM commune_confirmations x
				WHERE x.student_id = $1::uuid AND x.kind = $2 AND x.academic_year_id = $3::uuid AND x.last_day IS NOT DISTINCT FROM nullif($4, '')::date`, values...).Scan(&id, &sending, &sent)
			switch {
			case errors.Is(err, pgx.ErrNoRows):
				return command.Stale()
			case err != nil:
				return err
			case sending == "":
				_, err = tx.Exec(ctx, `DELETE FROM commune_confirmations WHERE confirmation_id = $1::uuid`, id)
			case sent:
				return command.Refused("out")
			default:
				err = takeBack(ctx, tx, `c.confirmation_id = $1::uuid`, id)
			}
			if err != nil {
				return err
			}
		} else {
			due, err := dueNow(ctx, tx, command.Today(now), r)
			if err != nil {
				return err
			}
			if !slices.ContainsFunc(due, func(c *confirmation) bool { return c.name() == want.name() }) {
				return command.Stale()
			}
			if _, err := tx.Exec(ctx, `INSERT INTO commune_confirmations (student_id, kind, academic_year_id, last_day, decided_at, decided_by) VALUES ($1::uuid, $2, $3::uuid, nullif($4, '')::date, $5, $6::uuid)`,
				append(values, now, p.UserID)...); err != nil {
				return err
			}
		}
		if err := logConfirmation(ctx, tx, now, p, want.student, field, "", ""); err != nil {
			return err
		}
		return changed(ctx, tx, now)
	})
}

// OpenConfirmations streams the letters of a sending as one file, or a confirmation that is due as it would be finished now. Each opening stands in the audit trail.
func (s *Communes) OpenConfirmations(req *corev1.OpenConfirmationsRequest, stream grpc.ServerStreamingServer[corev1.OpenConfirmationsResponse]) error {
	ctx := stream.Context()
	p, err := command.Principal(ctx)
	if err != nil {
		return err
	}
	var name string
	var file []byte
	err = pgx.BeginFunc(ctx, s.run.Pool, func(tx pgx.Tx) (err error) {
		now := s.clock.Now()
		if x := req.GetDue(); x != nil {
			name, file, err = s.preview(ctx, tx, now, p, x)
			return err
		}
		id := command.Canonical(req.GetSendingId())
		var commune string
		var expected int
		if err := tx.QueryRow(ctx, `SELECT commune_name, letters FROM commune_sendings WHERE sending_id = nullif($1, '')::uuid`, id).Scan(&commune, &expected); errors.Is(err, pgx.ErrNoRows) {
			return command.Missing("sending")
		} else if err != nil {
			return err
		}
		files, err := s.filesOf(ctx, tx, id)
		if err != nil {
			return err
		}
		if len(files) != expected {
			return command.Refused("incomplete")
		}
		var students []string
		var pages [][]byte
		for _, f := range files {
			students, pages = append(students, f.student), append(pages, f.pdf)
		}
		kept, err := people.KeptFromAhead(ctx, tx, command.Today(now), students)
		if err != nil {
			return err
		}
		if slices.ContainsFunc(students, func(id string) bool { return kept[id][p.UserID] }) {
			return errDenied
		}
		name = fileName(say(i18n.DeCH, i18n.CommuneFile, "commune", commune), files[0].written)
		if file, err = pdf.Merge(pages, pdf.About{Title: say(i18n.DeCH, i18n.CommuneFile, "commune", commune), Language: string(i18n.DeCH)}); err != nil {
			return err
		}
		return logCommunes(ctx, tx, now, p, "confirmations_opened", "", commune)
	})
	if err != nil {
		return s.run.Done("opening confirmations", err)
	}
	return lists.Pieces(file, func(b []byte) error {
		return stream.Send(&corev1.OpenConfirmationsResponse{File: &corev1.ListFile{FileName: name, Data: b}})
	})
}

// preview prints a confirmation that is due.
func (s *Communes) preview(ctx context.Context, tx pgx.Tx, now time.Time, p session.Principal, x *corev1.Confirmation) (string, []byte, error) {
	r, err := readRules(ctx, tx, false)
	if err != nil {
		return "", nil, err
	}
	due, err := dueNow(ctx, tx, command.Today(now), r)
	if err != nil {
		return "", nil, err
	}
	list, err := pick(due, []*corev1.Confirmation{x})
	if err != nil {
		return "", nil, err
	}
	communes, err := readCommunes(ctx, tx)
	if err != nil {
		return "", nil, err
	}
	at := slices.IndexFunc(communes, func(c commune) bool { return c.id == list[0].commune })
	if at < 0 {
		return "", nil, command.Refused("missing")
	}
	d, err := s.letterTo(ctx, tx, now, p, r, list[0], &communes[at], households.Household{})
	if err != nil {
		return "", nil, err
	}
	file, err := s.print(ctx, tx, d)
	if err != nil {
		return "", nil, err
	}
	return fileName(d.name, d.dated), file, logConfirmation(ctx, tx, now, p, d.student, "confirmation_opened", "", communes[at].name)
}

// communeFile is the letter of a child to the commune.
type communeFile struct {
	student, name string // name is that of the file: the template and the child
	written       time.Time
	pdf           []byte
}

// filesOf opens the letters of a sending to the commune, by the names of the children.
func (s *Service) filesOf(ctx context.Context, tx pgx.Tx, sending string) ([]communeFile, error) {
	rows, err := tx.Query(ctx, `
		SELECT l.letter_id::text, s.student_id::text, l.name || ' ' || s.first_name || ' ' || s.last_name, l.dated_on, l.pdf_sealed
		FROM commune_confirmations c JOIN letters l ON l.confirmation_id = c.confirmation_id AND l.for_commune JOIN students s ON s.student_id = c.student_id
		WHERE c.sending_id = $1::uuid ORDER BY s.last_name COLLATE "und-x-icu", s.first_name COLLATE "und-x-icu", l.letter_id`, sending)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (f communeFile, err error) {
		var id string
		var stored []byte
		if err = r.Scan(&id, &f.student, &f.name, &f.written, &stored); err == nil {
			f.pdf, err = s.unseal(stored, id, "pdf")
		}
		return f, err
	})
}

// prepare gives the office the confirmations of the school years whose day has come, once each: what is due is computed (dueNow), so this writes that it was done and tells the office
// once, however many years and children there are. The caller holds the rules.
func (s *Service) prepare(ctx context.Context, tx pgx.Tx, now time.Time, r rules) error {
	if !r.on() {
		return nil
	}
	today := command.Today(now)
	years, prepared, err := running(ctx, tx, today)
	if err != nil {
		return err
	}
	fresh := map[string]bool{}
	for _, y := range years {
		if day := r.dueFor(y); !prepared[y.ID].IsZero() || day.After(today) || day.Before(r.since) {
			continue
		}
		if _, err := tx.Exec(ctx, `INSERT INTO commune_preparations (academic_year_id, prepared_on) VALUES ($1::uuid, $2::date)`, y.ID, command.ISO(today)); err != nil {
			return err
		}
		fresh[y.ID] = true
		if err := logCommunes(ctx, tx, now, session.Principal{}, "confirmations_prepared", "", y.Name); err != nil {
			return err
		}
	}
	if len(fresh) == 0 {
		return nil
	}
	due, err := dueNow(ctx, tx, today, r)
	if err != nil {
		return err
	}
	if slices.ContainsFunc(due, func(c *confirmation) bool { return fresh[c.year.ID] }) {
		office, err := officeOf(ctx, tx, now)
		if err != nil {
			return err
		}
		batch := notify.NewBatch("", now)
		if _, err := batch.Add(ctx, tx, notify.Notice{Kind: KindPrepared, SubjectKind: notify.SubjectAccount}, office...); err != nil {
			return err
		}
		if err := batch.Close(ctx, tx); err != nil {
			return err
		}
	}
	return changed(ctx, tx, now)
}
