package health

import (
	"context"
	"errors"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/types/known/timestamppb"

	"github.com/helios57/schulkern/backend/internal/core/accesslog"
	"github.com/helios57/schulkern/backend/internal/core/auth"
	"github.com/helios57/schulkern/backend/internal/core/authz"
	"github.com/helios57/schulkern/backend/internal/core/contacts"
	"github.com/helios57/schulkern/backend/internal/core/duty"
	"github.com/helios57/schulkern/backend/internal/core/people"
	"github.com/helios57/schulkern/backend/internal/core/session"
	healthv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/health/v1"
)

// circle is what a teacher is to a student today: her class teacher, her coach (or the deputy who stands in for
// her at this student) or the substitute of one of them in her window. The first two read the note too.
type circle struct{ class, coach, substitute bool }

func (c circle) card() bool { return c.class || c.coach || c.substitute }
func (c circle) note() bool { return c.class || c.coach }

func (s *Service) circleOf(ctx context.Context, db people.Querier, now time.Time, p session.Principal, x record) (circle, error) {
	c := circle{class: x.classTeacherID == p.UserID, coach: x.coachedBy(p.UserID)}
	if c.note() {
		return c, nil
	}
	whom, err := s.duty.StandsInFor(ctx, db, now, p.UserID)
	c.substitute = slices.Contains(whom, x.id)
	return c, err
}

