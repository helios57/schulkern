// Package settingsrpc serves schulkern.core.v1.SettingsService (slice 1B.1; REQ-CUST-GOV-024,
// UJ-17.S19, S20, S22): every signed-in person reads the school's settings, the school admin saves
// them one section at a time. A save is audited (one row) and reaches every open client live
// (SchoolSettingsChanged, scope school; scope office when only the calendar of the school year in preparation changed); nobody gets a notice (PROFILES §3, "live only"). It is
// apart from package settings, which the sign-in reads, so settings itself stays below the session.
package settingsrpc

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"
	"uuid"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/timestamppb"

	"github.com/helios57/schulkern/backend/internal/clock"
	"github.com/helios57/schulkern/backend/internal/core/audit"
	"github.com/helios57/schulkern/backend/internal/core/auth"
	"github.com/helios57/schulkern/backend/internal/core/authz"
	"github.com/helios57/schulkern/backend/internal/core/dbfail"
	"github.com/helios57/schulkern/backend/internal/core/events"
	"github.com/helios57/schulkern/backend/internal/core/notify"
	"github.com/helios57/schulkern/backend/internal/core/people"
	"github.com/helios57/schulkern/backend/internal/core/presence"
	"github.com/helios57/schulkern/backend/internal/core/session"
	"github.com/helios57/schulkern/backend/internal/core/settings"
	commonv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/common/v1"
	corev1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/core/v1"
	"github.com/helios57/schulkern/backend/internal/i18n"
)

// EventType is the type of the live event of a change (payload SchoolSettingsChanged; scope school, or office when only the calendar of the school
// year in preparation changed).
var EventType = string((&corev1.SchoolSettingsChanged{}).ProtoReflect().Descriptor().FullName())

// The sections a save names, as the audit trail stores them in its field.
const (
	SectionSchool   = "school"
	SectionCalendar = "calendar"
	SectionSignIn   = "sign_in"
	// SectionTimeWindows is the weekly grid (slice 1B.2). The lists audit one row per entry, with the
	// field room, subject, site, class_site or room_site (settings.Change).
	SectionTimeWindows = "time_windows"
	// SectionAPIAccess is the school's API access (slice 1D.20).
	SectionAPIAccess = "api_access"
	// SectionCoDecideGrade is the grade from which a student decides about her health data herself (slice 6A.1).
	SectionCoDecideGrade = "co_decide_grade"
	// SectionSchoolStart is the rule by which a child enters 1H of the canton (REQ-CUST-GOV-068).
	SectionSchoolStart = "school_start"
	// SectionLanguages is the languages the school offers (slice 5A.3).
	SectionLanguages = "languages"
	// SectionNoon is when the morning ends and the afternoon begins.
	SectionNoon = "noon"
	// SectionDayParts are the parts of the school day, with noon (slice 7B.1).
	SectionDayParts = "day_parts"
)

// Service implements SettingsService.
type Service struct {
	corev1.UnimplementedSettingsServiceServer
	pool  *pgxpool.Pool
	clock clock.Clock
	log   *slog.Logger
	// domain is the public demo's mail domain ("" elsewhere): the privacy notice must be on it, so a
	// demo visitor cannot put a foreign link on the demo's login page.
	domain notify.MailDomain
	// usages count what uses the rooms, subjects and time windows (the enabled features, ADR-24).
	usages *settings.Usages
	// gridsChanged revises the live streams of the students and their families after a change of the
	// time grids or levels (slice 2D.10).
	gridsChanged func(ctx context.Context)
	// yearMoved lets the enrolments follow a school year whose days changed, in the transaction of the change (OnYearMoved).
	yearMoved func(ctx context.Context, tx pgx.Tx, now time.Time, actorID, yearID string, was, is settings.Calendar) error
	// daysOffChanged tells everyone when the holidays or days off of a school year are other ones (OnDaysOffChanged).
	daysOffChanged func(ctx context.Context, tx pgx.Tx, now time.Time, p session.Principal, yearID string, before, after []settings.DayOff) error
	// coDecideChanged tells the enabled features in the transaction of the change (OnCoDecideGradeChanged).
	coDecideChanged func(ctx context.Context, tx pgx.Tx, change settings.CoDecideGradeChanged) error
	// apiAccessChanged runs after a save of the API access (OnAPIAccessChanged).
	apiAccessChanged func()
}

// NewService returns the service. domain is SCHULKERN_DEMO_MAIL_DOMAIN ("" allows every https address).
func NewService(pool *pgxpool.Pool, c clock.Clock, log *slog.Logger, domain notify.MailDomain) *Service {
	return &Service{pool: pool, clock: c, log: log, domain: domain}
}

// WithUsages counts the uses of the lists with u (slice 2A.8): an entry in use cannot be removed.
// The enabled features fill u before the installation serves.
func (s *Service) WithUsages(u *settings.Usages) *Service {
	s.usages = u
	return s
}

// today is the date of the school in Zurich on the injected clock.
func (s *Service) today() time.Time {
	now := s.clock.Now().In(clock.Zurich)
	return time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, time.UTC)
}

func (s *Service) internal(what string, err error) error {
	return dbfail.Internal(s.log, "settings", what, err)
}

// GetSchoolSettings returns the settings as they are now.
func (s *Service) GetSchoolSettings(ctx context.Context, _ *corev1.GetSchoolSettingsRequest) (*corev1.GetSchoolSettingsResponse, error) {
	p, ok := session.PrincipalFrom(ctx)
	if !ok {
		return nil, status.Error(codes.Unauthenticated, "no session")
	}
	a, err := settings.Read(ctx, s.pool, s.today())
	if errors.Is(err, settings.ErrNotInitialised) {
		return nil, status.Error(codes.FailedPrecondition, "not initialised")
	}
	if err == nil && p.Roles.Has(authz.RoleSchoolAdmin) { // what uses an entry is for those who manage the lists
		if err = s.usages.Fill(ctx, s.pool, &a, s.clock.Now()); err == nil {
			a.Reach, err = settings.ReadReach(ctx, s.pool)
		}
	}
	if err != nil {
		return nil, s.internal("reading", err)
	}
	return &corev1.GetSchoolSettingsResponse{Settings: Proto(forReader(a, p.Roles))}, nil
}

// forReader leaves out what a reader may not learn: a next school year in preparation is for the office (REQ-CUST-GOV-062), and whether one can
// be created for the school admin, because the answer would tell.
func forReader(a settings.All, roles authz.Role) settings.All {
	if !a.NextCalendar.Released && roles&authz.Office == 0 {
		a.NextCalendar = settings.Calendar{}
	}
	a.CanCreateNext = a.CanCreateNext && roles.Has(authz.RoleSchoolAdmin)
	return a
}

