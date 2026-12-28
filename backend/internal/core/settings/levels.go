package settings

// The school's levels (*Stufen*) and the own labels of the grades (slice 1D.16; REQ-CUST-GOV-028;
// UJ-17.S71, S74, S77, E46, E52; ADR-24). A grade is the HarmoS number 0-12 of
// student_enrollments.grade, the one fact per child; a level is a range of grades, so a student's level
// follows from her grade, never from her class. Files, rules and grids store the number, never a label.

import (
	"context"
	"encoding/json"
	"fmt"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
)

// Level is a level of the school: a name and the grades From to To (both included).
type Level struct {
	ID, Name string
	From, To int
}

// GradeLabel is the own label of a grade; a grade without one shows its built-in label.
type GradeLabel struct {
	Grade int
	Label string
}

// GradeCount is the number of current students of a grade.
type GradeCount struct{ Grade, Students int }

// Limits of levels and labels (DATA-MODEL §2).
const (
	maxLevelName  = 40
	maxGradeLabel = 30
	maxLevels     = 13
	// Grades is the number of grades: 0 (playgroup) to 12 (the voluntary 10th school year).
	Grades = 13
)

// BuiltinName is the built-in label of a grade in de-CH, the language every uniqueness check uses.
func BuiltinName(grade int) string {
	switch {
	case grade == 0:
		return "Spielgruppe"
	case grade <= 2:
		return "Kindergarten"
	case grade <= 8:
		return strconv.Itoa(grade-2) + ". Klasse"
	case grade <= 11:
		return "OS " + strconv.Itoa(grade-2)
	}
	return "10. Schuljahr"
}

// LevelOf is the level that holds a grade; ok is false for a grade no level holds.
func LevelOf(levels []Level, grade int) (Level, bool) {
	for _, l := range levels {
		if grade >= l.From && grade <= l.To {
			return l, true
		}
	}
	return Level{}, false
}

// CleanLevels checks the list as saved: every level needs a name (at most 40 characters) and grades
// 0-12 with from not above to; names are unique ignoring case; ranges never overlap. The error names
// the entry by its index in the list ("level_name:2", "level_duplicate:1", "level_range:0") and for
// an overlap the later level in grade order, the earlier one and the first grade they share
// ("level_overlap:3:1:4"). The list returned is in the order of the grades.
func CleanLevels(levels []Level) ([]Level, error) {
	if len(levels) > maxLevels {
		return nil, invalid("levels")
	}
	type entry struct {
		Level
		index int
	}
	list := make([]entry, 0, len(levels))
	seen := map[string]bool{}
	for i, l := range levels {
		name := strings.Join(strings.Fields(l.Name), " ")
		if name == "" || utf8.RuneCountInString(name) > maxLevelName || hasControl(name) {
			return nil, invalid("level_name:" + strconv.Itoa(i))
		}
		if l.From < 0 || l.To > Grades-1 || l.From > l.To {
			return nil, invalid("level_range:" + strconv.Itoa(i))
		}
		if seen[fold(name)] {
			return nil, invalid("level_duplicate:" + strconv.Itoa(i))
		}
		seen[fold(name)] = true
		l.Name = name
		list = append(list, entry{l, i})
	}
	sort.SliceStable(list, func(a, b int) bool { return list[a].From < list[b].From })
	out := make([]Level, 0, len(list))
	for k, e := range list {
		if k > 0 && e.From <= list[k-1].To {
			return nil, invalid(fmt.Sprintf("level_overlap:%d:%d:%d", e.index, list[k-1].index, e.From))
		}
		out = append(out, e.Level)
	}
	return out, nil
}

