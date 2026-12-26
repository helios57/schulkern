package comm

import (
	"context"
	"slices"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/helios57/schulkern/backend/internal/clock"
	"github.com/helios57/schulkern/backend/internal/core/authz"
	"github.com/helios57/schulkern/backend/internal/core/dates"
	"github.com/helios57/schulkern/backend/internal/core/people"
	"github.com/helios57/schulkern/backend/internal/core/session"
	commv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/comm/v1"
)

// Rounds of conferences with parents (slice 9B.40; REQ-CUST-COMM-025 to -027; UJ-04.S90 to S94, E90 to E93). A round has a group per level and site, each with
// its day, its slots and its deadline, and a team per child. Opening it gives every child a series of slots of its own, so a conference of a round is booked,
// moved and cancelled by the same commands as every other one (conferences.go). Who of the school is taken when stands in conference_busy, for every way to a
// conference: the constraint there is why nobody has two at once.

// RoundService implements ConferenceRoundService.
type RoundService struct {
	commv1.UnimplementedConferenceRoundServiceServer
	*Service
}

// roundSettings are the settings of a level at a site, of a template and of a round.
type roundSettings struct {
	level, site            string
	minutes, remindDays    int
	starts                 []string // "08:00"
	forAll, remind, assign bool
	texts                  []string // by i18n.Locales
}

// roundGroup is a level at a site in a round.
type roundGroup struct {
	roundSettings
	id, date, levelName, siteName string
	day, deadline                 time.Time
	moved                         *time.Time // where the date of the school year is now, when that is another day
	reminded, settled             bool
}

func (g roundGroup) name() string {
	return strings.Trim(g.levelName+" · "+g.siteName, " ·")
}

type round struct {
	id, name string
	version  int64
	open     bool
	groups   []roundGroup
}

func (r round) group(id string) *roundGroup {
	if i := slices.IndexFunc(r.groups, func(g roundGroup) bool { return g.id == id }); i >= 0 {
		return &r.groups[i]
	}
	return nil
}

// first and last are its days.
func (r round) first() time.Time {
	return slices.MinFunc(r.groups, func(a, b roundGroup) int { return a.day.Compare(b.day) }).day
}

func (r round) last() time.Time {
	return slices.MaxFunc(r.groups, func(a, b roundGroup) int { return a.day.Compare(b.day) }).day
}

// readRounds reads rounds with their groups; ids nil for all. Until a round is open its days are those of the dates of the school year.
func readRounds(ctx context.Context, db querier, ids ...string) ([]round, error) {
	rows, err := db.Query(ctx, `
		SELECT r.round_id::text, r.name, r.row_version, r.opened_at IS NOT NULL, g.group_id::text, coalesce(g.level_id::text, ''), coalesce(g.site_id::text, ''), g.minutes,
		       ARRAY(SELECT to_char(t, 'HH24:MI') FROM unnest(g.starts) t ORDER BY t), g.for_all, g.remind, g.remind_days, g.assign, g.texts, coalesce(g.date_id::text, ''),
		       coalesce(l.name, ''), coalesce(s.name, ''), CASE WHEN r.opened_at IS NULL THEN coalesce(d.first_day, g.day) ELSE g.day END, g.deadline,
		       CASE WHEN r.opened_at IS NOT NULL AND d.first_day <> g.day THEN d.first_day END, g.reminded_at IS NOT NULL, g.settled_at IS NOT NULL
		FROM conference_rounds r JOIN conference_round_groups g USING (round_id) LEFT JOIN school_levels l USING (level_id) LEFT JOIN sites s USING (site_id)
		LEFT JOIN school_dates d USING (date_id)
		WHERE $1::uuid[] IS NULL OR r.round_id = ANY($1::uuid[]) ORDER BY r.created_at, r.round_id, l.grade_from NULLS FIRST, s.name NULLS FIRST, g.group_id`, ids)
	if err != nil {
		return nil, err
	}
	var out []round
	var r round
	var g roundGroup
	_, err = pgx.ForEachRow(rows, []any{&r.id, &r.name, &r.version, &r.open, &g.id, &g.level, &g.site, &g.minutes, &g.starts, &g.forAll, &g.remind, &g.remindDays, &g.assign, &g.texts,
		&g.date, &g.levelName, &g.siteName, &g.day, &g.deadline, &g.moved, &g.reminded, &g.settled}, func() error {
		if len(out) == 0 || out[len(out)-1].id != r.id {
			out = append(out, r)
		}
		at := &out[len(out)-1]
		x := g
		x.starts, x.texts = slices.Clone(g.starts), slices.Clone(g.texts)
		at.groups = append(at.groups, x)
		return nil
	})
	return out, err
}

