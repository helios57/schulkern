package comm

import (
	"context"
	"slices"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/timestamppb"

	"github.com/helios57/schulkern/backend/internal/clock"
	"github.com/helios57/schulkern/backend/internal/core/adapters"
	"github.com/helios57/schulkern/backend/internal/core/audit"
	"github.com/helios57/schulkern/backend/internal/core/authz"
	"github.com/helios57/schulkern/backend/internal/core/notify"
	"github.com/helios57/schulkern/backend/internal/core/override"
	"github.com/helios57/schulkern/backend/internal/core/session"
	commv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/comm/v1"
	corev1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/core/v1"
	"github.com/helios57/schulkern/backend/internal/i18n"
)

// KindLate is the request of a guardian to the author of an event after the deadline of the registration (ADR-23; UJ-04.E8): its
// payload is the RegisterChildRequest that is run when the author accepts.
const KindLate = "comm.late_registration"

// WarnDeadline is the warning of such a request.
const WarnDeadline = "REGISTRATION_CLOSED"

// lockChild serialises the answers for one child, so two guardians who answer or ask at once follow each other.
func lockChild(ctx context.Context, tx pgx.Tx, announcement, student string) error {
	_, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtext('comm.register:' || $1 || $2))`, announcement, student)
	return err
}

// ownChild loads the event for an answer of the caller and locks it against a change: she may read it, and it reached a child she has
// custody of.
func (s *Service) ownChild(ctx context.Context, tx pgx.Tx, p session.Principal, now time.Time, announcement, student string) (reader, record, error) {
	r, err := s.readerOf(ctx, tx, p, now)
	if err != nil {
		return r, record{}, err
	}
	a, err := r.readable(ctx, tx, announcement, " FOR SHARE OF a")
	if err != nil {
		return r, a, err
	}
	var reached bool
	if isUUID(student) {
		if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM announcement_students WHERE announcement_id = $1::uuid AND student_id = $2::uuid AND left_on IS NULL)`, a.id, student).Scan(&reached); err != nil {
			return r, a, err
		}
	}
	if !reached || !r.kids[student].custody {
		return r, a, denied("student")
	}
	switch {
	case a.state != published:
		return r, a, refused("cancelled")
	case !a.registration:
		return r, a, refused("no_registration")
	case a.overOn(r.today):
		return r, a, refused("over")
	}
	return r, a, lockChild(ctx, tx, a.id, student)
}

// child is the registration of one child as the caller reads it.
func (r reader) child(ctx context.Context, tx pgx.Tx, a record, student string) (*commv1.ChildRegistration, error) {
	all, err := r.answers(ctx, tx, []record{a})
	if err != nil {
		return nil, err
	}
	i := slices.IndexFunc(all[a.id], func(c *commv1.ChildRegistration) bool { return c.GetStudentId() == student })
	if i < 0 {
		return nil, denied("student")
	}
	return all[a.id][i], nil
}

// childAgain reads the answer for a child again, for a retry of a command that changed it.
func (s *Service) childAgain(ctx context.Context, tx pgx.Tx, p session.Principal, now time.Time, id, student string) (*commv1.ChildRegistration, error) {
	r, err := s.readerOf(ctx, tx, p, now)
	if err != nil {
		return nil, err
	}
	a, err := r.readable(ctx, tx, id, "")
	if err != nil {
		return nil, err
	}
	return r.child(ctx, tx, a, student)
}