// SaveSchoolSettings saves one section once per idempotency key: audited and live when it changed
// something.
func (s *Service) SaveSchoolSettings(ctx context.Context, req *corev1.SaveSchoolSettingsRequest) (*corev1.SaveSchoolSettingsResponse, error) {
	p, ok := session.PrincipalFrom(ctx)
	if !ok {
		return nil, status.Error(codes.Unauthenticated, "no session")
	}
	// Who may use the API and how people sign in stay in the browser (slice 1D.20, REQ-TECH-SEC-014): a key never
	// widens its own access or the sign-in.
	switch req.GetSection().(type) {
	case *corev1.SaveSchoolSettingsRequest_ApiAccess, *corev1.SaveSchoolSettingsRequest_SignIn:
		if p.ViaAPIKey() {
			return nil, status.Error(codes.PermissionDenied, "browser_only")
		}
	}
	out := &corev1.SaveSchoolSettingsResponse{}
	w, err := s.section(p, req, out)
	if err != nil {
		return nil, err
	}
	err = s.commit(ctx, p, req.GetIdempotencyKey(), "SaveSchoolSettings", req.GetExpectedVersion(), w, out,
		func(a *corev1.SchoolSettings, at *timestamppb.Timestamp) { out.Settings, out.SavedAt = a, at })
	if err != nil {
		return nil, err
	}
	switch req.GetSection().(type) {
	case *corev1.SaveSchoolSettingsRequest_Levels, *corev1.SaveSchoolSettingsRequest_Sites:
		s.factsChanged(ctx) // the grid of a student follows her class's site and her level
	case *corev1.SaveSchoolSettingsRequest_ApiAccess:
		if s.apiAccessChanged != nil {
			s.apiAccessChanged()
		}
	}
	return out, nil
}

// SaveTimeWindows saves the weekly grid once per idempotency key: one audit row and live when it
// changed something.
func (s *Service) SaveTimeWindows(ctx context.Context, req *corev1.SaveTimeWindowsRequest) (*corev1.SaveTimeWindowsResponse, error) {
	p, ok := session.PrincipalFrom(ctx)
	if !ok {
		return nil, status.Error(codes.Unauthenticated, "no session")
	}
	if _, err := uuid.Parse(req.GetGridId()); req.GetGridId() != "" && err != nil {
		return nil, status.Error(codes.InvalidArgument, "grid_id")
	}
	windows := make([]settings.TimeWindow, 0, len(req.GetTimeWindows()))
	for _, w := range req.GetTimeWindows() {
		if _, err := uuid.Parse(w.GetId()); w.GetId() != "" && err != nil {
			return nil, status.Error(codes.InvalidArgument, "id")
		}
		kind := settings.WindowModule
		switch w.GetKind() {
		case corev1.TimeWindowKind_TIME_WINDOW_KIND_MODULE:
		case corev1.TimeWindowKind_TIME_WINDOW_KIND_FIXED:
			kind = settings.WindowFixed
		default:
			return nil, status.Error(codes.InvalidArgument, "time_windows")
		}
		windows = append(windows, settings.TimeWindow{
			ID: w.GetId(), Weekday: int(w.GetWeekday()), Start: w.GetStartsAt(), End: w.GetEndsAt(), Kind: kind, Label: w.GetLabel(),
		})
	}
	if _, err := settings.CleanWindows(windows); err != nil {
		return nil, invalidArgument(err)
	}
	reason := strings.TrimSpace(req.GetOverrideReason())
	if utf8.RuneCountInString(reason) > maxReason {
		return nil, status.Error(codes.InvalidArgument, "override_reason")
	}
	out := &corev1.SaveTimeWindowsResponse{}
	err := s.commit(ctx, p, req.GetIdempotencyKey(), "SaveTimeWindows", req.GetExpectedVersion(),
		func(ctx context.Context, tx pgx.Tx, now, _ time.Time) ([]settings.Change, error) {
			if err := settings.LockWindows(ctx, tx, req.GetGridId()); err != nil {
				return nil, err
			}
			uses, err := s.uses(ctx, tx, now)
			if err != nil {
				return nil, err
			}
			before, after, err := settings.SaveWindows(ctx, tx, req.GetGridId(), windows, uses)
			if err != nil {
				return nil, err
			}
			was, is := settings.GridJSON(before), settings.GridJSON(after)
			if was == is {
				return nil, nil
			}
			if err := s.usages.KeepPast(ctx, tx, before, after, now); err != nil {
				return nil, err
			}
			change := settings.Change{Field: SectionTimeWindows, Before: was, After: is}
			if name, err := gridName(ctx, tx, req.GetGridId()); err != nil {
				return nil, err
			} else if name != "" {
				change.Field += ":" + name // the windows of another grid than the default one
			}
			// A new start or end of a window in use is a warning: without a reason nothing is written.
			moved := settings.WindowChanges(before, after, uses)
			if len(moved) > 0 {
				if reason == "" {
					impacts, err := s.usages.Impact(ctx, tx, moved, now)
					if err != nil {
						return nil, err
					}
					return nil, &windowWarning{impacts}
				}
				change.Reason, change.Override = reason, true
			}
			if uses.All { // the family of a child whom the caller does not read of is told all the same
				moved = settings.MovedWindows(before, after)
			}
			if len(moved) > 0 {
				if err := s.usages.Changed(ctx, tx, moved, p.UserID, reason, now); err != nil {
					return nil, err
				}
			}
			return []settings.Change{change}, nil
		}, out,
		func(a *corev1.SchoolSettings, at *timestamppb.Timestamp) { out.Settings, out.SavedAt = a, at })
	var warn *windowWarning
	if errors.As(err, &warn) {
		out = &corev1.SaveTimeWindowsResponse{Warnings: []string{WarningTimeWindowInUse}}
		for _, i := range warn.impacts {
			out.InUse = append(out.InUse, &corev1.TimeWindowImpact{
				Weekday: int32(i.Weekday), Position: int32(i.Position), OldStartsAt: i.OldStart, OldEndsAt: i.OldEnd,
				StartsAt: i.Start, EndsAt: i.End, Offerings: int32(i.Offerings), Enrolments: int32(i.Enrolments),
			})
		}
		return out, nil
	}
	if err != nil {
		return nil, err
	}
	return out, nil
}

// uses counts what uses the entries of the lists in a command; whoever a pickup restriction names removes none of them (settings.ErrSomeoneElse).
func (s *Service) uses(ctx context.Context, tx pgx.Tx, now time.Time) (settings.Uses, error) {
	uses, err := s.usages.Count(ctx, tx, now)
	uses.All = len(people.KeptBack(ctx)) > 0
	return uses, err
}

// gridName is the name of a grid other than the default one ("" for the default grid).
func gridName(ctx context.Context, tx pgx.Tx, id string) (string, error) {
	if id == "" {
		return "", nil
	}
	var name string
	err := tx.QueryRow(ctx, `SELECT name FROM time_grids WHERE time_grid_id = $1::uuid AND NOT is_default`, id).Scan(&name)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", nil
	}
	return name, err
}

