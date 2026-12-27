package yearreport_test

import (
	"bytes"
	"image"
	"image/color"
	"image/png"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"github.com/helios57/schulkern/backend/internal/core/authz"
	"github.com/helios57/schulkern/backend/internal/core/sealed"
	"github.com/helios57/schulkern/backend/internal/crypto"
	"github.com/helios57/schulkern/backend/internal/domain/learning/yearreport"
	corev1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/core/v1"
	learningv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/learning/v1"
)

// The end of a report and the reading that goes on (slice 9B.51; UJ-02.S120 to S124, E109 to E111).

const (
	signsNobody     = learningv1.YearReportSigner_YEAR_REPORT_SIGNER_NOBODY
	signsLeadership = learningv1.YearReportSigner_YEAR_REPORT_SIGNER_LEADERSHIP
	signsCoach      = learningv1.YearReportSigner_YEAR_REPORT_SIGNER_COACH
	noDate          = learningv1.YearReportEndGap_YEAR_REPORT_END_GAP_DATE
	noLeader        = learningv1.YearReportEndGap_YEAR_REPORT_END_GAP_LEADERSHIP
	noCoach         = learningv1.YearReportEndGap_YEAR_REPORT_END_GAP_COACH
)

func (s *site) signs(id string, signer learningv1.YearReportSigner, line string) error {
	_, err := s.templates.SaveYearReportTemplate(s.as(admin), &learningv1.SaveYearReportTemplateRequest{IdempotencyKey: key(), TemplateId: id, RowVersion: s.get(id).RowVersion, Signer: &signer, SignLine: &line})
	return err
}

// dated sets the date of the reports and no stage day, so nobody has to read as the second.
func (s *site) dated(id string, day *learningv1.YearReportDate) error {
	return s.timeline(id, func(r *learningv1.SaveYearReportTimelineRequest) { r.Dated, r.Stages[2].Used = day, false })
}

// draws stores a picture of a signature, another one for another height of its line.
func (s *site) draws(who string, y int) {
	s.t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, 300, 100))
	for x := range 300 {
		img.Set(x, y, color.Black)
	}
	var b bytes.Buffer
	if err := png.Encode(&b, img); err != nil {
		s.t.Fatal(err)
	}
	must(s.letters.SaveOwnSignature(s.as(who), &corev1.SaveOwnSignatureRequest{IdempotencyKey: key(), Picture: b.Bytes()}))(s.t)
}

func (s *site) reopen(who, student string) error {
	_, err := s.reports.ReopenYearReportReading(s.as(who), &learningv1.ReopenYearReportReadingRequest{IdempotencyKey: key(), StudentId: student})
	return err
}

func endGaps(p *learningv1.PreviewYearReportResponse) (out []learningv1.YearReportEndGap) {
	for _, g := range p.Gaps {
		if g.End != 0 {
			out = append(out, g.End)
		}
	}
	return out
}

