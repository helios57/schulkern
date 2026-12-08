// Package settingsrpc serves schulkern.core.v1.SettingsService (slice 1B.1; REQ-CUST-GOV-024,
// UJ-17.S19, S20, S22): every signed-in person reads the school's settings, the school admin saves
// them one section at a time. A save is audited (one row) and reaches every open client live
// (SchoolSettingsChanged, scope school); nobody gets a notice (PROFILES §3, "live only"). It is
// apart from package settings, which the sign-in reads, so settings itself stays below the session.
package settingsrpc

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/url"
	"strings"
	"time"
	"uuid"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/timestamppb"

	"github.com/helios57/schulkern/backend/internal/clock"
	"github.com/helios57/schulkern/backend/internal/core/audit"
	"github.com/helios57/schulkern/backend/internal/core/events"
	"github.com/helios57/schulkern/backend/internal/core/notify"
	"github.com/helios57/schulkern/backend/internal/core/session"
	"github.com/helios57/schulkern/backend/internal/core/settings"
	commonv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/common/v1"
	corev1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/core/v1"
)

// EventType is the type of the live event of a change (payload SchoolSettingsChanged, scope school).
var EventType = string((&corev1.SchoolSettingsChanged{}).ProtoReflect().Descriptor().FullName())

// The sections a save names, as the audit trail stores them in its field.
const (
	SectionSchool   = "school"
	SectionCalendar = "calendar"
	SectionSignIn   = "sign_in"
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
}

// NewService returns the service. domain is SCHULKERN_DEMO_MAIL_DOMAIN ("" allows every https address).
func NewService(pool *pgxpool.Pool, c clock.Clock, log *slog.Logger, domain notify.MailDomain) *Service {
	return &Service{pool: pool, clock: c, log: log, domain: domain}
}

// today is the date of the school in Zurich on the injected clock.
func (s *Service) today() time.Time {
	now := s.clock.Now().In(clock.Zurich)
	return time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, time.UTC)
}

func (s *Service) internal(what string) error {
	s.log.Error("settings: "+what+" failed", "class", "database")
	return status.Error(codes.Internal, "internal")
}

// GetSchoolSettings returns the settings as they are now.
func (s *Service) GetSchoolSettings(ctx context.Context, _ *corev1.GetSchoolSettingsRequest) (*corev1.GetSchoolSettingsResponse, error) {
	if _, ok := session.PrincipalFrom(ctx); !ok {
		return nil, status.Error(codes.Unauthenticated, "no session")
	}
	a, err := settings.Read(ctx, s.pool, s.today())
	if errors.Is(err, settings.ErrNotInitialised) {
		return nil, status.Error(codes.FailedPrecondition, "not initialised")
	}
	if err != nil {
		return nil, s.internal("reading")
	}
	return &corev1.GetSchoolSettingsResponse{Settings: Proto(a)}, nil
}

