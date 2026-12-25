package yearrpc

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/timestamppb"

	"github.com/helios57/schulkern/backend/internal/core/audit"
	"github.com/helios57/schulkern/backend/internal/core/command"
	"github.com/helios57/schulkern/backend/internal/core/events"
	"github.com/helios57/schulkern/backend/internal/core/people"
	"github.com/helios57/schulkern/backend/internal/core/schoolyear"
	corev1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/core/v1"
	"github.com/helios57/schulkern/backend/internal/i18n"
)

// EventType is the live event of a change in the year in preparation: for the office, with the ID of the year and nothing else.
const EventType = "schulkern.core.v1.YearPreparationChanged"

// maxStudents is how many children one save changes: more than a school has.
const maxStudents = 1000

// answer maps a refusal of core/schoolyear or core/people to its status; anything else stays what it is (INTERNAL).
func answer(err error) error {
	var invalid schoolyear.ErrInvalid
	var used schoolyear.UsedError
	switch {
	case err == nil:
		return nil
	case errors.As(err, &invalid):
		return command.Invalid(invalid.Field)
	case errors.As(err, &used):
		return command.Refused(fmt.Sprintf("class_used:%d", used.Children))
	case errors.Is(err, schoolyear.ErrNotFound):
		return command.Missing("year")
	case errors.Is(err, schoolyear.ErrReleased):
		return command.Refused("year_released")
	case errors.Is(err, schoolyear.ErrStale):
		return command.Stale()
	case errors.Is(err, schoolyear.ErrNotEmpty):
		return command.Refused("year_not_empty")
	case errors.Is(err, people.ErrInvalid):
		return command.Invalid(strings.TrimPrefix(err.Error(), people.ErrInvalid.Error()+": "))
	case errors.Is(err, people.ErrEmailTaken):
		return status.Error(codes.AlreadyExists, "email")
	case errors.Is(err, people.ErrConflict):
		return status.Error(codes.Aborted, "conflict")
	}
	return err
}

// change runs one change of the preparation and tells the open pages of the office.
func (s *Service) change(ctx context.Context, key, method, yearID string, out proto.Message, do func(tx pgx.Tx, now time.Time, actor schoolyear.Actor) error) error {
	p, err := command.Principal(ctx)
	if err != nil {
		return err
	}
	return s.run.Change(ctx, p, key, method, out, func(tx pgx.Tx, now time.Time) error {
		if err := do(tx, now, schoolyear.Actor{UserID: p.UserID, Roles: p.Roles}); err != nil {
			return answer(err)
		}
		// An empty message always marshals.
		payload, _ := proto.Marshal(&corev1.YearPreparationChanged{})
		return events.Append(ctx, tx, now, events.New{Scopes: []string{events.ScopeOffice}, Type: EventType, EntityID: yearID, RowVersion: now.UnixMicro(), Payload: payload})
	})
}

