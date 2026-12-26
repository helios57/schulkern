package absences

import (
	"context"
	"slices"
	"time"

	"github.com/jackc/pgx/v5"
	"google.golang.org/protobuf/proto"

	"github.com/helios57/schulkern/backend/internal/core/authz"
	"github.com/helios57/schulkern/backend/internal/core/command"
	"github.com/helios57/schulkern/backend/internal/core/duty"
	"github.com/helios57/schulkern/backend/internal/core/events"
	"github.com/helios57/schulkern/backend/internal/core/feature"
	"github.com/helios57/schulkern/backend/internal/core/override"
	"github.com/helios57/schulkern/backend/internal/core/people"
	"github.com/helios57/schulkern/backend/internal/core/presence"
	"github.com/helios57/schulkern/backend/internal/core/session"
	absencesv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/absences/v1"
	commonv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/common/v1"
	"github.com/helios57/schulkern/backend/internal/i18n"
)

type commonDay = commonv1.LocalDate

// EventChanged is the type of the live event of a change of a child's absences.
var EventChanged = string((&absencesv1.AbsencesChanged{}).ProtoReflect().Descriptor().FullName())

const maxText = 500

// WarnPastDate: the report holds days that are over.
const WarnPastDate = "PAST_DATE"

// Service implements AbsenceService.
type Service struct {
	absencesv1.UnimplementedAbsenceServiceServer
	run command.Runner
	Options
}

// Options are what the service needs besides the runner, all of them.
type Options struct {
	// Publish runs the handlers that the enabled features registered for the fact.
	Publish func(ctx context.Context, tx pgx.Tx, fact feature.Fact) error
	// Presence knows the days on which a child attends, and what the features say about a report before it is saved.
	Presence *presence.Hooks
	Requests *override.Registry
	// Duty knows who stands in for whom, for the children somebody finds on a list.
	Duty *duty.Hooks
}

// NewService returns the service.
func NewService(run command.Runner, o Options) *Service { return &Service{run: run, Options: o} }

// reporter is who acts on a child's absences.
type reporter struct {
	session.Principal
	// office may change every absence, also days that are over with a reason.
	office bool
	// withSchool: a pickup restriction names her for the child on one of the days or later, so what she reports waits (REQ-CUST-SAFE-012).
	withSchool bool
}

// access decides whether the caller may report and change the child's absences of these days: a guardian with custody, not linked for information only, or
// the office. Everyone else gets PERMISSION_DENIED, also for an ID that does not exist.
func access(ctx context.Context, db command.Querier, p session.Principal, student string, today time.Time, days span, officeToo bool) (reporter, error) {
	r := reporter{Principal: p, office: officeToo && p.Roles&authz.Office != 0}
	if !command.IsUUID(student) {
		return r, command.Invalid("student_id")
	}
	rel, err := people.GuardianRelations(ctx, db, today, p.UserID)
	if err != nil {
		return r, err
	}
	if g, ok := rel.Guardian[student]; ok && p.Roles.Has(authz.RoleGuardian) && g.Custody && !g.InfoOnly {
		r.withSchool, err = restricted(ctx, db, today, days, student, p.UserID)
		return r, err
	}
	if !r.office {
		return r, command.Denied("student")
	}
	return r, nil
}

// hold takes the child's lock and asks again who the caller is: a pickup restriction that was recorded while she waited counts, and from now on
// its command waits for this one (PickupRestricted).
func hold(ctx context.Context, tx pgx.Tx, p session.Principal, student string, today time.Time, days span, officeToo bool) (reporter, error) {
	if err := lockStudent(ctx, tx, student); err != nil {
		return reporter{}, err
	}
	return access(ctx, tx, p, student, today, days, officeToo)
}

// restricted reports whether a pickup restriction names the account for the child on one of the days or from a later one on. What a guardian may
// report, read and change about an absence, and whether somebody tells her of it, is always asked for the days of that absence: one that ends before
// them changes nothing about it (UJ-03.E73).
func restricted(ctx context.Context, db command.Querier, today time.Time, days span, student, account string) (bool, error) {
	held, err := people.RestrictedFor(ctx, db, days.period().Coming(today), account)
	return held[student], err
}

