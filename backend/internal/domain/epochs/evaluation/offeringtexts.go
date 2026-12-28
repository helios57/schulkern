package evaluation

import (
	"context"
	"errors"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/helios57/schulkern/backend/internal/core/authz"
	"github.com/helios57/schulkern/backend/internal/core/people"
	"github.com/helios57/schulkern/backend/internal/domain/epochs/catalog"
	"github.com/helios57/schulkern/backend/internal/domain/epochs/modules"
	"github.com/helios57/schulkern/backend/internal/i18n"
)

// OfferingTexts gives the year report the modules of the students and what was written about them (people.OfferingTexts; slice 6B.4;
// REQ-CUST-ACAD-072; YEAR-REPORT §3): on a level with *Rückmeldung* the sentences of the epochs and the year summary, on one with
// completion sheets the comments of the sheets.
type OfferingTexts struct {
	// Table computes the yearly evaluation (reports.Overview); without it there is no enclosure.
	Table func(ctx context.Context, db catalog.DB, now time.Time, lang i18n.Locale, student, year string, whole bool) (*people.YearOverview, error)
}

var _ people.OfferingTexts = OfferingTexts{}

// reading is the connection of the caller, a pool or her transaction, for the functions of epochs that also serve commands.
type reading struct{ people.Querier }

// Exec is never called by a read.
func (reading) Exec(context.Context, string, ...any) (pgconn.CommandTag, error) {
	return pgconn.CommandTag{}, errors.New("evaluation: a read of the year report writes nothing")
}

// Overview is the table of the yearly evaluation of a student.
func (o OfferingTexts) Overview(ctx context.Context, db people.Querier, now time.Time, lang i18n.Locale, student, year string, whole bool) (*people.YearOverview, error) {
	if o.Table == nil {
		return nil, nil
	}
	return o.Table(ctx, reading{db}, now, lang, student, year, whole)
}

// selfModules adds the approved self modules of the epochs that have begun, those of one title together.
func selfModules(ctx context.Context, tx people.Querier, today time.Time, year string, students []string, out map[string][]people.AttendedModule) error {
	rows, err := tx.Query(ctx, `
		SELECT sm.student_id::text, min(sm.self_module_id::text), sm.title, array_agg(DISTINCT e.number::int ORDER BY e.number::int)
		FROM self_modules sm JOIN epochs e USING (epoch_id)
		WHERE sm.student_id = ANY($1::uuid[]) AND sm.state = 'APPROVED' AND e.academic_year_id = $2::uuid AND lower(e.active_period) <= $3::date
		GROUP BY sm.student_id, sm.title ORDER BY sm.student_id, min(e.number), sm.title COLLATE "und-x-icu"`, students, year, dayText(today))
	if err != nil {
		return err
	}
	var student string
	var m people.AttendedModule
	_, err = pgx.ForEachRow(rows, []any{&student, &m.ID, &m.Title, &m.Epochs}, func() error {
		out[student] = append(out[student], people.AttendedModule{ID: m.ID, Title: m.Title, Epochs: m.Epochs, Self: true, Counts: true})
		m.Epochs = nil // the next row gets a list of its own
		return nil
	})
	return err
}

