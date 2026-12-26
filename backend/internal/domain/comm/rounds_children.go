package comm

import (
	"context"
	"errors"
	"slices"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/helios57/schulkern/backend/internal/core/authz"
	"github.com/helios57/schulkern/backend/internal/core/notify"
	"github.com/helios57/schulkern/backend/internal/core/session"
	commv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/comm/v1"
)

// What the school sets for a child in a round and when somebody of a team is not there (UJ-04.S91, S93, E92).

const (
	maxTeam   = 6
	maxReason = 500
)

// teamRoles are the roles of whoever can be in a team.
const teamRoles = authz.RoleTeacher | authz.RoleCareStaff | authz.Office

// readStaff are who can be in a team, by name.
func readStaff(ctx context.Context, db querier, now time.Time) ([]*commv1.ConferencePerson, error) {
	rows, err := db.Query(ctx, `
		SELECT user_id::text, first_name || ' ' || last_name FROM users WHERE roles_at(user_id, roles, $2) & $1 <> 0 AND status <> 'LOCKED' ORDER BY last_name, first_name, user_id`, int32(teamRoles), now)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (*commv1.ConferencePerson, error) {
		x := &commv1.ConferencePerson{}
		return x, r.Scan(&x.UserId, &x.Name)
	})
}

// clash maps the constraint that nobody is in two places to the answer for the school.
func clash(err error) error {
	var pg *pgconn.PgError
	if errors.As(err, &pg) && pg.ConstraintName == noOverlap {
		return refused("busy")
	}
	return err
}

// SaveConferenceChild sets the team of a child, whether her parents come apart, and whether she is invited.
func (s RoundService) SaveConferenceChild(ctx context.Context, req *commv1.SaveConferenceChildRequest) (*commv1.SaveConferenceChildResponse, error) {
	out := &commv1.SaveConferenceChildResponse{}
	return out, s.command(ctx, req.GetIdempotencyKey(), "SaveConferenceChild", out, func(tx pgx.Tx, p session.Principal, now time.Time) error {
		reason := paragraphs(req.GetReason())
		if tooLong(reason, maxReason) {
			return invalid("reason")
		}
		if !req.GetExcluded() {
			reason = ""
		}
		r, c, err := s.managed(ctx, tx, p, now, req.GetRoundId(), req.GetStudentId())
		if err != nil {
			return err
		}
		if c.version != req.GetVersion() {
			return errStale()
		}
		staff, err := readStaff(ctx, tx, now)
		if err != nil {
			return err
		}
		team := []member{}
		for _, id := range req.GetTeam() {
			i := slices.IndexFunc(staff, func(x *commv1.ConferencePerson) bool { return x.UserId == id })
			at := slices.IndexFunc(c.team, func(m member) bool { return m.user == id }) // whoever was in it may stay
			if i < 0 && at < 0 || slices.ContainsFunc(team, func(m member) bool { return m.user == id }) {
				return invalid("team")
			}
			if i >= 0 {
				team = append(team, member{id, staff[i].Name})
			} else {
				team = append(team, c.team[at])
			}
		}
		if len(team) > maxTeam || len(team) == 0 && r.open && !req.GetExcluded() {
			return invalid("team")
		}
		if req.GetExcluded() && c.series != "" {
			return refused("opened")
		}
		// Whoever books, moves or enters her at this moment comes before or after: all her slots of the round, in the order of every other command.
		if _, err := tx.Exec(ctx, `
			SELECT 1 FROM conference_slots s JOIN conference_series c USING (series_id) JOIN conference_series_students y USING (series_id)
			WHERE c.round_id = $1::uuid AND y.student_id = $2::uuid ORDER BY s.slot_id FOR UPDATE OF s`, r.id, c.student); err != nil {
			return err
		}
		all, err := bookings(ctx, tx, dayOf(now), `WHERE b.status = 'CONFIRMED' AND c.round_id = $1::uuid AND b.student_id = $2::uuid`, r.id, c.student)
		if err != nil {
			return err
		}
		if !slices.Equal(team, c.team) && slices.ContainsFunc(all, func(b booking) bool { return b.slot.grouped && b.slot.begun(now) }) {
			return refused("held") // who was there stays as it was
		}
		// What was shared about a conference of one household is not for the other: once one was held apart, the parents of the round stay apart.
		if c.separate && !req.GetSeparate() && slices.ContainsFunc(all, func(b booking) bool { return b.slot.grouped && b.slot.begun(now) }) {
			return refused("apart")
		}
		booked := slices.DeleteFunc(all, func(b booking) bool { return b.slot.begun(now) })
		if req.GetSeparate() != c.separate && len(booked) > 0 {
			return refused("booked")
		}
		if _, err := tx.Exec(ctx, `
			UPDATE conference_round_students SET separate = $3, excluded = $4, exclude_reason = NULLIF($5, ''), row_version = row_version + 1 WHERE round_id = $1::uuid AND student_id = $2::uuid`,
			r.id, c.student, req.GetSeparate(), req.GetExcluded(), reason); err != nil {
			return err
		}
		if !slices.Equal(team, c.team) {
			if err := s.changeTeam(ctx, tx, now, p.UserID, r, c, team, booked); err != nil {
				return err
			}
		}
		if req.GetSeparate() != c.separate && c.series != "" {
			if _, err := tx.Exec(ctx, `UPDATE conference_series SET separate_parents = $2 WHERE series_id = $1::uuid`, c.series, req.GetSeparate()); err != nil {
				return err
			}
		}
		// She is included now, or has a team again, so her family is invited as the others were; parents who come apart now are asked when the deadline is over.
		works := func(m member) bool {
			return slices.ContainsFunc(staff, func(x *commv1.ConferencePerson) bool { return x.UserId == m.user })
		}
		fresh := c.series == "" || (c.unstaffed || !c.staffed) && slices.ContainsFunc(team, works)
		if r.open && !req.GetExcluded() && (fresh || req.GetSeparate() != c.separate) {
			if c.series == "" {
				c.team, c.separate = team, req.GetSeparate()
				if err := invite(ctx, tx, now, p.UserID, r, *r.group(c.group), c); err != nil {
					return err
				}
			}
			if err := s.askLate(ctx, tx, now, p.UserID, r, c, fresh); err != nil {
				return err
			}
		}
		return roundLive(ctx, tx, now, r.id)
	})
}

