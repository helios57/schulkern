package plans

// The offerings of another level for one student (slice 2D.13; REQ-CUST-ACAD-042; UJ-16.S33, E24, E25, E26, UJ-17.S75;
// ADR-23, ADR-27; DATA-MODEL §4, *Which offerings a student sees*; PROFILES §3, *Changes and who is informed*): the
// student's coach, the secretary and the school admin show the offerings of one more time grid to a student for the school
// year of the plan, and take that back. The student and her guardians see the offerings of the grid through the one
// visibility rule (the SQL function student_sees_offering), their live streams follow through AuthzFactsChanged, and
// everyone concerned is told in the same transaction. Her enrolments stay when the unlock ends.

import (
	"context"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"github.com/helios57/schulkern/backend/internal/clock"
	"github.com/helios57/schulkern/backend/internal/core/audit"
	"github.com/helios57/schulkern/backend/internal/core/events"
	"github.com/helios57/schulkern/backend/internal/core/notify"
	"github.com/helios57/schulkern/backend/internal/core/session"
	"github.com/helios57/schulkern/backend/internal/domain/epochs/catalog"
	epochsv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/epochs/v1"
	"github.com/helios57/schulkern/backend/internal/i18n"
)

// KindGridUnlock is the notice that another level's offerings became visible for a student or stopped being so (subject
// the student, related the grid; Params.Before the outcome, After the grid's name, Subject the school year).
const KindGridUnlock = "epochs.grid_unlock"

// The outcomes of KindGridUnlock (Params.Before).
const (
	outcomeUnlocked = "unlocked"
	outcomeRemoved  = "unlock_removed"
)

// epochDay is the day of the epoch nearest to today: the day on which the student's site and grid are read.
func epochDay(e catalog.Epoch, now time.Time) time.Time {
	day := catalog.Day(now)
	if day.Before(e.First) {
		return e.First
	}
	if day.After(e.Last) {
		return e.Last
	}
	return day
}

// inCurrentYear tells whether the epoch is one of the school year that holds today (an unlock is made in that year only,
// like every change of a plan, PROTO-CONTRACTS §3).
func inCurrentYear(ctx context.Context, db catalog.DB, now time.Time, e catalog.Epoch) (bool, error) {
	year, ok, err := catalog.YearOf(ctx, db, catalog.Day(now))
	return ok && year.ID == e.YearID, err
}

// currentYearOnly refuses staff the actions on a plan of an earlier school year (REQ-CUST-ACAD-040: earlier years are read-only):
// FAILED_PRECONDITION year_over.
func currentYearOnly(ctx context.Context, db catalog.DB, now time.Time, e catalog.Epoch) error {
	current, err := inCurrentYear(ctx, db, now, e)
	if err != nil {
		return err
	}
	if !current {
		return status.Error(codes.FailedPrecondition, "year_over")
	}
	return nil
}

