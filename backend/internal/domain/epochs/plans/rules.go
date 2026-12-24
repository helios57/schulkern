package plans

// The grades that also see the offerings of a time grid, *Auch sichtbar für* (slice 2D.17; REQ-CUST-ACAD-043; UJ-17.S79,
// E57, E58, E62, UJ-16.E27; ADR-23, ADR-27; DATA-MODEL §4, *Which offerings a student sees*; PROFILES §3, *Changes and who
// is informed*): the school admin gives each grid other than the default grid a list of grades, each for a site. A student
// of such a grade whose class is at that site sees the grid's released offerings as if they were unlocked for her, in every
// epoch whose school year gives her that grade at that site (the SQL function student_sees_grid), so a new school year or a
// move of her class changes what she sees without a notice. A change of the list tells the family of each student who
// sees the grid's offerings because of it, or no longer sees them (her enrolments stay), and nobody else.

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/types/known/timestamppb"

	"github.com/helios57/schulkern/backend/internal/core/audit"
	"github.com/helios57/schulkern/backend/internal/core/events"
	"github.com/helios57/schulkern/backend/internal/core/notify"
	"github.com/helios57/schulkern/backend/internal/core/people"
	"github.com/helios57/schulkern/backend/internal/core/session"
	"github.com/helios57/schulkern/backend/internal/domain/epochs/catalog"
	epochsv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/epochs/v1"
	"github.com/helios57/schulkern/backend/internal/i18n"
)

// KindGridRule is the notice that the school's rule shows the offerings of a grid to a student or stopped doing so
// (subject the student, related the grid; Params.Before the outcome, After the grid's name, Subject her grade: the grade
// number, and after a colon the school's own label of it when it has one).
const KindGridRule = "epochs.grid_rule"

// The outcomes of KindGridRule (Params.Before).
const (
	outcomeRuleShown  = "rule_shown"
	outcomeRuleHidden = "rule_hidden"
)

// AuditGridRules is the field of the audit row of a change of the rules of a grid (action SETTINGS_CHANGED, subject the
// school, related the grid, before and after as JSON of gridRulesAudit).
const AuditGridRules = "grid_grade_rules"

// MaxGridRules is the most rules one save takes (13 grades at a few sites each).
const MaxGridRules = 60

// RuleService implements the rules RPCs of CatalogService (the school admin alone lists and saves them).
type RuleService struct{ s *Service }

// NewRuleService returns the service on the plan service.
func NewRuleService(s *Service) *RuleService { return &RuleService{s: s} }

// gridRulesAudit is a grid's rules as an audit row shows them: the grid and its rules as "6" or "6 · Spielhausen".
type gridRulesAudit struct {
	Grid  string   `json:"grid"`
	Rules []string `json:"rules"`
}

// ruleRow is a stored rule.
type ruleRow struct {
	grade int32
	site  string // "" for every site
	name  string
}

func (r ruleRow) text() string {
	if r.name == "" {
		return strconv.Itoa(int(r.grade))
	}
	return strconv.Itoa(int(r.grade)) + " · " + r.name
}

// rulesOf reads the stored rules of a grid by grade, then site name.
func rulesOf(ctx context.Context, db catalog.DB, grid string) ([]ruleRow, error) {
	rows, err := db.Query(ctx, `
		SELECT r.grade::int, coalesce(r.site_id::text, ''), coalesce(st.name, '')
		FROM grid_grade_rules r LEFT JOIN sites st ON st.site_id = r.site_id
		WHERE r.grid_id = $1::uuid ORDER BY r.grade, st.name, r.site_id`, grid)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(x pgx.CollectableRow) (ruleRow, error) {
		var r ruleRow
		return r, x.Scan(&r.grade, &r.site, &r.name)
	})
}