// askLate invites the family of a child in an open round: whoever has no slot and no answer, with two days of its own when the deadline is over. Without everybody only those
// hear of it for whom it is over, and the child still counts as one without a team.
func (s *Service) askLate(ctx context.Context, tx pgx.Tx, now time.Time, actor string, r round, c roundChild, everybody bool) error {
	g, today := *r.group(c.group), dayOf(now)
	if today.After(g.day) {
		return nil // there is nothing left to choose
	}
	open, err := s.openParties(ctx, tx, now, r, nil)
	if err != nil {
		return err
	}
	open = slices.DeleteFunc(open, func(o openParty) bool { return o.student != c.student || !everybody && !today.After(o.until) })
	for i, o := range open {
		if !today.After(o.until) && !(everybody && today.After(g.deadline)) {
			continue
		}
		if err := reopen(ctx, tx, now, r, c.student, o.series, o.users, g); err != nil {
			return err
		}
		open[i].until = *g.again(today)
	}
	if _, err := tx.Exec(ctx, `UPDATE conference_round_students SET unplaced_at = NULL, unstaffed_at = CASE WHEN $3 THEN NULL ELSE unstaffed_at END
		WHERE round_id = $1::uuid AND student_id = $2::uuid AND (unplaced_at IS NOT NULL OR unstaffed_at IS NOT NULL)`, r.id, c.student, everybody); err != nil {
		return err
	}
	return tellInvited(ctx, tx, now, actor, r, open)
}

