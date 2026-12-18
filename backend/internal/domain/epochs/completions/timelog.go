package completions

import (
	"context"
	"errors"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/proto"

	"github.com/helios57/schulkern/backend/internal/core/authz"
	"github.com/helios57/schulkern/backend/internal/core/session"
	"github.com/helios57/schulkern/backend/internal/domain/epochs/catalog"
	epochsv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/epochs/v1"
)

// The time log of an approved self module (slice 2F.4; REQ-CUST-ACAD-025; UJ-15.S33, E18): the student, or a guardian of a child without
// a login, logs a day, minutes and a note until the completion of the self module is recorded; the student, her guardians (not
// information only), her coach, every teacher and the school admin read. A fact for the coach, never a rule: no minimum is checked and
// nobody is told; the open screens of the circle, every teacher and the office follow.

// TimeLogEventType is the live event of a time entry saved or deleted.
const TimeLogEventType = "schulkern.epochs.v1.TimeLogChanged"

// The limits of an entry.
const (
	minMinutes = 5
	maxMinutes = 600
	maxNote    = 200
)

// logFacts are what a time log depends on.
type logFacts struct {
	student, title string
	tenths         int
	epoch          epochFacts
	recorded       bool
}

// logFactsOf reads an APPROVED self module with its epoch; NOT_FOUND "self_module" for any other.
func logFactsOf(ctx context.Context, db catalog.DB, id string) (logFacts, error) {
	var f logFacts
	err := db.QueryRow(ctx, `
		SELECT sm.student_id::text, sm.title, (sm.workload_ws * 10)::int, ep.epoch_id::text, ep.number, lower(ep.active_period), upper(ep.active_period) - 1,
		       mc.self_module_id IS NOT NULL
		FROM self_modules sm JOIN epochs ep ON ep.epoch_id = sm.epoch_id
		LEFT JOIN self_module_completions mc ON mc.self_module_id = sm.self_module_id
		WHERE sm.self_module_id = $1::uuid AND sm.state = 'APPROVED'`, id).
		Scan(&f.student, &f.title, &f.tenths, &f.epoch.id, &f.epoch.number, &f.epoch.first, &f.epoch.last, &f.recorded)
	if errors.Is(err, pgx.ErrNoRows) {
		return f, status.Error(codes.NotFound, "self_module")
	}
	return f, err
}

// logSight resolves the facts of a self module and what the caller may do with its log.
func logSight(ctx context.Context, db catalog.DB, now time.Time, p session.Principal, id string) (logFacts, sight, error) {
	if !isUUID(id) {
		return logFacts{}, sight{}, status.Error(codes.InvalidArgument, "self_module_id")
	}
	f, err := logFactsOf(ctx, db, id)
	if err != nil {
		if status.Code(err) == codes.NotFound {
			return f, sight{}, denyOr(p, err, "self_module")
		}
		return f, sight{}, err
	}
	sg, err := sightOf(ctx, db, now, p, f.student, true)
	if err != nil {
		return f, sight{}, err
	}
	if !sg.read {
		return f, sight{}, status.Error(codes.PermissionDenied, "self_module")
	}
	return f, sg, nil
}

// logView reads the entries of a self module, newest first, with the minutes of this week and in total.
func logView(ctx context.Context, db catalog.DB, today time.Time, id string, f logFacts, can bool) (*epochsv1.TimeLog, error) {
	out := &epochsv1.TimeLog{SelfModuleId: id, StudentId: f.student, Title: f.title, PlannedTenths: int32(f.tenths), FirstDay: localDate(f.epoch.first),
		LastDay: localDate(f.epoch.last), CanEdit: can && !f.recorded, Recorded: f.recorded}
	monday := today.AddDate(0, 0, -((int(today.Weekday()) + 6) % 7))
	rows, err := db.Query(ctx, `SELECT entry_id::text, worked_on, minutes, note FROM self_module_time_entries WHERE self_module_id = $1::uuid
		ORDER BY worked_on DESC, created_at DESC, entry_id DESC`, id)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var e epochsv1.TimeEntry
		var day time.Time
		var minutes int
		if err := rows.Scan(&e.Id, &day, &minutes, &e.Note); err != nil {
			return nil, err
		}
		e.WorkedOn, e.Minutes = localDate(day), int32(minutes)
		out.Entries = append(out.Entries, &e)
		out.TotalMinutes += e.Minutes
		if !day.Before(monday) && day.Before(monday.AddDate(0, 0, 7)) {
			out.WeekMinutes += e.Minutes
		}
	}
	return out, rows.Err()
}

// GetTimeLog reads the time log of a self module. See the contract in completions.proto.
func (s *Service) GetTimeLog(ctx context.Context, req *epochsv1.GetTimeLogRequest) (*epochsv1.GetTimeLogResponse, error) {
	p, err := principal(ctx)
	if err != nil {
		return nil, err
	}
	if !authz.Allow(authz.Subject{UserID: p.UserID, Roles: p.Roles}, authz.ActionPlanBuild) {
		return nil, status.Error(codes.PermissionDenied, "permission denied")
	}
	now := s.clock.Now()
	f, sg, err := logSight(ctx, s.db, now, p, req.GetSelfModuleId())
	if err != nil {
		return nil, s.done("reading the time log", err)
	}
	out, err := logView(ctx, s.db, catalog.Day(now), req.GetSelfModuleId(), f, sg.edit)
	if err != nil {
		return nil, s.done("reading the time log", err)
	}
	return &epochsv1.GetTimeLogResponse{Log: out}, nil
}