// others are the guardians with custody who are told about an absence of these days, without the person who acts.
func others(ctx context.Context, db command.Querier, today time.Time, days span, student, actor string) ([]people.Informed, error) {
	list, err := people.InformedGuardians(ctx, db, today, days.period(), student)
	if err != nil {
		return nil, err
	}
	return slices.DeleteFunc(people.WithCustody(list), func(g people.Informed) bool { return g.UserID == actor }), nil
}

// localeOf is the language of the reader.
func localeOf(ctx context.Context, db command.Querier, user string) (l i18n.Locale, err error) {
	err = db.QueryRow(ctx, `SELECT preferred_locale FROM users WHERE user_id = $1::uuid`, user).Scan(&l)
	return l, err
}

// standing is what the school knows of the child on the days of a report.
type standing struct {
	slots []presence.Slot
	// covered are the half-days that are reported, waiting those about which the reader's own report waits for the secretary.
	covered, waiting map[time.Time]presence.Halves
}

// open are the half-days of the span on a day that are not reported yet.
func (s standing) open(sp span, x presence.Slot) presence.Halves {
	if x.Day.Before(sp.First) || x.Day.After(sp.Last) {
		return presence.None
	}
	return halves(sp.Part).And(x.Halves).Without(s.covered[x.Day])
}

func (s *Service) stand(ctx context.Context, db command.Querier, reader, student string, sp span) (out standing, err error) {
	if out.slots, err = s.Presence.SlotsOf(ctx, db, student, sp.First, sp.Last); err != nil {
		return out, err
	}
	out.slots = slices.DeleteFunc(out.slots, func(x presence.Slot) bool { return halves(sp.Part).And(x.Halves) == presence.None })
	if out.covered, err = covered(ctx, db, student, sp.First, sp.Last); err != nil {
		return out, err
	}
	list, err := readReports(ctx, db, reader, `r.status = 'PENDING' AND r.kind = $2 AND r.student_id = $3::uuid`, KindPast, student)
	if err != nil {
		return out, err
	}
	out.waiting = map[time.Time]presence.Halves{}
	for _, w := range list {
		for _, x := range out.slots {
			if !x.Day.Before(w.First) && !x.Day.After(w.Last) {
				out.waiting[x.Day] = out.waiting[x.Day].Or(halves(w.Part))
			}
		}
	}
	return out, nil
}