// ListYearStudents lists the children of the year in preparation.
func (s *Service) ListYearStudents(ctx context.Context, req *corev1.ListYearStudentsRequest) (*corev1.ListYearStudentsResponse, error) {
	if id := req.GetStudentId(); id != "" && !command.IsUUID(id) {
		return nil, command.Missing("student")
	}
	out := &corev1.ListYearStudentsResponse{}
	err := s.run.Read(ctx, "reading the children", func(tx pgx.Tx, _ time.Time) error {
		y, ok, err := schoolyear.InPreparation(ctx, tx)
		if err != nil {
			return err
		}
		if !ok {
			return command.Missing("year")
		}
		list, err := schoolyear.Students(ctx, tx, y.ID, req.GetStudentId())
		if err != nil {
			return err
		}
		if req.GetStudentId() != "" && len(list) == 0 {
			return command.Missing("student")
		}
		out.YearId, out.YearName, out.FirstDay, out.LastDay = y.ID, y.Name, command.WireDay(y.First), command.WireDay(y.Last)
		for _, c := range list {
			out.Students = append(out.Students, studentProto(c))
		}
		classes, err := schoolyear.Classes(ctx, tx, y.ID)
		if err != nil {
			return err
		}
		for _, c := range classes {
			out.Classes = append(out.Classes, classProto(c, 0))
		}
		if out.Coaches, err = persons(ctx, tx, `may_coach(user_id)`); err != nil {
			return err
		}
		rows, err := tx.Query(ctx, `SELECT level_id::text, name FROM school_levels ORDER BY grade_from, name`)
		if err != nil {
			return err
		}
		out.Levels, err = pgx.CollectRows(rows, func(r pgx.CollectableRow) (*corev1.YearLevel, error) {
			x := &corev1.YearLevel{}
			return x, r.Scan(&x.Id, &x.Name)
		})
		return err
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}

var states = map[string]corev1.YearStudentState{
	schoolyear.Stays: corev1.YearStudentState_YEAR_STUDENT_STATE_STAYS, schoolyear.Finishes: corev1.YearStudentState_YEAR_STUDENT_STATE_FINISHES,
	schoolyear.Goes: corev1.YearStudentState_YEAR_STUDENT_STATE_GOES, schoolyear.Enters: corev1.YearStudentState_YEAR_STUDENT_STATE_ENTERS,
}

var lost = map[string]corev1.YearCoachLost{
	"EXIT": corev1.YearCoachLost_YEAR_COACH_LOST_EXIT, "ROLE": corev1.YearCoachLost_YEAR_COACH_LOST_ROLE, "LEVEL": corev1.YearCoachLost_YEAR_COACH_LOST_LEVEL,
}

func studentProto(c schoolyear.Student) *corev1.YearStudent {
	out := &corev1.YearStudent{
		StudentId: c.StudentID, FirstName: c.FirstName, LastName: c.LastName, State: states[c.State],
		Next: &corev1.YearPlace{Grade: int32(c.Grade), ClassId: c.ClassID, ClassName: c.ClassName, LevelId: c.LevelID, LevelName: c.LevelName,
			CoachUserId: c.CoachID, CoachName: c.CoachName},
		Proposal: &corev1.YearPlace{Grade: int32(c.RuleGrade), ClassId: c.RuleClassID, ClassName: c.RuleClassName, LevelId: c.RuleLevelID, LevelName: c.RuleLevelName,
			CoachUserId: c.RuleCoachID, CoachName: c.RuleCoachName},
		ProposalFinishes: c.RuleGoes, Choice: &corev1.YearChoice{}, Version: c.Version, Changed: c.Changed, LevelKept: c.LevelByHand, CoachLost: lost[c.CoachLost],
		FirstDay: command.WireDay(c.FirstDay), Incomplete: c.FromClassID == "" && (c.Guardians == 0 || c.BirthDate == nil), SetByName: c.SetByName,
	}
	if c.FromClassID != "" {
		out.Today = &corev1.YearPlace{Grade: int32(c.FromGrade), ClassId: c.FromClassID, ClassName: c.FromClassName, LevelId: c.FromLevelID, LevelName: c.FromLevelName, CoachName: c.FromCoachName}
	}
	if c.ByHand&schoolyear.HandGoes != 0 {
		out.Choice.Goes = proto.Bool(c.State == schoolyear.Goes)
	}
	// While she goes, her other choices are kept and shown again when she stays after all.
	if h := c.Hand; h.Grade != nil {
		out.Choice.Grade = proto.Int32(int32(*h.Grade))
	}
	out.Choice.ClassId, out.Choice.LevelId, out.Choice.CoachUserId = c.Hand.ClassID, c.Hand.LevelID, c.Hand.CoachID
	if c.SetAt != nil {
		out.SetAt = timestamppb.New(*c.SetAt)
	}
	return out
}

// SaveYearStudents saves what stands by hand for one or many children.
func (s *Service) SaveYearStudents(ctx context.Context, req *corev1.SaveYearStudentsRequest) (*corev1.SaveYearStudentsResponse, error) {
	if n := len(req.GetStudents()); n == 0 || n > maxStudents {
		return nil, command.Invalid("students")
	}
	saves := make([]schoolyear.Save, len(req.GetStudents()))
	ids := make([]string, len(saves))
	for i, x := range req.GetStudents() {
		c := x.GetChoice()
		if c == nil {
			c = &corev1.YearChoice{}
		}
		ids[i] = strings.ToLower(x.GetStudentId())
		saves[i] = schoolyear.Save{StudentID: ids[i], Version: x.GetVersion(), Choice: schoolyear.Choice{Goes: c.Goes, ClassID: c.ClassId, LevelID: c.LevelId, CoachID: c.CoachUserId}}
		if c.Grade != nil {
			grade := int(c.GetGrade())
			saves[i].Grade = &grade
		}
	}
	slices.Sort(ids)
	if len(slices.Compact(slices.Clone(ids))) != len(ids) {
		return nil, command.Invalid("students")
	}
	out := &corev1.SaveYearStudentsResponse{}
	err := s.change(ctx, req.GetIdempotencyKey(), "SaveYearStudents", req.GetYearId(), out, func(tx pgx.Tx, now time.Time, actor schoolyear.Actor) error {
		saved, err := schoolyear.SaveStudents(ctx, tx, now, actor, req.GetYearId(), saves)
		for _, v := range saved {
			out.Versions = append(out.Versions, &corev1.YearStudentVersion{StudentId: v.StudentID, Version: v.Version})
		}
		return err
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}

// SetYearClassMove sends a group to a class of the new year.
func (s *Service) SetYearClassMove(ctx context.Context, req *corev1.SetYearClassMoveRequest) (*corev1.SetYearClassMoveResponse, error) {
	out := &corev1.SetYearClassMoveResponse{}
	err := s.change(ctx, req.GetIdempotencyKey(), "SetYearClassMove", req.GetYearId(), out, func(tx pgx.Tx, now time.Time, actor schoolyear.Actor) (err error) {
		out.Version, err = schoolyear.SetMove(ctx, tx, now, actor, req.GetYearId(), schoolyear.Move{FromClassID: req.GetFromClassId(), Grade: int(req.GetGrade()),
			ToClassID: req.GetToClassId(), Version: req.GetVersion()})
		return err
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}

// AddYearStudent adds a child who enters with the new year. Her guardian's rights begin with her first day, so neither the child nor the account
// is in a list, a number or an invitation of the current year.
func (s *Service) AddYearStudent(ctx context.Context, req *corev1.AddYearStudentRequest) (*corev1.AddYearStudentResponse, error) {
	birth, ok := command.Day(req.GetBirthDate())
	if req.GetBirthDate() != nil && !ok {
		return nil, command.Invalid("birth_date")
	}
	first, ok := command.Day(req.GetFirstDay())
	if req.GetFirstDay() != nil && !ok {
		return nil, command.Invalid("first_day")
	}
	if req.GetLocale() == "" {
		return nil, command.Invalid("locale")
	}
	out := &corev1.AddYearStudentResponse{}
	err := s.change(ctx, req.GetIdempotencyKey(), "AddYearStudent", req.GetYearId(), out, func(tx pgx.Tx, now time.Time, actor schoolyear.Actor) error {
		y, err := schoolyear.Hold(ctx, tx, req.GetYearId())
		if err != nil {
			return err
		}
		if first.IsZero() {
			first = y.First
		}
		if first.Before(y.First) || first.After(y.Last) {
			return schoolyear.ErrInvalid{Field: "first_day"}
		}
		student := people.NewStudent{FirstName: req.GetFirstName(), LastName: req.GetLastName(), Locale: i18n.Locale(req.GetLocale()), CreatedBy: actor.UserID, Waits: true}
		if !birth.IsZero() {
			student.BirthDate = &birth
		}
		if out.StudentId, err = people.AddStudent(ctx, tx, now, student); err != nil {
			return err
		}
		if err := audit.Append(ctx, tx, now, audit.Entry{ActorUserID: actor.UserID, ActorRoles: actor.Roles, Action: audit.PersonCreated, SubjectKind: audit.KindStudent, SubjectID: out.StudentId}); err != nil {
			return err
		}
		if req.GetGuardianEmail() != "" || req.GetGuardianFirstName() != "" || req.GetGuardianLastName() != "" {
			guardian, created, _, err := people.LinkGuardian(ctx, tx, now, first, out.StudentId, people.NewGuardian{FirstName: req.GetGuardianFirstName(), LastName: req.GetGuardianLastName(),
				Email: req.GetGuardianEmail(), Locale: i18n.Locale(req.GetLocale()), Flags: people.DefaultFlags, CreatedBy: actor.UserID})
			if err != nil {
				return err
			}
			if created {
				if err := audit.Append(ctx, tx, now, audit.Entry{ActorUserID: actor.UserID, ActorRoles: actor.Roles, Action: audit.PersonCreated, SubjectKind: audit.KindGuardian, SubjectID: guardian}); err != nil {
					return err
				}
			}
			if err := audit.Append(ctx, tx, now, audit.Entry{ActorUserID: actor.UserID, ActorRoles: actor.Roles, Action: audit.GuardianLinked, SubjectKind: audit.KindGuardian, SubjectID: guardian,
				RelatedID: out.StudentId, Field: "flags", After: strings.Join(people.DefaultFlags.Names(), ",")}); err != nil {
				return err
			}
		}
		_, err = schoolyear.Enter(ctx, tx, now, actor, schoolyear.Entry{StudentID: out.StudentId, FirstDay: first, Grade: int(req.GetGrade()), ClassID: req.GetClassId(),
			CoachUserID: req.GetCoachUserId(), Source: schoolyear.Office})
		return err
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}

func fieldsOf(f *corev1.YearClassFields) schoolyear.ClassFields {
	return schoolyear.ClassFields{Name: f.GetName(), SiteID: f.GetSiteId(), TeacherID: f.GetClassTeacherUserId(), Places: int(f.GetPlaces())}
}

// SaveYearClass adds or changes a class of the new year.
func (s *Service) SaveYearClass(ctx context.Context, req *corev1.SaveYearClassRequest) (*corev1.SaveYearClassResponse, error) {
	var opened *schoolyear.ClassFields
	if req.GetOpened() != nil {
		f := fieldsOf(req.GetOpened())
		opened = &f
	}
	out := &corev1.SaveYearClassResponse{}
	err := s.change(ctx, req.GetIdempotencyKey(), "SaveYearClass", req.GetYearId(), out, func(tx pgx.Tx, now time.Time, actor schoolyear.Actor) (err error) {
		out.ClassId, err = schoolyear.SaveClass(ctx, tx, now, actor, req.GetYearId(), req.GetClassId(), fieldsOf(req.GetFields()), opened)
		return err
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}

// RemoveYearClass takes an empty class out of the new year.
func (s *Service) RemoveYearClass(ctx context.Context, req *corev1.RemoveYearClassRequest) (*corev1.RemoveYearClassResponse, error) {
	out := &corev1.RemoveYearClassResponse{}
	if err := s.change(ctx, req.GetIdempotencyKey(), "RemoveYearClass", req.GetYearId(), out, func(tx pgx.Tx, now time.Time, actor schoolyear.Actor) error {
		return schoolyear.RemoveClass(ctx, tx, now, actor, req.GetYearId(), req.GetClassId())
	}); err != nil {
		return nil, err
	}
	return out, nil
}

// PreviewYearReset counts what a reset would take back.
func (s *Service) PreviewYearReset(ctx context.Context, req *corev1.PreviewYearResetRequest) (*corev1.PreviewYearResetResponse, error) {
	out := &corev1.PreviewYearResetResponse{}
	err := s.run.Read(ctx, "counting the preparation", func(tx pgx.Tx, _ time.Time) error {
		y, ok, err := schoolyear.InPreparation(ctx, tx)
		if err != nil {
			return err
		}
		if !ok || y.ID != strings.ToLower(req.GetYearId()) {
			return command.Missing("year")
		}
		c, err := schoolyear.Count(ctx, tx, y.ID)
		if err != nil {
			return err
		}
		out.Choices, out.Moves, out.Classes, out.Entries, out.Removable = int32(c.Choices), int32(c.Moves), int32(c.Classes), int32(c.Entries), c.Entries == 0
		for _, k := range s.keeps {
			kept, err := k(ctx, tx, y.ID)
			if err != nil {
				return err
			}
			out.Removable = out.Removable && !kept
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}

// ResetYearPreparation takes back everything that stands by hand.
func (s *Service) ResetYearPreparation(ctx context.Context, req *corev1.ResetYearPreparationRequest) (*corev1.ResetYearPreparationResponse, error) {
	out := &corev1.ResetYearPreparationResponse{}
	if err := s.change(ctx, req.GetIdempotencyKey(), "ResetYearPreparation", req.GetYearId(), out, func(tx pgx.Tx, now time.Time, actor schoolyear.Actor) error {
		_, err := schoolyear.Reset(ctx, tx, now, actor, req.GetYearId())
		return err
	}); err != nil {
		return nil, err
	}
	return out, nil
}

// RemoveSchoolYear removes an empty year in preparation.
func (s *Service) RemoveSchoolYear(ctx context.Context, req *corev1.RemoveSchoolYearRequest) (*corev1.RemoveSchoolYearResponse, error) {
	out := &corev1.RemoveSchoolYearResponse{}
	if err := s.change(ctx, req.GetIdempotencyKey(), "RemoveSchoolYear", req.GetYearId(), out, func(tx pgx.Tx, now time.Time, actor schoolyear.Actor) error {
		return schoolyear.Remove(ctx, tx, now, actor, req.GetYearId(), s.keeps...)
	}); err != nil {
		return nil, err
	}
	return out, nil
}
