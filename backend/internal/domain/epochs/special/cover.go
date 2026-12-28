package special

import (
	"context"
	"slices"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/helios57/schulkern/backend/internal/core/authz"
	"github.com/helios57/schulkern/backend/internal/core/command"
	"github.com/helios57/schulkern/backend/internal/core/notify"
	"github.com/helios57/schulkern/backend/internal/domain/epochs/catalog"
	epochsv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/epochs/v1"
)

// The decisions of offering_covers.
const (
	coverDropped    = "DROPPED"
	coverSubstitute = "SUBSTITUTE"
	coverKept       = "KEPT"
)

// cover is a decision about an offering of the epoch on a day: dropped, held by somebody else, or kept although the special day covers it.
type cover struct {
	decision              string
	offering, title, time string
	day                   time.Time
	substitute, name      string
	teachers              []string
	// students are the children it goes on for.
	students []string
}

func coversOf(ctx context.Context, tx pgx.Tx, special string) ([]cover, error) {
	return all(ctx, tx, func(r pgx.CollectableRow) (c cover, err error) {
		return c, r.Scan(&c.decision, &c.offering, &c.title, &c.time, &c.day, &c.substitute, &c.name, &c.teachers, &c.students)
	}, `
		SELECT c.decision, c.offering_id::text, l.title, to_char(l.starts_at, 'HH24:MI') || '–' || to_char(l.ends_at, 'HH24:MI'), c.day, coalesce(b.user_id::text, ''),
		       coalesce(u.first_name || ' ' || u.last_name, ''), ARRAY(SELECT t.user_id::text FROM module_offering_teachers t WHERE t.offering_id = c.offering_id ORDER BY 1),
		       ARRAY(SELECT pl.student_id::text FROM enrolments en JOIN epoch_plans pl ON pl.plan_id = en.plan_id
		             WHERE en.offering_id = c.offering_id AND en.status = 'CONFIRMED' AND special_day_of(pl.student_id, c.day) IS NULL ORDER BY 1)
		FROM offering_covers c JOIN LATERAL lesson_details(ARRAY[c.offering_id]) l ON true
		LEFT JOIN offering_substitutes b ON b.offering_id = c.offering_id AND b.day = c.day LEFT JOIN users u ON u.user_id = b.user_id
		WHERE c.special_day_id = $1::uuid ORDER BY c.day, c.offering_id`, special)
}

// decide stores a decision, and none for "": the one place that writes who stands in (every reader asks the view offering_substitutes).
func decide(ctx context.Context, tx pgx.Tx, now time.Time, actor, special, offering string, on time.Time, decision, substitute string) error {
	if _, err := tx.Exec(ctx, `DELETE FROM offering_covers WHERE offering_id = $1::uuid AND day = $2::date`, offering, command.ISO(on)); err != nil || decision == "" {
		return err
	}
	_, err := tx.Exec(ctx, `INSERT INTO offering_covers (offering_id, day, special_day_id, decision, substitute_id, decided_by, decided_at)
		VALUES ($1::uuid, $2::date, $3::uuid, $4, NULLIF($5, '')::uuid, $6::uuid, $7)`, offering, command.ISO(on), special, decision, substitute, actor, now)
	return err
}

// tell tells whom a decision concerns: the children of a dropped offering and their coaches, never their parents; the substitute and the teachers when
// somebody stands in; the teachers when it is kept. after gone: the decision is taken back.
func (c cover) tell(ctx context.Context, tx pgx.Tx, now time.Time, b *notify.Batch, after string) error {
	if c.decision == coverKept {
		what := kept
		if after == gone {
			what = unkept
		}
		_, err := b.Add(ctx, tx, notify.Notice{Kind: KindCover, SubjectKind: notify.SubjectAccount,
			Params: notify.Params{Subject: c.title, From: swiss(c.day), Before: c.time, After: what}}, c.teachers...)
		return err
	}
	if c.decision == coverSubstitute {
		_, err := b.Add(ctx, tx, notify.Notice{Kind: KindCover, SubjectKind: notify.SubjectAccount,
			Params: notify.Params{Subject: c.title, From: swiss(c.day), Before: c.time, Message: c.name, After: after}}, unique(append(slices.Clone(c.teachers), c.substitute))...)
		return err
	}
	if after == gone {
		after = on
	}
	for _, id := range c.students {
		// The day decides who her coach is, and who stands in for the coach.
		who, err := coaches(ctx, tx, c.day.Add(12*time.Hour), id)
		if err != nil {
			return err
		}
		own, err := ids(ctx, tx, `SELECT user_id::text FROM students WHERE student_id = $1::uuid AND user_id IS NOT NULL`, id)
		if err != nil {
			return err
		}
		// An enrolment that came with a copy is unseen by the family until her plan is confirmed.
		circle, err := catalog.EnrolledCircle(ctx, tx, command.Today(now), id, c.offering)
		if err != nil {
			return err
		}
		own = slices.DeleteFunc(own, func(u string) bool { return !slices.Contains(circle, u) })
		if _, err := b.Add(ctx, tx, notify.Notice{Kind: KindDropped, SubjectKind: notify.SubjectStudent, SubjectID: id, RelatedID: c.offering,
			Params: notify.Params{Subject: c.title, From: swiss(c.day), Before: c.time, After: after}}, append(own, who...)...); err != nil {
			return err
		}
	}
	return nil
}

