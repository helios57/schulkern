package seed

// The year reports of the public demo school (feature learning, wishes #374 to #376, REQ-TECH-QA-012): a template for the Mittelstufe with the
// neutral texts Schulkern brings along, open for writing from the start, and the begun reports of a few children of both classes. All of
// it is written through the services, as the school admin and the coaches would enter it.

import (
	"context"
	"fmt"
	"log/slog"
	"slices"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/helios57/schulkern/backend/internal/core/authz"
	"github.com/helios57/schulkern/backend/internal/core/blob"
	"github.com/helios57/schulkern/backend/internal/core/people"
	"github.com/helios57/schulkern/backend/internal/core/session"
	"github.com/helios57/schulkern/backend/internal/domain/epochs/catalog"
	"github.com/helios57/schulkern/backend/internal/domain/epochs/evaluation"
	"github.com/helios57/schulkern/backend/internal/domain/epochs/reports"
	"github.com/helios57/schulkern/backend/internal/domain/learning/yearreport"
	commonv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/common/v1"
	learningv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/learning/v1"
	"github.com/helios57/schulkern/backend/internal/i18n"
)

// ReportLevel is the level of the demo's template, for both sites.
const ReportLevel = "Mittelstufe"

// RunningLevel is the level whose reports are one running text.
const RunningLevel = "Basisstufe"

// SubjectsLevel is the level whose reports have a field for each subject and the module overview as an enclosure, SubjectsTitle their title.
const (
	SubjectsLevel = "Oberstufe"
	SubjectsTitle = "Ausbildungsbericht"
)

// demoSuggestions are the text suggestions of the running text, one of them for one site only.
var demoSuggestions = []struct {
	title, text string
	oneSite     bool
}{
	{title: "Projektwoche Wasser", text: "Im Juni verbrachte {Vorname} eine Woche am und im Wasser. {sie/er} baute Staudämme und erforschte, was schwimmt und was sinkt."},
	{title: "Unser Garten", text: "{Vorname} half im Schulgarten mit: säen, giessen und am Schluss die eigenen Radieschen ernten."},
	{title: "Zirkuswoche", text: "In der Zirkuswoche stand {Vorname} mit der ganzen Gruppe in der Manege.", oneSite: true},
}

// reportSince is how many days before the reset the demo's reports opened, so every visitor can write in them at once.
const reportSince = 14

// reportSubject is the subject whose modules have a text of their own in the demo's reports; the others stand among the offerings.
const reportSubject = "Deutsch"

// reportWeeks is the text of the school for the special weeks.
const reportWeeks = "Im Juni verbrachte {Vorname} mit der ganzen Schule eine Projektwoche zum Thema Wasser."

// DemoReportChild is what the demo knows of a child for her report: "F" or "M", and how many years ago she came to the school in August
// (0: not entered, so the report shows what is missing).
type DemoReportChild struct {
	Name, Sex string
	Years     int
}

// DemoReportChildren are children of the Mittelstufe and one of each other level; the others lack their sex and first day, as after an import.
var DemoReportChildren = []DemoReportChild{
	{"Leo Keller", "M", 3}, {"Mael Wyss", "M", 0}, {"Anna Nussbaum", "F", 2}, {"Rafael Oberli", "M", 4}, {"Lea Pfister", "F", 2}, {"Samuel Rüegg", "M", 1},
	{"Emma Vogel", "F", 5}, {"Levin Kaufmann", "M", 0}, {"Ben Aeschlimann", "M", 2}, {"Norah Keller", "F", 2}, {"Julia Widmer", "F", 4}, {"Dario Zaugg", "M", 3},
}

// DemoReport is a begun report: the number of the chosen sentence by the name of its field, and texts written by hand.
type DemoReport struct {
	Child, By string // By is the last name of the teacher who writes
	Sentences map[string]int
	Texts     map[string]string
	// Extra is a field that stands only in this report, for the persona to see and to change.
	Extra string
	// WorkedIn: the first feedback beside her running text is ticked.
	WorkedIn bool
	// Finished on the day of the reset: its family reads it.
	Finished bool
}

