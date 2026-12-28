package special

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"time"

	"github.com/jackc/pgx/v5"
	"google.golang.org/protobuf/encoding/protowire"

	"github.com/helios57/schulkern/backend/internal/clock"
	"github.com/helios57/schulkern/backend/internal/core/command"
	"github.com/helios57/schulkern/backend/internal/core/events"
	"github.com/helios57/schulkern/backend/internal/core/jobs"
	"github.com/helios57/schulkern/backend/internal/core/notify"
	"github.com/helios57/schulkern/backend/internal/core/people"
	"github.com/helios57/schulkern/backend/internal/domain/epochs/catalog"
	epochsv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/epochs/v1"
)

// maxAudience and maxTimes bound what one special day names.
const (
	maxAudience = 600
	maxTimes    = 60
)

// changed tells the open pages that something of a special day is another now: the event says nothing but that.
func changed(ctx context.Context, tx pgx.Tx, now time.Time, d day) error {
	scopes := []string{events.ScopeOffice, events.ScopeTeachers}
	if d.released {
		scopes = append(scopes, events.ScopeSchool)
	}
	return events.Append(ctx, tx, now, events.New{Scopes: scopes, Type: EventType, EntityID: d.id})
}

// checkDay reads what a form says of a special day.
func checkDay(f *epochsv1.SpecialDayFields) (d day, err error) {
	if d.name, err = command.Name("name", f.GetName(), 80); err != nil {
		return d, err
	}
	if d.first, err = wireDate("days", f.GetFirstDay()); err != nil {
		return d, err
	}
	if d.last, err = wireDate("days", f.GetLastDay()); err != nil {
		return d, err
	}
	if d.last.Before(d.first) {
		return d, command.Invalid("days")
	}
	if n := len(f.GetPlaces()) + len(f.GetClassIds()) + len(f.GetStudentIds()); n == 0 || n > maxAudience {
		return d, command.Invalid("audience")
	}
	for _, p := range f.GetPlaces() {
		if p.GetSiteId() != "" && !command.IsUUID(p.GetSiteId()) || p.GetLevelId() != "" && !command.IsUUID(p.GetLevelId()) {
			return d, command.Invalid("audience")
		}
	}
	for _, id := range slices.Concat(f.GetClassIds(), f.GetStudentIds()) {
		if !command.IsUUID(id) {
			return d, command.Invalid("audience")
		}
	}
	if err := checkTimes(f.GetTimes()); err != nil {
		return d, err
	}
	if !f.GetWindowOpens().IsValid() || !f.GetWindowCloses().IsValid() || f.GetWindowOpens() == nil || f.GetWindowCloses() == nil {
		return d, command.Invalid("window")
	}
	d.opens, d.closes, d.inReport = f.GetWindowOpens().AsTime().Truncate(time.Minute), f.GetWindowCloses().AsTime().Truncate(time.Minute), f.GetInYearReport()
	if !d.closes.After(d.opens) {
		return d, command.Invalid("window")
	}
	return d, nil
}

func checkTimes(list []*epochsv1.SpecialDayTime) error {
	if len(list) == 0 || len(list) > maxTimes {
		return command.Invalid("times")
	}
	seen := map[string]bool{}
	for _, t := range list {
		from, err := command.Clock("times", t.GetStartsAt())
		if err != nil {
			return err
		}
		until, err := command.Clock("times", t.GetEndsAt())
		key := fmt.Sprint(t.GetWeekday(), from)
		if err != nil || from == "" || until <= from || t.GetWeekday() < 0 || t.GetWeekday() > 5 || seen[key] {
			return command.Invalid("times")
		}
		seen[key] = true
	}
	return nil
}

// audienceKey is whom a special day names, to see whether a change named somebody else.
func audienceKey(ctx context.Context, tx pgx.Tx, id string) (string, error) {
	var out string
	err := tx.QueryRow(ctx, `SELECT coalesce(string_agg(k, ',' ORDER BY k), '') FROM (
		SELECT 'p' || coalesce(site_id::text, '') || '/' || coalesce(level_id::text, '') AS k FROM special_day_places WHERE special_day_id = $1::uuid
		UNION ALL SELECT 'c' || class_id::text FROM special_day_classes WHERE special_day_id = $1::uuid
		UNION ALL SELECT 's' || student_id::text FROM special_day_students WHERE special_day_id = $1::uuid) x`, id).Scan(&out)
	return out, err
}

