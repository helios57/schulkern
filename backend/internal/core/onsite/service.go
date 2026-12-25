package onsite

import (
	"context"
	"errors"
	"log/slog"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"google.golang.org/protobuf/proto"

	"github.com/helios57/schulkern/backend/internal/clock"
	"github.com/helios57/schulkern/backend/internal/core/authz"
	"github.com/helios57/schulkern/backend/internal/core/command"
	"github.com/helios57/schulkern/backend/internal/core/events"
	"github.com/helios57/schulkern/backend/internal/core/session"
	"github.com/helios57/schulkern/backend/internal/core/settings"
	commonv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/common/v1"
	corev1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/core/v1"
)

// EventType is the type of the live event of a change (payload OnsiteChanged, without any name).
var EventType = string((&corev1.OnsiteChanged{}).ProtoReflect().Descriptor().FullName())

// The limits of an entry.
const (
	MaxName = 60
	// MaxAbsence is the number of days of one absence, MaxAheadYears how far a day may lie ahead.
	MaxAbsence    = 400
	MaxAheadYears = 2
)

// Service implements StaffPlanService.
type Service struct {
	corev1.UnimplementedStaffPlanServiceServer
	run   command.Runner
	hooks *Hooks
}

// WithHooks lets the features follow what changes (Hooks.AddFollower).
func (s *Service) WithHooks(h *Hooks) *Service {
	s.hooks = h
	return s
}

// NewService returns the service. wake is the job runner's Wake (nil for none).
func NewService(pool *pgxpool.Pool, c clock.Clock, log *slog.Logger, wake func()) *Service {
	return NewServiceOn(command.Runner{Feature: "onsite", Pool: pool, Clock: c, Log: log, Wake: wake})
}

// NewServiceOn runs the commands with a runner of the caller: the demo writes its examples in one transaction.
func NewServiceOn(run command.Runner) *Service { return &Service{run: run} }

// today is the school's date of an instant.
func today(now time.Time) time.Time {
	t := now.In(clock.Zurich)
	return time.Date(t.Year(), t.Month(), t.Day(), 0, 0, 0, 0, time.UTC)
}

func dateOf(t time.Time) *commonv1.LocalDate {
	if t.IsZero() {
		return nil
	}
	return &commonv1.LocalDate{Year: int32(t.Year()), Month: int32(t.Month()), Day: int32(t.Day())}
}

// day reads a day; the zero time for none and for one that does not exist.
func day(d *commonv1.LocalDate) time.Time {
	t := time.Date(int(d.GetYear()), time.Month(d.GetMonth()), int(d.GetDay()), 0, 0, 0, 0, time.UTC)
	if d.GetYear() < 1900 || d.GetYear() > 9999 || int(t.Month()) != int(d.GetMonth()) || t.Day() != int(d.GetDay()) {
		return time.Time{}
	}
	return t
}

func partOf(p corev1.DayPart) (settings.Part, bool) {
	return settings.Part(p), p >= corev1.DayPart_DAY_PART_MORNING && p <= corev1.DayPart_DAY_PART_AFTERNOON
}

// office is the caller when she keeps the plans of everybody.
func office(ctx context.Context) (session.Principal, error) {
	p, err := command.Principal(ctx)
	if err == nil && !authz.Allow(command.Subject(p), authz.ActionStaffPlan) {
		err = command.Denied("staff_plan")
	}
	return p, err
}

// personProto is a person as the API names her.
func personProto(p Person) *corev1.StaffPerson {
	return &corev1.StaffPerson{Id: p.ID, FirstName: p.First, LastName: p.Last, Roles: session.Roles(p.Roles), SiteId: p.SiteID, LastDay: dateOf(p.LastDay), Version: p.Version}
}