// SaveTimeGrid creates or changes a time grid once per idempotency key (slice 2D.10): one audit row and
// live when it changed something. The students whose grid changes get AuthzFactsChanged.
func (s *Service) SaveTimeGrid(ctx context.Context, req *corev1.SaveTimeGridRequest) (*corev1.SaveTimeGridResponse, error) {
	p, ok := session.PrincipalFrom(ctx)
	if !ok {
		return nil, status.Error(codes.Unauthenticated, "no session")
	}
	if !optionalID(req.GetGridId()) || !optionalID(req.GetSiteId()) || !optionalID(req.GetLevelId()) {
		return nil, status.Error(codes.InvalidArgument, "id")
	}
	out := &corev1.SaveTimeGridResponse{}
	err := s.commit(ctx, p, req.GetIdempotencyKey(), "SaveTimeGrid", req.GetExpectedVersion(),
		func(ctx context.Context, tx pgx.Tx, _, _ time.Time) ([]settings.Change, error) {
			id, changes, err := settings.SaveGrid(ctx, tx, settings.Grid{ID: req.GetGridId(), Name: req.GetName(), SiteID: req.GetSiteId(), LevelID: req.GetLevelId()})
			out.GridId = id
			return changes, err
		}, out,
		func(a *corev1.SchoolSettings, at *timestamppb.Timestamp) { out.Settings, out.SavedAt = a, at })
	if err != nil {
		return nil, err
	}
	s.factsChanged(ctx)
	return out, nil
}

// DeleteTimeGrid removes a time grid once per idempotency key (slice 2D.10).
func (s *Service) DeleteTimeGrid(ctx context.Context, req *corev1.DeleteTimeGridRequest) (*corev1.DeleteTimeGridResponse, error) {
	p, ok := session.PrincipalFrom(ctx)
	if !ok {
		return nil, status.Error(codes.Unauthenticated, "no session")
	}
	if _, err := uuid.Parse(req.GetGridId()); err != nil {
		return nil, status.Error(codes.InvalidArgument, "grid_id")
	}
	out := &corev1.DeleteTimeGridResponse{}
	err := s.commit(ctx, p, req.GetIdempotencyKey(), "DeleteTimeGrid", req.GetExpectedVersion(),
		func(ctx context.Context, tx pgx.Tx, _, _ time.Time) ([]settings.Change, error) {
			uses, err := s.uses(ctx, tx, s.clock.Now())
			if err != nil {
				return nil, err
			}
			return settings.DeleteGrid(ctx, tx, req.GetGridId(), uses)
		}, out,
		func(a *corev1.SchoolSettings, at *timestamppb.Timestamp) { out.Settings, out.SavedAt = a, at })
	if err != nil {
		return nil, err
	}
	s.factsChanged(ctx)
	return out, nil
}

// OnYearMoved sets what runs in the transaction that changes the first or the last day of a school year; its error is the answer.
func (s *Service) OnYearMoved(f func(ctx context.Context, tx pgx.Tx, now time.Time, actorID, yearID string, was, is settings.Calendar) error) *Service {
	s.yearMoved = f
	return s
}

// OnDaysOffChanged sets what runs in the transaction that saves the calendar of a school year, with its days off before and after; it returns the service.
func (s *Service) OnDaysOffChanged(f func(ctx context.Context, tx pgx.Tx, now time.Time, p session.Principal, yearID string, before, after []settings.DayOff) error) *Service {
	s.daysOffChanged = f
	return s
}

func (s *Service) daysOff(ctx context.Context, tx pgx.Tx, yearID string) ([]settings.DayOff, error) {
	if s.daysOffChanged == nil || yearID == "" {
		return nil, nil
	}
	return settings.ReadDaysOff(ctx, tx, yearID)
}

// ChangeCalendar runs a change of the holidays and days off that comes from another page than the settings (package dates) like a save of the
// section: under the lock of the settings, audited and live for every open page.
func (s *Service) ChangeCalendar(ctx context.Context, tx pgx.Tx, p session.Principal, now time.Time, apply func() error) error {
	var version int64
	if err := tx.QueryRow(ctx, `SELECT version FROM school_settings FOR UPDATE`).Scan(&version); err != nil {
		return err
	}
	today := s.today()
	changes, err := compared(SectionCalendar, s.withSchoolDays(p.UserID, func(context.Context, pgx.Tx, time.Time, time.Time) error { return apply() }))(ctx, tx, now, today)
	if err != nil {
		return err
	}
	_, err = s.publish(ctx, tx, p, now, today, changes)
	return err
}

// OnCoDecideGradeChanged sets what runs in the transaction that changes the co-deciding grade; it returns the service.
func (s *Service) OnCoDecideGradeChanged(f func(ctx context.Context, tx pgx.Tx, change settings.CoDecideGradeChanged) error) *Service {
	s.coDecideChanged = f
	return s
}

// OnAPIAccessChanged sets what runs after a save of the API access committed (the JSON API forgets the setting it
// keeps in memory, slice 1D.20).
func (s *Service) OnAPIAccessChanged(fn func()) *Service {
	s.apiAccessChanged = fn
	return s
}

// OnGridsChanged sets what runs after a change of the grids or of the levels: the streams of the
// families and students concerned follow their new grid (AuthzFactsChanged, REALTIME §3).
func (s *Service) OnGridsChanged(fn func(ctx context.Context)) *Service {
	s.gridsChanged = fn
	return s
}

func (s *Service) factsChanged(ctx context.Context) {
	if s.gridsChanged != nil {
		s.gridsChanged(context.WithoutCancel(ctx))
	}
}

// WarningTimeWindowInUse is the warning of a save that gives a window in use another start or end
// (slice 2C.4; UJ-17.S27): the response lists the windows, nothing is written.
const WarningTimeWindowInUse = "TIME_WINDOW_IN_USE"

// maxReason is the longest reason of an override (characters).
const maxReason = 500

// windowWarning carries the warning out of the transaction, which it rolls back.
type windowWarning struct{ impacts []settings.WindowImpact }

func (*windowWarning) Error() string { return "settingsrpc: a window in use changes" }

// SetSubjectColour gives a subject a colour of the palette once per idempotency key: one audit row and
// live when the colour changed.
func (s *Service) SetSubjectColour(ctx context.Context, req *corev1.SetSubjectColourRequest) (*corev1.SetSubjectColourResponse, error) {
	p, ok := session.PrincipalFrom(ctx)
	if !ok {
		return nil, status.Error(codes.Unauthenticated, "no session")
	}
	if _, err := uuid.Parse(req.GetSubjectId()); err != nil {
		return nil, status.Error(codes.InvalidArgument, "subject_id")
	}
	if req.GetColour() < 0 || req.GetColour() > 12 {
		return nil, status.Error(codes.InvalidArgument, "colour")
	}
	out := &corev1.SetSubjectColourResponse{}
	err := s.commit(ctx, p, req.GetIdempotencyKey(), "SetSubjectColour", req.GetExpectedVersion(),
		func(ctx context.Context, tx pgx.Tx, _, _ time.Time) ([]settings.Change, error) {
			return settings.SetSubjectColour(ctx, tx, req.GetSubjectId(), int(req.GetColour()))
		}, out,
		func(a *corev1.SchoolSettings, at *timestamppb.Timestamp) { out.Settings, out.SavedAt = a, at })
	if err != nil {
		return nil, err
	}
	return out, nil
}

// write applies a save inside its transaction and returns its changes, one audit row each.
type write func(ctx context.Context, tx pgx.Tx, now, today time.Time) ([]settings.Change, error)