// changeTeam writes the team of a child. With a conference already booked everybody of the new team must be free then, and who comes to it hears of the change.
func (s RoundService) changeTeam(ctx context.Context, tx pgx.Tx, now time.Time, actor string, r round, c roundChild, team []member, booked []booking) error {
	if _, err := tx.Exec(ctx, `DELETE FROM conference_round_team WHERE round_id = $1::uuid AND student_id = $2::uuid`, r.id, c.student); err != nil {
		return err
	}
	for i, m := range team {
		if _, err := tx.Exec(ctx, `INSERT INTO conference_round_team (round_id, student_id, user_id, position) VALUES ($1::uuid, $2::uuid, $3::uuid, $4)`, r.id, c.student, m.user, i); err != nil {
			return clash(err)
		}
	}
	if _, err := tx.Exec(ctx, `UPDATE conference_round_students SET unstaffed_at = NULL WHERE round_id = $1::uuid AND student_id = $2::uuid AND unstaffed_at IS NOT NULL`, r.id, c.student); err != nil {
		return err
	}
	if c.series != "" {
		if _, err := tx.Exec(ctx, `UPDATE conference_series SET teacher_user_id = $2::uuid WHERE series_id = $1::uuid`, c.series, team[0].user); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `UPDATE conference_slots SET teacher_user_id = $2::uuid WHERE series_id = $1::uuid`, c.series, team[0].user); err != nil {
			return err
		}
	}
	var came, went []string
	for _, m := range team {
		if !c.has(m.user) {
			came = append(came, m.user)
		}
	}
	for _, m := range c.team {
		if !slices.Contains(team, m) {
			went = append(went, m.user)
		}
	}
	batch := notify.NewBatch(actor, now)
	for _, b := range booked {
		if !b.slot.grouped {
			continue // a date of its own keeps who offered it
		}
		after, err := bookings(ctx, tx, dayOf(now), `WHERE b.booking_id = $1::uuid`, b.id)
		if err != nil {
			return err
		}
		for kind, to := range map[string][]string{KindConferenceConfirmed: b.users, KindConferenceEntered: came, KindConferenceWithout: went} {
			if err := addToBatch(ctx, tx, now, batch, conferenceNotice(kind, after[0]), to...); err != nil {
				return err
			}
		}
	}
	if err := batch.Close(ctx, tx); err != nil {
		return err
	}
	// Whoever is new in the round looks at it: she can still block the times she is not there.
	first := []string{}
	for _, u := range came {
		var before bool
		if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM conference_round_team WHERE round_id = $1::uuid AND user_id = $2::uuid AND student_id <> $3::uuid)`, r.id, u, c.student).Scan(&before); err != nil {
			return err
		}
		if !before {
			first = append(first, u)
		}
	}
	what := ""
	if r.open {
		what = "open"
	}
	return tellStaff(ctx, tx, now, actor, KindConferenceRound, r.id, notify.Params{Subject: r.name, After: iso(r.group(c.group).day), Before: what}, first...)
}

// SaveConferenceRemark saves the internal remark about a child.
func (s RoundService) SaveConferenceRemark(ctx context.Context, req *commv1.SaveConferenceRemarkRequest) (*commv1.SaveConferenceRemarkResponse, error) {
	out := &commv1.SaveConferenceRemarkResponse{}
	return out, s.command(ctx, req.GetIdempotencyKey(), "SaveConferenceRemark", out, func(tx pgx.Tx, p session.Principal, now time.Time) error {
		text := paragraphs(req.GetRemark())
		if tooLong(text, maxReason) {
			return invalid("remark")
		}
		r, c, x, err := s.roundChild(ctx, tx, p, now, req.GetRoundId(), req.GetStudentId())
		if err != nil {
			return err
		}
		if !x.inside(c) {
			return denied("student")
		}
		if c.version != req.GetVersion() {
			return errStale()
		}
		if _, err := tx.Exec(ctx, `UPDATE conference_round_students SET remark = NULLIF($3, ''), row_version = row_version + 1 WHERE round_id = $1::uuid AND student_id = $2::uuid`, r.id, c.student, text); err != nil {
			return err
		}
		return roundLive(ctx, tx, now, r.id)
	})
}

// openOn reports whether the slots of a round are open in which the person is in a team on the day: from then on only the office blocks a time of hers.
func openOn(ctx context.Context, tx pgx.Tx, user string, day time.Time) (open bool, err error) {
	err = tx.QueryRow(ctx, `
		SELECT EXISTS (SELECT 1 FROM conference_round_team t JOIN conference_round_students x USING (round_id, student_id) JOIN conference_round_groups g ON g.group_id = x.group_id
		               JOIN conference_rounds r ON r.round_id = t.round_id WHERE t.user_id = $1::uuid AND r.opened_at IS NOT NULL AND g.day = $2::date)`, user, iso(day)).Scan(&open)
	return open, err
}

// BlockConferenceTime blocks a time of somebody of a team.
func (s RoundService) BlockConferenceTime(ctx context.Context, req *commv1.BlockConferenceTimeRequest) (*commv1.BlockConferenceTimeResponse, error) {
	out := &commv1.BlockConferenceTimeResponse{}
	return out, s.command(ctx, req.GetIdempotencyKey(), "BlockConferenceTime", out, func(tx pgx.Tx, p session.Principal, now time.Time) error {
		user := req.GetUserId()
		if user == "" {
			user = p.UserID
		}
		if !isUUID(user) {
			return invalid("user_id")
		}
		if user != p.UserID && !isOffice(p) {
			return denied("user_id")
		}
		r, err := holdRound(ctx, tx, req.GetRoundId(), 0)
		if err != nil {
			return err
		}
		day, ok := parseDay(req.GetDay())
		if !ok || !slices.ContainsFunc(r.groups, func(g roundGroup) bool { return g.day.Equal(day) }) {
			return invalid("day")
		}
		var member bool
		if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM conference_round_team WHERE round_id = $1::uuid AND user_id = $2::uuid)`, r.id, user).Scan(&member); err != nil {
			return err
		}
		if !member {
			return denied("user_id")
		}
		if !isClock(req.GetStartsAt()) || !isClock(req.GetEndsAt()) || req.GetStartsAt() >= req.GetEndsAt() {
			return invalid("times")
		}
		block := span{at(day, req.GetStartsAt()), at(day, req.GetEndsAt())}
		if !block.to.After(now) {
			return invalid("times")
		}
		open, err := openOn(ctx, tx, user, day)
		if err != nil {
			return err
		}
		if open && !isOffice(p) {
			return refused("opened")
		}
		// The slots she would be at, in the order of every other command.
		ids, err := column(ctx, tx, `
			SELECT slot_id::text FROM conference_slots WHERE slot_id IN (SELECT slot_id FROM conference_busy WHERE user_id = $1::uuid AND period && tstzrange($2, $3)) ORDER BY slot_id FOR UPDATE`, user, block.from, block.to)
		if err != nil {
			return err
		}
		hit, err := slots(ctx, tx, ` WHERE s.slot_id = ANY($1::uuid[]) ORDER BY lower(s.period)`, ids)
		if err != nil {
			return err
		}
		if slices.ContainsFunc(hit, func(x slot) bool { return !x.grouped || x.begun(now) }) {
			return refused("busy")
		}
		booked, err := bookings(ctx, tx, dayOf(now), `WHERE b.status = 'CONFIRMED' AND b.slot_id = ANY($1::uuid[])`, ids)
		if err != nil {
			return err
		}
		if len(booked) > 0 && !req.GetAccept() {
			for _, b := range booked {
				out.Names = append(out.Names, b.studentName)
			}
			return errAsk
		}
		for _, b := range booked {
			if err := s.askAgain(ctx, tx, now, p.UserID, b); err != nil {
				return err
			}
		}
		// Blocks that touch are one.
		if err := tx.QueryRow(ctx, `
			WITH gone AS (DELETE FROM conference_busy WHERE user_id = $1::uuid AND slot_id IS NULL AND (period && tstzrange($2, $3) OR period -|- tstzrange($2, $3)) RETURNING period)
			SELECT least($2, min(lower(period))), greatest($3, max(upper(period))) FROM gone`, user, block.from, block.to).Scan(&block.from, &block.to); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `INSERT INTO conference_busy (user_id, period) VALUES ($1::uuid, tstzrange($2, $3))`, user, block.from, block.to); err != nil {
			return clash(err)
		}
		return roundLive(ctx, tx, now, r.id)
	})
}

