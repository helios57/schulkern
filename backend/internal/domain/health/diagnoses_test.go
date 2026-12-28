package health_test

import (
	"bytes"
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"github.com/helios57/schulkern/backend/internal/core/blob"
	"github.com/helios57/schulkern/backend/internal/core/documents"
	"github.com/helios57/schulkern/backend/internal/core/session"
	"github.com/helios57/schulkern/backend/internal/crypto"
	"github.com/helios57/schulkern/backend/internal/domain/health"
	commonv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/common/v1"
	healthv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/health/v1"
	"github.com/helios57/schulkern/backend/internal/pdf/pdftest"
)

// The text and the file of these tests; leaks looks for their words everywhere.
const (
	finding  = "Legasthenie, mehr Zeit bei jeder Kontrolle"
	fileName = "Kontrolle Kinderallergologe.pdf"
)

var scan = []byte("%PDF-1.7 Kinderallergologe " + strings.Repeat("Kontrolle ", 20000))

// desk is the service of the diagnoses with a store of its own.
type desk struct {
	*site
	svc   *health.Diagnoses
	blobs *blob.Store
}

func newDesk(t *testing.T) *desk {
	t.Helper()
	d := &desk{site: newSite(t)}
	var err error
	if d.blobs, err = blob.Open(t.TempDir()); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = d.blobs.Close() })
	d.with(d.keys)
	return d
}

func (d *desk) with(keys *crypto.Keys) {
	d.site.with(keys)
	d.svc = d.site.svc.Diagnoses(nil, d.blobs, func(r *http.Request) (session.Principal, bool) { return session.PrincipalFrom(r.Context()) })
}

func (d *desk) get(ctx context.Context, id string) (*healthv1.GetDiagnosisResponse, error) {
	return d.svc.GetDiagnosis(ctx, &healthv1.GetDiagnosisRequest{StudentId: id})
}

func (d *desk) read(ctx context.Context, id string) *healthv1.GetDiagnosisResponse {
	d.t.Helper()
	out, err := d.get(ctx, id)
	d.ok(err)
	return out
}

func (d *desk) write(ctx context.Context, id string, version int64, text string, handedIn bool) (*healthv1.SaveDiagnosisResponse, error) {
	return d.svc.SaveDiagnosis(ctx, &healthv1.SaveDiagnosisRequest{IdempotencyKey: key(), StudentId: id, RowVersion: version, Text: text, DocumentsHandedIn: handedIn})
}

func (d *desk) consent(ctx context.Context, id string, yes bool) error {
	_, err := d.svc.SetDiagnosisConsent(ctx, &healthv1.SetDiagnosisConsentRequest{IdempotencyKey: key(), StudentId: id, Agree: yes})
	return err
}

func (d *desk) check(ctx context.Context, id, document string) error {
	_, err := d.svc.CheckDiagnosisDocument(ctx, &healthv1.CheckDiagnosisDocumentRequest{IdempotencyKey: key(), StudentId: id, DocumentId: document})
	return err
}

func (d *desk) remove(ctx context.Context, id, document string) error {
	_, err := d.svc.DeleteDiagnosisDocument(ctx, &healthv1.DeleteDiagnosisDocumentRequest{IdempotencyKey: key(), StudentId: id, DocumentId: document})
	return err
}

// post sends a file and returns the status and the code of a refusal.
func (d *desk) post(r *http.Request) string {
	r.Header.Set(health.NameHeader, url.PathEscape(fileName))
	w := httptest.NewRecorder()
	d.svc.Upload(w, r)
	return strings.TrimSpace(fmt.Sprint(w.Code, " ", w.Body))
}

func (d *desk) upload(ctx context.Context, id string, data []byte) string {
	return d.post(httptest.NewRequestWithContext(ctx, http.MethodPost, health.DocumentsPath+"?student="+id, bytes.NewReader(data)))
}

func (d *desk) open(ctx context.Context, id, document string) (string, []byte, error) {
	out := &pieces[healthv1.OpenDiagnosisDocumentResponse]{ctx: ctx}
	err := d.svc.OpenDiagnosisDocument(&healthv1.OpenDiagnosisDocumentRequest{StudentId: id, DocumentId: document}, out)
	var data []byte
	name := ""
	for _, p := range out.got {
		name += p.FileName + p.ContentType
		data = append(data, p.Data...)
	}
	return name, data, err
}

func (d *desk) list(ctx context.Context) (rows []*healthv1.DiagnosisRow, without []string, err error) {
	out := &pieces[healthv1.ListDiagnosesResponse]{ctx: ctx}
	err = d.svc.ListDiagnoses(&healthv1.ListDiagnosesRequest{}, out)
	for _, p := range out.got {
		rows, without = append(rows, p.Children...), append(without, p.Without...)
	}
	return rows, without, err
}

// names are the children somebody finds on the list, with how many documents wait.
func (d *desk) names(ctx context.Context) string {
	d.t.Helper()
	rows, _, err := d.list(ctx)
	d.ok(err)
	var out []string
	for _, r := range rows {
		name := r.Student.FirstName
		if !r.HasText {
			name += " (no text)"
		}
		if r.Waiting > 0 {
			name += fmt.Sprintf(" (%d waiting)", r.Waiting)
		}
		if r.LeftOn != nil {
			name += " (left)"
		}
		out = append(out, name)
	}
	return strings.Join(out, ", ")
}

func (d *desk) print(ctx context.Context, req *healthv1.PrintDiagnosesRequest) (string, string, error) {
	out := &pieces[healthv1.PrintDiagnosesResponse]{ctx: ctx}
	err := d.svc.PrintDiagnoses(req, out)
	var data []byte
	name := ""
	for _, p := range out.got {
		name += p.File.FileName
		data = append(data, p.File.Data...)
	}
	if err != nil {
		return name, "", err
	}
	return name, string(pdftest.Plain(data)), nil
}

