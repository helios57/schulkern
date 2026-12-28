// Package chores serves schulkern.core.v1.ChoreService, the chore lists (*Ämtli*; REQ-CUST-OPS-019, -040 to -044). Each level of the school says whose list it is
// (a class or the level at a site), for how long a chore is given (school weeks, an epoch, a day), how it is checked and whether the guardians see it; the
// defaults are the list of a class by the week. What is stored is only what somebody has said; who is there, what is free, what is counted and what a skipped
// chore brings is worked out at every read (plan.go).
//
// Weeks are their Mondays; "today" is the injected clock in Zurich.
package chores

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"strconv"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/proto"

	"github.com/helios57/schulkern/backend/internal/core/audit"
	"github.com/helios57/schulkern/backend/internal/core/command"
	"github.com/helios57/schulkern/backend/internal/core/duty"
	"github.com/helios57/schulkern/backend/internal/core/events"
	"github.com/helios57/schulkern/backend/internal/core/halfdays"
	"github.com/helios57/schulkern/backend/internal/core/notify"
	"github.com/helios57/schulkern/backend/internal/core/onsite"
	"github.com/helios57/schulkern/backend/internal/core/people"
	"github.com/helios57/schulkern/backend/internal/core/presence"
	"github.com/helios57/schulkern/backend/internal/core/session"
	"github.com/helios57/schulkern/backend/internal/core/settings"
	commonv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/common/v1"
	corev1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/core/v1"
)

// EventType is the type of the live event of a change (payload ChoresChanged).
var EventType = string((&corev1.ChoresChanged{}).ProtoReflect().Descriptor().FullName())

// The limits of a chore (DATA-MODEL, chores) and of the printouts.
const (
	MaxName   = 60
	MaxNote   = 200
	MaxReason = 200
	MaxSeats  = 30
	MaxWeeks  = 6
	MaxNotes  = 3
)

// Service implements ChoreService.
type Service struct {
	corev1.UnimplementedChoreServiceServer
	run      command.Runner
	terms    *halfdays.Hooks
	presence *presence.Hooks
	onsite   *onsite.Hooks
	duty     *duty.Hooks
}

// Monday is the Monday of the week of a day.
func Monday(d time.Time) time.Time {
	return d.AddDate(0, 0, -((int(d.Weekday()) + 6) % 7))
}

// Week is the ISO week number of a day.
func Week(d time.Time) int {
	_, w := d.ISOWeek()
	return w
}

// week reads a week's Monday; ok is false for anything else.
func week(d *commonv1.LocalDate) (time.Time, bool) {
	t, ok := command.Day(d)
	return t, ok && t.Weekday() == time.Monday
}

func date(t time.Time) *commonv1.LocalDate { return command.WireDay(t) }

// settingsParts are the parts of the day of a chore: bit 0 morning, 1 midday, 2 afternoon.
type settingsParts int16

func (p settingsParts) has(x settings.Part) bool { return p&(1<<(x-1)) != 0 }

var wireParts = map[settings.Part]corev1.DayPart{settings.Morning: corev1.DayPart_DAY_PART_MORNING, settings.Midday: corev1.DayPart_DAY_PART_MIDDAY,
	settings.Afternoon: corev1.DayPart_DAY_PART_AFTERNOON}

// chore is a chore of a list.
type chore struct {
	id, name, note  string
	archived        bool
	version         int64
	weekdays        command.Weekdays
	parts           settingsParts
	seats           int32
	standsIn, extra bool
	// since is the first day whose skipped chores bring this one as the extra one; nil from the beginning.
	since *time.Time
}

const choreColumns = `ch.chore_id::text, ch.name, ch.note, ch.archived_at IS NOT NULL, ch.row_version, ch.weekdays, ch.parts, ch.seats, ch.stands_in, ch.extra, ch.extra_since`

func (c *chore) fields() []any {
	return []any{&c.id, &c.name, &c.note, &c.archived, &c.version, &c.weekdays, &c.parts, &c.seats, &c.standsIn, &c.extra, &c.since}
}

// on reports whether the chore is held on the weekday of a day.
func (c chore) on(day time.Time) bool { return c.weekdays.Has(int(day.Weekday())) }

func (c chore) wire() *corev1.Chore {
	out := &corev1.Chore{Id: c.id, Name: c.name, Note: c.note, Archived: c.archived, Weekdays: c.weekdays.List(), Seats: c.seats, StandsIn: c.standsIn, Extra: c.extra, Version: c.version}
	for _, p := range settings.DayParts {
		if c.parts.has(p) {
			out.Parts = append(out.Parts, wireParts[p])
		}
	}
	return out
}

// readChores reads the chores of a list by name, also those that were removed.
func readChores(ctx context.Context, db command.Querier, g group) ([]chore, error) {
	rows, err := db.Query(ctx, `SELECT `+choreColumns+` FROM chores ch WHERE `+where+` ORDER BY ch.name COLLATE "und-x-icu", ch.chore_id`, g.args()...)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (chore, error) {
		var c chore
		return c, r.Scan(c.fields()...)
	})
}

// cleaned reads what somebody typed into the form of a chore.
func cleaned(in *corev1.Chore) (c chore, err error) {
	if c.name, err = command.Name("name", in.GetName(), MaxName); err != nil {
		return c, err
	}
	if c.note, err = command.Text("note", in.GetNote(), MaxNote); err != nil {
		return c, err
	}
	var ok bool
	if c.weekdays, ok = command.ParseWeekdays(in.GetWeekdays()); !ok {
		return c, command.Invalid("weekdays")
	}
	if c.weekdays == 0 {
		c.weekdays = 31
	}
	for _, x := range in.GetParts() {
		found := false
		for p, w := range wireParts {
			if w == x {
				c.parts |= 1 << (p - 1)
				found = true
			}
		}
		if !found {
			return c, command.Invalid("parts")
		}
	}
	if c.seats = in.GetSeats(); c.seats < 0 || c.seats > MaxSeats {
		return c, command.Invalid("seats")
	}
	if c.standsIn, c.extra = in.GetStandsIn(), in.GetExtra(); c.standsIn && c.extra {
		return c, command.Invalid("extra")
	}
	return c, nil
}