// reachDay is the day the students a rule reaches are counted on: today, or in the break the first day of the next epoch
// that is not over (the day of sightOf), so the list does not show 0 in the holidays.
func reachDay(ctx context.Context, db catalog.DB, now time.Time) (string, error) {
	today := catalog.Day(now).Format(time.DateOnly)
	var day string
	err := db.QueryRow(ctx, `
		SELECT least(greatest($1::date, lower(e.active_period)), upper(e.active_period) - 1)::text
		FROM epochs e WHERE upper(e.active_period) > $1::date ORDER BY lower(e.active_period) LIMIT 1`, today).Scan(&day)
	if errors.Is(err, pgx.ErrNoRows) {
		return today, nil
	}
	return day, err
}

// reached lists the names of the students a rule reaches on the day of reachDay: enrolled in its grade at its site (the
// grid's site for a rule of every site) and not on the grid as their own, by first name, then last name.
func reached(ctx context.Context, db catalog.DB, now time.Time, grid string, r ruleRow) ([]string, error) {
	day, err := reachDay(ctx, db, now)
	if err != nil {
		return nil, err
	}
	rows, err := db.Query(ctx, `
		SELECT s.first_name || ' ' || s.last_name
		FROM student_enrollments se JOIN students s ON s.student_id = se.student_id
		WHERE se.active_period @> $1::date AND se.grade = $2::int
		  AND ($3 = '' OR student_site_id(se.student_id, $1::date) = nullif($3, '')::uuid)
		  AND (SELECT g.site_id IS NULL OR g.site_id = student_site_id(se.student_id, $1::date) FROM time_grids g WHERE g.time_grid_id = $4::uuid)
		  AND student_week_grid_id(se.student_id, $1::date) <> $4::uuid
		ORDER BY s.first_name COLLATE "und-x-icu", s.last_name COLLATE "und-x-icu", s.student_id`,
		day, r.grade, r.site, grid)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowTo[string])
}

// ruleList is the rules of a grid as the answer shows them, with the students each reaches.
func ruleList(ctx context.Context, db catalog.DB, now time.Time, grid string) ([]*epochsv1.GridGradeRule, error) {
	stored, err := rulesOf(ctx, db, grid)
	if err != nil {
		return nil, err
	}
	out := make([]*epochsv1.GridGradeRule, 0, len(stored))
	for _, r := range stored {
		names, err := reached(ctx, db, now, grid, r)
		if err != nil {
			return nil, err
		}
		out = append(out, &epochsv1.GridGradeRule{Grade: r.grade, SiteId: r.site, SiteName: r.name, StudentCount: int32(len(names)), Students: names})
	}
	return out, nil
}