// CleanGradeLabels checks the own labels (the whole list) and returns them by grade. Every label is
// tidied, not empty ("grade_label_empty:<grade>") and at most 30 characters ("grade_label_long:<grade>");
// a grade named twice or outside 0-12 is "grade_label_grade". The effective label of every grade (its
// own, else its built-in one) must be unique, compared ignoring case and always against the de-CH
// labels: "grade_label_taken:<grade>:<other grade>" names the higher of two grades with the same label
// and the lower one. The two built-in Kindergarten labels are exempt while both stay built-in.
func CleanGradeLabels(labels []GradeLabel) ([]GradeLabel, error) {
	own := map[int]string{}
	for _, l := range labels {
		if l.Grade < 0 || l.Grade >= Grades {
			return nil, invalid("grade_label_grade")
		}
		if _, dup := own[l.Grade]; dup {
			return nil, invalid("grade_label_grade")
		}
		label := strings.Join(strings.Fields(l.Label), " ")
		g := strconv.Itoa(l.Grade)
		if label == "" || hasControl(label) {
			return nil, invalid("grade_label_empty:" + g)
		}
		if utf8.RuneCountInString(label) > maxGradeLabel {
			return nil, invalid("grade_label_long:" + g)
		}
		own[l.Grade] = label
	}
	effective := func(g int) string {
		if label, ok := own[g]; ok {
			return fold(label)
		}
		return fold(BuiltinName(g))
	}
	for h := 1; h < Grades; h++ {
		for g := 0; g < h; g++ {
			_, ownG := own[g]
			_, ownH := own[h]
			if (ownG || ownH) && effective(g) == effective(h) {
				return nil, invalid(fmt.Sprintf("grade_label_taken:%d:%d", h, g))
			}
		}
	}
	out := make([]GradeLabel, 0, len(own))
	for g := 0; g < Grades; g++ {
		if label, ok := own[g]; ok {
			out = append(out, GradeLabel{g, label})
		}
	}
	return out, nil
}

// GradeSubject is a grade as a notice keeps it, with the school's own label of today: "10" or "11:Abschlussklasse" (a comma in a label is written as a blank);
// i18n.GradeName reads it.
func GradeSubject(labels []GradeLabel, grade int) string {
	out := strconv.Itoa(grade)
	for _, l := range labels {
		if l.Grade == grade {
			out += ":" + strings.ReplaceAll(l.Label, ",", " ")
		}
	}
	return out
}

// ReadLevels returns the levels in the order of their grades.
func ReadLevels(ctx context.Context, db Reader) ([]Level, error) {
	return collect[Level](ctx, db, "levels", `
		SELECT level_id::text, name, grade_from::int, grade_to::int FROM school_levels ORDER BY grade_from, level_id`)
}

// ReadGradeLabels returns the own labels by grade.
func ReadGradeLabels(ctx context.Context, db Reader) ([]GradeLabel, error) {
	return collect[GradeLabel](ctx, db, "grade labels", `SELECT grade::int, label FROM grade_labels ORDER BY grade`)
}

// LevelsJSON is the levels as the audit trail stores them before and after a change.
func LevelsJSON(levels []Level) string {
	type entry struct {
		Name string `json:"name"`
		From int    `json:"from"`
		To   int    `json:"to"`
	}
	list := make([]entry, 0, len(levels))
	for _, l := range levels {
		list = append(list, entry{l.Name, l.From, l.To})
	}
	b, _ := json.Marshal(list) // plain structs always marshal
	return string(b)
}

// GradeLabelsJSON is the own labels as the audit trail stores them before and after a change.
func GradeLabelsJSON(labels []GradeLabel) string {
	type entry struct {
		Grade int    `json:"grade"`
		Label string `json:"label"`
	}
	list := make([]entry, 0, len(labels))
	for _, l := range labels {
		list = append(list, entry{l.Grade, l.Label})
	}
	b, _ := json.Marshal(list) // plain structs always marshal
	return string(b)
}

