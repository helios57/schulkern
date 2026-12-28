package daysheet

import (
	"cmp"
	"context"
	"slices"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"google.golang.org/grpc/status"

	"github.com/helios57/schulkern/backend/internal/core/authz"
	"github.com/helios57/schulkern/backend/internal/core/command"
	"github.com/helios57/schulkern/backend/internal/core/dates"
	"github.com/helios57/schulkern/backend/internal/core/duty"
	"github.com/helios57/schulkern/backend/internal/core/notify"
	"github.com/helios57/schulkern/backend/internal/core/onsite"
	"github.com/helios57/schulkern/backend/internal/core/people"
	"github.com/helios57/schulkern/backend/internal/core/schoolyear"
	"github.com/helios57/schulkern/backend/internal/core/session"
	"github.com/helios57/schulkern/backend/internal/core/yearparts"
	"github.com/helios57/schulkern/backend/internal/domain/epochs/covers"
	commonv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/common/v1"
	epochsv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/epochs/v1"
)

// The limits of the entries of the view *Team*.
const (
	maxMeetingTitle = dates.MaxTitle
	maxMeetingTeam  = 200
	maxPersonNote   = 120
	maxDayNote      = 500
	maxAheadDays    = 366
	maxAwayTimes    = 20
)

// A meeting tells as the dates do (dates.SaveMeeting), a substitute hears of the entry by covers.KindSubstitute.

// openDay reads the day of a change: today or later, on a day of a school week.
func openDay(d *commonv1.LocalDate, now time.Time) (time.Time, error) {
	day, ok := dayOf(d)
	if today := command.Today(now); !ok || day.Before(today) || day.After(today.AddDate(0, 0, maxAheadDays)) || weekdayOf(day) > 5 {
		return day, command.Invalid("date")
	}
	return day, nil
}

// check works out the day of a change for its warnings: with warnings and without "anyway" nothing is stored (command.ErrNothing), and the answer holds them.
// A day outside the epochs has no lessons and no blocks, and nothing to warn of.
func (s *TeamService) check(ctx context.Context, tx pgx.Tx, now time.Time, p session.Principal, day *commonv1.LocalDate, anyway bool, out *[]*epochsv1.TeamWarning, find func(t *team) []*epochsv1.TeamWarning) error {
	if anyway {
		return nil
	}
	t, found, err := s.find(ctx, tx, now, p, &epochsv1.GetTeamDayRequest{Date: day})
	if status.Convert(err).Message() == "outside_epoch" {
		return nil
	}
	if err != nil || !found {
		return err
	}
	if err := t.load(ctx, tx); err != nil {
		return err
	}
	if *out = find(t); len(*out) > 0 {
		return command.ErrNothing
	}
	return nil
}

// SetTeamAway marks when somebody is *nicht da*. See the contract in teamday.proto.
func (s *TeamService) SetTeamAway(ctx context.Context, req *epochsv1.SetTeamAwayRequest) (*epochsv1.SetTeamAwayResponse, error) {
	p, err := teamReader(ctx)
	if err != nil {
		return nil, err
	}
	person := cmp.Or(req.GetPersonId(), p.UserID)
	if p.Roles&authz.Office == 0 && !strings.EqualFold(person, p.UserID) {
		return nil, command.Denied("others")
	}
	if person = command.Canonical(person); person == "" {
		return nil, command.Missing("person")
	}
	times := []span{}
	for _, x := range req.GetTimes() {
		from, err := command.Clock("times", x.GetStartsAt())
		if err != nil {
			return nil, err
		}
		until, err := command.Clock("times", x.GetEndsAt())
		if err != nil {
			return nil, err
		}
		times = append(times, span{from, until})
	}
	slices.SortFunc(times, func(a, b span) int { return cmp.Compare(a.from, b.from) })
	for i, x := range times {
		if x.from == "" || x.until <= x.from || i > 0 && x.from < times[i-1].until || len(times) > maxAwayTimes || req.GetWholeDay() {
			return nil, command.Invalid("times")
		}
	}
	if req.GetWholeDay() {
		times = []span{{}}
	}
	out := &epochsv1.SetTeamAwayResponse{}
	return out, s.run.Change(ctx, p, req.GetIdempotencyKey(), "SetTeamAway", out, func(tx pgx.Tx, now time.Time) error {
		day, err := openDay(req.GetDate(), now)
		if err != nil {
			return err
		}
		who, err := onsite.Member(ctx, tx, person, now) // locks her row, so two who mark her wait for each other
		if err != nil {
			return err
		}
		is, err := awayMarks(ctx, tx, day, who.ID)
		if err != nil {
			return err
		}
		if seenMarks(is[who.ID]) != req.GetSeen() {
			return command.Stale()
		}
		if _, err := tx.Exec(ctx, `DELETE FROM team_away_marks WHERE member_id = $1::uuid AND day = $2::date`, who.MemberID, dateText(day)); err != nil {
			return err
		}
		for _, x := range times {
			if _, err := tx.Exec(ctx, `INSERT INTO team_away_marks (day, member_id, starts_at, ends_at, marked_by, marked_at)
				VALUES ($1::date, $2::uuid, nullif($3, '')::time, nullif($4, '')::time, $5::uuid, $6)`, dateText(day), who.MemberID, x.from, x.until, p.UserID, now); err != nil {
				return err
			}
		}
		return yearparts.ToStaff(ctx, tx, now, covers.TeamEventType)
	})
}

