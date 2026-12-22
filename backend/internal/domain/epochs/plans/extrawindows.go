package plans

// The extra windows of a week grid (#215; REQ-CUST-ACAD-064; ADR-27, DATA-MODEL §4 *Placement on a grid*): what overlaps no window of the
// drawn grid, or begins well before the first one it reaches, stands in a window of its own. The windows are derived with every read and stored nowhere; the time
// grid of the settings stays as it is.

import (
	"context"
	"slices"
	"strconv"
	"strings"
	"time"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"github.com/helios57/schulkern/backend/internal/core/session"
	"github.com/helios57/schulkern/backend/internal/domain/epochs/catalog"
	epochsv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/epochs/v1"
)

// gridTime is a time of a weekday that wants a place in the grid.
type gridTime struct {
	weekday    int32
	start, end string
	// block tells that a fixed block of the grid holds it too (a coaching appointment); an offering or a self module never stands there.
	block bool
}

// timesOf lists the times of what a week shows: the offerings with real times of their own (those of another grid among them, see
// placeByGrid), the approved self modules with a window and the coaching appointments.
func timesOf(list []*epochsv1.Offering, selfs []*epochsv1.SelfModule, coaching []*epochsv1.CoachingAppointment) []gridTime {
	var out []gridTime
	for _, o := range list {
		if f := o.GetFields(); f.GetWeekday() > 0 && f.GetOwnStart() != "" {
			out = append(out, gridTime{f.GetWeekday(), f.GetOwnStart(), f.GetOwnEnd(), false})
		}
	}
	for _, m := range selfs {
		if m.GetState() == epochsv1.SelfModuleState_SELF_MODULE_STATE_APPROVED && m.GetFields().GetWeekday() > 0 && m.GetStartsAt() != "" {
			out = append(out, gridTime{m.GetFields().GetWeekday(), m.GetStartsAt(), m.GetEndsAt(), false})
		}
	}
	for _, a := range coaching {
		out = append(out, gridTime{a.GetWeekday(), a.GetStartsAt(), a.GetEndsAt(), true})
	}
	return out
}

// extraLead is how long before the first window it reaches a time has to begin to get an extra window for the time before: a few minutes
// between two grids are no gap, a lunch lesson that ends in the afternoon window is.
const extraLead = 30

// minutes are the minutes of "HH:MM" since midnight.
func minutes(s string) int {
	h, m, _ := strings.Cut(s, ":")
	hours, _ := strconv.Atoi(h)
	mins, _ := strconv.Atoi(m)
	return hours*60 + mins
}

// outside is the part of a time that wants an extra window: all of it when it overlaps no window of the grid (touching ends do not
// overlap), the part before the first window it reaches when it begins well before it, else none.
func outside(windows []*epochsv1.GridWindow, s gridTime) (gridTime, bool) {
	first := ""
	for _, w := range windows {
		if w.Weekday == s.weekday && (!w.Fixed || s.block) && timesOverlap(s.start, s.end, w.StartsAt, w.EndsAt) && (first == "" || w.StartsAt < first) {
			first = w.StartsAt
		}
	}
	if first == "" {
		return s, true
	}
	if minutes(first)-minutes(s.start) < extraLead {
		return s, false
	}
	s.end = first
	return s, true
}

// extraWindows returns one window for each time, or part of one, that lies outside the windows of the grid (see outside); those that
// overlap each other share one, from the first start to the last end. It also numbers the lines of the grid: the windows of one position
// share a line on every weekday, and an extra window has a line between the window that began before it and the next one.
func extraWindows(windows []*epochsv1.GridWindow, times []gridTime) []*epochsv1.GridWindow {
	var wanted []gridTime
	for _, s := range times {
		if part, ok := outside(windows, s); ok {
			wanted = append(wanted, part)
		}
	}
	slices.SortFunc(wanted, func(a, b gridTime) int {
		if a.weekday != b.weekday {
			return int(a.weekday - b.weekday)
		}
		if a.start < b.start {
			return -1
		}
		if a.start > b.start {
			return 1
		}
		return 0
	})
	// A line of the grid: after which position, and there the how-manieth extra window of its weekday (0 is the position itself).
	type line struct{ after, nth int32 }
	var extra []*epochsv1.GridWindow
	var at []line
	for _, s := range wanted {
		if n := len(extra) - 1; n >= 0 && extra[n].Weekday == s.weekday && s.start < extra[n].EndsAt {
			extra[n].EndsAt = max(extra[n].EndsAt, s.end)
			continue
		}
		l := line{nth: 1}
		for _, w := range windows {
			if w.Weekday == s.weekday && w.StartsAt <= s.start {
				l.after = max(l.after, w.Position)
			}
		}
		if n := len(at) - 1; n >= 0 && extra[n].Weekday == s.weekday && at[n].after == l.after {
			l.nth = at[n].nth + 1
		}
		extra, at = append(extra, &epochsv1.GridWindow{Weekday: s.weekday, StartsAt: s.start, EndsAt: s.end}), append(at, l)
	}
	lines := slices.Clone(at)
	for _, w := range windows {
		lines = append(lines, line{after: w.Position})
	}
	slices.SortFunc(lines, func(a, b line) int {
		if a.after != b.after {
			return int(a.after - b.after)
		}
		return int(a.nth - b.nth)
	})
	lines = slices.Compact(lines)
	for _, w := range windows {
		w.Row = int32(slices.Index(lines, line{after: w.Position}) + 1)
	}
	for i, w := range extra {
		w.Row = int32(slices.Index(lines, at[i]) + 1)
	}
	return extra
}

// coachingSeen lists the coaching appointments of the student in the epoch that the caller reads; none for a caller who sees the plan
// but not the appointments (a guardian for information only, REQ-CUST-ACAD-054).
func (s *Service) coachingSeen(ctx context.Context, p session.Principal, now time.Time, student string, e catalog.Epoch) ([]*epochsv1.CoachingAppointment, error) {
	if _, err := NewCoachingService(s).reads(ctx, s.pool, now, p, student); status.Code(err) == codes.PermissionDenied {
		return nil, nil
	} else if err != nil {
		return nil, err
	}
	cards, err := coachingCards(ctx, s.pool, e, []string{student})
	return cards[student], err
}