// DemoReports are begun, so whoever tries the demo goes on writing; the one of Leo is finished, and his mother reads it.
var DemoReports = []DemoReport{
	{Child: "Leo Keller", By: "Meier", Sentences: map[string]int{"Interesse": 1, "Ziele": 2, "Verstehen": 1, "Üben": 2, "Planen": 1}, Finished: true,
		Texts: map[string]string{
			"Gruppencoaching":                   "Leo hörte den anderen gut zu und brachte im Gruppencoaching eigene Vorschläge ein.",
			"Beobachtungen aus dem Schulalltag": "In den Pausen spielte Leo gerne mit Kindern aus allen Klassen und half, wenn jemand etwas brauchte.",
			"Persönlicher Schlusssatz":          "Leo hat in diesem Jahr viele gute Ideen eingebracht. Wir freuen uns auf das nächste Schuljahr mit ihm.",
		}},
	{Child: "Mael Wyss", By: "Meier", Sentences: map[string]int{"Interesse": 1, "Ziele": 1},
		Texts: map[string]string{"Persönlicher Schlusssatz": "Mael ist gut in der Klasse angekommen."}},
	{Child: "Julia Widmer", By: "Ryser", Sentences: map[string]int{"Interesse": 2, "Ziele": 2, "Üben": 1}},
	{Child: "Norah Keller", By: "Meier", Extra: "Werkstatt Velo", Texts: map[string]string{
		"Das Schuljahr im Überblick": "Norah hat sich in diesem Jahr eigene Ziele gesetzt und ist drangeblieben. In der Gruppe übernahm sie gerne Verantwortung.",
	}},
	{Child: "Ben Aeschlimann", By: "Hofer", WorkedIn: true, Texts: map[string]string{
		"Fliesstext": "Ben kam jeden Morgen mit neuen Ideen in die Basisstufe. Er baute gern mit den anderen Kindern und erklärte ihnen geduldig, wie etwas geht.",
	}},
}

// writeDemoReports writes the template and the begun reports; accounts maps the personas to their accounts.
func writeDemoReports(ctx context.Context, tx pgx.Tx, blobs *blob.Store, now time.Time, accounts map[string]string) error {
	y := &year{ctx: ctx, tx: tx, now: now, log: slog.Default(), teachers: map[string]string{},
		admin: session.Principal{UserID: accounts[Karin.Persona], SessionID: "demo-seed", Roles: authz.RoleSchoolAdmin}}
	var err error
	if y.teachers, err = y.ids(`SELECT last_name, user_id::text FROM users WHERE roles & ` + fmt.Sprint(int32(authz.RoleTeacher)) + ` <> 0`); err != nil {
		return err
	}
	students, err := y.reportFacts()
	if err != nil {
		return err
	}
	// The offerings of the demo and what was written about them (feature epochs).
	hooks := &people.Hooks{}
	hooks.SetOfferingTexts(evaluation.OfferingTexts{Table: reports.Overview})
	deps := yearreport.Deps{Pool: tx, Clock: y.at(now), Log: y.log, Blobs: blobs, People: hooks}
	templates := yearreport.NewTemplates(deps)
	if err := y.reportTemplate(templates); err != nil {
		return fmt.Errorf("the template: %w", err)
	}
	if err := y.runningTemplate(templates); err != nil {
		return fmt.Errorf("the template of the running text: %w", err)
	}
	if err := y.subjectsTemplate(templates); err != nil {
		return fmt.Errorf("the template by subject: %w", err)
	}
	svc := yearreport.NewReports(deps)
	for _, r := range DemoReports {
		if err := y.report(svc, r, students[r.Child]); err != nil {
			return fmt.Errorf("the report of %s: %w", r.Child, err)
		}
		if r.Finished {
			if err := y.finishReport(svc, r, students[r.Child]); err != nil {
				return fmt.Errorf("finishing the report of %s: %w", r.Child, err)
			}
		}
	}
	if err := y.secondReading(templates, svc, students); err != nil {
		return fmt.Errorf("the second reading: %w", err)
	}
	if err := y.lastYearsTemplate(deps); err != nil {
		return fmt.Errorf("the template of last year: %w", err)
	}
	// The notices of the timeline: a demo begins with none waiting.
	if _, err := tx.Exec(ctx, `DELETE FROM background_jobs WHERE kind LIKE 'learning.%'`); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `DELETE FROM domain_events WHERE (type LIKE 'schulkern.learning.%' OR type LIKE 'schulkern.epochs.%') AND created_at = ANY($1::timestamptz[])`, y.instants); err != nil {
		return err
	}
	_, err = tx.Exec(ctx, `DELETE FROM processed_commands WHERE idempotency_key = ANY($1::uuid[])`, y.keys)
	return err
}

