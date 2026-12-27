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
	wanted               bool // the school asks for it when the commune heard nothing; of one that is true now
	runs                 bool // the school sends confirmations, and the school year is not over; of one of school that is true now

	// Of one that was decided.
	finished bool       // it belongs to a sending; otherwise it was discarded
	says     string     // its fingerprint when it was finished
	to       string     // the commune it was decided for
	at       time.Time  // when that was
	sent     *time.Time // when it went to the commune; nil: not yet
	sentBy   string
	letter   bool // its letter is still there
	outdated bool // it is finished, not sent, and not true any more
}

// open reports whether it can be noted as sent.
func (c *confirmation) open() bool { return c.finished && c.sent == nil && !c.outdated }

// inFile reports whether its letter is in the PDF for the caller (markOwn).
func (c *confirmation) inFile() bool { return c.letter && !c.outdated && !c.own }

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
		YearName: c.year.Name, BirthDate: command.WireDay(c.birth), Entry: c.entry, Own: c.own, CommuneName: c.communeName, SentBy: c.sentBy, Outdated: c.outdated}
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

// preparations are the days on which the confirmations of the school years were prepared.
func preparations(ctx context.Context, tx pgx.Tx) (map[string]time.Time, error) {
	rows, err := tx.Query(ctx, `SELECT academic_year_id::text, prepared_on FROM commune_preparations`)
	if err != nil {
		return nil, err
	}
	prepared := map[string]time.Time{}
	var id string
	var on time.Time
	_, err = pgx.ForEachRow(rows, []any{&id, &on}, func() error { prepared[id] = on; return nil })
	return prepared, err
}

// runs reports whether a school year is released and not over.
func runs(y schoolyear.Known, today time.Time) bool { return y.Released && !y.Last.Before(today) }

// standing is where the confirmations stand on a day: what is due, by the names of the children, and what was decided, by sending ("" for what was discarded).
type standing struct {
	due  []*confirmation
	done map[string][]*confirmation
}

