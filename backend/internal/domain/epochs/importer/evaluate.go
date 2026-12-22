package importer

import (
	"context"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/helios57/schulkern/backend/internal/core/adapters"
	"github.com/helios57/schulkern/backend/internal/core/authz"
	"github.com/helios57/schulkern/backend/internal/domain/epochs/catalog"
	"github.com/helios57/schulkern/backend/internal/domain/epochs/modules"
	"github.com/helios57/schulkern/backend/internal/domain/epochs/offerings"
	epochsv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/epochs/v1"
)

// issue is a problem or a skipped row by file, line and column.
type issue struct {
	file, column, code, externalID, detail string
	line                                   int
}

type teacher struct {
	id     string
	locked bool
}

type knownModule struct {
	id, kind    string
	archived    bool
	ownerLocked bool // the stored owner of a module of an earlier import has a locked account
}

// world is what the files are compared with: the school's settings and the catalog as it is now.
type world struct {
	subjects, rooms, grids map[string]string // lower-cased name -> ID
	defaultGrid            string
	teachers               map[string]teacher // external ID -> teacher
	epochs                 map[int]string     // number in the school year of today -> ID
	// windows holds the module windows: grid -> weekday -> position.
	windows   map[string]map[int]map[int]bool
	modules   map[string]knownModule // external ID -> module of the catalog
	offerings map[string]bool        // external IDs of the catalog's offerings
}

type reader interface {
	catalog.DB
}

// loadWorld reads the settings and the imported rows; the year is the school year that holds today, else the next one.
func loadWorld(ctx context.Context, db reader, year catalog.Year, hasYear bool) (*world, error) {
	w := &world{subjects: map[string]string{}, rooms: map[string]string{}, grids: map[string]string{}, teachers: map[string]teacher{},
		epochs: map[int]string{}, windows: map[string]map[int]map[int]bool{}, modules: map[string]knownModule{}, offerings: map[string]bool{}}
	pairs := func(sql string, into map[string]string, args ...any) error {
		rows, err := db.Query(ctx, sql, args...)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var k, v string
			if err := rows.Scan(&k, &v); err != nil {
				return err
			}
			into[k] = v
		}
		return rows.Err()
	}
	if err := pairs(`SELECT lower(name), subject_id::text FROM subjects`, w.subjects); err != nil {
		return nil, err
	}
	if err := pairs(`SELECT lower(name), room_id::text FROM rooms`, w.rooms); err != nil {
		return nil, err
	}
	if err := pairs(`SELECT lower(name), time_grid_id::text FROM time_grids`, w.grids); err != nil {
		return nil, err
	}
	if err := db.QueryRow(ctx, `SELECT time_grid_id::text FROM time_grids WHERE is_default`).Scan(&w.defaultGrid); err != nil {
		return nil, err
	}
	rows, err := db.Query(ctx, `
		SELECT external_id, user_id::text, status = 'LOCKED' FROM users
		WHERE external_id IS NOT NULL AND roles & $1 <> 0 ORDER BY (external_source = 'roster') DESC, user_id DESC`, int32(authz.RoleTeacher))
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		var ext string
		var t teacher
		if err := rows.Scan(&ext, &t.id, &t.locked); err != nil {
			rows.Close()
			return nil, err
		}
		// The roster account comes first in the order: a later account with the same external ID never replaces it.
		if _, ok := w.teachers[ext]; !ok {
			w.teachers[ext] = t
		}
	}
	rows.Close()
	if rows.Err() != nil {
		return nil, rows.Err()
	}
	if hasYear {
		rows, err = db.Query(ctx, `SELECT number, epoch_id::text FROM epochs WHERE academic_year_id = $1::uuid`, year.ID)
		if err != nil {
			return nil, err
		}
		for rows.Next() {
			var n int
			var id string
			if err := rows.Scan(&n, &id); err != nil {
				rows.Close()
				return nil, err
			}
			w.epochs[n] = id
		}
		rows.Close()
		if rows.Err() != nil {
			return nil, rows.Err()
		}
	}
	rows, err = db.Query(ctx, `SELECT grid_id::text, weekday, position FROM time_windows WHERE kind = 'MODULE'`)
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		var g string
		var d, p int
		if err := rows.Scan(&g, &d, &p); err != nil {
			rows.Close()
			return nil, err
		}
		if w.windows[g] == nil {
			w.windows[g] = map[int]map[int]bool{}
		}
		if w.windows[g][d] == nil {
			w.windows[g][d] = map[int]bool{}
		}
		w.windows[g][d][p] = true
	}
	rows.Close()
	if rows.Err() != nil {
		return nil, rows.Err()
	}
	rows, err = db.Query(ctx, `
		SELECT m.external_id, m.module_id::text, m.kind, m.archived_at IS NOT NULL, coalesce(u.status = 'LOCKED', false)
		FROM modules m LEFT JOIN users u ON u.user_id = m.owner_user_id WHERE m.external_source = $1`, Source)
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		var ext string
		var m knownModule
		if err := rows.Scan(&ext, &m.id, &m.kind, &m.archived, &m.ownerLocked); err != nil {
			rows.Close()
			return nil, err
		}
		w.modules[ext] = m
	}
	rows.Close()
	if rows.Err() != nil {
		return nil, rows.Err()
	}
	rows, err = db.Query(ctx, `SELECT external_id FROM module_offerings WHERE external_source = $1`, Source)
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		var ext string
		if err := rows.Scan(&ext); err != nil {
			rows.Close()
			return nil, err
		}
		w.offerings[ext] = true
	}
	rows.Close()
	return w, rows.Err()
}

