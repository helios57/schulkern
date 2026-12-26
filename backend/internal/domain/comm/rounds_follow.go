package comm

import (
	"context"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/wrapperspb"

	"github.com/helios57/schulkern/backend/internal/clock"
	"github.com/helios57/schulkern/backend/internal/core/authz"
	"github.com/helios57/schulkern/backend/internal/core/jobs"
	"github.com/helios57/schulkern/backend/internal/core/notify"
	"github.com/helios57/schulkern/backend/internal/core/people"
	"github.com/helios57/schulkern/backend/internal/i18n"
)

// A round looks at itself every morning until its last day (REQ-CUST-COMM-026; UJ-04.S93, S94, E91): it follows who is at the school, reminds the families
// who have not answered, and on the morning after the deadline assigns a slot to them, where the school wants that, and tells everybody when it is.

// JobFollowRound looks at one round in the morning; its payload is the ID as a protobuf StringValue.
const JobFollowRound = "comm.follow_round"

func followRoundLater(ctx context.Context, tx pgx.Tx, now time.Time, r round) error {
	z := now.In(clock.Zurich)
	next := time.Date(z.Year(), z.Month(), z.Day()+1, followHour, 0, 0, 0, clock.Zurich)
	if dayOf(next).After(r.last()) {
		return nil
	}
	return jobs.Enqueue(ctx, tx, now, jobs.New{Feature: Name, Kind: JobFollowRound, Payload: stringPayload(r.id), RunAt: next,
		IdempotencyKey: JobFollowRound + ":" + r.id + ":" + iso(dayOf(next))})
}

func (s *Service) followRoundJob(ctx context.Context, job jobs.Job) error {
	id := &wrapperspb.StringValue{}
	if err := proto.Unmarshal(job.Payload, id); err != nil || !isUUID(id.GetValue()) {
		s.Log.Error("comm: a job cannot be read", "class", "payload")
		return nil
	}
	if err := pgx.BeginFunc(ctx, s.Pool, func(tx pgx.Tx) error { return s.followRound(ctx, tx, s.Clock.Now(), id.GetValue()) }); err != nil {
		return jobs.Classify("database", err)
	}
	s.WakeJobs()
	return nil
}

func (s *Service) followRound(ctx context.Context, tx pgx.Tx, now time.Time, id string) error {
	if _, err := tx.Exec(ctx, `SELECT 1 FROM conference_rounds WHERE round_id = $1::uuid FOR UPDATE`, id); err != nil {
		return err
	}
	list, err := readRounds(ctx, tx, id)
	if err != nil || len(list) == 0 {
		return err // removed meanwhile
	}
	r := list[0]
	if err := s.syncChildren(ctx, tx, r); err != nil {
		return err
	}
	if r.open {
		if err := s.followOpen(ctx, tx, now, r); err != nil {
			return err
		}
	}
	if err := roundLive(ctx, tx, now, r.id); err != nil {
		return err
	}
	return followRoundLater(ctx, tx, now, r)
}