// plan puts somebody on the staff plan from the first of November on, at a child's site, with her level or without one.
func (d *desk) plan(name, child string, level bool) {
	d.t.Helper()
	d.exec(`WITH m AS (INSERT INTO staff_members (user_id, updated_at) VALUES ($1::uuid, $4) ON CONFLICT (user_id) DO UPDATE SET updated_at = EXCLUDED.updated_at RETURNING member_id),
		     p AS (INSERT INTO staff_plans (member_id, valid_from) SELECT member_id, '2026-11-02' FROM m RETURNING member_id, valid_from)
		INSERT INTO staff_plan_parts (member_id, valid_from, weekday, part, site_id, level_id)
		SELECT p.member_id, p.valid_from, 5, 1, c.site_id, CASE WHEN $3 THEN student_level_id(e.student_id, DATE '2026-11-18', DATE '2026-11-18') END
		FROM p, student_enrollments e JOIN classes c USING (class_id) WHERE e.student_id = $2::uuid AND e.active_period @> DATE '2026-11-18'`, d.user(name), child, level, d.clock.Now())
}

func second[T any](_ T, err error) error        { return err }
func third[A, B any](_ A, _ B, err error) error { return err }

// Steps UJ-06.S85 and S86 (Go): a guardian sends a report, the office checks it and writes the text, sealed and logged; the team of the level reads the
// text while the guardians agree.
func TestDiagnosis_reportTextAndConsent(t *testing.T) {
	t.Parallel()
	d := newDesk(t)
	andrea, karin, lukas, mirjam := d.as("Andrea Brunner"), d.as("Karin Tobler"), d.as("Lukas Meier"), d.as("Mirjam Keller")
	same(t, "sent", d.upload(mirjam, d.leo, scan), "204")
	same(t, "told that a document waits", d.told(health.KindDocumentSent), "Andrea Brunner, Karin Tobler")
	got := d.read(mirjam, d.leo)
	if len(got.Documents) != 1 || got.CanChange || !got.CanUpload || !got.CanAgree || got.TeamReads {
		t.Fatalf("the mother reads %+v", got)
	}
	doc := got.Documents[0]
	if doc.Name != fileName || !doc.Own || doc.CheckedAt != nil || doc.CanOpen || !doc.CanDelete || doc.Size != int64(len(scan)) {
		t.Errorf("her document: %+v", doc)
	}
	same(t, "the office finds her", d.names(andrea), "Leo (no text) (1 waiting)")
	same(t, "the coach finds nobody without a text", d.names(lukas), "")
	name, data, err := d.open(andrea, d.leo, doc.Id)
	if err != nil || name != fileName+"application/pdf" || !bytes.Equal(data, scan) {
		t.Errorf("the office opens %q, %d bytes, %v", name, len(data), err)
	}
	d.ok(d.check(andrea, d.leo, doc.Id))
	d.ok(d.check(karin, d.leo, doc.Id)) // again: nothing
	want(t, "a checked document is no longer hers to delete", d.remove(mirjam, d.leo, doc.Id), codes.FailedPrecondition, "checked")

	saved, err := d.write(andrea, d.leo, 0, " "+finding+"\r\nzweite Zeile ", true)
	if err != nil || saved.RowVersion != 1 || !saved.TextChanged || !saved.GuardiansTold {
		t.Fatalf("saved: %+v, %v", saved, err)
	}
	same(t, "told of the text", d.told(health.KindDiagnosisChanged), "Mirjam Keller")
	got = d.read(mirjam, d.leo)
	if got.Text.Text != finding+"\nzweite Zeile" || !got.DocumentsHandedIn || got.ChangedByName != "Andrea Brunner" || got.Documents[0].CanDelete || got.Documents[0].CheckedAt == nil {
		t.Errorf("the mother reads %+v", got)
	}
	// The flag alone tells nobody; the same again is nothing at all.
	if saved, err = d.write(karin, d.leo, 1, finding+"\nzweite Zeile", false); err != nil || saved.TextChanged || saved.GuardiansTold || saved.RowVersion != 2 {
		t.Errorf("the flag: %+v, %v", saved, err)
	}
	if saved, err = d.write(karin, d.leo, 2, finding+"\nzweite Zeile", false); err != nil || saved.RowVersion != 2 {
		t.Errorf("the same again: %+v, %v", saved, err)
	}
	same(t, "told once", d.told(health.KindDiagnosisChanged), "Mirjam Keller")
	got = d.read(lukas, d.leo)
	if got.Text.Text == "" || got.CanChange || got.CanUpload || got.CanAgree || len(got.Documents) != 1 || !got.Documents[0].CanOpen || got.Documents[0].CanDelete {
		t.Errorf("the coach reads %+v", got)
	}

	// Ruth stands in for the teacher of a child of Leo's level: she reads the text while the mother agrees, and how many documents there are.
	d.away.standsIn = []string{d.leo}
	ruth, claudia := d.as("Ruth Ammann"), d.as("Claudia Schmid")
	for _, ctx := range []context.Context{ruth, claudia} {
		want(t, "without the consent", second(d.get(ctx, d.leo)), codes.PermissionDenied, "student")
	}
	same(t, "the list without the consent", d.names(ruth), "")
	d.ok(d.consent(mirjam, d.leo, true))
	d.ok(d.consent(mirjam, d.leo, true))
	got = d.read(ruth, d.leo)
	if got.Text.Text == "" || len(got.Documents) != 0 || got.DocumentCount != 1 || !got.TeamReads || got.CanUpload {
		t.Errorf("the team reads %+v", got)
	}
	want(t, "the team opens a document", third(d.open(ruth, d.leo, doc.Id)), codes.PermissionDenied, "student")
	same(t, "the list with the consent", d.names(ruth), "Leo")
	want(t, "care staff the plan has nowhere", second(d.get(claudia, d.leo)), codes.PermissionDenied, "student")
	d.plan("Claudia Schmid", d.leo, true)
	if got = d.read(claudia, d.leo); got.Text.Text == "" || got.DocumentCount != 1 {
		t.Errorf("the care staff of the level reads %+v", got)
	}
	d.exec(`UPDATE staff_plan_parts SET level_id = (SELECT level_id FROM school_levels WHERE level_id <> staff_plan_parts.level_id LIMIT 1)`)
	want(t, "planned with another level", second(d.get(claudia, d.leo)), codes.PermissionDenied, "student")
	// A single day she enters herself makes her nobody's team.
	d.exec(`INSERT INTO staff_days (member_id, day, part, there, site_id, level_id) SELECT m.member_id, '2026-11-18', 1, true, c.site_id, NULL FROM staff_members m, students s
		JOIN student_enrollments e USING (student_id) JOIN classes c USING (class_id) WHERE s.student_id = $1::uuid AND e.active_period @> DATE '2026-11-18'`, d.leo)
	want(t, "there today by her own entry", second(d.get(claudia, d.leo)), codes.PermissionDenied, "student")
	d.exec(`UPDATE staff_plan_parts SET level_id = NULL`) // the whole site
	d.read(claudia, d.leo)
	d.ok(d.consent(mirjam, d.leo, false))
	for _, ctx := range []context.Context{ruth, claudia} {
		want(t, "taken back", second(d.get(ctx, d.leo)), codes.PermissionDenied, "student")
	}
	same(t, "the list after it was taken back", d.names(claudia), "")
	d.read(lukas, d.leo) // the coach goes on

	// The office deletes the document: the mother hears of it.
	d.ok(d.remove(karin, d.leo, doc.Id))
	same(t, "told that it is gone", d.told(health.KindDocumentRemoved), "Mirjam Keller")
	want(t, "again", d.remove(karin, d.leo, doc.Id), codes.NotFound, "document")
	want(t, "open what is gone", third(d.open(karin, d.leo, doc.Id)), codes.NotFound, "document")
	log := d.entries() + "\n"
	for _, line := range []string{"CREATE Mirjam Keller/GUARDIAN Leo diagnosis_documents DOCUMENT_SENT", "READ Andrea Brunner/SECRETARY Leo diagnosis_documents DOCUMENT_OPENED",
		"UPDATE Andrea Brunner/SECRETARY Leo diagnosis_documents DOCUMENT_CHECKED", "CREATE Andrea Brunner/SECRETARY Leo diagnosis,diagnosis_documents_handed_in DIAGNOSIS",
		"READ Mirjam Keller/GUARDIAN Leo diagnosis DIAGNOSIS", "READ Mirjam Keller/GUARDIAN Leo diagnosis_documents DIAGNOSIS",
		"UPDATE Karin Tobler/SCHOOL_ADMIN Leo diagnosis_documents_handed_in DIAGNOSIS", "CREATE Mirjam Keller/GUARDIAN Leo diagnosis_consent CONSENT",
		"READ Ruth Ammann/TEACHER Leo diagnosis DIAGNOSIS_LIST", "READ Claudia Schmid/CARE_STAFF Leo diagnosis DIAGNOSIS", "DENIED Ruth Ammann/TEACHER Leo diagnosis_documents NO_RIGHT",
		"DELETE Mirjam Keller/GUARDIAN Leo diagnosis_consent CONSENT", "DELETE Karin Tobler/SCHOOL_ADMIN Leo diagnosis_documents DOCUMENT_REMOVED"} {
		if !strings.Contains(log, line+"\n") {
			t.Errorf("the log lacks %q:\n%s", line, log)
		}
	}
	d.valid()
}