// moduleRow is a module the commit creates; owner is "" for the importing school admin.
type moduleRow struct {
	line  int
	ext   string
	f     modules.Fields
	owner string
}

// offeringRow is an offering the commit creates as a draft; lead is "" for the module's owner.
type offeringRow struct {
	line         int
	ext, module  string
	lead, second string
	named        []string
	epochNo      int
	f            *epochsv1.OfferingFields
}

// plan is what the files make of the catalog: the report, every problem and the rows the commit writes.
type plan struct {
	run       *epochsv1.CatalogImportRun
	issues    []issue
	modules   []moduleRow
	offerings []offeringRow
	// epochOfFirst is the epoch of the first new offering.
	epochOfFirst string
	epochNumber  int
	// fatal is set when a file could not be read at all: nothing can be committed.
	fatal bool
}

// fileProblems turns the problems of a file that could not be read into issues.
func fileProblems(t adapters.Table) []issue {
	out := make([]issue, 0, len(t.Problems))
	for _, p := range t.Problems {
		out = append(out, issue{file: p.File, line: p.Line, column: p.Column, code: p.Code, externalID: p.ExternalID})
	}
	return out
}

// evaluate compares the files with the world. A file that is not given (nil) is left out; the dry run and the commit
// run exactly this code, so the report of the dry run is what the commit writes.
func evaluate(w *world, modulesCSV, offeringsCSV []byte) *plan {
	p := &plan{run: &epochsv1.CatalogImportRun{Committable: true}}
	if len(modulesCSV) == 0 && len(offeringsCSV) == 0 {
		p.run.Committable = false
		return p
	}
	fileModules := map[string]knownModule{} // ids of the modules this run creates, by external ID (id "" until written)
	if len(modulesCSV) > 0 {
		t := adapters.ReadTable(FileModules, modulesCSV, ModuleColumns, moduleOptional)
		p.run.IgnoredColumns = append(p.run.IgnoredColumns, t.Ignored...)
		p.run.Modules = p.modulesOf(w, t, fileModules)
	}
	if len(offeringsCSV) > 0 {
		t := adapters.ReadTable(FileOfferings, offeringsCSV, OfferingColumns, offeringOptional)
		p.run.IgnoredColumns = append(p.run.IgnoredColumns, t.Ignored...)
		p.run.Offerings = p.offeringsOf(w, t, fileModules)
	}
	p.run.Committable = !p.fatal
	return p
}

func (p *plan) add(file string, line int, ext, column, code, value string) {
	p.issues = append(p.issues, issue{file: file, line: line, column: column, code: code, externalID: ext, detail: detail(value)})
}