func (s *Service) followOpen(ctx context.Context, tx pgx.Tx, now time.Time, r round) error {
	today := dayOf(now)
	// Whoever books, moves or signs off at this moment comes before or after: the slots to come first, in the order of every other command.
	if _, err := tx.Exec(ctx, `
		SELECT 1 FROM conference_slots s JOIN conference_series c USING (series_id) WHERE c.round_id = $1::uuid AND lower(s.period) > $2 ORDER BY s.slot_id FOR UPDATE OF s`, r.id, now); err != nil {
		return err
	}
	// Who has left the school has no conference any more, also when she was marked before, and a guardian whose right ended comes to none.
	students, err := column(ctx, tx, `SELECT DISTINCT x.student_id::text FROM conference_series c JOIN conference_series_students x USING (series_id) WHERE c.round_id = $1::uuid AND c.group_id IS NOT NULL`, r.id)
	if err != nil {
		return err
	}
	stay, _, err := atSchool(ctx, tx, today, students)
	if err != nil {
		return err
	}
	left := slices.DeleteFunc(students, func(id string) bool { return slices.Contains(stay, id) })
	if _, err := tx.Exec(ctx, `
		UPDATE conference_series_students x SET left_on = $3::date FROM conference_series c WHERE c.series_id = x.series_id AND c.round_id = $1::uuid AND x.student_id = ANY($2::uuid[]) AND x.left_on IS NULL`,
		r.id, append([]string{}, left...), iso(today)); err != nil {
		return err
	}
	booked, err := bookings(ctx, tx, today, `WHERE b.status = 'CONFIRMED' AND c.round_id = $1::uuid AND lower(s.period) > $2`, r.id, now)
	if err != nil {
		return err
	}
	if _, err := followBooked(ctx, tx, now, booked, left); err != nil {
		return err
	}
	alone, back, err := s.unstaffed(ctx, tx, now, r, slices.DeleteFunc(booked, func(b booking) bool { return slices.Contains(left, b.student) || len(b.users) == 0 }))
	if err != nil {
		return err
	}
	// Without a team there is no slot to choose and none to assign: these families are invited again with the new one (askLate).
	waiting := func(o openParty) bool { return slices.Contains(alone, o.student) }
	for _, g := range r.groups {
		if g.remind && !g.reminded && !today.After(g.deadline) && !today.Before(g.deadline.AddDate(0, 0, -g.remindDays)) {
			open, err := s.openParties(ctx, tx, now, r, []string{g.id})
			if err != nil {
				return err
			}
			// Who is invited again this morning has the deadline from that.
			if err := remind(ctx, tx, now, g, slices.DeleteFunc(open, func(o openParty) bool { return waiting(o) || slices.Contains(back, o.student) })); err != nil {
				return err
			}
			if _, err := tx.Exec(ctx, `UPDATE conference_round_groups SET reminded_at = $2 WHERE group_id = $1::uuid`, g.id, now); err != nil {
				return err
			}
		}
		if !today.After(g.deadline) {
			continue
		}
		open, err := s.openParties(ctx, tx, now, r, []string{g.id})
		if err != nil {
			return err
		}
		// Once it is settled only those are left whom the school had asked again, when their own last day is over.
		open = slices.DeleteFunc(open, func(o openParty) bool {
			return !today.After(o.until) || g.settled && !o.again || o.unplaced || waiting(o)
		})
		if g.assign {
			if err := s.assign(ctx, tx, now, r, open); err != nil {
				return err
			}
		}
		if !g.settled {
			if err := s.confirm(ctx, tx, now, r, g); err != nil {
				return err
			}
			if _, err := tx.Exec(ctx, `UPDATE conference_round_groups SET settled_at = $2 WHERE group_id = $1::uuid`, g.id, now); err != nil {
				return err
			}
		}
	}
	return nil
}

// unstaffed ends the conferences to come of the children of whose team nobody works at the school any more, and tells the school admins once that these need a new team.
// It returns these children, and those whose families it invited again because somebody of the team is back.
func (s *Service) unstaffed(ctx context.Context, tx pgx.Tx, now time.Time, r round, booked []booking) (alone, back []string, err error) {
	children, err := roundChildren(ctx, tx, r.id)
	if err != nil {
		return nil, nil, err
	}
	for _, c := range children {
		// Somebody of the team is back: her family chooses again, and the next time the school admins hear of it anew.
		if c.series != "" && c.staffed && c.unstaffed {
			if err := s.askLate(ctx, tx, now, "", r, c, true); err != nil {
				return nil, nil, err
			}
			back = append(back, c.student)
		}
	}
	children = slices.DeleteFunc(children, func(c roundChild) bool { return c.series == "" || c.staffed })
	for _, c := range children {
		alone = append(alone, c.student)
	}
	need := map[string]bool{}
	for _, b := range booked {
		if b.slot.grouped && slices.Contains(alone, b.student) {
			if err := end(ctx, tx, now, b, "", true, ""); err != nil {
				return nil, nil, err
			}
			need[b.student] = true
		}
	}
	open, err := s.openParties(ctx, tx, now, r, nil)
	if err != nil {
		return nil, nil, err
	}
	var names, fresh []string
	for _, c := range children {
		g := r.group(c.group)
		if c.unstaffed || dayOf(now).After(g.day) || !need[c.student] && !slices.ContainsFunc(open, func(o openParty) bool {
			return o.student == c.student && (g.forAll || !dayOf(now).After(o.until))
		}) {
			continue
		}
		fresh = append(fresh, c.student)
		for _, m := range c.team {
			if !slices.Contains(names, m.name) {
				names = append(names, m.name)
			}
		}
	}
	if len(fresh) == 0 {
		return alone, back, nil
	}
	if _, err := tx.Exec(ctx, `UPDATE conference_round_students SET unstaffed_at = $3 WHERE round_id = $1::uuid AND student_id = ANY($2::uuid[])`, r.id, fresh, now); err != nil {
		return nil, nil, err
	}
	slices.Sort(names)
	return alone, back, people.TellAdmins(ctx, tx, now, "", notify.Notice{Kind: KindConferenceUnstaffed, RelatedID: r.id,
		Params: notify.Params{Subject: r.name, Before: strings.Join(names, ", "), After: strconv.Itoa(len(fresh))}})
}

// openParty is a conference to hold that has no slot and no answer yet.
type openParty struct {
	party
	series, name string
	until        time.Time
	again        bool
	unplaced     bool
}

