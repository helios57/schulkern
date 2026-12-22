package plans_test

import (
	"context"
	"log/slog"
	"strings"
	"testing"
	"time"

	"google.golang.org/grpc/codes"
	"google.golang.org/protobuf/proto"

	"github.com/helios57/schulkern/backend/internal/core/authz"
	"github.com/helios57/schulkern/backend/internal/domain/epochs/catalog"
	"github.com/helios57/schulkern/backend/internal/domain/epochs/kinds"
	"github.com/helios57/schulkern/backend/internal/domain/epochs/plans"
	commonv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/common/v1"
	epochsv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/epochs/v1"
)

// The student's own text in her study time (issue #426; REQ-CUST-ACAD-086; UJ-02.S104 to S106, E104): Nora, coached by Lukas Meier, with
// *Lernzeit* of one teacher and a module without a text field.

type textSite struct {
	*coachSite
	texts               *plans.PlanTextService
	study, other        string // the enrolments
	studyOffer, epoch   string
	teacher             context.Context
	week1, week2, week3 *commonv1.LocalDate
}

func newTextSite(t *testing.T) *textSite {
	t.Helper()
	c := newCoachSite(t)
	w := &textSite{coachSite: c, texts: plans.NewPlanTextService(c.site.svc)}
	w.epoch = c.id(`SELECT epoch_id::text FROM epochs WHERE number = 2`)
	c.exec(`UPDATE modules SET kind = 'STUDY_TIME', workload_ws = NULL WHERE title = 'Holzwerkstatt III'`)
	w.studyOffer = c.offer("Holzwerkstatt III", 4, 1, 1, 0, true)
	w.study = w.enrolled(w.studyOffer)
	w.other = w.enrolled(c.offer("Zeichnen", 4, 2, 2, 0, true))
	c.exec(`UPDATE module_offering_teachers SET user_id = (SELECT user_id FROM users WHERE first_name = 'Simon' AND last_name = 'Hunziker') WHERE offering_id = $1::uuid`, w.studyOffer)
	w.teacher = c.as(c.id(`SELECT user_id::text FROM module_offering_teachers WHERE offering_id = $1::uuid`, w.studyOffer))
	w.week1, w.week2, w.week3 = cday(2026, 10, 26), cday(2026, 11, 2), cday(2026, 11, 9)
	return w
}

func (w *textSite) enrolled(offering string) string {
	w.t.Helper()
	got, err := w.site.enrol(w.noraCtx, offering, "")
	if err != nil {
		w.t.Fatal(err)
	}
	return got.Enrolment.Id
}

func (w *textSite) save(ctx context.Context, enrolment, text string, week *commonv1.LocalDate) (*epochsv1.PlanText, error) {
	got, err := w.texts.SavePlanText(ctx, &epochsv1.SavePlanTextRequest{IdempotencyKey: key(), StudentId: w.nora, EnrolmentId: enrolment, Text: text, Week: week})
	return got.GetText(), err
}

func (w *textSite) list(ctx context.Context) *epochsv1.ListPlanTextsResponse {
	w.t.Helper()
	got, err := w.texts.ListPlanTexts(ctx, &epochsv1.ListPlanTextsRequest{StudentId: w.nora, EpochId: w.epoch})
	if err != nil {
		w.t.Fatal(err)
	}
	return got
}

