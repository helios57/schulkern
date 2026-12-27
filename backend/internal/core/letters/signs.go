package letters

import (
	"context"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/helios57/schulkern/backend/internal/core/authz"
	"github.com/helios57/schulkern/backend/internal/core/session"
	"github.com/helios57/schulkern/backend/internal/pdf"
)

// Signer is who signs a paper of the school about a child; without an ID nobody does. Picture is nil while she has stored none.
type Signer struct {
	ID, Name string
	Picture  *pdf.Picture
}

// Leadership says who of the school leadership signs for a site, as the letters choose it. ErrUnreadable, with her ID and name, when her picture does not open.
func (s *Service) Leadership(ctx context.Context, tx pgx.Tx, now time.Time, siteID string) (Signer, error) {
	leaders, err := readLeaders(ctx, tx, now)
	if err != nil {
		return Signer{}, err
	}
	l, err := signerOf(ctx, tx, "", siteID, leaders)
	if err != nil {
		return Signer{}, err
	}
	return s.signer(ctx, tx, l)
}

// Person says how one member of the team signs, such as the coach of a child. ErrUnreadable as with Leadership.
func (s *Service) Person(ctx context.Context, tx pgx.Tx, userID string) (Signer, error) {
	l := leader{id: userID}
	err := tx.QueryRow(ctx, `SELECT u.first_name || ' ' || u.last_name, g.signature_sealed IS NOT NULL, coalesce(g.set_at, 'epoch')
		FROM users u LEFT JOIN letter_signatures g USING (user_id) WHERE u.user_id = $1::uuid`, userID).Scan(&l.name, &l.picture, &l.set)
	if errors.Is(err, pgx.ErrNoRows) {
		return Signer{}, nil
	}
	if err != nil {
		return Signer{}, err
	}
	return s.signer(ctx, tx, l)
}

func (s *Service) signer(ctx context.Context, tx pgx.Tx, l leader) (Signer, error) {
	picture, err := s.signature(ctx, tx, l)
	return Signer{ID: l.id, Name: l.name, Picture: picture}, err
}

// ownSignature says whether somebody signs papers of the school: whoever leads it, and a teacher who coaches a child, in the summer of the year that ended.
func ownSignature(ctx context.Context, tx pgx.Tx, now time.Time, p session.Principal) (signs, leads bool, err error) {
	if p.Roles.Has(authz.RoleSchoolAdmin) {
		return true, true, nil
	}
	err = tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM student_enrollments se JOIN classes c USING (class_id) JOIN released_years y USING (academic_year_id)
		WHERE coalesce(se.coach_user_id, c.class_teacher_user_id) = $1::uuid AND (upper(se.active_period) > $2::date OR (upper(se.active_period) >= upper(y.period)
		      AND NOT EXISTS (SELECT 1 FROM released_years n WHERE lower(n.period) <= $2::date AND lower(n.period) > lower(y.period)))))`,
		p.UserID, now.Format(time.DateOnly)).Scan(&signs)
	return signs, false, err
}

// storedPicture says whether somebody has a picture of her signature: she sees and removes it also when she signs nothing any more.
func storedPicture(ctx context.Context, tx pgx.Tx, userID string) (has bool, err error) {
	err = tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM letter_signatures WHERE user_id = $1::uuid AND signature_sealed IS NOT NULL)`, userID).Scan(&has)
	return has, err
}
