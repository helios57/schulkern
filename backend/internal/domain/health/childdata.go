package health

import (
	"context"
	"log/slog"
	"maps"
	"slices"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/helios57/schulkern/backend/internal/core/accesslog"
	"github.com/helios57/schulkern/backend/internal/core/authz"
	"github.com/helios57/schulkern/backend/internal/core/childdata"
	"github.com/helios57/schulkern/backend/internal/core/importantinfo"
	"github.com/helios57/schulkern/backend/internal/core/session"
	"github.com/helios57/schulkern/backend/internal/crypto"
	corev1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/core/v1"
)

// seenOf says how somebody saw a health field in the form of the families or in a list: as a guardian or in her role at the school.
func seenOf(log *slog.Logger, field string) func(ctx context.Context, tx pgx.Tx, now time.Time, p session.Principal, purpose string, opened map[string]bool) error {
	return func(ctx context.Context, tx pgx.Tx, now time.Time, p session.Principal, purpose string, opened map[string]bool) error {
		staff := p.Roles & (authz.Office | authz.RoleTeacher | authz.RoleCareStaff)
		as := map[string]map[string]importantinfo.Text{}
		for student, ok := range opened {
			role := asGuardian
			if staff != 0 {
				own, err := familyOf(ctx, tx, now, p, student)
				if err != nil {
					return err
				}
				if own != asGuardian {
					role = listed(p)
				}
			}
			seen := importantinfo.Text{Stored: true}
			if !ok {
				seen.Failure = crypto.ErrOpen
			}
			if as[role] == nil {
				as[role] = map[string]importantinfo.Text{}
			}
			as[role][student] = seen
		}
		for _, role := range slices.Sorted(maps.Keys(as)) {
			if err := importantinfo.Record(ctx, tx, log, accesslog.Entry{At: now, Actor: p.UserID, Role: role, Action: accesslog.Read, Purpose: purpose}, field, as[role]); err != nil {
				return err
			}
		}
		return nil
	}
}

func healthField(key, block string) childdata.Field {
	return childdata.Field{Key: key, Block: block, Kind: corev1.ChildFieldKind_CHILD_FIELD_KIND_TEXT, Protection: corev1.ChildFieldProtection_CHILD_FIELD_PROTECTION_HEALTH}
}

// textOf is a text as the directory reads it.
func textOf(t importantinfo.Text) (*corev1.ChildValue, error) {
	if t.Unreadable() {
		return nil, childdata.ErrUnreadable
	}
	return childdata.Text(t.Value), nil
}

func upTo(most int) func(context.Context, pgx.Tx, time.Time, string, *corev1.ChildValue) (*corev1.ChildValue, error) {
	return func(_ context.Context, _ pgx.Tx, _ time.Time, _ string, v *corev1.ChildValue) (*corev1.ChildValue, error) {
		text, err := childdata.CleanText(v, most)
		return childdata.Text(text), err
	}
}