// UJ-06.E83 (Go): who has no right reads, changes and sends nothing, and each refusal is in the log; staff confirm with the second factor.
func TestDiagnosis_refusals(t *testing.T) {
	t.Parallel()
	d := newDesk(t)
	andrea, karin, mirjam, nobody := d.as("Andrea Brunner"), d.as("Karin Tobler"), d.as("Mirjam Keller"), context.Background()
	d.ok(second(d.write(andrea, d.leo, 0, finding, false)))
	same(t, "sent", d.upload(mirjam, d.leo, scan), "204")
	doc := d.read(andrea, d.leo).Documents[0].Id
	for _, name := range []string{"Sandra Wyss", "Simon Hunziker", "Claudia Schmid", "Elena Rossi", "Thomas Frei", "Marc Bühler"} {
		ctx := d.as(name)
		for what, err := range map[string]error{"reads": second(d.get(ctx, d.leo)), "writes": second(d.write(ctx, d.leo, 1, "x", true)), "agrees": d.consent(ctx, d.leo, true),
			"checks": d.check(ctx, d.leo, doc), "deletes": d.remove(ctx, d.leo, doc), "opens": third(d.open(ctx, d.leo, doc))} {
			want(t, name+" "+what, err, codes.PermissionDenied, "student")
		}
		same(t, name+" sends", d.upload(ctx, d.leo, scan), `403 {"error":"student"}`)
	}
	lukas := d.as("Lukas Meier") // the coach
	want(t, "the coach writes", second(d.write(lukas, d.leo, 1, "x", true)), codes.PermissionDenied, "student")
	same(t, "the coach sends", d.upload(lukas, d.leo, scan), `403 {"error":"student"}`)
	want(t, "the office agrees", d.consent(andrea, d.leo, true), codes.PermissionDenied, "student")
	want(t, "the mother opens", third(d.open(mirjam, d.leo, doc)), codes.PermissionDenied, "student")
	// Another guardian with custody sees that a document is there, not its name, and cannot take it back.
	d.guardian("Sandra Wyss", d.leo, true)
	sandra := d.as("Sandra Wyss")
	if x := d.read(sandra, d.leo).Documents[0]; x.Name != "" || x.Own || x.CanDelete || x.UploadedByName != "Mirjam Keller" {
		t.Errorf("another guardian reads %+v", x)
	}
	want(t, "another guardian deletes", d.remove(sandra, d.leo, doc), codes.NotFound, "document")

	for _, x := range []struct {
		field string
		err   error
	}{
		{"student_id", second(d.get(andrea, "x"))},
		{"text", second(d.write(andrea, d.leo, 1, strings.Repeat("ä", health.MaxDiagnosis+1), false))},
		{"document_id", d.check(andrea, d.leo, "x")},
		{"document_id", d.remove(andrea, d.leo, "x")},
		{"student_id", d.remove(andrea, "x", doc)},
		{"student_id", third(d.open(andrea, "x", doc))},
		{"document_id", third(d.open(andrea, d.leo, "x"))},
		{"student_ids", third(d.print(karin, &healthv1.PrintDiagnosesRequest{StudentIds: []string{"x"}}))},
		{"search", third(d.print(karin, &healthv1.PrintDiagnosesRequest{StudentIds: []string{d.leo}, Search: &commonv1.ListSearch{Text: strings.Repeat("a", 101)}}))},
		{"idempotency_key", second(d.svc.SaveDiagnosis(andrea, &healthv1.SaveDiagnosisRequest{IdempotencyKey: "x", StudentId: d.leo}))},
	} {
		want(t, x.field, x.err, codes.InvalidArgument, x.field)
	}
	want(t, "a document that is not there", d.check(andrea, d.leo, key()), codes.NotFound, "document")
	want(t, "a child who is not there", second(d.get(andrea, key())), codes.PermissionDenied, "student")
	want(t, "an old version", second(d.write(andrea, d.leo, 0, "alt", false)), codes.Aborted, "stale")

	same(t, "no person", d.upload(nobody, d.leo, scan), `401 {"error":"no_session"}`)
	same(t, "no child", d.upload(mirjam, "x", scan), `400 {"error":"request"}`)
	same(t, "no document", d.upload(mirjam, d.leo, []byte("Bericht")), `415 {"error":"type"}`)
	same(t, "too large", d.upload(mirjam, d.leo, make([]byte, documents.MaxBytes+1)), `413 {"error":"size"}`)
	r := httptest.NewRequestWithContext(mirjam, http.MethodPost, health.DocumentsPath+"?student="+d.leo, bytes.NewReader(append([]byte("%PDF-"), make([]byte, documents.MaxBytes)...)))
	r.ContentLength = -1 // nobody says how much is coming
	same(t, "too large without saying so", d.post(r), `413 {"error":"size"}`)
	for _, err := range []error{second(d.get(nobody, d.leo)), second(d.write(nobody, d.leo, 1, "x", true)), third(d.open(nobody, d.leo, doc)), third(d.list(nobody)),
		third(d.print(nobody, &healthv1.PrintDiagnosesRequest{})), second(d.svc.SaveDiagnosisSettings(nobody, &healthv1.SaveDiagnosisSettingsRequest{}))} {
		want(t, "without a session", err, codes.Unauthenticated, "no session")
	}

	d.clock.Advance(11 * time.Minute)
	for name, err := range map[string]error{
		"reading": second(d.get(andrea, d.leo)), "saving": second(d.write(andrea, d.leo, 1, "x", true)), "checking": d.check(andrea, d.leo, doc), "deleting": d.remove(andrea, d.leo, doc),
		"opening": third(d.open(andrea, d.leo, doc)), "the list": third(d.list(andrea)), "printing": third(d.print(karin, &healthv1.PrintDiagnosesRequest{})),
	} {
		want(t, name+" with an old second factor", err, codes.FailedPrecondition, "STEP_UP_REQUIRED")
	}
	same(t, "sending with an old second factor", d.upload(andrea, d.leo, scan), `403 {"error":"step_up_required"}`)
	d.ok(d.remove(mirjam, d.leo, doc)) // a guardian owes none, and it is not checked yet
	if n := strings.Count(d.entries(), "DENIED "); n < 8 {
		t.Errorf("%d refusals in the log:\n%s", n, d.entries())
	}
	d.valid()
}