// askAgain ends a conference of a round because somebody of the team is not there: the family chooses again, for two more days when the deadline is over.
func (s *Service) askAgain(ctx context.Context, tx pgx.Tx, now time.Time, actor string, b booking) error {
	if done, err := cancel(ctx, tx, now, b, actor, true, ""); err != nil || !done {
		return err
	}
	r, g, err := childGroup(ctx, tx, b.slot.round, b.student)
	if err != nil {
		return err
	}
	if err := reopen(ctx, tx, now, r, b.student, b.slot.series, b.users, g); err != nil {
		return err
	}
	until := g.deadline
	if x := g.again(dayOf(now)); x != nil {
		until = *x
	}
	batch := notify.NewBatch(actor, now)
	n := conferenceNotice(KindConferenceAgain, b)
	n.Params.Until, n.Params.Before = iso(until), g.kind()
	if err := addToBatch(ctx, tx, now, batch, n, b.users...); err != nil {
		return err
	}
	if err := addToBatch(ctx, tx, now, batch, conferenceNotice(KindConferenceOff, b), b.slot.people...); err != nil {
		return err
	}
	return batch.Close(ctx, tx)
}

// childGroup is the group a child has in a round.
func childGroup(ctx context.Context, tx pgx.Tx, roundID, student string) (round, roundGroup, error) {
	list, err := readRounds(ctx, tx, roundID)
	if err != nil {
		return round{}, roundGroup{}, err
	}
	var id string
	if err := tx.QueryRow(ctx, `SELECT group_id::text FROM conference_round_students WHERE round_id = $1::uuid AND student_id = $2::uuid`, roundID, student).Scan(&id); err != nil {
		return round{}, roundGroup{}, err
	}
	return list[0], *list[0].group(id), nil
}

