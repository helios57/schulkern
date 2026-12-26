package comm

import (
	"cmp"
	"context"
	"slices"
	"time"

	"github.com/jackc/pgx/v5"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"github.com/helios57/schulkern/backend/internal/core/notify"
)

// The assignment after the deadline (REQ-CUST-COMM-026; UJ-04.S94, E91). It takes one family after the other, always in the same order: those with the most
// children first, then those with the fewest free times. A family gets the free slots that follow each other best, also beside a conference it has already.
// The database decides about every single slot, so a slot somebody books at the same moment is no conflict: the family is looked at again.

// want is a conference to assign with its free slots.
type want struct {
	key  string
	free []slot
}

// tries is how often a family is looked at again when somebody else was faster.
const tries = 5

// assign gives the parties a slot and tells them; for whom there is none the school admins hear.
func (s *Service) assign(ctx context.Context, tx pgx.Tx, now time.Time, r round, open []openParty) error {
	families, err := s.byFamily(ctx, tx, now, open)
	if err != nil {
		return err
	}
	var given, without []string
	for _, family := range families {
		for try := 0; ; try++ {
			ids, left, err := s.assignFamily(ctx, tx, now, r, family)
			if status.Code(err) == codes.AlreadyExists && try < tries {
				continue
			}
			if err != nil {
				return err
			}
			given, without = append(given, ids...), append(without, left...)
			break
		}
	}
	list, err := bookings(ctx, tx, dayOf(now), `WHERE b.booking_id = ANY($1::uuid[])`, given)
	if err != nil {
		return err
	}
	batch := notify.NewBatch("", now)
	for _, b := range list {
		if err := addToBatch(ctx, tx, now, batch, conferenceNotice(KindConferenceAssigned, b), append(slices.Clone(b.users), b.slot.people...)...); err != nil {
			return err
		}
	}
	if err := batch.Close(ctx, tx); err != nil || len(without) == 0 {
		return err
	}
	return s.unplaced(ctx, tx, now, r, without)
}

// byFamily puts the parties together who share a guardian, in the order in which they are assigned.
func (s *Service) byFamily(ctx context.Context, tx pgx.Tx, now time.Time, open []openParty) ([][]openParty, error) {
	open = slices.Clone(open)
	slices.SortFunc(open, func(a, b openParty) int {
		return cmp.Or(cmp.Compare(a.student, b.student), cmp.Compare(a.users[0], b.users[0]))
	})
	var out [][]openParty
	for _, o := range open {
		family := []openParty{o}
		out = slices.DeleteFunc(out, func(f []openParty) bool {
			if !slices.ContainsFunc(f, func(x openParty) bool { return x.student != o.student && x.meets(o.users) }) {
				return false
			}
			family = append(slices.Clone(f), family...)
			return true
		})
		out = append(out, family)
	}
	least := map[string]int{}
	for _, f := range out {
		for _, o := range f {
			free, err := freeSlots(ctx, tx, now, o.series)
			if err != nil {
				return nil, err
			}
			if n, ok := least[f[0].series+f[0].users[0]]; !ok || len(free) < n {
				least[f[0].series+f[0].users[0]] = len(free)
			}
		}
	}
	slices.SortStableFunc(out, func(a, b []openParty) int {
		return cmp.Or(cmp.Compare(len(b), len(a)), cmp.Compare(least[a[0].series+a[0].users[0]], least[b[0].series+b[0].users[0]]))
	})
	return out, nil
}

// freeSlots are the slots of a series of a round at which the whole team is free.
func freeSlots(ctx context.Context, tx pgx.Tx, now time.Time, series string) ([]slot, error) {
	list, err := slots(ctx, tx, ` WHERE s.series_id = $1::uuid AND NOT s.removed AND lower(s.period) > $2 AND b.booking_id IS NULL ORDER BY lower(s.period)`, series, now)
	return slices.DeleteFunc(list, func(x slot) bool { return x.busy || x.gone }), err
}

