package onsite

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/helios57/schulkern/backend/internal/clock"
	"github.com/helios57/schulkern/backend/internal/core/audit"
	"github.com/helios57/schulkern/backend/internal/core/authz"
	"github.com/helios57/schulkern/backend/internal/core/command"
	"github.com/helios57/schulkern/backend/internal/core/jobs"
	"github.com/helios57/schulkern/backend/internal/core/notify"
	"github.com/helios57/schulkern/backend/internal/core/session"
	"github.com/helios57/schulkern/backend/internal/core/settings"
	corev1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/core/v1"
)

// The announced visits (*Besuche*, slice 7B.8; REQ-CUST-GOV-056). The name of a visitor stands in her row alone: no stored answer, notice, audit row or
// job holds it, and the row is deleted in the night after the day.

// The limits of a visit.
const (
	maxRemark   = 80
	maxKind     = 40
	maxKinds    = 30
	lookBackFor = 120 // days without school before a visit
)

// JobVisitRemind reminds the team of a visit; its payload is the ID.
const JobVisitRemind = "visits.remind"

// Visits implements VisitService.
type Visits struct {
	corev1.UnimplementedVisitServiceServer
	run   command.Runner
	hooks *Hooks
}

// WithHooks lets the features follow what changes (Hooks.AddFollower).
func (s *Visits) WithHooks(h *Hooks) *Visits {
	s.hooks = h
	return s
}

// follow tells the features of the day of a visitor who eats along.
func (s *Visits) follow(ctx context.Context, tx pgx.Tx, now time.Time, visits ...*visit) error {
	for _, v := range visits {
		if v == nil || !v.Eats {
			continue
		}
		if err := s.hooks.follow(ctx, tx, now, Moved{First: v.Day, Last: v.Day}); err != nil {
			return err
		}
	}
	return nil
}

// NewVisits returns the service. wake is the job runner's Wake (nil for none).
func NewVisits(pool *pgxpool.Pool, c clock.Clock, log *slog.Logger, wake func()) *Visits {
	return NewVisitsOn(command.Runner{Feature: "visits", Pool: pool, Clock: c, Log: log, Wake: wake})
}

// NewVisitsOn is NewServiceOn for the visits.
func NewVisitsOn(run command.Runner) *Visits { return &Visits{run: run} }

func visitor(ctx context.Context, action authz.Action) (session.Principal, error) {
	p, err := command.Principal(ctx)
	if err == nil && !authz.Allow(command.Subject(p), action) {
		err = command.Denied("visits")
	}
	return p, err
}

// visit is a stored visit.
type visit struct {
	ID, Site, Level, Parts, First, Last, Kind, Remark, By string
	Day                                                   time.Time
	Eats                                                  bool
	Version                                               int64
}

const visitColumns = `
	SELECT v.visit_id::text, coalesce(coalesce(v.site_id, (SELECT site_id FROM sites ORDER BY site_id LIMIT 1))::text, ''), coalesce(v.level_id::text, ''), v.parts::text,
	       v.first_name, v.last_name, coalesce(v.kind_id::text, ''), coalesce(v.remark, ''), coalesce(v.entered_by::text, ''), v.day, v.eats, v.row_version
	FROM visits v WHERE v.cancelled_at IS NULL AND v.day >= $1::date`

func readVisits(ctx context.Context, db Querier, now time.Time, more string, args ...any) ([]visit, error) {
	rows, err := db.Query(ctx, visitColumns+more, append([]any{today(now)}, args...)...)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (v visit, err error) {
		return v, r.Scan(&v.ID, &v.Site, &v.Level, &v.Parts, &v.First, &v.Last, &v.Kind, &v.Remark, &v.By, &v.Day, &v.Eats, &v.Version)
	})
}

// VisitsOn are the announced visits of a day that is not over yet, with their times; whoever answers a person asks for authz.ActionVisits first.
func VisitsOn(ctx context.Context, db Querier, now, day time.Time, p settings.SchoolDay) ([]Somebody, error) {
	return visitorsOn(ctx, db, now, day, p)
}