// openParties are those of a round, of the groups named or all.
func (s *Service) openParties(ctx context.Context, tx pgx.Tx, now time.Time, r round, groups []string) ([]openParty, error) {
	children, err := roundChildren(ctx, tx, r.id)
	if err != nil {
		return nil, err
	}
	today := dayOf(now)
	separate, series := map[string]bool{}, []string{}
	for _, c := range children {
		if c.series != "" {
			separate[c.student], series = c.separate, append(series, c.series)
		}
	}
	all, err := parties(ctx, tx, today, separate)
	if err != nil {
		return nil, err
	}
	booked, err := bookings(ctx, tx, today, `WHERE b.status = 'CONFIRMED' AND c.round_id = $1::uuid`, r.id)
	if err != nil {
		return nil, err
	}
	said, err := answers(ctx, tx, series)
	if err != nil {
		return nil, err
	}
	gone, err := column(ctx, tx, `SELECT student_id::text FROM conference_series_students WHERE series_id = ANY($1::uuid[]) AND left_on IS NOT NULL`, series)
	if err != nil {
		return nil, err
	}
	var out []openParty
	for _, c := range children {
		g := r.group(c.group)
		if c.series == "" || g == nil || groups != nil && !slices.Contains(groups, g.id) || slices.Contains(gone, c.student) {
			continue
		}
		for _, p := range all[c.student] {
			if slices.ContainsFunc(booked, func(b booking) bool { return b.student == c.student && p.meets(b.users) }) {
				continue
			}
			a, until := answerOf(said, c.series, p, g.deadline)
			if a.kind == answerOther || a.kind == answerNone {
				continue
			}
			out = append(out, openParty{party: p, series: c.series, name: c.name, until: until, again: a.kind == answerAgain && a.until != nil, unplaced: c.unplaced})
		}
	}
	return out, nil
}

// remind tells the families who have not answered, each in her language with the text of the school.
func remind(ctx context.Context, tx pgx.Tx, now time.Time, g roundGroup, open []openParty) error {
	var users []string
	for _, o := range open {
		users = append(users, o.users...)
	}
	rows, err := tx.Query(ctx, `SELECT user_id::text, preferred_locale FROM users WHERE user_id = ANY($1::uuid[])`, users)
	if err != nil {
		return err
	}
	speaks := map[string]i18n.Locale{}
	var user, tag string
	if _, err := pgx.ForEachRow(rows, []any{&user, &tag}, func() error { speaks[user] = i18n.Parse(tag); return nil }); err != nil {
		return err
	}
	batch := notify.NewBatch("", now)
	for _, o := range open {
		for _, u := range o.users {
			if err := addToBatch(ctx, tx, now, batch, notify.Notice{Kind: KindConferenceReminder, SubjectKind: notify.SubjectStudent, SubjectID: o.student, RelatedID: o.series,
				Params: notify.Params{Until: iso(g.deadline), Before: g.kind(), Message: g.texts[slices.Index(i18n.Locales, speaks[u])]}}, u); err != nil {
				return err
			}
		}
	}
	return batch.Close(ctx, tx)
}

// kind is what a notice says about the round of a group: a conference for all, with the assignment, or only for who wants one.
func (g roundGroup) kind() string {
	switch {
	case !g.forAll:
		return "free"
	case g.assign:
		return "assign"
	}
	return "all"
}

// tellInvited invites the families of a round.
func tellInvited(ctx context.Context, tx pgx.Tx, now time.Time, actor string, r round, open []openParty) error {
	children, err := roundChildren(ctx, tx, r.id)
	if err != nil {
		return err
	}
	group := map[string]string{}
	for _, c := range children {
		group[c.student] = c.group
	}
	batch := notify.NewBatch(actor, now)
	for _, o := range open {
		g := r.group(group[o.student])
		if err := addToBatch(ctx, tx, now, batch, notify.Notice{Kind: KindConferenceInvited, SubjectKind: notify.SubjectStudent, SubjectID: o.student, RelatedID: o.series,
			Params: notify.Params{Until: iso(o.until), Before: g.kind(), After: iso(g.day), Subject: r.name}}, o.users...); err != nil {
			return err
		}
	}
	return batch.Close(ctx, tx)
}

// tellTeams tells everybody of the teams of a round once; what is "open" when the slots are open.
func tellTeams(ctx context.Context, tx pgx.Tx, now time.Time, actor, kind string, r round, what string) error {
	users, err := column(ctx, tx, `SELECT DISTINCT user_id::text FROM conference_round_team WHERE round_id = $1::uuid ORDER BY 1`, r.id)
	if err != nil {
		return err
	}
	return tellStaff(ctx, tx, now, actor, kind, r.id, notify.Params{Subject: r.name, After: iso(r.first()), Before: what}, users...)
}