func TestPlanTexts(t *testing.T) {
	t.Parallel()
	w := newTextSite(t)
	notices := func() int { return w.count(`SELECT count(*)::integer FROM notifications`) }
	was := notices()

	// Only the study time has a field; it is empty, and the week shown before the epoch is its first.
	empty := w.list(w.noraCtx)
	if len(empty.Texts) != 1 || empty.Texts[0].EnrolmentId != w.study || empty.Texts[0].Text != "" || !empty.CanWrite || !proto.Equal(empty.Week, w.week1) || !proto.Equal(empty.Weeks[1], w.week2) {
		t.Fatalf("the empty field: %v", empty)
	}
	// For every week, then another one for the second; an empty text takes a week back.
	if got, err := w.save(w.noraCtx, w.study, "  Aufträge für Geschichte 1 ", nil); err != nil || got.Text != "Aufträge für Geschichte 1" {
		t.Fatalf("every week: %v %v", got, err)
	}
	if got, err := w.save(w.lukas, w.study, "Vortrag üben", w.week2); err != nil || len(got.Weeks) != 1 || got.Weeks[0].Text != "Vortrag üben" || !proto.Equal(got.Weeks[0].Week, w.week2) || got.Text == "" {
		t.Fatalf("one week, by the coach: %v %v", got, err)
	}
	if got, err := w.save(w.noraCtx, w.study, "Mathe", w.week3); err != nil || len(got.Weeks) != 2 {
		t.Fatalf("a third week: %v %v", got, err)
	}
	if got, err := w.save(w.noraCtx, w.study, "", w.week3); err != nil || len(got.Weeks) != 1 {
		t.Fatalf("taken back: %v %v", got, err)
	}
	// A text for every week that takes the place of the one of a week: that week shows it, the others keep theirs.
	if _, err := w.save(w.noraCtx, w.study, "Mathe", w.week3); err != nil {
		t.Fatal(err)
	}
	replace := func(week, instead *commonv1.LocalDate) (*epochsv1.PlanText, error) {
		got, err := w.texts.SavePlanText(w.noraCtx, &epochsv1.SavePlanTextRequest{IdempotencyKey: key(), StudentId: w.nora, EnrolmentId: w.study,
			Text: "Aufträge für Geschichte 1", Week: week, InsteadOfWeek: instead})
		return got.GetText(), err
	}
	if got, err := replace(nil, w.week3); err != nil || got.Text != "Aufträge für Geschichte 1" || len(got.Weeks) != 1 || !proto.Equal(got.Weeks[0].Week, w.week2) {
		t.Fatalf("instead of a week: %v %v", got, err)
	}
	for _, c := range [][2]*commonv1.LocalDate{{w.week2, w.week3}, {nil, cday(2026, 11, 3)}} {
		if _, err := replace(c[0], c[1]); code(err) != codes.InvalidArgument {
			t.Errorf("instead of %v: %v", c, err)
		}
	}
	// The PDF of a week prints the text of that week, the one without a week that of the week shown first.
	print := func(ctx context.Context, week *commonv1.LocalDate) []byte {
		t.Helper()
		got, err := w.site.svc.GetWeekPlanPdf(ctx, &epochsv1.GetWeekPlanPdfRequest{StudentId: w.nora, EpochId: w.epoch, Week: week})
		if err != nil {
			t.Fatal(err)
		}
		return got.File.Data
	}
	wants(t, print(w.noraCtx, nil), "Aufträge für", "26.10.–30.10.2026")
	lacks(t, print(w.noraCtx, nil), "Vortrag")
	wants(t, print(w.mirjam, w.week2), "Vortrag üben", "02.11.–06.11.2026")
	if _, err := w.site.svc.GetWeekPlanPdf(w.noraCtx, &epochsv1.GetWeekPlanPdfRequest{EpochId: w.epoch, Week: cday(2026, 11, 3)}); code(err) != codes.InvalidArgument {
		t.Errorf("the PDF of a Tuesday: %v", err)
	}
	overview, err := plans.NewCoachService(w.site.svc).GetWeekOverviewPdf(w.lukas, &epochsv1.GetWeekOverviewPdfRequest{EpochId: w.epoch})
	if err != nil {
		t.Fatal(err)
	}
	wants(t, overview.File.Data, "Aufträge für")

	// Who reads: her mother and the teacher of the study time; another teacher and the school admin see the plan without the text.
	for name, c := range map[string]struct {
		ctx  context.Context
		want int
	}{"Mirjam": {w.mirjam, 1}, "the teacher": {w.teacher, 1}, "another teacher": {w.petra, 0}, "the school admin": {w.admin, 0}} {
		got := w.list(c.ctx)
		if len(got.Texts) != c.want || got.CanWrite {
			t.Errorf("%s: %d texts, may write %v", name, len(got.Texts), got.CanWrite)
		}
		if _, err := w.save(c.ctx, w.study, "x", nil); code(err) != codes.PermissionDenied {
			t.Errorf("%s writes: %v", name, err)
		}
	}
	lacks(t, print(w.petra, nil), "Aufträge für")
	mine, err := w.texts.ListOfferingTexts(w.teacher, &epochsv1.ListOfferingTextsRequest{OfferingId: w.studyOffer})
	if err != nil || len(mine.Texts) != 1 || mine.Texts[0].StudentId != w.nora || mine.Texts[0].Text != "Aufträge für Geschichte 1" || !proto.Equal(mine.Week, w.week1) {
		t.Errorf("the participants' texts: %v %v", mine, err)
	}
	// In the second week it is the text of that week.
	epoch, err := catalog.Get(t.Context(), w.pool, w.epoch)
	if err != nil {
		t.Fatal(err)
	}
	before := w.clock.Now()
	w.clock.Set(epoch.First.Add(8*24*time.Hour + 9*time.Hour))
	if mine, err = w.texts.ListOfferingTexts(w.teacher, &epochsv1.ListOfferingTextsRequest{OfferingId: w.studyOffer}); err != nil || mine.Texts[0].Text != "Vortrag üben" {
		t.Errorf("the second week: %v %v", mine, err)
	}
	if got := w.list(w.noraCtx); !proto.Equal(got.Week, w.week2) {
		t.Errorf("the week shown: %v", got.Week)
	}
	w.clock.Set(before)

	// It is no enrolment: a confirmed plan stays confirmed, and nobody is told.
	w.exec(`UPDATE epoch_plans SET state = 'CONFIRMED' WHERE student_id = $1::uuid`, w.nora)
	if _, err := w.save(w.noraCtx, w.study, "Französisch", nil); err != nil {
		t.Errorf("in a confirmed plan: %v", err)
	}
	if n := w.count(`SELECT count(*)::integer FROM epoch_plans WHERE student_id = $1::uuid AND state = 'CONFIRMED'`, w.nora); n != 1 {
		t.Error("the plan is not confirmed any more")
	}
	if notices() != was {
		t.Errorf("%d notices, %d before", notices(), was)
	}
	if n := w.count(`SELECT count(*)::integer FROM domain_events WHERE position('Französisch'::bytea IN payload) > 0`); n != 0 {
		t.Error("the text is in an event")
	}
}

