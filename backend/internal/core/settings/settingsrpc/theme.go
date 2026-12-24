package settingsrpc

import (
	"context"
	"encoding/json"
	"errors"
	"uuid"

	"github.com/jackc/pgx/v5"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/timestamppb"

	"github.com/helios57/schulkern/backend/internal/core/audit"
	"github.com/helios57/schulkern/backend/internal/core/events"
	"github.com/helios57/schulkern/backend/internal/core/session"
	"github.com/helios57/schulkern/backend/internal/core/settings"
	corev1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/core/v1"
)

// ThemeEventType is the type of the live event of a changed theme (payload SchoolThemeChanged, scope school).
var ThemeEventType = string((&corev1.SchoolThemeChanged{}).ProtoReflect().Descriptor().FullName())

// SectionTheme is the field of the theme in the audit trail (slice 5A.1).
const SectionTheme = "theme"

// GetTheme returns the school theme as it is stored.
func (s *Service) GetTheme(ctx context.Context, _ *corev1.GetThemeRequest) (*corev1.GetThemeResponse, error) {
	if _, ok := session.PrincipalFrom(ctx); !ok {
		return nil, status.Error(codes.Unauthenticated, "no session")
	}
	st, err := settings.ReadTheme(ctx, s.pool)
	if err != nil {
		return nil, s.internal("reading the theme", err)
	}
	return &corev1.GetThemeResponse{State: st}, nil
}

// SetTheme saves the school theme and its logo once per idempotency key: one audit row and live when it changed something.
func (s *Service) SetTheme(ctx context.Context, req *corev1.SetThemeRequest) (*corev1.SetThemeResponse, error) {
	p, ok := session.PrincipalFrom(ctx)
	if !ok {
		return nil, status.Error(codes.Unauthenticated, "no session")
	}
	if _, err := uuid.Parse(req.GetIdempotencyKey()); err != nil {
		return nil, status.Error(codes.InvalidArgument, "idempotency_key")
	}
	theme, err := settings.CleanTheme(req.GetTheme())
	if err != nil {
		return nil, invalidArgument(err)
	}
	logo := settings.LogoChange{Remove: req.GetRemoveLogo()}
	if raw := req.GetLogoPng(); len(raw) > 0 {
		if logo.Remove {
			return nil, status.Error(codes.InvalidArgument, "logo_png")
		}
		// The demo's login page is public and anyone is its school admin: no visitor puts a picture there.
		if s.domain != "" {
			return nil, status.Error(codes.FailedPrecondition, "demo_logo")
		}
		if logo.New, err = settings.CleanLogo(raw); errors.Is(err, settings.ErrInvalid) {
			return nil, invalidArgument(err)
		} else if err != nil {
			return nil, s.internal("writing the logo", err)
		}
	}
	const method = "SetTheme"
	key, now, out := req.GetIdempotencyKey(), s.clock.Now(), &corev1.SetThemeResponse{}
	err = pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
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
			return proto.Unmarshal(stored, out)
		}
		if !errors.Is(err, pgx.ErrNoRows) {
			return err
		}
		before, after, changed, err := settings.SaveTheme(ctx, tx, now, req.GetExpectedVersion(), theme, logo)
		if err != nil {
			return err
		}
		if changed {
			if err := audit.Append(ctx, tx, now, audit.Entry{
				ActorUserID: p.UserID, ActorRoles: p.Roles, Action: audit.SettingsChanged, SubjectKind: audit.KindSchool,
				SubjectID: audit.SchoolID, Field: SectionTheme, Before: themeJSON(before), After: themeJSON(after),
			}); err != nil {
				return err
			}
			payload, err := proto.Marshal(&corev1.SchoolThemeChanged{HasLogo: after.State.GetHasLogo()})
			if err != nil {
				return err
			}
			if err := events.Append(ctx, tx, now, events.New{
				Scopes: []string{events.ScopeSchool}, Type: ThemeEventType, EntityID: audit.SchoolID, RowVersion: after.State.GetVersion(), Payload: payload,
			}); err != nil {
				return err
			}
		}
		out.State, out.SavedAt = after.State, timestamppb.New(now)
		response, err := proto.Marshal(out)
		if err != nil {
			return err
		}
		_, err = tx.Exec(ctx, `
			INSERT INTO processed_commands (idempotency_key, user_id, method, response, created_at)
			VALUES ($1::uuid, $2::uuid, $3, $4, $5)`, key, p.UserID, method, response, now)
		return err
	})
	switch {
	case err == nil:
		return out, nil
	case errors.Is(err, settings.ErrStale):
		return nil, status.Error(codes.Aborted, "stale")
	case errors.Is(err, errKeyReused):
		return nil, status.Error(codes.InvalidArgument, "idempotency_key")
	case errors.Is(err, settings.ErrNotInitialised):
		return nil, status.Error(codes.FailedPrecondition, "not initialised")
	}
	return nil, s.internal("saving the theme", err)
}

// themeJSON is a theme as the audit trail stores it before and after a change; a logo by its size.
func themeJSON(r settings.ThemeRecord) string {
	t := r.State.GetTheme()
	b, _ := json.Marshal(struct {
		Hue           int32  `json:"hue"`
		Chroma        int32  `json:"chroma"`
		AccentHue     int32  `json:"accent_hue"`
		Corners       string `json:"corners"`
		Font          string `json:"font"`
		DefaultScheme string `json:"default_scheme"`
		LogoBytes     int    `json:"logo_bytes"`
		NewLogo       bool   `json:"new_logo,omitempty"`
	}{t.GetHue(), t.GetChroma(), t.GetAccentHue(), t.GetCorners().String(), t.GetFont().String(), t.GetDefaultScheme().String(), r.LogoBytes, r.NewLogo})
	return string(b)
}