// changed writes the live event of a change: to the office, to whoever keeps the list (the class teacher; the team of a level reads it again whoever
// she is, for the event says only which level it is) and to the given accounts. It says nothing about what changed.
func changed(ctx context.Context, tx pgx.Tx, now time.Time, g group, entityID string, version int64, userIDs ...string) error {
	scopes := []string{events.ScopeOffice}
	if g.classID == "" {
		scopes = append(scopes, events.ScopeTeachers, events.ScopeCare)
	}
	for _, id := range append(slices.Clone(userIDs), g.teacher) {
		if id != "" && !slices.Contains(scopes, events.UserScope(id)) {
			scopes = append(scopes, events.UserScope(id))
		}
	}
	return publish(ctx, tx, now, g, entityID, version, scopes...)
}

func publish(ctx context.Context, tx pgx.Tx, now time.Time, g group, entityID string, version int64, scopes ...string) error {
	payload, err := proto.Marshal(&corev1.ChoresChanged{ClassId: g.classID, LevelId: g.level})
	if err != nil {
		return err
	}
	return events.Append(ctx, tx, now, events.New{Scopes: scopes, Type: EventType, EntityID: entityID, RowVersion: version, Payload: payload})
}

// duplicate is the answer to a name that the list has already.
func duplicate(err error) error {
	var pg *pgconn.PgError
	if errors.As(err, &pg) && pg.Code == "23505" {
		return status.Error(codes.AlreadyExists, "name")
	}
	return err
}

// onlyExtra takes the mark of the extra chore from the one that had it: a list has one.
func onlyExtra(ctx context.Context, tx pgx.Tx, g group, c chore) error {
	if !c.extra {
		return nil
	}
	_, err := tx.Exec(ctx, `UPDATE chores ch SET extra = false, extra_since = NULL, row_version = row_version + 1 WHERE ch.extra AND ch.archived_at IS NULL AND ch.chore_id IS DISTINCT FROM NULLIF($5, '')::uuid AND `+where, g.args(c.id)...)
	return err
}

// AddChore adds a chore to a list.
func (s *Service) AddChore(ctx context.Context, req *corev1.AddChoreRequest) (*corev1.AddChoreResponse, error) {
	p, err := command.Principal(ctx)
	if err != nil {
		return nil, err
	}
	c, err := cleaned(&corev1.Chore{Name: req.GetName(), Note: req.GetNote(), Weekdays: req.GetWeekdays(), Parts: req.GetParts(), Seats: req.GetSeats(),
		StandsIn: req.GetStandsIn(), Extra: req.GetExtra()})
	if err != nil {
		return nil, err
	}
	out := &corev1.AddChoreResponse{}
	return out, s.run.Change(ctx, p, req.GetIdempotencyKey(), "AddChore", out, func(tx pgx.Tx, now time.Time) error {
		g, err := s.open(ctx, tx, now, p, asked{req.GetClassId(), req.GetSiteId(), req.GetLevelId()}, true)
		if err != nil {
			return err
		}
		if err := onlyExtra(ctx, tx, g, c); err != nil {
			return err
		}
		c.version = 1
		if err := tx.QueryRow(ctx, `
			INSERT INTO chores (class_id, academic_year_id, level_id, site_id, name, note, weekdays, parts, seats, stands_in, extra, extra_since, created_by, created_at)
			VALUES (NULLIF($1, '')::uuid, NULLIF($2, '')::uuid, NULLIF($3, '')::uuid, NULLIF($4, '')::uuid, $5, $6, $7, $8, $9, $10, $11, CASE WHEN $11 THEN $12::date END, $13::uuid, $14)
			RETURNING chore_id::text`, g.args(c.name, c.note, c.weekdays, c.parts, c.seats, c.standsIn, c.extra, command.Today(now), p.UserID, now)...).Scan(&c.id); err != nil {
			return duplicate(err)
		}
		out.Chore = c.wire()
		return changed(ctx, tx, now, g, c.id, 1)
	})
}

// loadChore reads a chore for a change, with its list, and checks the caller's right.
func (s *Service) loadChore(ctx context.Context, tx pgx.Tx, now time.Time, p session.Principal, choreID string) (chore, group, error) {
	var c chore
	if !command.IsUUID(choreID) {
		return c, group{}, command.Invalid("chore_id")
	}
	var a asked
	err := tx.QueryRow(ctx, `
		SELECT `+choreColumns+`, coalesce(ch.class_id::text, ''), coalesce(ch.site_id::text, ''), coalesce(ch.level_id::text, '')
		FROM chores ch WHERE ch.chore_id = $1::uuid FOR UPDATE`, choreID).Scan(append(c.fields(), &a.class, &a.site, &a.level)...)
	if errors.Is(err, pgx.ErrNoRows) {
		return c, group{}, command.Missing("chore")
	}
	if err != nil {
		return c, group{}, err
	}
	g, err := s.open(ctx, tx, now, p, a, true)
	return c, g, err
}