// name stores whom a special day holds for and its times. An unknown one is INVALID_ARGUMENT "audience".
// A child who is kept from the caller was not in the form she was shown: she stays named.
func name(ctx context.Context, tx pgx.Tx, id string, f *epochsv1.SpecialDayFields) error {
	unseen, err := ids(ctx, tx, `SELECT student_id::text FROM special_day_students WHERE special_day_id = $1::uuid AND student_id::text = ANY($2::text[])`, id, append([]string{}, people.KeptBack(ctx)...))
	if err != nil {
		return err
	}
	for _, table := range []string{"special_day_places", "special_day_classes", "special_day_students", "special_day_times"} {
		if _, err := tx.Exec(ctx, `DELETE FROM `+table+` WHERE special_day_id = $1::uuid`, id); err != nil {
			return err
		}
	}
	var sites, levels []*string
	places := map[string]bool{}
	for _, p := range f.GetPlaces() {
		if key := p.GetSiteId() + "/" + p.GetLevelId(); !places[key] {
			places[key] = true
			sites, levels = append(sites, orNull(p.GetSiteId())), append(levels, orNull(p.GetLevelId()))
		}
	}
	classes, students := unique(f.GetClassIds()), unique(append(unseen, f.GetStudentIds()...))
	for _, x := range []struct {
		sql  string
		args []any
		want int
	}{
		{`INSERT INTO special_day_places (special_day_id, site_id, level_id) SELECT $1::uuid, x.s::uuid, x.l::uuid FROM unnest($2::text[], $3::text[]) x (s, l)
			WHERE (x.s IS NULL OR EXISTS (SELECT 1 FROM sites WHERE site_id = x.s::uuid)) AND (x.l IS NULL OR EXISTS (SELECT 1 FROM school_levels WHERE level_id = x.l::uuid))`,
			[]any{id, sites, levels}, len(sites)},
		{`INSERT INTO special_day_classes (special_day_id, class_id) SELECT d.special_day_id, c.class_id FROM special_days d JOIN epochs e ON e.epoch_id = d.epoch_id
			JOIN classes c ON c.academic_year_id = e.academic_year_id WHERE d.special_day_id = $1::uuid AND c.class_id = ANY($2::uuid[])`, []any{id, classes}, len(classes)},
		{`INSERT INTO special_day_students (special_day_id, student_id) SELECT $1::uuid, student_id FROM students WHERE student_id = ANY($2::uuid[])`, []any{id, students}, len(students)},
	} {
		tag, err := tx.Exec(ctx, x.sql, x.args...)
		if err != nil {
			return err
		}
		if int(tag.RowsAffected()) != x.want {
			return command.Invalid("audience")
		}
	}
	for _, t := range f.GetTimes() {
		if _, err := tx.Exec(ctx, `INSERT INTO special_day_times (special_day_id, weekday, starts_at, ends_at) VALUES ($1::uuid, $2, $3::time, $4::time)`,
			id, t.GetWeekday(), t.GetStartsAt(), t.GetEndsAt()); err != nil {
			return err
		}
	}
	return nil
}

func orNull(s string) *string {
	if s == "" {
		return nil
	}
	return &s
}

// unique are the IDs as the database spells them, each once.
func unique(list []string) []string {
	out := make([]string, 0, len(list))
	for _, id := range list {
		out = append(out, command.Canonical(id))
	}
	slices.Sort(out)
	return slices.Compact(out)
}

// payload is the special day and the end of its window (catalog.OpenPayload reads it).
func payload(d day) []byte {
	b := protowire.AppendString(protowire.AppendTag(nil, 1, protowire.BytesType), d.id)
	return protowire.AppendVarint(protowire.AppendTag(b, 2, protowire.VarintType), uint64(d.closes.Unix()))
}

// queueDraw queues the draw at the end of the window, once for each end.
func queueDraw(ctx context.Context, tx pgx.Tx, now time.Time, d day) error {
	return jobs.Enqueue(ctx, tx, now, jobs.New{Feature: "epochs", Kind: JobDraw, Payload: payload(d), RunAt: d.closes,
		IdempotencyKey: fmt.Sprintf("%s:%s:%d:%d", JobDraw, d.id, d.closes.Unix(), d.version)})
}

