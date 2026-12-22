package account

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/timestamppb"

	"github.com/helios57/schulkern/backend/internal/clock"
	"github.com/helios57/schulkern/backend/internal/core/audit"
	"github.com/helios57/schulkern/backend/internal/core/auth"
	"github.com/helios57/schulkern/backend/internal/core/events"
	"github.com/helios57/schulkern/backend/internal/core/jobs"
	"github.com/helios57/schulkern/backend/internal/core/session"
	"github.com/helios57/schulkern/backend/internal/core/settings"
	accountv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/account/v1"
	corev1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/core/v1"
	"github.com/helios57/schulkern/backend/internal/i18n"
)

// maxDeviceName and maxDeviceDays bound the form of the devices.
const (
	maxDeviceName = 60
	maxDeviceDays = 365
	// maxWrongCodes is how many wrong codes one account can type in codeWindow.
	maxWrongCodes = 10
	codeWindow    = 10 * time.Minute
)

// DeviceService implements DeviceService: the shared tablets of the school (slice 3A.5; UJ-11.S6, E26, E27).
type DeviceService struct {
	accountv1.UnimplementedDeviceServiceServer
	pool  *pgxpool.Pool
	clock clock.Clock
	log   *slog.Logger
	auth  *auth.Service
	// scopes are the views on offer: those of the enabled features.
	scopes func() []string
	mu     sync.Mutex
	wrong  map[string][]time.Time // the wrong codes of an account, within codeWindow
}

// guessed counts a wrong code; blocked reports whether the account has typed too many.
func (s *DeviceService) guessed(userID string, now time.Time) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.wrong[userID] = append(s.wrong[userID], now)
}

func (s *DeviceService) blocked(userID string, now time.Time) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.wrong[userID] = slices.DeleteFunc(s.wrong[userID], func(t time.Time) bool { return !now.Before(t.Add(codeWindow)) })
	return len(s.wrong[userID]) >= maxWrongCodes
}

// NewDeviceService returns the service; scopes lists the views of the enabled features.
func NewDeviceService(pool *pgxpool.Pool, c clock.Clock, log *slog.Logger, a *auth.Service, scopes func() []string) *DeviceService {
	return &DeviceService{pool: pool, clock: c, log: log, auth: a, scopes: scopes, wrong: map[string][]time.Time{}}
}

func (s *DeviceService) list(ctx context.Context, tx pgx.Tx, now time.Time) (*accountv1.ListDevicesResponse, error) {
	out := &accountv1.ListDevicesResponse{Scopes: s.scopes()}
	if err := tx.QueryRow(ctx, `SELECT device_days, device_person_minutes FROM school_settings`).Scan(&out.Days, &out.PersonMinutes); err != nil {
		return nil, err
	}
	// One that has ended without use is not listed; the job of the night removes it.
	rows, err := tx.Query(ctx, `
		SELECT d.device_id::text, d.name, d.scope, coalesce(u.first_name || ' ' || u.last_name, ''), d.paired_at, d.last_seen_at, d.device, d.browser
		FROM device_pairings d LEFT JOIN users u ON u.user_id = d.paired_by WHERE d.last_seen_at + make_interval(days => $2) > $1 ORDER BY d.name, d.device_id`, now, out.Days)
	if err != nil {
		return nil, err
	}
	out.Devices, err = pgx.CollectRows(rows, func(r pgx.CollectableRow) (*accountv1.PairedDevice, error) {
		d := &accountv1.PairedDevice{}
		var paired, seen time.Time
		err := r.Scan(&d.Id, &d.Name, &d.Scope, &d.PairedByName, &paired, &seen, &d.Device, &d.Browser)
		d.PairedAt, d.LastSeenAt = timestamppb.New(paired), timestamppb.New(seen)
		return d, err
	})
	return out, err
}