// assignFamily gives one family its slots in a step of its own, so nothing of it stays when somebody else was faster.
func (s *Service) assignFamily(ctx context.Context, tx pgx.Tx, now time.Time, r round, all []openParty) (given, without []string, err error) {
	var family []openParty
	err = pgx.BeginFunc(ctx, tx, func(tx pgx.Tx) error {
		given, without = nil, nil
		// Whoever books or enters one of these children at the same moment comes before or after; who has a conference by now needs none.
		var err error
		if family, err = stillOpen(ctx, tx, now, r, all); err != nil || len(family) == 0 {
			return err
		}
		var users []string
		wants := make([]want, len(family))
		for i, o := range family {
			free, err := freeSlots(ctx, tx, now, o.series)
			if err != nil {
				return err
			}
			wants[i], users = want{key: o.student, free: free}, append(users, o.users...)
		}
		theirs, err := bookings(ctx, tx, dayOf(now), `WHERE b.status = 'CONFIRMED' AND lower(s.period) > $2 AND EXISTS (
			SELECT 1 FROM conference_booking_attendees a WHERE a.booking_id = b.booking_id AND a.user_id = ANY($1::uuid[]))`, users, now)
		if err != nil {
			return err
		}
		var taken []span
		for _, b := range theirs {
			taken = append(taken, b.slot.span())
		}
		// A parent who works here is taken by what she does for the school, too.
		rows, err := tx.Query(ctx, `SELECT lower(period), upper(period) FROM conference_busy WHERE user_id = ANY($1::uuid[]) AND upper(period) > $2 ORDER BY 1, 2`, users, now)
		if err != nil {
			return err
		}
		var at span
		if _, err := pgx.ForEachRow(rows, []any{&at.from, &at.to}, func() error { taken = append(taken, at); return nil }); err != nil {
			return err
		}
		for i, x := range best(wants, taken) {
			if x == nil {
				without = append(without, family[i].student)
				continue
			}
			id, err := store(ctx, tx, now, *x, family[i].student, "", "", family[i].users)
			if err != nil {
				return err
			}
			if _, err := tx.Exec(ctx, `UPDATE conference_bookings SET assigned = true WHERE booking_id = $1::uuid`, id); err != nil {
				return err
			}
			given = append(given, id)
		}
		return nil
	})
	return given, without, err
}

// stillOpen holds the families of a round against every other booking and leaves out those who have a conference by now.
func stillOpen(ctx context.Context, tx pgx.Tx, now time.Time, r round, all []openParty) ([]openParty, error) {
	var out []openParty
	for _, o := range all {
		if err := lockFamily(ctx, tx, o.series, o.student); err != nil {
			return nil, err
		}
		has, err := bookings(ctx, tx, dayOf(now), inFamily, o.series, o.student, r.id)
		if err != nil {
			return nil, err
		}
		if !slices.ContainsFunc(has, func(b booking) bool { return o.meets(b.users) }) {
			out = append(out, o)
		}
	}
	return out, nil
}

// most is how many choices best looks at; with more it goes on with the children one after the other.
const most = 200_000

// best chooses a slot per child: as many children as possible, none at the same time as another of the family or a conference it has already, then the least
// time between them, then the earliest. nil for a child without one. Children who share somebody of the team never overlap, because no two of a family do.
func best(wants []want, taken []span) []*slot {
	n := 1
	for _, w := range wants {
		if n *= len(w.free) + 1; n > most {
			first := best(wants[:1], taken)
			if first[0] != nil {
				taken = append(slices.Clone(taken), first[0].span())
			}
			return append(first, best(wants[1:], taken)...)
		}
	}
	type score struct {
		none  int
		wait  time.Duration
		start int64
	}
	less := func(a, b score) bool {
		return cmp.Or(cmp.Compare(a.none, b.none), cmp.Compare(a.wait, b.wait), cmp.Compare(a.start, b.start)) < 0
	}
	var top []*slot
	var topScore score
	now := make([]*slot, len(wants))
	var look func(i int, none int)
	look = func(i, none int) {
		if i < len(wants) {
			for j := range wants[i].free {
				x := &wants[i].free[j]
				if slices.ContainsFunc(taken, x.span().overlaps) || slices.ContainsFunc(now[:i], func(o *slot) bool { return o != nil && x.span().overlaps(o.span()) }) {
					continue
				}
				now[i] = x
				look(i+1, none)
			}
			now[i] = nil
			look(i+1, none+1)
			return
		}
		x := score{none: none}
		var all []span
		for _, o := range now {
			if o != nil {
				all, x.start = append(all, o.span()), x.start+o.from.Unix()
			}
		}
		chosen := len(all)
		if chosen > 0 {
			for _, t := range taken { // a conference it has on the same day
				if dayOf(t.from).Equal(dayOf(all[0].from)) {
					all = append(all, t)
				}
			}
		}
		slices.SortFunc(all, func(a, b span) int { return a.from.Compare(b.from) })
		for i := 1; i < len(all); i++ {
			x.wait += all[i].from.Sub(all[i-1].to)
		}
		if top == nil || less(x, topScore) {
			top, topScore = slices.Clone(now), x
		}
	}
	look(0, 0)
	return top
}