// PreviewAbsence says what a report would mean.
func (s *Service) PreviewAbsence(ctx context.Context, req *absencesv1.PreviewAbsenceRequest) (*absencesv1.PreviewAbsenceResponse, error) {
	p, err := command.Principal(ctx)
	if err != nil {
		return nil, err
	}
	sp, err := cleanSpan(req.GetDays())
	if err != nil {
		return nil, err
	}
	out := &absencesv1.PreviewAbsenceResponse{}
	err = s.run.Read(ctx, "previewing a report", func(tx pgx.Tx, now time.Time) error {
		today := command.Today(now)
		r, err := access(ctx, tx, p, req.GetStudentId(), today, sp, false)
		if err != nil {
			return err
		}
		if r.withSchool {
			// She reads that the school calls: neither on which half-days the child comes, nor what follows or somebody else has reported.
			out.WithSchool = true
			return nil
		}
		st, err := s.stand(ctx, tx, p.UserID, req.GetStudentId(), sp)
		if err != nil {
			return err
		}
		open := func(x presence.Slot) presence.Halves { return st.open(sp, x) }
		past := func(waits bool) func(x presence.Slot) bool {
			return func(x presence.Slot) bool {
				h := open(x)
				return x.Day.Before(today) && h != presence.None && (h.Without(st.waiting[x.Day]) == presence.None) == waits
			}
		}
		out.ReportedDays = daysOf(st.slots, func(x presence.Slot) bool { return open(x) == presence.None })
		out.PastDays, out.WaitingDays = daysOf(st.slots, past(false)), daysOf(st.slots, past(true))
		var plan []presence.DayChange
		for _, x := range st.slots {
			if h := open(x); h != presence.None && !x.Day.Before(today) {
				before := st.covered[x.Day].And(x.Halves)
				plan = append(plan, presence.DayChange{Day: x.Day, Before: before, After: before.Or(h)})
				out.Days = append(out.Days, command.WireDay(x.Day))
			}
		}
		if len(plan) == 0 {
			return nil
		}
		if out.Effects, err = s.effects(ctx, tx, now, p, req.GetStudentId(), plan); err != nil {
			return err
		}
		told, err := others(ctx, tx, today, span{First: plan[0].Day, Last: plan[len(plan)-1].Day}, req.GetStudentId(), p.UserID)
		for _, g := range told {
			out.Informed = append(out.Informed, g.Name)
		}
		return err
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}

// effects are what follows by itself from an absence on these days, and what does not, in the caller's language.
func (s *Service) effects(ctx context.Context, tx pgx.Tx, now time.Time, p session.Principal, student string, plan []presence.DayChange) (out []*absencesv1.AbsenceEffect, err error) {
	l, err := localeOf(ctx, tx, p.UserID)
	if err != nil {
		return nil, err
	}
	lines, err := s.Presence.AbsenceEffects(ctx, tx, now, presence.AbsencePlan{StudentID: student, Days: plan, Locale: l, Reader: p.UserID})
	for _, e := range lines {
		out = append(out, &absencesv1.AbsenceEffect{Title: e.Title, Text: e.Text, Warning: e.Warning})
	}
	return out, err
}

// report is a checked report.
type report struct {
	span
	student, category, note string
	// was is the absence it was before a pickup restriction named whoever reported it.
	was string
}

// ReportAbsence reports a child absent.
func (s *Service) ReportAbsence(ctx context.Context, req *absencesv1.ReportAbsenceRequest) (*absencesv1.ReportAbsenceResponse, error) {
	p, err := command.Principal(ctx)
	if err != nil {
		return nil, err
	}
	rep := report{student: req.GetStudentId(), category: req.GetCategoryId()}
	if rep.span, err = cleanSpan(req.GetDays()); err != nil {
		return nil, err
	}
	if rep.note, err = command.Text("note", req.GetNote(), maxText); err != nil {
		return nil, err
	}
	out := &absencesv1.ReportAbsenceResponse{}
	recall := command.Recall{
		Keep: func() proto.Message {
			return &absencesv1.ReportAbsenceResponse{Absence: kept(out.Absence), Request: kept(out.Request), Reported: out.Reported, Effects: out.Effects}
		},
		Again: func(tx pgx.Tx, now time.Time) (err error) {
			if out.Absence, err = s.recalled(ctx, tx, now, p, out.Absence); err != nil {
				return err
			}
			out.Request, err = s.recalled(ctx, tx, now, p, out.Request)
			return err
		},
	}
	err = s.run.ChangeWith(ctx, p, req.GetIdempotencyKey(), "ReportAbsence", out, recall, func(tx pgx.Tx, now time.Time) error {
		today := command.Today(now)
		if _, err := access(ctx, tx, p, rep.student, today, rep.span, false); err != nil {
			return err
		}
		if err := checkCategory(ctx, tx, rep.category); err != nil {
			return err
		}
		r, err := hold(ctx, tx, p, rep.student, today, rep.span, false)
		if err != nil {
			return err
		}
		if r.withSchool {
			// Only days on which nobody has school are refused. Whether this child comes then is for the office to see, which calls anyway.
			open, err := presence.SchoolDays(ctx, tx, rep.First, rep.Last)
			if err != nil {
				return err
			}
			if len(open) == 0 {
				return command.Refused("no_school_day")
			}
			out.Request, err = s.ask(ctx, tx, now, KindRestricted, p, rep)
			return err
		}
		st, err := s.stand(ctx, tx, p.UserID, rep.student, rep.span)
		if err != nil {
			return err
		}
		if len(st.slots) == 0 {
			return command.Refused("no_school_day")
		}
		// Only half-days that are not reported yet make a report: two guardians who report the same day are one absence.
		open := func(sp *span) bool {
			return sp != nil && slices.ContainsFunc(st.slots, func(x presence.Slot) bool { return st.open(*sp, x) != presence.None })
		}
		past, rest := rep.split(today)
		pastOpen, restOpen := open(past), open(rest)
		if !pastOpen && !restOpen {
			out.Already = true
			return command.ErrNothing
		}
		if pastOpen && !req.GetSendRequest() {
			out.Warnings = []string{WarnPastDate}
			return command.ErrNothing
		}
		if pastOpen {
			if out.Request, err = s.ask(ctx, tx, now, KindPast, p, report{span: *past, student: rep.student, category: rep.category, note: rep.note}); err != nil {
				return err
			}
		}
		if !restOpen {
			return nil
		}
		id, d, err := s.save(ctx, tx, now, saving{report: report{span: *rest, student: rep.student, category: rep.category, note: rep.note}, reporter: p.UserID, reportedAt: now, actor: p})
		if err != nil {
			return err
		}
		out.Reported = wireSpans(d.added())
		// What she has to do herself stands in the answer too: the page may have sent the report without its preview.
		if out.Effects, err = s.effects(ctx, tx, now, p, rep.student, d.days()); err != nil {
			return err
		}
		out.Absence, err = s.recalled(ctx, tx, now, p, &absencesv1.Absence{Id: id})
		return err
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}

// kept is what is stored of an absence in the answer to a command: its IDs. The category, the note and the names stand in no other table.
func kept(a *absencesv1.Absence) *absencesv1.Absence {
	if a == nil {
		return nil
	}
	return &absencesv1.Absence{Id: a.Id, RequestId: a.RequestId}
}

func allKept(list []*absencesv1.Absence) (out []*absencesv1.Absence) {
	for _, a := range list {
		out = append(out, kept(a))
	}
	return out
}

// recalled is an absence or a report by its IDs as the caller reads it now; one that is gone is its IDs alone.
func (s *Service) recalled(ctx context.Context, tx pgx.Tx, now time.Time, p session.Principal, a *absencesv1.Absence) (*absencesv1.Absence, error) {
	if a == nil {
		return nil, nil
	}
	today, office := command.Today(now), p.Roles&authz.Office != 0
	if a.Id == "" {
		list, err := readReports(ctx, tx, p.UserID, `r.request_id = $2::uuid`, a.RequestId)
		if err != nil || len(list) == 0 {
			return a, err
		}
		held, err := restricted(ctx, tx, today, list[0].span, list[0].student, p.UserID)
		return list[0].wire(held), err
	}
	list, err := readAbsences(ctx, tx, today, counts+`a.absence_id = $2::uuid`, a.Id)
	if err != nil || len(list) == 0 {
		return a, err
	}
	if !office {
		if held, err := restricted(ctx, tx, today, list[0].reach(), list[0].StudentID, p.UserID); err != nil || held {
			return list[0].sent(), err
		}
	}
	own, err := ownChildren(ctx, tx, now, p.UserID)
	if err != nil {
		return a, err
	}
	// The office reads why, but about her own child only what she reads as a guardian: what she said herself.
	_, isOwn := own[list[0].StudentID]
	knows := list[0].ReporterID == p.UserID || office && !isOwn
	w := list[0].wire(knows, knows)
	w.Changeable = !list[0].Last.Before(today) || office
	return w, nil
}

func (s *Service) allRecalled(ctx context.Context, tx pgx.Tx, now time.Time, p session.Principal, list []*absencesv1.Absence) (err error) {
	for i := range list {
		if list[i], err = s.recalled(ctx, tx, now, p, list[i]); err != nil {
			return err
		}
	}
	return nil
}

// saving is a report that counts from now on.
type saving struct {
	report
	// reporter reported it at reportedAt; actor saves it now: the reporter herself, or the secretary who confirms it.
	reporter   string
	reportedAt time.Time
	actor      session.Principal
	// requestID and reason are those of a confirmed request; skip are the people whom the decision itself tells.
	requestID, reason string
	skip              []string
}

// save stores the absence and runs what follows from it. The caller holds the child's lock.
func (s *Service) save(ctx context.Context, tx pgx.Tx, now time.Time, a saving) (id string, d difference, err error) {
	d, err = s.change(ctx, tx, now, a.student, a.span, a.actor.UserID, append([]string{a.reporter}, a.skip...), func(slots []presence.Slot) error {
		days, ok := a.trimmed(slots)
		if !ok {
			return command.Refused("no_school_day")
		}
		return tx.QueryRow(ctx, `
			INSERT INTO absences (student_id, first_day, last_day, part, sent_first_day, sent_last_day, sent_part, category_id, note, reported_by, reported_at, counts_since, request_id,
			                      override_reason, override_by, override_at)
			VALUES ($1::uuid, $2::date, $3::date, $4, $13::date, $14::date, $4, $5::uuid, NULLIF($6, ''), $7::uuid, $8, $9::timestamptz, NULLIF($10, '')::uuid, NULLIF($11, ''),
			        CASE WHEN $11 <> '' THEN $12::uuid END, CASE WHEN $11 <> '' THEN $9::timestamptz END)
			RETURNING absence_id::text`,
			a.student, command.ISO(days.First), command.ISO(days.Last), a.Part, a.category, a.note, a.reporter, a.reportedAt, now, a.requestID, a.reason, a.actor.UserID,
			command.ISO(a.First), command.ISO(a.Last)).Scan(&id)
	})
	return id, d, err
}

// difference is what a change of a child's absences does: her school days in the span of the change, with the half-days before and after.
// Whatever a page, a notice or the fact says comes from it, never from the row somebody edited: another report may cover the same day.
type difference struct {
	slots         []presence.Slot
	before, after map[time.Time]presence.Halves
}

func (d difference) days() (out []presence.DayChange) {
	for _, x := range d.slots {
		if c := (presence.DayChange{Day: x.Day, Before: d.before[x.Day].And(x.Halves), After: d.after[x.Day].And(x.Halves)}); c.Before != c.After {
			out = append(out, c)
		}
	}
	return out
}

// added are the half-days on which she is absent now and was not before, freed those on which she is expected again.
func (d difference) added() []span {
	return spansOf(d.slots, func(x presence.Slot) presence.Halves { return d.after[x.Day].Without(d.before[x.Day]) })
}

// on is the difference on the days that fit alone: what is over is told in other words than what is still to come.
func (d difference) on(fits func(day time.Time) bool) difference {
	d.slots = slices.DeleteFunc(slices.Clone(d.slots), func(x presence.Slot) bool { return !fits(x.Day) })
	return d
}

func (d difference) freed() []span {
	return spansOf(d.slots, func(x presence.Slot) presence.Halves { return d.before[x.Day].Without(d.after[x.Day]) })
}

// still are those of the half-days that somebody wanted to free on which she stays absent, because another report covers them.
func (d difference) still(wanted func(presence.Slot) presence.Halves) []span {
	return spansOf(d.slots, func(x presence.Slot) presence.Halves { return d.after[x.Day].And(wanted(x)) })
}

// change runs a write of a child's absences and what follows from the difference it makes: the fact for the features that an absence touches
// (REQ-CUST-OPS-002), the notices to the other guardians, and the live event always. Nobody is told when nothing changes for the child.
func (s *Service) change(ctx context.Context, tx pgx.Tx, now time.Time, student string, sp span, actor string, skip []string, write func(slots []presence.Slot) error) (d difference, err error) {
	if d.slots, err = s.Presence.SlotsOf(ctx, tx, student, sp.First, sp.Last); err != nil {
		return d, err
	}
	if d.before, err = covered(ctx, tx, student, sp.First, sp.Last); err != nil {
		return d, err
	}
	if err := write(d.slots); err != nil {
		return d, err
	}
	if d.after, err = covered(ctx, tx, student, sp.First, sp.Last); err != nil {
		return d, err
	}
	if days := d.days(); len(days) > 0 {
		if err := s.Publish(ctx, tx, presence.AbsenceChanged{StudentID: student, Days: days, ActorUserID: actor, At: now}); err != nil {
			return d, err
		}
		if err := d.tell(ctx, tx, now, actor, student, skip); err != nil {
			return d, err
		}
	}
	return d, announce(ctx, tx, now, student, sp, actor)
}

// announce writes the live event of a change on these days: the teachers, the office, and the guardians who may know. A guardian whom a
// pickup restriction names gets none, also not when the office decides about her report.
func announce(ctx context.Context, tx pgx.Tx, now time.Time, student string, days span, actor string) error {
	scopes := []string{events.ScopeTeachers, events.ScopeOffice}
	told, err := others(ctx, tx, command.Today(now), days, student, "")
	if err != nil {
		return err
	}
	for _, id := range append(people.UserIDs(told), actor) {
		if sc := events.UserScope(id); id != "" && !slices.Contains(scopes, sc) {
			scopes = append(scopes, sc)
		}
	}
	payload, err := proto.Marshal(&absencesv1.AbsencesChanged{StudentId: student})
	if err != nil {
		return err
	}
	return events.Append(ctx, tx, now, events.New{Scopes: scopes, Type: EventChanged, EntityID: student, RowVersion: now.UnixMicro(), Payload: payload})
}