// UJ-02.S120, E109, E110: who signs, with which date, and that a finished report keeps its end.
//
// @UJ-02.E109
// @UJ-02.E110
func TestEnding(t *testing.T) {
	s := newSite(t)
	id := s.template()
	s.writeAll(coach, s.julia)
	// Nobody signs until the school says who.
	if tpl := s.get(id); tpl.Signer != signsNobody || tpl.SignLine != "" || tpl.Dated != nil {
		t.Errorf("a new template: %v, %q, %v", tpl.Signer, tpl.SignLine, tpl.Dated)
	}
	want(t, s.signs(id, 0, ""), codes.InvalidArgument, "signer")
	want(t, s.signs(id, signsCoach, "zwei\nZeilen"), codes.InvalidArgument, "sign_line")
	want(t, s.signs(id, signsCoach, strings.Repeat("x", 121)), codes.InvalidArgument, "sign_line")
	want(t, s.dated(id, &learningv1.YearReportDate{MonthOnly: true}), codes.InvalidArgument, "dated")
	want(t, s.dated(id, nil), codes.OK, "")
	if p := s.preview(coach, s.julia); len(endGaps(p)) != 0 || p.NoSignature || strings.Contains(textOf(p.Pdf), "Lernwil,") {
		t.Errorf("nobody signs: %v", p.Gaps)
	}

	// The school leadership, while nobody is named for the site and two people could be it, and no date.
	s.exec(`UPDATE users SET roles = roles | $2 WHERE user_id = $1::uuid`, s.user("Ruth Ammann"), int32(authz.RoleSchoolAdmin))
	want(t, s.signs(id, signsLeadership, "für das Team der Spiel-Schule"), codes.OK, "")
	p := s.preview(coach, s.julia)
	if got := endGaps(p); !slices.Equal(got, []learningv1.YearReportEndGap{noDate, noLeader}) || p.NoSignature {
		t.Errorf("no date and nobody named: %v", got)
	}
	want(t, s.finish(coach, s.julia, ""), codes.FailedPrecondition, "gaps")
	s.exec(`INSERT INTO letter_signers (site_id, user_id) VALUES ($1::uuid, $2::uuid)`, s.lernwil, s.user(admin))
	want(t, s.dated(id, &learningv1.YearReportDate{Day: on(at(2027, time.July, 9)), MonthOnly: true}), codes.OK, "")
	if got := s.get(id).Dated; iso(got.GetDay()) != "2027-07-01" || !got.GetMonthOnly() {
		t.Errorf("the month: %v", got)
	}
	if p = s.preview(coach, s.julia); len(p.Gaps) != 0 || !p.NoSignature {
		t.Errorf("named, without a picture: %v, %t", p.Gaps, p.NoSignature)
	}
	s.draws(admin, 50)
	p = s.preview(coach, s.julia)
	const end = "Lernwil, Juli 2027 für das Team der Spiel-Schule Karin Tobler"
	if doc := textOf(p.Pdf); p.NoSignature || !strings.Contains(doc, end) || strings.Contains(doc, "Schulleit") || !bytes.Contains(p.Pdf, []byte("/DCTDecode")) {
		t.Errorf("the preview ends with %q", doc[max(0, len(doc)-300):])
	}
	want(t, s.finish(coach, s.julia, ""), codes.OK, "")
	finished := must(s.file(coach, s.julia, 0))(t)
	first := s.mustReport(coach, s.julia).End
	if first.GetDateLine() != "Lernwil, Juli 2027" || first.GetLine() != "für das Team der Spiel-Schule" || first.GetName() != admin || len(first.GetSignature()) == 0 || first.GetUnreadable() {
		t.Fatalf("the end: %v", first)
	}
	if doc := textOf(finished); !strings.Contains(doc, end) {
		t.Errorf("the PDF ends with %q", doc[max(0, len(doc)-300):])
	}
	if raw := s.text(`SELECT encode(signature_sealed, 'hex') FROM year_report_versions`); strings.Contains(raw, "ffd8ff") {
		t.Error("the copy of the signature is not sealed")
	}

	// UJ-02.E109: another picture, another name, another template: the finished report stays as it is, for the family and in the print of all too.
	s.draws(admin, 10)
	s.exec(`UPDATE users SET last_name = 'Neu' WHERE user_id = $1::uuid`, s.user(admin))
	admin := "Karin Neu"
	signer, line := signsNobody, "anders"
	must(s.templates.SaveYearReportTemplate(s.as(admin), &learningv1.SaveYearReportTemplateRequest{IdempotencyKey: key(), TemplateId: id, RowVersion: s.version(id), Signer: &signer, SignLine: &line}))(t)
	same := func(when string, e *learningv1.YearReportEnd) {
		t.Helper()
		if e.GetDateLine() != first.DateLine || e.GetLine() != first.Line || e.GetName() != first.Name || !bytes.Equal(e.GetSignature(), first.Signature) {
			t.Errorf("%s: %q, %q, %q, the picture the same: %t", when, e.GetDateLine(), e.GetLine(), e.GetName(), bytes.Equal(e.GetSignature(), first.Signature))
		}
	}
	same("for the coach", s.mustReport(coach, s.julia).End)
	same("for the family", must(s.readFinished("Katrin Widmer", s.julia, 0))(t).End)
	if !bytes.Equal(finished, must(s.file(coach, s.julia, 0))(t)) {
		t.Error("the PDF changed")
	}
	// A correction keeps the end that was complete.
	want(t, s.correct(coach, s.julia), codes.OK, "")
	want(t, s.finish(coach, s.julia, ""), codes.OK, "")
	same("corrected", s.mustReport(coach, s.julia).End)

	// Another key: the copies open with the new one alone.
	newer := must(crypto.ParseKeys(strings.Replace(crypto.NewKeySpec(), "v1:", "v2:", 1) + "," + s.spec))(t)
	for _, r := range must(sealed.Rotate(bg, s.pool, newer, s.clock.Now(), yearreport.Sealed, sealed.GiveUp{}))(t) {
		if r.Rotated != 2 {
			t.Errorf("%s: %d sealed anew", r.Name(), r.Rotated)
		}
	}
	// With a key that does not open it the report says so and stays readable.
	if e := s.mustReport(coach, s.julia).End; !e.GetUnreadable() || len(e.GetSignature()) != 0 || e.GetName() != first.Name {
		t.Errorf("the key is gone: %v", e)
	}
	if _, err := s.pool.Exec(bg, `UPDATE year_report_versions SET signature_sealed = NULL`); err == nil {
		t.Error("a finished report lost its signature")
	}
}