// gridUnlocksOf lists the grids unlocked for the student in the school year of the epoch (only those that count: the
// grid covers her class's site and is not her own grid) and, with canUnlock, the grids to choose from.
func gridUnlocksOf(ctx context.Context, db catalog.DB, now time.Time, student string, e catalog.Epoch, canUnlock bool) (*epochsv1.GridUnlocks, error) {
	out := &epochsv1.GridUnlocks{CanUnlock: canUnlock}
	day := epochDay(e, now).Format(time.DateOnly)
	if err := db.QueryRow(ctx, `SELECT name FROM academic_years WHERE academic_year_id = $1::uuid`, e.YearID).Scan(&out.YearName); err != nil {
		return nil, err
	}
	list := func(sql string) ([]*epochsv1.GridOption, error) {
		rows, err := db.Query(ctx, sql, student, e.YearID, day, e.ID)
		if err != nil {
			return nil, err
		}
		return pgx.CollectRows(rows, func(r pgx.CollectableRow) (*epochsv1.GridOption, error) {
			var g epochsv1.GridOption
			return &g, r.Scan(&g.Id, &g.Name)
		})
	}
	var err error
	if out.ByRule, err = list(`
		SELECT g.time_grid_id::text, g.name FROM time_grids g
		WHERE student_grid_by_rule($1::uuid, g.time_grid_id, $3::date) AND g.time_grid_id <> student_grid_in_epoch($1::uuid, $4::uuid, $3::date)
		  AND NOT student_grid_unlocked($1::uuid, g.time_grid_id, $2::uuid, $3::date)
		ORDER BY g.name COLLATE "und-x-icu", g.time_grid_id`); err != nil {
		return nil, err
	}
	if out.Unlocked, err = list(`
		SELECT g.time_grid_id::text, g.name FROM student_grid_unlocks u JOIN time_grids g ON g.time_grid_id = u.grid_id
		WHERE u.student_id = $1::uuid AND u.academic_year_id = $2::uuid AND student_grid_unlocked($1::uuid, u.grid_id, $2::uuid, $3::date)
		  AND g.time_grid_id <> student_grid_in_epoch($1::uuid, $4::uuid, $3::date)
		ORDER BY g.name COLLATE "und-x-icu", g.time_grid_id`); err != nil || !canUnlock {
		return out, err
	}
	out.Unlockable, err = list(`
		SELECT g.time_grid_id::text, g.name FROM time_grids g
		WHERE NOT g.is_default AND (g.site_id IS NULL OR g.site_id = student_site_id($1::uuid, $3::date))
		  AND student_site_id($1::uuid, $3::date) IS NOT NULL
		  AND g.time_grid_id <> student_grid_in_epoch($1::uuid, $4::uuid, $3::date)
		  AND NOT student_grid_by_rule($1::uuid, g.time_grid_id, $3::date)
		  AND NOT EXISTS (SELECT 1 FROM student_grid_unlocks u WHERE u.student_id = $1::uuid AND u.grid_id = g.time_grid_id AND u.academic_year_id = $2::uuid)
		ORDER BY g.name COLLATE "und-x-icu", g.time_grid_id`)
	return out, err
}

