package yearreport

import (
	"context"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/helios57/schulkern/backend/internal/core/session"
)

// A template from one of this or an earlier school year (YEAR-REPORT §1; slice 6B.9; REQ-CUST-ACAD-069, -076; UJ-02.E89): everything that stands in it comes
// along, but no day. What families would read waits for the school admin: each standard text is out of the reports until she confirms it, each text
// suggestion a draft. People who left come along too and are marked, so she sees whom to replace.

func (s *Templates) copyOf(ctx context.Context, tx pgx.Tx, now time.Time, p session.Principal, y year, level, site string, opens time.Time, from string) (id, title string, err error) {
	t, err := loadTemplate(ctx, tx, now, from)
	if err != nil {
		return "", "", err
	}
	if t == nil {
		return "", "", bad("copy_from")
	}
	if err := tx.QueryRow(ctx, `
		INSERT INTO year_report_templates (academic_year_id, level_id, site_id, title, language, guide, team_teachers, team_care, encloses_overview, opens_on, remind_days, copied_from,
		       created_by, created_at, updated_by, updated_at)
		VALUES ($1::uuid, NULLIF($2, '')::uuid, NULLIF($3, '')::uuid, $4, $5, $6, $7, $8, $9, $10::date, $11, $12::uuid, $13::uuid, $14, $13::uuid, $14) RETURNING template_id::text`,
		y.id, level, site, t.title, string(t.language), t.guide, t.teamTeachers, t.teamCare, t.encloses, iso(opens), t.remindDays, t.id, p.UserID, now).Scan(&id); err != nil {
		return "", "", err
	}
	for i, sec := range t.live() {
		var section string
		if err := tx.QueryRow(ctx, `INSERT INTO year_report_sections (template_id, position, title, updated_by, updated_at) VALUES ($1::uuid, $2, $3, $4::uuid, $5) RETURNING section_id::text`,
			id, i+1, sec.title, p.UserID, now).Scan(&section); err != nil {
			return "", "", err
		}
		for j, b := range sec.blocks {
			if b.archived {
				continue
			}
			block, err := insertBlock(ctx, tx, now, p, section, j+1, b.row())
			if err != nil {
				return "", "", err
			}
			if b.kind == kindStandard && b.text != "" {
				if _, err := tx.Exec(ctx, `UPDATE year_report_blocks SET check_text = true WHERE block_id = $1::uuid`, block); err != nil {
					return "", "", err
				}
			}
			for k, x := range b.sentences {
				if x.archived {
					continue
				}
				if _, err := tx.Exec(ctx, `
					INSERT INTO year_report_sentences (block_id, position, text, suggest_other_level, suggest_from_grade, updated_by, updated_at) VALUES ($1::uuid, $2, $3, $4, $5, $6::uuid, $7)`,
					block, k+1, x.text, x.otherLevel, x.fromGrade, p.UserID, now); err != nil {
					return "", "", err
				}
			}
			for _, x := range b.people {
				if _, err := tx.Exec(ctx, `INSERT INTO year_report_people (block_id, user_id) VALUES ($1::uuid, $2::uuid)`, block, x.id); err != nil {
					return "", "", err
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
			return "", "", err
		}
	}
	for i, x := range t.stages {
		if _, err := tx.Exec(ctx, `INSERT INTO year_report_stages (template_id, stage, name, used) VALUES ($1::uuid, $2, $3, $4)`, id, stageNames[i], x.name, x.used); err != nil {
			return "", "", err
		}
	}
	_, err = tx.Exec(ctx, `
		WITH team AS (INSERT INTO year_report_team (template_id, user_id) SELECT $1::uuid, user_id FROM year_report_team WHERE template_id = $2::uuid)
		INSERT INTO year_report_readers (template_id, coach_user_id, reader_user_id) SELECT $1::uuid, coach_user_id, reader_user_id FROM year_report_readers WHERE template_id = $2::uuid`, id, t.id)
	return id, t.title, err
}