// do runs a command in one transaction, answers with the devices afterwards and closes the sockets of the one that ended.
func (s *DeviceService) do(ctx context.Context, what string, work func(tx pgx.Tx, p session.Principal, now time.Time) (ended string, err error)) (*accountv1.ListDevicesResponse, error) {
	p, ok := session.PrincipalFrom(ctx)
	if !ok {
		return nil, errNoSession
	}
	now := s.clock.Now()
	var out *accountv1.ListDevicesResponse
	var ended string
	err := pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) (err error) {
		if work != nil {
			if ended, err = work(tx, p, now); err != nil {
				return err
			}
		}
		out, err = s.list(ctx, tx, now)
		return err
	})
	switch {
	case errors.Is(err, auth.ErrStepUpRequired):
		return nil, ErrStepUp
	case errors.Is(err, auth.ErrNoSession):
		return nil, errNoSession
	case errors.Is(err, auth.ErrDeviceCode):
		return nil, status.Error(codes.InvalidArgument, "code")
	}
	if _, known := status.FromError(err); err != nil && known {
		return nil, err
	}
	if err != nil {
		s.log.Error("devices: "+what+" failed", "class", "database")
		return nil, status.Error(codes.Internal, "internal")
	}
	if ended != "" {
		s.auth.DeviceEnded(ended)
	}
	return out, nil
}

func (s *DeviceService) record(ctx context.Context, tx pgx.Tx, now time.Time, p session.Principal, action audit.Action, field, before, after string) error {
	return audit.Append(ctx, tx, now, audit.Entry{ActorUserID: p.UserID, ActorRoles: p.Roles, Action: action,
		SubjectKind: audit.KindSchool, SubjectID: audit.SchoolID, Field: field, Before: before, After: after})
}

// ListDevices lists the paired devices.
func (s *DeviceService) ListDevices(ctx context.Context, _ *accountv1.ListDevicesRequest) (*accountv1.ListDevicesResponse, error) {
	return s.do(ctx, "listing", nil)
}

// PairDevice pairs the tablet that shows the code.
func (s *DeviceService) PairDevice(ctx context.Context, req *accountv1.PairDeviceRequest) (*accountv1.PairDeviceResponse, error) {
	name := strings.TrimSpace(req.GetName())
	switch {
	case name == "" || utf8.RuneCountInString(name) > maxDeviceName:
		return nil, status.Error(codes.InvalidArgument, "name")
	case !slices.Contains(s.scopes(), req.GetScope()):
		return nil, status.Error(codes.InvalidArgument, "scope")
	}
	list, err := s.do(ctx, "pairing", func(tx pgx.Tx, p session.Principal, now time.Time) (string, error) {
		// The second factor first: without it nothing is said about a code.
		if err := auth.StepUp(ctx, tx, p.SessionID, now); err != nil {
			return "", err
		}
		if s.blocked(p.UserID, now) {
			return "", status.Error(codes.ResourceExhausted, "too_many_codes")
		}
		if _, err := auth.PairDevice(ctx, tx, now, req.GetCode(), name, req.GetScope(), p.UserID); err != nil {
			if errors.Is(err, auth.ErrDeviceCode) {
				s.guessed(p.UserID, now)
			}
			return "", err
		}
		if err := s.record(ctx, tx, now, p, audit.DevicePaired, "device", "", name+"; "+req.GetScope()); err != nil {
			return "", err
		}
		// Last again: still her session, held until the commit. Without it the code stays valid.
		return "", auth.StepUpHeld(ctx, tx, p.SessionID, now)
	})
	if err != nil {
		return nil, err
	}
	return &accountv1.PairDeviceResponse{List: list}, nil
}

// RevokeDevice ends a pairing.
func (s *DeviceService) RevokeDevice(ctx context.Context, req *accountv1.RevokeDeviceRequest) (*accountv1.RevokeDeviceResponse, error) {
	if !validKey(req.GetId()) {
		return nil, status.Error(codes.NotFound, "device")
	}
	list, err := s.do(ctx, "revoking", func(tx pgx.Tx, p session.Principal, now time.Time) (string, error) {
		var name, scope string
		err := tx.QueryRow(ctx, `DELETE FROM device_pairings WHERE device_id = $1::uuid RETURNING name, scope`, req.GetId()).Scan(&name, &scope)
		if errors.Is(err, pgx.ErrNoRows) {
			return "", status.Error(codes.NotFound, "device")
		}
		if err != nil {
			return "", err
		}
		return req.GetId(), s.record(ctx, tx, now, p, audit.DeviceRevoked, "device", name+"; "+scope, "")
	})
	if err != nil {
		return nil, err
	}
	return &accountv1.RevokeDeviceResponse{List: list}, nil
}