// ChangeChore changes a chore.
func (s *Service) ChangeChore(ctx context.Context, req *corev1.ChangeChoreRequest) (*corev1.ChangeChoreResponse, error) {
	p, err := command.Principal(ctx)
	if err != nil {
		return nil, err
	}
	in, err := cleaned(req.GetChore())
	if err != nil {
		return nil, err
	}
	out := &corev1.ChangeChoreResponse{}
	return out, s.run.Change(ctx, p, req.GetIdempotencyKey(), "ChangeChore", out, func(tx pgx.Tx, now time.Time) error {
		c, g, err := s.loadChore(ctx, tx, now, p, req.GetChore().GetId())
		if err != nil {
			return err
		}
		if c.archived {
			return command.Refused("archived")
		}
		if c.version != req.GetChore().GetVersion() {
			return command.Stale()
		}
		in.id, in.version = c.id, c.version+1
		if err := onlyExtra(ctx, tx, g, in); err != nil {
			return err
		}
		today := command.Today(now)
		if in.since = c.since; !in.extra {
			in.since = nil
		} else if !c.extra {
			in.since = &today
		}
		if _, err := tx.Exec(ctx, `
			UPDATE chores SET name = $2, note = $3, weekdays = $4, parts = $5, seats = $6, stands_in = $7, extra = $8, extra_since = $9, row_version = $10 WHERE chore_id = $1::uuid`,
			in.id, in.name, in.note, in.weekdays, in.parts, in.seats, in.standsIn, in.extra, in.since, in.version); err != nil {
			return duplicate(err)
		}
		// What is over keeps the parts of the day it had, for they decide whether it counted.
		if in.parts != c.parts {
			if _, err := tx.Exec(ctx, `UPDATE chore_assignments SET parts = $2 WHERE chore_id = $1::uuid AND day < $3::date AND parts IS NULL`, c.id, c.parts, today); err != nil {
				return err
			}
		}
		out.Chore = in.wire()
		return changed(ctx, tx, now, g, in.id, in.version)
	})
}

// RemoveChore takes a chore off the list. Who has it in an epoch that is not over, or on a day from today on that nobody has marked, has it no more; when
// anything is left of it, it is archived, and deleted otherwise.
func (s *Service) RemoveChore(ctx context.Context, req *corev1.RemoveChoreRequest) (*corev1.RemoveChoreResponse, error) {
	p, err := command.Principal(ctx)
	if err != nil {
		return nil, err
	}
	out := &corev1.RemoveChoreResponse{}
	return out, s.run.Change(ctx, p, req.GetIdempotencyKey(), "RemoveChore", out, func(tx pgx.Tx, now time.Time) error {
		c, g, err := s.loadChore(ctx, tx, now, p, req.GetChoreId())
		if err != nil {
			return err
		}
		if c.archived {
			out.Archived = true
			return nil
		}
		terms, err := s.epochs(ctx, tx, g)
		if err != nil {
			return err
		}
		today := command.Today(now)
		open := []string{}
		for _, t := range terms {
			if !t.Last.Before(today) {
				open = append(open, t.ID)
			}
		}
		list, err := readAssignments(ctx, tx, `a.chore_id = $1::uuid AND (a.term_id = ANY($2::uuid[]) OR a.day >= $3::date AND a.skipped IS NULL)`, c.id, open, today)
		if err != nil {
			return err
		}
		var told []string
		for _, a := range list {
			users, err := s.takeOff(ctx, tx, now, p, g, a)
			if err != nil {
				return err
			}
			told = append(told, users...)
		}
		if err := tx.QueryRow(ctx, `
			SELECT EXISTS (SELECT 1 FROM chore_assignments a LEFT JOIN chore_checks k USING (assignment_id)
			               WHERE a.chore_id = $1::uuid AND (a.first_week IS NULL OR k.assignment_id IS NOT NULL))`, c.id).Scan(&out.Archived); err != nil {
			return err
		}
		// Whether it was deleted would tell whoever a pickup restriction names that only the child kept from her had it: for her it is always kept.
		out.Archived = out.Archived || len(people.KeptBack(ctx)) > 0
		if out.Archived {
			_, err = tx.Exec(ctx, `UPDATE chores SET archived_at = $2, extra = false, extra_since = NULL, row_version = row_version + 1 WHERE chore_id = $1::uuid`, c.id, now)
		} else {
			_, err = tx.Exec(ctx, `DELETE FROM chores WHERE chore_id = $1::uuid`, c.id)
		}
		if err != nil {
			return err
		}
		return changed(ctx, tx, now, g, c.id, c.version+1, told...)
	})
}

// ListChoreRules returns the rules of every level.
func (s *Service) ListChoreRules(ctx context.Context, _ *corev1.ListChoreRulesRequest) (*corev1.ListChoreRulesResponse, error) {
	out := &corev1.ListChoreRulesResponse{Epochs: s.terms.HasTerms()}
	return out, s.run.Read(ctx, "reading the rules", func(tx pgx.Tx, _ time.Time) (err error) {
		_, out.Rules, err = readRules(ctx, tx)
		return err
	})
}