// whoPlanned is the statement that lists who can be planned: the staff that signs in and the people without a login.
const whoPlanned = `
	SELECT coalesce(u.user_id, m.member_id)::text, coalesce(m.member_id::text, ''), coalesce(u.first_name, m.first_name), coalesce(u.last_name, m.last_name),
	       coalesce(u.bits, 0), coalesce(m.site_id::text, ''), m.last_day, coalesce(m.row_version, 0)
	FROM (SELECT x.*, r.bits FROM users x CROSS JOIN LATERAL (SELECT roles_at(x.user_id, x.roles, $2) AS bits) r WHERE r.bits & $1 <> 0 AND x.status <> 'LOCKED') u FULL JOIN staff_members m USING (user_id)
	WHERE (u.user_id IS NOT NULL OR m.user_id IS NULL)`

func scanPeople(rows pgx.Rows) ([]Person, error) {
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (Person, error) {
		var p Person
		var roles int32
		var last *time.Time
		err := r.Scan(&p.ID, &p.MemberID, &p.First, &p.Last, &roles, &p.SiteID, &last, &p.Version)
		if p.Roles = authz.Role(roles); last != nil {
			p.LastDay = *last
		}
		return p, err
	})
}

// find reads a person; NOT_FOUND for nobody who can be planned.
func find(ctx context.Context, db Querier, id string, now time.Time) (Person, error) {
	if !command.IsUUID(id) {
		return Person{}, command.Invalid("person_id")
	}
	rows, err := db.Query(ctx, whoPlanned+` AND coalesce(u.user_id, m.member_id) = $3::uuid`, int32(planned), now, id)
	if err != nil {
		return Person{}, err
	}
	got, err := scanPeople(rows)
	if err == nil && len(got) == 0 {
		err = command.Missing("person")
	}
	if err != nil {
		return Person{}, err
	}
	return got[0], nil
}

// lock reads a person for a change and locks her row, which it adds for a member of the staff at her first entry.
func lock(ctx context.Context, tx pgx.Tx, id string, now time.Time) (Person, error) {
	p, err := find(ctx, tx, id, now)
	if err != nil {
		return p, err
	}
	if p.Login() {
		if _, err := tx.Exec(ctx, `INSERT INTO staff_members (user_id, updated_at) VALUES ($1::uuid, $2) ON CONFLICT (user_id) DO NOTHING`, p.ID, now); err != nil {
			return p, err
		}
	}
	err = tx.QueryRow(ctx, `SELECT member_id::text, row_version FROM staff_members WHERE coalesce(user_id, member_id) = $1::uuid FOR UPDATE`, p.ID).Scan(&p.MemberID, &p.Version)
	return p, err
}

// target is whom a change of a day or an absence is about: the caller herself, or with the rights of the office anybody.
func target(p session.Principal, personID string) (string, error) {
	if personID == "" || personID == p.UserID {
		return p.UserID, nil
	}
	if !authz.Allow(command.Subject(p), authz.ActionStaffPlan) {
		return "", command.Denied("person")
	}
	return personID, nil
}

// place checks a site and a level: a school with sites needs one.
func place(ctx context.Context, db Querier, siteID, levelID string) error {
	var known, any, level bool
	if err := db.QueryRow(ctx, `
		SELECT EXISTS (SELECT 1 FROM sites WHERE site_id::text = $1), EXISTS (SELECT 1 FROM sites), EXISTS (SELECT 1 FROM school_levels WHERE level_id::text = $2)`,
		siteID, levelID).Scan(&known, &any, &level); err != nil {
		return err
	}
	if known != any || (siteID != "" && !known) {
		return command.Invalid("site_id")
	}
	if levelID != "" && !level {
		return command.Invalid("level_id")
	}
	return nil
}

// null is an ID for a column that may be empty.
func null(id string) any {
	if id == "" {
		return nil
	}
	return id
}