// holdRound locks a round for a change of it or of its children; version 0 takes any.
func holdRound(ctx context.Context, tx pgx.Tx, id string, version int64) (round, error) {
	if !isUUID(id) {
		return round{}, missing("round")
	}
	if _, err := tx.Exec(ctx, `SELECT 1 FROM conference_rounds WHERE round_id = $1::uuid FOR UPDATE`, id); err != nil {
		return round{}, err
	}
	list, err := readRounds(ctx, tx, id)
	switch {
	case err != nil:
		return round{}, err
	case len(list) == 0:
		return round{}, missing("round")
	case version != 0 && list[0].version != version:
		return round{}, errStale()
	}
	return list[0], nil
}

func (g roundGroup) wire() *commv1.ConferenceGroup {
	return &commv1.ConferenceGroup{GroupId: g.id, Settings: g.roundSettings.wire(), DateId: g.date, Day: wireDay(&g.day), Deadline: wireDay(&g.deadline), Name: g.name(),
		Settled: g.settled, MovedTo: wireDay(g.moved)}
}

func (x roundSettings) wire() *commv1.ConferenceSettings {
	return &commv1.ConferenceSettings{LevelId: x.level, SiteId: x.site, Minutes: int32(x.minutes), Starts: x.starts, ForAll: x.forAll, Remind: x.remind,
		RemindDays: int32(x.remindDays), Assign: x.assign, Texts: x.texts}
}

func (r round) wire() *commv1.ConferenceRound {
	out := &commv1.ConferenceRound{RoundId: r.id, Version: r.version, Name: r.name, Open: r.open}
	for _, g := range r.groups {
		out.Groups = append(out.Groups, g.wire())
	}
	return out
}

// member is somebody of the school.
type member struct{ user, name string }

// roundChild is a child in a round. series is that of her slots once she is invited.
type roundChild struct {
	student, name, group, series string
	level, site                  string // hers on the day of the round
	excluded, separate, unplaced bool
	staffed                      bool // somebody of the team still works here
	unstaffed                    bool // nobody does, and the school admins know
	reason, remark               string
	version                      int64
	team                         []member
}

func (c roundChild) has(user string) bool {
	return slices.ContainsFunc(c.team, func(m member) bool { return m.user == user })
}

// roundChildren reads the children of a round by name, without IDs all of them.
func roundChildren(ctx context.Context, db querier, roundID string, students ...string) ([]roundChild, error) {
	rows, err := db.Query(ctx, `
		SELECT x.student_id::text, s.last_name || ' ' || s.first_name, x.group_id::text,
		       coalesce((SELECT c.series_id::text FROM conference_series c JOIN conference_series_students y USING (series_id) WHERE c.group_id IS NOT NULL AND c.round_id = x.round_id AND y.student_id = x.student_id), ''),
		       coalesce(student_level_id(x.student_id, g.day, g.day)::text, ''),
		       coalesce((SELECT coalesce(k.site_id, (SELECT site_id FROM sites ORDER BY site_id LIMIT 1))::text FROM student_enrollments e JOIN classes k USING (class_id)
		                 WHERE e.student_id = x.student_id AND e.active_period @> g.day), ''),
		       x.excluded, x.separate, x.unplaced_at IS NOT NULL, coalesce(x.exclude_reason, ''), coalesce(x.remark, ''), x.row_version,
		       EXISTS (SELECT 1 FROM conference_round_team t JOIN users u USING (user_id) WHERE t.round_id = x.round_id AND t.student_id = x.student_id AND u.status <> 'LOCKED'), x.unstaffed_at IS NOT NULL,
		       ARRAY(SELECT t.user_id::text FROM conference_round_team t WHERE t.round_id = x.round_id AND t.student_id = x.student_id ORDER BY t.position, t.user_id),
		       ARRAY(SELECT u.first_name || ' ' || u.last_name FROM conference_round_team t JOIN users u USING (user_id) WHERE t.round_id = x.round_id AND t.student_id = x.student_id ORDER BY t.position, t.user_id)
		FROM conference_round_students x JOIN students s USING (student_id) JOIN conference_round_groups g USING (group_id)
		WHERE x.round_id = $1::uuid AND ($2::uuid[] IS NULL OR x.student_id = ANY($2::uuid[])) ORDER BY s.last_name, s.first_name, s.student_id`, roundID, students)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (c roundChild, err error) {
		var users, names []string
		err = r.Scan(&c.student, &c.name, &c.group, &c.series, &c.level, &c.site, &c.excluded, &c.separate, &c.unplaced, &c.reason, &c.remark, &c.version, &c.staffed, &c.unstaffed, &users, &names)
		for i := range users {
			c.team = append(c.team, member{users[i], names[i]})
		}
		return c, err
	})
}