// SaveSpecialDay implements the RPC. See the contract in special_days.proto.
func (s *Service) SaveSpecialDay(ctx context.Context, req *epochsv1.SaveSpecialDayRequest) (*epochsv1.SaveSpecialDayResponse, error) {
	p, err := command.Principal(ctx)
	if err != nil {
		return nil, err
	}
	out := &epochsv1.SaveSpecialDayResponse{}
	err = s.run.Change(ctx, p, req.GetIdempotencyKey(), "SaveSpecialDay", out, func(tx pgx.Tx, now time.Time) error {
		if _, err := catalog.Prepares(ctx, tx, p); err != nil {
			return err
		}
		f := req.GetFields()
		d, err := checkDay(f)
		if err != nil {
			return err
		}
		var old day
		if req.GetSpecialDayId() != "" {
			if old, err = lockDay(ctx, tx, req.GetSpecialDayId()); err != nil {
				return err
			}
			if old.version != req.GetRowVersion() {
				return command.Stale()
			}
			d.id, d.epoch, d.released = old.id, old.epoch, old.released
			if old.drawn && !d.closes.Equal(old.closes) {
				return command.Refused("drawn")
			}
		} else {
			d.epoch = f.GetEpochId()
		}
		if !command.IsUUID(d.epoch) {
			return command.Missing("epoch")
		}
		e, err := catalog.Find(ctx, tx, d.epoch)
		if errors.Is(err, catalog.ErrNotFound) {
			return command.Missing("epoch")
		}
		if err != nil {
			return err
		}
		if d.first.Before(e.First) || d.last.After(e.Last) {
			return command.Invalid("days")
		}
		var before []string
		var was string
		if d.id == "" {
			if err := tx.QueryRow(ctx, `INSERT INTO special_days (epoch_id, name, first_day, last_day, window_opens, window_closes, in_year_report, draw_seed)
				VALUES ($1::uuid, $2, $3::date, $4::date, $5, $6, $7, $8) RETURNING special_day_id::text, row_version`,
				d.epoch, d.name, command.ISO(d.first), command.ISO(d.last), d.opens, d.closes, d.inReport, catalog.RandomSeed()).Scan(&d.id, &d.version); err != nil {
				return err
			}
		} else {
			if before, err = audience(ctx, tx, old); err != nil {
				return err
			}
			if was, err = audienceKey(ctx, tx, d.id); err != nil {
				return err
			}
			var outside bool
			if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM special_offerings o JOIN special_offering_days x ON x.offering_id = o.offering_id
				WHERE o.special_day_id = $1::uuid AND x.day NOT BETWEEN $2::date AND $3::date)`, d.id, command.ISO(d.first), command.ISO(d.last)).Scan(&outside); err != nil {
				return err
			}
			if outside {
				return command.Refused("offering_days")
			}
			if err := tx.QueryRow(ctx, `UPDATE special_days SET name = $2, first_day = $3::date, last_day = $4::date, window_opens = $5, window_closes = $6, in_year_report = $7,
				row_version = row_version + 1 WHERE special_day_id = $1::uuid RETURNING row_version`,
				d.id, d.name, command.ISO(d.first), command.ISO(d.last), d.opens, d.closes, d.inReport).Scan(&d.version); err != nil {
				return err
			}
		}
		if err := name(ctx, tx, d.id, f); err != nil {
			return err
		}
		if err := queueDraw(ctx, tx, now, d); err != nil {
			return err
		}
		if old.id != "" {
			if err := s.follow(ctx, tx, now, p.UserID, old, d, before, was); err != nil {
				return err
			}
		}
		return s.answer(ctx, tx, now, d.id, &out.Day)
	})
	return out, s.seen(ctx, err, func(tx pgx.Tx, now time.Time) error {
		d, err := findDay(ctx, tx, out.GetDay().GetId(), "")
		if err != nil {
			return err
		}
		out.Day, err = wireDay(ctx, tx, now, d)
		return err
	})
}

// answer reads a special day after its change and tells the open pages.
func (s *Service) answer(ctx context.Context, tx pgx.Tx, now time.Time, id string, out **epochsv1.SpecialDay) error {
	d, err := findDay(ctx, tx, id, "")
	if err != nil {
		return err
	}
	if *out, err = wireDay(ctx, tx, now, d); err != nil {
		return err
	}
	return changed(ctx, tx, now, d)
}

// follow is what comes after a change of a special day: whoever it holds for no more loses her enrolments, a decision about an offering that no longer
// clashes is taken back, and of a released one everybody concerned hears once.
func (s *Service) follow(ctx context.Context, tx pgx.Tx, now time.Time, actor string, old, d day, before []string, was string) error {
	after, err := audience(ctx, tx, d)
	if err != nil {
		return err
	}
	b := notify.NewBatch(actor, now)
	// Whom it holds for no more hears below that it ended for her, so not of her place as well.
	ended := slices.DeleteFunc(slices.Clone(before), func(id string) bool { return slices.Contains(after, id) })
	if _, err := settle(ctx, tx, now, b, d, ended); err != nil {
		return err
	}
	list, err := offeringsOf(ctx, tx, d.id)
	if err != nil {
		return err
	}
	for _, o := range list {
		if err := promote(ctx, tx, now, b, d, o); err != nil {
			return err
		}
	}
	if err := settleCovers(ctx, tx, now, b, d); err != nil {
		return err
	}
	if !d.released {
		return b.Close(ctx, tx)
	}
	names, err := audienceKey(ctx, tx, d.id)
	if err != nil {
		return err
	}
	windowMoved := !old.opens.Equal(d.opens) || !old.closes.Equal(d.closes)
	moved := old.name != d.name || !old.first.Equal(d.first) || !old.last.Equal(d.last)
	for _, id := range ended {
		if err := s.tellDay(ctx, tx, now, b, old, id, KindEnded, ""); err != nil {
			return err
		}
	}
	for _, id := range after {
		kind := KindChanged
		switch {
		case !slices.Contains(before, id):
			kind = KindReleased
		case !moved:
			// Only the window is another one: whoever enrols herself hears of it.
			own, err := byFamily(ctx, tx, now, id)
			if err != nil {
				return err
			}
			if !windowMoved || !own {
				continue
			}
			kind = KindWindow
		}
		if err := s.tellDay(ctx, tx, now, b, d, id, kind, old.name+", "+span(old)); err != nil {
			return err
		}
	}
	if moved || windowMoved || was != names {
		if err := tellTeachers(ctx, tx, b, d, list, ""); err != nil {
			return err
		}
	}
	return b.Close(ctx, tx)
}

func swiss(t time.Time) string { return t.Format("02.01.2006") }

func moment(t time.Time) string { return t.In(clock.Zurich).Format("02.01.2006, 15:04") }

// span are the days of a special day as a notice writes them.
func span(d day) string { return spanOf([]time.Time{d.first, d.last}) }

func spanOf(days []time.Time) string {
	first, last := days[0], days[len(days)-1]
	if first.Equal(last) {
		return swiss(first)
	}
	return swiss(first) + "–" + swiss(last)
}

// family are the accounts of a child and of her guardians who are told of her timetable, never one whom a pickup restriction names.
func family(ctx context.Context, tx pgx.Tx, now time.Time, student string) ([]string, error) {
	return ids(ctx, tx, `
		SELECT DISTINCT u FROM (SELECT user_id::text AS u FROM students WHERE student_id = $1::uuid
		    UNION ALL SELECT g.user_id::text FROM student_guardians sg JOIN guardians g ON g.guardian_id = sg.guardian_id
		    WHERE sg.student_id = $1::uuid AND sg.valid_period @> $2::date AND guardian_is_told(sg.info_only, sg.informed, sg.custody, sg.academic_view)) x
		WHERE u IS NOT NULL AND NOT pickup_restricted($1::uuid, u::uuid, daterange($2::date, NULL)) ORDER BY u`, student, command.ISO(command.Today(now)))
}

// coaches are the coach of a child and whoever stands in for the coach today.
func coaches(ctx context.Context, tx pgx.Tx, now time.Time, student string) ([]string, error) {
	return ids(ctx, tx, `SELECT DISTINCT x::text FROM (SELECT `+catalog.CoachSQL("$1::uuid", "$2::date")+` AS c) k,
		LATERAL unnest(ARRAY[k.c, coach_deputy_for(k.c, $1::uuid, $2::date)]) x WHERE x IS NOT NULL ORDER BY 1`, student, command.ISO(command.Today(now)))
}

// byFamily tells whether somebody of the family enrols the child (student_enrolled_by).
func byFamily(ctx context.Context, tx pgx.Tx, now time.Time, student string) (bool, error) {
	var by *string
	err := tx.QueryRow(ctx, `SELECT student_enrolled_by($1::uuid, $2::date)`, student, command.ISO(command.Today(now))).Scan(&by)
	return by != nil && *by != "COACH", err
}

// tellDay tells a child and her parents of a special day; where the family enrols her, a release names the window.
func (s *Service) tellDay(ctx context.Context, tx pgx.Tx, now time.Time, b *notify.Batch, d day, student, kind, before string) error {
	users, err := family(ctx, tx, now, student)
	if err != nil {
		return err
	}
	n := notify.Notice{Kind: kind, SubjectKind: notify.SubjectStudent, SubjectID: student, RelatedID: d.id,
		Params: notify.Params{Subject: d.name, After: span(d), Before: before}}
	if kind == KindWindow {
		n.Params.From, n.Params.Until = moment(d.opens), moment(d.closes)
	}
	if kind == KindReleased {
		n.Params.Before = ""
		own, err := byFamily(ctx, tx, now, student)
		if err != nil {
			return err
		}
		if own && now.Before(d.closes) {
			n.Params.Before, n.Params.From, n.Params.Until = "window", moment(d.opens), moment(d.closes)
		}
	}
	_, err = b.Add(ctx, tx, n, users...)
	return err
}

// tellTeachers tells whoever holds an offering of the special day that it changed, or is gone.
func tellTeachers(ctx context.Context, tx pgx.Tx, b *notify.Batch, d day, list []offering, after string) error {
	var users []string
	for _, o := range list {
		users = append(users, o.teachers...)
	}
	users = unique(users)
	_, err := b.Add(ctx, tx, notify.Notice{Kind: KindTeacherDay, SubjectKind: notify.SubjectAccount, RelatedID: d.id,
		Params: notify.Params{Subject: d.name, Before: span(d), After: after}}, users...)
	return err
}

// ReleaseSpecialDay implements the RPC. See the contract in special_days.proto.
func (s *Service) ReleaseSpecialDay(ctx context.Context, req *epochsv1.ReleaseSpecialDayRequest) (*epochsv1.ReleaseSpecialDayResponse, error) {
	p, err := command.Principal(ctx)
	if err != nil {
		return nil, err
	}
	out := &epochsv1.ReleaseSpecialDayResponse{}
	err = s.run.Change(ctx, p, req.GetIdempotencyKey(), "ReleaseSpecialDay", out, func(tx pgx.Tx, now time.Time) error {
		if _, err := catalog.Prepares(ctx, tx, p); err != nil {
			return err
		}
		d, err := lockDay(ctx, tx, req.GetSpecialDayId())
		if err != nil {
			return err
		}
		if d.version != req.GetRowVersion() {
			return command.Stale()
		}
		if !d.yearReleased {
			return command.Refused("year_not_released")
		}
		if d.released {
			return s.answer(ctx, tx, now, d.id, &out.Day)
		}
		if _, err := tx.Exec(ctx, `UPDATE special_days SET released_at = $2, row_version = row_version + 1 WHERE special_day_id = $1::uuid`, d.id, now); err != nil {
			return err
		}
		children, err := audience(ctx, tx, d)
		if err != nil {
			return err
		}
		b := notify.NewBatch(p.UserID, now)
		for _, id := range children {
			if err := s.tellDay(ctx, tx, now, b, d, id, KindReleased, ""); err != nil {
				return err
			}
		}
		if err := b.Close(ctx, tx); err != nil {
			return err
		}
		return s.answer(ctx, tx, now, d.id, &out.Day)
	})
	return out, s.seen(ctx, err, func(tx pgx.Tx, now time.Time) error {
		d, err := findDay(ctx, tx, out.GetDay().GetId(), "")
		if err != nil {
			return err
		}
		out.Day, err = wireDay(ctx, tx, now, d)
		return err
	})
}

// DeleteSpecialDay implements the RPC. See the contract in special_days.proto.
func (s *Service) DeleteSpecialDay(ctx context.Context, req *epochsv1.DeleteSpecialDayRequest) (*epochsv1.DeleteSpecialDayResponse, error) {
	p, err := command.Principal(ctx)
	if err != nil {
		return nil, err
	}
	out := &epochsv1.DeleteSpecialDayResponse{}
	return out, s.run.Change(ctx, p, req.GetIdempotencyKey(), "DeleteSpecialDay", out, func(tx pgx.Tx, now time.Time) error {
		if _, err := catalog.Prepares(ctx, tx, p); err != nil {
			return err
		}
		d, err := lockDay(ctx, tx, req.GetSpecialDayId())
		if err != nil {
			return err
		}
		if d.version != req.GetRowVersion() {
			return command.Stale()
		}
		children, err := audience(ctx, tx, d)
		if err != nil {
			return err
		}
		list, err := offeringsOf(ctx, tx, d.id)
		if err != nil {
			return err
		}
		b := notify.NewBatch(p.UserID, now)
		covers, err := coversOf(ctx, tx, d.id)
		if err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `DELETE FROM special_days WHERE special_day_id = $1::uuid`, d.id); err != nil {
			return err
		}
		if d.released {
			for _, id := range children {
				if err := s.tellDay(ctx, tx, now, b, d, id, KindEnded, ""); err != nil {
					return err
				}
			}
		}
		if err := tellTeachers(ctx, tx, b, d, list, gone); err != nil {
			return err
		}
		for _, c := range covers {
			if err := c.tell(ctx, tx, now, b, gone); err != nil {
				return err
			}
		}
		if err := b.Close(ctx, tx); err != nil {
			return err
		}
		return changed(ctx, tx, now, d)
	})
}
