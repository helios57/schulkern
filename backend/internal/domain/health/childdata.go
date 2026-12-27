package health

import (
	"context"
	"errors"
	"log/slog"
	"maps"
	"slices"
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

// seenOf says how somebody saw a health field in the form of the families or in a list: as a guardian or in her role at the school.
func seenOf(log *slog.Logger, field string) func(ctx context.Context, tx pgx.Tx, now time.Time, p session.Principal, purpose string, opened map[string]bool) error {
	return func(ctx context.Context, tx pgx.Tx, now time.Time, p session.Principal, purpose string, opened map[string]bool) error {
		staff := p.Roles & (authz.Office | authz.RoleTeacher | authz.RoleCareStaff)
		as := map[string]map[string]importantinfo.Text{}
		for student, ok := range opened {
			role := asGuardian
			if staff != 0 {
				own, err := familyOf(ctx, tx, now, p, student)
				if err != nil {
					return err
				}
				if own != asGuardian {
					role = listed(p)
				}
			}
			seen := importantinfo.Text{Stored: true}
			if !ok {
				seen.Failure = crypto.ErrOpen
			}
			if as[role] == nil {
				as[role] = map[string]importantinfo.Text{}
			}
			as[role][student] = seen
		}
		for _, role := range slices.Sorted(maps.Keys(as)) {
			if err := importantinfo.Record(ctx, tx, log, accesslog.Entry{At: now, Actor: p.UserID, Role: role, Action: accesslog.Read, Purpose: purpose}, field, as[role]); err != nil {
				return err
			}
		}
		return nil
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
	f.Seen, f.Check = seenOf(s.log, importantinfo.Field), upTo(importantinfo.MaxText)
	f.ReadBy = func(ctx context.Context, tx pgx.Tx, now time.Time, p session.Principal, student string) (bool, error) {
		st, err := s.standingOf(ctx, tx, now, p, student)
		return st.role != "", err
	}
	f.ReadByEach = func(ctx context.Context, tx pgx.Tx, now time.Time, p session.Principal, students []string) (map[string]bool, error) {
		all, err := importantinfo.StaffReadsEach(ctx, tx, now, p.UserID, p.Roles, students...)
		out := map[string]bool{}
		for id, as := range all {
			out[id] = as != 0
		}
		return out, err
	}
	f.Read = func(ctx context.Context, tx pgx.Tx, _ time.Time, _, student string) (*corev1.ChildValue, error) {
		x, err := importantinfo.Of(ctx, tx, s.keys, student)
		if err != nil {
			return nil, err
		}
		return textOf(x.Text)
	}
	// A list may hang on a wall, so the same agreement counts as for the emergency list.
	f.OnPaper = func(ctx context.Context, tx pgx.Tx, _ session.Principal, students []string) (map[string]bool, error) {
		all, err := importantinfo.OfEach(ctx, tx, s.keys, students)
		out := map[string]bool{}
		for id, x := range all {
			out[id] = x.OnList
		}
		return out, err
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
	f.Seen, f.Check = seenOf(s.log, FieldDiagnosis), upTo(MaxDiagnosis)
	f.ReadByEach = func(ctx context.Context, tx pgx.Tx, now time.Time, p session.Principal, students []string) (map[string]bool, error) {
		var c school
		var err error
		if p.Roles&(authz.RoleTeacher|authz.RoleCareStaff) != 0 {
			c, err = schoolOf(ctx, tx, now, students)
		} else {
			// Nobody whose team would count: whether a child has left is all that sightsOf needs.
			var left map[string]attending.Left
			_, left, err = attending.At(ctx, tx, command.Today(now), students...)
			c.pupils = map[string]pupil{}
			for _, id := range students {
				c.pupils[id] = pupil{ListedStudent: people.ListedStudent{ID: id}, left: left[id].Last}
			}
		}
		if err != nil {
			return nil, err
		}
		all, err := s.sightsOf(ctx, tx, now, p, c)
		out := map[string]bool{}
		for id, x := range all {
			out[id] = x.role != ""
		}
		return out, err
	}
	f.ReadBy = func(ctx context.Context, tx pgx.Tx, now time.Time, p session.Principal, student string) (bool, error) {
		may, err := f.ReadByEach(ctx, tx, now, p, []string{student})
		return may[student], err
	}
	f.Read = func(ctx context.Context, tx pgx.Tx, _ time.Time, _, student string) (*corev1.ChildValue, error) {
		all, err := s.readDiagnoses(ctx, tx, []string{student})
		if err != nil {
			return nil, err
		}
		return textOf(all[student].text)
	}
	// Whoever may not print the list of the diagnoses prints them in no other list.
	f.OnPaper = func(_ context.Context, _ pgx.Tx, p session.Principal, students []string) (map[string]bool, error) {
		out := map[string]bool{}
		for _, id := range students {
			out[id] = authz.Allow(authz.Subject{UserID: p.UserID, Roles: p.Roles}, authz.ActionDiagnosesPrint)
		}
		return out, nil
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