// UJ-06.S87 (Go): the list and the paper: whom each one finds, and that the paper holds neither a class nor a document.
func TestDiagnoses_listAndPrint(t *testing.T) {
	t.Parallel()
	d := newDesk(t)
	andrea, karin, lukas := d.as("Andrea Brunner"), d.as("Karin Tobler"), d.as("Lukas Meier")
	mael := d.student("Mael", "Wyss")
	for _, id := range []string{d.leo, d.nora, mael} {
		d.ok(second(d.write(andrea, id, 0, finding+strings.Repeat("\nnoch eine Zeile", 70), id == d.leo)))
	}
	same(t, "the office", d.names(andrea), "Leo, Norah, Mael")
	same(t, "their coach", d.names(lukas), "Leo, Norah, Mael")
	same(t, "a teacher who is not", d.names(d.as("Simon Hunziker")), "")
	rows, without, err := d.list(andrea)
	d.ok(err)
	if len(without) != 0 || rows[0].Student.ClassName == "" || rows[0].ClassId == "" || !rows[0].DocumentsHandedIn || rows[1].DocumentsHandedIn || rows[0].Text.Text == "" {
		t.Errorf("the rows: %+v, %v", rows, without)
	}
	name, paper, err := d.print(karin, &healthv1.PrintDiagnosesRequest{StudentIds: []string{d.leo, d.nora}})
	d.ok(err)
	pages := strings.Count(paper, "Vertraulich: Gesundheitsdaten.")
	if name != "diagnosen-2026-11-18.pdf" || pages < 3 || strings.Count(paper, "18.11.2026 um 08:05") != pages {
		t.Errorf("%s: the note stands on %d pages:\n%s", name, pages, paper)
	}
	for _, x := range []string{"Keller Leo", "Keller Norah", "Legasthenie", "Auswahl: 2 von 3", "Dokumente abgegeben"} {
		if !strings.Contains(paper, x) {
			t.Errorf("the paper lacks %q", x)
		}
	}
	if n := strings.Count(paper, "noch eine Zeile"); n != 140 {
		t.Errorf("%d of 140 lines are on the paper", n)
	}
	for _, x := range []string{"Wyss", rows[0].Student.ClassName} {
		if strings.Contains(paper, x) {
			t.Errorf("the paper holds %q", x)
		}
	}
	same(t, "the audit trail", d.text(`SELECT string_agg(after_value, E'\n') FROM admin_audit_log WHERE action = 'DIAGNOSES_PRINTED'`), `{"children":2}`)
	if log := d.entries(); strings.Count(log, "EXPORT Karin Tobler/SCHOOL_ADMIN") != 2 {
		t.Errorf("the log of the print:\n%s", log)
	}
	d.ok(third(d.print(karin, &healthv1.PrintDiagnosesRequest{StudentIds: []string{d.leo}, Search: &commonv1.ListSearch{Text: "legasthenie", Ids: []string{d.leo}}})))
	same(t, "the trail of a search", d.text(`SELECT after_value FROM admin_audit_log WHERE action = 'DIAGNOSES_PRINTED' ORDER BY entry_id DESC LIMIT 1`), `{"children":1,"searched":true}`)
	level := d.text(`SELECT name FROM school_levels WHERE level_id = $1::uuid`, rows[0].LevelId)
	if _, paper, err = d.print(karin, &healthv1.PrintDiagnosesRequest{SiteId: rows[0].SiteId, LevelId: rows[0].LevelId, StudentIds: []string{d.leo}}); err != nil || !strings.Contains(paper, level) {
		t.Errorf("the title without %q: %v\n%s", level, err, paper)
	}
	want(t, "nobody chosen", third(d.print(karin, &healthv1.PrintDiagnosesRequest{})), codes.FailedPrecondition, "empty")
	want(t, "no site", third(d.print(karin, &healthv1.PrintDiagnosesRequest{SiteId: "x"})), codes.InvalidArgument, "site_id")
	want(t, "an unknown level", third(d.print(karin, &healthv1.PrintDiagnosesRequest{LevelId: key()})), codes.NotFound, "level")

	// About her own child the school admin reads what a guardian reads, and without custody only that the child is left out, on the paper too.
	d.guardian("Karin Tobler", mael, false)
	if rows, without, err = d.list(karin); err != nil || len(rows) != 2 || !slices.Equal(without, []string{"Mael Wyss"}) {
		t.Errorf("without custody: %d rows, %v, %v", len(rows), without, err)
	}
	_, paper, err = d.print(karin, &healthv1.PrintDiagnosesRequest{StudentIds: []string{d.leo, mael}})
	if err != nil || !strings.Contains(paper, "Nicht auf dieser Liste: Mael Wyss") || strings.Contains(paper, "Wyss Mael") {
		t.Errorf("the paper without her own child: %v\n%s", err, paper)
	}
	d.exec(`DELETE FROM student_diagnoses WHERE student_id = $1::uuid`, mael)
	if _, without, err = d.list(karin); err != nil || len(without) != 1 {
		t.Errorf("without a diagnosis the note tells that there is none: %v, %v", without, err)
	}
	want(t, "her own child without custody", second(d.get(karin, mael)), codes.PermissionDenied, "student")
	d.exec(`UPDATE student_guardians SET custody = true WHERE student_id = $1::uuid`, mael)
	d.exec(`UPDATE users SET roles = roles | (SELECT roles FROM users WHERE first_name = 'Mirjam') WHERE user_id = $1::uuid`, d.user("Karin Tobler"))
	karin = d.as("Karin Tobler")
	if x := d.read(karin, mael); x.CanChange || !x.CanAgree {
		t.Errorf("as a guardian she reads %+v", x)
	}
	want(t, "as a guardian she writes", second(d.write(karin, mael, 0, "x", true)), codes.PermissionDenied, "student")
	d.valid()
}

