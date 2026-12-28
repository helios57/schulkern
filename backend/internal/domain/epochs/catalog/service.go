package catalog

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"time"
	"unicode/utf8"
	"uuid"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/timestamppb"

	"github.com/helios57/schulkern/backend/internal/clock"
	"github.com/helios57/schulkern/backend/internal/core/audit"
	"github.com/helios57/schulkern/backend/internal/core/dbfail"
	"github.com/helios57/schulkern/backend/internal/core/session"
	commonv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/common/v1"
	epochsv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/epochs/v1"
)

// WarningOverlap is the soft rule of two epochs of one year that overlap (PROTO-CONTRACTS §4).
const WarningOverlap = "EPOCHS_OVERLAP"

// WarningSpecialDays is the soft rule of a released special day that new dates would leave outside its epoch (REQ-CUST-ACAD-110).
const WarningSpecialDays = "SPECIAL_DAYS_OUTSIDE"

// AuditField is the field of an epoch's audit row (action SETTINGS_CHANGED, subject the school,
// related the epoch): its dates before and after.
const AuditField = "epoch"

// maxReason is the longest override reason (epochs.override_reason).
const maxReason = 500

// Service implements CatalogService (slice 2A.1: the epochs of the year).
type Service struct {
	epochsv1.UnimplementedCatalogServiceServer
	pool  Conn
	clock clock.Clock
	log   *slog.Logger
	// DaysMoved is what follows other days of an epoch, in the transaction of the change (the feature's wiring sets it: package covers imports this one).
	DaysMoved func(ctx context.Context, db DB, now time.Time, actor string) error
}

// Conn is what the service needs from the database: a pool, or the transaction of a caller that runs
// the service inside it (the demo seed, whose reset is one transaction); a transaction nests as a
// savepoint.
type Conn interface {
	Begin(ctx context.Context) (pgx.Tx, error)
	Exec(ctx context.Context, sql string, args ...any) (pgconn.CommandTag, error)
	QueryRow(ctx context.Context, sql string, args ...any) pgx.Row
	Query(ctx context.Context, sql string, args ...any) (pgx.Rows, error)
}

func (s *Service) internal(what string, err error) error {
	return dbfail.Internal(s.log, "epochs", what, err)
}

// answered is a status error as it is, and INTERNAL for anything else.
func (s *Service) answered(what string, err error) error {
	if st, ok := status.FromError(err); ok {
		return st.Err()
	}
	return s.internal(what, err)
}

// yearReleased is whether the school year is in preparation no more.
func yearReleased(ctx context.Context, db Querier, yearID string) (released bool, err error) {
	rows, err := db.Query(ctx, `SELECT year_released($1::uuid)`, yearID)
	if err != nil {
		return false, err
	}
	return pgx.CollectExactlyOneRow(rows, pgx.RowTo[bool])
}