// RegisterChild answers for a child: at once until the deadline, as a request to the author afterwards.
func (s AnnouncementService) RegisterChild(ctx context.Context, req *commv1.RegisterChildRequest) (*commv1.RegisterChildResponse, error) {
	out := &commv1.RegisterChildResponse{}
	return out, s.command(ctx, req.GetIdempotencyKey(), "RegisterChild", out, func(tx pgx.Tx, p session.Principal, now time.Time) error {
		text, err := message(req.GetMessage())
		if err != nil {
			return err
		}
		r, a, err := s.ownChild(ctx, tx, p, now, req.GetAnnouncementId(), req.GetStudentId())
		if err != nil {
			return err
		}
		// The questions may change until the first family has answered: answers to other ones than she read are not taken.
		if req.GetComing() && !slices.Equal(req.GetQuestions(), a.questions) {
			return errStale()
		}
		want := 0
		if req.GetComing() {
			want = len(a.questions)
		}
		if len(req.GetAnswers()) != want {
			return invalid("answers")
		}
		before, err := r.child(ctx, tx, a, req.GetStudentId())
		if err != nil {
			return err
		}
		registered := before.GetHolds() == commv1.RegistrationState_REGISTRATION_STATE_REGISTERED
		holds := registered == req.GetComing() && slices.Equal(before.GetHoldingAnswers(), req.GetAnswers())
		late := a.lateOn(r.today)
		// In time her answer holds at once, also after the deadline was moved while a request of hers waited; and whoever says after the
		// deadline what holds already needs no decision. Either way a request of hers has done its part.
		if (!late || holds) && before.GetOwnRequest() {
			if _, err := s.overrides().Withdraw(ctx, tx, now, KindLate, req.GetStudentId(), a.id, p.UserID); err != nil {
				return err
			}
		}
		switch {
		case !late, holds && !registered:
			err = respond(ctx, tx, now, req, p.UserID, nil)
		case holds:
		default:
			payload, merr := proto.Marshal(&commv1.RegisterChildRequest{AnnouncementId: a.id, StudentId: req.GetStudentId(), Coming: req.GetComing(), Answers: req.GetAnswers()})
			if merr != nil {
				return merr
			}
			_, _, err = s.overrides().Ask(ctx, tx, now, override.New{Kind: KindLate, Payload: payload, Warnings: []string{WarnDeadline},
				StudentID: req.GetStudentId(), TargetID: a.id, Requester: p.UserID, Reason: text})
		}
		if err != nil {
			return err
		}
		if out.Child, err = r.child(ctx, tx, a, req.GetStudentId()); err != nil {
			return err
		}
		return answeredLive(ctx, tx, now, a, req.GetStudentId())
	}, func(tx pgx.Tx, p session.Principal, now time.Time) (err error) {
		out.Child, err = s.childAgain(ctx, tx, p, now, req.GetAnnouncementId(), req.GetStudentId())
		return err
	})
}

// exception is an answer the author accepted after the deadline.
type exception struct {
	reason, by string
	at         time.Time
}

// respond stores the answer for a child.
func respond(ctx context.Context, tx pgx.Tx, now time.Time, req *commv1.RegisterChildRequest, by string, x *exception) error {
	var reason, who *string
	var at *time.Time
	if x != nil {
		reason, who, at = &x.reason, &x.by, &x.at
	}
	_, err := tx.Exec(ctx, `
		INSERT INTO announcement_responses (announcement_id, student_id, coming, answers, answered_by, answered_at, override_reason, override_by, override_at)
		VALUES ($1::uuid, $2::uuid, $3, $4, NULLIF($5, '')::uuid, $6, $7, $8::uuid, $9)
		ON CONFLICT (announcement_id, student_id) DO UPDATE SET coming = EXCLUDED.coming, answers = EXCLUDED.answers, answered_by = EXCLUDED.answered_by,
		       answered_at = EXCLUDED.answered_at, override_reason = EXCLUDED.override_reason, override_by = EXCLUDED.override_by, override_at = EXCLUDED.override_at`,
		req.GetAnnouncementId(), req.GetStudentId(), req.GetComing(), append([]bool{}, req.GetAnswers()...), by, now, reason, who, at)
	return err
}

// answeredLive tells the open pages of the child's family, the author and the office that an answer changed; nobody gets a notice
// (PROFILES §3, *Registration for an event entered or changed in time*).
func answeredLive(ctx context.Context, tx pgx.Tx, now time.Time, a record, student string) error {
	accounts, err := readers(ctx, tx, dayOf(now), []string{student})
	if err != nil {
		return err
	}
	return announce(ctx, tx, now, a.id, &commv1.AnnouncementChanged{AnnouncementId: a.id}, append(accounts, a.manager), scopeOffice)
}

// WithdrawRequest takes back the caller's open request.
func (s AnnouncementService) WithdrawRequest(ctx context.Context, req *commv1.WithdrawRequestRequest) (*commv1.WithdrawRequestResponse, error) {
	out := &commv1.WithdrawRequestResponse{}
	return out, s.command(ctx, req.GetIdempotencyKey(), "WithdrawRequest", out, func(tx pgx.Tx, p session.Principal, now time.Time) error {
		r, a, err := s.ownChild(ctx, tx, p, now, req.GetAnnouncementId(), req.GetStudentId())
		if err != nil {
			return err
		}
		ok, err := s.overrides().Withdraw(ctx, tx, now, KindLate, req.GetStudentId(), a.id, p.UserID)
		if err != nil {
			return err
		}
		if !ok {
			return refused("decided")
		}
		if out.Child, err = r.child(ctx, tx, a, req.GetStudentId()); err != nil {
			return err
		}
		return answeredLive(ctx, tx, now, a, req.GetStudentId())
	}, func(tx pgx.Tx, p session.Principal, now time.Time) (err error) {
		out.Child, err = s.childAgain(ctx, tx, p, now, req.GetAnnouncementId(), req.GetStudentId())
		return err
	})
}