// modulesOf checks modules.csv row by row.
func (p *plan) modulesOf(w *world, t adapters.Table, created map[string]knownModule) *epochsv1.CatalogImportCounts {
	c := &epochsv1.CatalogImportCounts{Rows: int32(t.Count)}
	p.issues = append(p.issues, fileProblems(t)...)
	if t.Fatal {
		p.fatal = true
		return c
	}
	// A row with the wrong number of fields is an error row of its own (the table already named it).
	c.Errors += int32(t.Count - len(t.Rows))
	seen := map[string]bool{}
	for _, r := range t.Rows {
		ext := r.Get("external_id")
		switch {
		case ext == "":
			p.add(FileModules, r.Line, "", "external_id", codeIDMissing, "")
			c.Errors++
			continue
		case seen[ext]:
			p.add(FileModules, r.Line, ext, "external_id", codeIDDuplicate, ext)
			c.Errors++
			continue
		}
		seen[ext] = true
		if _, ok := w.modules[ext]; ok {
			p.add(FileModules, r.Line, ext, "", codeExists, "")
			c.Existing++
			continue
		}
		row, probs := p.moduleRow(w, r, ext)
		if len(probs) > 0 {
			p.issues = append(p.issues, probs...)
			c.Errors++
			continue
		}
		created[ext] = knownModule{kind: modules.Kinds[row.f.Kind]}
		p.modules = append(p.modules, row)
		c.Created++
	}
	return c
}

func tooLong(v string, max int) bool { return utf8.RuneCountInString(v) > max }

func (p *plan) moduleRow(w *world, r adapters.Row, ext string) (moduleRow, []issue) {
	var probs []issue
	bad := func(column, code, value string) {
		probs = append(probs, issue{file: FileModules, line: r.Line, column: column, code: code, externalID: ext, detail: detail(value)})
	}
	row := moduleRow{line: r.Line, ext: ext}
	f := &row.f
	f.Title, f.Description = r.Get("title"), r.Get("description")
	f.CompletionCriteria, f.AdditionalInfo = r.Get("completion_criteria"), r.Get("additional_info")
	switch {
	case f.Title == "":
		bad("title", codeValueMissing, "")
	case tooLong(f.Title, modules.MaxTitle):
		bad("title", codeValueTooLong, f.Title)
	}
	switch {
	case f.Description == "":
		bad("description", codeValueMissing, "")
	case tooLong(f.Description, modules.MaxDescription):
		bad("description", codeValueTooLong, "")
	}
	if tooLong(f.CompletionCriteria, modules.MaxText) {
		bad("completion_criteria", codeValueTooLong, "")
	}
	if tooLong(f.AdditionalInfo, modules.MaxText) {
		bad("additional_info", codeValueTooLong, "")
	}
	f.LearningGoals = goals(r.Get("learning_goals"))
	over := len(f.LearningGoals) > modules.MaxGoals
	for _, g := range f.LearningGoals {
		over = over || tooLong(g, modules.MaxGoal)
	}
	if over {
		bad("learning_goals", codeValueTooLong, "")
	}
	if s := r.Get("subject"); s != "" {
		id, ok := w.subjects[strings.ToLower(s)]
		if !ok {
			bad("subject", codeSubjectUnknown, s)
		}
		f.SubjectID = id
	}
	kind := r.Get("kind")
	for k, stored := range modules.Kinds {
		if stored == strings.ToUpper(kind) {
			f.Kind = k
		}
	}
	hours := r.Get("weekly_hours")
	switch {
	case f.Kind == epochsv1.ModuleKind_MODULE_KIND_UNSPECIFIED:
		bad("kind", codeKindInvalid, kind)
	case modules.NoHours(f.Kind):
		if hours != "" && hours != "0" {
			bad("weekly_hours", codeHoursInvalid, hours)
		}
	default:
		n, ok := tenths(hours)
		if !ok {
			bad("weekly_hours", codeHoursInvalid, hours)
		}
		f.Workload = n
	}
	if o := r.Get("owner_external_id"); o != "" {
		t, ok := w.teachers[o]
		if !ok {
			bad("owner_external_id", codeOwnerUnknown, o)
		} else if t.locked {
			bad("owner_external_id", codeOwnerLocked, o)
		}
		row.owner = t.id
	}
	return row, probs
}