// demoStages are the days of the demo's stages, counted from the reset: the reports opened reportSince days ago, and the first stage ends soon.
var demoStages = [4]int{5, 19, 26, 33}

// DemoReaders are who reads whose reports of the Mittelstufe, in a ring, by last name.
var DemoReaders = [][2]string{{"Meier", "Lang"}, {"Ryser", "Meier"}, {"Lang", "Ryser"}}

// The reading of the demo: the persona Lukas Meier has Julia's report to read, and his own of Mael was read, with a note for him to decide about.
const (
	DemoBeingRead = "Julia Widmer"
	DemoRead      = "Mael Wyss"
	demoNote      = "Hier fehlt mir ein Beispiel: Was hat Mael in der Klasse gern gemacht?"
)

// secondReading sets the days of the stages and the readers, gives one report to its reader and has another one read. Nobody is told by the seed.
func (y *year) secondReading(templates *yearreport.Templates, svc *yearreport.Reports, students map[string]string) error {
	admin := y.as(y.admin)
	list, err := templates.ListYearReportTemplates(admin, &learningv1.ListYearReportTemplatesRequest{})
	if err != nil {
		return err
	}
	for _, row := range list.GetTemplates() {
		got, err := templates.GetYearReportTemplate(admin, &learningv1.GetYearReportTemplateRequest{TemplateId: row.GetTemplateId()})
		if err != nil {
			return err
		}
		if err := y.timeline(templates, got.GetTemplate()); err != nil {
			return err
		}
		if row.GetLevelName() != ReportLevel {
			continue
		}
		for _, r := range DemoReaders {
			seen := ""
			if now, err := templates.GetYearReportTemplate(admin, &learningv1.GetYearReportTemplateRequest{TemplateId: row.GetTemplateId()}); err != nil {
				return err
			} else if i := slices.IndexFunc(now.GetTemplate().GetPairs(), func(p *learningv1.YearReportPair) bool { return p.GetCoachUserId() == y.teachers[r[0]] }); i >= 0 {
				seen = now.GetTemplate().GetPairs()[i].GetReaderUserId()
			}
			if _, err := templates.SaveYearReportReader(admin, &learningv1.SaveYearReportReaderRequest{IdempotencyKey: y.key(), TemplateId: row.GetTemplateId(), CoachUserId: y.teachers[r[0]],
				ReaderUserId: y.teachers[r[1]], SeenUserId: seen}); err != nil {
				return fmt.Errorf("%s reads for %s: %w", r[1], r[0], err)
			}
		}
	}
	const give = `UPDATE year_reports SET state = 'READING', reader_user_id = $2::uuid WHERE student_id = $1::uuid`
	for child, reader := range map[string]string{DemoBeingRead: "Meier", DemoRead: "Lang"} {
		if _, err := y.tx.Exec(y.ctx, give, students[child], y.teachers[reader]); err != nil {
			return err
		}
	}
	petra := y.as(session.Principal{UserID: y.teachers["Lang"], SessionID: "demo-seed", Roles: authz.RoleTeacher})
	got, err := svc.GetYearReport(petra, &learningv1.GetYearReportRequest{StudentId: students[DemoRead]})
	if err != nil {
		return err
	}
	sections := got.GetReport().GetSections()
	if _, err := svc.SaveYearReportNote(petra, &learningv1.SaveYearReportNoteRequest{IdempotencyKey: y.key(), StudentId: students[DemoRead], AcademicYearId: got.GetReport().GetAcademicYearId(),
		SectionId: sections[len(sections)-1].GetSectionId(), Text: demoNote}); err != nil {
		return err
	}
	_, err = y.tx.Exec(y.ctx, `UPDATE year_reports SET state = 'READ', read_at = $2 WHERE student_id = $1::uuid`, students[DemoRead], y.now)
	return err
}

