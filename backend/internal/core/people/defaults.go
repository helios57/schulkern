package people

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/helios57/schulkern/backend/internal/core/audit"
	"github.com/helios57/schulkern/backend/internal/core/settings"
	corev1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/core/v1"
)

// The rights the form proposes for a guardian who is added by hand (slice 9B.2, REQ-CUST-GOV-010): a setting of the school, none by default.
// A guardian of the roster starts with DefaultFlags whatever it says.

// GetGuardianDefaults returns the proposal.
func (s *Service) GetGuardianDefaults(ctx context.Context, _ *corev1.GetGuardianDefaultsRequest) (*corev1.GetGuardianDefaultsResponse, error) {
	p, err := principal(ctx)
	if err != nil {
		return nil, err
	}
	if err := requireAdmin(p); err != nil {
		return nil, err
	}
	var mask int16
	if err := s.pool.QueryRow(ctx, `SELECT coalesce((SELECT new_guardian_flags FROM school_settings), 0)`).Scan(&mask); err != nil {
		return nil, s.internal("the proposed rights", err)
	}
	return &corev1.GetGuardianDefaultsResponse{Flags: flagsProto(flagsOfMask(mask))}, nil
}

// SaveGuardianDefaults sets the proposal.
func (s *Service) SaveGuardianDefaults(ctx context.Context, req *corev1.SaveGuardianDefaultsRequest) (*corev1.SaveGuardianDefaultsResponse, error) {
	p, err := principal(ctx)
	if err != nil {
		return nil, err
	}
	if err := requireAdmin(p); err != nil {
		return nil, err
	}
	out := &corev1.SaveGuardianDefaultsResponse{}
	err = s.command(ctx, p, req.GetIdempotencyKey(), "SaveGuardianDefaults", out, func(tx pgx.Tx, now time.Time) error {
		var stored int16
		if err := tx.QueryRow(ctx, `SELECT new_guardian_flags FROM school_settings FOR UPDATE`).Scan(&stored); err != nil {
			return fmt.Errorf("people: reading the proposed rights: %w", err)
		}
		next := flagsOf(req.GetFlags())
		if stored == next.Mask() {
			return nil
		}
		if stored != flagsOf(req.GetOpened()).Mask() {
			return settings.ErrStale
		}
		if _, err := tx.Exec(ctx, `UPDATE school_settings SET new_guardian_flags = $1, updated_at = $2`, next.Mask(), now); err != nil {
			return fmt.Errorf("people: saving the proposed rights: %w", err)
		}
		return audit.Append(ctx, tx, now, audit.Entry{ActorUserID: p.UserID, ActorRoles: p.Roles, Action: audit.SettingsChanged,
			SubjectKind: audit.KindSchool, SubjectID: audit.SchoolID, Field: "new_guardian_flags",
			Before: strings.Join(flagsOfMask(stored).Names(), ","), After: strings.Join(next.Names(), ",")})
	})
	if err != nil {
		return nil, s.commandError(err, "saving the proposed rights")
	}
	return out, nil
}