// lateKind is the request after the deadline: the author owns the rule, whoever she is, a teacher or the office.
func (s *Service) lateKind() override.Kind {
	return override.Kind{
		Name: KindLate, Apart: true, Owner: corev1.OwnerRole_OWNER_ROLE_AUTHOR, Requested: KindLateAsked, Decided: KindLateDecided,
		Owners: func(ctx context.Context, db override.Querier, now time.Time, r override.Request) ([]string, error) {
			// An author who left or no longer sends announcements decides nothing; the school admin always does.
			return column(ctx, db, `
				SELECT u.user_id::text FROM announcements a JOIN users u ON u.user_id = a.author_user_id
				WHERE a.announcement_id = $1::uuid AND u.status = 'ACTIVE' AND roles_at(u.user_id, u.roles, $3) & $2 <> 0`, r.TargetID, int32(authz.RoleTeacher|authz.Office), now)
		},
		Describe: func(ctx context.Context, db override.Querier, _ time.Time, r override.Request) (d override.Detail, err error) {
			asked, err := asked(r)
			if err != nil {
				return d, err
			}
			var coming bool
			var questions []string
			var given []bool
			err = db.QueryRow(ctx, `
				SELECT a.title, (SELECT count(*) FROM announcement_responses x WHERE x.announcement_id = a.announcement_id AND x.coming), a.questions,
				       coalesce(x.coming, false), coalesce(x.answers, '{}')
				FROM announcements a LEFT JOIN announcement_responses x ON x.announcement_id = a.announcement_id AND x.student_id = $2::uuid
				WHERE a.announcement_id = $1::uuid`, r.TargetID, r.StudentID).Scan(&d.Subject, &d.Before, &questions, &coming, &given)
			d.After = d.Before
			// What the family answered and what it asks for, question by question.
			at := func(list []bool, i int) *bool {
				if i < len(list) {
					return &list[i]
				}
				return nil
			}
			for i, q := range questions {
				d.Answers = append(d.Answers, override.Answer{Question: q, Before: at(given, i), After: at(asked.GetAnswers(), i)})
			}
			switch {
			case asked.GetComing() && !coming:
				d.After++
			case !asked.GetComing() && coming:
				d.After--
			}
			return d, err
		},
		// The locks of RegisterChild, in its order: the event, then the child.
		Lock: func(ctx context.Context, tx pgx.Tx, _ time.Time, r override.Request) error {
			if _, err := load(ctx, tx, r.TargetID, " FOR SHARE OF a"); err != nil {
				return err
			}
			return lockChild(ctx, tx, r.TargetID, r.StudentID)
		},
		Replay:  s.acceptLate,
		Settled: s.lateSettled,
	}
}

func asked(r override.Request) (*commv1.RegisterChildRequest, error) {
	out := &commv1.RegisterChildRequest{}
	return out, proto.Unmarshal(r.Payload, out)
}