// SaveLevels replaces the levels with the cleaned list: an entry with an ID is kept (and renamed or
// resized), one without is new, a saved one missing from the list is removed. It returns the audit
// change (none when nothing differs). kept are the children kept from the caller.
func SaveLevels(ctx context.Context, tx Querier, today time.Time, levels []Level, kept ...string) ([]Change, error) {
	before, err := ReadLevels(ctx, tx)
	if err != nil {
		return nil, err
	}
	known := map[string]bool{}
	for _, l := range before {
		known[l.ID] = true
	}
	keptSet := map[string]bool{}
	for i, l := range levels {
		if l.ID == "" {
			continue
		}
		if !known[l.ID] {
			return nil, invalid("level_unknown:" + strconv.Itoa(i))
		}
		if keptSet[l.ID] {
			return nil, invalid("level_unknown:" + strconv.Itoa(i)) // the same level twice
		}
		keptSet[l.ID] = true
	}
	if err := levelInUse(ctx, tx, before, keptSet, kept); err != nil {
		return nil, err
	}
	for _, l := range before {
		if keptSet[l.ID] {
			continue
		}
		works, err := placeUsed(ctx, tx, today, "level_id", l.ID)
		if err != nil {
			return nil, err
		}
		if works {
			return nil, invalid("level_used:" + l.Name)
		}
		if _, err := tx.Exec(ctx, `DELETE FROM school_levels WHERE level_id = $1::uuid`, l.ID); namedElsewhere(err) {
			return nil, invalid("level_used:" + l.Name)
		} else if err != nil {
			return nil, fmt.Errorf("settings: removing levels: %w", err)
		}
	}
	for _, l := range levels {
		var err error
		if l.ID == "" {
			_, err = tx.Exec(ctx, `INSERT INTO school_levels (name, grade_from, grade_to) VALUES ($1, $2, $3)`, l.Name, l.From, l.To)
		} else {
			_, err = tx.Exec(ctx, `UPDATE school_levels SET name = $2, grade_from = $3, grade_to = $4 WHERE level_id = $1::uuid`, l.ID, l.Name, l.From, l.To)
		}
		if err != nil {
			return nil, fmt.Errorf("settings: writing a level: %w", err)
		}
	}
	after, err := ReadLevels(ctx, tx)
	if err != nil {
		return nil, err
	}
	if was, is := LevelsJSON(before), LevelsJSON(after); was != is {
		return []Change{{Field: "levels", Before: was, After: is}}, nil
	}
	return nil, nil
}

// SaveGradeLabels replaces all own labels with the cleaned list and returns the audit change.
func SaveGradeLabels(ctx context.Context, tx Querier, labels []GradeLabel) ([]Change, error) {
	before, err := ReadGradeLabels(ctx, tx)
	if err != nil {
		return nil, err
	}
	if _, err := tx.Exec(ctx, `DELETE FROM grade_labels`); err != nil {
		return nil, fmt.Errorf("settings: removing grade labels: %w", err)
	}
	for _, l := range labels {
		if _, err := tx.Exec(ctx, `INSERT INTO grade_labels (grade, label) VALUES ($1, $2)`, l.Grade, l.Label); err != nil {
			return nil, fmt.Errorf("settings: writing a grade label: %w", err)
		}
	}
	if was, is := GradeLabelsJSON(before), GradeLabelsJSON(labels); was != is {
		return []Change{{Field: "grade_labels", Before: was, After: is}}, nil
	}
	return nil, nil
}

// GradesWithoutLevel counts the current students (enrolled on day) of each grade that no level holds, a student
// who holds a level by hand on day left out; grades without students are left out. It is the
// warning of a save, never a refusal. The children of kept are not counted.
func GradesWithoutLevel(ctx context.Context, db Reader, day time.Time, levels []Level, kept ...string) ([]GradeCount, error) {
	var open []int32
	for g := 0; g < Grades; g++ {
		if _, ok := LevelOf(levels, g); !ok {
			open = append(open, int32(g))
		}
	}
	if len(open) == 0 {
		return nil, nil
	}
	rows, err := db.Query(ctx, `
		SELECT se.grade::int, count(*)::int FROM student_enrollments se
		WHERE se.active_period @> $1::date AND se.grade::int = ANY($2::int[]) AND se.student_id <> ALL($3::uuid[])
		  AND student_hand_level_id(se.student_id, $1::date, $1::date) IS NULL
		GROUP BY se.grade ORDER BY se.grade`,
		day.Format(time.DateOnly), open, append([]string{}, kept...))
	if err != nil {
		return nil, fmt.Errorf("settings: counting the grades without a level: %w", err)
	}
	out, err := pgx.CollectRows(rows, pgx.RowToStructByPos[GradeCount])
	if err != nil {
		return nil, fmt.Errorf("settings: counting the grades without a level: %w", err)
	}
	return out, nil
}