// SaveChoreRules saves the rules of a level.
func (s *Service) SaveChoreRules(ctx context.Context, req *corev1.SaveChoreRulesRequest) (*corev1.SaveChoreRulesResponse, error) {
	p, err := command.Principal(ctx)
	if err != nil {
		return nil, err
	}
	in := req.GetRules()
	level := command.Canonical(in.GetLevelId())
	fits := in.GetChecking() == never || (in.GetChecking() == weekly) == (in.GetPeriod() == weeks) && (in.GetChecking() == daily) == (in.GetPeriod() == oneDay)
	switch {
	case level == "":
		return nil, command.Invalid("level_id")
	case nameOf(periods, in.GetPeriod()) == "":
		return nil, command.Invalid("period")
	case nameOf(checkings, in.GetChecking()) == "" || !fits:
		return nil, command.Invalid("checking")
	case in.GetAgain() && in.GetChecking() != daily:
		return nil, command.Invalid("again")
	case in.GetPeriod() == epoch && !s.terms.HasTerms():
		return nil, command.Refused("no_epochs")
	}
	out := &corev1.SaveChoreRulesResponse{}
	return out, s.run.Change(ctx, p, req.GetIdempotencyKey(), "SaveChoreRules", out, func(tx pgx.Tx, now time.Time) error {
		// One change of a level after the other: a level without a row has nothing to lock but itself.
		var id string
		err := tx.QueryRow(ctx, `SELECT level_id::text FROM school_levels WHERE level_id = $1::uuid FOR UPDATE`, level).Scan(&id)
		if errors.Is(err, pgx.ErrNoRows) {
			return command.Missing("level")
		}
		if err != nil {
			return err
		}
		set, _, err := readRules(ctx, tx)
		if err != nil {
			return err
		}
		was := set.of(level)
		if was.Version != in.GetVersion() {
			return command.Stale()
		}
		out.Rules = &corev1.ChoreRules{LevelId: level, LevelName: was.LevelName, ByLevel: in.GetByLevel(), Period: in.GetPeriod(), Checking: in.GetChecking(),
			Parents: in.GetParents(), Again: in.GetAgain(), Version: was.Version + 1}
		since := was.since
		if today := command.Today(now); in.GetAgain() && !was.Again {
			since = &today
		}
		if _, err := tx.Exec(ctx, `
			INSERT INTO chore_rules (level_id, by_level, period, checking, parents, again, row_version, again_since) VALUES ($1::uuid, $2, $3, $4, $5, $6, $7, $8)
			ON CONFLICT (level_id) DO UPDATE SET by_level = EXCLUDED.by_level, period = EXCLUDED.period, checking = EXCLUDED.checking, parents = EXCLUDED.parents,
			    again = EXCLUDED.again, again_since = EXCLUDED.again_since, row_version = EXCLUDED.row_version`,
			level, in.GetByLevel(), nameOf(periods, in.GetPeriod()), nameOf(checkings, in.GetChecking()), in.GetParents(), in.GetAgain(), out.Rules.Version, since); err != nil {
			return err
		}
		if err := audit.Append(ctx, tx, now, audit.Entry{ActorUserID: p.UserID, ActorRoles: p.Roles, Action: audit.SettingsChanged, SubjectKind: audit.KindSchool,
			SubjectID: audit.SchoolID, Field: "chores", Before: inWords(was.ChoreRules), After: inWords(out.Rules)}); err != nil {
			return err
		}
		// It reaches every open page, those of the parents too: it says which level has other rules, and nothing about anybody.
		return publish(ctx, tx, now, group{level: level}, level, out.Rules.Version, events.ScopeSchool)
	})
}

// inWords are the rules of a level for the audit trail.
func inWords(r *corev1.ChoreRules) string {
	b, err := json.Marshal(struct {
		Level    string `json:"level"`
		ByLevel  bool   `json:"by_level"`
		Period   string `json:"period"`
		Checking string `json:"checking"`
		Parents  bool   `json:"parents"`
		Again    bool   `json:"again"`
	}{r.LevelName, r.ByLevel, nameOf(periods, r.Period), nameOf(checkings, r.Checking), r.Parents, r.Again})
	if err != nil {
		return ""
	}
	return string(b)
}

// audience are the accounts a change about a child's chore reaches: her own, and, where the level says so, those of the guardians who are told about her
// (guardian_is_told). told are those of the guardians. What is given for a day tells where she is then, so it reaches nobody whom a pickup restriction names.
func audience(ctx context.Context, db command.Querier, g group, a assignment, today time.Time) (all, told []string, err error) {
	rows, err := db.Query(ctx, `
		SELECT user_id::text, true FROM students WHERE student_id = $1::uuid AND user_id IS NOT NULL
		UNION
		SELECT g.user_id::text, false FROM student_guardians sg JOIN guardians g USING (guardian_id)
		WHERE $3 AND sg.student_id = $1::uuid AND g.user_id IS NOT NULL AND sg.valid_period @> $2::date AND guardian_is_told(sg.info_only, sg.informed, sg.custody, sg.academic_view)
		  AND ($4::date IS NULL OR NOT pickup_restricted(sg.student_id, g.user_id, daterange($2::date, NULL)))
		ORDER BY 1`, a.student, command.ISO(today), g.of(a.student).Parents, a.day)
	if err != nil {
		return nil, nil, err
	}
	var user string
	var own bool
	_, err = pgx.ForEachRow(rows, []any{&user, &own}, func() error {
		all = append(all, user)
		if !own || a.day == nil {
			told = append(told, user)
		}
		return nil
	})
	return all, told, err
}

// assignment is one as the commands need it.
type assignment struct {
	id, chore, name, student string
	// was is the chore whose place it takes.
	was              string
	first, last, day *time.Time
	term             *string
	skipped          *bool
	version          int64
}

func readAssignments(ctx context.Context, tx pgx.Tx, cond string, args ...any) ([]assignment, error) {
	rows, err := tx.Query(ctx, `
		SELECT a.assignment_id::text, coalesce(a.chore_id::text, ''), coalesce((SELECT name FROM chores c WHERE c.chore_id = a.chore_id), ''), a.student_id::text,
		       a.first_week, a.last_week, a.day, a.term_id::text, a.skipped, a.row_version
		FROM chore_assignments a WHERE `+cond+` ORDER BY a.assignment_id FOR UPDATE OF a`, args...)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (assignment, error) {
		var a assignment
		return a, r.Scan(&a.id, &a.chore, &a.name, &a.student, &a.first, &a.last, &a.day, &a.term, &a.skipped, &a.version)
	})
}