// timeline sets the days of the stages of a template, the month of its reports and who signs them: of the Mittelstufe the coach, of the Oberstufe the school leadership.
func (y *year) timeline(templates *yearreport.Templates, t *learningv1.YearReportTemplate) error {
	on := func(days int) *commonv1.LocalDate {
		d := catalog.Day(y.now).AddDate(0, 0, days)
		return &commonv1.LocalDate{Year: int32(d.Year()), Month: int32(d.Month()), Day: int32(d.Day())}
	}
	req := &learningv1.SaveYearReportTimelineRequest{IdempotencyKey: y.key(), TemplateId: t.GetTemplateId(), RowVersion: t.GetRowVersion(), OpensOn: t.GetOpensOn(), RemindDays: t.GetRemindDays(),
		Dated: &learningv1.YearReportDate{Day: on(demoStages[3]), MonthOnly: true}}
	for i, s := range t.GetStages() {
		// The running text goes without a second reading: the stages are the school's choice.
		s.Used = s.GetUsed() && (t.GetLevelName() != RunningLevel || s.GetStage() != learningv1.YearReportStage_YEAR_REPORT_STAGE_READING)
		s.DueOn = on(demoStages[i])
		req.Stages = append(req.Stages, s)
	}
	saved, err := templates.SaveYearReportTimeline(y.as(y.admin), req)
	if err != nil {
		return err
	}
	signer, line := learningv1.YearReportSigner_YEAR_REPORT_SIGNER_NOBODY, ""
	switch t.GetLevelName() {
	case ReportLevel:
		signer = learningv1.YearReportSigner_YEAR_REPORT_SIGNER_COACH
	case SubjectsLevel:
		signer, line = learningv1.YearReportSigner_YEAR_REPORT_SIGNER_LEADERSHIP, demoSignLine
	}
	_, err = templates.SaveYearReportTemplate(y.as(y.admin), &learningv1.SaveYearReportTemplateRequest{IdempotencyKey: y.key(), TemplateId: t.GetTemplateId(), RowVersion: saved.GetRowVersion(),
		Signer: &signer, SignLine: &line})
	return err
}

// demoSignLine is the line of the school above the signature of the leadership.
const demoSignLine = "für das Team der Spiel-Schule"