// OfYear reads the modules of many students in a school year, in the order of their first epoch.
func (OfferingTexts) OfYear(ctx context.Context, db people.Querier, now time.Time, year string, students []string) (map[string][]people.AttendedModule, error) {
	tx := reading{db}
	out := map[string][]people.AttendedModule{}
	y, ok, err := catalog.YearByID(ctx, tx, year)
	if err != nil || !ok || len(students) == 0 {
		return out, err
	}
	epochs, err := catalog.List(ctx, tx, year)
	if err != nil {
		return nil, err
	}
	// Whose sentences are the feedback and whose the comments of the sheets, by epoch; and the evaluation of the year.
	feedback := map[string]map[string]bool{}
	var last time.Time
	for _, e := range epochs {
		if e.First.After(last) {
			last = e.First
		}
		if e.First.After(catalog.Day(now)) {
			continue
		}
		modes, err := ModesIn(ctx, tx, now, e, students...)
		if err != nil {
			return nil, err
		}
		feedback[e.ID] = map[string]bool{}
		for _, s := range students {
			feedback[e.ID][s] = modes.Feedback(s)
		}
	}
	today := catalog.Day(now)
	yearModes, err := modesOn(ctx, tx, y.First, last, within(today, last, y.Last), today, students...)
	if err != nil {
		return nil, err
	}
	// What belongs to an offering is read once for each offering, and the level a child has in an epoch once for each epoch: read again for every module of every
	// child, a school of 570 took 400 ms (issue #563).
	rows, err := tx.Query(ctx, `
		WITH taken AS MATERIALIZED (
		    SELECT pl.student_id, en.enrolment_id, en.offering_id
		    FROM (SELECT DISTINCT unnest($1::uuid[]) AS student_id) x JOIN epoch_plans pl ON pl.student_id = x.student_id
		    JOIN enrolments en ON en.plan_id = pl.plan_id AND en.status = 'CONFIRMED' AND NOT en.trial),
		offered AS MATERIALIZED (
		    SELECT o.offering_id, m.module_id, m.title, s.subject_id, s.name AS subject, e.epoch_id, e.number, NOT m.excluded_from_evaluation AS counts, g.level_id, r.grade_from,
		           fb.general_text, fb.updated_at AS described,
		           ARRAY(SELECT t.user_id::text FROM module_offering_teachers t JOIN users u USING (user_id) WHERE t.offering_id = o.offering_id ORDER BY u.last_name, u.first_name, t.user_id) AS teachers
		    FROM (SELECT DISTINCT offering_id FROM taken) x JOIN module_offerings o ON o.offering_id = x.offering_id
		    JOIN modules m ON m.module_id = o.module_id AND `+modules.LivedKind+` <> 'STUDY_TIME'
		    JOIN epochs e ON e.epoch_id = o.epoch_id JOIN time_grids g ON g.time_grid_id = o.grid_id
		    LEFT JOIN subjects s ON s.subject_id = m.subject_id LEFT JOIN module_rules r ON r.module_id = m.module_id AND r.kind = 'GRADE_RANGE'
		    LEFT JOIN offering_feedback fb ON fb.offering_id = o.offering_id
		    WHERE e.academic_year_id = $2::uuid AND lower(e.active_period) <= $3::date),
		levels AS MATERIALIZED (
		    SELECT x.student_id, x.epoch_id, student_level_in_epoch(x.student_id, x.epoch_id, $3::date) AS level_id
		    FROM (SELECT DISTINCT taken.student_id, offered.epoch_id FROM taken JOIN offered ON offered.offering_id = taken.offering_id AND offered.level_id IS NOT NULL) x)
		SELECT t.student_id::text, o.module_id::text, o.title, coalesce(o.subject_id::text, ''), coalesce(o.subject, ''), o.epoch_id::text, o.number, o.counts,
		       coalesce(o.level_id <> l.level_id, false), o.grade_from,
		       coalesce(fe.text, ''), coalesce(mc.comment, ''), coalesce(o.general_text, ''), CASE WHEN fe.text IS NOT NULL THEN fe.updated_at ELSE mc.recorded_at END, o.described,
		       o.teachers
		FROM taken t JOIN offered o ON o.offering_id = t.offering_id LEFT JOIN levels l ON l.student_id = t.student_id AND l.epoch_id = o.epoch_id
		LEFT JOIN offering_feedback_entries fe ON fe.enrolment_id = t.enrolment_id
		LEFT JOIN module_completions mc ON mc.enrolment_id = t.enrolment_id AND mc.status <> 'REMOVAL_REQUESTED'
		ORDER BY t.student_id, o.number, o.title COLLATE "und-x-icu", o.offering_id`, students, year, dayText(today))
	if err != nil {
		return nil, err
	}
	at := map[[2]string]int{}
	var student, epoch, sentence, comment, general string
	var number int
	var counts, other bool
	var from *int
	var teachers []string
	var m people.AttendedModule
	var written, described *time.Time
	if _, err := pgx.ForEachRow(rows, []any{&student, &m.ID, &m.Title, &m.SubjectID, &m.Subject, &epoch, &number, &counts, &other, &from, &sentence, &comment, &general, &written, &described, &teachers}, func() error {
		k := [2]string{student, m.ID}
		i, ok := at[k]
		if !ok {
			i = len(out[student])
			at[k] = i
			out[student] = append(out[student], people.AttendedModule{ID: m.ID, Title: m.Title, SubjectID: m.SubjectID, Subject: m.Subject, Counts: counts, FromGrade: from,
				Summary: yearModes.Feedback(student)})
		}
		x := &out[student][i]
		if n := len(x.Epochs); n == 0 || x.Epochs[n-1] != number {
			x.Epochs = append(x.Epochs, number)
		}
		x.WholeYear, x.OtherLevel = len(x.Epochs) == len(epochs), x.OtherLevel || other
		if general != "" {
			x.General.Draft, x.General.At = general, *described // the latest epoch that has one
		}
		text := comment
		if feedback[epoch][student] {
			text = sentence
		}
		if text != "" {
			x.Sentences = append(x.Sentences, people.EpochSentence{Epoch: number, Text: text})
			if written != nil && written.After(x.Personal.At) {
				x.Personal.At = *written
			}
		}
		// The teachers of the latest epoch come first.
		for j := len(teachers) - 1; j >= 0; j-- {
			x.Teachers = append([]people.TextWriter{{ID: teachers[j]}}, without(x.Teachers, teachers[j])...)
		}
		return nil
	}); err != nil {
		return nil, err
	}
	for s, list := range out {
		for i := range list {
			var parts []string
			for _, e := range list[i].Sentences {
				parts = append(parts, e.Text)
			}
			list[i].Personal.Draft = strings.Join(parts, " ")
		}
		out[s] = list
	}
	if err := writtenTexts(ctx, tx, now, year, students, out); err != nil {
		return nil, err
	}
	return out, selfModules(ctx, tx, today, year, students, out)
}

