package health

import (
	"context"
	"errors"
	"slices"
	"strings"
	"time"
	"unicode/utf8"
	"uuid"

	"github.com/jackc/pgx/v5"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/timestamppb"

	"github.com/helios57/schulkern/backend/internal/core/accesslog"
	"github.com/helios57/schulkern/backend/internal/core/attending"
	"github.com/helios57/schulkern/backend/internal/core/audit"
	"github.com/helios57/schulkern/backend/internal/core/auth"
	"github.com/helios57/schulkern/backend/internal/core/authz"
	"github.com/helios57/schulkern/backend/internal/core/consent"
	"github.com/helios57/schulkern/backend/internal/core/duty"
	"github.com/helios57/schulkern/backend/internal/core/events"
	"github.com/helios57/schulkern/backend/internal/core/importantinfo"
	"github.com/helios57/schulkern/backend/internal/core/notify"
	"github.com/helios57/schulkern/backend/internal/core/people"
	"github.com/helios57/schulkern/backend/internal/core/session"
	healthv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/health/v1"
)

// EmergencyList implements EmergencyListService (slice 9B.16; REQ-CUST-GOV-070, -071): the important information of a child, which package importantinfo
// keeps for every list of the school, and the emergency list to hang up. standingOf is the one place that says who may do what for a child.
type EmergencyList struct {
	healthv1.UnimplementedEmergencyListServiceServer
	*Service
}

// EmergencyList returns the service of the emergency list; the refusals of both services are counted together.
func (s *Service) EmergencyList() *EmergencyList { return &EmergencyList{Service: s} }

// EventImportant is the type of the live event of a changed text, report or consent.
var EventImportant = string((&healthv1.ImportantInfoChanged{}).ProtoReflect().Descriptor().FullName())

// The purposes of the entries of the access log, and the role of the secretary.
const (
	purposeImportant  = "IMPORTANT_INFO"
	purposeReported   = "IMPORTANT_INFO_REPORT"
	purposeList       = "EMERGENCY_LIST"
	fieldListConsent  = "emergency_list_consent"
	asSecretary       = "SECRETARY"
	asCare            = "CARE_STAFF"
	maxFoot           = 300
	fieldFoot         = "emergency_list_foot"
	fieldListPDF      = "emergency_list_pdf"
	methodSaveInfo    = "SaveImportantInfo"
	methodReportInfo  = "ReportImportantInfo"
	methodDecideInfo  = "DecideImportantInfoReport"
	methodListConsent = "SetEmergencyListConsent"
)

// standing is what a person is to a child here: role "" is nobody.
type standing struct {
	role string
	// family: she reports a change and decides about the list; change: she writes the text; decide: she decides about a report.
	family, change, decide bool
}

// officeRole is the role in which somebody of the office acts.
func officeRole(p session.Principal) string {
	if p.Roles.Has(authz.RoleSchoolAdmin) {
		return asAdmin
	}
	return asSecretary
}