// lastYearsTemplate makes the school year before, with its classes and its template: what a school admin takes over for the next one.
func (y *year) lastYearsTemplate(deps yearreport.Deps) error {
	var first time.Time
	if err := y.tx.QueryRow(y.ctx, `SELECT lower(period) FROM academic_years ORDER BY period LIMIT 1`).Scan(&first); err != nil {
		return err
	}
	if _, err := y.tx.Exec(y.ctx, `INSERT INTO academic_years (name, period) VALUES ($1, daterange($2::date, $3::date))`, fmt.Sprintf("%d/%02d", first.Year()-1, first.Year()%100),
		first.AddDate(-1, 0, 0).Format(time.DateOnly), first.Format(time.DateOnly)); err != nil {
		return err
	}
	if err := y.lastYearsClasses(); err != nil {
		return err
	}
	// Its days are those of this year's template a year before, so a copy brings them back to where they stand now.
	now := y.now
	defer func() { y.now = now }()
	if y.now = now.AddDate(0, 0, -7*52); !y.now.Before(first) {
		y.now = first.AddDate(0, 0, -1)
	}
	deps.Clock = y.at(y.now)
	templates := yearreport.NewTemplates(deps)
	if err := y.reportTemplate(templates); err != nil {
		return err
	}
	admin := y.as(y.admin)
	list, err := templates.ListYearReportTemplates(admin, &learningv1.ListYearReportTemplatesRequest{})
	if err != nil {
		return err
	}
	i := slices.IndexFunc(list.GetTemplates(), func(t *learningv1.YearReportTemplateRow) bool { return t.GetYearName() == list.GetYearName() })
	got, err := templates.GetYearReportTemplate(admin, &learningv1.GetYearReportTemplateRequest{TemplateId: list.GetTemplates()[i].GetTemplateId()})
	if err != nil {
		return err
	}
	return y.timeline(templates, got.GetTemplate())
}

// reportFacts enters the sex and the first day of DemoReportChildren and returns every student by name.
func (y *year) reportFacts() (map[string]string, error) {
	students, err := y.ids(`SELECT first_name || ' ' || last_name, student_id::text FROM students`)
	if err != nil {
		return nil, err
	}
	for _, c := range DemoReportChildren {
		if _, err := y.tx.Exec(y.ctx, `UPDATE students SET sex = $2 WHERE student_id = $1::uuid`, students[c.Name], c.Sex); err != nil {
			return nil, err
		}
		if c.Years == 0 {
			continue
		}
		day := time.Date(catalog.Day(y.now).Year()-c.Years, time.August, 15, 0, 0, 0, 0, time.UTC)
		if _, err := people.FillReportFacts(y.ctx, y.tx, students[c.Name], people.ReportFacts{EnteredOn: day.Format(time.DateOnly)}, true); err != nil {
			return nil, err
		}
	}
	return students, nil
}

// openTemplate makes a template of a level that writers can open at once, and names the teachers who write in all of its reports.
func (y *year) openTemplate(svc *yearreport.Templates, level string, start learningv1.YearReportStart, team ...string) (*learningv1.YearReportTemplate, error) {
	admin := y.as(y.admin)
	list, err := svc.ListYearReportTemplates(admin, &learningv1.ListYearReportTemplatesRequest{})
	if err != nil {
		return nil, err
	}
	at := slices.IndexFunc(list.GetLevels(), func(l *learningv1.YearReportOption) bool { return l.GetName() == level })
	if at < 0 {
		return nil, fmt.Errorf("the level %s is missing", level)
	}
	made, err := svc.CreateYearReportTemplate(admin, &learningv1.CreateYearReportTemplateRequest{IdempotencyKey: y.key(), LevelId: list.GetLevels()[at].GetId(), Start: start,
		Language: string(i18n.DeCH)})
	if err != nil {
		return nil, err
	}
	// The day comes with the timetable of the reports (REQ-CUST-ACAD-076); the demo opens them at once.
	if _, err := y.tx.Exec(y.ctx, `UPDATE year_report_templates SET opens_on = $2::date WHERE template_id = $1::uuid`,
		made.GetTemplateId(), catalog.Day(y.now).AddDate(0, 0, -reportSince).Format(time.DateOnly)); err != nil {
		return nil, err
	}
	ids := []string{}
	for _, name := range team {
		ids = append(ids, y.teachers[name])
	}
	if _, err := svc.SaveYearReportTeam(admin, &learningv1.SaveYearReportTeamRequest{IdempotencyKey: y.key(), TemplateId: made.GetTemplateId(), RowVersion: 1, Teachers: true,
		UserIds: ids}); err != nil {
		return nil, err
	}
	got, err := svc.GetYearReportTemplate(admin, &learningv1.GetYearReportTemplateRequest{TemplateId: made.GetTemplateId()})
	return got.GetTemplate(), err
}