// SaveSchoolSettings saves one section once per idempotency key: audited and live when it changed
// something.
func (s *Service) SaveSchoolSettings(ctx context.Context, req *corev1.SaveSchoolSettingsRequest) (*corev1.SaveSchoolSettingsResponse, error) {
	p, ok := session.PrincipalFrom(ctx)
	if !ok {
		return nil, status.Error(codes.Unauthenticated, "no session")
	}
	key := req.GetIdempotencyKey()
	if _, err := uuid.Parse(key); err != nil {
		return nil, status.Error(codes.InvalidArgument, "idempotency_key")
	}
	section, apply, err := s.section(req)
	if err != nil {
		return nil, err
	}
	now := s.clock.Now()
	today := s.today()
	out := &corev1.SaveSchoolSettingsResponse{}
	err = pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		// Two requests with one key run one after the other.
		if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtext('command:' || $1))`, key); err != nil {
			return err
		}
		var stored []byte
		var owner, method string
		err := tx.QueryRow(ctx, `SELECT response, user_id::text, method FROM processed_commands WHERE idempotency_key = $1::uuid`, key).
			Scan(&stored, &owner, &method)
		if err == nil {
			if owner != p.UserID || method != "SaveSchoolSettings" {
				return errKeyReused
			}
			return proto.Unmarshal(stored, out)
		}
		if !errors.Is(err, pgx.ErrNoRows) {
			return err
		}
		if err := settings.Lock(ctx, tx, req.GetExpectedVersion()); err != nil {
			return err
		}
		before, err := settings.Read(ctx, tx, today)
		if err != nil {
			return err
		}
		if err := apply(ctx, tx, now, today); err != nil {
			return err
		}
		after, err := settings.Read(ctx, tx, today)
		if err != nil {
			return err
		}
		was, is := sectionJSON(before, section), sectionJSON(after, section)
		if was != is {
			if after.Version, err = settings.Bump(ctx, tx, now); err != nil {
				return err
			}
			if err := audit.Append(ctx, tx, now, audit.Entry{
				ActorUserID: p.UserID, ActorRoles: p.Roles, Action: audit.SettingsChanged, SubjectKind: audit.KindSchool,
				SubjectID: audit.SchoolID, Field: section, Before: was, After: is,
			}); err != nil {
				return err
			}
			payload, err := proto.Marshal(&corev1.SchoolSettingsChanged{Settings: Proto(after)})
			if err != nil {
				return err
			}
			if err := events.Append(ctx, tx, now, events.New{
				Scopes: []string{events.ScopeSchool}, Type: EventType, EntityID: audit.SchoolID, RowVersion: after.Version, Payload: payload,
			}); err != nil {
				return err
			}
		}
		out.Settings, out.SavedAt = Proto(after), timestamppb.New(now)
		response, err := proto.Marshal(out)
		if err != nil {
			return err
		}
		_, err = tx.Exec(ctx, `
			INSERT INTO processed_commands (idempotency_key, user_id, method, response, created_at)
			VALUES ($1::uuid, $2::uuid, 'SaveSchoolSettings', $3, $4)`, key, p.UserID, response, now)
		return err
	})
	switch {
	case err == nil:
		return out, nil
	case errors.Is(err, settings.ErrInvalid):
		return nil, status.Error(codes.InvalidArgument, strings.TrimPrefix(err.Error(), settings.ErrInvalid.Error()+": "))
	case errors.Is(err, settings.ErrStale):
		return nil, status.Error(codes.Aborted, "stale")
	case errors.Is(err, errKeyReused):
		return nil, status.Error(codes.InvalidArgument, "idempotency_key")
	case errors.Is(err, settings.ErrNotInitialised):
		return nil, status.Error(codes.FailedPrecondition, "not initialised")
	}
	return nil, s.internal("saving")
}

var errKeyReused = errors.New("settingsrpc: the idempotency key belongs to another command")

// section checks the request before any transaction and returns the section's name and its write.
func (s *Service) section(req *corev1.SaveSchoolSettingsRequest) (string, func(context.Context, pgx.Tx, time.Time, time.Time) error, error) {
	switch sec := req.GetSection().(type) {
	case *corev1.SaveSchoolSettingsRequest_School:
		school := settings.School{Name: sec.School.GetName(), ShortName: sec.School.GetShortName(), PrivacyURL: sec.School.GetPrivacyUrl()}
		clean, err := settings.CleanSchool(school)
		if err != nil {
			return "", nil, status.Error(codes.InvalidArgument, strings.TrimPrefix(err.Error(), settings.ErrInvalid.Error()+": "))
		}
		if clean.PrivacyURL != "" && s.domain != "" && !onDomain(clean.PrivacyURL, string(s.domain)) {
			return "", nil, status.Error(codes.FailedPrecondition, "link_domain:"+string(s.domain))
		}
		return SectionSchool, func(ctx context.Context, tx pgx.Tx, now, _ time.Time) error {
			return settings.SaveSchool(ctx, tx, now, clean)
		}, nil
	case *corev1.SaveSchoolSettingsRequest_Calendar:
		c := settings.Calendar{YearID: sec.Calendar.GetYearId()}
		if _, err := uuid.Parse(c.YearID); c.YearID != "" && err != nil {
			return "", nil, status.Error(codes.InvalidArgument, "year_id")
		}
		var ok bool
		if c.First, ok = day(sec.Calendar.GetFirstDay()); !ok {
			return "", nil, status.Error(codes.InvalidArgument, "first_day")
		}
		if c.Last, ok = day(sec.Calendar.GetLastDay()); !ok {
			return "", nil, status.Error(codes.InvalidArgument, "last_day")
		}
		for _, h := range sec.Calendar.GetHolidays() {
			first, ok1 := day(h.GetFirstDay())
			last, ok2 := day(h.GetLastDay())
			if !ok1 || !ok2 {
				return "", nil, status.Error(codes.InvalidArgument, "holiday")
			}
			c.Holidays = append(c.Holidays, settings.Holiday{Name: h.GetName(), First: first, Last: last})
		}
		if _, err := settings.CleanCalendar(c); err != nil {
			return "", nil, status.Error(codes.InvalidArgument, strings.TrimPrefix(err.Error(), settings.ErrInvalid.Error()+": "))
		}
		return SectionCalendar, func(ctx context.Context, tx pgx.Tx, _, today time.Time) error {
			return settings.SaveCalendar(ctx, tx, today, c)
		}, nil
	case *corev1.SaveSchoolSettingsRequest_SignIn:
		in := settings.SignIn{Microsoft: sec.SignIn.GetMicrosoft(), Google: sec.SignIn.GetGoogle(), LoginGrade: int(sec.SignIn.GetLoginGrade())}
		if in.LoginGrade < 1 || in.LoginGrade > 12 {
			return "", nil, status.Error(codes.InvalidArgument, "login_grade")
		}
		return SectionSignIn, func(ctx context.Context, tx pgx.Tx, now, _ time.Time) error {
			return settings.SaveSignIn(ctx, tx, now, in)
		}, nil
	}
	return "", nil, status.Error(codes.InvalidArgument, "section")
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

// Proto is the wire form of the settings.
func Proto(a settings.All) *corev1.SchoolSettings {
	out := &corev1.SchoolSettings{
		School:   &corev1.SchoolIdentity{Name: a.School.Name, ShortName: a.School.ShortName, PrivacyUrl: a.School.PrivacyURL},
		Calendar: &corev1.SchoolCalendar{FirstDay: dateProto(a.Calendar.First), LastDay: dateProto(a.Calendar.Last), YearId: a.Calendar.YearID},
		SignIn:   &corev1.SignInSettings{Microsoft: a.SignIn.Microsoft, Google: a.SignIn.Google, LoginGrade: int32(a.SignIn.LoginGrade)},
		Version:  a.Version,
	}
	for _, h := range a.Calendar.Holidays {
		out.Calendar.Holidays = append(out.Calendar.Holidays, &corev1.Holiday{Name: h.Name, FirstDay: dateProto(h.First), LastDay: dateProto(h.Last)})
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
		}{a.School.Name, a.School.ShortName, a.School.PrivacyURL}
	case SectionCalendar:
		type holiday struct {
			Name  string `json:"name"`
			First string `json:"first_day"`
			Last  string `json:"last_day"`
		}
		c := struct {
			First    string    `json:"first_day"`
			Last     string    `json:"last_day"`
			Holidays []holiday `json:"holidays"`
		}{First: isoDay(a.Calendar.First), Last: isoDay(a.Calendar.Last), Holidays: []holiday{}}
		for _, h := range a.Calendar.Holidays {
			c.Holidays = append(c.Holidays, holiday{h.Name, isoDay(h.First), isoDay(h.Last)})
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
