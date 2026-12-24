package reports

import (
	"context"
	"errors"
	"slices"
	"time"

	"github.com/jackc/pgx/v5"
	"google.golang.org/protobuf/proto"

	"github.com/helios57/schulkern/backend/internal/core/audit"
	"github.com/helios57/schulkern/backend/internal/core/authz"
	"github.com/helios57/schulkern/backend/internal/core/command"
	"github.com/helios57/schulkern/backend/internal/core/events"
	"github.com/helios57/schulkern/backend/internal/core/people"
	"github.com/helios57/schulkern/backend/internal/core/settings"
	"github.com/helios57/schulkern/backend/internal/domain/epochs/catalog"
	epochsv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/epochs/v1"
)

// What the evaluations are narrowed to (#470; REQ-CUST-ACAD-026; UJ-17.S151): the site, then the levels there, then the coaches there, as the filter
// of the school's lists; and whether the target is printed for a student (wish #472; REQ-CUST-ACAD-019; UJ-16.S91).

// PrintEventType is the live event of a changed print setting (scopes: the office and the teachers).
const PrintEventType = "schulkern.epochs.v1.PlanChanged"

// PrintAuditField is the field of the audit row of a changed print setting, before and after "true" or "false".
const PrintAuditField = "report_print_target"

// placed is a student with where she belongs: what the filter narrows.
type placed struct{ id, site, level, coach, coachName string }

// checkChoice refuses an ID that is no UUID.
func checkChoice(c *epochsv1.ReportChoice) error {
	for _, id := range []string{c.GetSiteId(), c.GetLevelId(), c.GetCoachUserId()} {
		if id != "" && !isUUID(id) {
			return command.Invalid("choice")
		}
	}
	return nil
}

// chosen is the choice of a request, or the one its caller made last when it names none.
func chosen(ctx context.Context, db catalog.DB, user string, want *epochsv1.ReportChoice) (*epochsv1.ReportChoice, error) {
	if want != nil {
		return want, checkChoice(want)
	}
	c := &epochsv1.ReportChoice{}
	err := db.QueryRow(ctx, `SELECT coalesce(site_id::text, ''), coalesce(level_id::text, ''), coalesce(coach_user_id::text, '') FROM report_choices WHERE user_id = $1::uuid`,
		user).Scan(&c.SiteId, &c.LevelId, &c.CoachUserId)
	if errors.Is(err, pgx.ErrNoRows) {
		err = nil
	}
	return c, err
}

// narrow applies the choice, part after part, to the students and says after each part what the next one can be. A part that fits nobody is all.
func narrow(ctx context.Context, db catalog.DB, list []placed, want *epochsv1.ReportChoice) ([]placed, *epochsv1.ReportFilter, error) {
	sites, err := people.Sites(ctx, db)
	if err != nil {
		return nil, nil, err
	}
	levels, err := settings.ReadLevels(ctx, db)
	if err != nil {
		return nil, nil, err
	}
	out := &epochsv1.ReportFilter{Choice: &epochsv1.ReportChoice{}}
	pick := func(id string, to *string, of func(placed) string) {
		if id != "" && slices.ContainsFunc(list, func(p placed) bool { return of(p) == id }) {
			*to = id
			list = slices.DeleteFunc(slices.Clone(list), func(p placed) bool { return of(p) != id })
		}
	}
	site := func(p placed) string { return p.site }
	level := func(p placed) string { return p.level }
	for _, x := range sites {
		if slices.ContainsFunc(list, func(p placed) bool { return p.site == x.ID }) {
			out.Sites = append(out.Sites, &epochsv1.ReportOption{Id: x.ID, Name: x.Name})
		}
	}
	pick(want.GetSiteId(), &out.Choice.SiteId, site)
	for _, x := range levels {
		if slices.ContainsFunc(list, func(p placed) bool { return p.level == x.ID }) {
			out.Levels = append(out.Levels, &epochsv1.ReportOption{Id: x.ID, Name: x.Name})
		}
	}
	pick(want.GetLevelId(), &out.Choice.LevelId, level)
	for _, p := range list {
		if p.coach != "" && !slices.ContainsFunc(out.Coaches, func(o *epochsv1.ReportOption) bool { return o.Id == p.coach }) {
			out.Coaches = append(out.Coaches, &epochsv1.ReportOption{Id: p.coach, Name: p.coachName})
		}
	}
	slices.SortFunc(out.Coaches, func(a, b *epochsv1.ReportOption) int { return people.Naturally(a.Name, b.Name) })
	pick(want.GetCoachUserId(), &out.Choice.CoachUserId, func(p placed) string { return p.coach })
	return list, out, nil
}