// reportTemplate writes the template of the sentence lists: its texts and the block of a subject.
func (y *year) reportTemplate(svc *yearreport.Templates) error {
	t, err := y.openTemplate(svc, ReportLevel, learningv1.YearReportStart_YEAR_REPORT_START_SENTENCES, "Meier", "Ammann", "Lang", "Ryser")
	if err != nil {
		return err
	}
	if err := y.reportModules(svc, t); err != nil {
		return err
	}
	for _, s := range t.GetSections() {
		for _, b := range s.GetBlocks() {
			if b.GetKind() != learningv1.YearReportBlockKind_YEAR_REPORT_BLOCK_KIND_STANDARD_TEXT || b.GetText() != "" {
				continue
			}
			text := reportWeeks
			if _, err := svc.SaveYearReportBlock(y.as(y.admin), &learningv1.SaveYearReportBlockRequest{IdempotencyKey: y.key(), BlockId: b.GetBlockId(), RowVersion: b.GetRowVersion(), Text: &text}); err != nil {
				return err
			}
		}
	}
	return nil
}

// subjectsTemplate writes the template by subject of the coachees of the persona Lukas Meier.
func (y *year) subjectsTemplate(svc *yearreport.Templates) error {
	t, err := y.openTemplate(svc, SubjectsLevel, learningv1.YearReportStart_YEAR_REPORT_START_SUBJECTS, "Meier", "Lang", "Hunziker")
	if err != nil {
		return err
	}
	title, whole := SubjectsTitle, true // its reports enclose the whole yearly evaluation, those of the other templates the table alone
	_, err = svc.SaveYearReportTemplate(y.as(y.admin), &learningv1.SaveYearReportTemplateRequest{IdempotencyKey: y.key(), TemplateId: t.GetTemplateId(), RowVersion: t.GetRowVersion(), Title: &title,
		EnclosesOverview: &whole, EnclosesYear: &whole})
	return err
}

// runningTemplate writes the template with one running text and the text suggestions of the school. Its team has the persona Lukas Meier, so whoever
// tries the demo as a teacher can write such a report too.
func (y *year) runningTemplate(svc *yearreport.Templates) error {
	t, err := y.openTemplate(svc, RunningLevel, learningv1.YearReportStart_YEAR_REPORT_START_RUNNING_TEXT, "Meier", "Hofer", "Ammann")
	if err != nil {
		return err
	}
	for i, x := range demoSuggestions {
		site := ""
		if n := len(t.GetSites()); x.oneSite && n > 0 {
			site = t.GetSites()[(i+n-1)%n].GetId()
		}
		if _, err := svc.SaveYearReportTextSuggestion(y.as(y.admin), &learningv1.SaveYearReportTextSuggestionRequest{IdempotencyKey: y.key(), TemplateId: t.GetTemplateId(), Title: x.title,
			SiteId: site, Text: x.text}); err != nil {
			return err
		}
	}
	return nil
}

