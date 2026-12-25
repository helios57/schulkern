package catalog

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"time"
	"uuid"

	"github.com/jackc/pgx/v5"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/encoding/protowire"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/timestamppb"

	"github.com/helios57/schulkern/backend/internal/clock"
	"github.com/helios57/schulkern/backend/internal/core/audit"
	"github.com/helios57/schulkern/backend/internal/core/events"
	"github.com/helios57/schulkern/backend/internal/core/jobs"
	"github.com/helios57/schulkern/backend/internal/core/notify"
	"github.com/helios57/schulkern/backend/internal/core/session"
	epochsv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/epochs/v1"
	"github.com/helios57/schulkern/backend/internal/i18n"
)

// The year planning (slice 2D.21; REQ-CUST-ACAD-045; ADR-27): the date from which every epoch of a school year whose
// enrolment window has not closed takes enrolments, kept in epoch_year_settings.

// YearAuditField is the field of the audit row of a change of the date (action SETTINGS_CHANGED, subject the school, related
// the school year): the date before and after, "" for none.
const YearAuditField = "year_planning"

// YearEventType is the live event of a change of the date (scope school).
const YearEventType = "schulkern.epochs.v1.YearPlanningChanged"

// KindYearPlanningOpen is the neutral notice that the enrolment for the whole school year is open (PROFILES §3): subject the
// reader's own account, no child and no module in it.
const KindYearPlanningOpen = "epochs.year_planning_open"

// JobYearPlanningOpen sends that notice when the date is reached. Its payload is the school year's ID (field 1) and the date as
// Unix seconds of its first instant in Zurich (field 2), so a job for a date that was moved or cleared since does nothing.
const JobYearPlanningOpen = "epochs.year_planning_open"

var errYearDate = fmt.Errorf("%w: year_planning_date", ErrInvalid)

// YearPlanning is the date of the year planning of a school year; the zero time without one.
func YearPlanning(ctx context.Context, db DB, yearID string) (time.Time, error) {
	var d *time.Time
	err := db.QueryRow(ctx, `SELECT year_planning_from FROM epoch_year_settings WHERE academic_year_id = $1::uuid`, yearID).Scan(&d)
	if errors.Is(err, pgx.ErrNoRows) || (err == nil && d == nil) {
		return time.Time{}, nil
	}
	if err != nil {
		return time.Time{}, fmt.Errorf("epochs: reading the year planning: %w", err)
	}
	return *d, nil
}

// LastClose is the closing instant of the latest enrolment window of the school year; ok is false without an epoch.
func LastClose(ctx context.Context, db DB, yearID string) (t time.Time, ok bool, err error) {
	var last *time.Time
	if err = db.QueryRow(ctx, `SELECT max(upper(enrolment_window)) FROM epochs WHERE academic_year_id = $1::uuid`, yearID).Scan(&last); err != nil {
		return time.Time{}, false, fmt.Errorf("epochs: reading the windows: %w", err)
	}
	if last == nil {
		return time.Time{}, false, nil
	}
	return *last, true, nil
}

func dayText(t time.Time) string {
	if t.IsZero() {
		return ""
	}
	return t.Format(time.DateOnly)
}

func yearPayload(yearID string, at time.Time) []byte {
	b := protowire.AppendString(protowire.AppendTag(nil, 1, protowire.BytesType), yearID)
	return protowire.AppendVarint(protowire.AppendTag(b, 2, protowire.VarintType), uint64(at.Unix()))
}

// yearPayloadOf reads the payload of JobYearPlanningOpen.
func yearPayloadOf(b []byte) (yearID string, at time.Time, ok bool) {
	// The same two fields as the window jobs: a string and a Unix time.
	yearID, at, ok = OpenPayload(b)
	return yearID, at, ok
}