// A deputy for single coachees reads about these alone: standing in for Leo's coach makes her none of the team of his level (issue #519).
func TestDiagnoses_deputyForOneChild(t *testing.T) {
	t.Parallel()
	d := newDesk(t)
	andrea := d.as("Andrea Brunner")
	other := d.text(`SELECT e.student_id::text FROM student_enrollments e JOIN student_enrollments l USING (class_id) JOIN student_guardians sg ON sg.student_id = e.student_id AND sg.custody
		WHERE l.student_id = $1::uuid AND e.student_id <> l.student_id AND e.grade = l.grade AND e.active_period @> DATE '2026-11-18' AND l.active_period @> DATE '2026-11-18' ORDER BY 1 LIMIT 1`, d.leo)
	for _, id := range []string{d.leo, other} {
		d.ok(second(d.write(andrea, id, 0, finding, true)))
		d.exec(`INSERT INTO consents (student_id, purpose, given_by, given_at) VALUES ($1::uuid, 'DIAGNOSIS_TEAM', $2::uuid, $3)`, id, d.user("Mirjam Keller"), d.clock.Now())
	}
	simon := d.as("Simon Hunziker")
	same(t, "before", d.names(simon), "")
	d.exec(`WITH d AS (INSERT INTO coach_deputies (coach_user_id, deputy_user_id, period, set_at, selected) VALUES ($1::uuid, $2::uuid, '[2026-11-16,2026-11-20]', $3, true) RETURNING deputy_id)
		INSERT INTO coach_deputy_students (deputy_id, student_id) SELECT deputy_id, $4::uuid FROM d`, d.user("Lukas Meier"), d.user("Simon Hunziker"), d.clock.Now(), d.leo)
	same(t, "for Leo", d.names(simon), "Leo")
	want(t, "the other child of the level", second(d.get(simon, other)), codes.PermissionDenied, "student")
}