// settleCovers takes back the decisions about offerings that clash with the special day no more, and tells whom they concerned.
func settleCovers(ctx context.Context, tx pgx.Tx, now time.Time, b *notify.Batch, d day) error {
	covers, err := coversOf(ctx, tx, d.id)
	if err != nil || len(covers) == 0 {
		return err
	}
	still, err := clashes(ctx, tx, d)
	if err != nil {
		return err
	}
	for _, c := range covers {
		if slices.ContainsFunc(still, func(x *epochsv1.SpecialClash) bool {
			on, _ := command.Day(x.Date)
			return x.OfferingId == c.offering && on.Equal(c.day)
		}) {
			continue
		}
		if err := decide(ctx, tx, now, "", d.id, c.offering, c.day, "", ""); err != nil {
			return err
		}
		if err := c.tell(ctx, tx, now, b, gone); err != nil {
			return err
		}
	}
	return nil
}

// SetOfferingCover implements the RPC. See the contract in special_days.proto.
func (s *Service) SetOfferingCover(ctx context.Context, req *epochsv1.SetOfferingCoverRequest) (*epochsv1.SetOfferingCoverResponse, error) {
	p, err := command.Principal(ctx)
	if err != nil {
		return nil, err
	}
	if !p.Roles.Has(authz.RoleSchoolAdmin) {
		return nil, command.Denied("cover")
	}
	out := &epochsv1.SetOfferingCoverResponse{}
	err = s.run.Change(ctx, p, req.GetIdempotencyKey(), "SetOfferingCover", out, func(tx pgx.Tx, now time.Time) error {
		on, err := wireDate("date", req.GetDate())
		if err != nil {
			return err
		}
		substitute := command.Canonical(req.GetSubstituteId())
		if req.GetSubstituteId() != "" && (substitute == "" || req.GetDropped()) {
			return command.Invalid("substitute")
		}
		d, err := lockDay(ctx, tx, req.GetSpecialDayId())
		if err != nil {
			return err
		}
		if !d.released {
			return command.Refused("not_released")
		}
		list, err := clashes(ctx, tx, d)
		if err != nil {
			return err
		}
		id := command.Canonical(req.GetOfferingId())
		at := slices.IndexFunc(list, func(x *epochsv1.SpecialClash) bool {
			day, _ := command.Day(x.Date)
			return x.OfferingId == id && day.Equal(on)
		})
		if at < 0 {
			return command.Missing("offering")
		}
		decision := ""
		switch {
		case req.GetKept() && (!list[at].Covered || req.GetDropped() || substitute != ""):
			return command.Invalid("kept")
		case substitute != "" && len(list[at].TeacherNames) == 0:
			return command.Invalid("substitute") // none of its teachers is away
		case req.GetKept():
			decision = coverKept
		case req.GetDropped():
			decision = coverDropped
		case substitute != "":
			decision = coverSubstitute
		}
		if substitute != "" {
			free, err := ids(ctx, tx, `SELECT u.user_id::text FROM users u WHERE u.user_id = $1::uuid AND roles_at(u.user_id, u.roles, $2) & $3 <> 0 AND u.status <> 'LOCKED'
				AND NOT EXISTS (SELECT 1 FROM module_offering_teachers t WHERE t.offering_id = $4::uuid AND t.user_id = u.user_id)`, substitute, now, int32(authz.RoleTeacher), id)
			if err != nil {
				return err
			}
			if len(free) == 0 {
				return command.Invalid("substitute")
			}
		}
		b := notify.NewBatch(p.UserID, now)
		had, err := coversOf(ctx, tx, d.id)
		if err != nil {
			return err
		}
		is := func(c cover) bool { return c.offering == id && c.day.Equal(on) }
		if i := slices.IndexFunc(had, is); i >= 0 {
			if had[i].decision == decision && had[i].substitute == substitute {
				out.Clashes = list
				return nil
			}
			if err := had[i].tell(ctx, tx, now, b, gone); err != nil {
				return err
			}
		}
		if err := decide(ctx, tx, now, p.UserID, d.id, id, on, decision, substitute); err != nil {
			return err
		}
		if decision != "" {
			has, err := coversOf(ctx, tx, d.id)
			if err != nil {
				return err
			}
			if err := has[slices.IndexFunc(has, is)].tell(ctx, tx, now, b, ""); err != nil {
				return err
			}
		}
		if err := b.Close(ctx, tx); err != nil {
			return err
		}
		if out.Clashes, err = clashes(ctx, tx, d); err != nil {
			return err
		}
		return changed(ctx, tx, now, d)
	})
	return out, s.seen(ctx, err, func(tx pgx.Tx, now time.Time) error {
		d, err := findDay(ctx, tx, req.GetSpecialDayId(), "")
		if err != nil {
			return err
		}
		out.Clashes, err = clashes(ctx, tx, d)
		return err
	})
}