// ListEpochs returns the epochs of the school year of the request (slice 2D.26): the one that holds today, else
// the next one, when none is named. It also lists the years to choose from.
func (s *Service) ListEpochs(ctx context.Context, req *epochsv1.ListEpochsRequest) (*epochsv1.ListEpochsResponse, error) {
	p, ok := session.PrincipalFrom(ctx)
	if !ok {
		return nil, status.Error(codes.Unauthenticated, "no session")
	}
	admin, err := Prepares(ctx, s.pool, p)
	if err != nil {
		return nil, s.answered("reading who prepares the epochs", err)
	}
	now := s.clock.Now()
	if _, err := uuid.Parse(req.GetYearId()); req.GetYearId() != "" && err != nil {
		return nil, status.Error(codes.InvalidArgument, "year_id")
	}
	year, ok, err := ChooseYear(ctx, s.pool, Day(now), req.GetYearId())
	if errors.Is(err, ErrInvalid) {
		return nil, invalidArgument(err)
	}
	if err != nil {
		return nil, s.internal("reading the school year", err)
	}
	out := &epochsv1.ListEpochsResponse{}
	if !ok {
		return out, nil
	}
	cur, current, err := YearOf(ctx, s.pool, Day(now))
	if err != nil {
		return nil, s.internal("reading the school year", err)
	}
	if current {
		out.Years = append(out.Years, &epochsv1.EpochYear{Id: cur.ID, FirstDay: dateProto(cur.First), LastDay: dateProto(cur.Last)})
	}
	if next, released, found, err := NextYear(ctx, s.pool, cur); err != nil {
		return nil, s.internal("reading the next school year", err)
	} else if found && (released || admin) {
		out.Years = append(out.Years, &epochsv1.EpochYear{Id: next.ID, FirstDay: dateProto(next.First), LastDay: dateProto(next.Last), Next: true})
	}
	// A year in preparation is the office's: a named person prepares the epochs of a released one.
	if !admin {
		released, err := yearReleased(ctx, s.pool, year.ID)
		if err != nil {
			return nil, s.internal("reading the school year", err)
		}
		if !released {
			if req.GetYearId() == "" {
				return &epochsv1.ListEpochsResponse{}, nil
			}
			return nil, status.Error(codes.InvalidArgument, "year_id")
		}
	}
	out.YearId = year.ID
	list, err := List(ctx, s.pool, year.ID)
	if err != nil {
		return nil, s.internal("listing", err)
	}
	out.YearFirstDay, out.YearLastDay = dateProto(year.First), dateProto(year.Last)
	planning, err := YearPlanning(ctx, s.pool, year.ID)
	if err != nil {
		return nil, s.internal("reading the year planning", err)
	}
	if !planning.IsZero() {
		out.YearPlanningFrom = dateProto(planning)
	}
	for _, e := range list {
		out.Epochs = append(out.Epochs, epochProto(e, now))
	}
	return out, nil
}

// errHeld ends the transaction of a save that a warning held back: nothing is written.
var errHeld = errors.New("epochs: held back by a warning")

var errKeyReused = errors.New("epochs: the idempotency key belongs to another command")

var errNoYear = errors.New("epochs: no school year")