func without(list []people.TextWriter, id string) []people.TextWriter {
	out := list[:0:0]
	for _, x := range list {
		if x.ID != id {
			out = append(out, x)
		}
	}
	return out
}

// writtenTexts fills in what people wrote for the year, and the names of the teachers.
func writtenTexts(ctx context.Context, tx people.Querier, now time.Time, year string, students []string, out map[string][]people.AttendedModule) error {
	type key struct{ student, module string }
	texts := map[key]people.YearText{}
	rows, err := tx.Query(ctx, `
		SELECT coalesce(y.student, ''), y.module_id::text, y.text, coalesce(y.updated_by::text, ''), coalesce(u.first_name || ' ' || u.last_name, ''), y.updated_at, y.row_version FROM (
		    SELECT student_id::text AS student, module_id, text, updated_by, updated_at, row_version FROM year_summaries WHERE academic_year_id = $1::uuid AND student_id = ANY($2::uuid[])
		    UNION ALL SELECT NULL, module_id, text, updated_by, updated_at, row_version FROM year_general_texts WHERE academic_year_id = $1::uuid) y
		LEFT JOIN users u ON u.user_id = y.updated_by`, year, students)
	if err != nil {
		return err
	}
	var k key
	var t people.YearText
	if _, err := pgx.ForEachRow(rows, []any{&k.student, &k.module, &t.Text, &t.ByID, &t.By, &t.At, &t.Version}, func() error {
		texts[k] = t
		t.Text = nil // the next row gets a string of its own
		return nil
	}); err != nil {
		return err
	}
	names := map[string]people.TextWriter{}
	rows, err = tx.Query(ctx, `
		SELECT u.user_id::text, u.first_name || ' ' || u.last_name, u.status = 'ACTIVE' AND roles_at(u.user_id, u.roles, $2) & $3 <> 0 FROM users u
		WHERE u.user_id IN (SELECT t.user_id FROM module_offering_teachers t JOIN module_offerings o USING (offering_id) JOIN epochs e USING (epoch_id) WHERE e.academic_year_id = $1::uuid)`, year, now, int32(authz.RoleTeacher))
	if err != nil {
		return err
	}
	var w people.TextWriter
	if _, err := pgx.ForEachRow(rows, []any{&w.ID, &w.Name, &w.Active}, func() error { names[w.ID] = w; return nil }); err != nil {
		return err
	}
	for s, list := range out {
		for i := range list {
			m := &list[i]
			for j, x := range m.Teachers {
				m.Teachers[j] = names[x.ID]
			}
			m.Personal = written(m.Personal, texts[key{s, m.ID}])
			m.General = written(m.General, texts[key{"", m.ID}])
		}
	}
	return nil
}