// standingOf decides once for every call about a child. Whoever is her guardian, or is kept from her by a restriction, is nothing more than that,
// whatever she is at the school (people.OwnChildren); then the office; then the coach, and her deputy during her days (head of the partner school,
// 2026-12-25; PROFILES §3). Between two school years the coach of her last day counts.
func (s *Service) standingOf(ctx context.Context, tx pgx.Tx, now time.Time, p session.Principal, studentID string) (standing, error) {
	own, err := people.OwnChildren(ctx, tx, duty.DayOf(now), p.UserID)
	if err != nil {
		return standing{}, err
	}
	if own[studentID] {
		role, err := familyOf(ctx, tx, now, p, studentID)
		if err != nil || role != asGuardian {
			return standing{}, err
		}
		return standing{role: asGuardian, family: true}, nil
	}
	if p.Roles&authz.Office != 0 {
		var there bool
		err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM students WHERE student_id = $1::uuid)`, studentID).Scan(&there)
		if err != nil || !there {
			return standing{}, err
		}
		return standing{role: officeRole(p), change: true, decide: true}, nil
	}
	if !p.Roles.Has(authz.RoleTeacher) {
		return standing{}, nil
	}
	r, err := responsibleFor(ctx, tx, now, studentID)
	if err != nil || !r.ActsAsCoach(p.UserID) {
		return standing{}, err
	}
	return standing{role: asTeacher, change: true}, nil
}

// responsibleFor are the child's coach, "" for none: that of the day whose class is hers (attending.At), and who stands in for her today.
func responsibleFor(ctx context.Context, tx pgx.Tx, now time.Time, studentID string) (people.Responsible, error) {
	here, _, err := attending.At(ctx, tx, duty.DayOf(now), studentID)
	if err != nil {
		return people.Responsible{}, err
	}
	day, ok := here[studentID]
	if !ok {
		return people.Responsible{}, nil
	}
	return people.ResponsibleFor(ctx, tx, day, duty.DayOf(now), studentID)
}

// canonical is an ID as the database spells it; the rights and the sealed values are bound to it.
func canonical(id string) (string, bool) {
	u, err := uuid.Parse(id)
	return u.String(), err == nil
}

// GetImportantInfo reads the text, the open report and the consent. See the contract in emergency_list.proto.
func (s *EmergencyList) GetImportantInfo(ctx context.Context, req *healthv1.GetImportantInfoRequest) (*healthv1.GetImportantInfoResponse, error) {
	p, err := principal(ctx)
	if err != nil {
		return nil, err
	}
	id, ok := canonical(req.GetStudentId())
	if !ok {
		return nil, invalid("student_id")
	}
	now := s.clock.Now()
	out := &healthv1.GetImportantInfoResponse{}
	err = s.access(ctx, func(tx pgx.Tx) error {
		st, err := s.standingOf(ctx, tx, now, p, id)
		if err != nil {
			return err
		}
		if st.role == "" {
			return errDenied
		}
		if !st.family {
			if err := auth.StepUp(ctx, tx, p.SessionID, now); err != nil {
				return err
			}
		}
		x, err := importantinfo.Of(ctx, tx, s.keys, id)
		if err != nil {
			return err
		}
		k, err := consent.Read(ctx, tx, id, consent.EmergencyList)
		if err != nil {
			return err
		}
		out.Text, out.RowVersion, out.ChangedAt, out.ChangedByName = sealedText(x.Text), x.Version, stamp(&x.At), x.By
		out.OnList, out.ConsentAt, out.ConsentByName = k.Stands(), stamp(&k.GivenAt), k.GivenBy
		if !k.RevokedAt.IsZero() {
			out.ConsentAt, out.ConsentByName = stamp(&k.RevokedAt), k.RevokedBy
		}
		out.CanChange, out.CanDecide, out.CanReport = st.change, st.decide, st.family
		// Whom a pickup restriction names reads the text and the report, but not who else wrote or agreed (authz.OpenToNamed).
		hideOthers := false
		if st.family {
			banned, err := people.RestrictedFor(ctx, tx, people.Days{From: duty.DayOf(now)}, p.UserID)
			if err != nil {
				return err
			}
			if hideOthers = banned[id]; hideOthers {
				out.ChangedByName, out.ConsentByName = "", ""
			}
		}
		e := accesslog.Entry{At: now, Actor: p.UserID, Role: st.role, Action: accesslog.Read, Purpose: purposeImportant}
		if err := importantinfo.Record(ctx, tx, s.log, e, importantinfo.Field, map[string]importantinfo.Text{id: x.Text}); err != nil {
			return err
		}
		if !st.family && !st.decide {
			return nil // the coach is not asked about a report
		}
		r, err := importantinfo.ReportOf(ctx, tx, s.keys, id)
		if err != nil || r.Version == 0 {
			return err
		}
		out.Report = &healthv1.ImportantInfoReport{Text: sealedText(r.Text), RowVersion: r.Version, ReportedAt: timestamppb.New(r.At), ReportedByName: r.By}
		if hideOthers && r.ByID != p.UserID {
			out.Report.ReportedByName = ""
		}
		return importantinfo.Record(ctx, tx, s.log, e, importantinfo.ReportField, map[string]importantinfo.Text{id: r.Text})
	})
	if err = s.refused(ctx, p, id, importantinfo.Field, err); err != nil {
		return nil, s.done("reading the important information", err)
	}
	return out, nil
}

func sealedText(t importantinfo.Text) *healthv1.SealedText {
	return opened{text: t.Value, stored: t.Stored, failure: t.Failure}.proto()
}

// keep runs a change of a child's information once per key: the rights, for staff the second factor, then the child's row.
func (s *EmergencyList) keep(ctx context.Context, key, method, student string, out proto.Message, may func(standing) bool,
	do func(tx pgx.Tx, now time.Time, p session.Principal, st standing, id string) error) error {
	p, err := principal(ctx)
	if err != nil {
		return err
	}
	id, ok := canonical(student)
	if !ok {
		return invalid("student_id")
	}
	var st standing
	err = s.command(ctx, p, key, method, out, func(tx pgx.Tx, now time.Time) (err error) {
		if st, err = s.standingOf(ctx, tx, now, p, id); err != nil {
			return err
		}
		if st.role == "" || !may(st) {
			return errDenied
		}
		if st.family {
			return nil
		}
		return auth.StepUp(ctx, tx, p.SessionID, now)
	}, func(tx pgx.Tx, now time.Time) error {
		if err := people.LockStudents(ctx, tx, []string{id}); err != nil {
			return err
		}
		// Under the lock: a restriction or a change of her rights may have come first.
		if st, err = s.standingOf(ctx, tx, now, p, id); err != nil {
			return err
		}
		if st.role == "" || !may(st) {
			return errDenied
		}
		return do(tx, now, p, st, id)
	})
	if errors.Is(err, importantinfo.ErrStale) {
		err = status.Error(codes.Aborted, "stale")
	}
	if errors.Is(err, importantinfo.ErrUnreadable) {
		err = status.Error(codes.FailedPrecondition, "unreadable")
	}
	return s.done(method, s.refused(ctx, p, id, importantinfo.Field, err))
}

func infoText(text string) (string, error) {
	text = strings.TrimSpace(strings.ReplaceAll(text, "\r\n", "\n"))
	if utf8.RuneCountInString(text) > importantinfo.MaxText {
		return "", invalid("text")
	}
	return text, nil
}

// SaveImportantInfo changes the text directly. See the contract in emergency_list.proto.
func (s *EmergencyList) SaveImportantInfo(ctx context.Context, req *healthv1.SaveImportantInfoRequest) (*healthv1.SaveImportantInfoResponse, error) {
	text, err := infoText(req.GetText())
	if err != nil {
		return nil, err
	}
	out := &healthv1.SaveImportantInfoResponse{}
	return out, s.keep(ctx, req.GetIdempotencyKey(), methodSaveInfo, req.GetStudentId(), out, func(st standing) bool { return st.change },
		func(tx pgx.Tx, now time.Time, p session.Principal, st standing, id string) error {
			w, err := s.write(ctx, tx, now, p, st, id, req.GetRowVersion(), text)
			out.RowVersion, out.Changed, out.GuardiansTold, out.CoachTold = w.version, w.changed, w.guardians, w.coach
			return err
		})
}

// written is what became of a text: its version, whether it is another one, and who reads the notice of it now.
type written struct {
	version                   int64
	changed, guardians, coach bool
}

// write saves the text, tells the guardians with custody and the coach, and appends the entry; the same text again is no change.
func (s *EmergencyList) write(ctx context.Context, tx pgx.Tx, now time.Time, p session.Principal, st standing, id string, version int64, text string) (written, error) {
	var w written
	var err error
	if w.version, w.changed, err = importantinfo.Save(ctx, tx, s.keys, now, id, p.UserID, version, text); err != nil || !w.changed {
		return w, err
	}
	custodians, err := people.CustodiansOf(ctx, tx, duty.DayOf(now), id)
	if err != nil {
		return w, err
	}
	r, err := responsibleFor(ctx, tx, now, id)
	if err != nil {
		return w, err
	}
	// A coach who is kept from the child hears nothing as her coach; with custody she is among the guardians.
	staff, err := notKept(ctx, tx, now, id, []string{r.Coach})
	if err != nil {
		return w, err
	}
	var guardians []string
	for _, c := range custodians {
		guardians = append(guardians, c.UserID)
	}
	told, err := tellImportant(ctx, tx, now, p.UserID, id, KindImportantChanged, slices.Concat(staff, guardians)...)
	if err != nil {
		return w, err
	}
	// An account that never signed in holds the notice for later, but nobody reads it now.
	rows, err := tx.Query(ctx, `SELECT user_id::text FROM users WHERE user_id = ANY($1::uuid[]) AND status = 'ACTIVE'`, told)
	if err != nil {
		return w, err
	}
	reads, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		return w, err
	}
	w.guardians = slices.ContainsFunc(guardians, func(g string) bool { return slices.Contains(reads, g) })
	w.coach = slices.ContainsFunc(staff, func(c string) bool { return slices.Contains(reads, c) })
	if err := importantChanged(ctx, tx, now, id); err != nil {
		return w, err
	}
	action := accesslog.Update
	switch {
	case text == "":
		action = accesslog.Delete
	case w.version == 1:
		action = accesslog.Create
	}
	_, err = accesslog.Append(ctx, tx, accesslog.Entry{At: now, Actor: p.UserID, Role: st.role, Action: action, Student: id, Fields: []string{importantinfo.Field}, Purpose: purposeImportant})
	return w, err
}

// ReportImportantInfo keeps what a guardian reports until the office has decided. See the contract in emergency_list.proto.
func (s *EmergencyList) ReportImportantInfo(ctx context.Context, req *healthv1.ReportImportantInfoRequest) (*healthv1.ReportImportantInfoResponse, error) {
	text, err := infoText(req.GetText())
	if err != nil {
		return nil, err
	}
	out := &healthv1.ReportImportantInfoResponse{}
	return out, s.keep(ctx, req.GetIdempotencyKey(), methodReportInfo, req.GetStudentId(), out, func(st standing) bool { return st.family },
		func(tx pgx.Tx, now time.Time, p session.Principal, st standing, id string) error {
			x, err := importantinfo.Of(ctx, tx, s.keys, id)
			if err != nil {
				return err
			}
			if x.Version != req.GetRowVersion() {
				return importantinfo.ErrStale
			}
			// The other parent may have reported something else meanwhile: hers is shown, never replaced unseen.
			open, err := importantinfo.ReportOf(ctx, tx, s.keys, id)
			if err != nil {
				return err
			}
			if open.Version != req.GetReportVersion() {
				return importantinfo.ErrStale
			}
			if x.Unreadable() || open.Unreadable() {
				return importantinfo.ErrUnreadable
			}
			e := accesslog.Entry{At: now, Actor: p.UserID, Role: st.role, Action: accesslog.Update, Student: id, Fields: []string{importantinfo.ReportField}, Purpose: purposeReported}
			if x.Failure == nil && x.Value == text {
				dropped, err := importantinfo.DropReport(ctx, tx, id)
				if err != nil || !dropped {
					return err
				}
				e.Action = accesslog.Delete
			} else {
				if err := importantinfo.SaveReport(ctx, tx, s.keys, now, id, p.UserID, text); err != nil {
					return err
				}
				who, err := deciders(ctx, tx, now, id)
				if err != nil {
					return err
				}
				if _, err := tellImportant(ctx, tx, now, p.UserID, id, KindImportantReported, who...); err != nil {
					return err
				}
			}
			if err := importantChanged(ctx, tx, now, id); err != nil {
				return err
			}
			_, err = accesslog.Append(ctx, tx, e)
			return err
		})
}

// DecideImportantInfoReport confirms a report or does not take it over. See the contract in emergency_list.proto.
func (s *EmergencyList) DecideImportantInfoReport(ctx context.Context, req *healthv1.DecideImportantInfoReportRequest) (*healthv1.DecideImportantInfoReportResponse, error) {
	out := &healthv1.DecideImportantInfoReportResponse{}
	return out, s.keep(ctx, req.GetIdempotencyKey(), methodDecideInfo, req.GetStudentId(), out, func(st standing) bool { return st.decide },
		func(tx pgx.Tx, now time.Time, p session.Principal, st standing, id string) error {
			r, err := importantinfo.ReportOf(ctx, tx, s.keys, id)
			if err != nil {
				return err
			}
			if r.Version == 0 || r.Version != req.GetReportVersion() {
				return importantinfo.ErrStale
			}
			// What does not open now is neither taken over nor thrown away: its key may come back. One the operator gave up can only go.
			if r.Unreadable() || req.GetConfirm() && r.Failure != nil {
				return importantinfo.ErrUnreadable
			}
			if _, err := importantinfo.DropReport(ctx, tx, id); err != nil {
				return err
			}
			if req.GetConfirm() {
				if _, err := s.write(ctx, tx, now, p, st, id, req.GetRowVersion(), r.Value); err != nil {
					return err
				}
			} else if _, err := tellImportant(ctx, tx, now, p.UserID, id, KindImportantDeclined, r.ByID); err != nil {
				return err
			}
			// Also when the text says so already: the report is gone, for every open page and for the log.
			if err := importantChanged(ctx, tx, now, id); err != nil {
				return err
			}
			_, err = accesslog.Append(ctx, tx, accesslog.Entry{At: now, Actor: p.UserID, Role: st.role, Action: accesslog.Delete, Student: id, Fields: []string{importantinfo.ReportField}, Purpose: purposeReported})
			return err
		})
}

// SetEmergencyListConsent keeps whether the text may stand on the list on the wall. See the contract in emergency_list.proto.
func (s *EmergencyList) SetEmergencyListConsent(ctx context.Context, req *healthv1.SetEmergencyListConsentRequest) (*healthv1.SetEmergencyListConsentResponse, error) {
	out := &healthv1.SetEmergencyListConsentResponse{}
	return out, s.keep(ctx, req.GetIdempotencyKey(), methodListConsent, req.GetStudentId(), out, func(st standing) bool { return st.family },
		func(tx pgx.Tx, now time.Time, p session.Principal, st standing, id string) error {
			action, set := accesslog.Create, consent.Give
			if !req.GetAgree() {
				action, set = accesslog.Delete, consent.Revoke
			}
			err := set(ctx, tx, now, id, consent.EmergencyList, p.UserID)
			if errors.Is(err, consent.ErrGiven) || errors.Is(err, consent.ErrNotGiven) {
				return nil // it holds already
			}
			if err != nil {
				return err
			}
			if err := importantChanged(ctx, tx, now, id); err != nil {
				return err
			}
			_, err = accesslog.Append(ctx, tx, accesslog.Entry{At: now, Actor: p.UserID, Role: st.role, Action: action, Student: id, Fields: []string{fieldListConsent}, Purpose: purposeConsent})
			return err
		})
}

// importantChanged tells the open pages and lists that something about a child's information changed, by her ID alone; "" is a printed list.
// It names the child: it is written to no guardian whom a pickup restriction names from today on, and the stream keeps it from staff she is kept from
// (core events, withheld).
func importantChanged(ctx context.Context, tx pgx.Tx, now time.Time, studentID string) error {
	scopes := []string{events.ScopeOffice}
	entity := audit.SchoolID
	if studentID != "" {
		entity = studentID
		scopes = append(scopes, events.ScopeTeachers, events.ScopeCare)
		today := duty.DayOf(now)
		guardians, err := people.InformedGuardians(ctx, tx, today, people.Days{From: today}, studentID)
		if err != nil {
			return err
		}
		for _, g := range people.WithCustody(guardians) {
			scopes = append(scopes, events.UserScope(g.UserID))
		}
	}
	payload, err := proto.Marshal(&healthv1.ImportantInfoChanged{StudentId: studentID})
	if err != nil {
		return err
	}
	return events.Append(ctx, tx, now, events.New{Scopes: scopes, Type: EventImportant, EntityID: entity, Payload: payload})
}

// deciders are the active accounts that confirm a report about the child: the secretaries, or the school admins while no secretary may, because
// there is none or it is her own child.
func deciders(ctx context.Context, tx pgx.Tx, now time.Time, studentID string) ([]string, error) {
	rows, err := tx.Query(ctx, `SELECT user_id::text FROM users WHERE roles_at(user_id, roles, $2) & $1 <> 0 AND status = 'ACTIVE' ORDER BY user_id`, int32(authz.RoleSecretary), now)
	if err != nil {
		return nil, err
	}
	who, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		return nil, err
	}
	if who, err = notKept(ctx, tx, now, studentID, who); err != nil || len(who) > 0 {
		return who, err
	}
	if who, err = admins(ctx, tx, now); err != nil {
		return nil, err
	}
	return notKept(ctx, tx, now, studentID, who)
}

// notKept leaves out of the staff whoever reads about the child only as a guardian does, or is kept from her by a restriction.
func notKept(ctx context.Context, tx pgx.Tx, now time.Time, studentID string, staff []string) ([]string, error) {
	kept, err := people.KeptFrom(ctx, tx, duty.DayOf(now), []string{studentID})
	if err != nil {
		return nil, err
	}
	return slices.DeleteFunc(staff, func(u string) bool { return u == "" || kept[studentID][u] }), nil
}

// tellImportant returns the accounts that got the notice.
func tellImportant(ctx context.Context, tx pgx.Tx, now time.Time, actor, studentID, kind string, who ...string) ([]string, error) {
	batch := notify.NewBatch(actor, now)
	told, err := batch.Add(ctx, tx, notify.Notice{Kind: kind, SubjectKind: notify.SubjectStudent, SubjectID: studentID}, who...)
	if err != nil {
		return nil, err
	}
	return told, batch.Close(ctx, tx)
}