// UJ-06.S88 (Go): after the last day the school admin alone finds anything; it is deleted after the time the school set, and never without one.
func TestDiagnosis_leftAndDeleted(t *testing.T) {
	t.Parallel()
	d := newDesk(t)
	ctx := context.Background()
	andrea, karin, lukas, mirjam := d.as("Andrea Brunner"), d.as("Karin Tobler"), d.as("Lukas Meier"), d.as("Mirjam Keller")
	for _, id := range []string{d.leo, d.nora} {
		d.ok(second(d.write(andrea, id, 0, finding, false)))
		same(t, "sent", d.upload(mirjam, id, scan), "204")
		d.ok(d.consent(mirjam, id, true))
	}
	doc := d.read(karin, d.leo).Documents[0].Id
	d.exec(`DELETE FROM student_enrollments WHERE student_id = $1::uuid AND lower(active_period) >= '2026-11-18'`, d.leo)
	d.exec(`UPDATE student_enrollments SET active_period = daterange(lower(active_period), '2026-11-18') WHERE student_id = $1::uuid AND active_period @> DATE '2026-11-18'`, d.leo)
	for name, who := range map[string]context.Context{"the secretary": andrea, "the coach": lukas, "the mother": mirjam} {
		want(t, name, second(d.get(who, d.leo)), codes.PermissionDenied, "student")
		want(t, name+" opens", third(d.open(who, d.leo, doc)), codes.PermissionDenied, "student")
	}
	same(t, "the mother sends", d.upload(mirjam, d.leo, scan), `403 {"error":"student"}`)
	same(t, "the list of the secretary", d.names(andrea), "Norah (1 waiting)")
	same(t, "the list of the school admin", d.names(karin), "Leo (1 waiting) (left), Norah (1 waiting)")
	if x := d.read(karin, d.leo); x.Text.Text != finding || x.LeftOn.GetDay() != 17 || x.LeftOn.GetMonth() != 11 || x.LeftOn.GetYear() != 2026 || !x.Documents[0].CanOpen {
		t.Errorf("the school admin reads %+v", x)
	}
	if saved, err := d.write(karin, d.leo, 1, finding+"!", false); err != nil || saved.GuardiansTold {
		t.Errorf("she corrects it: %+v, %v", saved, err)
	}
	want(t, "the paper is about the children of the school", third(d.print(karin, &healthv1.PrintDiagnosesRequest{StudentIds: []string{d.leo}})), codes.FailedPrecondition, "empty")

	stored := func() string {
		return d.text(`SELECT concat_ws(' ', (SELECT count(*) FROM student_diagnoses), (SELECT count(*) FROM student_documents), (SELECT count(*) FROM consents WHERE purpose = 'DIAGNOSIS_TEAM'))`)
	}
	settings := func(years int32, version int64) error {
		return second(d.svc.SaveDiagnosisSettings(karin, &healthv1.SaveDiagnosisSettingsRequest{IdempotencyKey: key(), RowVersion: version, RetentionYears: years}))
	}
	// One year is the default of a new school; a school may also say that nothing is deleted.
	if got, err := d.svc.GetDiagnosisSettings(karin, &healthv1.GetDiagnosisSettingsRequest{}); err != nil || got.RetentionYears != 1 || got.RowVersion != 1 {
		t.Errorf("the settings of a new school: %+v, %v", got, err)
	}
	d.ok(health.DiagnosisRetention(ctx, d.pool, d.clock.Now().AddDate(1, 0, -1)))
	same(t, "a day before the year is over", stored(), "2 2 2")
	d.ok(settings(0, 1))
	d.ok(health.DiagnosisRetention(ctx, d.pool, d.clock.Now().AddDate(30, 0, 0)))
	same(t, "without a time nothing is deleted", stored(), "2 2 2")
	d.ok(settings(5, 2))
	d.ok(health.DiagnosisRetention(ctx, d.pool, d.clock.Now().AddDate(5, 0, -1)))
	same(t, "a day too early", stored(), "2 2 2")
	d.ok(health.DiagnosisRetention(ctx, d.pool, d.clock.Now().AddDate(5, 0, 0)))
	same(t, "after five years", stored(), "1 1 1")
	if n, err := d.blobs.RemoveUnused(ctx, d.pool, d.clock.Now().AddDate(5, 0, 8)); err != nil || n != 1 {
		t.Errorf("%d files went, %v", n, err)
	}
	if x := d.read(karin, d.nora); x.Text.Text != finding || len(x.Documents) != 1 {
		t.Errorf("the child who stays lost hers: %+v", x)
	}
	if !strings.Contains(d.entries(), "DELETE -/SYSTEM Leo diagnosis,diagnosis_documents RETENTION") {
		t.Errorf("the log:\n%s", d.entries())
	}

	// The settings: one save after the other.
	got, err := d.svc.GetDiagnosisSettings(karin, &healthv1.GetDiagnosisSettingsRequest{})
	d.ok(err)
	if got.RetentionYears != 5 || got.RowVersion != 3 {
		t.Errorf("the settings: %+v", got)
	}
	want(t, "an old version", settings(5, 1), codes.Aborted, "stale")
	want(t, "too long", settings(51, 3), codes.InvalidArgument, "retention_years")
	d.ok(settings(0, 3))
	d.ok(settings(0, 4)) // the same again
	same(t, "the audit trail", d.text(`SELECT string_agg(before_value || ' -> ' || after_value, ', ' ORDER BY entry_id) FROM admin_audit_log WHERE action = 'DIAGNOSIS_SETTINGS_CHANGED'`), "1 -> 0, 0 -> 5, 5 -> 0")
	d.valid()
}