// ListGridGradeRules returns the rules of one grid. See the contract in catalog.proto.
func (r *RuleService) ListGridGradeRules(ctx context.Context, req *epochsv1.ListGridGradeRulesRequest) (*epochsv1.ListGridGradeRulesResponse, error) {
	if _, err := principal(ctx); err != nil {
		return nil, err
	}
	if !isUUID(req.GetGridId()) {
		return nil, status.Error(codes.InvalidArgument, "grid")
	}
	var known bool
	if err := r.s.pool.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM time_grids WHERE time_grid_id = $1::uuid)`, req.GetGridId()).Scan(&known); err != nil {
		return nil, r.s.done("listing the grid rules", err)
	}
	if !known {
		return nil, status.Error(codes.NotFound, "grid")
	}
	list, err := ruleList(ctx, r.s.pool, r.s.clock.Now(), req.GetGridId())
	if err != nil {
		return nil, r.s.done("listing the grid rules", err)
	}
	return &epochsv1.ListGridGradeRulesResponse{Rules: list}, nil
}

// sight is whether a student sees a grid in the epochs of one school year that are not over, and a day of such an epoch on which she is enrolled
// (the day of the epoch nearest to today, as student_sees_offering reads it): the one that shows it, else the first.
type sight struct {
	sees bool
	day  string
}

// sightOf lists, for every student enrolled on the day of an epoch that is not over, whether she sees the grid in one of
// them (her own grid, an unlock or the rule). The epochs are those of every school year that still has one, so a rule saved in the
// summer break, while the window of the next year's first epoch is open, reaches the students of that year.
func sightOf(ctx context.Context, db catalog.DB, now time.Time, grid string) (map[string]map[string]sight, error) {
	today := catalog.Day(now).Format(time.DateOnly)
	rows, err := db.Query(ctx, `
		SELECT DISTINCT e.academic_year_id::text, least(greatest($1::date, lower(e.active_period)), upper(e.active_period) - 1)::text, lower(e.active_period)::text
		FROM epochs e WHERE upper(e.active_period) > $1::date ORDER BY 2, 1`, today)
	if err != nil {
		return nil, err
	}
	type pair struct{ year, day, begins string }
	pairs, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (pair, error) {
		var p pair
		return p, r.Scan(&p.year, &p.day, &p.begins)
	})
	if err != nil {
		return nil, err
	}
	if len(pairs) == 0 { // no epoch ahead: the day of today in no year, as an unlock needs one
		pairs = []pair{{noYear, today, today}}
	}
	out := map[string]map[string]sight{} // student → school year → sight
	for _, p := range pairs {
		rows, err := db.Query(ctx, `
			SELECT se.student_id::text, student_sees_grid(se.student_id, $1::uuid, $2::uuid, $3::date, $4::date)
			FROM student_enrollments se WHERE se.active_period @> $3::date`, grid, p.year, p.day, p.begins)
		if err != nil {
			return nil, err
		}
		for rows.Next() {
			var id string
			var sees bool
			if err := rows.Scan(&id, &sees); err != nil {
				rows.Close()
				return nil, err
			}
			years := out[id]
			if years == nil {
				years = map[string]sight{}
				out[id] = years
			}
			if cur, seen := years[p.year]; !seen || (sees && !cur.sees) {
				years[p.year] = sight{sees: sees, day: p.day}
			}
		}
		rows.Close()
		if err := rows.Err(); err != nil {
			return nil, err
		}
	}
	return out, nil
}

const noYear = "00000000-0000-0000-0000-000000000000"

// SaveGridGradeRules saves the whole list of one grid. See the contract in catalog.proto.
func (r *RuleService) SaveGridGradeRules(ctx context.Context, req *epochsv1.SaveGridGradeRulesRequest) (*epochsv1.SaveGridGradeRulesResponse, error) {
	s := r.s
	p, err := principal(ctx)
	if err != nil {
		return nil, err
	}
	grid := req.GetGridId()
	if !isUUID(grid) {
		return nil, status.Error(codes.InvalidArgument, "grid")
	}
	if len(req.GetRules()) > MaxGridRules {
		return nil, status.Error(codes.InvalidArgument, "rules")
	}
	for _, x := range req.GetRules() {
		if x.GetGrade() < 0 || x.GetGrade() > 12 {
			return nil, status.Error(codes.InvalidArgument, "grade")
		}
		if x.GetSiteId() != "" && !isUUID(x.GetSiteId()) {
			return nil, status.Error(codes.InvalidArgument, "rule_site")
		}
	}
	out := &epochsv1.SaveGridGradeRulesResponse{}
	var family []string
	err = s.command(ctx, p, req.GetIdempotencyKey(), "SaveGridGradeRules", out, func(tx pgx.Tx, now time.Time) error {
		family = nil
		out.SavedAt = timestamppb.New(now)
		var name string
		var def bool
		var gridSite *string
		err := tx.QueryRow(ctx, `SELECT name, is_default, site_id::text FROM time_grids WHERE time_grid_id = $1::uuid FOR UPDATE`, grid).Scan(&name, &def, &gridSite)
		if errors.Is(err, pgx.ErrNoRows) {
			return status.Error(codes.NotFound, "grid")
		}
		if err != nil {
			return err
		}
		if def {
			return status.Error(codes.FailedPrecondition, "grid_not_unlockable")
		}
		// A grid of one site is shown to its own site only: the rule's site is that site. A grid of all sites names a site or none.
		type key struct {
			grade int32
			site  string
		}
		seen := map[key]bool{}
		var want []key
		for _, x := range req.GetRules() {
			site := x.GetSiteId()
			if gridSite != nil {
				if site != "" && site != *gridSite {
					return status.Error(codes.InvalidArgument, "rule_site")
				}
				site = *gridSite
			} else if site != "" {
				var exists bool
				if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM sites WHERE site_id = $1::uuid)`, site).Scan(&exists); err != nil {
					return err
				}
				if !exists {
					return status.Error(codes.InvalidArgument, "rule_site")
				}
			}
			k := key{x.GetGrade(), site}
			if seen[k] {
				return status.Error(codes.InvalidArgument, "grade")
			}
			seen[k] = true
			want = append(want, k)
		}
		before, err := rulesOf(ctx, tx, grid)
		if err != nil {
			return err
		}
		same := len(before) == len(want)
		if same {
			for _, b := range before {
				if !seen[key{b.grade, b.site}] {
					same = false
					break
				}
			}
		}
		if same {
			out.Rules, err = ruleList(ctx, tx, now, grid)
			return err
		}
		if req.GetOpened() != nil {
			opened := map[key]bool{}
			for _, x := range req.GetOpened().GetRules() {
				opened[key{x.GetGrade(), x.GetSiteId()}] = true
			}
			if len(opened) != len(before) || slices.ContainsFunc(before, func(b ruleRow) bool { return !opened[key{b.grade, b.site}] }) {
				return catalog.ErrStale
			}
		}
		was, err := sightOf(ctx, tx, now, grid)
		if err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `DELETE FROM grid_grade_rules WHERE grid_id = $1::uuid`, grid); err != nil {
			return err
		}
		for _, k := range want {
			if _, err := tx.Exec(ctx, `INSERT INTO grid_grade_rules (grid_id, grade, site_id) VALUES ($1::uuid, $2::int, nullif($3, '')::uuid)`, grid, k.grade, k.site); err != nil {
				return err
			}
		}
		now2, err := sightOf(ctx, tx, now, grid)
		if err != nil {
			return err
		}
		after, err := rulesOf(ctx, tx, grid)
		if err != nil {
			return err
		}
		if family, err = s.toldRules(ctx, tx, p, now, grid, name, before, after, was, now2); err != nil {
			return err
		}
		out.Rules, err = ruleList(ctx, tx, now, grid)
		return err
	})
	if err != nil {
		return nil, s.done("saving the grid rules", err)
	}
	if s.factsChanged != nil {
		s.factsChanged(context.WithoutCancel(ctx), family)
	}
	if kept, named := people.Again(ctx); named {
		if out.Rules, err = ruleList(kept, s.pool, s.clock.Now(), req.GetGridId()); err != nil {
			return nil, s.done("saving the grid rules", err)
		}
	}
	return out, nil
}