// weekOf reads the plans and absences of people from a Monday on, by member.
func weekOf(ctx context.Context, db Querier, monday time.Time, member string) (map[string][]*corev1.StaffPlan, map[string][]*corev1.StaffAbsence, error) {
	rows, err := db.Query(ctx, `
		SELECT s.member_id::text, s.valid_from, coalesce(p.weekday, 0), coalesce(p.part, 0),
		       coalesce(p.site_id, (SELECT site_id FROM sites ORDER BY site_id LIMIT 1))::text, p.level_id::text
		FROM staff_plans s LEFT JOIN staff_plan_parts p USING (member_id, valid_from)
		WHERE ($2 = '' OR s.member_id::text = $2)
		  AND s.valid_from >= coalesce((SELECT max(x.valid_from) FROM staff_plans x WHERE x.member_id = s.member_id AND x.valid_from <= $1::date), $1::date)
		ORDER BY 1, 2, 3, 4`, monday, member)
	if err != nil {
		return nil, nil, err
	}
	plans := map[string][]*corev1.StaffPlan{}
	var id string
	var from time.Time
	var weekday, part int32
	var site, level *string
	if _, err := pgx.ForEachRow(rows, []any{&id, &from, &weekday, &part, &site, &level}, func() error {
		own := plans[id]
		if n := len(own); n == 0 || !day(own[n-1].From).Equal(from) {
			own = append(own, &corev1.StaffPlan{From: dateOf(from)})
			plans[id] = own
		}
		if weekday > 0 {
			last := own[len(own)-1]
			last.Slots = append(last.Slots, &corev1.StaffSlot{Weekday: weekday, Part: corev1.DayPart(part), SiteId: text(site), LevelId: text(level)})
		}
		return nil
	}); err != nil {
		return nil, nil, err
	}
	rows, err = db.Query(ctx, `
		SELECT member_id::text, absence_id::text, first_day, last_day, parts::text, row_version FROM staff_absences
		WHERE last_day >= $1::date AND ($2 = '' OR member_id::text = $2) ORDER BY first_day, absence_id`, monday, member)
	if err != nil {
		return nil, nil, err
	}
	absences := map[string][]*corev1.StaffAbsence{}
	var absence, parts string
	var first, last time.Time
	var version int64
	_, err = pgx.ForEachRow(rows, []any{&id, &absence, &first, &last, &parts, &version}, func() error {
		absences[id] = append(absences[id], &corev1.StaffAbsence{Id: absence, FirstDay: dateOf(first), LastDay: dateOf(last), Parts: partsOf(parts), Version: version})
		return nil
	})
	return plans, absences, err
}

// daysFrom are the members with a day of their own from a Monday on, each with the first one after that week; the zero time for none.
func daysFrom(ctx context.Context, db Querier, monday time.Time) (map[string]time.Time, error) {
	rows, err := db.Query(ctx, `SELECT member_id::text, min(day) FILTER (WHERE day >= $1::date + 7) FROM staff_days WHERE day >= $1::date GROUP BY member_id`, monday)
	if err != nil {
		return nil, err
	}
	out := map[string]time.Time{}
	var id string
	var later *time.Time
	return out, each(rows, []any{&id, &later}, func() {
		out[id] = time.Time{}
		if later != nil {
			out[id] = *later
		}
	})
}

// partsOf reads bits "110", bitsOf writes them.
func partsOf(bits string) []corev1.DayPart {
	var out []corev1.DayPart
	for i, c := range bits {
		if c == '1' {
			out = append(out, corev1.DayPart(i+1))
		}
	}
	return out
}

func bitsOf(parts []corev1.DayPart) (string, bool) {
	bits := []byte("000")
	for _, p := range parts {
		n, ok := partOf(p)
		if !ok || bits[n-1] == '1' {
			return "", false
		}
		bits[n-1] = '1'
	}
	return string(bits), len(parts) > 0
}

func presences(days map[time.Time]map[settings.Part]Stand) []*corev1.StaffPresence {
	var out []*corev1.StaffPresence
	for d, parts := range days {
		for part, s := range parts {
			out = append(out, &corev1.StaffPresence{Day: dateOf(d), Part: corev1.DayPart(part), There: s.There, Away: s.Away, Differs: s.Differs, SiteId: s.SiteID, LevelId: s.LevelID})
		}
	}
	slices.SortFunc(out, func(a, b *corev1.StaffPresence) int {
		if c := day(a.Day).Compare(day(b.Day)); c != 0 {
			return c
		}
		return int(a.Part) - int(b.Part)
	})
	return out
}