// GetHealthSummary reads the allergies or the safety flag for the student's page. They are no health tier, so nothing is logged.
func (s *Service) GetHealthSummary(ctx context.Context, req *healthv1.GetHealthSummaryRequest) (*healthv1.GetHealthSummaryResponse, error) {
	p, err := principal(ctx)
	if err != nil {
		return nil, err
	}
	if !isUUID(req.GetStudentId()) {
		return nil, invalid("student_id")
	}
	now := s.clock.Now()
	out := &healthv1.GetHealthSummaryResponse{}
	err = s.access(ctx, func(tx pgx.Tx) error {
		x, err := load(ctx, tx, duty.DayOf(now), req.GetStudentId())
		if err != nil {
			return err
		}
		office := p.Roles&authz.Office != 0
		if p.Roles.Has(authz.RoleTeacher) {
			c, err := s.circleOf(ctx, tx, now, p, x)
			if err != nil {
				return err
			}
			out.CanOpenCard = c.card()
			if !office && !c.card() {
				teaches, err := s.duty.Teaches(ctx, tx, duty.DayOf(now), p.UserID, x.id)
				if err != nil {
					return err
				}
				if !teaches {
					return errDenied
				}
			}
		}
		st, err := s.standingOf(ctx, tx, now, p, x.id)
		if err != nil {
			return err
		}
		if out.CanKeepImportantInfo = st.change; st.decide {
			if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM student_important_info_reports WHERE student_id = $1::uuid)`, x.id).Scan(&out.ImportantInfoReported); err != nil {
				return err
			}
		}
		out.Allergies, out.SafetyFlag, out.CanReadSingleCase = x.allergies(), x.flag, p.Roles.Has(authz.RoleSchoolAdmin)
		return nil
	})
	if errors.Is(err, errNoStudent) {
		err = errDenied
	}
	if err != nil {
		return nil, s.done("reading the allergies", err)
	}
	return out, nil
}

// ListEmergencyCards lists the students whose card the teacher opens.
func (s *Service) ListEmergencyCards(ctx context.Context, _ *healthv1.ListEmergencyCardsRequest) (*healthv1.ListEmergencyCardsResponse, error) {
	p, err := principal(ctx)
	if err != nil {
		return nil, err
	}
	now := s.clock.Now()
	out := &healthv1.ListEmergencyCardsResponse{}
	err = s.access(ctx, func(tx pgx.Tx) error {
		whom, err := s.duty.StandsInFor(ctx, tx, now, p.UserID)
		if err != nil {
			return err
		}
		if whom == nil {
			whom = []string{}
		}
		list, err := loadAll(ctx, tx, duty.DayOf(now), `c.class_teacher_user_id = $2::uuid OR t.user_id = $2::uuid OR coach_deputy_for(t.user_id, s.student_id, $1::date) = $2::uuid OR s.student_id = ANY($3::uuid[])`, p.UserID, whom)
		if err != nil {
			return err
		}
		for _, x := range list {
			row := &healthv1.EmergencyCardRow{Student: x.student(), OwnClass: x.classTeacherID == p.UserID, Coachee: x.coachedBy(p.UserID),
				Allergies: x.allergies(), SafetyFlag: x.flag}
			row.Substitute = !row.OwnClass && !row.Coachee
			out.Rows = append(out.Rows, row)
		}
		out.OnDuty, err = s.duty.OnDuty(ctx, tx, now, authz.Subject{UserID: p.UserID, Roles: p.Roles})
		return err
	})
	if err != nil {
		return nil, s.done("listing the cards", err)
	}
	return out, nil
}

// card builds the card of a student and appends its entry: the last statement of the transaction.
func (s *Service) card(ctx context.Context, tx pgx.Tx, now time.Time, p session.Principal, x record, purpose string) (*healthv1.EmergencyCard, error) {
	list, err := contacts.Of(ctx, tx, duty.DayOf(now), x.id)
	if err != nil {
		return nil, err
	}
	hint := s.open(x.hint, x.id, FieldHint)
	e := accesslog.Entry{At: now, Actor: p.UserID, Role: asTeacher, Action: accesslog.Read, Student: x.id, Fields: []string{fieldCard}, Purpose: purpose}
	if x.flag {
		// What stays after a revoked consent is shown for the child's vital interest, and the log says so (REQ-CUST-GOV-004).
		e.Fields = append(e.Fields, fieldFlag)
		if purpose == purposeCard {
			e.Purpose = purposeVital
		}
	}
	if err := s.entry(ctx, tx, e, map[string]opened{FieldHint: hint}); err != nil {
		return nil, err
	}
	return &healthv1.EmergencyCard{Student: x.full(), Allergies: x.allergies(), EmergencyHint: hint.proto(), SafetyFlag: x.flag,
		Contacts: list.Proto().Contacts, ReadAt: timestamppb.New(now)}, nil
}

// OpenEmergencyCard opens the card for the class teacher, the coach and their substitute, with the second factor.
func (s *Service) OpenEmergencyCard(ctx context.Context, req *healthv1.OpenEmergencyCardRequest) (*healthv1.OpenEmergencyCardResponse, error) {
	p, err := principal(ctx)
	if err != nil {
		return nil, err
	}
	if !isUUID(req.GetStudentId()) {
		return nil, invalid("student_id")
	}
	now := s.clock.Now()
	out := &healthv1.OpenEmergencyCardResponse{}
	err = s.access(ctx, func(tx pgx.Tx) error {
		x, err := load(ctx, tx, duty.DayOf(now), req.GetStudentId())
		if err != nil {
			return err
		}
		c, err := s.circleOf(ctx, tx, now, p, x)
		if err != nil {
			return err
		}
		if !c.card() {
			return errDenied
		}
		if err := auth.StepUp(ctx, tx, p.SessionID, now); err != nil {
			return err
		}
		out.CanReadNote = c.note()
		out.Card, err = s.card(ctx, tx, now, p, x, purposeCard)
		return err
	})
	if err = s.refused(ctx, p, req.GetStudentId(), fieldCard, err); err != nil {
		return nil, s.done("opening a card", err)
	}
	return out, nil
}

// refused logs err when it is a refusal; an unknown student gets the same answer.
func (s *Service) refused(ctx context.Context, p session.Principal, studentID, field string, err error) error {
	if errors.Is(err, errNoStudent) {
		return errDenied
	}
	if errors.Is(err, errDenied) {
		return s.refuse(ctx, p, studentID, field, errDenied)
	}
	return err
}

// ReadParentsNote opens the note for the class teacher and the coach, with the second factor: an access of its own.
func (s *Service) ReadParentsNote(ctx context.Context, req *healthv1.ReadParentsNoteRequest) (*healthv1.ReadParentsNoteResponse, error) {
	p, err := principal(ctx)
	if err != nil {
		return nil, err
	}
	if !isUUID(req.GetStudentId()) {
		return nil, invalid("student_id")
	}
	now := s.clock.Now()
	out := &healthv1.ReadParentsNoteResponse{ReadAt: timestamppb.New(now)}
	err = s.access(ctx, func(tx pgx.Tx) error {
		x, err := load(ctx, tx, duty.DayOf(now), req.GetStudentId())
		if err != nil {
			return err
		}
		c, err := s.circleOf(ctx, tx, now, p, x)
		if err != nil {
			return err
		}
		if !c.note() {
			return errDenied
		}
		if err := auth.StepUp(ctx, tx, p.SessionID, now); err != nil {
			return err
		}
		note := s.open(x.note, x.id, FieldNote)
		out.ParentsNote = note.proto()
		return s.entry(ctx, tx, accesslog.Entry{At: now, Actor: p.UserID, Role: asTeacher, Action: accesslog.Read, Student: x.id, Purpose: purposeNote},
			map[string]opened{FieldNote: note})
	})
	if err = s.refused(ctx, p, req.GetStudentId(), FieldNote, err); err != nil {
		return nil, s.done("opening a note", err)
	}
	return out, nil
}

// ReadHealthInSingleCase shows a school admin allergies, hint and note in a single case; her reason stands in the log.
func (s *Service) ReadHealthInSingleCase(ctx context.Context, req *healthv1.ReadHealthInSingleCaseRequest) (*healthv1.ReadHealthInSingleCaseResponse, error) {
	p, err := principal(ctx)
	if err != nil {
		return nil, err
	}
	if !isUUID(req.GetStudentId()) {
		return nil, invalid("student_id")
	}
	reason := strings.TrimSpace(req.GetReason())
	if reason == "" || utf8.RuneCountInString(reason) > MaxReason {
		return nil, invalid("reason")
	}
	now := s.clock.Now()
	out := &healthv1.ReadHealthInSingleCaseResponse{ReadAt: timestamppb.New(now)}
	err = s.access(ctx, func(tx pgx.Tx) error {
		if err := auth.StepUp(ctx, tx, p.SessionID, now); err != nil {
			return err
		}
		x, err := load(ctx, tx, duty.DayOf(now), req.GetStudentId())
		if errors.Is(err, errNoStudent) {
			return status.Error(codes.NotFound, "student")
		}
		if err != nil {
			return err
		}
		hint, note := s.open(x.hint, x.id, FieldHint), s.open(x.note, x.id, FieldNote)
		out.Student, out.Allergies, out.SafetyFlag = x.student(), x.allergies(), x.flag
		out.EmergencyHint, out.ParentsNote = hint.proto(), note.proto()
		return s.entry(ctx, tx, accesslog.Entry{At: now, Actor: p.UserID, Role: asAdmin, Action: accesslog.Read, Student: x.id, Fields: []string{fieldProfile},
			Purpose: purposeSingle, Reason: reason}, map[string]opened{FieldHint: hint, FieldNote: note})
	})
	if err != nil {
		return nil, s.done("reading in a single case", err)
	}
	return out, nil
}