// change runs one write of a time log: the caller must write, the log must not be locked, and the live event follows.
func (s *Service) change(ctx context.Context, p session.Principal, key, method, id string, out *epochsv1.TimeLog, write func(tx pgx.Tx, now time.Time, f logFacts) error) error {
	return s.command(ctx, p, key, method, out, func(tx pgx.Tx, now time.Time) error {
		f, sg, err := logSight(ctx, tx, now, p, id)
		if err != nil {
			return err
		}
		if !sg.edit {
			return status.Error(codes.PermissionDenied, "self_module")
		}
		// The lock of RecordSelfModuleCompletion: an entry never commits after the completion.
		if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtext('completions:' || $1))`, id); err != nil {
			return err
		}
		// The completion may have been recorded while the lock was awaited.
		if f, err = logFactsOf(ctx, tx, id); err != nil {
			return err
		}
		if f.recorded {
			return status.Error(codes.FailedPrecondition, "time_log_locked")
		}
		if err := write(tx, now, f); err != nil {
			return err
		}
		v, err := logView(ctx, tx, catalog.Day(now), id, f, true)
		if err != nil {
			return err
		}
		proto.Merge(out, v)
		return nil
	})
}

// SaveTimeEntry adds or changes an entry. See the contract in completions.proto.
func (s *Service) SaveTimeEntry(ctx context.Context, req *epochsv1.SaveTimeEntryRequest) (*epochsv1.SaveTimeEntryResponse, error) {
	p, err := principal(ctx)
	if err != nil {
		return nil, err
	}
	if !authz.Allow(authz.Subject{UserID: p.UserID, Roles: p.Roles}, authz.ActionPlanBuild) {
		return nil, status.Error(codes.PermissionDenied, "permission denied")
	}
	id, entry := req.GetSelfModuleId(), req.GetEntryId()
	if entry != "" && !isUUID(entry) {
		return nil, status.Error(codes.InvalidArgument, "entry_id")
	}
	day, ok := dayOf(req.GetWorkedOn())
	if !ok || day == "" {
		return nil, status.Error(codes.InvalidArgument, "worked_on")
	}
	out := &epochsv1.TimeLog{}
	err = s.change(ctx, p, req.GetIdempotencyKey(), "SaveTimeEntry", id, out, func(tx pgx.Tx, now time.Time, f logFacts) error {
		// The errors a person can make in the form, in the order of the fields; nothing is saved.
		if m := req.GetMinutes(); m < minMinutes || m > maxMinutes {
			return status.Error(codes.InvalidArgument, "minutes")
		}
		when, err := time.Parse(time.DateOnly, day)
		if err != nil {
			return status.Error(codes.InvalidArgument, "worked_on")
		}
		if when.After(catalog.Day(now)) {
			return status.Error(codes.InvalidArgument, "date_future")
		}
		if when.Before(f.epoch.first) || when.After(f.epoch.last) {
			return status.Error(codes.InvalidArgument, "date_outside_epoch")
		}
		note := strings.TrimSpace(req.GetNote())
		if utf8.RuneCountInString(note) > maxNote {
			return status.Error(codes.InvalidArgument, "note")
		}
		if entry == "" {
			if _, err := tx.Exec(ctx, `
				INSERT INTO self_module_time_entries (self_module_id, worked_on, minutes, note, created_by, created_at, updated_at)
				VALUES ($1::uuid, $2::date, $3, $4, $5::uuid, $6, $6)`, id, day, req.GetMinutes(), note, p.UserID, now); err != nil {
				return err
			}
		} else {
			tag, err := tx.Exec(ctx, `UPDATE self_module_time_entries SET worked_on = $3::date, minutes = $4, note = $5, updated_at = $6
				WHERE entry_id = $1::uuid AND self_module_id = $2::uuid`, entry, id, day, req.GetMinutes(), note, now)
			if err != nil {
				return err
			}
			if tag.RowsAffected() == 0 {
				return status.Error(codes.NotFound, "entry")
			}
		}
		return announce(ctx, tx, now, f.student, TimeLogEventType, id, &epochsv1.TimeLogChanged{SelfModuleId: id})
	})
	if err != nil {
		return nil, s.done("saving the time entry", err)
	}
	return &epochsv1.SaveTimeEntryResponse{Log: out}, nil
}

// DeleteTimeEntry deletes an entry. See the contract in completions.proto.
func (s *Service) DeleteTimeEntry(ctx context.Context, req *epochsv1.DeleteTimeEntryRequest) (*epochsv1.DeleteTimeEntryResponse, error) {
	p, err := principal(ctx)
	if err != nil {
		return nil, err
	}
	if !authz.Allow(authz.Subject{UserID: p.UserID, Roles: p.Roles}, authz.ActionPlanBuild) {
		return nil, status.Error(codes.PermissionDenied, "permission denied")
	}
	id, entry := req.GetSelfModuleId(), req.GetEntryId()
	if !isUUID(entry) {
		return nil, status.Error(codes.InvalidArgument, "entry_id")
	}
	out := &epochsv1.TimeLog{}
	err = s.change(ctx, p, req.GetIdempotencyKey(), "DeleteTimeEntry", id, out, func(tx pgx.Tx, now time.Time, f logFacts) error {
		tag, err := tx.Exec(ctx, `DELETE FROM self_module_time_entries WHERE entry_id = $1::uuid AND self_module_id = $2::uuid`, entry, id)
		if err != nil || tag.RowsAffected() == 0 {
			return err
		}
		return announce(ctx, tx, now, f.student, TimeLogEventType, id, &epochsv1.TimeLogChanged{SelfModuleId: id})
	})
	if err != nil {
		return nil, s.done("deleting the time entry", err)
	}
	return &epochsv1.DeleteTimeEntryResponse{Log: out}, nil
}