func TestPlanTexts_refused(t *testing.T) {
	t.Parallel()
	w := newTextSite(t)
	for _, c := range []struct {
		name, enrolment, text string
		week                  *commonv1.LocalDate
		want                  codes.Code
		message               string
	}{
		{"81 characters", w.study, strings.Repeat("ä", 81), nil, codes.InvalidArgument, "text"},
		{"no Monday of the epoch", w.study, "x", cday(2026, 10, 19), codes.InvalidArgument, "week"},
		{"a module without a text", w.other, "x", nil, codes.FailedPrecondition, "no_text"},
		{"no enrolment", key(), "x", nil, codes.NotFound, "enrolment"},
		{"a malformed one", "x", "x", nil, codes.NotFound, "enrolment"},
	} {
		if _, err := w.save(w.noraCtx, c.enrolment, c.text, c.week); code(err) != c.want || !strings.Contains(err.Error(), c.message) {
			t.Errorf("%s: %v, want %s %s", c.name, err, c.want, c.message)
		}
	}
	if _, err := w.save(w.noraCtx, w.study, strings.Repeat("ä", 80), nil); err != nil {
		t.Errorf("80 characters: %v", err)
	}
	if _, err := w.save(context.Background(), w.study, "x", nil); code(err) != codes.Unauthenticated {
		t.Errorf("no session: %v", err)
	}
	// Another student neither reads nor writes.
	stranger := w.as(w.id(`SELECT user_id::text FROM students WHERE user_id IS NOT NULL AND student_id <> $1::uuid ORDER BY user_id LIMIT 1`, w.nora))
	if _, err := w.texts.ListPlanTexts(stranger, &epochsv1.ListPlanTextsRequest{StudentId: w.nora, EpochId: w.epoch}); code(err) != codes.PermissionDenied {
		t.Errorf("another student reads: %v", err)
	}
	if _, err := w.save(stranger, w.study, "x", nil); code(err) != codes.PermissionDenied {
		t.Errorf("another student writes: %v", err)
	}
	if _, err := w.texts.ListPlanTexts(w.noraCtx, &epochsv1.ListPlanTextsRequest{EpochId: key()}); code(err) != codes.NotFound {
		t.Errorf("no such epoch: %v", err)
	}
	offering := func(ctx context.Context, id string) error {
		return second(w.texts.ListOfferingTexts(ctx, &epochsv1.ListOfferingTextsRequest{OfferingId: id}))
	}
	if err := offering(w.petra, w.studyOffer); code(err) != codes.PermissionDenied {
		t.Errorf("another teacher reads the participants' texts: %v", err)
	}
	if err := offering(w.teacher, "x"); code(err) != codes.InvalidArgument {
		t.Errorf("a malformed offering: %v", err)
	}
	if err := offering(w.teacher, key()); code(err) != codes.NotFound {
		t.Errorf("no offering: %v", err)
	}
	// Once the epoch is over the texts are to read only.
	epoch, err := catalog.Get(t.Context(), w.pool, w.epoch)
	if err != nil {
		t.Fatal(err)
	}
	w.clock.Set(epoch.Last.Add(48 * time.Hour))
	if _, err := w.save(w.noraCtx, w.study, "x", nil); code(err) != codes.FailedPrecondition || !strings.Contains(err.Error(), "epoch_over") {
		t.Errorf("after the epoch: %v", err)
	}
	if got := w.list(w.noraCtx); got.CanWrite || len(got.Texts) != 1 || got.Texts[0].Text == "" || !proto.Equal(got.Week, got.Weeks[len(got.Weeks)-1]) {
		t.Errorf("after the epoch she reads %v", got)
	}
}