// when says in the parameters of a notice for how long: the weeks, the number of the epoch or the day.
func (s *Service) when(ctx context.Context, tx pgx.Tx, g group, a assignment) (notify.Params, error) {
	out := notify.Params{After: a.name, From: a.was}
	switch {
	case a.first != nil:
		out.Before = strconv.Itoa(Week(*a.first)) + "-" + strconv.Itoa(Week(*a.last))
	case a.day != nil:
		out.Subject, out.Before = notify.ChoreDay, command.ISO(*a.day)
	default:
		terms, err := s.epochs(ctx, tx, g)
		if err != nil {
			return out, err
		}
		out.Subject = notify.ChoreEpoch
		for _, t := range terms {
			if t.ID == *a.term {
				out.Before = strconv.Itoa(t.Number)
			}
		}
	}
	return out, nil
}

// tell writes the notices of a change about a child's chore, to her guardians, herself and the class teacher, never to whoever did it; it answers whose
// pages read it again. Whoever stands in for a day in a list by the epoch is told nothing: that is live only (PROFILES §3).
func (s *Service) tell(ctx context.Context, tx pgx.Tx, now time.Time, p session.Principal, g group, a assignment, kind string) ([]string, error) {
	all, told, err := audience(ctx, tx, g, a, command.Today(now))
	if err != nil || a.day != nil && g.rules.Period == epoch {
		return all, err
	}
	params, err := s.when(ctx, tx, g, a)
	if err != nil {
		return nil, err
	}
	if a.day == nil {
		told = append(told, g.teacher)
	}
	batch := notify.NewBatch(p.UserID, now)
	if _, err := batch.Add(ctx, tx, notify.Notice{Kind: kind, SubjectKind: notify.SubjectStudent, SubjectID: a.student, Params: params}, told...); err != nil {
		return nil, err
	}
	return all, batch.Close(ctx, tx)
}

// takeOff deletes an assignment and tells whoever was told of it.
func (s *Service) takeOff(ctx context.Context, tx pgx.Tx, now time.Time, p session.Principal, g group, a assignment) ([]string, error) {
	if _, err := tx.Exec(ctx, `DELETE FROM chore_assignments WHERE assignment_id = $1::uuid`, a.id); err != nil {
		return nil, err
	}
	if a.chore == "" {
		return nil, nil
	}
	return s.tell(ctx, tx, now, p, g, a, notify.KindChoreRemoved)
}

// schoolWeeks are the Mondays of the weeks with a school day from first to last: a week of holidays is no chore week.
func schoolWeeks(ctx context.Context, db command.Querier, first, last time.Time) ([]time.Time, error) {
	days, err := presence.SchoolDays(ctx, db, first, last)
	if err != nil {
		return nil, err
	}
	for i, d := range days {
		days[i] = Monday(d)
	}
	return slices.CompactFunc(days, time.Time.Equal), nil
}

// AssignChore gives a student a chore for weeks, an epoch or a day.
func (s *Service) AssignChore(ctx context.Context, req *corev1.AssignChoreRequest) (*corev1.AssignChoreResponse, error) {
	p, err := command.Principal(ctx)
	if err != nil {
		return nil, err
	}
	student := command.Canonical(req.GetStudentId())
	if student == "" {
		return nil, command.Invalid("student_id")
	}
	reason, err := command.Text("override_reason", req.GetOverrideReason(), MaxReason)
	if err != nil {
		return nil, err
	}
	out := &corev1.AssignChoreResponse{}
	return out, s.run.Change(ctx, p, req.GetIdempotencyKey(), "AssignChore", out, func(tx pgx.Tx, now time.Time) error {
		var c chore
		var g group
		var err error
		if req.GetChoreId() == "" && req.GetTermId() != "" {
			g, err = s.open(ctx, tx, now, p, asked{req.GetClassId(), req.GetSiteId(), req.GetLevelId()}, true)
		} else {
			c, g, err = s.loadChore(ctx, tx, now, p, req.GetChoreId())
		}
		if err != nil {
			return err
		}
		if c.archived {
			return command.Refused("archived")
		}
		a := assignment{chore: c.id, name: c.name, student: student, version: 1}
		var before func() error
		switch {
		case req.GetTermId() != "":
			before, err = s.forEpoch(ctx, tx, now, g, req, &a)
		case req.GetDay() != nil:
			before, err = s.forDay(ctx, tx, now, g, req, &a)
		default:
			before, err = s.forWeeks(ctx, tx, now, p, g, req, reason, &a, out)
		}
		if err != nil {
			return err
		}
		if !g.member(student) {
			return command.Refused("not_in_class")
		}
		if err := g.decides(student); err != nil {
			return err
		}
		err = before()
		if out.AssignmentId = a.id; err != nil {
			return err
		}
		var users []string
		if a.chore != "" {
			if users, err = s.tell(ctx, tx, now, p, g, a, notify.KindChoreAssigned); err != nil {
				return err
			}
		}
		return changed(ctx, tx, now, g, a.id, a.version, users...)
	})
}