// SetDeviceDays sets after how many days without use a pairing ends, and after how many minutes a person's session on a tablet does.
func (s *DeviceService) SetDeviceDays(ctx context.Context, req *accountv1.SetDeviceDaysRequest) (*accountv1.SetDeviceDaysResponse, error) {
	switch {
	case req.GetDays() < 1 || req.GetDays() > maxDeviceDays:
		return nil, status.Error(codes.InvalidArgument, "days")
	case req.GetPersonMinutes() < 5 || req.GetPersonMinutes() > 240:
		return nil, status.Error(codes.InvalidArgument, "person_minutes")
	}
	list, err := s.do(ctx, "saving the days", func(tx pgx.Tx, p session.Principal, now time.Time) (string, error) {
		var days, minutes int32
		if err := tx.QueryRow(ctx, `SELECT device_days, device_person_minutes FROM school_settings FOR UPDATE`).Scan(&days, &minutes); err != nil {
			return "", err
		}
		if _, err := tx.Exec(ctx, `UPDATE school_settings SET device_days = $1, device_person_minutes = $2`, req.GetDays(), req.GetPersonMinutes()); err != nil {
			return "", err
		}
		for _, c := range []struct {
			field         string
			before, after int32
		}{{"device_days", days, req.GetDays()}, {"device_person_minutes", minutes, req.GetPersonMinutes()}} {
			if c.before == c.after {
				continue
			}
			if err := s.record(ctx, tx, now, p, audit.DeviceDaysChanged, c.field, strconv.Itoa(int(c.before)), strconv.Itoa(int(c.after))); err != nil {
				return "", err
			}
		}
		if req.GetDays() >= days {
			return "", nil
		}
		// A shorter time can end pairings now.
		return "", jobs.Enqueue(ctx, tx, now, jobs.New{Feature: jobs.FeatureCore, Kind: JobUnusedDevices})
	})
	if err != nil {
		return nil, err
	}
	return &accountv1.SetDeviceDaysResponse{List: list}, nil
}

// JobUnusedDevices ends the pairings that nobody has used for the school's days: once a night, and after a shorter time was set.
const JobUnusedDevices = "devices.end_unused"

// Register registers the job and queues the run of the coming night.
func (s *DeviceService) Register(ctx context.Context, r *jobs.Runner) error {
	r.Register(JobUnusedDevices, s.endUnused)
	return s.tonight(ctx, s.pool)
}

func (s *DeviceService) tonight(ctx context.Context, db jobs.DB) error {
	now := s.clock.Now()
	t := now.In(clock.Zurich).AddDate(0, 0, 1)
	at := time.Date(t.Year(), t.Month(), t.Day(), 0, 10, 0, 0, clock.Zurich)
	return jobs.Enqueue(ctx, db, now, jobs.New{Feature: jobs.FeatureCore, Kind: JobUnusedDevices, RunAt: at, IdempotencyKey: JobUnusedDevices + ":" + at.Format(time.DateOnly)})
}

func (s *DeviceService) endUnused(ctx context.Context, _ jobs.Job) error {
	now := s.clock.Now()
	var ended []struct{ ID, Name, Scope string }
	err := pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		rows, err := tx.Query(ctx, `
			DELETE FROM device_pairings WHERE last_seen_at + make_interval(days => (SELECT device_days FROM school_settings)) <= $1 RETURNING device_id::text, name, scope`, now)
		if err != nil {
			return err
		}
		if ended, err = pgx.CollectRows(rows, pgx.RowToStructByPos[struct{ ID, Name, Scope string }]); err != nil {
			return err
		}
		for _, d := range ended {
			if err := s.record(ctx, tx, now, session.Principal{}, audit.DeviceExpired, "device", d.Name+"; "+d.Scope, ""); err != nil {
				return err
			}
		}
		return s.tonight(ctx, tx)
	})
	if err != nil {
		return jobs.Classify("database", err)
	}
	for _, d := range ended {
		s.auth.DeviceEnded(d.ID)
	}
	return nil
}