// SetYearPlanningDate sets, moves or clears the date of the year planning of a school year, once per idempotency key. A
// date of today or earlier sends the one notice at once, a later one queues the job for its first instant (a moved date
// queues a new job; the old one finds its date gone).
func (s *Service) SetYearPlanningDate(ctx context.Context, req *epochsv1.SetYearPlanningDateRequest) (*epochsv1.SetYearPlanningDateResponse, error) {
	p, ok := session.PrincipalFrom(ctx)
	if !ok {
		return nil, status.Error(codes.Unauthenticated, "no session")
	}
	key := req.GetIdempotencyKey()
	if _, err := uuid.Parse(key); err != nil {
		return nil, status.Error(codes.InvalidArgument, "idempotency_key")
	}
	if _, err := uuid.Parse(req.GetYearId()); req.GetYearId() != "" && err != nil {
		return nil, status.Error(codes.InvalidArgument, "year_id")
	}
	var date time.Time
	if req.GetDate() != nil {
		var good bool
		if date, good = day(req.GetDate()); !good {
			return nil, status.Error(codes.InvalidArgument, "date")
		}
	}
	now := s.clock.Now()
	out := &epochsv1.SetYearPlanningDateResponse{}
	err := pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtext('command:' || $1))`, key); err != nil {
			return err
		}
		var stored []byte
		var owner, method string
		err := tx.QueryRow(ctx, `SELECT response, user_id::text, method FROM processed_commands WHERE idempotency_key = $1::uuid`, key).
			Scan(&stored, &owner, &method)
		if err == nil {
			if owner != p.UserID || method != "SetYearPlanningDate" {
				return errKeyReused
			}
			return proto.Unmarshal(stored, out)
		}
		if !errors.Is(err, pgx.ErrNoRows) {
			return err
		}
		year, found, err := ChooseYear(ctx, tx, Day(now), req.GetYearId())
		if err != nil {
			return err
		}
		if !found {
			return errNoYear
		}
		// The school year first (as SaveEpoch does), so a save of its epochs and this one run one after the other.
		if err := LockYear(ctx, tx, year.ID); err != nil {
			return err
		}
		if !date.IsZero() {
			last, any, err := LastClose(ctx, tx, year.ID)
			if err != nil {
				return err
			}
			if !any || date.After(Day(last)) {
				return errYearDate
			}
		}
		before, err := YearPlanning(ctx, tx, year.ID)
		if err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `
			INSERT INTO epoch_year_settings (academic_year_id, year_planning_from, updated_at) VALUES ($1::uuid, NULLIF($2, '')::date, $3)
			ON CONFLICT (academic_year_id) DO UPDATE SET year_planning_from = EXCLUDED.year_planning_from, updated_at = EXCLUDED.updated_at`,
			year.ID, dayText(date), now); err != nil {
			return err
		}
		if !before.Equal(date) {
			if err := audit.Append(ctx, tx, now, audit.Entry{
				ActorUserID: p.UserID, ActorRoles: p.Roles, Action: audit.SettingsChanged, SubjectKind: audit.KindSchool,
				SubjectID: audit.SchoolID, RelatedID: year.ID, Field: YearAuditField, Before: dayText(before), After: dayText(date),
			}); err != nil {
				return err
			}
			// A message of one string always marshals.
			payload, _ := proto.Marshal(&epochsv1.YearPlanningChanged{YearId: year.ID})
			// Of a year in preparation only staff hears (REQ-CUST-GOV-062, slice 11A.2a).
			scopes := []string{events.ScopeSchool}
			var released bool
			if err := tx.QueryRow(ctx, `SELECT year_released($1::uuid)`, year.ID).Scan(&released); err != nil {
				return err
			}
			if !released {
				scopes = []string{events.ScopeOffice, events.ScopeTeachers}
			}
			if err := events.Append(ctx, tx, now, events.New{
				Scopes: scopes, Type: YearEventType, EntityID: year.ID, RowVersion: now.UnixMicro(), Payload: payload,
			}); err != nil {
				return err
			}
		}
		if !date.IsZero() {
			if err := scheduleYearOpen(ctx, tx, now, year, date); err != nil {
				return err
			}
			out.YearPlanningFrom = dateProto(date)
		}
		out.YearId, out.SavedAt = year.ID, timestamppb.New(now)
		response, err := proto.Marshal(out)
		if err != nil {
			return err
		}
		_, err = tx.Exec(ctx, `
			INSERT INTO processed_commands (idempotency_key, user_id, method, response, created_at)
			VALUES ($1::uuid, $2::uuid, 'SetYearPlanningDate', $3, $4)`, key, p.UserID, response, now)
		return err
	})
	switch {
	case err == nil:
		return out, nil
	case errors.Is(err, ErrInvalid):
		return nil, invalidArgument(err)
	case errors.Is(err, errNoYear):
		return nil, status.Error(codes.FailedPrecondition, "no_year")
	case errors.Is(err, errKeyReused):
		return nil, status.Error(codes.InvalidArgument, "idempotency_key")
	}
	return nil, s.internal("saving the year planning", err)
}

// scheduleYearOpen sends the notice at once when the date has been reached and the school year is the one of today, else
// queues the job for the first instant of the date (or, for a year that is not the year of today yet, for the day it becomes it).
func scheduleYearOpen(ctx context.Context, tx pgx.Tx, now time.Time, year Year, date time.Time) error {
	first := time.Date(date.Year(), date.Month(), date.Day(), 0, 0, 0, 0, clock.Zurich)
	ahead, again, err := YearAheadUntil(ctx, tx, year.ID, now)
	if err != nil {
		return err
	}
	runAt := first
	if ahead && again.After(runAt) {
		runAt = again
	}
	if !runAt.After(now) && !ahead {
		return TellYearOpen(ctx, tx, now, year.ID, date)
	}
	return jobs.Enqueue(ctx, tx, now, jobs.New{Feature: "epochs", Kind: JobYearPlanningOpen, Payload: yearPayload(year.ID, first), RunAt: runAt,
		IdempotencyKey: JobYearPlanningOpen + ":" + year.ID + ":" + strconv.FormatInt(first.Unix(), 10) + ":" + strconv.FormatInt(runAt.Unix(), 10)})
}

// TellYearOpen sends the one neutral notice *Einschreibung für das ganze Schuljahr offen* to the students with a login and
// the guardians with custody or academic view (never an information-only one), once per person, and marks the school year as
// told: it does nothing when the date is not the one given any more (moved or cleared) or the notice went out already.
func TellYearOpen(ctx context.Context, tx pgx.Tx, now time.Time, yearID string, date time.Time) error {
	var from, sent *time.Time
	err := tx.QueryRow(ctx, `SELECT year_planning_from, opened_notice_at FROM epoch_year_settings WHERE academic_year_id = $1::uuid FOR UPDATE`, yearID).
		Scan(&from, &sent)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil
	}
	if err != nil {
		return err
	}
	if from == nil || !from.Equal(date) || sent != nil {
		return nil
	}
	// Nothing to open once the last window has closed: nobody is told and the year stays unmarked.
	if last, any, err := LastClose(ctx, tx, yearID); err != nil {
		return err
	} else if !any || !last.After(now) {
		return nil
	}
	// Everybody who belongs to the school year from the date on: enrolled at some time between the date (or the first day of the
	// year, when the date lies before it) and the end of the year, not only today (a date before the first day of the year tells the students who start on it); who left before the date
	// is not told.
	rows, err := tx.Query(ctx, `
		SELECT DISTINCT u FROM (
		    SELECT s.user_id::text AS u FROM students s JOIN student_enrollments se ON se.student_id = s.student_id
		            JOIN academic_years y ON y.academic_year_id = $1::uuid AND se.active_period && daterange(greatest($2::date, lower(y.period)), upper(y.period))
		    UNION ALL SELECT g.user_id::text FROM student_guardians sg JOIN guardians g ON g.guardian_id = sg.guardian_id
		            JOIN student_enrollments se ON se.student_id = sg.student_id
		            JOIN academic_years y ON y.academic_year_id = $1::uuid AND se.active_period && daterange(greatest($2::date, lower(y.period)), upper(y.period)) AND sg.valid_period && daterange(greatest($2::date, lower(y.period)), upper(y.period))
		            WHERE (sg.custody OR sg.academic_view) AND NOT sg.info_only) x
		WHERE u IS NOT NULL ORDER BY u`, yearID, dayText(date))
	if err != nil {
		return err
	}
	people, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		return err
	}
	b := notify.NewBatch("", now)
	for _, u := range people {
		if _, err := b.Add(ctx, tx, notify.Notice{Kind: KindYearPlanningOpen, SubjectKind: notify.SubjectAccount, SubjectID: u}, u); err != nil {
			return err
		}
	}
	if err := b.Close(ctx, tx); err != nil {
		return err
	}
	_, err = tx.Exec(ctx, `UPDATE epoch_year_settings SET opened_notice_at = $2 WHERE academic_year_id = $1::uuid`, yearID, now)
	return err
}

// YearOpenJob is the handler of JobYearPlanningOpen: at the first instant of the date it sends the notice once; a job whose
// date was moved or cleared does nothing, and a school year that is not the year of today yet waits for the day it becomes it.
func (s *Service) YearOpenJob(ctx context.Context, job jobs.Job) error {
	yearID, first, ok := yearPayloadOf(job.Payload)
	if !ok {
		s.log.Error("epochs: a year-planning job cannot be read", "class", "payload")
		return nil
	}
	now := s.clock.Now()
	err := pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		ahead, again, err := YearAheadUntil(ctx, tx, yearID, now)
		if err != nil {
			return err
		}
		if ahead {
			return jobs.Enqueue(ctx, tx, now, jobs.New{Feature: "epochs", Kind: JobYearPlanningOpen, Payload: job.Payload, RunAt: again,
				IdempotencyKey: JobYearPlanningOpen + ":" + yearID + ":" + strconv.FormatInt(first.Unix(), 10) + ":" + strconv.FormatInt(again.Unix(), 10)})
		}
		return TellYearOpen(ctx, tx, now, yearID, Day(first))
	})
	if err != nil {
		return jobs.Classify("database", err)
	}
	return nil
}

// YearRenderer is the text of the notice in the notification list: it links to the planner.
func YearRenderer() notify.Renderer {
	return notify.Renderer{Render: func(l i18n.Locale, _ notify.View) notify.Text {
		return notify.Text{Topic: i18n.T(l, i18n.NoticeTopicYearPlanning, nil), What: i18n.T(l, i18n.NoticeYearPlanningOpen, nil), Link: "/plan"}
	}}
}