// forWeeks assigns for whole school weeks: inside the school year, with at least one that has a school day, and with a reason when she has the chore in one of
// them already.
func (s *Service) forWeeks(ctx context.Context, tx pgx.Tx, now time.Time, p session.Principal, g group, req *corev1.AssignChoreRequest, reason string, a *assignment, out *corev1.AssignChoreResponse) (func() error, error) {
	first, ok1 := week(req.GetFirstWeek())
	last, ok2 := week(req.GetLastWeek())
	if !ok1 || !ok2 || last.Before(first) || first.Before(Monday(g.from)) || !last.Before(g.to) {
		return nil, command.Invalid("weeks")
	}
	if g.rules.Period != weeks {
		return nil, command.Refused("period")
	}
	open, err := schoolWeeks(ctx, tx, first, last.AddDate(0, 0, 4))
	if err != nil {
		return nil, err
	}
	if len(open) == 0 {
		return nil, command.Refused("holiday_weeks")
	}
	a.first, a.last = &first, &last
	return func() error {
		var overlap bool
		if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM chore_assignments WHERE chore_id = $1::uuid AND student_id = $2::uuid AND first_week <= $4::date AND last_week >= $3::date)`,
			a.chore, a.student, first, last).Scan(&overlap); err != nil {
			return err
		}
		by := ""
		switch {
		case !overlap:
			reason = ""
		case reason == "":
			out.Overlap = true
			return command.ErrNothing
		default:
			by = p.UserID
			if err := audit.Append(ctx, tx, now, audit.Entry{ActorUserID: p.UserID, ActorRoles: p.Roles, Action: audit.ChoreOverlap, SubjectKind: audit.KindStudent, SubjectID: a.student,
				Field: "chore", After: a.name + "|" + command.ISO(first) + "|" + command.ISO(last), Reason: reason, Override: true}); err != nil {
				return err
			}
		}
		return tx.QueryRow(ctx, `
			INSERT INTO chore_assignments (chore_id, student_id, first_week, last_week, override_reason, override_by, created_by, created_at)
			VALUES ($1::uuid, $2::uuid, $3, $4, NULLIF($5, ''), NULLIF($6, '')::uuid, $7::uuid, $8) RETURNING assignment_id::text`,
			a.chore, a.student, first, last, reason, by, p.UserID, now).Scan(&a.id)
	}, nil
}

// forEpoch says what a child has in an epoch that is not over: a chore, or none. It takes the place of what she had in it, and whoever was told of that is told.
func (s *Service) forEpoch(ctx context.Context, tx pgx.Tx, now time.Time, g group, req *corev1.AssignChoreRequest, a *assignment) (func() error, error) {
	id := command.Canonical(req.GetTermId())
	if g.rules.Period != epoch {
		return nil, command.Refused("period")
	}
	terms, err := s.epochs(ctx, tx, g)
	if err != nil {
		return nil, err
	}
	i := slices.IndexFunc(terms, func(t halfdays.Epoch) bool { return t.ID == id })
	if i < 0 {
		return nil, command.Invalid("term_id")
	}
	if terms[i].Last.Before(command.Today(now)) {
		return nil, command.Refused("term_over")
	}
	p, err := command.Principal(ctx)
	if err != nil {
		return nil, err
	}
	a.term = &id
	return func() error {
		// Two people who say something about the same child come one after the other.
		if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtext('chores:' || $1))`, a.student); err != nil {
			return err
		}
		list, err := readAssignments(ctx, tx, `a.student_id = $1::uuid AND a.term_id = $2::uuid`, a.student, id)
		if err != nil {
			return err
		}
		for _, x := range list {
			if x.chore == a.chore {
				a.id = x.id
				a.version = x.version
				return command.ErrNothing
			}
			if a.was = x.name; a.chore != "" {
				_, err = tx.Exec(ctx, `DELETE FROM chore_assignments WHERE assignment_id = $1::uuid`, x.id)
			} else {
				_, err = s.takeOff(ctx, tx, now, p, g, x)
			}
			if err != nil {
				return err
			}
		}
		return tx.QueryRow(ctx, `
			INSERT INTO chore_assignments (chore_id, student_id, term_id, created_by, created_at)
			VALUES (NULLIF($1, '')::uuid, $2::uuid, $3::uuid, $4::uuid, $5) RETURNING assignment_id::text`, a.chore, a.student, id, p.UserID, now).Scan(&a.id)
	}, nil
}

// writable refuses a day that is not in the week of today or later, or without lessons.
func writable(ctx context.Context, tx pgx.Tx, now time.Time, g group, day time.Time) error {
	if day.Before(Monday(command.Today(now))) {
		return command.Refused("week_over")
	}
	open, err := presence.SchoolDays(ctx, tx, day, day)
	if err != nil {
		return err
	}
	if len(open) == 0 || !day.Before(g.to) {
		return command.Refused("no_school")
	}
	return nil
}