// reopen asks a family once more: until the deadline, or a last day of its own when that is over.
func reopen(ctx context.Context, tx pgx.Tx, now time.Time, r round, student, series string, users []string, g roundGroup) error {
	if len(users) == 0 {
		return nil
	}
	if err := forget(ctx, tx, r.id, student, users); err != nil {
		return err
	}
	_, err := tx.Exec(ctx, `INSERT INTO conference_answers (series_id, user_id, kind, until, answered_at) SELECT $1::uuid, unnest($2::uuid[]), 'AGAIN', $3::date, $4`, series, users, g.again(dayOf(now)), now)
	return err
}

// UnblockConferenceTime frees a blocked time.
func (s RoundService) UnblockConferenceTime(ctx context.Context, req *commv1.UnblockConferenceTimeRequest) (*commv1.UnblockConferenceTimeResponse, error) {
	out := &commv1.UnblockConferenceTimeResponse{}
	return out, s.command(ctx, req.GetIdempotencyKey(), "UnblockConferenceTime", out, func(tx pgx.Tx, p session.Principal, now time.Time) error {
		if !isUUID(req.GetBlockId()) {
			return missing("block")
		}
		var user string
		var from time.Time
		err := tx.QueryRow(ctx, `SELECT user_id::text, lower(period) FROM conference_busy WHERE busy_id = $1::uuid AND slot_id IS NULL FOR UPDATE`, req.GetBlockId()).Scan(&user, &from)
		if errors.Is(err, pgx.ErrNoRows) {
			return missing("block")
		}
		if err != nil {
			return err
		}
		if user != p.UserID && !isOffice(p) {
			return denied("user_id")
		}
		open, err := openOn(ctx, tx, user, dayOf(from))
		if err != nil {
			return err
		}
		if open && !isOffice(p) {
			return refused("opened")
		}
		if _, err := tx.Exec(ctx, `DELETE FROM conference_busy WHERE busy_id = $1::uuid`, req.GetBlockId()); err != nil {
			return err
		}
		rounds, err := column(ctx, tx, `SELECT DISTINCT round_id::text FROM conference_round_team JOIN conference_round_groups USING (round_id) WHERE user_id = $1::uuid AND day = $2::date`, user, iso(dayOf(from)))
		if err != nil {
			return err
		}
		for _, id := range rounds {
			if err := roundLive(ctx, tx, now, id); err != nil {
				return err
			}
		}
		return nil
	})
}