// unlockers tells whether the caller may unlock for the student: the school admin, the secretary and her coach (the
// service decides who is her coach), for a student enrolled today or from a later day (one who joins later, as GetPlan and
// GetCoacheePlan show the button). It locks her enrolment, so a coach change cannot slip in between the check and the write.
func (s *Service) unlockers(ctx context.Context, tx pgx.Tx, now time.Time, p session.Principal, student string) (bool, error) {
	// The day her enrolment counts from: today, or the first day of an enrolment that begins later (her coach is the one of that day).
	var from time.Time
	err := tx.QueryRow(ctx, `
		SELECT greatest(lower(active_period), $2::date) FROM student_enrollments
		WHERE student_id = $1::uuid AND active_period && daterange($2::date, NULL) ORDER BY lower(active_period) LIMIT 1 FOR UPDATE`,
		student, catalog.Day(now).Format(time.DateOnly)).Scan(&from)
	if errors.Is(err, pgx.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	at := time.Date(from.Year(), from.Month(), from.Day(), 0, 0, 0, 0, clock.Zurich)
	if at.Before(now) {
		at = now
	}
	return actsForStudent(ctx, tx, at, p, student, true)
}

// SetGridUnlock shows the offerings of another time grid to one student for the school year of the epoch, or takes that
// back. See the contract in plans.proto.
func (s *Service) SetGridUnlock(ctx context.Context, req *epochsv1.SetGridUnlockRequest) (*epochsv1.SetGridUnlockResponse, error) {
	p, err := principal(ctx)
	if err != nil {
		return nil, err
	}
	if !isUUID(req.GetStudentId()) {
		return nil, status.Error(codes.InvalidArgument, "student_id")
	}
	if !isUUID(req.GetGridId()) {
		return nil, status.Error(codes.InvalidArgument, "grid_id")
	}
	out := &epochsv1.SetGridUnlockResponse{}
	var family []string
	err = s.command(ctx, p, req.GetIdempotencyKey(), "SetGridUnlock", out, func(tx pgx.Tx, now time.Time) error {
		ok, err := s.unlockers(ctx, tx, now, p, req.GetStudentId())
		if err != nil {
			return err
		}
		if !ok {
			return status.Error(codes.PermissionDenied, "student")
		}
		e, err := epochByID(ctx, tx, now, req.GetEpochId())
		if err != nil {
			return err
		}
		current, err := inCurrentYear(ctx, tx, now, e)
		if err != nil {
			return err
		}
		if !current {
			return status.Error(codes.FailedPrecondition, "year_over")
		}
		var name string
		var def bool
		var site *string
		err = tx.QueryRow(ctx, `SELECT name, is_default, site_id::text FROM time_grids WHERE time_grid_id = $1::uuid`, req.GetGridId()).Scan(&name, &def, &site)
		if errors.Is(err, pgx.ErrNoRows) {
			return status.Error(codes.NotFound, "grid")
		}
		if err != nil {
			return err
		}
		day := epochDay(e, now).Format(time.DateOnly)
		if req.GetUnlock() {
			// Only a grid of her class's site (or of all sites) other than the default grid and her own grid.
			var allowed bool
			if err := tx.QueryRow(ctx, `
				SELECT NOT $2::boolean AND student_site_id($1::uuid, $4::date) IS NOT NULL
				       AND ($3::uuid IS NULL OR $3::uuid = student_site_id($1::uuid, $4::date))
				       AND $5::uuid <> student_grid_in_epoch($1::uuid, $6::uuid, $4::date)
				       AND NOT student_grid_by_rule($1::uuid, $5::uuid, $4::date)`,
				req.GetStudentId(), def, site, day, req.GetGridId(), e.ID).Scan(&allowed); err != nil {
				return err
			}
			if !allowed {
				return status.Error(codes.FailedPrecondition, "grid_not_unlockable")
			}
			tag, err := tx.Exec(ctx, `
				INSERT INTO student_grid_unlocks (student_id, grid_id, academic_year_id, unlocked_by, unlocked_at)
				VALUES ($1::uuid, $2::uuid, $3::uuid, $4::uuid, $5) ON CONFLICT DO NOTHING`,
				req.GetStudentId(), req.GetGridId(), e.YearID, p.UserID, now)
			if err != nil {
				return err
			}
			if tag.RowsAffected() == 0 {
				return status.Error(codes.FailedPrecondition, "unlock_same")
			}
		} else {
			tag, err := tx.Exec(ctx, `DELETE FROM student_grid_unlocks WHERE student_id = $1::uuid AND grid_id = $2::uuid AND academic_year_id = $3::uuid`,
				req.GetStudentId(), req.GetGridId(), e.YearID)
			if err != nil {
				return err
			}
			if tag.RowsAffected() == 0 {
				return status.Error(codes.FailedPrecondition, "unlock_same")
			}
		}
		var yearName string
		if err := tx.QueryRow(ctx, `SELECT name FROM academic_years WHERE academic_year_id = $1::uuid`, e.YearID).Scan(&yearName); err != nil {
			return err
		}
		// A grid the school's rule still shows to her stays visible: taking the unlock back changes nothing she sees, so nobody is told it is gone.
		var ruled bool
		if err := tx.QueryRow(ctx, `SELECT student_grid_by_rule($1::uuid, $2::uuid, $3::date)`, req.GetStudentId(), req.GetGridId(), day).Scan(&ruled); err != nil {
			return err
		}
		if family, err = s.told(ctx, tx, p, now, req, name, yearName, !req.GetUnlock() && ruled); err != nil {
			return err
		}
		if out.GridUnlocks, err = gridUnlocksOf(ctx, tx, now, req.GetStudentId(), e, true); err != nil {
			return err
		}
		return nil
	})
	if err != nil {
		return nil, s.done("setting a grid unlock", err)
	}
	if s.factsChanged != nil {
		s.factsChanged(context.WithoutCancel(ctx), family)
	}
	return out, nil
}

// told writes the audit row and the notices of an unlock or its removal, and sends the live event of the plan to the
// student's circle and the office, and, because planChangedFor adds the scope teachers, every teacher. It returns the accounts whose live streams follow the new grids: the
// student and her guardians with custody or academic view, not the coach.
func (s *Service) told(ctx context.Context, tx pgx.Tx, p session.Principal, now time.Time, req *epochsv1.SetGridUnlockRequest, grid, year string, unchanged bool) ([]string, error) {
	action, entry := audit.StudentGridUnlocked, audit.Entry{After: grid + " · " + year}
	outcome := outcomeUnlocked
	if !req.GetUnlock() {
		action, entry, outcome = audit.StudentGridUnlockRemoved, audit.Entry{Before: grid + " · " + year}, outcomeRemoved
	}
	entry.ActorUserID, entry.ActorRoles, entry.Action = p.UserID, p.Roles, action
	entry.SubjectKind, entry.SubjectID, entry.RelatedID, entry.Field = audit.KindStudent, req.GetStudentId(), req.GetGridId(), "grid"
	if err := audit.Append(ctx, tx, now, entry); err != nil {
		return nil, err
	}
	circle, err := catalog.CircleOf(ctx, tx, catalog.Day(now), req.GetStudentId())
	if err != nil {
		return nil, err
	}
	// unchanged: the unlock is gone but the rule still shows the grid, so nothing she sees changed and nobody is told.
	if !unchanged {
		b := notify.NewBatch(p.UserID, now)
		if _, err := b.Add(ctx, tx, notify.Notice{Kind: KindGridUnlock, SubjectKind: notify.SubjectStudent, SubjectID: req.GetStudentId(), RelatedID: req.GetGridId(),
			Params: notify.Params{Before: outcome, After: grid, Subject: year}}, circle...); err != nil {
			return nil, err
		}
		if err := b.Close(ctx, tx); err != nil {
			return nil, err
		}
	}
	scopes := []string{events.ScopeOffice}
	for _, u := range circle {
		scopes = append(scopes, events.UserScope(u))
	}
	if err := planChanged(ctx, tx, now, scopes, req.GetStudentId()); err != nil {
		return nil, err
	}
	// The coach's deputy is not told of an unlock (slice 2D.19): PROFILES §3 names the deputy only in the rows that say so
	// (the decisions, the requests and the deputy's own appointment); the row of an unlock names the family and the coach.
	// When the deputy unlocks, the coach is told as when another person acts (the batch leaves out only the actor).
	coach, err := coachOf(ctx, tx, req.GetStudentId(), now)
	if err != nil {
		return nil, err
	}
	var family []string
	for _, u := range circle {
		if u != coach {
			family = append(family, u)
		}
	}
	return family, nil
}

// GridUnlockRenderers is the text of the notice in the notification list: «Für Leo sind jetzt auch die Angebote von «Oberstufe
// Spielhausen» sichtbar, bis Ende Schuljahr 2026/27.» The child is named by her first name; the student reads «Für dich».
func GridUnlockRenderers() map[string]notify.Renderer {
	return map[string]notify.Renderer{
		// Told to a coach once for a whole run of several students (slice 2D.18).
		KindGridUnlocks: {Children: true, Render: func(l i18n.Locale, v notify.View) notify.Text {
			return notify.Text{Topic: i18n.T(l, i18n.NoticeTopicUnlock, nil), Link: "/coachees",
				What: i18n.T(l, i18n.NoticeUnlocks, map[string]string{"students": v.Params.Before, "grid": v.Params.After, "year": v.Params.Subject})}
		}},
		KindGridUnlock: {AboutStudent: true, Render: func(l i18n.Locale, v notify.View) notify.Text {
			t := notify.Text{Topic: i18n.T(l, i18n.NoticeTopicUnlock, nil), Link: "/plan"}
			if v.Student == nil {
				return t
			}
			own := v.Student.Sight.Own
			key := i18n.NoticeUnlock
			switch {
			case v.Params.Before == outcomeRemoved && own:
				key = i18n.NoticeUnlockRemovedOwn
			case v.Params.Before == outcomeRemoved:
				key = i18n.NoticeUnlockRemoved
			case own:
				key = i18n.NoticeUnlockOwn
			}
			t.What = i18n.T(l, key, map[string]string{"student": v.Student.FirstName, "grid": v.Params.After, "year": v.Params.Subject})
			return t
		}},
	}
}

// UnlockedGrids is the grid source of the live streams (events.GridSource; REALTIME-AND-TRANSPORT §2): for a student and for
// each guardian with custody or academic view (not information only) the grids unlocked for a student of hers in the school
// year of a running or coming enrolment of hers, if the grid covers her class's site, those the school's rule shows her, and
// her own grid in each epoch that is not over.
func UnlockedGrids(ctx context.Context, pool *pgxpool.Pool, userID, today string) ([]events.GridYear, error) {
	rows, err := pool.Query(ctx, `
		WITH kids AS (
		    SELECT student_id FROM students WHERE user_id = $1::uuid
		    UNION SELECT sg.student_id FROM guardians g JOIN student_guardians sg ON sg.guardian_id = g.guardian_id
		          WHERE g.user_id = $1::uuid AND sg.valid_period @> $2::date AND (sg.custody OR sg.academic_view) AND NOT sg.info_only)
		SELECT DISTINCT u.grid_id::text, u.academic_year_id::text
		FROM kids k JOIN student_enrollments se ON se.student_id = k.student_id AND (upper_inf(se.active_period) OR upper(se.active_period) > $2::date)
		JOIN classes c ON c.class_id = se.class_id
		JOIN student_grid_unlocks u ON u.student_id = k.student_id AND u.academic_year_id = c.academic_year_id
		JOIN time_grids g ON g.time_grid_id = u.grid_id AND NOT g.is_default
		     AND (g.site_id IS NULL OR g.site_id = coalesce(c.site_id, (SELECT site_id FROM sites ORDER BY site_id LIMIT 1)))
		UNION
		-- the grids the school's rule shows to her grade at her class's site, in the school year of her enrolment: the grade and
		-- the site of that enrolment are the ones student_grid_by_rule reads on any day of that year's epochs (a class and its
		-- enrolments belong to one year, so the enrolment of the pair's year is the one active on those days)
		SELECT DISTINCT r.grid_id::text, c.academic_year_id::text
		FROM kids k JOIN student_enrollments se ON se.student_id = k.student_id AND (upper_inf(se.active_period) OR upper(se.active_period) > $2::date)
		JOIN classes c ON c.class_id = se.class_id
		JOIN grid_grade_rules r ON r.grade = se.grade
		JOIN time_grids g ON g.time_grid_id = r.grid_id AND NOT g.is_default
		WHERE (r.site_id IS NULL OR r.site_id = coalesce(c.site_id, (SELECT site_id FROM sites ORDER BY site_id LIMIT 1)))
		  AND (g.site_id IS NULL OR g.site_id = coalesce(c.site_id, (SELECT site_id FROM sites ORDER BY site_id LIMIT 1)))
		UNION
		-- her own grid in every epoch that is not over: a level set by hand from a day on gives the running epoch another grid than
		-- the coming ones (issue #361), and her stream follows the offerings of both
		SELECT DISTINCT student_grid_in_epoch(k.student_id, e.epoch_id, $2::date)::text, e.academic_year_id::text
		FROM kids k JOIN student_enrollments se ON se.student_id = k.student_id AND (upper_inf(se.active_period) OR upper(se.active_period) > $2::date)
		JOIN classes c ON c.class_id = se.class_id
		JOIN epochs e ON e.academic_year_id = c.academic_year_id AND upper(e.active_period) > $2::date`, userID, today)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (events.GridYear, error) {
		var g events.GridYear
		return g, r.Scan(&g.GridID, &g.YearID)
	})
}