func monday(d *commonv1.LocalDate) (time.Time, error) {
	t := day(d)
	if t.IsZero() || t.Weekday() != time.Monday {
		return t, command.Invalid("week")
	}
	return t, nil
}

// placesOf reads the sites, the levels and whether the school has a midday.
func placesOf(ctx context.Context, tx pgx.Tx) (*corev1.StaffPlaces, error) {
	parts, err := settings.ReadParts(ctx, tx)
	if err != nil {
		return nil, err
	}
	out := &corev1.StaffPlaces{HasMidday: parts.HasMidday()}
	for _, list := range []struct {
		into *[]*corev1.StaffPlaceName
		sql  string
	}{{&out.Sites, `SELECT site_id::text, name FROM sites ORDER BY lower(name)`}, {&out.Levels, `SELECT level_id::text, name FROM school_levels ORDER BY grade_from`}} {
		rows, err := tx.Query(ctx, list.sql)
		if err != nil {
			return nil, err
		}
		var id, name string
		if _, err := pgx.ForEachRow(rows, []any{&id, &name}, func() error {
			*list.into = append(*list.into, &corev1.StaffPlaceName{Id: id, Name: name})
			return nil
		}); err != nil {
			return nil, err
		}
	}
	return out, nil
}

// ListStaffPlans is the week of all sites for the office.
func (s *Service) ListStaffPlans(ctx context.Context, req *corev1.ListStaffPlansRequest) (*corev1.ListStaffPlansResponse, error) {
	if _, err := office(ctx); err != nil {
		return nil, err
	}
	week, err := monday(req.GetWeek())
	if err != nil {
		return nil, err
	}
	out := &corev1.ListStaffPlansResponse{}
	err = s.run.Read(ctx, "ListStaffPlans", func(tx pgx.Tx, now time.Time) error {
		var err error
		if out.Places, err = placesOf(ctx, tx); err != nil {
			return err
		}
		there, err := Adults(ctx, tx, week, week.AddDate(0, 0, 4), "")
		if err != nil {
			return err
		}
		days := map[string]map[time.Time]map[settings.Part]Stand{}
		for _, a := range there {
			days[a.MemberID] = a.Days
		}
		plans, absences, err := weekOf(ctx, tx, week, "")
		if err != nil {
			return err
		}
		differ, err := daysFrom(ctx, tx, week)
		if err != nil {
			return err
		}
		rows, err := tx.Query(ctx, whoPlanned+` ORDER BY 3, 4, 1`, int32(planned), now)
		if err != nil {
			return err
		}
		all, err := scanPeople(rows)
		if err != nil {
			return err
		}
		for _, p := range all {
			own := plans[p.MemberID]
			later, differs := differ[p.MemberID]
			planned := slices.ContainsFunc(own, func(x *corev1.StaffPlan) bool { return len(x.Slots) > 0 })
			switch {
			case !p.Login() && p.LastDay.Before(week):
				out.Ended = append(out.Ended, personProto(p))
			case planned || !p.Login() || len(days[p.MemberID]) > 0 || len(absences[p.MemberID]) > 0 || differs:
				out.Weeks = append(out.Weeks, &corev1.StaffWeek{Person: personProto(p), Presences: presences(days[p.MemberID]), Plans: own, Absences: absences[p.MemberID],
					NextDay: dateOf(later)})
			}
			if p.Login() && !planned {
				out.WithoutPlan = append(out.WithoutPlan, personProto(p))
			}
		}
		slices.SortStableFunc(out.Ended, func(a, b *corev1.StaffPerson) int { return day(b.LastDay).Compare(day(a.LastDay)) })
		return nil
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}

// GetMyStaffWeek is the caller's own week.
func (s *Service) GetMyStaffWeek(ctx context.Context, req *corev1.GetMyStaffWeekRequest) (*corev1.GetMyStaffWeekResponse, error) {
	p, err := command.Principal(ctx)
	if err != nil {
		return nil, err
	}
	week, err := monday(req.GetWeek())
	if err != nil {
		return nil, err
	}
	out := &corev1.GetMyStaffWeekResponse{}
	err = s.run.Read(ctx, "GetMyStaffWeek", func(tx pgx.Tx, now time.Time) error {
		me, err := find(ctx, tx, p.UserID, now)
		if err != nil {
			return err
		}
		if out.Places, err = placesOf(ctx, tx); err != nil {
			return err
		}
		out.Week = &corev1.StaffWeek{Person: personProto(me)}
		if me.MemberID == "" {
			return nil
		}
		there, err := Adults(ctx, tx, week, week.AddDate(0, 0, 4), me.MemberID)
		if err != nil {
			return err
		}
		if len(there) > 0 {
			out.Week.Presences = presences(there[0].Days)
		}
		plans, absences, err := weekOf(ctx, tx, week, me.MemberID)
		out.Week.Plans, out.Week.Absences = plans[me.MemberID], absences[me.MemberID]
		return err
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}

// changed tells the open pages: the office's and the person's own, and the lists of who is where, which hear nothing of whom it is about.
func changed(ctx context.Context, tx pgx.Tx, now time.Time, memberID string, version int64, userID string) error {
	payload, err := proto.Marshal(&corev1.OnsiteChanged{})
	if err != nil {
		return err
	}
	scopes := []string{events.ScopeOffice}
	if userID != "" {
		scopes = append(scopes, events.UserScope(userID))
	}
	if err := events.Append(ctx, tx, now, events.New{Scopes: scopes, Type: EventType, EntityID: memberID, RowVersion: version, Payload: payload}); err != nil {
		return err
	}
	return tellLists(ctx, tx, now, events.ScopeTeachers, events.ScopeCare)
}

// account is the person's account for a notice, "" without a login.
func account(p Person) string {
	if p.Login() {
		return p.ID
	}
	return ""
}

// SaveStaffPlan enters the week of a person from a day on.
func (s *Service) SaveStaffPlan(ctx context.Context, req *corev1.SaveStaffPlanRequest) (*corev1.SaveStaffPlanResponse, error) {
	p, err := office(ctx)
	if err != nil {
		return nil, err
	}
	from, seen := day(req.GetFrom()), map[[2]int32]bool{}
	for _, slot := range req.GetSlots() {
		at := [2]int32{slot.GetWeekday(), int32(slot.GetPart())}
		if _, ok := partOf(slot.GetPart()); !ok || slot.GetWeekday() < 1 || slot.GetWeekday() > 5 || seen[at] {
			return nil, command.Invalid("slots")
		}
		seen[at] = true
	}
	out := &corev1.SaveStaffPlanResponse{}
	err = s.run.Change(ctx, p, req.GetIdempotencyKey(), "SaveStaffPlan", out, func(tx pgx.Tx, now time.Time) error {
		if from.Before(today(now)) || from.After(today(now).AddDate(MaxAheadYears, 0, 0)) {
			return command.Invalid("from")
		}
		who, err := lock(ctx, tx, req.GetPersonId(), now)
		if err != nil {
			return err
		}
		if who.Version != req.GetExpectedVersion() {
			return command.Stale()
		}
		if !who.Login() && from.After(who.LastDay) {
			return command.Invalid("after_last_day")
		}
		places := map[Stand]bool{}
		for _, slot := range req.GetSlots() {
			at := Stand{SiteID: slot.GetSiteId(), LevelID: slot.GetLevelId()}
			if places[at] {
				continue
			}
			if err := place(ctx, tx, at.SiteID, at.LevelID); err != nil {
				return err
			}
			places[at] = true
		}
		if _, err := tx.Exec(ctx, `DELETE FROM staff_plans WHERE member_id = $1::uuid AND valid_from >= $2`, who.MemberID, from); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `INSERT INTO staff_plans (member_id, valid_from) VALUES ($1::uuid, $2)`, who.MemberID, from); err != nil {
			return err
		}
		for _, slot := range req.GetSlots() {
			if _, err := tx.Exec(ctx, `INSERT INTO staff_plan_parts (member_id, valid_from, weekday, part, site_id, level_id) VALUES ($1::uuid, $2, $3, $4, $5::uuid, $6::uuid)`,
				who.MemberID, from, slot.GetWeekday(), int(slot.GetPart()), null(slot.GetSiteId()), null(slot.GetLevelId())); err != nil {
				return err
			}
		}
		if err := tx.QueryRow(ctx, `UPDATE staff_members SET row_version = row_version + 1, updated_at = $2 WHERE member_id = $1::uuid RETURNING row_version`, who.MemberID, now).Scan(&who.Version); err != nil {
			return err
		}
		out.Version = who.Version
		if err := tellPlan(ctx, tx, p, now, who, from, len(req.GetSlots()) == 0); err != nil {
			return err
		}
		return changed(ctx, tx, now, who.MemberID, who.Version, account(who))
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}

// SaveStaffMember adds or changes somebody without a login.
func (s *Service) SaveStaffMember(ctx context.Context, req *corev1.SaveStaffMemberRequest) (*corev1.SaveStaffMemberResponse, error) {
	p, err := office(ctx)
	if err != nil {
		return nil, err
	}
	first, last, end := strings.TrimSpace(req.GetFirstName()), strings.TrimSpace(req.GetLastName()), day(req.GetLastDay())
	for field, name := range map[string]string{"first_name": first, "last_name": last} {
		if name == "" || utf8.RuneCountInString(name) > MaxName {
			return nil, command.Invalid(field)
		}
	}
	out := &corev1.SaveStaffMemberResponse{}
	err = s.run.Change(ctx, p, req.GetIdempotencyKey(), "SaveStaffMember", out, func(tx pgx.Tx, now time.Time) error {
		if end.Before(today(now)) || end.After(today(now).AddDate(MaxAheadYears, 0, 0)) {
			return command.Invalid("last_day")
		}
		if err := place(ctx, tx, req.GetSiteId(), ""); err != nil {
			return err
		}
		who := Person{First: first, Last: last, SiteID: req.GetSiteId(), LastDay: end}
		if req.GetPersonId() == "" {
			err = tx.QueryRow(ctx, `
				INSERT INTO staff_members (first_name, last_name, site_id, last_day, row_version, updated_at)
				VALUES ($1, $2, $3::uuid, $4, 1, $5) RETURNING member_id::text, row_version`, first, last, null(who.SiteID), end, now).Scan(&who.MemberID, &who.Version)
		} else {
			was, err := lock(ctx, tx, req.GetPersonId(), now)
			if err != nil {
				return err
			}
			if was.Login() {
				return command.Missing("person")
			}
			if was.Version != req.GetExpectedVersion() {
				return command.Stale()
			}
			who.MemberID = was.MemberID
			if err := tx.QueryRow(ctx, `
				UPDATE staff_members SET first_name = $2, last_name = $3, site_id = $4::uuid, last_day = $5, row_version = row_version + 1, updated_at = $6
				WHERE member_id = $1::uuid RETURNING row_version`, who.MemberID, first, last, null(who.SiteID), end, now).Scan(&who.Version); err != nil {
				return err
			}
		}
		if err != nil {
			return err
		}
		out.Id, out.Version = who.MemberID, who.Version
		return changed(ctx, tx, now, who.MemberID, who.Version, "")
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}

// SaveStaffDay enters how one part of one day differs.
func (s *Service) SaveStaffDay(ctx context.Context, req *corev1.SaveStaffDayRequest) (*corev1.SaveStaffDayResponse, error) {
	p, err := command.Principal(ctx)
	if err != nil {
		return nil, err
	}
	id, err := target(p, req.GetPersonId())
	if err != nil {
		return nil, err
	}
	on := day(req.GetDay())
	part, ok := partOf(req.GetPart())
	if !ok || req.GetWhat() == nil {
		return nil, command.Invalid("part")
	}
	out := &corev1.SaveStaffDayResponse{}
	err = s.run.Change(ctx, p, req.GetIdempotencyKey(), "SaveStaffDay", out, func(tx pgx.Tx, now time.Time) error {
		if on.Before(today(now)) || on.After(today(now).AddDate(MaxAheadYears, 0, 0)) || on.Weekday() == time.Saturday || on.Weekday() == time.Sunday {
			return command.Invalid("day")
		}
		who, err := lock(ctx, tx, id, now)
		if err != nil {
			return err
		}
		if !who.Login() && on.After(who.LastDay) {
			return command.Invalid("after_last_day")
		}
		said := dayChange{day: on, part: part}
		switch what := req.GetWhat().(type) {
		case *corev1.SaveStaffDayRequest_AsPlanned:
			said.what = asPlanned
			_, err = tx.Exec(ctx, `DELETE FROM staff_days WHERE member_id = $1::uuid AND day = $2 AND part = $3`, who.MemberID, on, int(part))
		default:
			var at *corev1.StaffPlace
			if x, ok := what.(*corev1.SaveStaffDayRequest_Place); ok {
				at = x.Place
				if err := place(ctx, tx, at.GetSiteId(), at.GetLevelId()); err != nil {
					return err
				}
				said.what, said.siteID = elsewhere, at.GetSiteId()
			} else {
				said.what = nowhere
			}
			_, err = tx.Exec(ctx, `
				INSERT INTO staff_days (member_id, day, part, there, site_id, level_id) VALUES ($1::uuid, $2, $3, $4, $5::uuid, $6::uuid)
				ON CONFLICT (member_id, day, part) DO UPDATE SET there = EXCLUDED.there, site_id = EXCLUDED.site_id, level_id = EXCLUDED.level_id`,
				who.MemberID, on, int(part), said.what == elsewhere, null(at.GetSiteId()), null(at.GetLevelId()))
		}
		if err != nil {
			return err
		}
		if err := tellDay(ctx, tx, p, now, who, said); err != nil {
			return err
		}
		return changed(ctx, tx, now, who.MemberID, who.Version, account(who))
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}

// absence is a stored absence.
type absence struct {
	id, member  string
	first, last time.Time
	parts       string
	version     int64
}

// lockAbsence reads an absence for a change by the caller: her own, or with the rights of the office anybody's.
func lockAbsence(ctx context.Context, tx pgx.Tx, p session.Principal, id string, now time.Time) (absence, Person, error) {
	a := absence{id: id}
	if !command.IsUUID(id) {
		return a, Person{}, command.Invalid("absence_id")
	}
	var person string
	err := tx.QueryRow(ctx, `SELECT coalesce(m.user_id, m.member_id)::text FROM staff_absences a JOIN staff_members m USING (member_id) WHERE a.absence_id = $1::uuid`, id).Scan(&person)
	if errors.Is(err, pgx.ErrNoRows) {
		return a, Person{}, command.Missing("absence")
	}
	if err != nil {
		return a, Person{}, err
	}
	if _, err := target(p, person); err != nil {
		return a, Person{}, err
	}
	who, err := lock(ctx, tx, person, now)
	if err != nil {
		return a, who, err
	}
	err = tx.QueryRow(ctx, `SELECT member_id::text, first_day, last_day, parts::text, row_version FROM staff_absences WHERE absence_id = $1::uuid`, id).
		Scan(&a.member, &a.first, &a.last, &a.parts, &a.version)
	if errors.Is(err, pgx.ErrNoRows) {
		err = command.Missing("absence")
	}
	return a, who, err
}

// SaveStaffAbsence enters or changes the days on which a person is away. There is no field for a reason.
func (s *Service) SaveStaffAbsence(ctx context.Context, req *corev1.SaveStaffAbsenceRequest) (*corev1.SaveStaffAbsenceResponse, error) {
	p, err := command.Principal(ctx)
	if err != nil {
		return nil, err
	}
	first, last := day(req.GetFirstDay()), day(req.GetLastDay())
	if first.IsZero() || last.Before(first) || last.Sub(first) > MaxAbsence*24*time.Hour {
		return nil, command.Invalid("days")
	}
	parts, ok := bitsOf(req.GetParts())
	if !ok {
		return nil, command.Invalid("parts")
	}
	out := &corev1.SaveStaffAbsenceResponse{}
	err = s.run.Change(ctx, p, req.GetIdempotencyKey(), "SaveStaffAbsence", out, func(tx pgx.Tx, now time.Time) error {
		if last.Before(today(now)) || first.After(today(now).AddDate(MaxAheadYears, 0, 0)) {
			return command.Invalid("days")
		}
		is := absence{first: first, last: last, parts: parts}
		var was *absence
		var who Person
		if req.GetAbsenceId() == "" {
			id, err := target(p, req.GetPersonId())
			if err != nil {
				return err
			}
			if who, err = lock(ctx, tx, id, now); err != nil {
				return err
			}
			if err := tx.QueryRow(ctx, `
				INSERT INTO staff_absences (member_id, first_day, last_day, parts, updated_at) VALUES ($1::uuid, $2, $3, $4::text::bit(3), $5)
				RETURNING absence_id::text, row_version`, who.MemberID, first, last, parts, now).Scan(&is.id, &is.version); err != nil {
				return err
			}
		} else {
			old, person, err := lockAbsence(ctx, tx, p, req.GetAbsenceId(), now)
			if err != nil {
				return err
			}
			if old.version != req.GetExpectedVersion() {
				return command.Stale()
			}
			was, who, is.id = &old, person, old.id
			if err := tx.QueryRow(ctx, `
				UPDATE staff_absences SET first_day = $2, last_day = $3, parts = $4::text::bit(3), row_version = row_version + 1, updated_at = $5
				WHERE absence_id = $1::uuid RETURNING row_version`, is.id, first, last, parts, now).Scan(&is.version); err != nil {
				return err
			}
		}
		out.Id, out.Version = is.id, is.version
		if err := tellAway(ctx, tx, p, now, who, was, &is); err != nil {
			return err
		}
		moved := Moved{PersonID: who.ID, First: is.first, Last: is.last}
		if was != nil {
			if was.first.Before(moved.First) {
				moved.First = was.first
			}
			if was.last.After(moved.Last) {
				moved.Last = was.last
			}
		}
		if err := s.hooks.follow(ctx, tx, now, moved); err != nil {
			return err
		}
		return changed(ctx, tx, now, who.MemberID, who.Version, account(who))
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}

// RemoveStaffAbsence takes an absence away, or lets one that has begun end yesterday.
func (s *Service) RemoveStaffAbsence(ctx context.Context, req *corev1.RemoveStaffAbsenceRequest) (*corev1.RemoveStaffAbsenceResponse, error) {
	p, err := command.Principal(ctx)
	if err != nil {
		return nil, err
	}
	out := &corev1.RemoveStaffAbsenceResponse{}
	err = s.run.Change(ctx, p, req.GetIdempotencyKey(), "RemoveStaffAbsence", out, func(tx pgx.Tx, now time.Time) error {
		was, who, err := lockAbsence(ctx, tx, p, req.GetAbsenceId(), now)
		if err != nil {
			return err
		}
		if was.version != req.GetExpectedVersion() {
			return command.Stale()
		}
		if was.last.Before(today(now)) {
			return nil // it is over already
		}
		if was.first.Before(today(now)) {
			_, err = tx.Exec(ctx, `UPDATE staff_absences SET last_day = $2, row_version = row_version + 1, updated_at = $3 WHERE absence_id = $1::uuid`, was.id, today(now).AddDate(0, 0, -1), now)
		} else {
			_, err = tx.Exec(ctx, `DELETE FROM staff_absences WHERE absence_id = $1::uuid`, was.id)
		}
		if err != nil {
			return err
		}
		if err := tellAway(ctx, tx, p, now, who, &was, nil); err != nil {
			return err
		}
		if err := s.hooks.follow(ctx, tx, now, Moved{PersonID: who.ID, First: was.first, Last: was.last}); err != nil {
			return err
		}
		return changed(ctx, tx, now, who.MemberID, who.Version, account(who))
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}