// DeclineOtherDate tells a family that there is no other date.
func (s RoundService) DeclineOtherDate(ctx context.Context, req *commv1.DeclineOtherDateRequest) (*commv1.DeclineOtherDateResponse, error) {
	out := &commv1.DeclineOtherDateResponse{}
	return out, s.command(ctx, req.GetIdempotencyKey(), "DeclineOtherDate", out, func(tx pgx.Tx, p session.Principal, now time.Time) error {
		text, err := message(req.GetMessage())
		if err != nil {
			return err
		}
		r, c, err := s.managed(ctx, tx, p, now, req.GetRoundId(), req.GetStudentId())
		if err != nil {
			return err
		}
		if c.series == "" {
			return refused("answer") // she is not invited
		}
		all, err := parties(ctx, tx, dayOf(now), map[string]bool{c.student: c.separate})
		if err != nil {
			return err
		}
		said, err := answers(ctx, tx, []string{c.series})
		if err != nil {
			return err
		}
		i := slices.IndexFunc(all[c.student], func(x party) bool { return x.meets(req.GetGuardians()) })
		if i < 0 {
			return refused("answer")
		}
		if !all[c.student][i].holds(req.GetGuardians()) {
			return invalid("guardians")
		}
		g := *r.group(c.group)
		if a, _ := answerOf(said, c.series, all[c.student][i], g.deadline); a.kind != answerOther {
			return refused("answer")
		}
		users := all[c.student][i].users
		if err := reopen(ctx, tx, now, r, c.student, c.series, users, g); err != nil {
			return err
		}
		until := g.deadline
		if x := g.again(dayOf(now)); x != nil {
			until = *x
		}
		batch := notify.NewBatch(p.UserID, now)
		if err := addToBatch(ctx, tx, now, batch, notify.Notice{Kind: KindConferenceDeclined, SubjectKind: notify.SubjectStudent, SubjectID: c.student, RelatedID: c.series,
			Params: notify.Params{Until: iso(until), Before: g.kind(), Message: text}}, users...); err != nil {
			return err
		}
		if err := batch.Close(ctx, tx); err != nil {
			return err
		}
		return roundLive(ctx, tx, now, r.id)
	})
}

// ListConferenceTimes are the times at which the family of a child can still be entered.
func (s RoundService) ListConferenceTimes(ctx context.Context, req *commv1.ListConferenceTimesRequest) (*commv1.ListConferenceTimesResponse, error) {
	out := &commv1.ListConferenceTimesResponse{}
	return out, s.read(ctx, "listing the free times", func(tx pgx.Tx, p session.Principal, now time.Time) error {
		if !isUUID(req.GetRoundId()) || !isUUID(req.GetStudentId()) {
			return missing("student")
		}
		x, err := s.insightOf(ctx, tx, p, now, req.GetStudentId())
		if err != nil {
			return err
		}
		if !x.manages(req.GetStudentId()) {
			return denied("student")
		}
		list, err := slots(ctx, tx, ` WHERE c.round_id = $1::uuid AND EXISTS (SELECT 1 FROM conference_series_students y WHERE y.series_id = c.series_id AND y.student_id = $2::uuid AND y.left_on IS NULL)
			AND NOT s.removed AND lower(s.period) > $3 AND b.booking_id IS NULL ORDER BY lower(s.period)`, req.GetRoundId(), req.GetStudentId(), now)
		if err != nil {
			return err
		}
		for _, x := range list {
			if x.busy || x.gone {
				continue
			}
			day := dayOf(x.from)
			out.Times = append(out.Times, &commv1.ConferenceTime{SlotId: x.id, Day: wireDay(&day), StartsAt: hourOf(x.from), EndsAt: hourOf(x.to)})
		}
		return nil
	})
}