// reportModules adds the block of a subject, and lets the sentence about modules of another level be suggested.
func (y *year) reportModules(svc *yearreport.Templates, t *learningv1.YearReportTemplate) error {
	admin := y.as(y.admin)
	subject := slices.IndexFunc(t.GetSubjects(), func(s *learningv1.YearReportOption) bool { return s.GetName() == reportSubject })
	if subject < 0 {
		return fmt.Errorf("the subject %s is missing", reportSubject)
	}
	for _, s := range t.GetSections() {
		for i, b := range s.GetBlocks() {
			if b.GetName() == "Gruppencoaching" && i == 0 {
				name := reportSubject
				if _, err := svc.SaveYearReportBlock(admin, &learningv1.SaveYearReportBlockRequest{IdempotencyKey: y.key(), SectionId: s.GetSectionId(),
					Kind: learningv1.YearReportBlockKind_YEAR_REPORT_BLOCK_KIND_MODULES, Name: &name,
					ModuleSettings: &learningv1.YearReportModuleSettings{Modules: learningv1.YearReportModules_YEAR_REPORT_MODULES_SUBJECT, SubjectId: t.GetSubjects()[subject].GetId(),
						OpeningOne: "{Vorname} war {Dauer} im Modul {Module}.", OpeningMany: "{Vorname} war in diesen Modulen: {Module}."}}); err != nil {
					return err
				}
			}
			if b.GetName() != "Planen" {
				continue
			}
			x, yes := b.GetSentences()[2], true
			if _, err := svc.SaveYearReportSentence(admin, &learningv1.SaveYearReportSentenceRequest{IdempotencyKey: y.key(), SentenceId: x.GetSentenceId(), RowVersion: x.GetRowVersion(),
				Text: x.GetText(), SuggestOtherLevel: &yes}); err != nil {
				return err
			}
		}
	}
	return nil
}

// finishReport finishes a report as its coach. Its family has been told and reads it; nothing of that is left in the lists of
// notices and jobs, which begin empty.
func (y *year) finishReport(svc *yearreport.Reports, r DemoReport, studentID string) error {
	ctx := y.as(session.Principal{UserID: y.teachers[r.By], SessionID: "demo-seed", Roles: authz.RoleTeacher})
	seen, err := svc.PreviewYearReport(ctx, &learningv1.PreviewYearReportRequest{StudentId: studentID})
	if err != nil {
		return err
	}
	// Read first on a day ahead: so nobody is told by the seed.
	tomorrow := catalog.Day(y.now).AddDate(0, 0, 1)
	ahead := tomorrow.Format(time.DateOnly)
	if _, err := y.tx.Exec(y.ctx, `UPDATE year_report_templates SET visible_from = $1::date`, ahead); err != nil {
		return err
	}
	if _, err := svc.FinishYearReport(ctx, &learningv1.FinishYearReportRequest{IdempotencyKey: y.key(), StudentId: studentID, ContentSha256: seen.GetContentSha256(),
		VisibleFrom: &commonv1.LocalDate{Year: int32(tomorrow.Year()), Month: int32(tomorrow.Month()), Day: int32(tomorrow.Day())}}); err != nil {
		return err
	}
	for sql, arg := range map[string]any{
		`UPDATE year_report_versions SET visible_from = $1::date, told_at = $1::date WHERE told_at IS NULL`: catalog.Day(y.now).Format(time.DateOnly),
		`UPDATE year_report_templates SET visible_from = NULL WHERE visible_from = $1::date`:                ahead,
		`DELETE FROM background_jobs WHERE kind = $1`:                                                       yearreport.JobVisible,
	} {
		if _, err := y.tx.Exec(y.ctx, sql, arg); err != nil {
			return err
		}
	}
	return nil
}

// clearReports deletes the reports, the prints and the templates of a demo, and notes their files as unused.
func clearReports(ctx context.Context, tx pgx.Tx, now time.Time) error {
	rows, err := tx.Query(ctx, `
		SELECT pdf_sha256 FROM year_report_versions UNION SELECT logo_sha256 FROM year_report_versions WHERE logo_sha256 IS NOT NULL
		UNION SELECT pdf_sha256 FROM year_report_prints WHERE pdf_sha256 IS NOT NULL`)
	if err != nil {
		return err
	}
	files, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		return err
	}
	if err := blob.MarkUnused(ctx, tx, now, files); err != nil {
		return err
	}
	// Finished reports are never deleted but by what says so first (migration 0278).
	if _, err := tx.Exec(ctx, `SELECT set_config('schulkern.retention', 'on', true)`); err != nil {
		return err
	}
	for _, table := range []string{"year_report_prints", "year_reports"} {
		if _, err := tx.Exec(ctx, `DELETE FROM `+table); err != nil {
			return err
		}
	}
	return nil
}