// UJ-06.S88 (Go): between the first day of a school year and the last import of its classes nobody has left: whoever read goes on, a consent can be taken
// back, the parents hear of a change, and nothing runs out.
func TestDiagnosis_betweenTwoYears(t *testing.T) {
	t.Parallel()
	d := newDesk(t)
	ctx := context.Background()
	d.ok(second(d.write(d.as("Andrea Brunner"), d.leo, 0, finding, false)))
	d.ok(d.consent(d.as("Mirjam Keller"), d.leo, true))
	d.exec(`UPDATE diagnosis_settings SET retention_years = 1`)
	d.exec(`WITH y AS (INSERT INTO academic_years (name, period, released_at) VALUES ('2027/28', '[2027-08-16,2028-07-31)', '2026-08-17') RETURNING academic_year_id)
		INSERT INTO classes (academic_year_id, name) SELECT academic_year_id, 'Neue Klasse' FROM y`)
	version := int64(1)
	at := func(day string) {
		t.Helper()
		on, err := time.ParseInLocation("2006-01-02 15:04", day+" 09:00", time.UTC)
		d.ok(err)
		d.clock.Set(on)
		clear(d.sessions)
	}
	goesOn := func(when string) {
		t.Helper()
		andrea, mirjam, lukas := d.as("Andrea Brunner"), d.as("Mirjam Keller"), d.as("Lukas Meier")
		for name, who := range map[string]context.Context{"Andrea": andrea, "Mirjam": mirjam, "Lukas": lukas} {
			if x, err := d.get(who, d.leo); err != nil || x.LeftOn != nil || x.Student.ClassName == "" {
				t.Errorf("%s: %s reads %+v, %v", when, name, x, err)
			}
		}
		if got := d.names(andrea); got != "Leo" {
			t.Errorf("%s: the list of the secretary: %q", when, got)
		}
		d.ok(d.consent(mirjam, d.leo, false))
		d.ok(d.consent(mirjam, d.leo, true))
		d.exec(`DELETE FROM notifications`)
		saved, err := d.write(andrea, d.leo, version, finding+" "+when, false)
		if err != nil || !saved.GuardiansTold {
			t.Errorf("%s: saved %+v, %v", when, saved, err)
		}
		version = saved.RowVersion
		same(t, when+": told", d.told(health.KindDiagnosisChanged), "Mirjam Keller")
		d.ok(health.DiagnosisRetention(ctx, d.pool, d.clock.Now().AddDate(1, 0, 0)))
		d.read(andrea, d.leo)
	}
	at("2027-08-17")
	goesOn("without a class")
	d.exec(`INSERT INTO student_enrollments (student_id, active_period, grade, class_id) SELECT $1::uuid, '[2027-08-17,2028-07-31)', 9, class_id FROM classes WHERE name = 'Neue Klasse'`, d.nora)
	at("2027-08-25")
	andrea := d.as("Andrea Brunner")
	d.read(andrea, d.leo)
	at("2027-09-16")
	want(t, "once the year is settled", second(d.get(d.as("Andrea Brunner"), d.leo)), codes.PermissionDenied, "student")
	if x := d.read(d.as("Karin Tobler"), d.leo); x.LeftOn.GetMonth() != 7 || x.LeftOn.GetDay() != 2 {
		t.Errorf("her last day: %+v", x.LeftOn)
	}
}

// Whoever of the office reads about a child only as a guardian does never hears her ID by the live event, and after the last day only the school admins.
func TestDiagnosis_whoTheEventNames(t *testing.T) {
	t.Parallel()
	d := newDesk(t)
	karin, andrea := d.as("Karin Tobler"), d.as("Andrea Brunner")
	d.guardian("Andrea Brunner", d.leo, false)
	d.ok(second(d.write(karin, d.leo, 0, finding, false)))
	named := func() string {
		return d.text(`SELECT coalesce(string_agg(DISTINCT coalesce(u.first_name, x), ', '), '') FROM domain_events e, unnest(e.scopes) x LEFT JOIN users u ON x = 'user:' || u.user_id
			WHERE e.type = $1 AND e.entity_id = $2::uuid`, health.EventDiagnosis, d.leo)
	}
	same(t, "who hears of Leo", named(), "Karin, Lukas, Mirjam")
	d.exec(`DELETE FROM domain_events`)
	d.exec(`UPDATE student_guardians SET valid_period = daterange(lower(valid_period), '2026-11-17') WHERE student_id = $1::uuid AND guardian_id = (SELECT guardian_id FROM guardians WHERE user_id = $2::uuid)`, d.leo, d.user("Andrea Brunner"))
	d.read(andrea, d.leo)
	d.exec(`UPDATE student_enrollments SET active_period = daterange(lower(active_period), '2026-11-18') WHERE student_id = $1::uuid AND active_period @> DATE '2026-11-18'`, d.leo)
	d.ok(second(d.write(karin, d.leo, 1, finding+"!", false)))
	same(t, "after his last day", named(), "Karin")
}