// SaveReportChoice keeps the caller's choice. See the contract in reports.proto.
func (s *Service) SaveReportChoice(ctx context.Context, req *epochsv1.SaveReportChoiceRequest) (*epochsv1.SaveReportChoiceResponse, error) {
	p, err := caller(ctx, authz.ActionSchoolStatistics)
	if err != nil {
		return nil, err
	}
	c := req.GetChoice()
	if err := checkChoice(c); err != nil {
		return nil, err
	}
	out := &epochsv1.SaveReportChoiceResponse{}
	return out, s.run.Change(ctx, p, req.GetIdempotencyKey(), "SaveReportChoice", out, func(tx pgx.Tx, now time.Time) error {
		tag, err := tx.Exec(ctx, `
			INSERT INTO report_choices (user_id, site_id, level_id, coach_user_id, updated_at)
			SELECT $1::uuid, s, l, u, $5 FROM (SELECT NULLIF($2, '')::uuid s, NULLIF($3, '')::uuid l, NULLIF($4, '')::uuid u) x
			WHERE (s IS NULL OR EXISTS (SELECT 1 FROM sites WHERE site_id = s)) AND (l IS NULL OR EXISTS (SELECT 1 FROM school_levels WHERE level_id = l))
			  AND (u IS NULL OR EXISTS (SELECT 1 FROM users WHERE user_id = u))
			ON CONFLICT (user_id) DO UPDATE SET site_id = EXCLUDED.site_id, level_id = EXCLUDED.level_id, coach_user_id = EXCLUDED.coach_user_id, updated_at = EXCLUDED.updated_at`,
			p.UserID, c.GetSiteId(), c.GetLevelId(), c.GetCoachUserId(), now)
		if err == nil && tag.RowsAffected() == 0 {
			return command.Missing("choice")
		}
		return err
	})
}

// printTargets tells for each student whether the target is printed on her reports: yes, unless somebody took it off.
func printTargets(ctx context.Context, db catalog.DB, students []string) (map[string]bool, error) {
	out := make(map[string]bool, len(students))
	for _, id := range students {
		out[id] = true
	}
	rows, err := db.Query(ctx, `SELECT student_id::text FROM report_print_settings WHERE NOT print_target AND student_id = ANY($1::uuid[])`, students)
	if err != nil {
		return nil, err
	}
	var id string
	_, err = pgx.ForEachRow(rows, []any{&id}, func() error { out[id] = false; return nil })
	return out, err
}

// SetReportTargetPrint sets whether the target is printed on the reports of a student. See the contract in reports.proto.
func (s *Service) SetReportTargetPrint(ctx context.Context, req *epochsv1.SetReportTargetPrintRequest) (*epochsv1.SetReportTargetPrintResponse, error) {
	p, err := caller(ctx, authz.ActionCoachPlans)
	if err != nil {
		return nil, err
	}
	student := req.GetStudentId()
	if !isUUID(student) {
		return nil, command.Invalid("student_id")
	}
	out := &epochsv1.SetReportTargetPrintResponse{}
	return out, s.run.Change(ctx, p, req.GetIdempotencyKey(), "SetReportTargetPrint", out, func(tx pgx.Tx, now time.Time) error {
		// In the summer, when nobody is enrolled, her coach at the end of the school year.
		day, err := catalog.SchoolDay(ctx, tx, catalog.Day(now))
		if err != nil {
			return err
		}
		may := false
		if p.Roles.Has(authz.RoleSchoolAdmin) {
			err = tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM students WHERE student_id = $1::uuid)`, student).Scan(&may)
		} else {
			var rel authz.Relations
			if rel, err = people.CoachRelationsAt(ctx, tx, day, catalog.Day(now), p.UserID); err == nil {
				may = rel.CoachOf(student)
			}
		}
		if err != nil {
			return err
		}
		if !may {
			return command.Denied("coachee")
		}
		was, err := printTargets(ctx, tx, []string{student})
		if err != nil || was[student] == req.GetPrint() {
			return err
		}
		if _, err := tx.Exec(ctx, `
			INSERT INTO report_print_settings (student_id, print_target, updated_by, updated_at) VALUES ($1::uuid, $2, $3::uuid, $4)
			ON CONFLICT (student_id) DO UPDATE SET print_target = EXCLUDED.print_target, updated_by = EXCLUDED.updated_by, updated_at = EXCLUDED.updated_at`,
			student, req.GetPrint(), p.UserID, now); err != nil {
			return err
		}
		text := map[bool]string{true: "true", false: "false"}
		if err := audit.Append(ctx, tx, now, audit.Entry{ActorUserID: p.UserID, ActorRoles: p.Roles, Action: audit.PersonUpdated, SubjectKind: audit.KindStudent,
			SubjectID: student, Field: PrintAuditField, Before: text[was[student]], After: text[req.GetPrint()]}); err != nil {
			return err
		}
		payload, _ := proto.Marshal(&epochsv1.PlanChanged{StudentId: student})
		return events.Append(ctx, tx, now, events.New{Scopes: []string{events.ScopeOffice, events.ScopeTeachers}, Type: PrintEventType, EntityID: student, RowVersion: 1, Payload: payload})
	})
}