// toldRules writes the audit row of a change of the rules, the notices to the families of the students who now see the
// grid or no longer do, and the live events. It returns the accounts whose live streams follow the new grids: the students and
// their guardians with custody or academic view, not the coaches.
func (s *Service) toldRules(ctx context.Context, tx pgx.Tx, p session.Principal, now time.Time, grid, name string,
	before, after []ruleRow, was, is map[string]map[string]sight) ([]string, error) {
	was0, _ := json.Marshal(gridRulesAudit{Grid: name, Rules: ruleTexts(before)})
	is0, _ := json.Marshal(gridRulesAudit{Grid: name, Rules: ruleTexts(after)})
	if err := audit.Append(ctx, tx, now, audit.Entry{ActorUserID: p.UserID, ActorRoles: p.Roles, Action: audit.SettingsChanged,
		SubjectKind: audit.KindSchool, SubjectID: audit.SchoolID, RelatedID: grid, Field: AuditGridRules,
		Before: string(was0), After: string(is0)}); err != nil {
		return nil, err
	}
	// A student is changed when she sees the grid in a school year that she did not see it in before, or the other way round;
	// she is told once per such year (by its day), with the outcome and the grade of that year. The streams follow every
	// change, whichever year it is in.
	type flip struct {
		sees bool
		day  string
	}
	flips := map[string][]flip{}
	var changed []string
	for id, years := range is {
		for y, now2 := range years {
			if was[id][y].sees != now2.sees {
				flips[id] = append(flips[id], flip{sees: now2.sees, day: now2.day})
			}
		}
		if len(flips[id]) > 0 {
			sort.Slice(flips[id], func(i, j int) bool { return flips[id][i].day < flips[id][j].day })
			changed = append(changed, id)
		}
	}
	sort.Strings(changed)
	b := notify.NewBatch(p.UserID, now)
	var accounts []string
	for _, id := range changed {
		family, err := s.family(ctx, tx, now, id)
		if err != nil {
			return nil, err
		}
		for _, f := range flips[id] {
			var grade int
			var own *string
			if err := tx.QueryRow(ctx, `
				SELECT se.grade::int, (SELECT label FROM grade_labels gl WHERE gl.grade = se.grade)
				FROM student_enrollments se WHERE se.student_id = $1::uuid AND se.active_period @> $2::date`,
				id, f.day).Scan(&grade, &own); err != nil {
				return nil, err
			}
			subject := strconv.Itoa(grade)
			if own != nil && *own != "" {
				subject += ":" + *own
			}
			outcome := outcomeRuleHidden
			if f.sees {
				outcome = outcomeRuleShown
			}
			if _, err := b.Add(ctx, tx, notify.Notice{Kind: KindGridRule, SubjectKind: notify.SubjectStudent, SubjectID: id, RelatedID: grid,
				Params: notify.Params{Before: outcome, After: name, Subject: subject}}, family...); err != nil {
				return nil, err
			}
		}
		accounts = append(accounts, family...)
		circle, err := catalog.CircleOf(ctx, tx, catalog.Day(now), id)
		if err != nil {
			return nil, err
		}
		scopes := []string{events.ScopeOffice}
		for _, u := range circle {
			scopes = append(scopes, events.UserScope(u))
		}
		if err := planChanged(ctx, tx, now, scopes, id); err != nil {
			return nil, err
		}
	}
	if err := b.Close(ctx, tx); err != nil {
		return nil, err
	}
	slices.Sort(accounts)
	return slices.Compact(accounts), nil
}

