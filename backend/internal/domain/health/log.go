package health

import (
	"context"
	"log/slog"
	"slices"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"google.golang.org/protobuf/types/known/timestamppb"

	"github.com/helios57/schulkern/backend/internal/clock"
	"github.com/helios57/schulkern/backend/internal/core/accesslog"
	"github.com/helios57/schulkern/backend/internal/core/people"
	commonv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/common/v1"
	healthv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/health/v1"
)

// pageSize is how many entries a page holds.
const pageSize = 50

// Log implements HealthAccessLogService: the log for the DPO.
type Log struct {
	healthv1.UnimplementedHealthAccessLogServiceServer
	pool  *pgxpool.Pool
	clock clock.Clock
	log   *slog.Logger
	// denials are the counts of the service, written before somebody reads.
	denials *refusals
}

// Log returns the access log that this service writes.
func (s *Service) Log() *Log {
	return &Log{pool: s.pool, clock: s.clock, log: s.log, denials: s.denials}
}

var actions = map[healthv1.HealthAccessAction]accesslog.Action{
	healthv1.HealthAccessAction_HEALTH_ACCESS_ACTION_CREATE: accesslog.Create,
	healthv1.HealthAccessAction_HEALTH_ACCESS_ACTION_UPDATE: accesslog.Update,
	healthv1.HealthAccessAction_HEALTH_ACCESS_ACTION_READ:   accesslog.Read,
	healthv1.HealthAccessAction_HEALTH_ACCESS_ACTION_DELETE: accesslog.Delete,
	healthv1.HealthAccessAction_HEALTH_ACCESS_ACTION_DENIED: accesslog.Denied,
	healthv1.HealthAccessAction_HEALTH_ACCESS_ACTION_FAILED: accesslog.Failed,
	healthv1.HealthAccessAction_HEALTH_ACCESS_ACTION_EXPORT: accesslog.Export,
}

// midnight is the first instant of a day in Zurich, plus days; ok is false for no date.
func midnight(d *commonv1.LocalDate, days int) (time.Time, bool) {
	t := time.Date(int(d.GetYear()), time.Month(d.GetMonth()), int(d.GetDay()), 0, 0, 0, 0, clock.Zurich)
	ok := d.GetYear() >= 1900 && d.GetYear() <= 9999 && int(t.Month()) == int(d.GetMonth()) && t.Day() == int(d.GetDay())
	return t.AddDate(0, 0, days), ok
}

// ListHealthAccess lists the entries. The look is an entry of its own, which the database writes with it.
func (l *Log) ListHealthAccess(ctx context.Context, req *healthv1.ListHealthAccessRequest) (*healthv1.ListHealthAccessResponse, error) {
	p, err := principal(ctx)
	if err != nil {
		return nil, err
	}
	if err := l.denials.write(ctx, l.pool, l.clock.Now()); err != nil {
		return nil, done(l.log, "writing the counted refusals", err)
	}
	q := accesslog.Query{Below: req.GetBeforeNo(), Limit: pageSize + 1}
	if a, ok := actions[req.GetAction()]; ok {
		q.Actions = []accesslog.Action{a}
	}
	var ok bool
	if req.GetFrom() != nil {
		if q.From, ok = midnight(req.GetFrom(), 0); !ok {
			return nil, invalid("from")
		}
	}
	if req.GetTo() != nil {
		if q.To, ok = midnight(req.GetTo(), 1); !ok || !q.To.After(q.From) {
			return nil, invalid("to")
		}
	}
	out := &healthv1.ListHealthAccessResponse{}
	err = pgx.BeginFunc(ctx, l.pool, func(tx pgx.Tx) error {
		if name := strings.TrimSpace(req.GetStudentName()); name != "" {
			rows, err := tx.Query(ctx, `SELECT student_id::text FROM students WHERE position(lower($1) IN lower(first_name || ' ' || last_name)) > 0`, name)
			if err != nil {
				return err
			}
			if q.Students, err = pgx.CollectRows(rows, pgx.RowTo[string]); err != nil {
				return err
			}
			if q.Students == nil {
				q.Students = []string{}
			}
		}
		check, checked, err := accesslog.LatestCheck(ctx, tx, l.clock.Now())
		if err != nil {
			return err
		}
		if checked {
			out.Check = checkProto(check, l.clock.Now())
		}
		list, err := accesslog.ReadForDPO(ctx, tx, l.clock.Now(), p.UserID, q)
		if err != nil {
			return err
		}
		if len(list) > pageSize {
			list, out.More = list[:pageSize], true
		}
		// The views of a reader whom a pickup restriction names do not reach the log (REQ-CUST-SAFE-012).
		kept := people.LeftOut(ctx)
		list = slices.DeleteFunc(list, func(e accesslog.Logged) bool { return slices.Contains(kept, e.Student) })
		persons, students, err := names(ctx, tx, list)
		if err != nil {
			return err
		}
		for _, e := range list {
			out.Entries = append(out.Entries, &healthv1.HealthAccess{No: e.No, At: timestamppb.New(e.At), ActorName: persons[e.Actor], ActorRoles: strings.Split(e.Role, "|"),
				Action: actionProto(e.Action), StudentName: students[e.Student], Fields: e.Fields, Purpose: e.Purpose, Reason: e.Reason, AboutStudent: e.Student != ""})
		}
		return nil
	})
	if err != nil {
		return nil, done(l.log, "reading the access log", err)
	}
	return out, nil
}