// setDeviceAppearance keeps the look and the language of a paired tablet to this tablet (UJ-11.S6, S8).
func (s *Service) setDeviceAppearance(ctx context.Context, now time.Time, deviceID string, a *corev1.Appearance, locale string) (*accountv1.SetAppearanceResponse, error) {
	saved := &accountv1.AppearanceChanged{Appearance: a, Locale: locale}
	err := pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		// As for a person: a language that goes in this moment is not chosen again.
		offered, err := settings.HoldLanguages(ctx, tx)
		if err != nil {
			return err
		}
		if !offered.Offers(i18n.Locale(locale)) {
			return errNotOffered
		}
		stored, err := proto.Marshal(a)
		if err != nil {
			return err
		}
		if err := tx.QueryRow(ctx, `
			UPDATE device_pairings SET appearance = $2, locale = $3, appearance_version = appearance_version + 1
			WHERE device_id = $1::uuid RETURNING appearance_version`, deviceID, stored, locale).Scan(&saved.Version); err != nil {
			return err
		}
		payload, err := proto.Marshal(saved)
		if err != nil {
			return err
		}
		return events.Append(ctx, tx, now, events.New{
			Scopes: []string{events.SessionScope(deviceID)}, Type: EventType, EntityID: deviceID, RowVersion: saved.Version, Payload: payload,
		})
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, errNoSession
	}
	if errors.Is(err, errNotOffered) {
		return nil, err
	}
	if err != nil {
		s.log.Error("account: saving a device's appearance failed", "class", "database")
		return nil, status.Error(codes.Internal, "internal")
	}
	return &accountv1.SetAppearanceResponse{Saved: saved}, nil
}

// deviceLanguages moves the paired tablets whose language the school no longer offers, live.
func deviceLanguages(ctx context.Context, tx pgx.Tx, now time.Time, offered []string, def string) error {
	type tablet struct {
		ID         string
		Appearance []byte
		Version    int64
	}
	rows, err := tx.Query(ctx, `
		WITH held AS (SELECT device_id FROM device_pairings WHERE locale <> ALL($1) ORDER BY device_id FOR NO KEY UPDATE)
		UPDATE device_pairings d SET locale = $2, appearance_version = appearance_version + 1 FROM held WHERE d.device_id = held.device_id
		RETURNING d.device_id::text, d.appearance, d.appearance_version`, offered, def)
	if err != nil {
		return fmt.Errorf("account: moving the tablets' language: %w", err)
	}
	tablets, err := pgx.CollectRows(rows, pgx.RowToStructByPos[tablet])
	if err != nil {
		return fmt.Errorf("account: moving the tablets' language: %w", err)
	}
	for _, d := range tablets {
		a := Default()
		if d.Appearance != nil {
			a = &corev1.Appearance{}
			if err := proto.Unmarshal(d.Appearance, a); err != nil {
				return fmt.Errorf("account: a device's appearance does not decode: %w", err)
			}
		}
		if err := tell(ctx, tx, now, d.ID, events.SessionScope(d.ID), &accountv1.AppearanceChanged{Appearance: a, Locale: def, Version: d.Version}); err != nil {
			return err
		}
	}
	return nil
}

// devicePreferences is Preferences for a paired tablet.
func (s *Service) devicePreferences(ctx context.Context, deviceID string) (*corev1.Appearance, string, int64, error) {
	var stored []byte
	var locale string
	var version int64
	if err := s.pool.QueryRow(ctx, `SELECT appearance, locale, appearance_version FROM device_pairings WHERE device_id = $1::uuid`, deviceID).Scan(&stored, &locale, &version); err != nil {
		return nil, "", 0, fmt.Errorf("account: reading a device's appearance: %w", err)
	}
	if stored == nil {
		return Default(), locale, version, nil
	}
	a := &corev1.Appearance{}
	if err := proto.Unmarshal(stored, a); err != nil || !valid(a) {
		return nil, "", 0, fmt.Errorf("account: a device's appearance does not decode: %v", err)
	}
	return a, locale, version, nil
}
