package comm

import (
	"cmp"
	"context"
	"slices"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/helios57/schulkern/backend/internal/core/people"
	"github.com/helios57/schulkern/backend/internal/core/session"
	commv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/comm/v1"
)

// A round as a family sees it (UJ-04.S92, S93, E90; board Conferences): its last day, what it answered, and for brothers and sisters times that follow each other.

// nextTo is how much time may lie between the conferences of brothers and sisters that follow each other.
const nextTo = 20 * time.Minute

// span is a time.
type span struct{ from, to time.Time }

func (s slot) span() span { return span{s.from, s.to} }

func (a span) overlaps(b span) bool { return a.from.Before(b.to) && b.from.Before(a.to) }

// gap is the time between two that do not overlap.
func (a span) gap(b span) time.Duration {
	if a.from.Before(b.from) {
		return b.from.Sub(a.to)
	}
	return a.from.Sub(b.to)
}

func (a span) follows(b span) bool { return !a.overlaps(b) && a.gap(b) <= nextTo }

// familyRounds completes what a family reads with what is particular to a round, and puts it into the answer.
func familyRounds(ctx context.Context, tx pgx.Tx, now time.Time, userID string, list []familyOffer, times map[string]slot, mine []booking, out *commv1.ListFamilyConferencesResponse) error {
	today := dayOf(now)
	ids := []string{}
	for _, c := range list {
		if c.round != "" {
			ids = append(ids, c.round)
		}
	}
	for _, b := range mine {
		if b.slot.round != "" {
			ids = append(ids, b.slot.round)
		}
	}
	rounds, err := readRounds(ctx, tx, ids...)
	if err != nil {
		return err
	}
	grouped := map[string][]string{} // the child's own series by round and child
	var series []string
	for _, c := range list {
		if c.grouped {
			grouped[c.round+c.StudentId] = append(grouped[c.round+c.StudentId], c.SeriesId)
			series = append(series, c.SeriesId)
		}
	}
	for _, b := range mine {
		if b.slot.round != "" {
			series = append(series, b.slot.series)
		}
	}
	said, err := answers(ctx, tx, series)
	if err != nil {
		return err
	}
	groups := map[string]string{} // the group of a child by round and child
	rows, err := tx.Query(ctx, `SELECT round_id::text, student_id::text, group_id::text FROM conference_round_students WHERE round_id = ANY($1::uuid[])`, ids)
	if err != nil {
		return err
	}
	var round, student, group string
	if _, err := pgx.ForEachRow(rows, []any{&round, &student, &group}, func() error { groups[round+student] = group; return nil }); err != nil {
		return err
	}
	groupOf := func(round, student string) *roundGroup {
		for _, r := range rounds {
			if r.id == round {
				return r.group(groups[round+student])
			}
		}
		return nil
	}
	for i, b := range mine {
		if g := groupOf(b.slot.round, b.student); g != nil {
			_, until := answerOf(said, b.slot.series, party{users: b.users}, g.deadline)
			out.Bookings[i].Fixed = today.After(until)
		}
	}
	var open []familyOffer
	for _, c := range list {
		g := groupOf(c.round, c.StudentId)
		if g != nil {
			p, err := partyOf(ctx, tx, today, c.StudentId, userID, c.Separate)
			if err != nil {
				return err
			}
			of := c.SeriesId
			if own := grouped[c.round+c.StudentId]; len(own) > 0 {
				of = own[0]
			}
			a, until := answerOf(said, of, p, g.deadline)
			r := &commv1.FamilyRound{Until: wireDay(&until), Over: today.After(until), ForAll: g.forAll, Assign: g.assign, Note: a.note}
			for _, x := range rounds {
				if x.id == c.round {
					r.Name = x.name
				}
			}
			switch a.kind {
			case answerOther:
				r.Answer = commv1.ConferenceAnswer_CONFERENCE_ANSWER_OTHER
			case answerNone:
				r.Answer = commv1.ConferenceAnswer_CONFERENCE_ANSWER_NONE
			}
			if c.grouped {
				c.Round = r
				if r.Over {
					c.Slots = nil // it is for the school now
				}
			}
			for _, x := range c.Slots {
				for _, b := range mine {
					if b.student != c.StudentId && times[x.SlotId].span().follows(b.slot.span()) {
						x.Beside = b.studentName + " " + hourOf(b.slot.from)
					}
				}
			}
			if c.grouped && !c.Booked && a.kind != answerOther && a.kind != answerNone && len(c.Slots) > 0 {
				open = append(open, c)
			}
		}
		out.Conferences = append(out.Conferences, c.FamilyConference)
	}
	out.Together = together(open, times)
	return nil
}