func (s *site) version(id string) int64 {
	return int64(s.number(`SELECT row_version FROM year_report_templates WHERE template_id = $1::uuid`, id))
}

// UJ-02.S121, E110: the coach signs; without a coach it is said before finishing, and the reason lets it pass.
func TestEnding_coach(t *testing.T) {
	s := newSite(t)
	id := s.template()
	want(t, s.signs(id, signsCoach, ""), codes.OK, "")
	want(t, s.dated(id, &learningv1.YearReportDate{Day: on(at(2027, time.July, 1))}), codes.OK, "")
	s.writeAll(coach, s.levin)
	s.draws(coach, 40)
	want(t, s.finish(coach, s.levin, ""), codes.OK, "")
	if e := s.mustReport(coach, s.levin).End; e.GetDateLine() != "Lernwil, 1. Juli 2027" || e.GetName() != coach || e.GetLine() != "" || len(e.GetSignature()) == 0 {
		t.Errorf("the coach signs: %v", e)
	}
	s.writeAll(petra, s.emma)
	s.withoutCoach(s.emma)
	if got := endGaps(s.preview(admin, s.emma)); !slices.Equal(got, []learningv1.YearReportEndGap{noCoach}) {
		t.Errorf("without a coach: %v", got)
	}
	want(t, s.finish(admin, s.emma, "Sie unterschreibt von Hand."), codes.OK, "")
	if e := s.mustReport(admin, s.emma).End; e.GetName() != "" || e.GetDateLine() != "Lernwil, 1. Juli 2027" {
		t.Errorf("finished without a coach: %v", e)
	}
	// Once somebody signs, a correction ends with her.
	want(t, s.signs(id, signsLeadership, ""), codes.OK, "")
	s.exec(`INSERT INTO letter_signers (user_id) VALUES ($1::uuid)`, s.user(admin))
	want(t, s.correct(admin, s.emma), codes.OK, "")
	want(t, s.finish(admin, s.emma, "Weiter."), codes.OK, "")
	if e := s.mustReport(admin, s.emma).End; e.GetName() != admin {
		t.Errorf("corrected: %v", e)
	}
	if n := s.number(`SELECT count(*) FROM year_report_versions WHERE signature_sealed IS NOT NULL`); n != 1 {
		t.Errorf("%d signatures are stored", n)
	}
}

// UJ-02.S122, E111: a reader who closed the reading too early takes it up again, until the coach goes on.
func TestReopen(t *testing.T) {
	s := newSite(t)
	id := s.template()
	const simon = "Simon Hunziker" // not of the team: he reads only what he has
	want(t, s.pair(id, coach, simon, ""), codes.OK, "")
	want(t, s.reopen(simon, s.julia), codes.PermissionDenied, "year_report")
	want(t, s.handOn(coach, s.julia), codes.OK, "")
	r := s.mustReport(simon, s.julia)
	equal(t, "who is told", r.Reading.Tells, coach)
	want(t, s.reopen(simon, s.julia), codes.PermissionDenied, "year_report") // it is with him
	must(s.note(simon, s.julia, "", r.Sections[1].SectionId, "Bitte kürzen."))(t)
	want(t, s.closeReading(simon, s.julia), codes.OK, "")

	// He finds the report, without its texts, and his note.
	r = s.mustReport(simon, s.julia)
	if r.Whole || len(r.Sections) != 0 || r.CanFinish || !r.Reading.GetReadByMe() || !r.Reading.GetCanReopen() || len(r.Reading.GetNotes()) != 1 || r.Reading.Notes[0].Mine || len(r.Teachers) != 0 {
		t.Errorf("what he sees after it: %v", r)
	}
	if row := s.rows(simon)["Julia Widmer"]; !row.GetCanOpen() || row.GetReaderName() != simon || len(row.GetMissing()) != 0 {
		t.Errorf("his list: %v", row)
	}
	for _, who := range []string{coach, admin, petra} {
		want(t, s.reopen(who, s.julia), codes.PermissionDenied, "year_report")
	}
	// The change of another teacher of the team does not close the way back.
	s.saved(petra, s.julia, "Verstehen", always(write("Sie verstand viel.")))
	want(t, s.reopen(simon, s.julia), codes.OK, "")
	equal(t, coach, s.notices(coach), "read", "reopened")
	if r = s.mustReport(simon, s.julia); !r.Whole || !r.Reading.GetMine() {
		t.Errorf("it is not with him again: %v", r.Reading)
	}
	must(s.note(simon, s.julia, "", r.Sections[1].SectionId, "Und noch etwas."))(t)
	want(t, s.closeReading(simon, s.julia), codes.OK, "")

	// UJ-02.E111: the coach writes on.
	s.saved(coach, s.julia, "Verstehen", always(write("Sie verstand fast alles.")))
	if r = s.mustReport(simon, s.julia); r.Reading.GetCanReopen() || !r.Reading.GetReadByMe() {
		t.Errorf("after the change of the coach: %v", r.Reading)
	}
	want(t, s.reopen(simon, s.julia), codes.FailedPrecondition, "changed_since")
	// The coach hands it on again, and the count begins anew.
	want(t, s.handOn(coach, s.julia), codes.OK, "")
	s.saved(coach, s.julia, "Verstehen", always(write("Sie verstand alles."))) // while it is with him
	want(t, s.closeReading(simon, s.julia), codes.OK, "")
	want(t, s.reopen(simon, s.julia), codes.OK, "")
	want(t, s.closeReading(simon, s.julia), codes.OK, "")
	// Without the stage nobody reads as the second.
	want(t, s.dated(id, nil), codes.OK, "")
	want(t, s.reopen(simon, s.julia), codes.FailedPrecondition, "no_reader")
	want(t, s.timeline(id, nil), codes.OK, "")
	// Finished: nothing is left for him but what every teacher reads.
	s.writeAll(coach, s.julia)
	want(t, s.finish(coach, s.julia, ""), codes.OK, "")
	if r = s.mustReport(simon, s.julia); r.Reading != nil || len(r.Text) == 0 {
		t.Errorf("finished: %v", r.Reading)
	}
	want(t, s.reopen(simon, s.julia), codes.PermissionDenied, "year_report")
}