// acceptLate runs the stored answer with the author's reason.
func (s *Service) acceptLate(ctx context.Context, tx pgx.Tx, now time.Time, decider session.Principal, r override.Request, reason string, _ []string) error {
	var here bool
	in, err := asked(r)
	if err != nil {
		return err
	}
	a, err := load(ctx, tx, r.TargetID, "")
	if err != nil {
		return err
	}
	switch {
	case a.state != published:
		return refused("cancelled")
	case a.overOn(dayOf(now)):
		return refused("over")
	}
	// Since she asked, the child may have left or her custody ended: the request closes with the next look at the event.
	kids, err := family(ctx, tx, dayOf(now), r.RequestedBy)
	if err != nil {
		return err
	}
	if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM announcement_students WHERE announcement_id = $1::uuid AND student_id = $2::uuid AND left_on IS NULL)`, a.id, r.StudentID).
		Scan(&here); err != nil {
		return err
	}
	if !here || !kids[r.StudentID].custody {
		return refused("gone")
	}
	var coming *bool
	if err := tx.QueryRow(ctx, `SELECT (SELECT coming FROM announcement_responses WHERE announcement_id = $1::uuid AND student_id = $2::uuid)`, a.id, r.StudentID).Scan(&coming); err != nil {
		return err
	}
	if err := respond(ctx, tx, r.RequestedAt, in, r.RequestedBy, &exception{reason: reason, by: decider.UserID, at: now}); err != nil {
		return err
	}
	states := map[commv1.RegistrationState]string{commv1.RegistrationState_REGISTRATION_STATE_OPEN: "open",
		commv1.RegistrationState_REGISTRATION_STATE_REGISTERED: "registered", commv1.RegistrationState_REGISTRATION_STATE_NOT_COMING: "not_coming"}
	want := in.GetComing()
	before, after := states[recorded(coming)], states[recorded(&want)]
	return audit.Append(ctx, tx, now, audit.Entry{ActorUserID: decider.UserID, ActorRoles: decider.Roles, Action: audit.RegisteredLate,
		SubjectKind: audit.KindStudent, SubjectID: r.StudentID, RelatedID: a.id, Field: a.title, Before: before, After: after, Reason: reason, Override: true})
}

// lateSettled tells the other guardians with custody the decision with its reason; core tells whoever asked for it. A guardian who waits
// for a decision about a request of her own is told that one, not this one. It runs after every decision, in its transaction, and reads
// what was decided.
func (s *Service) lateSettled(ctx context.Context, tx pgx.Tx, now time.Time, r override.Request) error {
	var state, reason, decider, name string
	if err := tx.QueryRow(ctx, `
		SELECT q.status, coalesce(q.decision_reason, ''), u.user_id::text, u.first_name || ' ' || u.last_name
		FROM override_requests q JOIN users u ON u.user_id = q.decided_by WHERE q.request_id = $1::uuid`, r.ID).Scan(&state, &reason, &decider, &name); err != nil {
		return err
	}
	a, err := load(ctx, tx, r.TargetID, "")
	if err != nil {
		return err
	}
	custody, err := column(ctx, tx, `
		SELECT g.user_id::text FROM student_guardians sg JOIN guardians g USING (guardian_id)
		WHERE sg.student_id = $1::uuid AND sg.valid_period @> $2::date AND sg.custody AND NOT sg.info_only AND NOT (g.user_id = ANY($3::uuid[]))
		  AND NOT EXISTS (SELECT 1 FROM override_requests q WHERE q.kind = $4 AND q.status = 'PENDING' AND q.target_id = $5::uuid AND q.student_id = $1::uuid
		                  AND (q.requested_by = g.user_id OR g.user_id = ANY(q.also_requested_by)))`,
		r.StudentID, iso(dayOf(now)), append([]string{r.RequestedBy}, r.Also...), KindLate, a.id)
	if err != nil {
		return err
	}
	batch := notify.NewBatch(decider, now)
	if _, err := batch.Add(ctx, tx, notify.Notice{Kind: KindLateDecided, SubjectKind: notify.SubjectStudent, SubjectID: r.StudentID, RelatedID: a.id,
		Params: notify.Params{Before: strings.ToLower(state), After: a.title, Message: name, Subject: reason}}, custody...); err != nil {
		return err
	}
	if err := batch.Close(ctx, tx); err != nil {
		return err
	}
	return answeredLive(ctx, tx, now, a, r.StudentID)
}

// registrations reads one row per child for whoever manages the event.
func registrations(ctx context.Context, tx pgx.Tx, p session.Principal, now time.Time, id string) (record, *commv1.ListRegistrationsResponse, error) {
	a, err := load(ctx, tx, id, "")
	if err != nil {
		return a, nil, err
	}
	if !a.managedBy(p) {
		return a, nil, denied("announcement")
	}
	rows, err := tx.Query(ctx, `
		SELECT s.student_id::text, st.first_name || ' ' || st.last_name, coalesce(c.name, ''), r.coming, coalesce(r.answers, '{}'),
		       coalesce(u.first_name || ' ' || u.last_name, ''), r.answered_at, coalesce(r.override_reason, ''),
		       EXISTS (SELECT 1 FROM override_requests q WHERE q.kind = $3 AND q.status = 'PENDING' AND q.target_id = s.announcement_id AND q.student_id = s.student_id)
		FROM announcement_students s JOIN students st USING (student_id)
		LEFT JOIN student_enrollments e ON e.student_id = s.student_id AND e.active_period @> $2::date
		LEFT JOIN classes c ON c.class_id = e.class_id
		LEFT JOIN announcement_responses r ON r.announcement_id = s.announcement_id AND r.student_id = s.student_id
		LEFT JOIN users u ON u.user_id = r.answered_by
		WHERE s.announcement_id = $1::uuid AND s.left_on IS NULL ORDER BY st.last_name, st.first_name, st.student_id`, a.id, iso(dayOf(now)), KindLate)
	if err != nil {
		return a, nil, err
	}
	out := &commv1.ListRegistrationsResponse{Questions: a.questions}
	out.Rows, err = pgx.CollectRows(rows, func(r pgx.CollectableRow) (*commv1.RegistrationRow, error) {
		x := &commv1.RegistrationRow{State: commv1.RegistrationState_REGISTRATION_STATE_OPEN}
		var coming *bool
		var at *time.Time
		var open bool
		if err := r.Scan(&x.StudentId, &x.Name, &x.ClassName, &coming, &x.Answers, &x.ByName, &at, &x.ExceptionReason, &open); err != nil {
			return nil, err
		}
		if at != nil {
			x.At = timestamppb.New(*at)
			x.State = commv1.RegistrationState_REGISTRATION_STATE_NOT_COMING
			if *coming {
				x.State = commv1.RegistrationState_REGISTRATION_STATE_REGISTERED
				out.Registered++
			}
		}
		if open {
			x.State = commv1.RegistrationState_REGISTRATION_STATE_REQUESTED
			out.Requests++
		}
		return x, nil
	})
	if err != nil || out.Requests == 0 {
		return a, out, err
	}
	ids := make([]string, len(out.Rows))
	for i, x := range out.Rows {
		ids[i] = x.StudentId
	}
	late, err := lateRequests(ctx, tx, []string{a.id}, ids, p.UserID)
	for _, x := range out.Rows {
		for _, q := range late[[2]string{a.id, x.StudentId}] {
			x.Requests = append(x.Requests, q.request)
		}
	}
	return a, out, err
}

// ListRegistrations lists the registrations of an event.
func (s AnnouncementService) ListRegistrations(ctx context.Context, req *commv1.ListRegistrationsRequest) (out *commv1.ListRegistrationsResponse, err error) {
	err = s.read(ctx, "listing the registrations", func(tx pgx.Tx, p session.Principal, now time.Time) error {
		_, out, err = registrations(ctx, tx, p, now, req.GetAnnouncementId())
		return err
	})
	return out, err
}

// ExportRegistrations writes the registrations as CSV in the caller's language.
func (s AnnouncementService) ExportRegistrations(ctx context.Context, req *commv1.ExportRegistrationsRequest) (*commv1.ExportRegistrationsResponse, error) {
	out := &commv1.ExportRegistrationsResponse{ContentType: "text/csv; charset=utf-8"}
	return out, s.read(ctx, "exporting the registrations", func(tx pgx.Tx, p session.Principal, now time.Time) error {
		_, list, err := registrations(ctx, tx, p, now, req.GetAnnouncementId())
		if err != nil {
			return err
		}
		var tag string
		if err := tx.QueryRow(ctx, `SELECT preferred_locale FROM users WHERE user_id = $1::uuid`, p.UserID).Scan(&tag); err != nil {
			return err
		}
		l := i18n.Parse(tag)
		t := func(k i18n.Key) string { return i18n.T(l, k, nil) }
		header := append([]string{t(i18n.RegistrationsName), t(i18n.RegistrationsClass), t(i18n.RegistrationsState)}, list.GetQuestions()...)
		header = append(header, t(i18n.RegistrationsBy), t(i18n.RegistrationsAt), t(i18n.RegistrationsReason))
		states := map[commv1.RegistrationState]i18n.Key{
			commv1.RegistrationState_REGISTRATION_STATE_OPEN: i18n.RegistrationsOpen, commv1.RegistrationState_REGISTRATION_STATE_REGISTERED: i18n.RegistrationsComing,
			commv1.RegistrationState_REGISTRATION_STATE_NOT_COMING: i18n.RegistrationsNot, commv1.RegistrationState_REGISTRATION_STATE_REQUESTED: i18n.RegistrationsRequest,
		}
		var rows [][]string
		for _, r := range list.GetRows() {
			row := []string{r.GetName(), r.GetClassName(), t(states[r.GetState()])}
			for i := range list.GetQuestions() {
				cell := ""
				if i < len(r.GetAnswers()) {
					cell = t(i18n.RegistrationsNo)
					if r.GetAnswers()[i] {
						cell = t(i18n.RegistrationsYes)
					}
				}
				row = append(row, cell)
			}
			at := ""
			if r.GetAt() != nil {
				at = r.GetAt().AsTime().In(clock.Zurich).Format("02.01.2006 15:04")
			}
			rows = append(rows, append(row, r.GetByName(), at, r.GetExceptionReason()))
		}
		out.FileName = strings.ToLower(t(i18n.RegistrationsFile)) + "-" + iso(dayOf(now)) + ".csv"
		out.Data, err = adapters.WriteCSV(header, rows)
		return err
	})
}