// together suggests up to three choices of slots for several children that follow each other, the ones with the shortest wait first.
func together(open []familyOffer, times map[string]slot) []*commv1.SiblingSlots {
	seen := map[string]bool{}
	var wants []want
	for _, c := range open {
		if seen[c.StudentId] {
			continue // the first round of a child
		}
		seen[c.StudentId] = true
		w := want{key: c.StudentId}
		for _, x := range c.Slots {
			w.free = append(w.free, times[x.SlotId])
		}
		wants = append(wants, w)
	}
	if len(wants) < 2 {
		return nil
	}
	type choice struct {
		slots []slot
		wait  time.Duration
	}
	var all []choice
	// Every slot of every child can be the first one; the others follow as closely as they can.
	for first := range wants {
		for _, x := range wants[first].free {
			c := choice{slots: make([]slot, len(wants))}
			c.slots[first] = x
			last, rest := x, map[int]bool{}
			for i := range wants {
				rest[i] = i != first
			}
			for range len(wants) - 1 {
				at, next := -1, slot{}
				for i := range wants {
					if !rest[i] {
						continue
					}
					for _, y := range wants[i].free {
						if !y.from.Before(last.to) && last.span().follows(y.span()) && (at < 0 || y.from.Before(next.from)) {
							at, next = i, y
						}
					}
				}
				if at < 0 {
					c.slots = nil
					break
				}
				c.slots[at], rest[at] = next, false
				c.wait += next.from.Sub(last.to)
				last = next
			}
			if c.slots != nil {
				all = append(all, c)
			}
		}
	}
	slices.SortStableFunc(all, func(a, b choice) int {
		return cmp.Or(cmp.Compare(a.wait, b.wait), a.slots[0].from.Compare(b.slots[0].from))
	})
	var out []*commv1.SiblingSlots
	for _, c := range all[:min(3, len(all))] {
		row := &commv1.SiblingSlots{}
		for i, w := range wants {
			day := dayOf(c.slots[i].from)
			name := ""
			for _, o := range open {
				if o.StudentId == w.key {
					name = o.StudentName
				}
			}
			row.Slots = append(row.Slots, &commv1.SiblingSlot{SlotId: c.slots[i].id, StudentId: w.key, StudentName: name, StartsAt: hourOf(c.slots[i].from), Day: wireDay(&day)})
		}
		slices.SortFunc(row.Slots, func(a, b *commv1.SiblingSlot) int { return cmp.Compare(a.StartsAt, b.StartsAt) })
		out = append(out, row)
	}
	return out
}

// AnswerConference stores what a family says instead of choosing a slot, or takes it back.
func (s ConferenceService) AnswerConference(ctx context.Context, req *commv1.AnswerConferenceRequest) (*commv1.AnswerConferenceResponse, error) {
	out := &commv1.AnswerConferenceResponse{}
	return out, s.command(ctx, req.GetIdempotencyKey(), "AnswerConference", out, func(tx pgx.Tx, p session.Principal, now time.Time) error {
		note := line(req.GetNote())
		if tooLong(note, maxNote) {
			return invalid("note")
		}
		kind, notice := "", ""
		switch req.GetAnswer() {
		case commv1.ConferenceAnswer_CONFERENCE_ANSWER_UNSPECIFIED:
		case commv1.ConferenceAnswer_CONFERENCE_ANSWER_OTHER:
			kind, notice = answerOther, KindConferenceOther
		case commv1.ConferenceAnswer_CONFERENCE_ANSWER_NONE:
			kind, notice = answerNone, KindConferenceNone
		default:
			return invalid("answer")
		}
		if !isUUID(req.GetSeriesId()) {
			return missing("series")
		}
		var roundID string
		var separate bool
		rows, err := tx.Query(ctx, `SELECT round_id::text, separate_parents FROM conference_series WHERE series_id = $1::uuid AND group_id IS NOT NULL`, req.GetSeriesId())
		if err != nil {
			return err
		}
		if n, err := pgx.ForEachRow(rows, []any{&roundID, &separate}, func() error { return nil }); err != nil {
			return err
		} else if n.RowsAffected() == 0 {
			return missing("series")
		}
		if err := s.ownFamily(ctx, tx, p, now, req.GetSeriesId(), req.GetStudentId()); err != nil {
			return err
		}
		if err := inTime(ctx, tx, now, roundID, req.GetStudentId(), p.UserID); err != nil {
			return err
		}
		come, err := partyOf(ctx, tx, dayOf(now), req.GetStudentId(), p.UserID, separate)
		if err != nil {
			return err
		}
		has, err := bookings(ctx, tx, dayOf(now), inFamily, req.GetSeriesId(), req.GetStudentId(), roundID)
		if err != nil {
			return err
		}
		if slices.ContainsFunc(has, func(b booking) bool { return come.meets(b.users) }) {
			return refused("booked")
		}
		said, err := answers(ctx, tx, []string{req.GetSeriesId()})
		if err != nil {
			return err
		}
		before, _ := answerOf(said, req.GetSeriesId(), come, time.Time{})
		var until *time.Time // a last day of its own stays
		for _, a := range said {
			if come.has(a.user) && a.until != nil {
				until = a.until
			}
		}
		if err := forget(ctx, tx, roundID, req.GetStudentId(), come.users); err != nil {
			return err
		}
		if kind == "" && until != nil {
			kind = answerAgain
		}
		if kind != "" {
			if _, err := tx.Exec(ctx, `
				INSERT INTO conference_answers (series_id, user_id, kind, note, until, answered_at) VALUES ($1::uuid, $2::uuid, $3, NULLIF($4, ''), $5::date, $6)`,
				req.GetSeriesId(), p.UserID, kind, note, until, now); err != nil {
				return err
			}
		}
		if notice != "" && (before.kind != kind || before.note != note) {
			coaches, err := coachAccounts(ctx, tx, dayOf(now), req.GetStudentId())
			if err != nil {
				return err
			}
			if err := s.tellAnswer(ctx, tx, now, p.UserID, notice, roundID, req.GetStudentId(), coaches); err != nil {
				return err
			}
		}
		return roundLive(ctx, tx, now, roundID)
	})
}

// coachAccounts are who acts as the coach of a child today: her coach and that coach's deputies. It is the one question of the conferences about it.
func coachAccounts(ctx context.Context, tx pgx.Tx, today time.Time, student string) ([]string, error) {
	day, err := schoolDay(ctx, tx, today)
	if err != nil {
		return nil, err
	}
	all, err := people.CoachesOf(ctx, tx, day)
	if err != nil || all[student] == "" {
		return nil, err
	}
	out := []string{all[student]}
	deputies, err := people.ReadDeputies(ctx, tx, today)
	for _, d := range deputies {
		if d.CoachUserID == all[student] && !d.First.After(today) {
			out = append(out, d.UserID)
		}
	}
	return out, err
}