// party is who comes together to one conference about a child.
type party struct {
	student string
	users   []string
	names   []string // first names
}

func (p party) has(user string) bool { return slices.Contains(p.users, user) }

func (p party) meets(users []string) bool { return slices.ContainsFunc(users, p.has) }

// holds is whether everybody of a list comes to this one conference.
func (p party) holds(users []string) bool {
	return len(users) > 0 && !slices.ContainsFunc(users, func(u string) bool { return !p.has(u) })
}

// parties are the conferences there are to hold: one per child with all who may confer about her (may_confer), or with separate one per household; only a
// shared household record makes two guardians one. Whoever a pickup restriction names comes with nobody else and is in none of them (REQ-CUST-SAFE-012).
func parties(ctx context.Context, db querier, today time.Time, separate map[string]bool) (map[string][]party, error) {
	rows, err := db.Query(ctx, `
		SELECT sg.student_id::text, g.user_id::text, u.first_name, coalesce(g.household_id::text, '')
		FROM student_guardians sg JOIN guardians g USING (guardian_id) JOIN users u ON u.user_id = g.user_id
		WHERE sg.student_id = ANY($1::uuid[]) AND sg.valid_period @> $2::date AND may_confer(g.user_id, sg.student_id, $2::date)
		  AND NOT pickup_restricted(sg.student_id, g.user_id, daterange($2::date, NULL))
		ORDER BY sg.student_id, u.last_name, u.first_name, g.user_id`, keys(separate), iso(today))
	if err != nil {
		return nil, err
	}
	out, homes := map[string][]party{}, map[string][]string{}
	var student, user, name, home string
	_, err = pgx.ForEachRow(rows, []any{&student, &user, &name, &home}, func() error {
		key := "all"
		if separate[student] {
			if key = "h" + home; home == "" {
				key = "u" + user
			}
		}
		i := slices.Index(homes[student], key)
		if i < 0 {
			i = len(homes[student])
			homes[student] = append(homes[student], key)
			out[student] = append(out[student], party{student: student})
		}
		p := &out[student][i]
		if !p.has(user) {
			p.users, p.names = append(p.users, user), append(p.names, name)
		}
		return nil
	})
	return out, err
}

// partyOf is the party of a guardian for one child: herself alone when she is in none, because a pickup restriction names her.
func partyOf(ctx context.Context, db querier, today time.Time, student, user string, separate bool) (party, error) {
	all, err := parties(ctx, db, today, map[string]bool{student: separate})
	if err != nil {
		return party{}, err
	}
	for _, p := range all[student] {
		if p.has(user) {
			return p, nil
		}
	}
	return party{student: student, users: []string{user}}, nil
}

// answer is what a guardian told instead of a slot; the kinds are those of conference_answers.
type answer struct {
	series, user, kind, note string
	until                    *time.Time
}

const (
	answerOther = "OTHER"
	answerNone  = "NONE"
	answerAgain = "AGAIN"
)

func answers(ctx context.Context, db querier, series []string) ([]answer, error) {
	rows, err := db.Query(ctx, `SELECT series_id::text, user_id::text, kind, coalesce(note, ''), until FROM conference_answers WHERE series_id = ANY($1::uuid[]) ORDER BY answered_at DESC, user_id`, series)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (a answer, err error) {
		return a, r.Scan(&a.series, &a.user, &a.kind, &a.note, &a.until)
	})
}

// answerOf is the last answer of a party in a series, and the last day on which it chooses: the deadline, or a later one of its own.
func answerOf(all []answer, series string, p party, deadline time.Time) (a answer, until time.Time) {
	until = deadline
	for _, x := range all {
		if x.series != series || !p.has(x.user) {
			continue
		}
		if a.kind == "" {
			a = x
		}
		if x.until != nil && x.until.After(until) {
			until = *x.until
		}
	}
	return a, until
}