// Whether an Art has a text is the school's setting: on for study time, off for the others until it is switched.
func TestPlanTexts_settingOfTheArt(t *testing.T) {
	t.Parallel()
	w := newTextSite(t)
	admin := w.staff(authz.RoleSchoolAdmin)
	arten := kinds.NewServiceOn(w.pool, w.clock, slog.New(slog.DiscardHandler))
	grid := w.grid
	save := func(types ...*epochsv1.OfferingType) []*epochsv1.OfferingType {
		t.Helper()
		got, err := arten.SaveOfferingTypes(admin, &epochsv1.SaveOfferingTypesRequest{IdempotencyKey: key(), GridId: grid, Types: types})
		if err != nil {
			t.Fatal(err)
		}
		return got.Types
	}
	has := func() (out []string) {
		for _, x := range w.list(w.noraCtx).Texts {
			out = append(out, x.EnrolmentId)
		}
		return out
	}
	// New Arten without a word about the text: the default of their kind.
	list := save(&epochsv1.OfferingType{Label: "Lernzeit", Kind: epochsv1.ModuleKind_MODULE_KIND_STUDY_TIME}, &epochsv1.OfferingType{Label: "Input", Kind: epochsv1.ModuleKind_MODULE_KIND_GUIDED})
	if !list[0].GetOwnText() || list[1].GetOwnText() || len(has()) != 1 {
		t.Fatalf("the defaults: %v, %v", list, has())
	}
	if _, err := w.save(w.noraCtx, w.study, "Geschichte", nil); err != nil {
		t.Fatal(err)
	}
	// Switched the other way round: the field moves, and what was written is kept for when it is switched on again.
	list = save(&epochsv1.OfferingType{Id: list[0].Id, Label: "Lernzeit", Kind: list[0].Kind, OwnText: proto.Bool(false)},
		&epochsv1.OfferingType{Id: list[1].Id, Label: "Input", Kind: list[1].Kind, OwnText: proto.Bool(true)})
	if got := has(); len(got) != 1 || got[0] != w.other {
		t.Fatalf("switched: %v, want %s", got, w.other)
	}
	if empty, err := w.texts.ListOfferingTexts(w.teacher, &epochsv1.ListOfferingTextsRequest{OfferingId: w.studyOffer}); err != nil || len(empty.Texts) != 0 || empty.Week != nil {
		t.Errorf("the participants of an Art without a text: %v %v", empty, err)
	}
	week, err := w.site.svc.GetWeekGrid(w.noraCtx, &epochsv1.GetWeekGridRequest{EpochId: w.epoch})
	if err != nil {
		t.Fatal(err)
	}
	for _, o := range week.Offerings {
		if o.OwnText == (o.Id == w.studyOffer) {
			t.Errorf("%s: own text %v", o.ModuleTitle, o.OwnText)
		}
	}
	// A save that does not name the text leaves it; the audit row names it.
	list = save(&epochsv1.OfferingType{Id: list[0].Id, Label: "Lernzeit", Kind: list[0].Kind, Colour: 5})
	if list[0].GetOwnText() {
		t.Error("a colour switched the text on")
	}
	save(&epochsv1.OfferingType{Id: list[0].Id, Label: "Lernzeit", Kind: list[0].Kind, Colour: 5, OwnText: proto.Bool(true)})
	if got := w.list(w.noraCtx).Texts; len(got) != 2 || got[0].Text != "Geschichte" {
		t.Errorf("switched on again: %v", got)
	}
	if n := w.count(`SELECT count(*)::integer FROM admin_audit_log WHERE field = 'offering_type' AND after_value LIKE '%"own_text":true%' AND before_value LIKE '%"own_text":false%'`); n != 2 {
		t.Errorf("%d audit rows name the text, want 2", n)
	}
}

// A text that could not be written is INTERNAL and nowhere half there.
func TestPlanTexts_writesThatFail(t *testing.T) {
	t.Parallel()
	w := newTextSite(t)
	for _, table := range []string{"plan_texts", "domain_events"} {
		undo := w.plant(table, "INSERT")
		if _, err := w.save(w.noraCtx, w.study, "Mathe", nil); code(err) != codes.Internal {
			t.Errorf("with %s failing: %v", table, err)
		}
		undo()
	}
	if got := w.list(w.noraCtx); got.Texts[0].Text != "" {
		t.Errorf("a failed save left %q", got.Texts[0].Text)
	}
	if _, err := w.save(w.noraCtx, w.study, "Mathe", nil); err != nil {
		t.Errorf("once the database works: %v", err)
	}
}