// GridRuleRenderers is the text of the notice in the notification list: «Für Mael sind jetzt auch die Angebote von «Oberstufe
// Spielhausen» sichtbar (Regel der Schule für die 4. Klasse).» or, when the rule ended, the text of a removed unlock.
func GridRuleRenderers() map[string]notify.Renderer {
	return map[string]notify.Renderer{
		KindGridRule: {AboutStudent: true, Render: func(l i18n.Locale, v notify.View) notify.Text {
			t := notify.Text{Topic: i18n.T(l, i18n.NoticeTopicUnlock, nil), Link: "/plan"}
			if v.Student == nil {
				return t
			}
			own := v.Student.Sight.Own
			params := map[string]string{"student": v.Student.FirstName, "grid": v.Params.After, "grade": gradeName(l, v.Params.Subject)}
			key := i18n.NoticeGridRule
			switch {
			case v.Params.Before == outcomeRuleHidden && own:
				key = i18n.NoticeUnlockRemovedOwn
			case v.Params.Before == outcomeRuleHidden:
				key = i18n.NoticeUnlockRemoved
			case own:
				key = i18n.NoticeGridRuleOwn
			}
			t.What = i18n.T(l, key, params)
			return t
		}},
	}
}

// gradeName is the grade of a notice's subject ("6" or "6:own label") in the reader's language.
func gradeName(l i18n.Locale, subject string) string {
	num, own, _ := strings.Cut(subject, ":")
	if own != "" {
		return i18n.T(l, i18n.GradeOwn, map[string]string{"label": own})
	}
	g, _ := strconv.Atoi(num)
	n := map[string]string{"n": strconv.Itoa(g - 2)}
	switch {
	case g == 0:
		return i18n.T(l, i18n.GradePlaygroup, nil)
	case g <= 2:
		return i18n.T(l, i18n.GradeKindergarten, nil)
	case g <= 8:
		return i18n.T(l, i18n.GradePrimary, n)
	case g <= 11:
		return i18n.T(l, i18n.GradeOS, n)
	}
	return i18n.T(l, i18n.GradeTenth, nil)
}

// ruleTexts is the rules as the audit row shows them.
func ruleTexts(rows []ruleRow) []string {
	out := make([]string, len(rows))
	for i, r := range rows {
		out[i] = r.text()
	}
	return out
}