func actionProto(a accesslog.Action) healthv1.HealthAccessAction {
	for p, stored := range actions {
		if stored == a {
			return p
		}
	}
	return healthv1.HealthAccessAction_HEALTH_ACCESS_ACTION_UNSPECIFIED
}

// names reads the names of the people and the students of the entries: the log holds only their IDs, so a name goes with its record.
func names(ctx context.Context, tx pgx.Tx, list []accesslog.Logged) (people, students map[string]string, err error) {
	read := func(sql string, ids []string) (map[string]string, error) {
		rows, err := tx.Query(ctx, sql, ids)
		if err != nil {
			return nil, err
		}
		out := map[string]string{}
		var id, name string
		_, err = pgx.ForEachRow(rows, []any{&id, &name}, func() error { out[id] = name; return nil })
		return out, err
	}
	actors, about := []string{}, []string{}
	for _, e := range list {
		if e.Actor != "" {
			actors = append(actors, e.Actor)
		}
		if e.Student != "" {
			about = append(about, e.Student)
		}
	}
	if people, err = read(`SELECT user_id::text, first_name || ' ' || last_name FROM users WHERE user_id = ANY($1::uuid[])`, actors); err != nil {
		return nil, nil, err
	}
	students, err = read(`SELECT student_id::text, first_name || ' ' || last_name FROM students WHERE student_id = ANY($1::uuid[])`, about)
	return people, students, err
}

func checkProto(c accesslog.Stored, now time.Time) *healthv1.AccessLogCheck {
	first, missing := c.First()
	return &healthv1.AccessLogCheck{At: timestamppb.New(c.At), Entries: c.Entries, BrokenAt: first, Missing: missing, BrokenNos: c.Broken(), AlertedAt: stamp(&c.AlertedAt),
		GoodExportAt: stamp(&c.BackupAt), BackupName: c.Backup, Overdue: c.NoSchema || c.Overdue(now), Incidents: int32(c.Incidents), LostIncidents: int32(c.LostIncidents)}
}

// CheckAccessLog checks the chain now.
func (l *Log) CheckAccessLog(ctx context.Context, _ *healthv1.CheckAccessLogRequest) (*healthv1.CheckAccessLogResponse, error) {
	out := &healthv1.CheckAccessLogResponse{}
	err := pgx.BeginFunc(ctx, l.pool, func(tx pgx.Tx) error {
		c, err := accesslog.RunCheck(ctx, tx, l.clock.Now())
		out.Check = checkProto(c, l.clock.Now())
		return err
	})
	if err != nil {
		return nil, done(l.log, "checking the access log", err)
	}
	return out, nil
}
