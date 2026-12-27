package absences

// What a start of the server runs of this package, in one file: the program keeps its functions in the order of the files and comes into memory in
// pieces of 64 KB, so together they cost one piece and spread over the package one each (REQ-TECH-SYS-001).

import (
	"context"
	"slices"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/helios57/schulkern/backend/internal/core/audit"
	"github.com/helios57/schulkern/backend/internal/core/authz"
	"github.com/helios57/schulkern/backend/internal/core/command"
	"github.com/helios57/schulkern/backend/internal/core/notify"
	"github.com/helios57/schulkern/backend/internal/core/override"
	"github.com/helios57/schulkern/backend/internal/core/presence"
	"github.com/helios57/schulkern/backend/internal/core/session"
	corev1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/core/v1"
	"github.com/helios57/schulkern/backend/internal/i18n"
)

// Renderers are the texts of the notices in the notification list. A renderer keeps nothing from one entry to the next.
func Renderers() map[string]notify.Renderer {
	// What tells where the child is and what became of a report disappears for a guardian whom a pickup restriction names.
	render := func(key func(v notify.View) i18n.Key, path string, whereabouts bool) notify.Renderer {
		return notify.Renderer{AboutStudent: true, Whereabouts: whereabouts, Render: func(l i18n.Locale, v notify.View) notify.Text {
			args := map[string]string{"days": daysText(l, v.Params.After), "before": daysText(l, v.Params.Before), "actor": v.Params.Message, "by": v.By, "reason": v.Params.Subject}
			if v.Student != nil {
				args["student"], args["name"] = v.Student.FirstName, v.Student.Name()
			}
			return notify.Text{Topic: i18n.T(l, i18n.NoticeTopicStudentAbsence, nil), What: i18n.T(l, key(v), args), Link: path}
		}}
	}
	fixed := func(k i18n.Key) func(notify.View) i18n.Key { return func(notify.View) i18n.Key { return k } }
	return map[string]notify.Renderer{
		KindReported: render(func(v notify.View) i18n.Key {
			if v.Params.From == over {
				return i18n.NoticeAbsenceReportedPast
			}
			return i18n.NoticeAbsenceReported
		}, Path, true),
		KindWithdrawn: render(func(v notify.View) i18n.Key {
			switch {
			case v.Params.From == over:
				return i18n.NoticeAbsenceWithdrawnPast
			case v.Params.After != "":
				return i18n.NoticeAbsenceShortened
			}
			return i18n.NoticeAbsenceWithdrawn
		}, Path, true),
		KindRequested:          render(fixed(i18n.NoticeAbsenceRequested), "/requests", false),
		KindRestrictedReported: render(fixed(i18n.NoticeAbsenceRestricted), "/requests", false),
		KindDecided: render(func(v notify.View) i18n.Key {
			if v.Params.Before == "approved" {
				return i18n.NoticeAbsenceConfirmed
			}
			return i18n.NoticeAbsenceDeclined
		}, Path, true),
	}
}

// RegisterTopics names the topic of the feature's neutral emails.
func RegisterTopics() {
	for kind := range Renderers() {
		notify.RegisterTopic(kind, i18n.NoticeTopicStudentAbsence)
	}
}

// RegisterRequests registers the kinds of request the feature owns.
func (s *Service) RegisterRequests(reg *override.Registry) {
	describe := func(ctx context.Context, db override.Querier, _ time.Time, r override.Request) (override.Detail, error) {
		rep, err := parseStored(r.Payload)
		if err != nil {
			return override.Detail{}, err
		}
		var builtin, label string
		if err := db.QueryRow(ctx, `SELECT coalesce(builtin, ''), coalesce(label, '') FROM absence_categories WHERE category_id = $1::uuid`, rep.category).Scan(&builtin, &label); err != nil {
			return override.Detail{}, err
		}
		// The subject goes into the notices, so it holds the days alone; the category and the note stand only in the list of whoever decides.
		// Days on which she is absent already, by another report for one, stand beside them: to confirm these changes nothing.
		slots, err := s.Presence.SlotsOf(ctx, db, r.StudentID, rep.First, rep.Last)
		if err != nil {
			return override.Detail{}, err
		}
		known, err := covered(ctx, db, r.StudentID, rep.First, rep.Last, r.ID)
		if err != nil {
			return override.Detail{}, err
		}
		absent := spansOf(slots, func(x presence.Slot) presence.Halves { return known[x.Day].And(halves(rep.Part)) })
		// The school days on which she does not come at all in this part of the day: the report changes nothing there either.
		open, err := presence.SchoolDays(ctx, db, rep.First, rep.Last)
		if err != nil {
			return override.Detail{}, err
		}
		var all []presence.Slot
		for _, d := range open {
			all = append(all, presence.Slot{Day: d, Halves: halves(rep.Part)})
		}
		free := spansOf(all, func(x presence.Slot) presence.Halves {
			if slices.ContainsFunc(slots, func(o presence.Slot) bool { return o.Day.Equal(x.Day) && o.Halves.And(x.Halves) != presence.None }) {
				return presence.None
			}
			return x.Halves
		})
		for i := range free {
			free[i].Part = rep.Part
		}
		return override.Detail{Subject: rep.text(), Facts: []string{builtin, label, rep.note, texts(absent), texts(free)}}, nil
	}
	lock := func(ctx context.Context, tx pgx.Tx, _ time.Time, r override.Request) error {
		return lockStudent(ctx, tx, r.StudentID)
	}
	replay := func(ctx context.Context, tx pgx.Tx, now time.Time, decider session.Principal, r override.Request, reason string, skip []string) error {
		rep, err := parseStored(r.Payload)
		if err != nil {
			return err
		}
		rep.student = r.StudentID
		slots, err := s.Presence.SlotsOf(ctx, tx, r.StudentID, rep.First, rep.Last)
		if err != nil {
			return err
		}
		if _, comes := rep.trimmed(slots); comes || r.Kind != KindRestricted {
			// Another report may have covered some of the days meanwhile, the other guardian's for one: these change nothing more, and nobody but
			// whoever made this one is told of it.
			if _, _, err := s.save(ctx, tx, now, saving{report: rep, reporter: r.RequestedBy, reportedAt: r.RequestedAt, actor: decider, requestID: r.ID, reason: reason, skip: skip}); err != nil {
				return err
			}
		} // else she could not know that the child has no school then: the office closes the report, and nothing changes
		return audit.Append(ctx, tx, now, audit.Entry{ActorUserID: decider.UserID, ActorRoles: decider.Roles, Action: audit.AbsenceConfirmed, SubjectKind: audit.KindStudent,
			SubjectID: r.StudentID, Field: "absence", After: rep.text(), Reason: reason, Override: true})
	}
	reg.Register(override.Kind{Name: KindPast, Owner: corev1.OwnerRole_OWNER_ROLE_OFFICE, Owners: officeOf(authz.RoleSecretary), Describe: describe, Lock: lock, Replay: replay,
		Settled: settled, Requested: KindRequested, Decided: KindDecided, Silent: held, Apart: true})
	reg.Register(override.Kind{Name: KindRestricted, Owner: corev1.OwnerRole_OWNER_ROLE_OFFICE, Owners: callers, Describe: describe, Lock: lock, Replay: replay,
		Requested: KindRestrictedReported, Silent: always, Apart: true})
}

// NewService returns the service.
func NewService(run command.Runner, o Options) *Service { return &Service{run: run, Options: o} }

// Source is the feature's presence.Source.
func Source() presence.Source { return source{} }
