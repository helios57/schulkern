package safety

import (
	"context"
	"errors"
	"slices"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/helios57/schulkern/backend/internal/core/accesslog"
	"github.com/helios57/schulkern/backend/internal/core/auth"
	"github.com/helios57/schulkern/backend/internal/core/authz"
	"github.com/helios57/schulkern/backend/internal/core/command"
	"github.com/helios57/schulkern/backend/internal/core/importantinfo"
	"github.com/helios57/schulkern/backend/internal/core/lists"
	"github.com/helios57/schulkern/backend/internal/core/onsite"
	"github.com/helios57/schulkern/backend/internal/core/people"
	"github.com/helios57/schulkern/backend/internal/core/session"
	"github.com/helios57/schulkern/backend/internal/crypto"
	safetyv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/safety/v1"
)

// purposeCheckIn is what the access log says of the important information that somebody opened at the check-in.
const purposeCheckIn = "CHECK_IN"

// pupil is a child who is at the school; NOT_FOUND "student" for everybody else.
func pupil(ctx context.Context, tx pgx.Tx, now time.Time, id string) (people.ListedStudent, error) {
	here, _, err := people.WhoIsHere(ctx, tx, command.Today(now))
	if err != nil {
		return people.ListedStudent{}, err
	}
	i := slices.IndexFunc(here, func(p people.Pupil) bool { return p.ID == id })
	if i < 0 {
		return people.ListedStudent{}, command.Missing("student")
	}
	return here[i].ListedStudent, nil
}

// callsAbout reports whether somebody reads whom to call about the child: whoever finds her on the telephone list, and the team of her level.
func (s *RollCalls) callsAbout(ctx context.Context, tx pgx.Tx, now time.Time, r lists.Reader, v lists.Viewer, c people.ListedStudent) (bool, error) {
	seen, err := r.Enrolled(ctx, tx, v, authz.ActionContactLists)
	if err != nil || slices.ContainsFunc(seen.List, func(x people.ListedStudent) bool { return x.ID == c.ID }) {
		return err == nil, err
	}
	d, err := s.onsite.On(ctx, tx, now, command.Today(now))
	if err != nil {
		return false, err
	}
	team, err := onsite.TeamAt(ctx, tx, now, d, c.SiteID, c.LevelID)
	return slices.Contains(team, v.UserID), err
}

// GetRollCallChild is the small window on a name: the numbers, who may fetch the child, and what is important to know, each as the reader may read it elsewhere.
func (s *RollCalls) GetRollCallChild(ctx context.Context, req *safetyv1.GetRollCallChildRequest) (*safetyv1.GetRollCallChildResponse, error) {
	p, err := caller(ctx, authz.ActionRollCall, "roll_call")
	if err != nil {
		return nil, err
	}
	out := &safetyv1.GetRollCallChildResponse{}
	now := s.run.Clock.Now()
	// Not a read-only transaction: opening the important information writes the access log.
	err = pgx.BeginFunc(ctx, s.run.Pool, askingAgain(ctx, func(tx pgx.Tx) error {
		c, err := pupil(ctx, tx, now, req.GetStudentId())
		if err != nil {
			return err
		}
		out.FullName, out.ClassName, out.HasPage = c.FirstName+" "+c.LastName, c.ClassName, p.Roles&(authz.RoleTeacher|authz.Office) != 0
		r, v := lists.Reader{Now: now, Duty: s.duty}, lists.Viewer{UserID: p.UserID, Roles: p.Roles}
		may, err := s.callsAbout(ctx, tx, now, r, v, c)
		if err != nil {
			return err
		}
		if !may {
			return command.Denied("student")
		}
		child, err := r.One(ctx, tx, v, c)
		if err != nil {
			return err
		}
		fetch := map[string]bool{}
		if !child.Own {
			if fetch, err = people.Collectors(ctx, tx, command.Today(now), c.ID); err != nil {
				return err
			}
		}
		out.NotTo = child.NotTo
		for _, x := range child.Persons {
			w := &safetyv1.RollCallPerson{Name: x.Name(), Role: x.Role, MayFetch: x.Pickup && !child.Own || x.Guardian && fetch[x.ID]}
			for _, n := range x.Phones {
				w.Phones = append(w.Phones, n.Number)
			}
			out.Persons = append(out.Persons, w)
		}
		as, err := importantinfo.StaffReads(ctx, tx, now, p.UserID, p.Roles, c.ID)
		if err != nil {
			return err
		}
		out.MayOpenInfo = as != 0
		if !req.GetOpenInfo() {
			return nil
		}
		if as == 0 {
			return command.Denied("info")
		}
		return s.openInfo(ctx, tx, now, p, as, c.ID, out)
	}))
	if err != nil {
		return nil, s.run.Done("reading whom to call about a child", err)
	}
	return out, nil
}

// openInfo opens the important information after the second factor, and writes the entry of the access log last.
func (s *RollCalls) openInfo(ctx context.Context, tx pgx.Tx, now time.Time, p session.Principal, as authz.Role, student string, out *safetyv1.GetRollCallChildResponse) error {
	if err := auth.StepUp(ctx, tx, p.SessionID, now); err != nil {
		if errors.Is(err, auth.ErrStepUpRequired) {
			return command.Refused(auth.StepUpRequired)
		}
		return err
	}
	x, err := importantinfo.Of(ctx, tx, s.keys, student)
	if err != nil {
		return err
	}
	out.InfoOpened, out.Info, out.InfoUnreadable = true, x.Value, x.Failure != nil && !errors.Is(x.Failure, crypto.ErrGivenUp)
	return importantinfo.Record(ctx, tx, s.run.Log, accesslog.Entry{At: now, Actor: p.UserID, Role: as.Names()[0], Action: accesslog.Read, Purpose: purposeCheckIn}, importantinfo.Field,
		map[string]importantinfo.Text{student: x.Text})
}