// forDay gives a chore for a day; in a list by the epoch it says who stands in then. again_of confirms what a skipped chore brings.
func (s *Service) forDay(ctx context.Context, tx pgx.Tx, now time.Time, g group, req *corev1.AssignChoreRequest, a *assignment) (func() error, error) {
	day, ok := command.Day(req.GetDay())
	if !ok {
		return nil, command.Invalid("day")
	}
	if g.rules.Period == weeks {
		return nil, command.Refused("period")
	}
	if err := writable(ctx, tx, now, g, day); err != nil {
		return nil, err
	}
	again := command.Canonical(req.GetAgainOf())
	if again == "" && (req.GetAgainOf() != "" || req.GetExtra()) || again != "" && g.rules.Checking != daily {
		return nil, command.Invalid("again_of")
	}
	p, err := command.Principal(ctx)
	if err != nil {
		return nil, err
	}
	a.day = &day
	return func() error {
		if again != "" {
			list, err := readAssignments(ctx, tx, `a.assignment_id = $1::uuid AND a.student_id = $2::uuid AND a.day < $3::date`, again, a.student, day)
			if err != nil {
				return err
			}
			if len(list) == 0 {
				return command.Missing("assignment")
			}
			if list[0].skipped == nil || !*list[0].skipped {
				return command.Refused("not_skipped")
			}
		}
		err := tx.QueryRow(ctx, `
			INSERT INTO chore_assignments (chore_id, student_id, day, again_of, extra, created_by, created_at)
			VALUES ($1::uuid, $2::uuid, $3, NULLIF($4, '')::uuid, $5, $6::uuid, $7)
			ON CONFLICT (chore_id, day, student_id) WHERE day IS NOT NULL DO NOTHING
			RETURNING assignment_id::text, row_version`, a.chore, a.student, day, again, req.GetExtra(), p.UserID, now).Scan(&a.id, &a.version)
		if !errors.Is(err, pgx.ErrNoRows) {
			return err
		}
		// She has it on that day already: what somebody else has just saved is saved once, and what is there never becomes something else.
		var same bool
		if err := tx.QueryRow(ctx, `
			SELECT assignment_id::text, row_version, $4 = '' OR again_of IS NOT DISTINCT FROM NULLIF($4, '')::uuid AND extra = $5
			FROM chore_assignments WHERE chore_id = $1::uuid AND student_id = $2::uuid AND day = $3`, a.chore, a.student, day, again, req.GetExtra()).Scan(&a.id, &a.version, &same); err != nil {
			return err
		}
		if !same {
			return command.Refused("has_it")
		}
		return command.ErrNothing
	}, nil
}

// loadAssignment reads an assignment for a change, with its list, and checks the caller's right.
func (s *Service) loadAssignment(ctx context.Context, tx pgx.Tx, now time.Time, p session.Principal, id string) (assignment, group, error) {
	if !command.IsUUID(id) {
		return assignment{}, group{}, command.Invalid("assignment_id")
	}
	list, err := readAssignments(ctx, tx, `a.assignment_id = $1::uuid`, id)
	if err != nil {
		return assignment{}, group{}, err
	}
	if len(list) == 0 {
		return assignment{}, group{}, command.Missing("assignment")
	}
	a := list[0]
	var g group
	if a.chore != "" {
		_, g, err = s.loadChore(ctx, tx, now, p, a.chore)
	} else {
		// That she has none in an epoch belongs to the list she is on.
		var at school
		if at, err = readSchool(ctx, tx, now); err != nil {
			return a, g, err
		}
		i := slices.IndexFunc(at.here, func(x people.Pupil) bool { return x.ID == a.student })
		if i < 0 {
			return a, g, command.Missing("assignment")
		}
		where := asked{class: at.here[i].ClassID}
		if at.rules.of(at.here[i].LevelID).ByLevel {
			where = asked{site: at.here[i].SiteID, level: at.here[i].LevelID}
		}
		g, err = s.open(ctx, tx, now, p, where, true)
	}
	if err != nil {
		return a, g, err
	}
	return a, g, g.decides(a.student)
}

// SetChoreCheck marks a week of an assignment erledigt or nicht erledigt: live only.
func (s *Service) SetChoreCheck(ctx context.Context, req *corev1.SetChoreCheckRequest) (*corev1.SetChoreCheckResponse, error) {
	p, err := command.Principal(ctx)
	if err != nil {
		return nil, err
	}
	w, ok := week(req.GetWeekStart())
	if !ok {
		return nil, command.Invalid("week_start")
	}
	out := &corev1.SetChoreCheckResponse{}
	return out, s.run.Change(ctx, p, req.GetIdempotencyKey(), "SetChoreCheck", out, func(tx pgx.Tx, now time.Time) error {
		a, g, err := s.loadAssignment(ctx, tx, now, p, req.GetAssignmentId())
		if err != nil {
			return err
		}
		today := command.Today(now)
		switch {
		case a.first == nil || g.rules.Checking != weekly:
			return command.Refused("period")
		case w.Before(*a.first) || w.After(*a.last):
			return command.Refused("outside_assignment")
		case w.After(Monday(today)):
			return command.Refused("week_not_started")
		}
		open, err := schoolWeeks(ctx, tx, w, w.AddDate(0, 0, 4))
		if err != nil {
			return err
		}
		if len(open) == 0 {
			return command.Refused("holiday_week")
		}
		if _, err := tx.Exec(ctx, `
			INSERT INTO chore_checks (assignment_id, week_start, done, checked_by, checked_at)
			VALUES ($1::uuid, $2, $3, $4::uuid, $5)
			ON CONFLICT (assignment_id, week_start) DO UPDATE SET done = EXCLUDED.done, checked_by = EXCLUDED.checked_by, checked_at = EXCLUDED.checked_at`,
			a.id, w, req.GetDone(), p.UserID, now); err != nil {
			return err
		}
		users, _, err := audience(ctx, tx, g, a, today)
		if err != nil {
			return err
		}
		return s.touched(ctx, tx, now, g, a, users...)
	})
}

// touched gives an assignment its next version and tells the open pages.
func (s *Service) touched(ctx context.Context, tx pgx.Tx, now time.Time, g group, a assignment, users ...string) error {
	if _, err := tx.Exec(ctx, `UPDATE chore_assignments SET row_version = $2 WHERE assignment_id = $1::uuid`, a.id, a.version+1); err != nil {
		return err
	}
	return changed(ctx, tx, now, g, a.id, a.version+1, users...)
}