// commit runs a save once per idempotency key: under the settings row's lock and only over the
// version the form opened with; each change is one audit row, and any change counts a version and
// reaches every open client live. fill takes the settings after it and when it was saved; out is the
// response stored for a repeated key.
func (s *Service) commit(ctx context.Context, p session.Principal, key, method string, expected int64, w write, out proto.Message,
	fill func(*corev1.SchoolSettings, *timestamppb.Timestamp)) error {
	if _, err := uuid.Parse(key); err != nil {
		return status.Error(codes.InvalidArgument, "idempotency_key")
	}
	now := s.clock.Now()
	today := s.today()
	err := pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		// Two requests with one key run one after the other.
		if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtext('command:' || $1))`, key); err != nil {
			return err
		}
		var stored []byte
		var owner, done string
		err := tx.QueryRow(ctx, `SELECT response, user_id::text, method FROM processed_commands WHERE idempotency_key = $1::uuid`, key).
			Scan(&stored, &owner, &done)
		if err == nil {
			if owner != p.UserID || done != method {
				return errKeyReused
			}
			// The warning of a levels save is part of the stored response: a replay answers it again.
			return proto.Unmarshal(stored, out)
		}
		if !errors.Is(err, pgx.ErrNoRows) {
			return err
		}
		if err := settings.Lock(ctx, tx, expected); err != nil {
			return err
		}
		changes, err := w(ctx, tx, now, today)
		if err != nil {
			return err
		}
		after, err := s.publish(ctx, tx, p, now, today, changes)
		if err != nil {
			return err
		}
		fill(Proto(after), timestamppb.New(now))
		response, err := proto.Marshal(out)
		if err != nil {
			return err
		}
		_, err = tx.Exec(ctx, `
			INSERT INTO processed_commands (idempotency_key, user_id, method, response, created_at)
			VALUES ($1::uuid, $2::uuid, $3, $4, $5)`, key, p.UserID, method, response, now)
		return err
	})
	var warn *windowWarning
	var inUse *settings.GridInUseError
	var held *settings.YearInUseError
	switch {
	case err == nil:
		return nil
	case errors.As(err, &inUse):
		return status.Error(codes.FailedPrecondition, fmt.Sprintf("grid_in_use:%d", inUse.Count))
	case errors.As(err, &held):
		// The names are joined by "|": one that holds it shows a "/" instead, so the list never breaks.
		names := make([]string, len(held.Names))
		for i, n := range held.Names {
			names[i] = strings.ReplaceAll(n, "|", "/")
		}
		return status.Error(codes.FailedPrecondition, "year_in_use:"+strings.Join(names, "|"))
	case errors.As(err, &warn):
		return warn
	case errors.Is(err, settings.ErrInvalid):
		return invalidArgument(err)
	case errors.Is(err, settings.ErrSomeoneElse):
		return status.Error(codes.FailedPrecondition, "someone_else")
	case errors.Is(err, settings.ErrStale):
		return status.Error(codes.Aborted, "stale")
	case errors.Is(err, errKeyReused):
		return status.Error(codes.InvalidArgument, "idempotency_key")
	case errors.Is(err, settings.ErrNotInitialised):
		return status.Error(codes.FailedPrecondition, "not initialised")
	}
	return s.internal("saving", err)
}

// publish reads the settings after a change and, when it changed something, audits it, counts a version and tells every open page.
func (s *Service) publish(ctx context.Context, tx pgx.Tx, p session.Principal, now, today time.Time, changes []settings.Change) (settings.All, error) {
	after, err := settings.Read(ctx, tx, today)
	if err == nil {
		err = s.usages.Fill(ctx, tx, &after, s.clock.Now())
	}
	if err == nil {
		after.Reach, err = settings.ReadReach(ctx, tx)
	}
	if err != nil {
		return after, err
	}
	if len(changes) > 0 {
		if after.Version, err = settings.Bump(ctx, tx, now); err != nil {
			return after, err
		}
		for _, c := range changes {
			if err := audit.Append(ctx, tx, now, audit.Entry{
				ActorUserID: p.UserID, ActorRoles: p.Roles, Action: audit.SettingsChanged, SubjectKind: audit.KindSchool,
				SubjectID: audit.SchoolID, Field: c.Field, Before: c.Before, After: c.After, Reason: c.Reason, Override: c.Override,
			}); err != nil {
				return after, err
			}
		}
		// The event reaches the whole school: the usage counts are for the school admin only
		// (GetSchoolSettings), so they leave it out.
		shared := forReader(after, 0) // the office loads a year in preparation itself
		shared.Reach = nil
		shared.Windows = append([]settings.TimeWindow(nil), after.Windows...)
		for i := range shared.Windows {
			w := &shared.Windows[i]
			w.InUse, w.Uses, w.OpenUses, w.Enrolments = false, 0, 0, 0
		}
		shared.Grids = append(shared.Grids[:0:0], after.Grids...)
		for i := range shared.Grids {
			shared.Grids[i].InUse, shared.Grids[i].Uses = false, 0
		}
		shared.Rooms = append(shared.Rooms[:0:0], after.Rooms...)
		for i := range shared.Rooms {
			shared.Rooms[i].InUse, shared.Rooms[i].Uses = false, 0
		}
		shared.Subjects = append(shared.Subjects[:0:0], after.Subjects...)
		for i := range shared.Subjects {
			shared.Subjects[i].InUse, shared.Subjects[i].Uses = false, 0
		}
		payload, err := proto.Marshal(&corev1.SchoolSettingsChanged{Settings: Proto(shared)})
		if err != nil {
			return after, err
		}
		scope := events.ScopeSchool
		if onlyPrepared(changes, after) {
			scope = events.ScopeOffice // of a school year in preparation nobody else learns, not even that something changed (REQ-CUST-GOV-062)
		}
		if err := events.Append(ctx, tx, now, events.New{
			Scopes: []string{scope}, Type: EventType, EntityID: audit.SchoolID, RowVersion: after.Version, Payload: payload,
		}); err != nil {
			return after, err
		}
	}
	return after, nil
}

// onlyPrepared says that a save changed nothing but the calendar of the next school year while that is in preparation.
func onlyPrepared(changes []settings.Change, after settings.All) bool {
	if after.NextCalendar.YearID == "" || after.NextCalendar.Released {
		return false
	}
	running := func(text string) string {
		var c map[string]json.RawMessage
		_ = json.Unmarshal([]byte(text), &c) // sectionJSON wrote it
		delete(c, "next")
		b, _ := json.Marshal(c)
		return string(b)
	}
	return !slices.ContainsFunc(changes, func(c settings.Change) bool {
		return c.Field != SectionCalendar || running(c.Before) != running(c.After)
	})
}

// invalidArgument is INVALID_ARGUMENT with the field (and entry) the settings refused.
func invalidArgument(err error) error {
	return status.Error(codes.InvalidArgument, strings.TrimPrefix(err.Error(), settings.ErrInvalid.Error()+": "))
}

var errKeyReused = errors.New("settingsrpc: the idempotency key belongs to another command")

// schoolDays are the school days from today on, as far as a school plans ahead.
func schoolDays(ctx context.Context, tx pgx.Tx, today time.Time) ([]time.Time, error) {
	return presence.SchoolDays(ctx, tx, today, today.AddDate(3, 0, 0))
}

// withSchoolDays tells the features which school days a change of the calendar opens and closes, in its transaction.
func (s *Service) withSchoolDays(actor string, change func(ctx context.Context, tx pgx.Tx, now, today time.Time) error) func(ctx context.Context, tx pgx.Tx, now, today time.Time) error {
	return func(ctx context.Context, tx pgx.Tx, now, today time.Time) error {
		if err := s.usages.LockCalendar(ctx, tx); err != nil {
			return err
		}
		before, err := schoolDays(ctx, tx, today)
		if err != nil {
			return err
		}
		if err := change(ctx, tx, now, today); err != nil {
			return err
		}
		after, err := schoolDays(ctx, tx, today)
		if err != nil {
			return err
		}
		without := func(a, b []time.Time) []time.Time {
			return slices.DeleteFunc(slices.Clone(a), func(d time.Time) bool { return slices.ContainsFunc(b, d.Equal) })
		}
		return s.usages.CalendarChanged(ctx, tx, settings.CalendarChange{ActorUserID: actor, Opened: without(after, before), Closed: without(before, after)}, now)
	}
}

// section checks the request before any transaction and returns its write.
func (s *Service) section(p session.Principal, req *corev1.SaveSchoolSettingsRequest, out *corev1.SaveSchoolSettingsResponse) (write, error) {
	switch sec := req.GetSection().(type) {
	case *corev1.SaveSchoolSettingsRequest_School:
		school := settings.School{Name: sec.School.GetName(), ShortName: sec.School.GetShortName(), PrivacyURL: sec.School.GetPrivacyUrl(), Phone: sec.School.GetPhone()}
		clean, err := settings.CleanSchool(school)
		if err != nil {
			return nil, invalidArgument(err)
		}
		if clean.PrivacyURL != "" && s.domain != "" && !onDomain(clean.PrivacyURL, string(s.domain)) {
			return nil, status.Error(codes.FailedPrecondition, "link_domain:"+string(s.domain))
		}
		return compared(SectionSchool, func(ctx context.Context, tx pgx.Tx, now, _ time.Time) error {
			return settings.SaveSchool(ctx, tx, now, clean)
		}), nil
	case *corev1.SaveSchoolSettingsRequest_Calendar:
		c := settings.Calendar{YearID: sec.Calendar.GetYearId()}
		if _, err := uuid.Parse(c.YearID); c.YearID != "" && err != nil {
			return nil, status.Error(codes.InvalidArgument, "year_id")
		}
		var ok bool
		if c.First, ok = day(sec.Calendar.GetFirstDay()); !ok {
			return nil, status.Error(codes.InvalidArgument, "first_day")
		}
		if c.Last, ok = day(sec.Calendar.GetLastDay()); !ok {
			return nil, status.Error(codes.InvalidArgument, "last_day")
		}
		for _, h := range sec.Calendar.GetHolidays() {
			first, ok1 := day(h.GetFirstDay())
			last, ok2 := day(h.GetLastDay())
			if !ok1 || !ok2 {
				return nil, status.Error(codes.InvalidArgument, "holiday")
			}
			c.Holidays = append(c.Holidays, settings.Holiday{Name: h.GetName(), First: first, Last: last})
		}
		if _, err := settings.CleanCalendar(c); err != nil {
			return nil, invalidArgument(err)
		}
		return compared(SectionCalendar, s.withSchoolDays(p.UserID, func(ctx context.Context, tx pgx.Tx, now, today time.Time) error {
			was, err := settings.YearDays(ctx, tx, c.YearID)
			if err != nil {
				return err
			}
			before, err := s.daysOff(ctx, tx, c.YearID)
			if err != nil {
				return err
			}
			if err := settings.SaveCalendar(ctx, tx, today, c); err != nil {
				return err
			}
			if s.yearMoved != nil && c.YearID != "" && !(was.First.Equal(c.First) && was.Last.Equal(c.Last)) {
				if err := s.yearMoved(ctx, tx, now, p.UserID, c.YearID, was, c); err != nil {
					return err
				}
			}
			if s.daysOffChanged == nil || c.YearID == "" {
				return nil
			}
			// After the enrolments followed the year: whom a holiday concerns is asked of the new days.
			after, err := s.daysOff(ctx, tx, c.YearID)
			if err != nil {
				return err
			}
			return s.daysOffChanged(ctx, tx, now, p, c.YearID, before, after)
		})), nil
	case *corev1.SaveSchoolSettingsRequest_SignIn:
		in := settings.SignIn{Microsoft: sec.SignIn.GetMicrosoft(), Google: sec.SignIn.GetGoogle(), LoginGrade: int(sec.SignIn.GetLoginGrade())}
		if in.LoginGrade < 1 || in.LoginGrade > 12 {
			return nil, status.Error(codes.InvalidArgument, "login_grade")
		}
		return compared(SectionSignIn, func(ctx context.Context, tx pgx.Tx, now, today time.Time) error {
			return saveSignIn(ctx, tx, now, today, in)
		}), nil
	case *corev1.SaveSchoolSettingsRequest_Languages:
		languages, err := settings.CleanLanguages(sec.Languages.GetOffered(), sec.Languages.GetDefaultLanguage())
		if err != nil {
			return nil, invalidArgument(err)
		}
		return compared(SectionLanguages, func(ctx context.Context, tx pgx.Tx, now, _ time.Time) error {
			return saveLanguages(ctx, tx, now, languages)
		}), nil
	case *corev1.SaveSchoolSettingsRequest_Noon:
		noon, err := settings.CleanNoon(sec.Noon)
		if err != nil {
			return nil, invalidArgument(err)
		}
		return func(ctx context.Context, tx pgx.Tx, now, today time.Time) ([]settings.Change, error) {
			is, err := settings.ReadParts(ctx, tx)
			if err != nil {
				return nil, err
			}
			// The midday that moves with noon stands in the audit row too.
			parts, section := is.WithNoon(noon), SectionNoon
			if parts.From != is.From || parts.Until != is.Until {
				section = SectionDayParts
			}
			return compared(section, func(ctx context.Context, tx pgx.Tx, now, _ time.Time) error {
				return settings.SaveParts(ctx, tx, now, parts)
			})(ctx, tx, now, today)
		}, nil
	case *corev1.SaveSchoolSettingsRequest_DayParts:
		day, err := settings.CleanDay(settings.SchoolDay{Parts: settings.Parts{Noon: sec.DayParts.GetNoon(), From: sec.DayParts.GetMiddayFrom(), Until: sec.DayParts.GetMiddayUntil()},
			Begins: sec.DayParts.GetDayFrom(), Ends: sec.DayParts.GetDayUntil(), Overlap: int(sec.DayParts.GetOverlapMinutes())})
		if err != nil {
			return nil, invalidArgument(err)
		}
		return compared(SectionDayParts, func(ctx context.Context, tx pgx.Tx, now, _ time.Time) error {
			return settings.SaveDay(ctx, tx, now, day)
		}), nil
	case *corev1.SaveSchoolSettingsRequest_ApiAccess:
		access := apiAccessOf(sec.ApiAccess)
		if access == "" {
			return nil, status.Error(codes.InvalidArgument, "api_access")
		}
		return func(ctx context.Context, tx pgx.Tx, now, today time.Time) ([]settings.Change, error) {
			before, err := settings.Read(ctx, tx, today)
			if err != nil {
				return nil, err
			}
			if before.APIAccess == access {
				return nil, nil
			}
			if err := settings.SaveAPIAccess(ctx, tx, now, access); err != nil {
				return nil, err
			}
			// The people whose keys stop working are told (PROFILES §3); switching it on tells nobody.
			p, _ := session.PrincipalFrom(ctx)
			if err := auth.APIAccessNarrowed(ctx, tx, p.UserID, before.APIAccess, access, now); err != nil {
				return nil, err
			}
			return []settings.Change{{Field: SectionAPIAccess, Before: before.APIAccess, After: access}}, nil
		}, nil
	case *corev1.SaveSchoolSettingsRequest_CoDecideGrade:
		grade := int(sec.CoDecideGrade)
		if grade < 1 || grade > 12 {
			return nil, status.Error(codes.InvalidArgument, SectionCoDecideGrade)
		}
		return func(ctx context.Context, tx pgx.Tx, now, today time.Time) ([]settings.Change, error) {
			before, err := settings.Read(ctx, tx, today)
			if err != nil || before.CoDecideGrade == grade {
				return nil, err
			}
			if err := settings.SaveCoDecideGrade(ctx, tx, now, grade); err != nil {
				return nil, err
			}
			if s.coDecideChanged != nil {
				p, _ := session.PrincipalFrom(ctx) // SaveSchoolSettings asked for it
				if err := s.coDecideChanged(ctx, tx, settings.CoDecideGradeChanged{Actor: p.UserID, At: now, Today: today, Before: before.CoDecideGrade, After: grade}); err != nil {
					return nil, err
				}
			}
			return []settings.Change{{Field: SectionCoDecideGrade, Before: strconv.Itoa(before.CoDecideGrade), After: strconv.Itoa(grade)}}, nil
		}, nil
	case *corev1.SaveSchoolSettingsRequest_SchoolStart:
		start := settings.SchoolStart{Month: int(sec.SchoolStart.GetMonth()), Day: int(sec.SchoolStart.GetDay()), Age: int(sec.SchoolStart.GetAge())}
		if !start.Valid() {
			return nil, status.Error(codes.InvalidArgument, SectionSchoolStart)
		}
		return func(ctx context.Context, tx pgx.Tx, now, today time.Time) ([]settings.Change, error) {
			before, err := settings.Read(ctx, tx, today)
			if err != nil || before.Start == start {
				return nil, err
			}
			if err := settings.SaveSchoolStart(ctx, tx, now, start); err != nil {
				return nil, err
			}
			return []settings.Change{{Field: SectionSchoolStart, Before: before.Start.String(), After: start.String()}}, nil
		}, nil
	case *corev1.SaveSchoolSettingsRequest_Rooms:
		rooms := make([]settings.Room, 0, len(sec.Rooms.GetRooms()))
		for _, r := range sec.Rooms.GetRooms() {
			if !optionalID(r.GetId()) {
				return nil, status.Error(codes.InvalidArgument, "id")
			}
			rooms = append(rooms, settings.Room{ID: r.GetId(), Name: r.GetName()})
		}
		if _, err := settings.CleanRooms(rooms); err != nil {
			return nil, invalidArgument(err)
		}
		return func(ctx context.Context, tx pgx.Tx, _, _ time.Time) ([]settings.Change, error) {
			uses, err := s.uses(ctx, tx, s.clock.Now())
			if err != nil {
				return nil, err
			}
			return settings.SaveRooms(ctx, tx, rooms, uses)
		}, nil
	case *corev1.SaveSchoolSettingsRequest_Subjects:
		subjects := make([]settings.Subject, 0, len(sec.Subjects.GetSubjects()))
		for _, x := range sec.Subjects.GetSubjects() {
			if !optionalID(x.GetId()) {
				return nil, status.Error(codes.InvalidArgument, "id")
			}
			subjects = append(subjects, settings.Subject{ID: x.GetId(), Name: x.GetName(), Prefix: x.GetPrefix()})
		}
		if _, err := settings.CleanSubjects(subjects); err != nil {
			return nil, invalidArgument(err)
		}
		return func(ctx context.Context, tx pgx.Tx, _, _ time.Time) ([]settings.Change, error) {
			uses, err := s.uses(ctx, tx, s.clock.Now())
			if err != nil {
				return nil, err
			}
			return settings.SaveSubjects(ctx, tx, subjects, uses)
		}, nil
	case *corev1.SaveSchoolSettingsRequest_Sites:
		sites := make([]settings.Site, 0, len(sec.Sites.GetSites()))
		for _, x := range sec.Sites.GetSites() {
			if !optionalID(x.GetId()) {
				return nil, status.Error(codes.InvalidArgument, "id")
			}
			sites = append(sites, settings.Site{ID: x.GetId(), Name: x.GetName()})
		}
		if _, err := settings.CleanSites(sites); err != nil {
			return nil, invalidArgument(err)
		}
		assignments := func(list []*corev1.SiteAssignment) ([]settings.Assignment, bool) {
			out := make([]settings.Assignment, 0, len(list))
			for _, a := range list {
				if _, err := uuid.Parse(a.GetId()); err != nil {
					return nil, false
				}
				if _, err := uuid.Parse(a.GetSiteId()); err != nil {
					return nil, false
				}
				out = append(out, settings.Assignment{ID: a.GetId(), SiteID: a.GetSiteId(), From: a.GetFromSiteId()})
			}
			return out, true
		}
		classes, ok1 := assignments(sec.Sites.GetClasses())
		rooms, ok2 := assignments(sec.Sites.GetRooms())
		if !ok1 || !ok2 {
			return nil, status.Error(codes.InvalidArgument, "site_unknown")
		}
		travel := make([]settings.Travel, 0, len(sec.Sites.GetTravel()))
		for _, t := range sec.Sites.GetTravel() {
			if _, err := uuid.Parse(t.GetSiteA()); err != nil {
				return nil, status.Error(codes.InvalidArgument, "site_unknown")
			}
			if _, err := uuid.Parse(t.GetSiteB()); err != nil {
				return nil, status.Error(codes.InvalidArgument, "site_unknown")
			}
			travel = append(travel, settings.Travel{A: t.GetSiteA(), B: t.GetSiteB(), Minutes: int(t.GetMinutes())})
		}
		if _, err := settings.CleanTravel(travel); err != nil {
			return nil, invalidArgument(err)
		}
		return func(ctx context.Context, tx pgx.Tx, now, today time.Time) ([]settings.Change, error) {
			if err := s.usages.KeepSites(ctx, tx, sites, now); err != nil {
				return nil, err
			}
			changes, err := settings.SaveSites(ctx, tx, today, sites, classes, rooms)
			if err != nil {
				return nil, err
			}
			more, err := settings.SaveTravel(ctx, tx, travel)
			return append(changes, more...), err
		}, nil
	case *corev1.SaveSchoolSettingsRequest_RoleNames:
		names := make([]settings.RoleName, 0, len(sec.RoleNames.GetNames()))
		for _, n := range sec.RoleNames.GetNames() {
			names = append(names, settings.RoleName{Role: n.GetRole(), Name: n.GetName()})
		}
		clean, err := settings.CleanRoleNames(names)
		if err != nil {
			return nil, invalidArgument(err)
		}
		return func(ctx context.Context, tx pgx.Tx, _, _ time.Time) ([]settings.Change, error) {
			return settings.SaveRoleNames(ctx, tx, clean)
		}, nil
	case *corev1.SaveSchoolSettingsRequest_Levels:
		levels := make([]settings.Level, 0, len(sec.Levels.GetLevels()))
		for _, l := range sec.Levels.GetLevels() {
			if !optionalID(l.GetId()) {
				return nil, status.Error(codes.InvalidArgument, "id")
			}
			levels = append(levels, settings.Level{ID: l.GetId(), Name: l.GetName(), From: int(l.GetGradeFrom()), To: int(l.GetGradeTo())})
		}
		clean, err := settings.CleanLevels(levels)
		if err != nil {
			return nil, invalidArgument(err)
		}
		labels := make([]settings.GradeLabel, 0, len(sec.Levels.GetGradeLabels()))
		for _, l := range sec.Levels.GetGradeLabels() {
			labels = append(labels, settings.GradeLabel{Grade: int(l.GetGrade()), Label: l.GetLabel()})
		}
		cleanLabels, err := settings.CleanGradeLabels(labels)
		if err != nil {
			return nil, invalidArgument(err)
		}
		return func(ctx context.Context, tx pgx.Tx, _, today time.Time) ([]settings.Change, error) {
			if err := s.usages.KeepLevels(ctx, tx, clean, s.clock.Now()); err != nil {
				return nil, err
			}
			changes, err := settings.SaveLevels(ctx, tx, today, clean, people.KeptBack(ctx)...)
			if err != nil {
				return nil, err
			}
			more, err := settings.SaveGradeLabels(ctx, tx, cleanLabels)
			if err != nil {
				return nil, err
			}
			// Grades no level holds are a warning, never a refusal.
			open, err := settings.GradesWithoutLevel(ctx, tx, today, clean, people.KeptBack(ctx)...)
			if err != nil {
				return nil, err
			}
			out.WithoutLevel = nil
			for _, g := range open {
				out.WithoutLevel = append(out.WithoutLevel, &corev1.GradeCount{Grade: int32(g.Grade), Students: int32(g.Students)})
			}
			return append(changes, more...), nil
		}, nil
	case *corev1.SaveSchoolSettingsRequest_WorkloadBands:
		// The bands are set per level (epochs.v1 SaveLevelWorkloadBands, slice 2D.25); this section would change nothing.
		return nil, status.Error(codes.InvalidArgument, "workload_bands")
	}
	return nil, status.Error(codes.InvalidArgument, "section")
}

// apiAccessOf is the stored value of the wire's API access; "" for none.
func apiAccessOf(a corev1.ApiAccess) string {
	switch a {
	case corev1.ApiAccess_API_ACCESS_OFF:
		return "off"
	case corev1.ApiAccess_API_ACCESS_STAFF:
		return "staff"
	case corev1.ApiAccess_API_ACCESS_ALL:
		return "all"
	}
	return ""
}

// apiAccessProto is the wire form of the stored API access.
func apiAccessProto(a string) corev1.ApiAccess {
	switch a {
	case "staff":
		return corev1.ApiAccess_API_ACCESS_STAFF
	case "all":
		return corev1.ApiAccess_API_ACCESS_ALL
	}
	return corev1.ApiAccess_API_ACCESS_OFF
}

// compared is the write of a section of slice 1B.1: one audit row with the section's values before and
// after, when they differ.
func compared(section string, apply func(context.Context, pgx.Tx, time.Time, time.Time) error) write {
	return func(ctx context.Context, tx pgx.Tx, now, today time.Time) ([]settings.Change, error) {
		before, err := settings.Read(ctx, tx, today)
		if err != nil {
			return nil, err
		}
		if err := apply(ctx, tx, now, today); err != nil {
			return nil, err
		}
		after, err := settings.Read(ctx, tx, today)
		if err != nil {
			return nil, err
		}
		if was, is := sectionJSON(before, section), sectionJSON(after, section); was != is {
			return []settings.Change{{Field: section, Before: was, After: is}}, nil
		}
		return nil, nil
	}
}

// optionalID accepts an empty ID (a new entry) or a UUID.
func optionalID(id string) bool {
	if id == "" {
		return true
	}
	_, err := uuid.Parse(id)
	return err == nil
}

// onDomain reports whether the address's host is the domain or one of its subdomains.
func onDomain(raw, domain string) bool {
	u, err := url.Parse(raw)
	if err != nil {
		return false
	}
	host := strings.ToLower(u.Hostname())
	return host == domain || strings.HasSuffix(host, "."+domain)
}

// day reads a calendar day; an unset one is the zero time (ok), an impossible one is not ok.
func day(d *commonv1.LocalDate) (time.Time, bool) {
	if d == nil || (d.GetYear() == 0 && d.GetMonth() == 0 && d.GetDay() == 0) {
		return time.Time{}, true
	}
	t := time.Date(int(d.GetYear()), time.Month(d.GetMonth()), int(d.GetDay()), 0, 0, 0, 0, time.UTC)
	ok := d.GetYear() >= 1900 && d.GetYear() <= 9999 && t.Year() == int(d.GetYear()) && int(t.Month()) == int(d.GetMonth()) && t.Day() == int(d.GetDay())
	return t, ok
}

func dateProto(t time.Time) *commonv1.LocalDate {
	if t.IsZero() {
		return nil
	}
	return &commonv1.LocalDate{Year: int32(t.Year()), Month: int32(t.Month()), Day: int32(t.Day())}
}

// RoleNamesProto is the wire form of the school's own names of the roles, in the order of the roles.
func RoleNamesProto(names i18n.RoleNames) []*corev1.RoleName {
	var out []*corev1.RoleName
	for _, role := range authz.Role(authz.StaffRoles).Names() {
		if names[role] != "" {
			out = append(out, &corev1.RoleName{Role: role, Name: names[role]})
		}
	}
	return out
}

// Proto is the wire form of the settings.
func Proto(a settings.All) *corev1.SchoolSettings {
	out := &corev1.SchoolSettings{
		School:   &corev1.SchoolIdentity{Name: a.School.Name, ShortName: a.School.ShortName, PrivacyUrl: a.School.PrivacyURL, Phone: a.School.Phone},
		Calendar: &corev1.SchoolCalendar{FirstDay: dateProto(a.Calendar.First), LastDay: dateProto(a.Calendar.Last), YearId: a.Calendar.YearID, Released: a.Calendar.Released},
		SignIn:   &corev1.SignInSettings{Microsoft: a.SignIn.Microsoft, Google: a.SignIn.Google, LoginGrade: int32(a.SignIn.LoginGrade)},
		Version:  a.Version,
		Noon:     a.Noon,
		DayParts: &corev1.DayParts{Noon: a.Parts.Noon, MiddayFrom: a.Parts.From, MiddayUntil: a.Parts.Until, DayFrom: a.Parts.Begins, DayUntil: a.Parts.Ends, OverlapMinutes: int32(a.Parts.Overlap)},

		Languages: &corev1.LanguageSettings{DefaultLanguage: string(a.Languages.Default)},
		Reach:     reachProto(a.Reach),

		CanCreateNextYear: a.CanCreateNext,
		ApiAccess:         apiAccessProto(a.APIAccess),
		CoDecideGrade:     int32(a.CoDecideGrade),
		SchoolStart:       &corev1.SchoolStart{Month: int32(a.Start.Month), Day: int32(a.Start.Day), Age: int32(a.Start.Age)},
	}
	for _, l := range a.Languages.Offered {
		out.Languages.Offered = append(out.Languages.Offered, string(l))
	}
	for _, h := range a.Calendar.Holidays {
		out.Calendar.Holidays = append(out.Calendar.Holidays, &corev1.Holiday{Name: h.Name, FirstDay: dateProto(h.First), LastDay: dateProto(h.Last)})
	}
	if a.NextCalendar.YearID != "" {
		n := a.NextCalendar
		out.NextCalendar = &corev1.SchoolCalendar{FirstDay: dateProto(n.First), LastDay: dateProto(n.Last), YearId: n.YearID, Released: n.Released}
		for _, h := range n.Holidays {
			out.NextCalendar.Holidays = append(out.NextCalendar.Holidays, &corev1.Holiday{Name: h.Name, FirstDay: dateProto(h.First), LastDay: dateProto(h.Last)})
		}
	}
	for _, x := range a.Sites {
		out.Sites = append(out.Sites, &corev1.Site{Id: x.ID, Name: x.Name, InUse: x.InUse})
	}
	for _, x := range a.Travel {
		out.SiteTravel = append(out.SiteTravel, &corev1.SiteTravel{SiteA: x.A, SiteB: x.B, Minutes: int32(x.Minutes)})
	}
	for _, x := range a.Rooms {
		out.Rooms = append(out.Rooms, &corev1.Room{Id: x.ID, Name: x.Name, SiteId: x.SiteID, InUse: x.InUse, Uses: int32(x.Uses)})
	}
	for _, x := range a.Subjects {
		out.Subjects = append(out.Subjects, &corev1.Subject{Id: x.ID, Name: x.Name, Prefix: x.Prefix, InUse: x.InUse, Uses: int32(x.Uses), Colour: int32(x.Colour)})
	}
	for _, w := range a.Windows {
		kind := corev1.TimeWindowKind_TIME_WINDOW_KIND_MODULE
		if w.Kind == settings.WindowFixed {
			kind = corev1.TimeWindowKind_TIME_WINDOW_KIND_FIXED
		}
		out.TimeWindows = append(out.TimeWindows, &corev1.TimeWindow{
			Id: w.ID, Weekday: int32(w.Weekday), Position: int32(w.Position), StartsAt: w.Start, EndsAt: w.End, Kind: kind, Label: w.Label, InUse: w.InUse, Uses: int32(w.Uses), OpenUses: int32(w.OpenUses), Enrolments: int32(w.Enrolments), GridId: w.GridID,
		})
	}
	for _, g := range a.Grids {
		out.TimeGrids = append(out.TimeGrids, &corev1.TimeGrid{
			Id: g.ID, Name: g.Name, SiteId: g.SiteID, LevelId: g.LevelID, IsDefault: g.Default, Uses: int32(g.Uses), InUse: g.InUse, Classes: g.Classes,
		})
	}
	for _, l := range a.Levels {
		out.Levels = append(out.Levels, &corev1.Level{Id: l.ID, Name: l.Name, GradeFrom: int32(l.From), GradeTo: int32(l.To)})
	}
	for _, l := range a.GradeLabels {
		out.GradeLabels = append(out.GradeLabels, &corev1.GradeLabel{Grade: int32(l.Grade), Label: l.Label})
	}
	out.RoleNames = RoleNamesProto(a.RoleNames)
	for _, b := range a.Bands {
		out.WorkloadBands = append(out.WorkloadBands, &corev1.WorkloadBand{FromTenths: int32(b.From), ToTenths: int32(b.To)})
	}
	return out
}

// sectionJSON is a section's values as the audit trail stores them before and after a change.
func sectionJSON(a settings.All, section string) string {
	var v any
	switch section {
	case SectionSchool:
		v = struct {
			Name       string `json:"name"`
			ShortName  string `json:"short_name"`
			PrivacyURL string `json:"privacy_url"`
			Phone      string `json:"phone,omitempty"`
		}{a.School.Name, a.School.ShortName, a.School.PrivacyURL, a.School.Phone}
	case SectionNoon:
		v = a.Noon
	case SectionDayParts:
		v = struct {
			Noon    string `json:"noon"`
			From    string `json:"midday_from"`
			Until   string `json:"midday_until"`
			Begins  string `json:"day_from"`
			Ends    string `json:"day_until"`
			Overlap int    `json:"overlap_minutes"`
		}{a.Parts.Noon, a.Parts.From, a.Parts.Until, a.Parts.Begins, a.Parts.Ends, a.Parts.Overlap}
	case SectionLanguages:
		v = struct {
			Offered []i18n.Locale `json:"offered"`
			Default i18n.Locale   `json:"default"`
		}{a.Languages.Offered, a.Languages.Default}
	case SectionCalendar:
		type holiday struct {
			Name  string `json:"name"`
			First string `json:"first_day"`
			Last  string `json:"last_day"`
		}
		type year struct {
			First    string    `json:"first_day"`
			Last     string    `json:"last_day"`
			Holidays []holiday `json:"holidays"`
		}
		of := func(c settings.Calendar) year {
			y := year{First: isoDay(c.First), Last: isoDay(c.Last), Holidays: []holiday{}}
			for _, h := range c.Holidays {
				y.Holidays = append(y.Holidays, holiday{h.Name, isoDay(h.First), isoDay(h.Last)})
			}
			return y
		}
		c := struct {
			year
			// Next is the school year after it, stored only while there is one (slice 1D.19).
			Next *year `json:"next,omitempty"`
		}{year: of(a.Calendar)}
		if a.NextCalendar.YearID != "" {
			n := of(a.NextCalendar)
			c.Next = &n
		}
		v = c
	default:
		v = struct {
			Microsoft  bool `json:"microsoft"`
			Google     bool `json:"google"`
			LoginGrade int  `json:"login_grade"`
		}{a.SignIn.Microsoft, a.SignIn.Google, a.SignIn.LoginGrade}
	}
	b, _ := json.Marshal(v) // plain structs of strings, booleans and numbers always marshal
	return string(b)
}

func isoDay(t time.Time) string {
	if t.IsZero() {
		return ""
	}
	return t.Format(time.DateOnly)
}