// stand is the one answer to what holds now. It works out what is true of every child (schoolTrue, exitTrue) and compares it with what the commune heard last (heard): what differs is
// due, unless it is finished and waits, or was discarded. What is finished, not sent and not true any more is outdated. Nothing of it is stored (REQ-CUST-COMM-036, -038).
func stand(ctx context.Context, tx pgx.Tx, today time.Time, r rules) (*standing, error) {
	done, err := decided(ctx, tx)
	if err != nil {
		return nil, err
	}
	of := map[string][]*confirmation{} // by child
	years, leaving, told := map[string]bool{}, []string{}, map[string]heard{}
	for _, list := range done {
		for _, c := range list {
			of[c.student] = append(of[c.student], c)
			if c.finished && c.sent == nil {
				if c.kind == kindExit {
					leaving = append(leaving, c.student)
				} else {
					years[c.year.ID] = true
				}
			}
		}
	}
	for id, list := range of {
		if told[id] = lastHeard(list); r.on() && told[id].leaves() {
			leaving = append(leaving, id)
		}
	}
	out := &standing{done: done}
	if !r.on() && len(years)+len(leaving) == 0 {
		return out, nil
	}
	all, err := schoolyear.All(ctx, tx)
	if err != nil {
		return nil, err
	}
	prepared, err := preparations(ctx, tx)
	if err != nil {
		return nil, err
	}
	holds, err := exitTrue(ctx, tx, today, r, leaving)
	if err != nil {
		return nil, err
	}
	for _, y := range all {
		if years[y.ID] || r.on() && runs(y, today) {
			more, err := schoolTrue(ctx, tx, today, r, y, prepared[y.ID])
			if err != nil {
				return nil, err
			}
			holds = append(holds, more...)
		}
	}
	leaves, said := map[string]bool{}, map[string]bool{}
	for _, c := range holds {
		said[c.fingerprint()] = true
		leaves[c.student] = leaves[c.student] || c.kind == kindExit
	}
	for _, list := range done {
		for _, c := range list {
			c.outdated = c.finished && c.sent == nil && (!said[c.says] || c.over(told[c.student], leaves[c.student]))
		}
	}
	var ids []string
	for _, c := range holds {
		if r.on() && c.news(told[c.student], leaves[c.student], today) && !c.settled(of[c.student], told[c.student], leaves[c.student]) {
			out.due, ids = append(out.due, c), append(ids, c.student)
		}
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
	slices.SortStableFunc(out.due, func(a, b *confirmation) int { return place[a.student] - place[b.student] })
	return out, nil
}

// heard is what the commune heard last about a child, by what went out: nothing, that she leaves (left without schools), or that she goes to the school (schools).
type heard struct {
	left    *confirmation   // the last one of leaving
	schools []*confirmation // those of school that were decided after it went out, or all without one
}

// leaves reports whether the last thing is that she leaves.
func (h heard) leaves() bool { return h.left != nil && len(h.schools) == 0 }

// lastHeard goes by when a confirmation of school was decided, not by the order in which the office noted what it sent: one that is older than the one of leaving says nothing new.
func lastHeard(list []*confirmation) heard {
	var h heard
	for _, x := range list {
		if x.kind == kindExit && x.sent != nil && (h.left == nil || x.sent.After(*h.left.sent) || x.sent.Equal(*h.left.sent) && x.at.After(h.left.at)) {
			h.left = x
		}
	}
	for _, x := range list {
		if x.kind == kindSchool && x.sent != nil && (h.left == nil || x.at.After(*h.left.sent)) {
			h.schools = append(h.schools, x)
		}
	}
	return h
}

// news reports whether a confirmation that is true says something else than the commune heard last. Whether the school asks for it at all (wanted) counts only where the commune heard
// nothing it could differ from: nothing about this school year, or of leaving nothing yet.
func (c *confirmation) news(h heard, leaves bool, today time.Time) bool {
	if c.kind == kindExit {
		return h.leaves() && !h.left.lastDay.Equal(c.lastDay) || !h.leaves() && c.wanted
	}
	if h.leaves() && !leaves && c.runs && !c.year.First.After(today) {
		return true
	}
	if h.leaves() && h.left.year.ID == c.year.ID {
		return false
	}
	of := slices.DeleteFunc(slices.Clone(h.schools), func(x *confirmation) bool { return x.year.ID != c.year.ID })
	if len(of) == 0 {
		return c.wanted
	}
	// The commune that heard it is no commune of the child any more, or was removed (to is empty then).
	return c.runs && !slices.ContainsFunc(of, func(x *confirmation) bool { return x.to != "" && x.to == c.commune })
}

// settled reports whether the office decided about a confirmation that is news already: the same is finished and waits, or it was discarded and that still counts, one of school only for
// the commune it was meant for.
func (c *confirmation) settled(list []*confirmation, h heard, leaves bool) bool {
	return slices.ContainsFunc(list, func(x *confirmation) bool {
		return x.sent == nil && x.name() == c.name() && !x.outdated && (c.kind == kindExit || x.to == c.commune) && !x.over(h, leaves)
	})
}

// over reports whether what was finished or discarded, and did not go out, does not count any more, because the commune heard something else since: one of school when one of leaving
// went out, unless the child leaves now (leaves); one of leaving that was discarded when one of school that is newer went out, or one with another last day.
func (c *confirmation) over(h heard, leaves bool) bool {
	since := h.left != nil && h.left.sent.After(c.at)
	if c.kind == kindSchool {
		return since && !leaves
	}
	return !c.finished && (since && !h.left.lastDay.Equal(c.lastDay) || slices.ContainsFunc(h.schools, func(x *confirmation) bool { return x.at.After(c.at) }))
}

// schoolTrue are the confirmations of school of a year that are true on the day: of every child who goes to the school then, or went to it on the last day of a year that is over.
// They are wanted once the year was prepared, also for one who came later; where the day was already over when the school set it, only of the children who enter from then on.
// While the preparation is still ahead it will take everybody along. Who comes back during the year enters anew.
func schoolTrue(ctx context.Context, tx pgx.Tx, today time.Time, r rules, y schoolyear.Known, prepared time.Time) ([]*confirmation, error) {
	day := today
	if y.First.After(day) {
		day = y.First
	} else if y.Last.Before(day) {
		day = y.Last
	}
	here, _, err := attending.At(ctx, tx, day)
	if err != nil {
		return nil, err
	}
	students, days := attending.Days(here)
	rows, err := tx.Query(ctx, `
		WITH n AS MATERIALIZED (SELECT e.student_id, e.active_period, lag(upper(e.active_period)) OVER (PARTITION BY e.student_id ORDER BY lower(e.active_period)) AS before
		                        FROM student_enrollments e JOIN classes c USING (class_id) WHERE c.academic_year_id = $3::uuid),
		came AS (SELECT student_id, max(lower(active_period)) AS day FROM n WHERE lower(active_period) <= $4::date AND (before IS NULL OR before < lower(active_period)) GROUP BY student_id)
		SELECT s.student_id::text, s.first_name, s.last_name, s.birth_date, coalesce(m.commune_id::text, ''), coalesce(m.name, ''), greatest(a.day, s.entered_on, w.first_day),
		       (s.created_at AT TIME ZONE 'Europe/Zurich')::date
		FROM unnest($1::uuid[], $2::date[]) h (id, day) JOIN student_enrollments e ON e.student_id = h.id AND e.active_period @> h.day JOIN classes c ON c.class_id = e.class_id
		JOIN students s ON s.student_id = h.id JOIN came a ON a.student_id = s.student_id LEFT JOIN student_entries w ON w.student_id = s.student_id
		LEFT JOIN student_communes k ON k.student_id = s.student_id LEFT JOIN communes m ON m.commune_id = k.commune_id
		WHERE c.academic_year_id = $3::uuid`, students, days, y.ID, command.ISO(day))
	if err != nil {
		return nil, err
	}
	asks := r.on() && runs(y, today) && (!prepared.IsZero() || r.dueFor(y.Year).Before(r.since))
	var out []*confirmation
	var birth *time.Time
	var starts, recorded time.Time
	var c confirmation
	_, err = pgx.ForEachRow(rows, []any{&c.student, &c.first, &c.last, &birth, &c.commune, &c.communeName, &starts, &recorded}, func() error {
		if starts.After(day) { // somebody whose first day is still ahead is no child of the school yet
			return nil
		}
		x := c
		x.kind, x.year, x.runs = kindSchool, y.Year, r.on() && runs(y, today)
		if birth != nil {
			x.birth = *birth
		}
		x.entry = prepared.IsZero() || starts.After(prepared) && starts.After(y.First) || recorded.After(prepared)
		x.wanted = asks && (!prepared.IsZero() || !starts.Before(r.since) && starts.After(y.First))
		out = append(out, &x)
		return nil
	})
	return out, err
}

// exitTrue are the confirmations of leaving that are true on the day: of a child with a last school day that somebody entered, and of one who did not come back after the end of a
// school year. A child with a later enrolment, in another class or still ahead, is not leaving: only the latest one counts. None is wanted for who leaves the last grade within the
// last month of the school year, which is its regular end, nor for a last day before the school sent anything to communes, or longer than a year ago. known are the
// children with one that is finished and not sent, or whose commune heard last that she leaves, however long ago she left.
func exitTrue(ctx context.Context, tx pgx.Tx, today time.Time, r rules, known []string) ([]*confirmation, error) {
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
		       a.academic_year_id::text, a.name, lower(a.period), upper(a.period) - 1,
		       l.until > $4::date AND NOT (coalesce(l.grade, 0) >= $3::int AND l.until > (upper(a.period) - interval '1 month')::date)
		FROM latest l JOIN attending_years() y ON y.year = l.year JOIN released_years a ON a.academic_year_id = l.year JOIN students s ON s.student_id = l.student_id
		LEFT JOIN student_communes k ON k.student_id = s.student_id LEFT JOIN communes m ON m.commune_id = k.commune_id
		WHERE l.since <= $1::date AND (l.until < y.until OR l.student_id = ANY($2::uuid[])) AND (l.until > $4::date OR l.student_id = ANY($5::uuid[]))`,
		command.ISO(today), gone, school.LastGrade, command.ISO(from), known)
	if err != nil {
		return nil, err
	}
	var out []*confirmation
	var birth *time.Time
	c := confirmation{kind: kindExit}
	_, err = pgx.ForEachRow(rows, []any{&c.student, &c.first, &c.last, &birth, &c.commune, &c.communeName, &c.lastDay, &c.year.ID, &c.year.Name, &c.year.First, &c.year.Last, &c.wanted}, func() error {
		x := c
		if birth != nil {
			x.birth = *birth
		}
		x.wanted = x.wanted && r.on()
		out = append(out, &x)
		return nil
	})
	return out, err
}

// decided reads the confirmations that were finished or discarded, by sending ("" for the discarded ones), each by the names of the children.
func decided(ctx context.Context, tx pgx.Tx) (map[string][]*confirmation, error) {
	rows, err := tx.Query(ctx, `
		SELECT x.confirmation_id::text, coalesce(x.sending_id::text, ''), x.kind, x.last_day, s.student_id::text, s.first_name, s.last_name, s.birth_date, a.academic_year_id::text, a.name, coalesce(m.name, ''),
		       x.sent_at, coalesce(u.first_name || ' ' || u.last_name, ''), x.says, coalesce(x.commune_id::text, ''), x.decided_at,
		       l.letter_id IS NOT NULL
		FROM commune_confirmations x JOIN students s USING (student_id) JOIN academic_years a USING (academic_year_id)
		LEFT JOIN student_communes k ON k.student_id = s.student_id LEFT JOIN communes m ON m.commune_id = k.commune_id LEFT JOIN users u ON u.user_id = x.sent_by
		LEFT JOIN letters l ON l.confirmation_id = x.confirmation_id
		ORDER BY s.last_name COLLATE "und-x-icu", s.first_name COLLATE "und-x-icu", x.confirmation_id`)
	if err != nil {
		return nil, err
	}
	out := map[string][]*confirmation{}
	var sending string
	var last, birth *time.Time
	var c confirmation
	_, err = pgx.ForEachRow(rows, []any{&c.id, &sending, &c.kind, &last, &c.student, &c.first, &c.last, &birth, &c.year.ID, &c.year.Name, &c.communeName, &c.sent, &c.sentBy, &c.says, &c.to, &c.at, &c.letter}, func() error {
		x := c
		x.finished = sending != ""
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
			years, err := schoolyear.All(ctx, tx)
			if err != nil {
				return err
			}
			prepared, err := preparations(ctx, tx)
			if err != nil {
				return err
			}
			var next time.Time
			for _, y := range years {
				if day := r.dueFor(y.Year); runs(y, today) && prepared[y.ID].IsZero() && day.After(today) && (next.IsZero() || day.Before(next)) {
					next = day
				}
			}
			out.NextDay = command.WireDay(next)
		}
		have, err := stand(ctx, tx, today, r)
		if err != nil {
			return err
		}
		due, done := have.due, have.done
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
				if x.Confirmations = append(x.Confirmations, c.proto()); c.inFile() {
					x.Letters++
				} else if !c.outdated {
					x.Missing++
				}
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

// letterTo puts the letter of a confirmation to a commune together.
func (s *Service) letterTo(ctx context.Context, tx pgx.Tx, now time.Time, p session.Principal, r rules, c *confirmation, to *commune, logo *logo) (*draft, error) {
	d, err := s.compose(ctx, tx, now, p, &corev1.GetLetterDraftRequest{StudentId: c.student, TemplateId: r.template(c.kind), YearId: c.year.ID}, confirming{about: c, to: to, logo: logo})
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
		have, err := stand(ctx, tx, command.Today(now), r)
		if err != nil {
			return err
		}
		list, err := pick(have.due, req.GetItems())
		if err != nil {
			return err
		}
		if err := tx.QueryRow(ctx, `INSERT INTO commune_sendings (commune_id, commune_name, finished_at, finished_by)
			VALUES ($1::uuid, $2, $3, $4::uuid) RETURNING sending_id::text`, to.id, to.name, now, p.UserID).Scan(&out.SendingId); err != nil {
			return err
		}
		logo := &logo{}
		for _, c := range list {
			if c.commune != to.id {
				return command.Refused("missing")
			}
			if err := c.decide(ctx, tx, now, p, out.SendingId); err != nil {
				return err
			}
			d, err := s.letterTo(ctx, tx, now, p, r, c, &to, logo)
			if err != nil {
				return err
			}
			if _, err := s.store(ctx, tx, now, p, d, c.id); err != nil {
				return err
			}
			if err := logConfirmation(ctx, tx, now, p, c.student, "confirmation_finished", "", to.name); err != nil {
				return err
			}
		}
		return changed(ctx, tx, now)
	})
}

// decide stores that a confirmation that is due is finished in a sending, or discarded without one. It takes the place of what was decided about the same child, kind and year and did
// not go out: the page shows that until then.
func (c *confirmation) decide(ctx context.Context, tx pgx.Tx, now time.Time, p session.Principal, sending string) error {
	const same = `c.student_id = $1::uuid AND c.kind = $2 AND c.academic_year_id = $3::uuid`
	if err := takeBack(ctx, tx, same, c.student, c.kind, c.year.ID); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `DELETE FROM commune_confirmations c WHERE c.sending_id IS NULL AND `+same, c.student, c.kind, c.year.ID); err != nil {
		return err
	}
	return tx.QueryRow(ctx, `INSERT INTO commune_confirmations (student_id, kind, academic_year_id, last_day, sending_id, commune_id, says, decided_at, decided_by)
		VALUES ($1::uuid, $2, $3::uuid, nullif($4, '')::date, nullif($5, '')::uuid, nullif($6, '')::uuid, $7, $8, $9::uuid) RETURNING confirmation_id::text`,
		c.student, c.kind, c.year.ID, dateText(c.lastDay), sending, c.commune, c.fingerprint(), now, p.UserID).Scan(&c.id)
}

// takeBack removes the confirmations of a condition on c (commune_confirmations) and d (commune_sendings) as long as they are not sent, with their letters; what is still true is due
// again. The caller holds the rules, under which something is noted as sent too.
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
		{`DELETE FROM letters l WHERE l.confirmation_id = ANY($1::uuid[])`, ids},
		{`DELETE FROM commune_confirmations WHERE confirmation_id = ANY($1::uuid[])`, ids},
		{`DELETE FROM commune_sendings d WHERE d.sending_id = ANY($1::uuid[]) AND NOT EXISTS (SELECT 1 FROM commune_confirmations c WHERE c.sending_id = d.sending_id)`, sendings},
	} {
		if _, err := tx.Exec(ctx, x.sql, x.args); err != nil {
			return err
		}
	}
	return nil
}

// MarkConfirmationsSent notes that the office sent a sending, or the confirmation of one child in it, and gives it to the parents. Nothing goes to the commune from here.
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
		r, err := readRules(ctx, tx, true)
		if err != nil {
			return err
		}
		id := command.Canonical(req.GetSendingId())
		var commune string
		if err := tx.QueryRow(ctx, `SELECT commune_name FROM commune_sendings WHERE sending_id = nullif($1, '')::uuid`, id).Scan(&commune); errors.Is(err, pgx.ErrNoRows) {
			return command.Missing("sending")
		} else if err != nil {
			return err
		}
		have, err := stand(ctx, tx, command.Today(now), r)
		if err != nil {
			return err
		}
		// The command sees every child, but whom a pickup restriction keeps from the caller is not there for her: neither noted nor told by an error, and somebody else of the office does it.
		list := slices.DeleteFunc(have.done[id], func(c *confirmation) bool { return slices.Contains(people.KeptBack(ctx), c.student) })
		if len(list) == 0 {
			return command.Missing("sending")
		}
		if only != nil {
			if list = slices.DeleteFunc(list, func(c *confirmation) bool { return c.name() != only.name() }); len(list) == 0 {
				return command.Stale()
			}
		}
		if list = slices.DeleteFunc(list, func(c *confirmation) bool { return c.sent != nil }); len(list) == 0 {
			return command.Refused("out")
		}
		if list = slices.DeleteFunc(list, func(c *confirmation) bool { return !c.open() }); len(list) == 0 {
			return command.Stale()
		}
		if err := markOwn(ctx, tx, now, p, list); err != nil {
			return err
		}
		if list = slices.DeleteFunc(list, func(c *confirmation) bool { return c.own }); len(list) == 0 {
			return errDenied
		}
		return s.sent(ctx, tx, now, p, commune, list)
	})
}

// sent notes that confirmations of a sending are with the commune, by whom and when, and gives the parents their copies: the very letters of the commune, which the guardians of every
// household of today get as their recipients. Nothing is written anew, and nothing else gives them one.
func (s *Service) sent(ctx context.Context, tx pgx.Tx, now time.Time, p session.Principal, commune string, list []*confirmation) error {
	var ids, students []string
	for _, c := range list {
		ids, students = append(ids, c.id), append(students, c.student)
		if err := logConfirmation(ctx, tx, now, p, c.student, "confirmation_sent", "", commune); err != nil {
			return err
		}
		homes, err := households.Of(ctx, tx, command.Today(now), c.student)
		if err != nil {
			return err
		}
		for _, h := range homes {
			if _, err := tx.Exec(ctx, `INSERT INTO letter_recipients (letter_id, guardian_id) SELECT l.letter_id, g FROM letters l, unnest($2::uuid[]) g WHERE l.confirmation_id = $1::uuid`,
				c.id, guardianIDs(h.Guardians)); err != nil {
				return err
			}
		}
	}
	if _, err := tx.Exec(ctx, `UPDATE commune_confirmations SET sent_at = $2, sent_by = $3::uuid WHERE confirmation_id = ANY($1::uuid[])`, ids, now, p.UserID); err != nil {
		return err
	}
	copies, err := read(ctx, tx, `l.confirmation_id = ANY($1::uuid[])`, ids)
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
		field := "confirmation_discarded"
		if req.GetRestore() {
			field = "confirmation_restored"
			var id, sending string
			var sent bool
			err := tx.QueryRow(ctx, `SELECT x.confirmation_id::text, coalesce(x.sending_id::text, ''), x.sent_at IS NOT NULL FROM commune_confirmations x
				WHERE x.student_id = $1::uuid AND x.kind = $2 AND x.academic_year_id = $3::uuid AND x.last_day IS NOT DISTINCT FROM nullif($4, '')::date ORDER BY x.sent_at DESC NULLS FIRST LIMIT 1`,
				want.student, want.kind, want.year.ID, dateText(want.lastDay)).Scan(&id, &sending, &sent)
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
			have, err := stand(ctx, tx, command.Today(now), r)
			if err != nil {
				return err
			}
			at := slices.IndexFunc(have.due, func(c *confirmation) bool { return c.name() == want.name() })
			if at < 0 {
				return command.Stale()
			}
			if err := have.due[at].decide(ctx, tx, now, p, ""); err != nil {
				return err
			}
		}
		if err := logConfirmation(ctx, tx, now, p, want.student, field, "", ""); err != nil {
			return err
		}
		return changed(ctx, tx, now)
	})
}

// OpenConfirmations streams the letters of a sending that are there, true and not about a child of the caller's as one file (ListConfirmations says how many are not in it), or a confirmation that is due as it would be finished now. Each opening stands in the audit trail.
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
		if err := tx.QueryRow(ctx, `SELECT commune_name FROM commune_sendings WHERE sending_id = nullif($1, '')::uuid`, id).Scan(&commune); errors.Is(err, pgx.ErrNoRows) {
			return command.Missing("sending")
		} else if err != nil {
			return err
		}
		r, err := readRules(ctx, tx, false)
		if err != nil {
			return err
		}
		have, err := stand(ctx, tx, command.Today(now), r)
		if err != nil {
			return err
		}
		list := have.done[id]
		if err := markOwn(ctx, tx, now, p, list); err != nil {
			return err
		}
		if len(list) > 0 && !slices.ContainsFunc(list, func(c *confirmation) bool { return !c.own }) {
			return errDenied
		}
		var ids []string
		for _, c := range list {
			if c.inFile() {
				ids = append(ids, c.id)
			}
		}
		files, err := s.filesOf(ctx, tx, ids)
		if err != nil {
			return err
		}
		if len(files) == 0 {
			return command.Refused("incomplete")
		}
		var pages [][]byte
		for _, f := range files {
			pages = append(pages, f.pdf)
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
	have, err := stand(ctx, tx, command.Today(now), r)
	if err != nil {
		return "", nil, err
	}
	list, err := pick(have.due, []*corev1.Confirmation{x})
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
	d, err := s.letterTo(ctx, tx, now, p, r, list[0], &communes[at], nil)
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
	written time.Time
	pdf     []byte
}

// filesOf opens the letters of confirmations to the commune, by the names of the children.
func (s *Service) filesOf(ctx context.Context, tx pgx.Tx, confirmations []string) ([]communeFile, error) {
	rows, err := tx.Query(ctx, `
		SELECT l.letter_id::text, l.dated_on, l.pdf_sealed FROM letters l JOIN students s USING (student_id)
		WHERE l.confirmation_id = ANY($1::uuid[]) ORDER BY s.last_name COLLATE "und-x-icu", s.first_name COLLATE "und-x-icu", l.letter_id`, confirmations)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (f communeFile, err error) {
		var id string
		var stored []byte
		if err = r.Scan(&id, &f.written, &stored); err == nil {
			f.pdf, err = s.unseal(stored, id, "pdf")
		}
		return f, err
	})
}

// prepare gives the office the confirmations of the school years whose day has come, once each: what is due is computed (stand), so this writes that it was done and tells the office
// once, however many years and children there are. The caller holds the rules.
func (s *Service) prepare(ctx context.Context, tx pgx.Tx, now time.Time, r rules) error {
	if !r.on() {
		return nil
	}
	today := command.Today(now)
	years, err := schoolyear.All(ctx, tx)
	if err != nil {
		return err
	}
	prepared, err := preparations(ctx, tx)
	if err != nil {
		return err
	}
	fresh := map[string]bool{}
	for _, y := range years {
		if day := r.dueFor(y.Year); !runs(y, today) || !prepared[y.ID].IsZero() || day.After(today) || day.Before(r.since) {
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
	have, err := stand(ctx, tx, today, r)
	if err != nil {
		return err
	}
	if slices.ContainsFunc(have.due, func(c *confirmation) bool { return fresh[c.year.ID] }) {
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