// offeringsOf checks offerings.csv row by row; created are the modules of this run.
func (p *plan) offeringsOf(w *world, t adapters.Table, created map[string]knownModule) *epochsv1.CatalogImportCounts {
	c := &epochsv1.CatalogImportCounts{Rows: int32(t.Count)}
	p.issues = append(p.issues, fileProblems(t)...)
	if t.Fatal {
		p.fatal = true
		return c
	}
	c.Errors += int32(t.Count - len(t.Rows))
	seen := map[string]bool{}
	for _, r := range t.Rows {
		ext := r.Get("external_id")
		switch {
		case ext == "":
			p.add(FileOfferings, r.Line, "", "external_id", codeIDMissing, "")
			c.Errors++
			continue
		case seen[ext]:
			p.add(FileOfferings, r.Line, ext, "external_id", codeIDDuplicate, ext)
			c.Errors++
			continue
		}
		seen[ext] = true
		if w.offerings[ext] {
			p.add(FileOfferings, r.Line, ext, "", codeExists, "")
			c.Existing++
			continue
		}
		row, probs := p.offeringRow(w, r, ext, created)
		if len(probs) > 0 {
			p.issues = append(p.issues, probs...)
			c.Errors++
			continue
		}
		// One import is one epoch: the notices and the report name it.
		if len(p.offerings) > 0 && row.f.EpochId != p.epochOfFirst {
			p.add(FileOfferings, r.Line, ext, "epoch", codeEpochMixed, "Epoche "+strconv.Itoa(row.epochNo))
			c.Errors++
			continue
		}
		if len(p.offerings) == 0 {
			p.epochOfFirst, p.epochNumber = row.f.EpochId, row.epochNo
		}
		p.offerings = append(p.offerings, row)
		c.Created++
	}
	return c
}

func (p *plan) offeringRow(w *world, r adapters.Row, ext string, created map[string]knownModule) (offeringRow, []issue) {
	var probs []issue
	bad := func(column, code, value string) {
		probs = append(probs, issue{file: FileOfferings, line: r.Line, column: column, code: code, externalID: ext, detail: detail(value)})
	}
	f := &epochsv1.OfferingFields{GroupLabel: r.Get("group"), Topic: r.Get("topic")}
	row := offeringRow{line: r.Line, ext: ext, f: f}

	// The module: one of this run or one the catalog holds from an earlier import.
	row.module = r.Get("module_external_id")
	var module knownModule
	if m, ok := created[row.module]; ok {
		module = m
	} else if m, ok := w.modules[row.module]; ok && row.module != "" {
		module = m
		if m.archived {
			bad("module_external_id", codeModuleArchived, row.module)
		}
	} else {
		bad("module_external_id", codeModuleUnknown, row.module)
	}

	if e := r.Get("epoch"); e != "" {
		n, ok := number(e, 1, 20)
		id := w.epochs[n]
		if !ok || id == "" {
			bad("epoch", codeEpochUnknown, "Epoche "+e)
		}
		f.EpochId, row.epochNo = id, n
	} else {
		bad("epoch", codeValueMissing, "")
	}
	if tooLong(f.GroupLabel, offerings.MaxGroup) {
		bad("group", codeValueTooLong, f.GroupLabel)
	}
	if tooLong(f.Topic, offerings.MaxTopic) {
		bad("topic", codeValueTooLong, f.Topic)
	}

	grid := w.defaultGrid
	if g := r.Get("time_grid"); g != "" {
		id, ok := w.grids[strings.ToLower(g)]
		if !ok {
			bad("time_grid", codeGridUnknown, g)
		}
		grid = id
	}
	f.GridId = grid

	p.timeOf(w, r, grid, f, bad)
	if f.NoFixedTime && module.kind == modules.Kinds[epochsv1.ModuleKind_MODULE_KIND_OFFER] {
		// An *Angebot* always has a fixed time (REQ-CUST-ACAD-007).
		bad("weekday", codeOfferNeedsTime, "")
	}

	if rm := r.Get("room"); rm != "" {
		id, ok := w.rooms[strings.ToLower(rm)]
		if !ok {
			bad("room", codeRoomUnknown, rm)
		}
		f.RoomId = id
	}

	if list := r.Get("teacher_external_ids"); list != "" {
		var ids []string
		for _, id := range strings.Split(list, "|") {
			if id = strings.TrimSpace(id); id != "" {
				ids = append(ids, id)
			}
		}
		if len(ids) > 2 {
			bad("teacher_external_ids", codeTeacherCount, list)
		}
		for i, id := range ids {
			t, ok := w.teachers[id]
			switch {
			case !ok:
				bad("teacher_external_ids", codeTeacherUnknown, id)
			case t.locked:
				bad("teacher_external_ids", codeTeacherLocked, id)
			case i == 0:
				row.lead = t.id
			case i == 1 && t.id != row.lead:
				row.second = t.id
			}
			if ok {
				row.named = append(row.named, t.id)
			}
		}
	}

	// No teacher named: the module's owner teaches the draft, so her locked account is a row problem as well.
	if row.lead == "" && module.ownerLocked {
		bad("module_external_id", codeOwnerLocked, row.module)
	}

	if v := r.Get("workload_ws"); v != "" {
		n, ok := tenths(v)
		if !ok || modules.NoHours(modules.KindOf(module.kind)) {
			bad("workload_ws", codeHoursInvalid, v)
		}
		f.WorkloadTenths = int32(n)
	}
	num := func(column string, lo, hi int) int {
		v := r.Get(column)
		if v == "" {
			return 0
		}
		n, ok := number(v, lo, hi)
		if !ok {
			bad(column, codeNumberInvalid, v)
		}
		return n
	}
	f.PassPercent = int32(num("pass_mark", 0, 100))
	f.MinParticipants = int32(num("min", 1, offerings.MaxParticipants))
	f.MaxParticipants = int32(num("max", 1, offerings.MaxParticipants))
	if f.MaxParticipants > 0 && f.MinParticipants > f.MaxParticipants {
		bad("min", codeNumberInvalid, r.Get("min"))
	}
	return row, probs
}