// RemoveChoreAssignment takes a student off a chore. Weeks that were checked stay: then the period ends with the last of them.
func (s *Service) RemoveChoreAssignment(ctx context.Context, req *corev1.RemoveChoreAssignmentRequest) (*corev1.RemoveChoreAssignmentResponse, error) {
	p, err := command.Principal(ctx)
	if err != nil {
		return nil, err
	}
	out := &corev1.RemoveChoreAssignmentResponse{}
	return out, s.run.Change(ctx, p, req.GetIdempotencyKey(), "RemoveChoreAssignment", out, func(tx pgx.Tx, now time.Time) error {
		a, g, err := s.loadAssignment(ctx, tx, now, p, req.GetAssignmentId())
		if err != nil {
			return err
		}
		if a.day != nil && a.day.Before(Monday(command.Today(now))) {
			return command.Refused("week_over")
		}
		var checked *time.Time
		if err := tx.QueryRow(ctx, `SELECT max(week_start) FROM chore_checks WHERE assignment_id = $1::uuid`, a.id).Scan(&checked); err != nil {
			return err
		}
		var users []string
		switch {
		case checked != nil && !checked.Before(*a.last):
			return command.Refused("checked")
		case checked != nil:
			if _, err := tx.Exec(ctx, `UPDATE chore_assignments SET last_week = $2 WHERE assignment_id = $1::uuid`, a.id, *checked); err != nil {
				return err
			}
			// The checked weeks stay hers, and the notice names the school weeks that are taken off.
			off, err := schoolWeeks(ctx, tx, checked.AddDate(0, 0, 7), a.last.AddDate(0, 0, 4))
			if err != nil {
				return err
			}
			if len(off) == 0 { // only holidays are left: nothing is taken off that anybody had
				return s.touched(ctx, tx, now, g, a)
			}
			rest := a
			rest.first = &off[0]
			if users, err = s.tell(ctx, tx, now, p, g, rest, notify.KindChoreRemoved); err != nil {
				return err
			}
			return s.touched(ctx, tx, now, g, a, users...)
		}
		if users, err = s.takeOff(ctx, tx, now, p, g, a); err != nil {
			return err
		}
		return changed(ctx, tx, now, g, a.id, a.version+1, users...)
	})
}

// MarkChore says whether a chore of a day was done.
func (s *Service) MarkChore(ctx context.Context, req *corev1.MarkChoreRequest) (*corev1.MarkChoreResponse, error) {
	p, err := command.Principal(ctx)
	if err != nil {
		return nil, err
	}
	if req.GetState() != isDone && req.GetState() != isSkippd {
		return nil, command.Invalid("state")
	}
	out := &corev1.MarkChoreResponse{}
	return out, s.run.Change(ctx, p, req.GetIdempotencyKey(), "MarkChore", out, func(tx pgx.Tx, now time.Time) error {
		a, g, err := s.loadAssignment(ctx, tx, now, p, req.GetAssignmentId())
		if err != nil {
			return err
		}
		today := command.Today(now)
		switch {
		case a.day == nil || g.rules.Checking != daily:
			return command.Refused("period")
		case a.day.After(today):
			return command.Refused("day_not_started")
		case a.day.Before(Monday(today)):
			return command.Refused("week_over")
		}
		on, err := s.known(ctx, tx, now, *a.day, *a.day, []string{a.student})
		if err != nil {
			return err
		}
		var parts settingsParts
		if err := tx.QueryRow(ctx, `SELECT coalesce(a.parts, ch.parts) FROM chore_assignments a JOIN chores ch USING (chore_id) WHERE a.assignment_id = $1::uuid`, a.id).Scan(&parts); err != nil {
			return err
		}
		if !here(on.day(a.student, *a.day), parts) {
			return command.Refused("excused")
		}
		if _, err := tx.Exec(ctx, `UPDATE chore_assignments SET skipped = $2, waived = false WHERE assignment_id = $1::uuid`, a.id, req.GetState() == isSkippd); err != nil {
			return err
		}
		return s.touched(ctx, tx, now, g, a)
	})
}

// WaiveChore asks for nothing more after a skipped chore.
func (s *Service) WaiveChore(ctx context.Context, req *corev1.WaiveChoreRequest) (*corev1.WaiveChoreResponse, error) {
	p, err := command.Principal(ctx)
	if err != nil {
		return nil, err
	}
	out := &corev1.WaiveChoreResponse{}
	return out, s.run.Change(ctx, p, req.GetIdempotencyKey(), "WaiveChore", out, func(tx pgx.Tx, now time.Time) error {
		a, g, err := s.loadAssignment(ctx, tx, now, p, req.GetAssignmentId())
		if err != nil {
			return err
		}
		if a.day == nil || g.rules.Checking != daily {
			return command.Refused("period")
		}
		if a.skipped == nil || !*a.skipped {
			return command.Refused("not_skipped")
		}
		if _, err := tx.Exec(ctx, `UPDATE chore_assignments SET waived = true WHERE assignment_id = $1::uuid`, a.id); err != nil {
			return err
		}
		return s.touched(ctx, tx, now, g, a)
	})
}

// Uses says where the sites and levels of the school stand in the chore lists, so the settings do not take one away with its list.
type Uses struct{}

// ListUses implements settings.UsesSource.
func (Uses) ListUses(ctx context.Context, db settings.Querier, _ time.Time) (settings.Uses, error) {
	out := settings.Uses{Sites: map[string]int{}, Levels: map[string]int{}}
	rows, err := db.Query(ctx, `SELECT coalesce(site_id::text, ''), level_id::text, count(*) FROM chores WHERE level_id IS NOT NULL AND archived_at IS NULL GROUP BY 1, 2`)
	if err != nil {
		return out, err
	}
	var site, level string
	var n int
	_, err = pgx.ForEachRow(rows, []any{&site, &level, &n}, func() error {
		if site != "" {
			out.Sites[site] += n
		}
		out.Levels[level] += n
		return nil
	})
	return out, err
}