// UJ-02.E111: the coach saves at the moment the reader takes the report up again: whoever comes first decides, and never both.
//
// @UJ-02.E111
func TestReopen_together(t *testing.T) {
	s := newSite(t)
	id := s.template()
	want(t, s.pair(id, coach, petra, ""), codes.OK, "")
	for i := range 6 {
		want(t, s.handOn(coach, s.julia), codes.OK, "")
		want(t, s.closeReading(petra, s.julia), codes.OK, "")
		f := find(t, s.mustReport(coach, s.julia), "Verstehen")
		var saved, opened error
		var wg sync.WaitGroup
		wg.Go(func() { saved = s.save(coach, s.julia, f, write("Fassung "+strings.Repeat("I", i+1))) })
		wg.Go(func() { opened = s.reopen(petra, s.julia) })
		wg.Wait()
		want(t, saved, codes.OK, "")
		state, changed := s.text(`SELECT state FROM year_reports`), s.text(`SELECT changed_since_read::text FROM year_reports`)
		switch {
		case opened == nil && state == "READING" && changed == "false":
			want(t, s.closeReading(petra, s.julia), codes.OK, "") // so the next round can hand it on
		case status.Convert(opened).Message() == "changed_since" && state == "READ" && changed == "true":
		default:
			t.Fatalf("round %d: %v, %s, changed %s", i, opened, state, changed)
		}
	}
}

// UJ-02.S124: who coaches a child of the template carries the word Coach, whatever else she is.
func TestPeople_coaches(t *testing.T) {
	s := newSite(t)
	id := s.template()
	coaches := func(list []*learningv1.YearReportPerson) (out []string) {
		for _, p := range list {
			if p.Coach {
				out = append(out, p.Name)
			}
		}
		slices.Sort(out)
		return out
	}
	equal(t, "of all", coaches(must(s.templates.GetYearReportPeople(s.as(admin), &learningv1.GetYearReportPeopleRequest{TemplateId: id}))(t).People), coach, petra)
	equal(t, "of the team", coaches(s.get(id).Team), coach, petra)
}

// UJ-02.S124: every ready word is one the texts of its language take.
func TestReadyForms(t *testing.T) {
	s := newSite(t)
	for _, language := range []string{"de-CH", "fr-CH", "it-CH", "en"} {
		id := s.create("", "", subjects, language)
		tpl := s.get(id)
		if len(tpl.ReadyForms) < 4 {
			t.Errorf("%s: %v", language, tpl.ReadyForms)
		}
		for _, w := range tpl.ReadyForms {
			if err := second(s.suggest(id, &learningv1.SaveYearReportTextSuggestionRequest{Title: "Wort", Text: "Text " + w + "."})); err != nil {
				t.Errorf("%s: %s: %v", language, w, err)
			}
		}
		must(s.templates.DeleteYearReportTemplate(s.as(admin), &learningv1.DeleteYearReportTemplateRequest{IdempotencyKey: key(), TemplateId: id}))(t)
	}
}
