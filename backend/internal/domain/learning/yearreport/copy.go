package yearreport

import (
	"context"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/helios57/schulkern/backend/internal/core/dates"
	"github.com/helios57/schulkern/backend/internal/core/session"
)

// A template from one of this or an earlier school year (YEAR-REPORT §1; slice 6B.9; REQ-CUST-ACAD-069, -076; UJ-02.E89): everything that stands in it comes
// along, its days on the same weekday of the new school year. What families would read waits for the school admin: each standard text is out of the reports until she confirms it, each text
// suggestion a draft. People who left come along too and are marked, so she sees whom to replace.

func (s *Templates) copyOf(ctx context.Context, tx pgx.Tx, now time.Time, p session.Principal, y year, level, site, from string) (id string, t *template, err error) {
	t, err = loadTemplate(ctx, tx, now, from)
	if err != nil {
		return "", nil, err
	}
	if t == nil {
		return "", nil, bad("copy_from")
	}
	t.moveDays(y.first.Year() - t.yearFirst.Year())
	if err := tx.QueryRow(ctx, `
		INSERT INTO year_report_templates (academic_year_id, level_id, site_id, title, language, guide, team_teachers, team_care, encloses_overview, encloses_year, opens_on, remind_days, copied_from,
		       created_by, created_at, updated_by, updated_at, visible_from, signed_by, sign_line, dated_on, dated_month)
		VALUES ($1::uuid, NULLIF($2, '')::uuid, NULLIF($3, '')::uuid, $4, $5, $6, $7, $8, $9, $20, $10::date, $11, $12::uuid, $13::uuid, $14, $13::uuid, $14, $15::date, $16, $17, $18::date, $19) RETURNING template_id::text`,
		y.id, level, site, t.title, string(t.language), t.guide, t.teamTeachers, t.teamCare, t.encloses, iso(t.opensOn), t.remindDays, t.id, p.UserID, now, dateOrNil(t.visibleFrom), t.signer, t.signLine,
		dateOrNil(t.dated), t.datedMonth, t.whole).Scan(&id); err != nil {
		return "", nil, err
	}
	for i, sec := range t.live() {
		var section string
		if err := tx.QueryRow(ctx, `INSERT INTO year_report_sections (template_id, position, title, updated_by, updated_at) VALUES ($1::uuid, $2, $3, $4::uuid, $5) RETURNING section_id::text`,
			id, i+1, sec.title, p.UserID, now).Scan(&section); err != nil {
			return "", nil, err
		}
		for j, b := range sec.blocks {
			if b.archived {
				continue
			}
			block, err := insertBlock(ctx, tx, now, p, section, j+1, b.row())
			if err != nil {
				return "", nil, err
			}
			if b.kind == kindStandard && b.text != "" {
				if _, err := tx.Exec(ctx, `UPDATE year_report_blocks SET check_text = true WHERE block_id = $1::uuid`, block); err != nil {
					return "", nil, err
				}
			}
			for k, x := range b.sentences {
				if x.archived {
					continue
				}
				if _, err := tx.Exec(ctx, `
					INSERT INTO year_report_sentences (block_id, position, text, suggest_other_level, suggest_from_grade, updated_by, updated_at) VALUES ($1::uuid, $2, $3, $4, $5, $6::uuid, $7)`,
					block, k+1, x.text, x.otherLevel, x.fromGrade, p.UserID, now); err != nil {
					return "", nil, err
				}
			}
			for _, x := range b.people {
				if _, err := tx.Exec(ctx, `INSERT INTO year_report_people (block_id, user_id) VALUES ($1::uuid, $2::uuid)`, block, x.id); err != nil {
					return "", nil, err
				}
			}
		}
	}
	for i, x := range t.suggestions {
		if x.archived {
			continue
		}
		if _, err := tx.Exec(ctx, `
			INSERT INTO year_report_suggestions (template_id, site_id, position, title, text, draft, updated_by, updated_at) VALUES ($1::uuid, NULLIF($2, '')::uuid, $3, $4, $5, true, $6::uuid, $7)`,
			id, x.siteID, i+1, x.title, x.text, p.UserID, now); err != nil {
			return "", nil, err
		}
	}
	for i, x := range t.stages {
		if _, err := tx.Exec(ctx, `INSERT INTO year_report_stages (template_id, stage, name, used, due_on) VALUES ($1::uuid, $2, $3, $4, $5::date)`, id, stageNames[i], x.name, x.used, dateOrNil(x.due)); err != nil {
			return "", nil, err
		}
	}
	_, err = tx.Exec(ctx, `
		WITH team AS (INSERT INTO year_report_team (template_id, user_id) SELECT $1::uuid, user_id FROM year_report_team WHERE template_id = $2::uuid)
		INSERT INTO year_report_readers (template_id, coach_user_id, reader_user_id) SELECT $1::uuid, coach_user_id, reader_user_id FROM year_report_readers WHERE template_id = $2::uuid`, id, t.id)
	return id, t, err
}

// moveDays moves the days of a template as the dates of the school year move (core dates); a date that is only a month keeps its month.
func (t *template) moveDays(years int) {
	move := func(d *time.Time) *time.Time {
		if d == nil {
			return nil
		}
		day := dates.Moved(*d, years)
		return &day
	}
	t.opensOn, t.visibleFrom = dates.Moved(t.opensOn, years), move(t.visibleFrom)
	for i := range t.stages {
		t.stages[i].due = move(t.stages[i].due)
	}
	if t.dated != nil && t.datedMonth {
		month := t.dated.AddDate(years, 0, 0)
		t.dated = &month
	} else {
		t.dated = move(t.dated)
	}
}