// report writes in the report of a child as the teacher of the entry.
func (y *year) report(svc *yearreport.Reports, r DemoReport, studentID string) error {
	ctx := y.as(session.Principal{UserID: y.teachers[r.By], SessionID: "demo-seed", Roles: authz.RoleTeacher})
	got, err := svc.GetYearReport(ctx, &learningv1.GetYearReportRequest{StudentId: studentID})
	if err != nil {
		return err
	}
	// more are the drafts from the epochs that the finished report takes as they are, and the offerings nobody wrote about.
	wrote, more := 0, 0
	for _, s := range got.GetReport().GetSections() {
		for _, f := range s.GetFields() {
			req := &learningv1.SaveYearReportFieldRequest{IdempotencyKey: y.key(), StudentId: studentID, AcademicYearId: got.GetReport().GetAcademicYearId(),
				Key: f.GetKey(), RowVersion: f.GetRowVersion()}
			if n := r.Sentences[f.GetName()]; n > 0 && n <= len(f.GetChoices()) {
				req.Change = &learningv1.SaveYearReportFieldRequest_SentenceId{SentenceId: f.GetChoices()[n-1].GetSentenceId()}
			} else if text := r.Texts[f.GetName()]; text != "" {
				req.Change = &learningv1.SaveYearReportFieldRequest_Text{Text: text}
			} else if r.Finished && f.GetState() == learningv1.YearReportFieldState_YEAR_REPORT_FIELD_STATE_DRAFT {
				req.Change, more = &learningv1.SaveYearReportFieldRequest_Text{Text: spoken(f)}, more+1
			} else if r.Finished && f.GetState() == learningv1.YearReportFieldState_YEAR_REPORT_FIELD_STATE_OPEN {
				req.Change, more = &learningv1.SaveYearReportFieldRequest_Omit{Omit: true}, more+1
			} else {
				continue
			}
			if _, err := svc.SaveYearReportField(ctx, req); err != nil {
				return fmt.Errorf("%s: %w", f.GetName(), err)
			}
			wrote++
		}
	}
	if r.Extra != "" {
		sections := got.GetReport().GetSections()
		if _, err := svc.SaveYearReportExtraField(ctx, &learningv1.SaveYearReportExtraFieldRequest{IdempotencyKey: y.key(), StudentId: studentID, AcademicYearId: got.GetReport().GetAcademicYearId(),
			SectionId: sections[len(sections)-1].GetSectionId(), Title: r.Extra, ResponsibleUserId: y.teachers[r.By]}); err != nil {
			return err
		}
	}
	if r.WorkedIn {
		if err := y.workedIn(ctx, svc, got.GetReport()); err != nil {
			return err
		}
	}
	if want := len(r.Sentences) + len(r.Texts) + more; wrote != want {
		return fmt.Errorf("%d of %d fields written", wrote, want)
	}
	return nil
}

// workedIn ticks the first feedback beside a running text; in the first epoch there is none yet.
func (y *year) workedIn(ctx context.Context, svc *yearreport.Reports, r *learningv1.YearReport) error {
	for _, s := range r.GetSections() {
		for _, f := range s.GetFields() {
			for _, x := range f.GetFeedback() {
				if x.GetPersonal() == "" {
					continue
				}
				_, err := svc.MarkYearReportFeedback(ctx, &learningv1.MarkYearReportFeedbackRequest{IdempotencyKey: y.key(), StudentId: r.GetStudentId(), AcademicYearId: r.GetAcademicYearId(),
					ModuleId: x.GetModuleId(), Mark: learningv1.YearReportFeedbackMark_YEAR_REPORT_FEEDBACK_MARK_WORKED_IN})
				return err
			}
		}
	}
	return nil
}

// spoken is the text of a field.
func spoken(f *learningv1.YearReportField) string {
	var b strings.Builder
	for _, s := range f.GetSpans() {
		b.WriteString(s.GetText())
	}
	return b.String()
}