// SaveSubstitute enters who stands in. See the contract in teamday.proto.
func (s *TeamService) SaveSubstitute(ctx context.Context, req *epochsv1.SaveSubstituteRequest) (*epochsv1.SaveSubstituteResponse, error) {
	p, err := teamReader(ctx)
	if err != nil {
		return nil, err
	}
	if p.Roles&authz.Office == 0 {
		return nil, command.Denied("team_day")
	}
	id, replaced, person := command.Canonical(req.GetDutyId()), command.Canonical(req.GetReplacedId()), command.Canonical(req.GetPersonId())
	if id == "" {
		return nil, command.Invalid("duty_id")
	}
	if replaced == "" {
		return nil, command.Invalid("replaced_id")
	}
	if person == "" && req.GetPersonId() != "" {
		return nil, command.Invalid("person_id")
	}
	out := &epochsv1.SaveSubstituteResponse{}
	return out, s.run.Change(ctx, p, req.GetIdempotencyKey(), "SaveSubstitute", out, func(tx pgx.Tx, now time.Time) error {
		day, err := openDay(req.GetDate(), now)
		if err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtext('day_substitution:' || $1))`, id+dateText(day)); err != nil {
			return err
		}
		// A change of the offering waits, or it is seen here (covers.Follow); so does a decision of a special day.
		if err := covers.Hold(ctx, tx, id, day); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `SELECT 1 FROM coaching_appointments WHERE appointment_id = $1::uuid FOR SHARE`, id); err != nil {
			return err
		}
		e, err := inEpoch(ctx, tx, day)
		if err != nil {
			return err
		}
		list, err := lessonsOf(ctx, tx, &view{epoch: e, date: day, weekday: weekdayOf(day)}, day)
		if err != nil {
			return err
		}
		i := slices.IndexFunc(list, func(l *lesson) bool { return l.id == id })
		if i < 0 {
			return command.Missing("duty")
		}
		l := list[i]
		if !slices.Contains(l.posts(), replaced) {
			return command.Missing("replaced")
		}
		if l.special || l.decided[replaced] {
			return command.Refused("special_day")
		}
		before := l.subs[replaced]
		if before != req.GetSeen() {
			return command.Stale()
		}
		if before == person {
			return nil
		}
		if slices.Contains(l.holders, person) {
			return command.Refused("own")
		}
		column := "offering_id"
		if l.coaching {
			column = "appointment_id"
		}
		if _, err := tx.Exec(ctx, `DELETE FROM day_substitutions WHERE `+column+` = $1::uuid AND day = $2::date
			AND replaced_id = (SELECT member_id FROM staff_members WHERE coalesce(user_id, member_id) = $3::uuid)`, id, dateText(day), replaced); err != nil {
			return err
		}
		// Whoever stands in is told and whoever does not any more, nobody else: the teacher who is away sees the entry on the page.
		batch, entry := notify.NewBatch(p.UserID, now), covers.Entry{Title: l.title, Day: day, Starts: l.starts, Ends: l.ends}
		delete(l.subs, replaced) // whoever stands in for another one here too goes on, and hears nothing new
		if before != "" && !l.acts(before) {
			var user *string
			if err := tx.QueryRow(ctx, `SELECT user_id::text FROM staff_members WHERE coalesce(user_id, member_id) = $1::uuid`, before).Scan(&user); err != nil {
				return err
			}
			if user != nil {
				if err := entry.Tell(ctx, tx, batch, covers.EnteredOut, *user); err != nil {
					return err
				}
			}
		}
		if person != "" {
			who, err := onsite.Member(ctx, tx, person, now)
			if err != nil {
				return err
			}
			// Whoever has left by the day stands in for nobody (covers.SettleDays would end it at once).
			staff, err := onsite.WorkersOn(ctx, tx, day)
			if err != nil {
				return err
			}
			if !slices.ContainsFunc(staff, func(w onsite.Person) bool { return w.ID == who.ID }) {
				return command.Missing("person")
			}
			away, err := onsite.Member(ctx, tx, replaced, now)
			if err != nil {
				return err
			}
			if l.coaching && who.Login() {
				// Whom a restriction keeps from a child that is kept from the caller too, such as herself, stands in at no coaching: the refusal of one would
				// say that the child is in it (REQ-CUST-SAFE-012).
				var kept bool
				if err := tx.QueryRow(ctx, `SELECT coalesce(bool_or(pickup_restricted(student_id, $2::uuid, daterange($3::date, NULL))), false)
					FROM (SELECT student_id FROM coaching_appointment_students WHERE appointment_id = $1::uuid UNION SELECT unnest($4::uuid[])) c`,
					id, who.ID, dateText(day), append([]string{}, people.KeptBack(ctx)...)).Scan(&kept); err != nil {
					return err
				}
				if kept {
					return command.Refused("kept")
				}
			}
			if err := s.check(ctx, tx, now, p, req.GetDate(), req.GetAnyway(), &out.Warnings, func(t *team) []*epochsv1.TeamWarning {
				t.full[who.ID] = who.First + " " + who.Last
				return t.warnings(who.ID, l.starts, l.ends, t.where(l), id)
			}); err != nil {
				return err
			}
			if _, err := tx.Exec(ctx, `INSERT INTO day_substitutions (day, `+column+`, replaced_id, member_id, entered_by, entered_at, starts_at, ends_at)
				VALUES ($1::date, $2::uuid, $3::uuid, $4::uuid, $5::uuid, $6, nullif($7, '')::time, nullif($8, '')::time)`,
				dateText(day), id, away.MemberID, who.MemberID, p.UserID, now, l.starts, l.ends); err != nil {
				return err
			}
			if who.Login() && !l.acts(who.ID) {
				if err := entry.Tell(ctx, tx, batch, covers.EnteredIn, who.ID); err != nil {
					return err
				}
			}
		}
		if err := batch.Close(ctx, tx); err != nil {
			return err
		}
		return yearparts.ToStaff(ctx, tx, now, covers.TeamEventType)
	})
}

// lockMeeting reads a meeting for a change: NOT_FOUND "meeting", PERMISSION_DENIED "others", ABORTED "stale", and INVALID_ARGUMENT "date" when its day is over.
func lockMeeting(ctx context.Context, tx pgx.Tx, p session.Principal, now time.Time, id string, version int64) (dates.Date, error) {
	d, err := dates.Meeting(ctx, tx, id)
	switch {
	case err != nil:
	case !mayMeet(p, d.Team):
		err = command.Denied("others")
	case d.Version != version:
		err = command.Stale()
	case d.First.Before(command.Today(now)):
		err = command.Invalid("date")
	}
	return d, err
}

// SaveTeamMeeting enters or changes a meeting. See the contract in teamday.proto.
func (s *TeamService) SaveTeamMeeting(ctx context.Context, req *epochsv1.SaveTeamMeetingRequest) (*epochsv1.SaveTeamMeetingResponse, error) {
	p, err := teamReader(ctx)
	if err != nil {
		return nil, err
	}
	title, err := command.Name("title", req.GetTitle(), maxMeetingTitle)
	if err != nil {
		return nil, err
	}
	starts, err := command.Clock("starts_at", req.GetStartsAt())
	if err == nil && starts == "" {
		err = command.Invalid("starts_at")
	}
	if err != nil {
		return nil, err
	}
	ends, err := command.Clock("ends_at", req.GetEndsAt())
	if err == nil && ends != "" && ends <= starts {
		err = command.Invalid("ends_at")
	}
	if err != nil {
		return nil, err
	}
	users := []string{}
	for _, id := range req.GetUserIds() {
		if id = command.Canonical(id); id == "" {
			return nil, command.Invalid("user_ids")
		}
		users = append(users, id)
	}
	slices.Sort(users)
	users = slices.Compact(users)
	if len(users) == 0 || len(users) > maxMeetingTeam {
		return nil, command.Invalid("user_ids")
	}
	if !mayMeet(p, users) {
		return nil, command.Denied("others")
	}
	out := &epochsv1.SaveTeamMeetingResponse{}
	return out, s.run.Change(ctx, p, req.GetIdempotencyKey(), "SaveTeamMeeting", out, func(tx pgx.Tx, now time.Time) error {
		day, err := openDay(req.GetDate(), now)
		if err != nil {
			return err
		}
		var was *dates.Date
		before := []string{}
		if req.GetMeetingId() != "" {
			d, err := lockMeeting(ctx, tx, p, now, req.GetMeetingId(), req.GetExpectedVersion())
			if err != nil {
				return err
			}
			was, before = &d, d.Team
		}
		staff, err := onsite.Workers(ctx, tx, now)
		if err != nil {
			return err
		}
		for _, id := range users {
			if !slices.Contains(before, id) && !slices.ContainsFunc(staff, func(w onsite.Person) bool { return w.ID == id && w.Login() }) {
				return command.Invalid("user_ids")
			}
		}
		if err := s.check(ctx, tx, now, p, req.GetDate(), req.GetAnyway(), &out.Warnings, func(t *team) (all []*epochsv1.TeamWarning) {
			for _, w := range staff {
				if t.full[w.ID] = w.First + " " + w.Last; slices.Contains(users, w.ID) {
					all = append(all, t.warnings(w.ID, starts, minute(starts, ends), "", command.Canonical(req.GetMeetingId()))...)
				}
			}
			return all
		}); err != nil {
			return err
		}
		d := &dates.Date{Title: title, First: day, Start: starts, End: ends, Team: users}
		if err := dates.SaveMeeting(ctx, tx, p, now, was, d); err != nil {
			return err
		}
		out.Id, out.Version = d.ID, d.Version
		return yearparts.ToStaff(ctx, tx, now, covers.TeamEventType)
	})
}

// RemoveTeamMeeting removes a meeting. See the contract in teamday.proto.
func (s *TeamService) RemoveTeamMeeting(ctx context.Context, req *epochsv1.RemoveTeamMeetingRequest) (*epochsv1.RemoveTeamMeetingResponse, error) {
	p, err := teamReader(ctx)
	if err != nil {
		return nil, err
	}
	out := &epochsv1.RemoveTeamMeetingResponse{}
	return out, s.run.Change(ctx, p, req.GetIdempotencyKey(), "RemoveTeamMeeting", out, func(tx pgx.Tx, now time.Time) error {
		d, err := lockMeeting(ctx, tx, p, now, req.GetMeetingId(), req.GetExpectedVersion())
		if err != nil {
			return err
		}
		if err := dates.RemoveMeeting(ctx, tx, p, now, d); err != nil {
			return err
		}
		return yearparts.ToStaff(ctx, tx, now, covers.TeamEventType)
	})
}

// SaveTeamNote saves the note of a person or of the day. See the contract in teamday.proto.
func (s *TeamService) SaveTeamNote(ctx context.Context, req *epochsv1.SaveTeamNoteRequest) (*epochsv1.SaveTeamNoteResponse, error) {
	p, err := teamReader(ctx)
	if err != nil {
		return nil, err
	}
	limit, office := maxDayNote, p.Roles&authz.Office != 0
	if req.GetUserId() != "" {
		limit = maxPersonNote
	}
	if !office && (req.GetUserId() == "" || !strings.EqualFold(req.GetUserId(), p.UserID)) {
		return nil, command.Denied("others")
	}
	text, err := command.Text("text", req.GetText(), limit)
	if err != nil {
		return nil, err
	}
	out := &epochsv1.SaveTeamNoteResponse{}
	return out, s.run.Change(ctx, p, req.GetIdempotencyKey(), "SaveTeamNote", out, func(tx pgx.Tx, now time.Time) error {
		day, err := openDay(req.GetDate(), now)
		if err != nil {
			return err
		}
		// A row of version 0 is there for the length of the change, so two who write at the same time wait for each other.
		table, where, args := "team_person_notes", "user_id = $2::uuid AND day = $1::date", []any{dateText(day), req.GetUserId()}
		if req.GetUserId() != "" {
			staff, err := onsite.Workers(ctx, tx, now)
			if err != nil {
				return err
			}
			if !slices.ContainsFunc(staff, func(w onsite.Person) bool { return w.Login() && strings.EqualFold(w.ID, req.GetUserId()) }) {
				return command.Missing("person")
			}
			_, err = tx.Exec(ctx, `INSERT INTO team_person_notes (day, user_id, note, row_version, updated_at) VALUES ($1::date, $2::uuid, '', 0, $3) ON CONFLICT DO NOTHING`, append(slices.Clone(args), now)...)
			if err != nil {
				return err
			}
		} else {
			site, level, err := knownPlace(ctx, tx, req.GetSiteId(), req.GetLevelId())
			if err != nil {
				return err
			}
			table, where = "team_day_notes", "day = $1::date AND coalesce(site_id::text, '') = $2 AND coalesce(level_id::text, '') = $3"
			args = []any{dateText(day), site, level}
			if _, err := tx.Exec(ctx, `INSERT INTO team_day_notes (day, site_id, level_id, note, row_version, updated_at) VALUES ($1::date, nullif($2, '')::uuid, nullif($3, '')::uuid, '', 0, $4) ON CONFLICT DO NOTHING`,
				append(slices.Clone(args), now)...); err != nil {
				return err
			}
		}
		var version int64
		if err := tx.QueryRow(ctx, `SELECT row_version FROM `+table+` WHERE `+where+` FOR UPDATE`, args...).Scan(&version); err != nil {
			return err
		}
		if version != req.GetExpectedVersion() {
			return command.Stale()
		}
		out.Version = version + 1
		if _, err := tx.Exec(ctx, `UPDATE `+table+` SET note = $`+string(rune('1'+len(args)))+`, row_version = row_version + 1, updated_at = $`+string(rune('2'+len(args)))+` WHERE `+where, append(slices.Clone(args), text, now)...); err != nil {
			return err
		}
		return yearparts.ToStaff(ctx, tx, now, covers.TeamEventType)
	})
}

// knownPlace checks the site and the level of a note: a school that has some needs one of each.
func knownPlace(ctx context.Context, tx pgx.Tx, site, level string) (string, string, error) {
	site, level = strings.ToLower(site), strings.ToLower(level)
	var siteOK, levelOK bool
	if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM sites WHERE site_id::text = $1) OR $1 = '' AND NOT EXISTS (SELECT 1 FROM sites),
		EXISTS (SELECT 1 FROM school_levels WHERE level_id::text = $2) OR $2 = '' AND NOT EXISTS (SELECT 1 FROM school_levels)`, site, level).Scan(&siteOK, &levelOK); err != nil {
		return "", "", err
	}
	if !siteOK {
		return "", "", command.Missing("site")
	}
	if !levelOK {
		return "", "", command.Missing("level")
	}
	return site, level, nil
}

