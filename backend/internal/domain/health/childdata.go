package health

import (
	"context"
	"errors"
	"log/slog"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/helios57/schulkern/backend/internal/core/accesslog"
	"github.com/helios57/schulkern/backend/internal/core/attending"
	"github.com/helios57/schulkern/backend/internal/core/authz"
	"github.com/helios57/schulkern/backend/internal/core/childdata"
	"github.com/helios57/schulkern/backend/internal/core/command"
	"github.com/helios57/schulkern/backend/internal/core/importantinfo"
	"github.com/helios57/schulkern/backend/internal/core/people"
	"github.com/helios57/schulkern/backend/internal/core/session"
	"github.com/helios57/schulkern/backend/internal/crypto"
	corev1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/core/v1"
	healthv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/health/v1"
)

// purposeForm is the purpose of an entry of the access log about the form of the families.
const purposeForm = "FAMILY_FORM"

// ofForm says how somebody saw a health field in the form of the families: as a guardian or in the office.
func ofForm(log *slog.Logger, field string) func(ctx context.Context, tx pgx.Tx, now time.Time, p session.Principal, student string, opened bool) error {
	return func(ctx context.Context, tx pgx.Tx, now time.Time, p session.Principal, student string, opened bool) error {
		role := asGuardian
		if p.Roles&authz.Office != 0 && !p.Roles.Has(authz.RoleGuardian) {
			role = officeRole(p)
		} else if p.Roles&authz.Office != 0 {
			own, err := familyOf(ctx, tx, now, p, student)
			if err != nil {
				return err
			}
			if own != asGuardian {
				role = officeRole(p)
			}
		}
		seen := importantinfo.Text{Stored: true}
		if !opened {
			seen.Failure = crypto.ErrOpen
		}
		return importantinfo.Record(ctx, tx, log, accesslog.Entry{At: now, Actor: p.UserID, Role: role, Action: accesslog.Read, Purpose: purposeForm}, field,
			map[string]importantinfo.Text{student: seen})
	}
}

func healthField(key, block string) childdata.Field {
	return childdata.Field{Key: key, Block: block, Kind: corev1.ChildFieldKind_CHILD_FIELD_KIND_TEXT, Protection: corev1.ChildFieldProtection_CHILD_FIELD_PROTECTION_HEALTH}
}

// textOf is a text as the directory reads it.
func textOf(t importantinfo.Text) (*corev1.ChildValue, error) {
	if t.Unreadable() {
		return nil, childdata.ErrUnreadable
	}
	return childdata.Text(t.Value), nil
}

func upTo(most int) func(context.Context, pgx.Tx, time.Time, string, *corev1.ChildValue) (*corev1.ChildValue, error) {
	return func(_ context.Context, _ pgx.Tx, _ time.Time, _ string, v *corev1.ChildValue) (*corev1.ChildValue, error) {
		text, err := childdata.CleanText(v, most)
		return childdata.Text(text), err
	}
}

// ChildData is the important information of a child in the directory of core (REQ-CUST-GOV-074), with the rights of standingOf.
func (s *EmergencyList) ChildData() childdata.Field {
	f := healthField("health.important", "IMPORTANT")
	f.Seen, f.Check = ofForm(s.log, importantinfo.Field), upTo(importantinfo.MaxText)
	f.ReadBy = func(ctx context.Context, tx pgx.Tx, now time.Time, p session.Principal, student string) (bool, error) {
		st, err := s.standingOf(ctx, tx, now, p, student)
		return st.role != "", err
	}
	f.Read = func(ctx context.Context, tx pgx.Tx, _ time.Time, _, student string) (*corev1.ChildValue, error) {
		x, err := importantinfo.Of(ctx, tx, s.keys, student)
		if err != nil {
			return nil, err
		}
		return textOf(x.Text)
	}
	f.Take = func(ctx context.Context, tx pgx.Tx, t childdata.Taking) error {
		st, err := s.standingOf(ctx, tx, t.Now, t.Actor, t.Student)
		if err != nil {
			return err
		}
		if !st.decide {
			return errDenied
		}
		x, err := importantinfo.Of(ctx, tx, s.keys, t.Student)
		if err != nil {
			return err
		}
		_, err = s.write(ctx, tx, t.Now, t.Actor, st, t.Student, x.Version, t.After.GetText())
		if errors.Is(err, importantinfo.ErrUnreadable) {
			err = command.Refused("unreadable")
		}
		return err
	}
	return f
}

// ChildData is the text about the diagnoses of a child in the directory of core, with the rights of sightsOf. The documents stay on their own page.
func (s *Diagnoses) ChildData() childdata.Field {
	f := healthField("health.diagnoses", "DIAGNOSES")
	f.Seen, f.Check = ofForm(s.log, FieldDiagnosis), upTo(MaxDiagnosis)
	f.ReadBy = func(ctx context.Context, tx pgx.Tx, now time.Time, p session.Principal, student string) (bool, error) {
		if p.Roles&(authz.RoleTeacher|authz.RoleCareStaff) == 0 {
			// Nobody whose team would count: whether the child has left is all that sightsOf needs, so a list of many children is cheap.
			_, left, err := attending.At(ctx, tx, command.Today(now), student)
			if err != nil {
				return false, err
			}
			all, err := s.sightsOf(ctx, tx, now, p, school{pupils: map[string]pupil{student: {ListedStudent: people.ListedStudent{ID: student}, left: left[student].Last}}})
			return all[student].role != "", err
		}
		_, _, err := s.sightOf(ctx, tx, now, p, student)
		if errors.Is(err, errDenied) {
			return false, nil
		}
		return err == nil, err
	}
	f.Read = func(ctx context.Context, tx pgx.Tx, _ time.Time, _, student string) (*corev1.ChildValue, error) {
		all, err := s.readDiagnoses(ctx, tx, []string{student})
		if err != nil {
			return nil, err
		}
		return textOf(all[student].text)
	}
	f.Take = func(ctx context.Context, tx pgx.Tx, t childdata.Taking) error {
		st, child, err := s.sightOf(ctx, tx, t.Now, t.Actor, t.Student)
		if err != nil {
			return err
		}
		if !st.change {
			return errDenied
		}
		all, err := s.readDiagnoses(ctx, tx, []string{t.Student})
		if err != nil {
			return err
		}
		was := all[t.Student]
		return s.saveDiagnosis(ctx, tx, t.Now, t.Actor, st, child, was.version, t.After.GetText(), was.handedIn, &healthv1.SaveDiagnosisResponse{})
	}
	return f
}