// LevelNames lists, for the grades of a class (ascending), the name of the level of each in order,
// each once; a grade without a level is the empty name.
func LevelNames(levels []Level, grades []int32) []string {
	var out []string
	seen := map[string]bool{}
	for _, g := range grades {
		name := ""
		if l, ok := LevelOf(levels, int(g)); ok {
			name = l.Name
		}
		if !seen[name] {
			seen[name] = true
			out = append(out, name)
		}
	}
	return out
}

// ClassHand is what a class holds of levels set by hand (slice 2D.15; REQ-CUST-GOV-028): the grades of its current
// students without a level of their own and the levels the others hold by hand on the day.
type ClassHand struct {
	Grades []int32
	Levels []string
}

// HandOfClasses returns, for every class that has a current student with a level set by hand, what the class holds;
// a class without one is not in the map and its levels follow its grades alone. day is a day of the school year.
func HandOfClasses(ctx context.Context, db Reader, day time.Time) (map[string]ClassHand, error) {
	rows, err := db.Query(ctx, `
		SELECT c.class_id::text,
		       coalesce(array_agg(DISTINCT e.grade::int ORDER BY e.grade::int) FILTER (WHERE h.level_id IS NULL), '{}'),
		       array_agg(DISTINCT h.level_id::text) FILTER (WHERE h.level_id IS NOT NULL)
		FROM classes c
		JOIN student_enrollments e ON e.class_id = c.class_id AND e.active_period @> $1::date
		CROSS JOIN LATERAL (SELECT student_hand_level_id(e.student_id, $1::date, $1::date) AS level_id) h
		-- Asked per student only when somebody at all has a level by hand.
		WHERE EXISTS (SELECT FROM student_levels) OR EXISTS (SELECT FROM student_level_history)
		GROUP BY c.class_id HAVING bool_or(h.level_id IS NOT NULL)`, day.Format(time.DateOnly))
	if err != nil {
		return nil, fmt.Errorf("settings: reading the levels set by hand: %w", err)
	}
	out := map[string]ClassHand{}
	var id string
	var h ClassHand
	if _, err := pgx.ForEachRow(rows, []any{&id, &h.Grades, &h.Levels}, func() error {
		out[id] = h
		h = ClassHand{}
		return nil
	}); err != nil {
		return nil, fmt.Errorf("settings: reading the levels set by hand: %w", err)
	}
	return out, nil
}

// LevelNamesWith is LevelNames for a class that also holds levels set by hand: the levels of the grades and the
// hand levels, each once, in the order of their grades (a grade without a level counts at its own grade).
func LevelNamesWith(levels []Level, grades []int32, hand []string) []string {
	type entry struct {
		name string
		at   int
	}
	var list []entry
	seen := map[string]bool{}
	add := func(name string, at int) {
		if !seen[name] {
			seen[name] = true
			list = append(list, entry{name, at})
		}
	}
	for _, g := range grades {
		if l, ok := LevelOf(levels, int(g)); ok {
			add(l.Name, l.From)
		} else {
			add("", int(g))
		}
	}
	for _, id := range hand {
		for _, l := range levels {
			if l.ID == id {
				add(l.Name, l.From)
			}
		}
	}
	sort.SliceStable(list, func(i, j int) bool { return list[i].at < list[j].at })
	out := make([]string, len(list))
	for i, e := range list {
		out[i] = e.name
	}
	return out
}

// LevelIDOf is the ID of the level of a grade, "" for a grade no level holds.
func LevelIDOf(levels []Level, grade int) string {
	l, _ := LevelOf(levels, grade)
	return l.ID
}