// Lessons tells core for which children somebody stands in on a day in one lesson by an entry of the view *Team* (duty.Lessons): those who have the offering on
// the day (student_lessons), or those of the coaching. It is a fact of its own and no part of duty.Teaching, which opens allergies, diagnoses and logins; whoever
// a decision of a special day enters is a teacher and is in Teaching.
type Lessons struct{}

// StandsInLesson implements duty.Lessons.
func (Lessons) StandsInLesson(ctx context.Context, db duty.Querier, day time.Time, userID string) ([]string, error) {
	rows, err := db.Query(ctx, `
		WITH mine AS (SELECT DISTINCT lesson_id FROM lesson_substitutes WHERE day = $1::date AND user_id = $2::uuid AND NOT special)
		SELECT s.student_id::text FROM student_lessons(NULL, $1::date, $1::date) s JOIN mine USING (lesson_id) WHERE EXISTS (SELECT 1 FROM mine)
		UNION SELECT c.student_id::text FROM mine JOIN coaching_appointment_students c ON c.appointment_id = mine.lesson_id ORDER BY 1`, day.Format(time.DateOnly), userID)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowTo[string])
}

// Maintain runs every night: whoever stands in and works at the school no more by the day ends (somebody without a login has a last day and no event), and what
// was entered on the view for a day of a school year that is over is deleted: the marks, the substitutes and the notes. The meetings are dates.
func Maintain(ctx context.Context, pool *pgxpool.Pool, now time.Time) error {
	if err := pgx.BeginFunc(ctx, pool, func(tx pgx.Tx) error { return covers.SettleNow(ctx, tx, now, "") }); err != nil {
		return err
	}
	years, err := schoolyear.All(ctx, pool)
	if err != nil {
		return err
	}
	i := slices.IndexFunc(years, func(y schoolyear.Known) bool { return y.Last.Before(command.Today(now)) }) // the latest first
	if i < 0 {
		return nil
	}
	for _, table := range []string{"team_away_marks", "day_substitutions", "team_day_notes", "team_person_notes"} {
		if _, err := pool.Exec(ctx, `DELETE FROM `+table+` WHERE day <= $1::date`, dateText(years[i].Last)); err != nil {
			return err
		}
	}
	return nil
}
