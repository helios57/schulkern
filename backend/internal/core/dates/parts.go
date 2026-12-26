package dates

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"google.golang.org/protobuf/proto"

	"github.com/helios57/schulkern/backend/internal/core/authz"
	"github.com/helios57/schulkern/backend/internal/core/command"
	"github.com/helios57/schulkern/backend/internal/core/notify"
	"github.com/helios57/schulkern/backend/internal/core/session"
	"github.com/helios57/schulkern/backend/internal/core/yearparts"
	corev1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/core/v1"
)

// EarlyPart is the dates as a part of the next school year that the team reads before its release (REQ-CUST-GOV-079, -080).
func (s *Service) EarlyPart() yearparts.Content { return early{s} }

type early struct{ s *Service }

func (early) Category() string { return Category }

func (early) New() proto.Message { return &corev1.SchoolDate{} }

// Entries are the dates without the drafts. Who of the team is there is no part of what a date says: it changes at once and has notices of its own.
func (early) Entries(ctx context.Context, tx pgx.Tx, yearID string) (list []yearparts.Entry, drafts, finishable int, err error) {
	all, err := read(ctx, tx, yearID, "")
	if err != nil {
		return nil, 0, 0, err
	}
	for _, d := range all {
		if d.Draft {
			drafts++
			if !d.Outdated {
				finishable++
			}
			continue
		}
		x := dateProto(d)
		x.Id, x.RowVersion, x.MovedFrom, x.MovedFromLast = "", 0, nil, nil
		list = append(list, yearparts.Entry{ID: d.ID, State: x, Team: d.Team})
	}
	return list, drafts, finishable, nil
}

func (early) Sees(ctx context.Context, tx pgx.Tx, now time.Time, list []yearparts.Entry, users []string) ([]map[string]bool, error) {
	out := make([]map[string]bool, len(list))
	for i := range out {
		out[i] = map[string]bool{}
	}
	rows, err := tx.Query(ctx, `
		SELECT u.user_id::text, roles_at(u.user_id, u.roles, $2) & $3 <> 0, `+placesOf("staff_places", "NULL", "p.user_id = u.user_id")+`
		FROM users u WHERE u.user_id = ANY($1::uuid[])`, append([]string{}, users...), now, int32(authz.Office))
	if err != nil {
		return nil, fmt.Errorf("dates: reading where the readers work: %w", err)
	}
	var id string
	var office bool
	var works []string
	if _, err := pgx.ForEachRow(rows, []any{&id, &office, &works}, func() error {
		at := parsePlaces(works)
		for i, e := range list {
			d := e.State.(*corev1.SchoolDate)
			out[i][id] = office || d.GetDayOff() || meet(placesOfProto(d.GetPlaces()), at) || slices.Contains(e.Team, id)
		}
		return nil
	}); err != nil {
		return nil, fmt.Errorf("dates: reading where the readers work: %w", err)
	}
	return out, nil
}

func placesOfProto(list []*corev1.SchoolPlace) (out []Place) {
	for _, x := range list {
		out = append(out, Place{Site: x.GetSiteId(), Level: x.GetLevelId(), Gone: x.GetGone()})
	}
	return out
}

func (early) Same(a, b proto.Message) bool { return proto.Equal(a, b) }

func (early) About(state proto.Message) string {
	x := state.(*corev1.SchoolDate)
	first, _ := command.Day(x.GetFirstDay())
	last, _ := command.Day(x.GetLastDay())
	return strings.Join([]string{x.GetTitle(), when(Date{First: first, Last: last})}, ", ")
}

func (early) Put(change *corev1.YearPartChange, before, after proto.Message) {
	change.DateBefore, _ = before.(*corev1.SchoolDate)
	change.DateAfter, _ = after.(*corev1.SchoolDate)
}

// Finish releases the drafts as the office does; those that change a holiday somebody else changed since stay, because somebody has to choose.
func (e early) Finish(ctx context.Context, tx pgx.Tx, p session.Principal, now time.Time, yearID string) (int32, error) {
	y, err := openYear(ctx, tx, p, yearID, now)
	if err != nil {
		return 0, err
	}
	all, err := read(ctx, tx, yearID, "")
	if err != nil {
		return 0, err
	}
	var ids []string
	for _, d := range all {
		if d.Draft && !d.Outdated {
			ids = append(ids, d.ID)
		}
	}
	released, _, err := e.s.release(ctx, tx, p, now, y, ids, nil)
	return released, err
}

func (early) Opened(ctx context.Context, tx pgx.Tx, batch *notify.Batch, now time.Time, yearID string) error {
	return (&teller{batch: batch, now: now, today: command.Today(now)}).team(ctx, tx, yearID)
}