// visitorsOn are the visitors of a day that is not over yet, with their times.
func visitorsOn(ctx context.Context, db Querier, now, day time.Time, p settings.SchoolDay) ([]Somebody, error) {
	list, err := readVisits(ctx, db, now, ` AND v.day = $2::date`, day)
	if err != nil {
		return nil, fmt.Errorf("onsite: reading the visits: %w", err)
	}
	if len(list) == 0 {
		return nil, nil
	}
	kinds, err := readKinds(ctx, db)
	if err != nil {
		return nil, err
	}
	var out []Somebody
	for _, v := range list {
		x := Somebody{Kind: Visitor, ID: v.ID, First: v.First, Last: v.Last, SiteID: v.Site, LevelID: v.Level, Remark: v.Remark, Eats: v.Eats}
		if i := slices.IndexFunc(kinds, func(k *corev1.VisitKind) bool { return k.Id == v.Kind }); i >= 0 {
			x.Remark = kinds[i].Name
		}
		for i, part := range settings.DayParts {
			if from, until := p.Window(part); v.Parts[i] == '1' && from < until {
				x.Stays = append(x.Stays, Stay{from, until, Here, v.Site, v.Level})
			}
		}
		out = append(out, x)
	}
	return out, nil
}

func readKinds(ctx context.Context, db Querier) ([]*corev1.VisitKind, error) {
	rows, err := db.Query(ctx, `SELECT kind_id::text, name, removed_at IS NOT NULL FROM visit_kinds ORDER BY removed_at IS NOT NULL, position, kind_id`)
	if err != nil {
		return nil, fmt.Errorf("onsite: reading the kinds of visits: %w", err)
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (*corev1.VisitKind, error) {
		k := &corev1.VisitKind{}
		return k, r.Scan(&k.Id, &k.Name, &k.Removed)
	})
}

