package health

import (
	"context"
	"errors"
	"slices"
	"time"

	"github.com/jackc/pgx/v5"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"github.com/helios57/schulkern/backend/internal/core/authz"
	"github.com/helios57/schulkern/backend/internal/core/duty"
	"github.com/helios57/schulkern/backend/internal/core/people"
	"github.com/helios57/schulkern/backend/internal/core/session"
	healthv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/health/v1"
)

var errNotOnDuty = status.Error(codes.PermissionDenied, "not_on_duty")

// atSchool returns the students at school today for somebody on duty; errNotOnDuty for anyone else (REQ-CUST-GOV-004 defines both).
func (s *Service) atSchool(ctx context.Context, tx pgx.Tx, now time.Time, p session.Principal) ([]string, error) {
	on, err := s.duty.OnDuty(ctx, tx, now, authz.Subject{UserID: p.UserID, Roles: p.Roles})
	if err != nil {
		return nil, err
	}
	if !on {
		return nil, errNotOnDuty
	}
	ids, err := s.duty.AtSchool(ctx, tx, duty.DayOf(now))
	if ids == nil {
		ids = []string{}
	}
	return ids, err
}

// ListStudentsInEmergency lists the names at school today: no health data, so nothing is logged.
func (s *Service) ListStudentsInEmergency(ctx context.Context, _ *healthv1.ListStudentsInEmergencyRequest) (*healthv1.ListStudentsInEmergencyResponse, error) {
	p, err := principal(ctx)
	if err != nil {
		return nil, err
	}
	now := s.clock.Now()
	out := &healthv1.ListStudentsInEmergencyResponse{}
	err = s.access(ctx, func(tx pgx.Tx) error {
		ids, err := s.atSchool(ctx, tx, now, p)
		if err != nil {
			return err
		}
		list, err := loadAll(ctx, tx, duty.DayOf(now), `s.student_id = ANY($2::uuid[])`, ids)
		for _, x := range list {
			out.Students = append(out.Students, x.student())
		}
		return err
	})
	if err != nil {
		return nil, s.done("listing the students", err)
	}
	return out, nil
}

// sameEmergency is how long an opening counts as the same emergency when its key comes again.
const sameEmergency = time.Hour

// firstOpening notes the key of an opening and reports whether people have to be told. They are told once for a tap that is sent again and for the
// page that follows the family's changes: the same person, the same child, within the hour. A key can never open a card silently: for another child
// or by somebody else it is refused, and later it tells again.
func firstOpening(ctx context.Context, tx pgx.Tx, now time.Time, userID, key, studentID string) (bool, error) {
	const method = "OpenEmergencyCardInEmergency"
	tag, err := tx.Exec(ctx, `INSERT INTO processed_commands AS c (idempotency_key, user_id, method, response, created_at) VALUES ($1::uuid, $2::uuid, $3, convert_to($4, 'UTF8'), $5)
		ON CONFLICT (idempotency_key) DO UPDATE SET created_at = EXCLUDED.created_at
			WHERE c.user_id = EXCLUDED.user_id AND c.method = EXCLUDED.method AND c.response = EXCLUDED.response AND c.created_at <= $6`,
		key, userID, method, studentID, now, now.Add(-sameEmergency))
	if err != nil {
		return false, err
	}
	if tag.RowsAffected() > 0 {
		return true, nil
	}
	var same bool
	if err := tx.QueryRow(ctx, `SELECT user_id = $2::uuid AND method = $3 AND response = convert_to($4, 'UTF8') FROM processed_commands WHERE idempotency_key = $1::uuid`,
		key, userID, method, studentID).Scan(&same); err != nil {
		return false, err
	}
	if !same {
		return false, invalid("idempotency_key")
	}
	return false, nil
}

// OpenEmergencyCardInEmergency opens the card of any student at school today for somebody on duty, without the second factor: it costs
// minutes that an allergic reaction does not leave (ADR-18). Her name stands in the log, and the school admins and the guardians are told in the
// same transaction. The answer is no part of the stored command: a repeated call opens the card anew and tells nobody twice.
func (s *Service) OpenEmergencyCardInEmergency(ctx context.Context, req *healthv1.OpenEmergencyCardInEmergencyRequest) (*healthv1.OpenEmergencyCardInEmergencyResponse, error) {
	p, err := principal(ctx)
	if err != nil {
		return nil, err
	}
	id := req.GetStudentId()
	if !isUUID(id) {
		return nil, invalid("student_id")
	}
	if !isUUID(req.GetIdempotencyKey()) {
		return nil, invalid("idempotency_key")
	}
	now := s.clock.Now()
	out := &healthv1.OpenEmergencyCardInEmergencyResponse{}
	err = s.access(ctx, func(tx pgx.Tx) error {
		ids, err := s.atSchool(ctx, tx, now, p)
		if err != nil {
			return err
		}
		if !slices.Contains(ids, id) {
			return errDenied
		}
		x, err := load(ctx, tx, duty.DayOf(now), id)
		if err != nil {
			return err
		}
		custodians, err := people.CustodiansOf(ctx, tx, duty.DayOf(now), id)
		if err != nil {
			return err
		}
		tell, err := firstOpening(ctx, tx, now, p.UserID, req.GetIdempotencyKey(), id)
		if err != nil {
			return err
		}
		if tell {
			if err := tellEmergency(ctx, tx, now, p.UserID, id, req.GetIdempotencyKey(), custodians); err != nil {
				return err
			}
		}
		// Who was told is read back from the notices themselves, also when the key came again: an account that is not invited yet got none.
		told, admins, err := toldOf(ctx, tx, req.GetIdempotencyKey())
		if err != nil {
			return err
		}
		out.SchoolAdminsTold = admins
		for _, c := range custodians {
			switch {
			case told[c.UserID]:
				out.ToldNames = append(out.ToldNames, c.Name)
			case c.UserID != p.UserID:
				out.CallNames = append(out.CallNames, c.Name)
			}
		}
		out.Card, err = s.card(ctx, tx, now, p, x, purposeEmergency)
		return err
	})
	if errors.Is(err, errNotOnDuty) || errors.Is(err, errDenied) {
		return nil, s.refuse(ctx, p, id, fieldCard, err)
	}
	if err != nil {
		return nil, s.done("opening a card in an emergency", err)
	}
	return out, nil
}