// forget removes what a party answered: it has a conference now, or answers anew.
func forget(ctx context.Context, tx pgx.Tx, roundID, student string, users []string) error {
	_, err := tx.Exec(ctx, `
		DELETE FROM conference_answers a USING conference_series c, conference_series_students x
		WHERE a.series_id = c.series_id AND x.series_id = c.series_id AND c.round_id = $1::uuid AND x.student_id = $2::uuid AND a.user_id = ANY($3::uuid[])`, roundID, student, users)
	return err
}

// again is the last day on which a family chooses when the school asks it once more: the deadline, or when it is over in two days, before the round.
func (g roundGroup) again(today time.Time) *time.Time {
	if !today.After(g.deadline) {
		return nil
	}
	until := today.AddDate(0, 0, 2)
	if last := g.day.AddDate(0, 0, -1); until.After(last) {
		until = last
	}
	if until.Before(today) {
		until = today
	}
	return &until
}

// insight is what somebody of the school may see and do in the rounds. It is asked at every call.
type insight struct {
	user     string
	office   bool
	coachees map[string]bool // as their coach or her deputy of today
	own      map[string]bool // the children about whom she reads as a guardian alone
	cares    []dates.Place   // where she works as the care, while the school lets the care of a level read its notes (REQ-CUST-COMM-028)
}

func (s *Service) insightOf(ctx context.Context, tx pgx.Tx, p session.Principal, now time.Time, students ...string) (insight, error) {
	x := insight{user: p.UserID, office: isOffice(p)}
	day, err := schoolDay(ctx, tx, dayOf(now))
	if err != nil {
		return x, err
	}
	if p.Roles.Has(authz.RoleTeacher) {
		rel, err := people.CoachRelationsAt(ctx, tx, day, dayOf(now), p.UserID, students...)
		if err != nil {
			return x, err
		}
		x.coachees = rel.Coachees
	}
	if onlyCare(p) {
		on, err := careReads(ctx, tx)
		if err != nil {
			return x, err
		}
		if on {
			if x.cares, err = dates.WorksAt(ctx, tx, p.UserID); err != nil {
				return x, err
			}
		}
	}
	x.own, err = people.OwnChildren(ctx, tx, dayOf(now), p.UserID)
	return x, err
}

// manages reports whether she sets the team, the exclusion and the slot of a child: her coach and the office, never for a child of her own.
func (x insight) manages(student string) bool {
	return !x.own[student] && (x.office || x.coachees[student])
}

// inside reports whether she reads the internal remark and why a child is not invited: whoever manages her and her team.
func (x insight) inside(c roundChild) bool {
	return x.manages(c.student) || !x.own[c.student] && c.has(x.user)
}

// place is a level at a site.
func (c roundChild) place() string { return c.level + "/" + c.site }

// care reports whether she reads the notes about a child as the care of the level.
func (x insight) care(c roundChild) bool {
	return !x.own[c.student] && slices.ContainsFunc(x.cares, func(p dates.Place) bool { return p.At(c.site, c.level) })
}

// places are the levels at a site whose whole list she reads: she is in a team there, coaches a child in it, or reads the notes of the level as its care.
func (x insight) places(children []roundChild) map[string]bool {
	out := map[string]bool{}
	for _, c := range children {
		if x.inside(c) || x.care(c) {
			out[c.place()] = true
		}
	}
	return out
}

// managed is the child of a round for whoever may manage her, with the round locked.
func (s *Service) managed(ctx context.Context, tx pgx.Tx, p session.Principal, now time.Time, roundID, student string) (round, roundChild, error) {
	r, c, x, err := s.roundChild(ctx, tx, p, now, roundID, student)
	if err == nil && !x.manages(student) {
		err = denied("student")
	}
	return r, c, err
}

func (s *Service) roundChild(ctx context.Context, tx pgx.Tx, p session.Principal, now time.Time, roundID, student string) (r round, c roundChild, x insight, err error) {
	if !isUUID(student) {
		return r, c, x, missing("student")
	}
	if r, err = holdRound(ctx, tx, roundID, 0); err != nil {
		return r, c, x, err
	}
	if x, err = s.insightOf(ctx, tx, p, now, student); err != nil {
		return r, c, x, err
	}
	list, err := roundChildren(ctx, tx, r.id, student)
	if err != nil {
		return r, c, x, err
	}
	if len(list) == 0 {
		// Whether a child is in the round is for the office and her coach to know.
		if x.manages(student) {
			return r, c, x, missing("student")
		}
		return r, c, x, denied("student")
	}
	return r, list[0], x, nil
}