// ListVisits lists the visits of today and later.
func (s *Visits) ListVisits(ctx context.Context, req *corev1.ListVisitsRequest) (*corev1.ListVisitsResponse, error) {
	if _, err := visitor(ctx, authz.ActionVisits); err != nil {
		return nil, err
	}
	asked := day(req.GetDay())
	if req.GetDay() != nil && asked.IsZero() {
		return nil, command.Invalid("day")
	}
	out := &corev1.ListVisitsResponse{}
	err := s.run.Read(ctx, "reading the visits", func(tx pgx.Tx, now time.Time) error {
		list, err := readVisits(ctx, tx, now, ` ORDER BY v.day, lower(v.first_name), lower(v.last_name), v.visit_id`)
		if err != nil {
			return err
		}
		used := map[string]bool{}
		for _, v := range list {
			used[v.Kind] = true
			out.Visits = append(out.Visits, &corev1.Visit{Id: v.ID, Day: dateOf(v.Day), SiteId: v.Site, LevelId: v.Level, Parts: partsOf(v.Parts), FirstName: v.First,
				LastName: v.Last, KindId: v.Kind, Remark: v.Remark, Eats: v.Eats, Version: v.Version})
		}
		if out.Kinds, err = readKinds(ctx, tx); err != nil {
			return err
		}
		out.Kinds = slices.DeleteFunc(out.Kinds, func(k *corev1.VisitKind) bool { return k.Removed && !used[k.Id] })
		if out.Places, err = placesOf(ctx, tx); err != nil {
			return err
		}
		if err := tx.QueryRow(ctx, `SELECT to_char(remind_at, 'HH24:MI'), row_version FROM visit_settings`).Scan(&out.RemindAt, &out.SettingsVersion); err != nil {
			return err
		}
		if !asked.IsZero() {
			return tx.QueryRow(ctx, `SELECT NOT EXISTS (SELECT 1 FROM school_days($1::date, $1::date))`, asked).Scan(&out.NoSchool)
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}

// clean checks what a visit says by itself.
func clean(w *corev1.Visit, now time.Time) (visit, error) {
	v := visit{ID: w.GetId(), Site: w.GetSiteId(), Level: w.GetLevelId(), Kind: w.GetKindId(), Remark: strings.TrimSpace(w.GetRemark()), Day: day(w.GetDay()), Eats: w.GetEats(),
		First: strings.TrimSpace(w.GetFirstName()), Last: strings.TrimSpace(w.GetLastName())}
	if v.Day.Before(today(now)) || v.Day.After(today(now).AddDate(MaxAheadYears, 0, 0)) {
		return v, command.Invalid("day")
	}
	for field, name := range map[string]string{"first_name": v.First, "last_name": v.Last} {
		if name == "" || utf8.RuneCountInString(name) > MaxName {
			return v, command.Invalid(field)
		}
	}
	var ok bool
	if v.Parts, ok = bitsOf(w.GetParts()); !ok {
		return v, command.Invalid("parts")
	}
	if utf8.RuneCountInString(v.Remark) > maxRemark || v.Remark != "" && v.Kind != "" {
		return v, command.Invalid("remark")
	}
	if v.ID != "" && !command.IsUUID(v.ID) {
		return v, command.Invalid("visit_id")
	}
	return v, nil
}

// lockVisit reads a visit for a change; one that is over or cancelled is none.
func lockVisit(ctx context.Context, tx pgx.Tx, now time.Time, id string, version int64) (visit, error) {
	list, err := readVisits(ctx, tx, now, ` AND v.visit_id = $2::uuid FOR UPDATE OF v`, id)
	if err != nil {
		return visit{}, err
	}
	if len(list) == 0 {
		return visit{}, command.Missing("visit")
	}
	if list[0].Version != version {
		return visit{}, command.Stale()
	}
	return list[0], nil
}

// SaveVisit enters a visit or changes one.
func (s *Visits) SaveVisit(ctx context.Context, req *corev1.SaveVisitRequest) (*corev1.SaveVisitResponse, error) {
	p, err := visitor(ctx, authz.ActionVisits)
	if err != nil {
		return nil, err
	}
	out := &corev1.SaveVisitResponse{}
	err = s.run.Change(ctx, p, req.GetIdempotencyKey(), "SaveVisit", out, func(tx pgx.Tx, now time.Time) error {
		v, err := clean(req.GetVisit(), now)
		if err != nil {
			return err
		}
		if err := place(ctx, tx, v.Site, v.Level); err != nil {
			return err
		}
		var was *visit
		if v.ID != "" {
			old, err := lockVisit(ctx, tx, now, v.ID, req.GetVisit().GetVersion())
			if err != nil {
				return err
			}
			was = &old
		}
		if v.Kind != "" {
			// A removed kind stays where it is.
			var known bool
			if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM visit_kinds WHERE kind_id::text = $1 AND (removed_at IS NULL OR $2))`, v.Kind, was != nil && was.Kind == v.Kind).Scan(&known); err != nil {
				return err
			}
			if !known {
				return command.Invalid("kind_id")
			}
		}
		args := []any{v.Day, null(v.Site), null(v.Level), v.Parts, v.First, v.Last, null(v.Kind), null(v.Remark), v.Eats, now}
		if was == nil {
			v.By = p.UserID
			err = tx.QueryRow(ctx, `
				INSERT INTO visits (day, site_id, level_id, parts, first_name, last_name, kind_id, remark, eats, updated_at, entered_by)
				VALUES ($1, $2::uuid, $3::uuid, $4::text::bit(3), $5, $6, $7::uuid, $8, $9, $10, $11::uuid) RETURNING visit_id::text, row_version`, append(args, p.UserID)...).Scan(&v.ID, &v.Version)
		} else {
			v.By = was.By
			err = tx.QueryRow(ctx, `
				UPDATE visits SET day = $1, site_id = $2::uuid, level_id = $3::uuid, parts = $4::text::bit(3), first_name = $5, last_name = $6, kind_id = $7::uuid, remark = $8,
				       eats = $9, updated_at = $10, row_version = row_version + 1 WHERE visit_id = $11::uuid RETURNING row_version`, append(args, v.ID)...).Scan(&v.Version)
		}
		if err != nil {
			return err
		}
		out.Id, out.Version = v.ID, v.Version
		if was != nil {
			if err := tellChanged(ctx, tx, p.UserID, now, *was, &v); err != nil {
				return err
			}
			// Another day is reminded of again, another team at once if its time is over.
			if _, err := tx.Exec(ctx, `UPDATE visits SET reminded_at = NULL WHERE visit_id = $1::uuid`, v.ID); err != nil {
				return err
			}
		}
		if err := remind(ctx, tx, p.UserID, now, v, false); err != nil {
			return err
		}
		if err := s.follow(ctx, tx, now, was, &v); err != nil {
			return err
		}
		return Announce(ctx, tx, now)
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}

// CancelVisit takes a visit off the lists.
func (s *Visits) CancelVisit(ctx context.Context, req *corev1.CancelVisitRequest) (*corev1.CancelVisitResponse, error) {
	p, err := visitor(ctx, authz.ActionVisits)
	if err != nil {
		return nil, err
	}
	if !command.IsUUID(req.GetVisitId()) {
		return nil, command.Invalid("visit_id")
	}
	out := &corev1.CancelVisitResponse{}
	err = s.run.Change(ctx, p, req.GetIdempotencyKey(), "CancelVisit", out, func(tx pgx.Tx, now time.Time) error {
		was, err := lockVisit(ctx, tx, now, req.GetVisitId(), req.GetExpectedVersion())
		if err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `UPDATE visits SET cancelled_at = $2, row_version = row_version + 1 WHERE visit_id = $1::uuid`, was.ID, now); err != nil {
			return err
		}
		if err := tellChanged(ctx, tx, p.UserID, now, was, nil); err != nil {
			return err
		}
		if err := s.follow(ctx, tx, now, &was); err != nil {
			return err
		}
		return Announce(ctx, tx, now)
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}

// due is when the team of a visit is reminded: at the time of the school on the last school day before it.
func due(ctx context.Context, tx pgx.Tx, on time.Time) (time.Time, error) {
	var last *time.Time
	var at string
	if err := tx.QueryRow(ctx, `SELECT (SELECT max(d) FROM school_days($1::date - $2::int, $1::date - 1) d), to_char(remind_at, 'HH24:MI') FROM visit_settings`, on, lookBackFor).Scan(&last, &at); err != nil {
		return time.Time{}, err
	}
	before := on.AddDate(0, 0, -1)
	if last != nil {
		before = *last
	}
	clk, err := time.Parse("15:04", at)
	return time.Date(before.Year(), before.Month(), before.Day(), clk.Hour(), clk.Minute(), 0, 0, clock.Zurich), err
}

// remind tells the team of a visit when its time has come, else it queues the job for then. A visit of today is told to nobody. The job tells the whole
// team (again: who heard days ago that the visit was moved is reminded like the others); a change after the time only who has not just heard of it.
func remind(ctx context.Context, tx pgx.Tx, actor string, now time.Time, v visit, again bool) error {
	if !v.Day.After(today(now)) {
		return nil
	}
	at, err := due(ctx, tx, v.Day)
	if err != nil {
		return err
	}
	if at.After(now) {
		return jobs.Enqueue(ctx, tx, now, jobs.New{Feature: jobs.FeatureCore, Kind: JobVisitRemind, Payload: []byte(v.ID), RunAt: at,
			IdempotencyKey: JobVisitRemind + ":" + v.ID + ":" + at.Format(time.RFC3339)})
	}
	team, err := teamOf(ctx, tx, now, v)
	if err != nil {
		return err
	}
	rows, err := tx.Query(ctx, `SELECT x FROM unnest($2::uuid[]) x WHERE $3 OR NOT EXISTS (SELECT 1 FROM visit_told t WHERE t.visit_id = $1::uuid AND t.user_id = x) ORDER BY x`, v.ID, team.users, again)
	if err != nil {
		return err
	}
	users, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (id string, err error) { return id, r.Scan(&id) })
	if err != nil {
		return err
	}
	where, err := whereOf(ctx, tx, v)
	if err != nil {
		return err
	}
	mode := visitDay
	if v.Day.Equal(today(now).AddDate(0, 0, 1)) {
		mode = visitTomorrow
	}
	if team.nobody {
		mode += visitNoTeam
	}
	if err := tellVisit(ctx, tx, notify.NewBatch(actor, now).TellActor(), v, notify.Params{Subject: mode, Before: where}, users); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `INSERT INTO visit_told (visit_id, user_id) SELECT $1::uuid, unnest($2::uuid[]) ON CONFLICT DO NOTHING`, v.ID, team.users); err != nil {
		return err
	}
	_, err = tx.Exec(ctx, `UPDATE visits SET reminded_at = $2 WHERE visit_id = $1::uuid`, v.ID, now)
	return err
}

// remindAnew looks again when the teams of the visits that nobody was reminded of yet are told: a day off or another time of the reminder brings the time
// forward, or it is over already.
func remindAnew(ctx context.Context, tx pgx.Tx, actor string, now time.Time) error {
	list, err := readVisits(ctx, tx, now, ` AND v.reminded_at IS NULL ORDER BY v.visit_id FOR UPDATE OF v`)
	if err != nil {
		return err
	}
	for _, v := range list {
		if err := remind(ctx, tx, actor, now, v, true); err != nil {
			return err
		}
	}
	return nil
}

// LockCalendar implements settings.CalendarEffects: a visit needs no lock before the days of the school change.
func (Uses) LockCalendar(context.Context, pgx.Tx) error { return nil }

// CalendarChanged implements settings.CalendarEffects: the last school day before a visit may be another one now.
func (Uses) CalendarChanged(ctx context.Context, tx pgx.Tx, c settings.CalendarChange, now time.Time) error {
	return remindAnew(ctx, tx, c.ActorUserID, now)
}

// Remind is the job of a visit's reminder. What the visit is, and when it is due, is read then: when a day off has gone or the time is a later one, it
// is queued for then; an earlier time has queued a job of its own (remindAnew).
func (s *Visits) Remind(ctx context.Context, job jobs.Job) error {
	return jobs.Classify("database", pgx.BeginFunc(ctx, s.run.Pool, func(tx pgx.Tx) error {
		now := s.run.Clock.Now()
		list, err := readVisits(ctx, tx, now, ` AND v.visit_id = $2::uuid AND v.reminded_at IS NULL FOR UPDATE OF v`, string(job.Payload))
		if err != nil || len(list) == 0 {
			return err
		}
		return remind(ctx, tx, "", now, list[0], true)
	}))
}

// ForgetVisits deletes the visits of the days that are over.
func ForgetVisits(ctx context.Context, pool *pgxpool.Pool, now time.Time) error {
	if _, err := pool.Exec(ctx, `DELETE FROM visits WHERE day < $1::date`, today(now)); err != nil {
		return fmt.Errorf("onsite: deleting the visits that are over: %w", err)
	}
	return nil
}

type team struct {
	users []string
	// nobody: no team is planned there, so the office is told.
	nobody bool
}

// teamOf is who is told of a visit: whoever is planned at the site with its level, or for the whole site, on its day; without anybody the office; and
// always whoever entered it.
func teamOf(ctx context.Context, tx pgx.Tx, now time.Time, v visit) (team, error) {
	var out team
	adults, err := Adults(ctx, tx, v.Day, v.Day, "")
	if err != nil {
		return out, err
	}
	for _, a := range adults {
		for _, s := range a.Days[v.Day] {
			if a.Login() && s.There && s.SiteID == v.Site && (s.LevelID == "" || v.Level == "" || s.LevelID == v.Level) {
				out.users = append(out.users, a.ID)
				break
			}
		}
	}
	if out.users, err = readers(ctx, tx, now, out.users); err != nil {
		return out, err
	}
	if out.nobody = len(out.users) == 0; out.nobody {
		if out.users, err = offices(ctx, tx, now); err != nil {
			return out, err
		}
	}
	by, err := readers(ctx, tx, now, slices.DeleteFunc([]string{v.By}, func(id string) bool { return id == "" || slices.Contains(out.users, id) }))
	out.users = append(out.users, by...)
	return out, err
}

// readers are those of the accounts that may read the visits now (authz.ActionVisits): nobody hears of a visitor she could not open.
func readers(ctx context.Context, tx pgx.Tx, now time.Time, users []string) ([]string, error) {
	rows, err := tx.Query(ctx, `
		SELECT u.user_id::text FROM unnest($1::uuid[]) WITH ORDINALITY x (user_id, n) JOIN users u USING (user_id)
		WHERE roles_at(u.user_id, u.roles, $2) & $3 <> 0 AND u.status <> 'LOCKED' ORDER BY x.n`, users, now, int32(Counters))
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowTo[string])
}

// How a notice begins (Params.Subject): "tomorrow", "day", each with "+none" when no team is planned; "changed", "cancelled".
const (
	visitTomorrow  = "tomorrow"
	visitDay       = "day"
	visitNoTeam    = "+none"
	visitChanged   = "changed"
	visitCancelled = "cancelled"
)

// whereOf is a visit in a notice, without the name: "2027-01-14|110|Orientierungsschule Lernwil".
func whereOf(ctx context.Context, tx pgx.Tx, v visit) (string, error) {
	var name string
	if err := tx.QueryRow(ctx, `SELECT concat_ws(' ', (SELECT name FROM school_levels WHERE level_id::text = $1), (SELECT name FROM sites WHERE site_id::text = $2))`, v.Level, v.Site).Scan(&name); err != nil {
		return "", err
	}
	return v.Day.Format(time.DateOnly) + "|" + v.Parts + "|" + name, nil
}

// tellVisit writes one notice to each account. The visit is the other record, from which the list reads the name while it is there.
func tellVisit(ctx context.Context, tx pgx.Tx, batch *notify.Batch, v visit, params notify.Params, users []string) error {
	for _, id := range users {
		if _, err := batch.Add(ctx, tx, notify.Notice{Kind: notify.KindVisit, SubjectKind: notify.SubjectAccount, SubjectID: id, RelatedID: v.ID, Params: params}, id); err != nil {
			return err
		}
	}
	return batch.Close(ctx, tx)
}

// tellChanged tells whoever has heard of a visit that it changed, or with nil that it is cancelled; not of a change her notice would not show.
func tellChanged(ctx context.Context, tx pgx.Tx, actor string, now time.Time, was visit, is *visit) error {
	rows, err := tx.Query(ctx, `SELECT user_id::text FROM visit_told WHERE visit_id = $1::uuid ORDER BY 1`, was.ID)
	if err != nil {
		return err
	}
	users, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		return err
	}
	if users, err = readers(ctx, tx, now, users); err != nil || len(users) == 0 {
		return err
	}
	params := notify.Params{Subject: visitCancelled}
	if params.Before, err = whereOf(ctx, tx, was); err != nil {
		return err
	}
	if is != nil {
		params.Subject = visitChanged
		if params.After, err = whereOf(ctx, tx, *is); err != nil {
			return err
		}
		if params.After == params.Before && is.First == was.First && is.Last == was.Last {
			return nil
		}
	}
	return tellVisit(ctx, tx, notify.NewBatch(actor, now), was, params, users)
}

// SaveVisitSettings saves the kinds and the time of the reminder.
func (s *Visits) SaveVisitSettings(ctx context.Context, req *corev1.SaveVisitSettingsRequest) (*corev1.SaveVisitSettingsResponse, error) {
	p, err := visitor(ctx, authz.ActionVisitSettings)
	if err != nil {
		return nil, err
	}
	at, err := time.Parse("15:04", req.GetRemindAt())
	if err != nil {
		return nil, command.Invalid("remind_at")
	}
	var names []string
	for i, k := range req.GetKinds() {
		name := strings.TrimSpace(k.GetName())
		if name == "" || utf8.RuneCountInString(name) > maxKind || i >= maxKinds || slices.ContainsFunc(names, func(n string) bool { return strings.EqualFold(n, name) }) {
			return nil, command.Invalid("kind:" + strconv.Itoa(i))
		}
		names = append(names, name)
	}
	out := &corev1.SaveVisitSettingsResponse{}
	err = s.run.Change(ctx, p, req.GetIdempotencyKey(), "SaveVisitSettings", out, func(tx pgx.Tx, now time.Time) error {
		var was string
		if err := tx.QueryRow(ctx, `SELECT to_char(remind_at, 'HH24:MI'), row_version FROM visit_settings FOR UPDATE`).Scan(&was, &out.Version); err != nil {
			return err
		}
		if out.Version != req.GetExpectedVersion() {
			return command.Stale()
		}
		old, err := readKinds(ctx, tx)
		if err != nil {
			return err
		}
		old = slices.DeleteFunc(old, func(k *corev1.VisitKind) bool { return k.Removed })
		known := func(id string) bool {
			return slices.ContainsFunc(old, func(k *corev1.VisitKind) bool { return k.Id == id })
		}
		var keep, before []string
		for _, k := range old {
			before = append(before, k.Name)
		}
		for _, k := range req.GetKinds() {
			if k.GetId() != "" && (!known(k.GetId()) || slices.Contains(keep, k.GetId())) {
				return command.Invalid("kind_id")
			}
			keep = append(keep, k.GetId())
		}
		if slices.Equal(before, names) && was == at.Format("15:04") {
			return nil
		}
		// The names go out of the way first, so two of them can change places.
		if _, err := tx.Exec(ctx, `UPDATE visit_kinds SET removed_at = $1 WHERE removed_at IS NULL`, now); err != nil {
			return err
		}
		for i, name := range names {
			if keep[i] == "" {
				_, err = tx.Exec(ctx, `INSERT INTO visit_kinds (name, position) VALUES ($1, $2)`, name, i+1)
			} else {
				_, err = tx.Exec(ctx, `UPDATE visit_kinds SET name = $2, position = $3, removed_at = NULL WHERE kind_id = $1::uuid`, keep[i], name, i+1)
			}
			if err != nil {
				return err
			}
		}
		if err := tx.QueryRow(ctx, `UPDATE visit_settings SET remind_at = $1::text::time, row_version = row_version + 1 RETURNING row_version`, at.Format("15:04")).Scan(&out.Version); err != nil {
			return err
		}
		if err := settingsAudit(ctx, tx, now, p, before, was, names, at.Format("15:04")); err != nil {
			return err
		}
		// The visits that nobody was reminded of yet follow the new time.
		if err := remindAnew(ctx, tx, p.UserID, now); err != nil {
			return err
		}
		return Announce(ctx, tx, now)
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}

func settingsAudit(ctx context.Context, tx pgx.Tx, now time.Time, p session.Principal, before []string, was string, after []string, is string) error {
	text := func(kinds []string, at string) string {
		b, err := json.Marshal(struct {
			RemindAt string   `json:"remind_at"`
			Kinds    []string `json:"kinds"`
		}{at, kinds})
		if err != nil {
			return ""
		}
		return string(b)
	}
	return audit.Append(ctx, tx, now, audit.Entry{ActorUserID: p.UserID, ActorRoles: p.Roles, Action: audit.SettingsChanged, SubjectKind: audit.KindSchool,
		SubjectID: audit.SchoolID, Field: "visits", Before: text(before, was), After: text(after, is)})
}