// SaveEpoch creates or changes an epoch once per idempotency key. An overlap without a reason holds
// the save back and names it; with a reason it is saved, marked and audited.
func (s *Service) SaveEpoch(ctx context.Context, req *epochsv1.SaveEpochRequest) (*epochsv1.SaveEpochResponse, error) {
	p, ok := session.PrincipalFrom(ctx)
	if !ok {
		return nil, status.Error(codes.Unauthenticated, "no session")
	}
	// Who may comes before what she sent; the transaction asks again.
	if _, err := Prepares(ctx, s.pool, p); err != nil {
		return nil, s.answered("reading who prepares the epochs", err)
	}
	key := req.GetIdempotencyKey()
	if _, err := uuid.Parse(key); err != nil {
		return nil, status.Error(codes.InvalidArgument, "idempotency_key")
	}
	if _, err := uuid.Parse(req.GetId()); req.GetId() != "" && err != nil {
		return nil, status.Error(codes.InvalidArgument, "id")
	}
	if _, err := uuid.Parse(req.GetYearId()); req.GetYearId() != "" && err != nil {
		return nil, status.Error(codes.InvalidArgument, "year_id")
	}
	reason := strings.TrimSpace(req.GetOverrideReason())
	if utf8.RuneCountInString(reason) > maxReason {
		return nil, status.Error(codes.InvalidArgument, "override_reason")
	}
	message := strings.TrimSpace(req.GetMessage())
	if utf8.RuneCountInString(message) > MaxMessage {
		return nil, status.Error(codes.InvalidArgument, "message")
	}
	d, ok := datesOf(req.GetDates())
	if !ok {
		return nil, status.Error(codes.InvalidArgument, "dates")
	}
	if err := Check(d); err != nil {
		return nil, invalidArgument(err)
	}
	now := s.clock.Now()
	out := &epochsv1.SaveEpochResponse{}
	err := pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		// Two requests with one key run one after the other.
		if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtext('command:' || $1))`, key); err != nil {
			return err
		}
		var stored []byte
		var owner, method string
		err := tx.QueryRow(ctx, `SELECT response, user_id::text, method FROM processed_commands WHERE idempotency_key = $1::uuid`, key).
			Scan(&stored, &owner, &method)
		if err == nil {
			if owner != p.UserID || method != "SaveEpoch" {
				return errKeyReused
			}
			return proto.Unmarshal(stored, out)
		}
		if !errors.Is(err, pgx.ErrNoRows) {
			return err
		}
		admin, err := Prepares(ctx, tx, p)
		if err != nil {
			return err
		}
		var before Epoch
		yearID := ""
		if req.GetId() != "" {
			// The school year first, then the epoch: the epoch is read once the year is locked.
			err := tx.QueryRow(ctx, `SELECT academic_year_id::text FROM epochs WHERE epoch_id = $1::uuid`, req.GetId()).Scan(&yearID)
			if errors.Is(err, pgx.ErrNoRows) {
				return ErrNotFound
			}
			if err != nil {
				return err
			}
		} else {
			year, found, err := ChooseYear(ctx, tx, Day(now), req.GetYearId())
			if err != nil {
				return err
			}
			if !found {
				return errNoYear
			}
			yearID = year.ID
		}
		if req.GetId() != "" && req.GetYearId() != "" && req.GetYearId() != yearID {
			return errBadYear
		}
		if err := LockYear(ctx, tx, yearID); err != nil {
			return err
		}
		// The year of today too, when it is another one: the window check below reads its last day, which a change of its dates
		// (SaveCalendar) would move meanwhile.
		if cur, found, err := YearOf(ctx, tx, Day(now)); err != nil {
			return err
		} else if found && cur.ID != yearID {
			if err := LockYear(ctx, tx, cur.ID); err != nil {
				return err
			}
		}
		if req.GetId() != "" {
			if before, err = Get(ctx, tx, req.GetId()); err != nil {
				return err
			}
		}
		// The days of an epoch lie inside the days of its school year.
		yr, found, err := YearByID(ctx, tx, yearID)
		if err != nil {
			return err
		}
		if !found {
			return ErrNotFound
		}
		if d.First.Before(yr.First) || d.Last.After(yr.Last) {
			return fmt.Errorf("%w: outside_year", ErrInvalid)
		}
		// The window of a year that is not the year of today yet opens after the last day of the year of today:
		// until then the planner reads the other year, and the window would be closed when its year begins.
		if cur, found, err := YearOf(ctx, tx, Day(now)); err != nil {
			return err
		} else if found && cur.ID != yearID && yr.First.After(cur.Last) && !d.EnrolFirst.After(cur.Last) {
			return errWindowBefore
		}
		others, err := List(ctx, tx, yearID)
		if err != nil {
			return err
		}
		// Two epochs with the same days are one made twice: refused for everybody, also with a reason (REQ-CUST-ACAD-105).
		for _, e := range others {
			if e.ID != req.GetId() && e.First.Equal(d.First) && e.Last.Equal(d.Last) {
				return status.Error(codes.AlreadyExists, "epoch")
			}
		}
		o := Override{}
		hit, overlaps := FindOverlap(d, req.GetId(), others)
		if !admin {
			released, err := yearReleased(ctx, tx, yearID)
			if err != nil {
				return err
			}
			if err := maySave(released, before, overlaps); err != nil {
				return err
			}
		}
		outside, err := specialOutside(ctx, tx, req.GetId(), d)
		if err != nil {
			return err
		}
		if len(outside) > 0 && reason == "" {
			out.Warnings, out.SpecialDays = []string{WarningSpecialDays}, outside
		}
		if overlaps {
			if reason == "" {
				out.Warnings = append([]string{WarningOverlap}, out.Warnings...)
				out.Overlap = &epochsv1.EpochOverlap{
					Number: int32(hit.Epoch.Number), Dates: datesProto(hit.Epoch.Dates), FirstDay: dateProto(hit.First), LastDay: dateProto(hit.Last),
				}
				return errHeld
			}
			o = Override{Reason: reason, By: p.UserID, At: now}
		}
		if len(out.Warnings) > 0 {
			return errHeld
		}
		held := overlaps || len(outside) > 0
		var after Epoch
		if req.GetId() == "" {
			after, err = Insert(ctx, tx, yearID, d, RandomSeed(), o)
		} else {
			after, err = Update(ctx, tx, req.GetId(), d, o)
		}
		if err != nil {
			return err
		}
		if err := ScheduleOpen(ctx, tx, now, after.ID, after.Dates); err != nil {
			return err
		}
		if err := ScheduleDraw(ctx, tx, now, after.ID, after.Dates); err != nil {
			return err
		}
		if err := ScheduleReminders(ctx, tx, now, after.ID, after.Dates); err != nil {
			return err
		}
		// The reminders and the notice after this epoch and after the one before it, whose days follow this one's first day (slice 2F.10).
		moved := ""
		if req.GetId() == "" || !before.First.Equal(after.First) {
			moved = after.ID
		}
		if err := ScheduleCompletionJobs(ctx, tx, now, moved); err != nil {
			return err
		}
		was, is, why := "", auditJSON(after), ""
		if held {
			why = reason
		}
		if req.GetId() != "" {
			was = auditJSON(before)
		}
		if was != is || before.Overridden != after.Overridden {
			if err := audit.Append(ctx, tx, now, audit.Entry{
				ActorUserID: p.UserID, ActorRoles: p.Roles, Action: audit.SettingsChanged, SubjectKind: audit.KindSchool,
				SubjectID: audit.SchoolID, RelatedID: after.ID, Field: AuditField, Before: was, After: is,
				Reason: why, Override: why != "",
			}); err != nil {
				return err
			}
		}
		// An epoch with released offerings: students with a login, guardians and teachers are told (slice 2D.2).
		if req.GetId() != "" && before.Released > 0 {
			if err := tellDates(ctx, tx, p, now, before, after, message); err != nil {
				return err
			}
		}
		// A usual offering has no lesson outside its epoch, so a decision about one may not fit any more.
		if req.GetId() != "" && s.DaysMoved != nil && (!before.First.Equal(after.First) || !before.Last.Equal(after.Last)) {
			if err := s.DaysMoved(ctx, tx, now, p.UserID); err != nil {
				return err
			}
		}
		out.Epoch, out.SavedAt = epochProto(after, now), timestamppb.New(now)
		response, err := proto.Marshal(out)
		if err != nil {
			return err
		}
		_, err = tx.Exec(ctx, `
			INSERT INTO processed_commands (idempotency_key, user_id, method, response, created_at)
			VALUES ($1::uuid, $2::uuid, 'SaveEpoch', $3, $4)`, key, p.UserID, response, now)
		return err
	})
	switch {
	case err == nil, errors.Is(err, errHeld):
		return out, nil
	case errors.Is(err, ErrInvalid):
		return nil, invalidArgument(err)
	case errors.Is(err, ErrNotFound):
		return nil, status.Error(codes.NotFound, "epoch")
	case errors.Is(err, errNoYear):
		return nil, status.Error(codes.FailedPrecondition, "no_year")
	case errors.Is(err, errKeyReused):
		return nil, status.Error(codes.InvalidArgument, "idempotency_key")
	}
	return nil, s.answered("saving", err)
}

// specialOutside names the released special days of an epoch that would not lie inside it with these dates, with their days.
func specialOutside(ctx context.Context, tx pgx.Tx, epoch string, d Dates) ([]string, error) {
	if epoch == "" {
		return nil, nil
	}
	rows, err := tx.Query(ctx, `
		SELECT name || ' (' || to_char(first_day, 'DD.MM.YYYY') || CASE WHEN last_day > first_day THEN '–' || to_char(last_day, 'DD.MM.YYYY') ELSE '' END || ')'
		FROM special_days WHERE epoch_id = $1::uuid AND released_at IS NOT NULL AND (first_day < $2::date OR last_day > $3::date) ORDER BY first_day, name`,
		epoch, d.First.Format(time.DateOnly), d.Last.Format(time.DateOnly))
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowTo[string])
}

func invalidArgument(err error) error {
	return status.Error(codes.InvalidArgument, strings.TrimPrefix(err.Error(), ErrInvalid.Error()+": "))
}

// auditJSON is an epoch's number and dates as the audit trail stores them.
func auditJSON(e Epoch) string {
	day := func(t time.Time) string { return t.Format(time.DateOnly) }
	b, _ := json.Marshal(struct {
		Number       int    `json:"number"`
		First        string `json:"first_day"`
		Last         string `json:"last_day"`
		EnrolFirst   string `json:"enrolment_first_day"`
		EnrolLast    string `json:"enrolment_last_day"`
		ClosesAt     string `json:"enrolment_closes_at"`
		ClosingFirst string `json:"closing_first_day"`
		ClosingLast  string `json:"closing_last_day"`
	}{e.Number, day(e.First), day(e.Last), day(e.EnrolFirst), day(e.EnrolLast), e.ClosesAt, day(e.ClosingFirst), day(e.ClosingLast)})
	return string(b) // plain strings and numbers always marshal
}

// day reads a calendar day; an unset or impossible one is not ok.
func day(d *commonv1.LocalDate) (time.Time, bool) {
	if d == nil {
		return time.Time{}, false
	}
	t := time.Date(int(d.GetYear()), time.Month(d.GetMonth()), int(d.GetDay()), 0, 0, 0, 0, time.UTC)
	ok := d.GetYear() >= 1900 && d.GetYear() <= 9999 && t.Year() == int(d.GetYear()) && int(t.Month()) == int(d.GetMonth()) && t.Day() == int(d.GetDay())
	return t, ok
}

// datesOf reads the dates of a request; ok is false when one is missing or impossible.
func datesOf(in *epochsv1.EpochDates) (Dates, bool) {
	var d Dates
	ok := true
	for _, f := range []struct {
		dst *time.Time
		src *commonv1.LocalDate
	}{
		{&d.First, in.GetFirstDay()}, {&d.Last, in.GetLastDay()}, {&d.EnrolFirst, in.GetEnrolmentFirstDay()},
		{&d.EnrolLast, in.GetEnrolmentLastDay()}, {&d.ClosingFirst, in.GetClosingFirstDay()}, {&d.ClosingLast, in.GetClosingLastDay()},
	} {
		t, good := day(f.src)
		*f.dst, ok = t, ok && good
	}
	d.ClosesAt = in.GetEnrolmentClosesAt()
	return d, ok
}

// DateProto is a calendar day on the wire.
func DateProto(t time.Time) *commonv1.LocalDate { return dateProto(t) }

func dateProto(t time.Time) *commonv1.LocalDate {
	return &commonv1.LocalDate{Year: int32(t.Year()), Month: int32(t.Month()), Day: int32(t.Day())}
}

func datesProto(d Dates) *epochsv1.EpochDates {
	return &epochsv1.EpochDates{
		FirstDay: dateProto(d.First), LastDay: dateProto(d.Last),
		EnrolmentFirstDay: dateProto(d.EnrolFirst), EnrolmentLastDay: dateProto(d.EnrolLast), EnrolmentClosesAt: d.ClosesAt,
		ClosingFirstDay: dateProto(d.ClosingFirst), ClosingLastDay: dateProto(d.ClosingLast),
	}
}

var states = map[State]epochsv1.EpochState{
	Planned: epochsv1.EpochState_EPOCH_STATE_PLANNED, EnrolmentOpen: epochsv1.EpochState_EPOCH_STATE_ENROLMENT_OPEN,
	Running: epochsv1.EpochState_EPOCH_STATE_RUNNING, Done: epochsv1.EpochState_EPOCH_STATE_DONE,
}

// EpochProto is the wire form of an epoch with its state at now (the offerings' list of epochs).
func EpochProto(e Epoch, now time.Time) *epochsv1.Epoch { return epochProto(e, now) }

// epochProto is the wire form of an epoch with its state at now.
func epochProto(e Epoch, now time.Time) *epochsv1.Epoch {
	st := e.StatusAt(now)
	out := &epochsv1.Epoch{
		Id: e.ID, Number: int32(e.Number), Dates: datesProto(e.Dates), State: states[st.State],
		ClosingWeekNow: st.ClosingWeekNow, EnrolmentClosed: st.EnrolmentClosed, Overridden: e.Overridden,
		OfferingCount: int32(e.Offerings), ReleasedCount: int32(e.Released), YearPlanningOpen: e.YearPlanningOpen(now),
		SpecialDays: e.SpecialDays,
	}
	if from, ok := e.EnrolFrom(now); ok {
		out.EnrolmentFrom = dateProto(from)
	}
	return out
}