// placed is a level at a site a child belongs to on a day.
type placed struct{ student, level, site string }

// syncChildren brings the children of a round up to date with who is enrolled on its days: each in the group that names her level and site most closely. A new
// child gets the team of her last conference, else her coach; in an open round she is not invited until somebody says so, because she has just come. A child
// who is not there any more leaves a round that is not open; in an open one followRound ends her conference once she has left the school. It returns who is new in a team.
func (s *Service) syncChildren(ctx context.Context, tx pgx.Tx, r round) error {
	want := map[string]string{}
	of := map[string]int{}
	for _, g := range r.groups {
		rows, err := tx.Query(ctx, `
			SELECT e.student_id::text, coalesce(student_level_id(e.student_id, $1::date, $1::date)::text, ''), coalesce(c.site_id, (SELECT site_id FROM sites ORDER BY site_id LIMIT 1))::text
			FROM student_enrollments e JOIN classes c USING (class_id) WHERE e.active_period @> $1::date`, iso(g.day))
		if err != nil {
			return err
		}
		list, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (x placed, err error) {
			var site *string
			err = r.Scan(&x.student, &x.level, &site)
			if site != nil {
				x.site = *site
			}
			return x, err
		})
		if err != nil {
			return err
		}
		close := 1 // how closely the group names the child
		if g.level != "" {
			close++
		}
		if g.site != "" {
			close += 2
		}
		for _, x := range list {
			if (g.level == "" || g.level == x.level) && (g.site == "" || g.site == x.site) && close > of[x.student] {
				want[x.student], of[x.student] = g.id, close
			}
		}
	}
	students, groups := keys(want), make([]string, len(want))
	for i, id := range students {
		groups[i] = want[id]
	}
	if !r.open {
		if _, err := tx.Exec(ctx, `DELETE FROM conference_round_students WHERE round_id = $1::uuid AND NOT (student_id = ANY($2::uuid[]))`, r.id, students); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `
			UPDATE conference_round_students x SET group_id = w.g FROM unnest($2::uuid[], $3::uuid[]) w(s, g) WHERE x.round_id = $1::uuid AND x.student_id = w.s AND x.group_id <> w.g`,
			r.id, students, groups); err != nil {
			return err
		}
	}
	fresh, err := column(ctx, tx, `
		INSERT INTO conference_round_students (round_id, student_id, group_id, excluded) SELECT $1::uuid, w.s, w.g, $4 FROM unnest($2::uuid[], $3::uuid[]) w(s, g)
		ON CONFLICT DO NOTHING RETURNING student_id::text`, r.id, students, groups, r.open)
	if err != nil || len(fresh) == 0 {
		return err
	}
	return proposeTeams(ctx, tx, r, fresh)
}

// proposeTeams sets the teams of children who are new in a round: her coach, then who else was in the team of her last conference and still works here.
func proposeTeams(ctx context.Context, tx pgx.Tx, r round, students []string) error {
	coaches, err := people.CoachesOf(ctx, tx, r.first())
	if err != nil {
		return err
	}
	rows, err := tx.Query(ctx, `
		SELECT DISTINCT ON (t.student_id, t.user_id) t.student_id::text, t.user_id::text, t.position FROM conference_round_team t JOIN users u USING (user_id)
		WHERE t.student_id = ANY($1::uuid[]) AND u.status <> 'LOCKED'
		  AND t.round_id = (SELECT x.round_id FROM conference_round_students x JOIN conference_round_groups g USING (group_id)
		                    WHERE x.student_id = t.student_id AND x.round_id <> $2::uuid ORDER BY g.day DESC, x.round_id DESC LIMIT 1)`, students, r.id)
	if err != nil {
		return err
	}
	type earlier struct {
		student, user string
		position      int
	}
	last, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (x earlier, err error) { return x, r.Scan(&x.student, &x.user, &x.position) })
	if err != nil {
		return err
	}
	slices.SortStableFunc(last, func(a, b earlier) int { return a.position - b.position })
	var ids, users []string
	var at []int32
	for _, student := range students {
		team := []string{}
		for _, x := range last {
			if x.student == student {
				team = append(team, x.user)
			}
		}
		if c := coaches[student]; c != "" && !slices.Contains(team, c) {
			team = append([]string{c}, team...)
		}
		for i, u := range team {
			ids, users, at = append(ids, student), append(users, u), append(at, int32(i))
		}
	}
	_, err = tx.Exec(ctx, `
		INSERT INTO conference_round_team (round_id, student_id, user_id, position) SELECT $1::uuid, w.* FROM unnest($2::uuid[], $3::uuid[], $4::smallint[]) w(s, u, p)`, r.id, ids, users, at)
	return err
}