// written lays what was saved over the draft. An empty text was taken back: the draft stands again, but the version goes on.
func written(draft, saved people.YearText) people.YearText {
	if saved.Version == 0 {
		return draft
	}
	saved.Draft = draft.Draft
	if saved.Text != nil && *saved.Text == "" {
		saved.Text = nil
		if draft.At.After(saved.At) {
			saved.At = draft.At
		}
	}
	return saved
}

// TaughtIn are the modules a person teaches in the school year; none for whoever is no teacher any more.
func (OfferingTexts) TaughtIn(ctx context.Context, tx people.Querier, now time.Time, year, user string) (map[string]bool, error) {
	rows, err := tx.Query(ctx, `SELECT DISTINCT o.module_id::text FROM module_offerings o JOIN epochs e USING (epoch_id) JOIN module_offering_teachers t USING (offering_id) JOIN users u USING (user_id)
		WHERE e.academic_year_id = $1::uuid AND t.user_id = $2::uuid AND o.status = 'RELEASED' AND u.status = 'ACTIVE' AND roles_at(u.user_id, u.roles, $3) & $4 <> 0`,
		year, user, now, int32(authz.RoleTeacher))
	if err != nil {
		return nil, err
	}
	ids, err := pgx.CollectRows(rows, pgx.RowTo[string])
	out := map[string]bool{}
	for _, id := range ids {
		out[id] = true
	}
	return out, err
}

// SavePersonal writes the year summary of a student from her year report; its last writer is told when another person changes it.
func (OfferingTexts) SavePersonal(ctx context.Context, tx pgx.Tx, now time.Time, by, student, module, year, text string, version int64) (int64, error) {
	f := summaryFacts{student: student, module: module, year: year}
	was, last, is, err := lockSummary(ctx, tx, f)
	switch {
	case err != nil:
		return 0, err
	case is != version:
		return 0, people.ErrTextStale
	case was == text && version > 0:
		return version, nil
	}
	if err := tx.QueryRow(ctx, `SELECT title FROM modules WHERE module_id = $1::uuid`, module).Scan(&f.title); err != nil {
		return 0, err
	}
	return version + 1, writeSummary(ctx, tx, by, now, f, text, last)
}

// SaveGeneral writes the description of a module for every report of the school year.
func (OfferingTexts) SaveGeneral(ctx context.Context, tx pgx.Tx, now time.Time, by, module, year, text string, version int64) (int64, error) {
	if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtext('general:' || $1 || $2))`, module, year); err != nil {
		return 0, err
	}
	var was string
	var now0 int64
	err := tx.QueryRow(ctx, `SELECT text, row_version FROM year_general_texts WHERE module_id = $1::uuid AND academic_year_id = $2::uuid`, module, year).Scan(&was, &now0)
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return 0, err
	}
	switch {
	case now0 != version:
		return 0, people.ErrTextStale
	case was == text && version > 0:
		return version, nil
	}
	_, err = tx.Exec(ctx, `
		INSERT INTO year_general_texts (module_id, academic_year_id, text, written_by, updated_by, updated_at) VALUES ($1::uuid, $2::uuid, $3, $4::uuid, $4::uuid, $5)
		ON CONFLICT (module_id, academic_year_id) DO UPDATE SET text = EXCLUDED.text, updated_by = EXCLUDED.updated_by, updated_at = EXCLUDED.updated_at,
		       row_version = year_general_texts.row_version + 1`, module, year, text, by, now)
	return version + 1, err
}