// timeOf reads the weekday and the windows, or the own time, or none; a row gives windows or an own time, never both.
func (p *plan) timeOf(w *world, r adapters.Row, grid string, f *epochsv1.OfferingFields, bad func(column, code, value string)) {
	day, first, last := r.Get("weekday"), r.Get("first_window"), r.Get("last_window")
	start, end := r.Get("own_start"), r.Get("own_end")
	hasWindows, hasOwn := first != "" || last != "", start != "" || end != ""
	weekday := weekdays[strings.ToLower(day)]
	switch {
	case hasWindows && hasOwn:
		bad("first_window", codeTimeBoth, day+" "+first+"–"+last+" / "+start+"–"+end)
	case hasOwn:
		switch {
		case weekday == 0:
			bad("weekday", codeWeekdayInvalid, day)
		case !hhmm.MatchString(start) || !hhmm.MatchString(end) || start >= end:
			bad("own_start", codeTimeInvalid, start+"–"+end)
		default:
			f.Weekday, f.OwnStart, f.OwnEnd = int32(weekday), start, end
		}
	case hasWindows:
		if weekday == 0 {
			bad("weekday", codeWeekdayInvalid, day)
			return
		}
		a, okA := number(first, 1, 20)
		b, okB := a, true
		if last != "" {
			b, okB = number(last, 1, 20)
		}
		if first == "" {
			okA = false
		}
		if !okA || !okB || b < a || b > a+1 {
			bad("first_window", codeWindowUnknown, weekdayName[weekday]+" "+first)
			return
		}
		for pos := a; pos <= b; pos++ {
			if !w.windows[grid][weekday][pos] {
				column, v := "first_window", first
				if pos != a {
					column, v = "last_window", last
				}
				bad(column, codeWindowUnknown, weekdayName[weekday]+" "+v)
				return
			}
		}
		f.Weekday, f.FirstWindow, f.LastWindow = int32(weekday), int32(a), int32(b)
	default:
		if day != "" {
			bad("weekday", codeTimeInvalid, day)
			return
		}
		f.NoFixedTime = true
	}
}