// tellStaff writes a notice about a round or a series, which names no child.
func tellStaff(ctx context.Context, tx pgx.Tx, now time.Time, actor, kind, roundID string, params notify.Params, users ...string) error {
	batch := notify.NewBatch(actor, now)
	for _, u := range users {
		if _, err := batch.Add(ctx, tx, notify.Notice{Kind: kind, SubjectKind: notify.SubjectAccount, SubjectID: u, RelatedID: roundID, Params: params}, u); err != nil {
			return err
		}
	}
	return batch.Close(ctx, tx)
}

// tellAnswer tells the coach what a family answered; a child without one is the office's.
func (s *Service) tellAnswer(ctx context.Context, tx pgx.Tx, now time.Time, actor, kind, roundID, student string, coaches []string) error {
	if len(coaches) == 0 {
		var err error
		if coaches, err = column(ctx, tx, `SELECT user_id::text FROM users WHERE roles_at(user_id, roles, $2) & $1 <> 0 AND status = 'ACTIVE' ORDER BY user_id`, int32(authz.RoleSchoolAdmin), now); err != nil {
			return err
		}
	}
	batch := notify.NewBatch(actor, now)
	if _, err := batch.Add(ctx, tx, notify.Notice{Kind: kind, SubjectKind: notify.SubjectStudent, SubjectID: student, RelatedID: roundID}, coaches...); err != nil {
		return err
	}
	return batch.Close(ctx, tx)
}

// confirm tells every family of a group with a slot when it is and with whom, and everybody of the teams that the times are settled. A family that was
// assigned its slot this morning has read it already.
func (s *Service) confirm(ctx context.Context, tx pgx.Tx, now time.Time, r round, g roundGroup) error {
	list, err := bookings(ctx, tx, dayOf(now), `WHERE b.status = 'CONFIRMED' AND c.round_id = $1::uuid AND lower(s.period) > $2 AND b.booked_at < $2
		AND EXISTS (SELECT 1 FROM conference_round_students x WHERE x.round_id = c.round_id AND x.student_id = b.student_id AND x.group_id = $3::uuid)`, r.id, now, g.id)
	if err != nil {
		return err
	}
	batch := notify.NewBatch("", now)
	for _, b := range list {
		if err := addToBatch(ctx, tx, now, batch, conferenceNotice(KindConferenceConfirmed, b), b.users...); err != nil {
			return err
		}
	}
	if err := batch.Close(ctx, tx); err != nil {
		return err
	}
	users, err := column(ctx, tx, `
		SELECT DISTINCT t.user_id::text FROM conference_round_team t JOIN conference_round_students x USING (round_id, student_id) WHERE x.group_id = $1::uuid ORDER BY 1`, g.id)
	if err != nil {
		return err
	}
	return tellStaff(ctx, tx, now, "", KindConferenceRound, r.id, notify.Params{Subject: r.name, After: iso(g.day), Before: "settled"}, users...)
}

func conferenceNotice(kind string, b booking) notify.Notice {
	return notify.Notice{Kind: kind, SubjectKind: notify.SubjectStudent, SubjectID: b.student, RelatedID: b.slot.series,
		Params: notify.Params{After: stamp(b.slot.from), Subject: b.slot.teacherName}}
}

// unplaced marks the children for whom there is no free time and tells the school admins once.
func (s *Service) unplaced(ctx context.Context, tx pgx.Tx, now time.Time, r round, students []string) error {
	fresh, err := column(ctx, tx, `
		UPDATE conference_round_students SET unplaced_at = $3 WHERE round_id = $1::uuid AND student_id = ANY($2::uuid[]) AND unplaced_at IS NULL RETURNING student_id::text`, r.id, students, now)
	if err != nil || len(fresh) == 0 {
		return err
	}
	return people.TellAdmins(ctx, tx, now, "", notify.Notice{Kind: KindConferenceUnplaced, RelatedID: r.id, Params: notify.Params{Subject: r.name, After: strconv.Itoa(len(fresh))}})
}

// reminderText is the reminder in the language of its reader: the text of the school with {Frist} and {Vorname}, else the one of the program. That the program assigns a
// slot is always said when it does.
func reminderText(l i18n.Locale, v notify.View, student string) string {
	params := map[string]string{"until": readDay(v.Params.Until), "student": student}
	text := strings.NewReplacer("{Frist}", params["until"], "{Vorname}", student).Replace(v.Params.Message)
	if text == "" {
		key := i18n.NoticeConferenceReminderAll
		if v.Params.Before == "free" {
			key = i18n.NoticeConferenceReminderFree
		}
		text = i18n.T(l, key, params)
	}
	if v.Params.Before == "assign" {
		text += " " + i18n.T(l, i18n.NoticeConferenceAssigning, nil)
	}
	return text
}