// at is a time of day on a day in Zurich.
func at(day time.Time, hour string) time.Time {
	t, _ := time.Parse("15:04", hour)
	return time.Date(day.Year(), day.Month(), day.Day(), t.Hour(), t.Minute(), 0, 0, clock.Zurich)
}

// invite gives a child her series of slots in an open round.
func invite(ctx context.Context, tx pgx.Tx, now time.Time, actor string, r round, g roundGroup, c roundChild) error {
	var id string
	if err := tx.QueryRow(ctx, `
		INSERT INTO conference_series (teacher_user_id, audience_kind, audience_name, day, minutes, separate_parents, created_by, created_at, audience_ids, round_id, group_id)
		VALUES ($1::uuid, 'GROUP', $2, $3::date, $4, $5, NULLIF($6, '')::uuid, $7, ARRAY[$8::uuid], $9::uuid, $10::uuid) RETURNING series_id::text`,
		c.team[0].user, r.name, iso(g.day), g.minutes, c.separate, actor, now, c.student, r.id, g.id).Scan(&id); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `INSERT INTO conference_series_students (series_id, student_id) VALUES ($1::uuid, $2::uuid)`, id, c.student); err != nil {
		return err
	}
	return fillSlots(ctx, tx, g, id)
}

// fillSlots gives the series of a group the slots of its times that they do not have.
func fillSlots(ctx context.Context, tx pgx.Tx, g roundGroup, series ...string) error {
	from, to := make([]time.Time, len(g.starts)), make([]time.Time, len(g.starts))
	for i, start := range g.starts {
		from[i] = at(g.day, start)
		to[i] = from[i].Add(time.Duration(g.minutes) * time.Minute)
	}
	_, err := tx.Exec(ctx, `
		INSERT INTO conference_slots (series_id, teacher_user_id, period)
		SELECT c.series_id, c.teacher_user_id, tstzrange(w.f, w.t) FROM conference_series c CROSS JOIN unnest($2::timestamptz[], $3::timestamptz[]) w(f, t)
		WHERE c.series_id = ANY($1::uuid[]) AND NOT EXISTS (SELECT 1 FROM conference_slots s WHERE s.series_id = c.series_id AND NOT s.removed AND s.period && tstzrange(w.f, w.t))
		ORDER BY c.series_id, w.f`, series, from, to)
	return err
}

// roundLive tells the open pages of a round: the families in it, whose free times change with every booking, the teams and the office.
func roundLive(ctx context.Context, tx pgx.Tx, now time.Time, id string) error {
	students, err := column(ctx, tx, `SELECT DISTINCT x.student_id::text FROM conference_series c JOIN conference_series_students x USING (series_id) WHERE c.round_id = $1::uuid`, id)
	if err != nil {
		return err
	}
	families, err := column(ctx, tx, `SELECT DISTINCT g.user_id::text FROM student_guardians sg JOIN guardians g USING (guardian_id) WHERE sg.student_id = ANY($1::uuid[]) AND sg.valid_period @> $2::date`,
		students, iso(dayOf(now)))
	if err != nil {
		return err
	}
	if err := announce(ctx, tx, now, id, &commv1.ConferencesChanged{SeriesId: id}, families); err != nil {
		return err
	}
	staff, err := column(ctx, tx, `
		SELECT user_id::text FROM conference_round_team WHERE round_id = $1::uuid
		UNION SELECT coalesce(e.coach_user_id, k.class_teacher_user_id)::text FROM conference_round_students x JOIN student_enrollments e USING (student_id) JOIN classes k USING (class_id)
		WHERE x.round_id = $1::uuid AND e.active_period @> $2::date AND coalesce(e.coach_user_id, k.class_teacher_user_id) IS NOT NULL`, id, iso(dayOf(now)))
	if err != nil {
		return err
	}
	return announce(ctx, tx, now, id, &commv1.ConferenceRoundChanged{RoundId: id}, staff, scopeOffice)
}