// Step UJ-06.E84: a text or a document that does not open now is neither empty nor lost, and of two who save at once one is told.
//
// @UJ-06.E84
func TestDiagnosis_unreadableAndAtOnce(t *testing.T) {
	t.Parallel()
	d := newDesk(t)
	andrea, karin, mirjam := d.as("Andrea Brunner"), d.as("Karin Tobler"), d.as("Mirjam Keller")
	d.ok(second(d.write(andrea, d.leo, 0, finding, false)))
	same(t, "sent", d.upload(mirjam, d.leo, scan), "204")
	right := d.keys
	other, err := crypto.ParseKeys(strings.Replace(crypto.NewKeySpec(), "v1:", "v9:", 1))
	d.ok(err)
	d.with(other)
	got := d.read(andrea, d.leo)
	doc := got.Documents[0]
	if !got.Text.Unreadable || got.Text.Text != "" || !doc.Unreadable || doc.CanOpen || doc.Name != "" {
		t.Errorf("with another key: %+v", got)
	}
	want(t, "over a text that does not open", second(d.write(andrea, d.leo, 1, "neu", false)), codes.FailedPrecondition, "unreadable")
	want(t, "a document that does not open", third(d.open(andrea, d.leo, doc.Id)), codes.FailedPrecondition, "unreadable")
	if _, paper, err := d.print(karin, &healthv1.PrintDiagnosesRequest{StudentIds: []string{d.leo}}); err != nil || !strings.Contains(paper, "sich zurzeit nicht") {
		t.Errorf("the paper: %v\n%s", err, paper)
	}
	if !strings.Contains(d.entries(), "FAILED Andrea Brunner/SECRETARY Leo diagnosis_documents DIAGNOSIS") {
		t.Errorf("the log:\n%s", d.entries())
	}
	d.with(right)
	if got = d.read(andrea, d.leo); got.Text.Text != finding || got.Documents[0].Name != fileName {
		t.Errorf("with the key again: %+v", got)
	}

	// Two save the version both read; one of them wins. The mother takes her document back while the office checks it: one of the two happens.
	var saves, races [2]error
	var all sync.WaitGroup
	all.Go(func() { saves[0] = second(d.write(andrea, d.leo, 1, "Andrea", false)) })
	all.Go(func() { saves[1] = second(d.write(karin, d.leo, 1, "Karin", false)) })
	all.Go(func() { races[0] = d.check(andrea, d.leo, doc.Id) })
	all.Go(func() { races[1] = d.remove(mirjam, d.leo, doc.Id) })
	all.Wait()
	if (saves[0] == nil) == (saves[1] == nil) || status.Code(saves[0]) != codes.Aborted && status.Code(saves[1]) != codes.Aborted {
		t.Errorf("two at once: %v, %v", saves[0], saves[1])
	}
	if (races[0] == nil) == (races[1] == nil) {
		t.Errorf("checked and taken back: %v, %v", races[0], races[1])
	}
	d.valid()
}

// UJ-06.E83 (Go): a guardian whom a pickup restriction names reads the text and her own document, but not who else wrote, sent or agreed; staff who read
// about a child only as a guardian hear of no document.
func TestDiagnosis_restricted(t *testing.T) {
	t.Parallel()
	d := newDesk(t)
	andrea, mirjam := d.as("Andrea Brunner"), d.as("Mirjam Keller")
	d.guardian("Sandra Wyss", d.leo, true)
	sandra := d.as("Sandra Wyss")
	d.ok(second(d.write(andrea, d.leo, 0, finding, false)))
	same(t, "sent", d.upload(mirjam, d.leo, scan), "204")
	d.ok(d.consent(mirjam, d.leo, true))
	if x := d.read(sandra, d.leo); x.ChangedByName == "" || x.ConsentByName == "" || x.Documents[0].UploadedByName == "" {
		t.Errorf("without a restriction: %+v", x)
	}
	d.exec(`INSERT INTO pickup_restrictions (student_id, guardian_id, reference, valid_period, recorded_at)
		SELECT $1::uuid, guardian_id, 'KESB', daterange('2026-12-01', NULL), $3 FROM guardians WHERE user_id = $2::uuid`, d.leo, d.user("Sandra Wyss"), d.clock.Now())
	d.clock.Advance(time.Minute)
	same(t, "she sends", d.upload(sandra, d.leo, scan), "204")
	got := d.read(sandra, d.leo)
	if got.Text.Text != finding || got.ChangedByName != "" || got.ConsentByName != "" || got.Documents[0].UploadedByName != "" || got.Documents[1].UploadedByName != "Sandra Wyss" {
		t.Errorf("the restricted guardian reads %+v", got)
	}
	d.guardian("Karin Tobler", d.nora, false)
	d.as("Karin Tobler")
	d.exec(`DELETE FROM notifications`)
	same(t, "sent", d.upload(mirjam, d.nora, scan), "204")
	same(t, "told of a document about the child of the school admin", d.told(health.KindDocumentSent), "Andrea Brunner")
}
