package papers_test

import (
	"bytes"
	"context"
	"crypto/rand"
	"fmt"
	"io"
	"io/fs"
	"log/slog"
	"maps"
	"net/http"
	"net/http/httptest"
	"net/url"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"
	"uuid"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"github.com/helios57/schulkern/backend/internal/clock"
	"github.com/helios57/schulkern/backend/internal/clock/clocktest"
	"github.com/helios57/schulkern/backend/internal/core/auth"
	"github.com/helios57/schulkern/backend/internal/core/authz"
	"github.com/helios57/schulkern/backend/internal/core/blob"
	"github.com/helios57/schulkern/backend/internal/core/childdata"
	"github.com/helios57/schulkern/backend/internal/core/jobs"
	"github.com/helios57/schulkern/backend/internal/core/notify"
	"github.com/helios57/schulkern/backend/internal/core/papers"
	"github.com/helios57/schulkern/backend/internal/core/session"
	"github.com/helios57/schulkern/backend/internal/crypto"
	commonv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/common/v1"
	corev1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/core/v1"
	"github.com/helios57/schulkern/backend/internal/i18n"
	"github.com/helios57/schulkern/backend/internal/pdf/pdftest"
	"github.com/helios57/schulkern/backend/internal/testfx"
)

const (
	andrea = "Andrea Brunner"
	karin  = "Karin Tobler"
	lukas  = "Lukas Meier"
	petra  = "Petra Lang"
	mirjam = "Mirjam Keller"
	sandra = "Sandra Wyss"
	reto   = "Reto Wyss"

	missing = corev1.DocumentStatus_DOCUMENT_STATUS_MISSING
	waiting = corev1.DocumentStatus_DOCUMENT_STATUS_WAITING
	filed   = corev1.DocumentStatus_DOCUMENT_STATUS_FILED
	excused = corev1.DocumentStatus_DOCUMENT_STATUS_NOT_NEEDED
	nothing = corev1.DocumentStatus_DOCUMENT_STATUS_NONE

	fileName = "Zahnkontrolle Kinderzahnarzt.pdf"
	state    = `SELECT concat_ws(' ', (SELECT count(*) FROM student_documents WHERE removed_at IS NULL AND blocked_at IS NULL AND checked_at IS NOT NULL), (SELECT count(*) FROM student_documents),
		(SELECT count(*) FROM student_document_marks), (SELECT count(*) FROM notifications), (SELECT count(*) FROM audit.entries), (SELECT count(*) FROM domain_events),
		(SELECT count(*) FROM processed_commands), (SELECT sum(row_version) FROM document_kinds), (SELECT count(*) FROM document_kinds), (SELECT count(*) FROM document_warnings),
		(SELECT count(*) FROM admin_audit_log), (SELECT count(*) FROM staff_documents), (SELECT count(*) FROM staff_documents WHERE checked_at IS NOT NULL),
		(SELECT count(*) FROM staff_documents WHERE removed_at IS NOT NULL OR blocked_at IS NOT NULL), (SELECT count(*) FROM staff_document_marks), (SELECT count(*) FROM staff_document_warnings))`
)

var scan = []byte("%PDF-1.7 Kinderzahnarzt " + strings.Repeat("Kontrolle ", 20000))

type site struct {
	t                 *testing.T
	pool              *pgxpool.Pool
	clock             *clocktest.FakeClock
	keys              *crypto.Keys
	blobs             *blob.Store
	svc               *papers.Service
	mux               *http.ServeMux
	sessions          map[string]string
	leo, nora, mael   string
	contract, dentist string
	dir               string
}

// newSite is the school on Wednesday 2026-11-18, 08:05, with the kinds of the start template.
func newSite(t *testing.T) *site {
	t.Helper()
	keys, err := crypto.ParseKeys(crypto.NewKeySpec())
	if err != nil {
		t.Fatal(err)
	}
	s := &site{t: t, pool: testfx.NewPool(t), clock: clocktest.NewFakeClock(time.Date(2026, 11, 18, 8, 5, 0, 0, clock.Zurich)), keys: keys, sessions: map[string]string{}, dir: t.TempDir()}
	if s.blobs, err = blob.Open(s.dir); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = s.blobs.Close() })
	s.on(s.pool, keys)
	s.leo, s.nora, s.mael = s.student("Leo", "Keller"), s.student("Norah", "Keller"), s.student("Mael", "Wyss")
	s.contract, s.dentist = s.kindID("Vertrag"), s.kindID("Zahnarztbestätigung")
	return s
}

func (s *site) on(pool *pgxpool.Pool, keys *crypto.Keys) {
	dir := &childdata.Directory{}
	dir.AddFiles(func(_ context.Context, _ pgx.Tx, _ time.Time, p session.Principal, id string) (childdata.Kept, error) {
		if id != s.leo {
			return childdata.Kept{}, nil
		}
		return childdata.Kept{About: "diagnoses", Count: 2, Waiting: 1, Newest: time.Date(2026, 10, 1, 0, 0, 0, 0, time.UTC)}, nil
	})
	s.svc = papers.NewService(pool, s.clock, slog.New(slog.NewTextHandler(io.Discard, nil)), keys, s.blobs, dir, func() {}).
		WithPerson(func(r *http.Request) (session.Principal, bool) { return session.PrincipalFrom(r.Context()) })
	s.mux = http.NewServeMux()
	s.svc.Routes(s.mux.Handle)
}

func (s *site) text(sql string, args ...any) (v string) {
	s.t.Helper()
	if err := s.pool.QueryRow(context.Background(), sql, args...).Scan(&v); err != nil {
		s.t.Fatalf("%s: %v", sql, err)
	}
	return v
}

func (s *site) exec(sql string, args ...any) {
	s.t.Helper()
	if _, err := s.pool.Exec(context.Background(), sql, args...); err != nil {
		s.t.Fatalf("%s: %v", sql, err)
	}
}

func (s *site) student(first, last string) string {
	return s.text(`SELECT student_id::text FROM students WHERE first_name = $1 AND last_name = $2`, first, last)
}

func (s *site) kindID(name string) string {
	return s.text(`SELECT kind_id::text FROM document_kinds WHERE name = $1`, name)
}

func (s *site) user(name string) string {
	return s.text(`SELECT user_id::text FROM users WHERE first_name || ' ' || last_name = $1`, name)
}

// as is a person with a session, whose second factor she gave when she first came.
func (s *site) as(name string) context.Context {
	s.t.Helper()
	ctx, id := context.Background(), s.user(name)
	var roles int32
	if err := s.pool.QueryRow(ctx, `SELECT roles_at(user_id, roles, $2) FROM users WHERE user_id = $1::uuid`, id, s.clock.Now()).Scan(&roles); err != nil {
		s.t.Fatal(err)
	}
	if s.sessions[name] == "" {
		hash := make([]byte, 64)
		_, _ = rand.Read(hash)
		s.sessions[name] = s.text(`INSERT INTO auth_sessions (user_id, session_hash, session_expires_at, refresh_hash, refresh_expires_at, generation, method, created_at, last_seen_at, second_factor_at)
			VALUES ($1::uuid, $2, $4::timestamptz + interval '15 minutes', $3, $4::timestamptz + interval '3 years', 1, 'MAGIC_LINK', $4, $4, $4) RETURNING session_id::text`,
			id, hash[:32], hash[32:], s.clock.Now())
		s.exec(`UPDATE users SET status = 'ACTIVE' WHERE user_id = $1::uuid`, id)
		s.exec(`INSERT INTO auth_passkeys (user_id, credential_id, public_key, sign_count, backup_eligible, backup_state, label, created_at)
			VALUES ($1::uuid, $2, '\x01', 0, false, false, 'Handy', $3)`, id, hash[:16], s.clock.Now())
	}
	return session.WithPrincipal(ctx, session.Principal{UserID: id, SessionID: s.sessions[name], Roles: authz.Role(roles)})
}

// renew is everybody giving her second factor again.
func (s *site) renew() { s.exec(`UPDATE auth_sessions SET second_factor_at = $1`, s.clock.Now()) }

// at sets the clock; whoever comes afterwards signs in again.
func (s *site) at(y int, m time.Month, d int) {
	s.clock.Set(time.Date(y, m, d, 9, 0, 0, 0, clock.Zurich))
	clear(s.sessions)
}

func (s *site) guardian(name, student string, custody, infoOnly bool) {
	s.t.Helper()
	id := s.user(name)
	s.exec(`UPDATE users SET roles = roles | $2 WHERE user_id = $1::uuid`, id, int32(authz.RoleGuardian))
	s.exec(`INSERT INTO guardians (user_id, created_at, updated_at) SELECT $1::uuid, $2, $2 WHERE NOT EXISTS (SELECT 1 FROM guardians WHERE user_id = $1::uuid)`, id, s.clock.Now())
	s.exec(`INSERT INTO student_guardians (student_id, guardian_id, custody, academic_view, billing, pickup, consent_authority, info_only, valid_period)
		SELECT $1::uuid, guardian_id, $3, $3, false, false, $3, $4, daterange('2026-08-01', NULL) FROM guardians WHERE user_id = $2::uuid`,
		student, id, custody, infoOnly)
}

func key() string { return uuid.New().String() }

func want(t *testing.T, what string, err error, code codes.Code, message string) {
	t.Helper()
	if status.Code(err) != code || code != codes.OK && status.Convert(err).Message() != message {
		t.Errorf("%s: %v, want %s %q", what, err, code, message)
	}
}

func (s *site) ok(what string, err error) {
	s.t.Helper()
	if err != nil {
		s.t.Fatalf("%s: %v", what, err)
	}
}

func (s *site) eq(what string, got, want any) {
	s.t.Helper()
	if fmt.Sprint(got) != fmt.Sprint(want) {
		s.t.Errorf("%s: %q, want %q", what, fmt.Sprint(got), fmt.Sprint(want))
	}
}

// send uploads as somebody; it returns the status and the code of a refusal.
func (s *site) send(who, student, kind, more string, data []byte) string {
	s.t.Helper()
	return s.post(httptest.NewRequestWithContext(s.as(who), http.MethodPost, papers.Path+"?student="+student+"&kind="+kind+more, bytes.NewReader(data)))
}

func (s *site) post(r *http.Request) string {
	r.Header.Set(papers.NameHeader, url.PathEscape(fileName))
	w := httptest.NewRecorder()
	s.mux.ServeHTTP(w, r)
	return strings.TrimSpace(fmt.Sprint(w.Code, " ", w.Body))
}

func (s *site) mustSend(who, student, kind, more string) string {
	s.t.Helper()
	// One after the other, so the last one is the newest.
	s.clock.Advance(time.Millisecond)
	s.eq("sending", s.send(who, student, kind, more, scan), "204")
	return s.text(`SELECT document_id::text FROM student_documents ORDER BY uploaded_at DESC, document_id DESC LIMIT 1`)
}

func (s *site) get(who, student string) (*corev1.PersonDocuments, error) {
	out, err := s.svc.GetDocuments(s.as(who), &corev1.GetDocumentsRequest{StudentId: student})
	return out.GetDocuments(), err
}

// state is a kind of a child as somebody reads it; nil for one that does not stand there.
func (s *site) state(who, student, kind string) *corev1.DocumentState {
	s.t.Helper()
	all, err := s.get(who, student)
	s.ok("reading", err)
	for _, x := range all.States {
		if x.KindId == kind {
			return x
		}
	}
	return nil
}

func (s *site) stands(what, who, student, kind string, want corev1.DocumentStatus) *corev1.DocumentState {
	s.t.Helper()
	x := s.state(who, student, kind)
	if x.GetStatus() != want {
		s.t.Errorf("%s: %v, want %v", what, x.GetStatus(), want)
	}
	return x
}

func (s *site) check(who, student, id string) error {
	_, err := s.svc.CheckDocument(s.as(who), &corev1.CheckDocumentRequest{IdempotencyKey: key(), StudentId: student, DocumentId: id})
	return err
}

func (s *site) giveBack(who, student, id, remark string) error {
	_, err := s.svc.ReturnDocument(s.as(who), &corev1.ReturnDocumentRequest{IdempotencyKey: key(), StudentId: student, DocumentId: id, Remark: remark})
	return err
}

func (s *site) remove(who, student, id string) error {
	_, err := s.svc.DeleteDocument(s.as(who), &corev1.DeleteDocumentRequest{IdempotencyKey: key(), StudentId: student, DocumentId: id})
	return err
}

func (s *site) settle(who, student, id string, restore bool) error {
	_, err := s.svc.SettleDeletedDocument(s.as(who), &corev1.SettleDeletedDocumentRequest{IdempotencyKey: key(), StudentId: student, DocumentId: id, Restore: restore})
	return err
}

func (s *site) correct(who, student, id, to, reason string) error {
	_, err := s.svc.CorrectDocument(s.as(who), &corev1.CorrectDocumentRequest{IdempotencyKey: key(), StudentId: student, DocumentId: id, To: to, Reason: reason})
	return err
}

func (s *site) mark(who, student, kind string, m corev1.DocumentMark, reason string, on, until *commonv1.LocalDate) error {
	_, err := s.svc.SetDocumentMark(s.as(who), &corev1.SetDocumentMarkRequest{IdempotencyKey: key(), StudentId: student, KindId: kind, Mark: m, Reason: reason, Day: on, ValidUntil: until})
	return err
}

type pieces[T any] struct {
	grpc.ServerStream
	ctx context.Context
	got []*T
}

func (p *pieces[T]) Context() context.Context { return p.ctx }
func (p *pieces[T]) Send(x *T) error          { p.got = append(p.got, x); return nil }

func whole[T interface{ GetPiece() *corev1.DocumentPiece }](got []T) (name string, data []byte) {
	for _, x := range got {
		name += x.GetPiece().GetFileName()
		data = append(data, x.GetPiece().GetData()...)
	}
	return name, data
}

func (s *site) open(who, student, id string) (string, []byte, error) {
	out := &pieces[corev1.OpenDocumentResponse]{ctx: s.as(who)}
	err := s.svc.OpenDocument(&corev1.OpenDocumentRequest{StudentId: student, DocumentId: id}, out)
	name, data := whole(out.got)
	return name, data, err
}

func (s *site) opens(who, student, id string) error {
	_, _, err := s.open(who, student, id)
	return err
}

func (s *site) openLetter(who, kind string) (string, []byte, error) {
	out := &pieces[corev1.OpenDocumentLetterResponse]{ctx: s.as(who)}
	err := s.svc.OpenDocumentLetter(&corev1.OpenDocumentLetterRequest{KindId: kind}, out)
	name, data := whole(out.got)
	return name, data, err
}

func (s *site) list(who string) (*corev1.ListDocumentStatesResponse, error) {
	out := &pieces[corev1.ListDocumentStatesResponse]{ctx: s.as(who)}
	err := s.svc.ListDocumentStates(&corev1.ListDocumentStatesRequest{}, out)
	all := &corev1.ListDocumentStatesResponse{}
	for i, p := range out.got {
		if i == 0 {
			all.Kinds, all.Head = p.Kinds, p.Head
		}
		all.People = append(all.People, p.People...)
	}
	return all, err
}

// row are the marks of a child in the list: "Vertrag=2 …".
func (s *site) row(who, student string) string {
	s.t.Helper()
	all, err := s.list(who)
	s.ok("the list", err)
	for _, p := range all.People {
		if p.StudentId == student {
			var out []string
			for _, m := range p.Marks {
				out = append(out, fmt.Sprintf("%s=%d%s", all.Kinds[m.Kind].Name, m.Status, strings.Join(m.EarlierYears, "")))
			}
			return strings.Join(out, " ")
		}
	}
	return "nobody"
}

func (s *site) kind(id string) *corev1.DocumentKind {
	s.t.Helper()
	all, err := s.svc.GetDocumentSettings(s.as(karin), &corev1.GetDocumentSettingsRequest{})
	s.ok("the kinds", err)
	for _, k := range all.Kinds {
		if k.KindId == id {
			return k
		}
	}
	s.t.Fatalf("no kind %s", id)
	return nil
}

func (s *site) save(k *corev1.DocumentKind) (*corev1.DocumentKind, error) {
	out, err := s.svc.SaveDocumentKind(s.as(karin), &corev1.SaveDocumentKindRequest{IdempotencyKey: key(), Kind: k})
	return out.GetKind(), err
}

// change changes a kind that exists.
func (s *site) change(id string, how func(k *corev1.DocumentKind)) *corev1.DocumentKind {
	s.t.Helper()
	k := s.kind(id)
	how(k)
	out, err := s.save(k)
	s.ok("changing a kind", err)
	return out
}

func newKind(name string) *corev1.DocumentKind {
	years := int32(1)
	return &corev1.DocumentKind{Name: name, Required: true, Frequency: corev1.DocumentFrequency_DOCUMENT_FREQUENCY_ONCE, WarnDays: 60, Bin: true,
		Office: corev1.DocumentOffice_DOCUMENT_OFFICE_CHECKS, KeptYears: &years}
}

func (s *site) add(k *corev1.DocumentKind) string {
	s.t.Helper()
	out, err := s.save(k)
	s.ok("adding a kind", err)
	return out.KindId
}

func (s *site) told(kind string) string {
	return s.text(`SELECT coalesce(string_agg(u.first_name, ',' ORDER BY u.first_name), '') FROM notifications n JOIN users u USING (user_id) WHERE n.kind = $1`, kind)
}

func (s *site) forget() { s.exec(`DELETE FROM notifications`) }

// orphans are the files on the disk that nobody names and the clean-up does not know.
func (s *site) orphans() string {
	s.t.Helper()
	known := " " + s.text(`SELECT concat_ws(' ', (SELECT string_agg(file_key, ' ') FROM unused_files), (SELECT string_agg(file_sha256, ' ') FROM student_documents),
		(SELECT string_agg(file_sha256, ' ') FROM staff_documents), (SELECT string_agg(notice_sha256, ' ') FROM document_kinds))`) + " "
	var out []string
	s.ok("the files", filepath.WalkDir(s.dir, func(path string, d fs.DirEntry, err error) error {
		if err == nil && !d.IsDir() && len(d.Name()) == 64 && !strings.Contains(known, " "+d.Name()+" ") {
			out = append(out, d.Name())
		}
		return err
	}))
	return strings.Join(out, " ")
}

// letterFile puts the file behind the letter of a kind.
func (s *site) letterFile(who, kind string) string {
	return s.post(httptest.NewRequestWithContext(s.as(who), http.MethodPost, papers.LetterPath+"?kind="+kind, bytes.NewReader(scan)))
}

func date(y, m, d int32) *commonv1.LocalDate { return &commonv1.LocalDate{Year: y, Month: m, Day: d} }

// logged are the entries of the access log, oldest first.
func (s *site) logged() string {
	return s.text(`SELECT coalesce(string_agg(e.action || ' ' || coalesce(u.first_name, '-') || ' ' || st.first_name || ' ' || e.purpose, E'\n' ORDER BY e.entry_no), '')
		FROM audit.entries e LEFT JOIN users u ON u.user_id = e.actor_id JOIN students st USING (student_id)`)
}

// morning runs the job of a day.
func (s *site) morning(y int, m time.Month, d int) {
	s.t.Helper()
	s.at(y, m, d)
	r := jobs.NewRunner(s.pool, s.clock, slog.New(slog.NewTextHandler(io.Discard, nil)))
	s.ok("the job", s.svc.RegisterJobs(context.Background(), r))
	s.exec(`UPDATE background_jobs SET run_at = $1 WHERE kind = $2 AND status = 'QUEUED'`, s.clock.Now(), papers.JobDaily)
	_, err := r.RunDue(context.Background())
	s.ok("running it", err)
}

// UJ-17.S200, S201: the family sends, the office checks or sends back, everybody concerned hears of it without the name of a kind, and the log has each look.
func TestDocuments_fromTheFamilyToTheOffice(t *testing.T) {
	t.Parallel()
	s := newSite(t)
	x := s.stands("at first", mirjam, s.leo, s.dentist, missing)
	if !x.MaySend || x.MayMark || !x.Required {
		t.Errorf("what she may: %+v", x)
	}
	s.eq("nothing to log without a document", s.logged(), "")
	id := s.mustSend(mirjam, s.leo, s.dentist, "&day=2020-01-01")
	s.eq("the office hears of it", s.told(papers.KindSent), "Andrea")
	x = s.stands("it waits", mirjam, s.leo, s.dentist, waiting)
	if d := x.Documents[0]; d.FileName != fileName || !d.MayOpen || !d.MayDelete || d.MayCheck || d.DatedOn.Year != 2026 || !d.Current {
		t.Errorf("her document: %+v", d)
	}
	all, err := s.svc.ListMyDocuments(s.as(mirjam), &corev1.ListMyDocumentsRequest{})
	if err != nil || len(all.People) != 2 || all.People[0].Name != "Leo Keller" || all.People[0].Elsewhere[0].Count != 2 {
		t.Errorf("her children: %v, %v", all, err)
	}
	name, data, err := s.open(andrea, s.leo, id)
	if err != nil || name != fileName || !bytes.Equal(data, scan) {
		t.Errorf("the office opens %q, %d bytes, %v", name, len(data), err)
	}
	want(t, "without a remark", s.giveBack(andrea, s.leo, id, " "), codes.InvalidArgument, "remark")
	s.ok("sent back", s.giveBack(andrea, s.leo, id, "Die zweite Seite fehlt"))
	s.eq("told", s.told(papers.KindReturned), "Mirjam")
	x = s.stands("missing again", mirjam, s.leo, s.dentist, missing)
	s.eq("she reads why", x.Remark, "Die zweite Seite fehlt")
	want(t, "gone", s.opens(andrea, s.leo, id), codes.NotFound, "document")

	id = s.mustSend(mirjam, s.leo, s.dentist, "")
	if x = s.state(mirjam, s.leo, s.dentist); x.Remark != "" {
		t.Errorf("the remark is over: %q", x.Remark)
	}
	s.ok("checked", s.check(andrea, s.leo, id))
	s.ok("twice is no harm", s.check(karin, s.leo, id))
	x = s.stands("filed", mirjam, s.leo, s.dentist, filed)
	if x.Documents[0].MayDelete {
		t.Error("she takes back what is checked")
	}
	want(t, "taking it back", s.remove(mirjam, s.leo, id), codes.FailedPrecondition, "checked")
	want(t, "sending back what is checked", s.giveBack(andrea, s.leo, id, "x"), codes.FailedPrecondition, "checked")

	// The office files itself: checked at once, dated as she says.
	s.mustSend(andrea, s.leo, s.contract, "&day=2026-08-01")
	x = s.stands("filed by the office", mirjam, s.leo, s.contract, filed)
	s.eq("the day", x.Documents[0].DatedOn.Month, 8)
	s.eq("who in the office stays unnamed for the family", x.Documents[0].UploadedBy, "")
	s.eq("a day to come", s.send(andrea, s.leo, s.contract, "&day=2026-11-19", scan), `400 {"error":"day"}`)

	for _, line := range []string{"CREATE Mirjam Leo DOCUMENT_SENT", "READ Andrea Leo DOCUMENT_OPENED", "DELETE Andrea Leo DOCUMENT_RETURNED", "UPDATE Andrea Leo DOCUMENT_CHECKED", "READ Mirjam Leo SCHOOL_DOCUMENTS"} {
		if !strings.Contains(s.logged(), line) {
			t.Errorf("the log misses %q:\n%s", line, s.logged())
		}
	}
	for _, secret := range []string{"Kinderzahnarzt", "zweite Seite"} {
		s.eq("in clear: "+secret, s.text(`SELECT (SELECT count(*) FROM student_documents d WHERE d::text LIKE '%' || $1 || '%' OR position(encode(convert_to($1, 'UTF8'), 'hex') IN d::text) > 0)
			+ (SELECT count(*) FROM student_document_marks d WHERE d::text LIKE '%' || $1 || '%' OR position(encode(convert_to($1, 'UTF8'), 'hex') IN d::text) > 0) || ''`, secret), "0")
	}
	s.eq("no word about a kind in a live event", s.text(`SELECT count(*)::text FROM domain_events WHERE position(convert_to('Zahn', 'UTF8') IN payload) > 0`), "0")
}

// UJ-17.E200: who may not see a document gets the same answer as for one that does not exist, on every way.
//
// @UJ-17.E200
func TestDocuments_rights(t *testing.T) {
	t.Parallel()
	s := newSite(t)
	// Every refusal stands in the log, whatever its answer is; the same one again only a minute later.
	refusal := func(what, entry string, try func() error, code codes.Code, message string) {
		t.Helper()
		s.clock.Advance(time.Minute)
		before := strings.Count(s.logged(), "\n"+entry)
		want(t, what, try(), code, message)
		if after := strings.Count(s.logged(), "\n"+entry); after != before+1 {
			t.Errorf("%s: %q stands in the log %d times, then %d times", what, entry, before, after)
		}
		s.renew()
	}
	id := s.mustSend(mirjam, s.leo, s.dentist, "")
	own := s.add(func() *corev1.DocumentKind {
		k := newKind("Notiz der Schule")
		k.Internal, k.CoachReads = true, true
		return k
	}())
	secret := s.mustSend(karin, s.leo, own, "")
	try := func(who, student string) []error {
		_, err := s.get(who, student)
		return []error{err, s.opens(who, student, id), s.check(who, student, id), s.giveBack(who, student, id, "x"), s.remove(who, student, id), s.settle(who, student, id, true),
			s.correct(who, student, id, "", "x"), s.mark(who, student, s.dentist, corev1.DocumentMark_DOCUMENT_MARK_NOT_NEEDED, "x", nil, nil)}
	}
	for _, who := range []string{sandra, petra} {
		for i, err := range try(who, s.leo) {
			want(t, fmt.Sprint(who, " ", i), err, codes.PermissionDenied, "student")
		}
		s.eq(who+" sends", s.send(who, s.leo, s.dentist, "", scan), `403 {"error":"student"}`)
	}
	want(t, "nobody at all", try(karin, key())[0], codes.PermissionDenied, "student")
	if !strings.Contains(s.logged(), "DENIED Sandra Leo DOCUMENT_SENT") {
		t.Errorf("the refused upload:\n%s", s.logged())
	}

	// The coach reads what the kind opens to her, and does nothing with it.
	mine, err := s.get(lukas, s.leo)
	if err != nil || len(mine.States) != 1 || mine.States[0].KindId != own || mine.States[0].Documents[0].MayDelete || mine.States[0].MaySend {
		t.Fatalf("the coach reads %+v, %v", mine, err)
	}
	s.ok("he opens it", s.opens(lukas, s.leo, secret))
	refusal("not another one", "DENIED Lukas Leo DOCUMENT_OPENED", func() error { return s.opens(lukas, s.leo, id) }, codes.NotFound, "document")
	refusal("nor removes it", "DENIED Lukas Leo DOCUMENT_REMOVED", func() error { return s.remove(lukas, s.leo, id) }, codes.NotFound, "document")
	refusal("he checks", "DENIED Lukas Leo DOCUMENT_CHECKED", func() error { return s.check(lukas, s.leo, secret) }, codes.PermissionDenied, "student")
	refusal("he removes", "DENIED Lukas Leo DOCUMENT_REMOVED", func() error { return s.remove(lukas, s.leo, secret) }, codes.PermissionDenied, "student")
	s.eq("he sends", s.send(lukas, s.leo, own, "", scan), `403 {"error":"student"}`)

	// The family never learns of what is internal.
	if x := s.state(mirjam, s.leo, own); x != nil {
		t.Errorf("the family reads %+v", x)
	}
	refusal("opening it", "DENIED Mirjam Leo DOCUMENT_OPENED", func() error { return s.opens(mirjam, s.leo, secret) }, codes.NotFound, "document")
	refusal("removing it", "DENIED Mirjam Leo DOCUMENT_REMOVED", func() error { return s.remove(mirjam, s.leo, secret) }, codes.NotFound, "document")
	s.eq("sending one", s.send(mirjam, s.leo, own, "", scan), `403 {"error":"student"}`)
	want(t, "checking her own", s.check(mirjam, s.leo, id), codes.PermissionDenied, "student")
	want(t, "restoring", s.settle(mirjam, s.leo, id, true), codes.PermissionDenied, "student")
	want(t, "blocking", s.correct(andrea, s.leo, id, "", "x"), codes.PermissionDenied, "student")

	// What the secretariat may is a setting of the kind.
	s.change(own, func(k *corev1.DocumentKind) { k.Office = corev1.DocumentOffice_DOCUMENT_OFFICE_READS })
	s.ok("she reads", s.opens(andrea, s.leo, secret))
	want(t, "and no more", s.remove(andrea, s.leo, secret), codes.PermissionDenied, "student")
	s.change(own, func(k *corev1.DocumentKind) { k.Office = corev1.DocumentOffice_DOCUMENT_OFFICE_NONE })
	office := func(what, student, name, id string) {
		t.Helper()
		refusal(what+": opening", "DENIED Andrea "+name+" DOCUMENT_OPENED", func() error { return s.opens(andrea, student, id) }, codes.NotFound, "document")
		refusal(what+": checking", "DENIED Andrea "+name+" DOCUMENT_CHECKED", func() error { return s.check(andrea, student, id) }, codes.NotFound, "document")
		refusal(what+": giving back", "DENIED Andrea "+name+" DOCUMENT_RETURNED", func() error { return s.giveBack(andrea, student, id, "x") }, codes.NotFound, "document")
		refusal(what+": deleting", "DENIED Andrea "+name+" DOCUMENT_REMOVED", func() error { return s.remove(andrea, student, id) }, codes.NotFound, "document")
	}
	office("a kind she does not see", s.leo, "Leo", secret)
	// What is not there is no access to anything.
	was := strings.Count(s.logged(), "DENIED")
	s.clock.Advance(time.Minute)
	for i, err := range []error{s.opens(andrea, s.leo, key()), s.check(andrea, s.leo, key()), s.giveBack(andrea, s.leo, key(), "x"), s.remove(andrea, s.leo, key())} {
		want(t, fmt.Sprint("nothing there ", i), err, codes.NotFound, "document")
	}
	s.eq("no entry", strings.Count(s.logged(), "DENIED"), was)
	s.renew()
	if strings.Contains(s.row(andrea, s.leo), "Notiz") || !strings.Contains(s.row(karin, s.leo), "Notiz") {
		t.Errorf("the list: %s / %s", s.row(andrea, s.leo), s.row(karin, s.leo))
	}

	// The team of the level, when the kind is opened to it.
	s.change(own, func(k *corev1.DocumentKind) { k.CoachReads, k.TeamReads = false, true })
	s.ok("a teacher of his level", s.opens(lukas, s.leo, secret))

	// Whoever is a guardian of the child is nothing more: also in the office.
	s.guardian(karin, s.mael, true, false)
	s.guardian(andrea, s.nora, false, true)
	karins := s.mustSend(sandra, s.mael, s.dentist, "")
	want(t, "the leadership checks her own child", s.check(karin, s.mael, karins), codes.PermissionDenied, "student")
	if s.row(karin, s.mael) != "nobody" || s.row(andrea, s.mael) == "nobody" || s.row(andrea, s.nora) != "nobody" {
		t.Error("the list shows somebody her own child")
	}
	want(t, "for information only", try(andrea, s.nora)[0], codes.PermissionDenied, "student")

	// Whom a pickup restriction names learns nothing, and hears nothing.
	s.exec(`INSERT INTO pickup_restrictions (student_id, guardian_id, reference, valid_period, recorded_at)
		SELECT $1::uuid, guardian_id, 'KESB 1', daterange('2026-11-01', NULL), $3 FROM guardians WHERE user_id = $2::uuid`, s.mael, s.user(reto), s.clock.Now())
	s.forget()
	s.ok("sent back", s.giveBack(andrea, s.mael, karins, "unlesbar"))
	s.eq("who hears", s.told(papers.KindReturned), "Karin,Sandra")
	want(t, "he reads", try(reto, s.mael)[0], codes.PermissionDenied, "student")
	if mine, err := s.svc.ListMyDocuments(s.as(reto), &corev1.ListMyDocumentsRequest{}); err != nil || len(mine.People) != 0 {
		t.Errorf("his children: %v, %v", mine, err)
	}

	// After the last day the archive is closed to the secretariat.
	elin := s.student("Elin", "Bucher")
	contract := s.mustSend(andrea, elin, s.contract, "")
	s.exec(`UPDATE student_enrollments SET active_period = daterange(lower(active_period), '2026-11-18') WHERE student_id = $1::uuid AND active_period @> DATE '2026-11-18'`, elin)
	office("the archive of a child who left", elin, "Elin", contract)

	// The staff give their second factor again after ten minutes; a guardian is not asked.
	s.clock.Advance(11 * time.Minute)
	want(t, "opening", s.opens(andrea, s.leo, id), codes.FailedPrecondition, auth.StepUpRequired)
	want(t, "checking", s.check(andrea, s.leo, id), codes.FailedPrecondition, auth.StepUpRequired)
	s.eq("sending", s.send(andrea, s.leo, s.dentist, "", scan), `403 {"error":"step_up_required"}`)
	_, err = s.save(newKind("Zu spät"))
	want(t, "a setting", err, codes.FailedPrecondition, auth.StepUpRequired)
	s.ok("the mother", s.opens(mirjam, s.leo, id))
}

// UJ-17.E204: what is needed when: once, each school year, every few years, until a day; on paper; not needed; and what is for whom.
//
// @UJ-17.E204
func TestDocuments_whatIsMissing(t *testing.T) {
	t.Parallel()
	s := newSite(t)
	os := s.text(`SELECT level_id::text FROM school_levels WHERE grade_to >= 10 ORDER BY grade_from LIMIT 1`)
	upper := s.add(func() *corev1.DocumentKind {
		k := newKind("Praktikumsvertrag")
		k.Scope = &corev1.DocumentScope{LevelIds: []string{os}, ClassNames: []string{"3./4. Klasse"}}
		return k
	}())
	s.stands("a class of it", mirjam, s.leo, upper, missing)
	s.stands("a level of it", mirjam, s.nora, upper, missing)
	s.change(upper, func(k *corev1.DocumentKind) { k.Scope = &corev1.DocumentScope{Grades: []int32{10}} })
	if s.state(mirjam, s.leo, upper) != nil {
		t.Error("the grade is another one")
	}
	s.stands("her grade", mirjam, s.nora, upper, missing)
	s.change(upper, func(k *corev1.DocumentKind) {
		k.Scope = &corev1.DocumentScope{OnlyPeople: true, StudentIds: []string{s.mael}}
	})
	if s.state(mirjam, s.nora, upper) != nil {
		t.Error("it is for Mael alone")
	}
	s.stands("him", sandra, s.mael, upper, missing)

	// Every five years, with the reminder sixty days before.
	five := s.add(func() *corev1.DocumentKind {
		k := newKind("Impfausweis")
		k.Frequency, k.EveryYears, k.PaperOk = corev1.DocumentFrequency_DOCUMENT_FREQUENCY_YEARS, 5, true
		return k
	}())
	want(t, "no day", s.mark(andrea, s.leo, five, corev1.DocumentMark_DOCUMENT_MARK_PAPER, "", nil, nil), codes.InvalidArgument, "day")
	want(t, "tomorrow", s.mark(andrea, s.leo, five, corev1.DocumentMark_DOCUMENT_MARK_PAPER, "", date(2026, 11, 19), nil), codes.InvalidArgument, "day")
	s.ok("on paper, too old", s.mark(andrea, s.leo, five, corev1.DocumentMark_DOCUMENT_MARK_PAPER, "", date(2021, 11, 18), nil))
	x := s.stands("over since yesterday", mirjam, s.leo, five, missing)
	if !x.RunningOut || x.EndsOn.Day != 17 {
		t.Errorf("it ended on %v", x.EndsOn)
	}
	s.ok("a newer one", s.mark(andrea, s.leo, five, corev1.DocumentMark_DOCUMENT_MARK_PAPER, "", date(2021, 12, 1), nil))
	if x = s.stands("it holds", mirjam, s.leo, five, filed); !x.RunningOut || x.PaperOn.Year != 2021 {
		t.Errorf("it runs out soon: %+v", x)
	}
	s.ok("taken back", s.mark(andrea, s.leo, five, corev1.DocumentMark_DOCUMENT_MARK_UNSPECIFIED, "", nil, nil))
	s.stands("the older one stays", mirjam, s.leo, five, missing)
	want(t, "a kind that needs a file", s.mark(andrea, s.leo, s.dentist, corev1.DocumentMark_DOCUMENT_MARK_PAPER, "", date(2026, 11, 1), nil), codes.FailedPrecondition, "no_paper")

	// Until a day that stands on it.
	until := s.add(func() *corev1.DocumentKind {
		k := newKind("Aufenthaltsbewilligung")
		k.Frequency, k.PaperOk = corev1.DocumentFrequency_DOCUMENT_FREQUENCY_UNTIL, true
		return k
	}())
	s.eq("without the day", s.send(mirjam, s.leo, until, "", scan), `400 {"error":"day"}`)
	s.eq("no day", s.send(mirjam, s.leo, until, "&until=morgen", scan), `400 {"error":"day"}`)
	id := s.mustSend(mirjam, s.leo, until, "&until=2027-06-30")
	s.ok("checked", s.check(andrea, s.leo, id))
	if x = s.stands("it holds", mirjam, s.leo, until, filed); x.RunningOut || x.EndsOn.Month != 6 {
		t.Errorf("until: %+v", x)
	}
	want(t, "paper without the day", s.mark(andrea, s.leo, until, corev1.DocumentMark_DOCUMENT_MARK_PAPER, "", date(2026, 11, 1), nil), codes.InvalidArgument, "valid_until")

	// Not needed, for one child.
	want(t, "without a reason", s.mark(andrea, s.leo, s.contract, corev1.DocumentMark_DOCUMENT_MARK_NOT_NEEDED, "", nil, nil), codes.InvalidArgument, "reason")
	want(t, "no such kind", s.mark(andrea, s.leo, key(), corev1.DocumentMark_DOCUMENT_MARK_NOT_NEEDED, "x", nil, nil), codes.NotFound, "kind")
	s.ok("not needed", s.mark(andrea, s.leo, s.contract, corev1.DocumentMark_DOCUMENT_MARK_NOT_NEEDED, "Vertrag mit der Gemeinde", nil, nil))
	s.stands("the family", mirjam, s.leo, s.contract, excused)
	s.eq("the office reads why", s.state(karin, s.leo, s.contract).Reason, "Vertrag mit der Gemeinde")
	s.eq("the family too", s.state(mirjam, s.leo, s.contract).Reason, "Vertrag mit der Gemeinde")
	s.ok("needed after all", s.mark(andrea, s.leo, s.contract, corev1.DocumentMark_DOCUMENT_MARK_UNSPECIFIED, "", nil, nil))
	s.stands("missing", mirjam, s.leo, s.contract, missing)

	// Only if there is one, and switched off: nothing is missing, and what lies there stays.
	s.change(s.contract, func(k *corev1.DocumentKind) { k.Required = false })
	s.stands("only if there is one", mirjam, s.leo, s.contract, nothing)
	s.mustSend(andrea, s.leo, s.contract, "")
	s.change(s.contract, func(k *corev1.DocumentKind) { k.Required, k.Stopped = true, true })
	s.stands("what lies there", mirjam, s.leo, s.contract, filed)
	if s.state(mirjam, s.nora, s.contract) != nil {
		t.Error("switched off, it is asked for")
	}

	// The next school year needs the certificate again; the one of last year stays.
	id = s.mustSend(andrea, s.leo, s.dentist, "")
	s.eq("this year", s.row(andrea, s.leo), "Aufenthaltsbewilligung=4 Impfausweis=2 Vertrag=4 Zahnarztbestätigung=4")
	s.exec(`WITH y AS (INSERT INTO academic_years (name, period, released_at) VALUES ('2027/28', '[2027-08-16,2028-07-31)', '2026-08-17') RETURNING academic_year_id),
		c AS (INSERT INTO classes (academic_year_id, name) SELECT academic_year_id, 'Neue Klasse' FROM y RETURNING class_id)
		INSERT INTO student_enrollments (student_id, active_period, grade, class_id) SELECT $1::uuid, '[2027-08-16,2028-07-31)', 6, class_id FROM c`, s.leo)
	s.at(2027, 8, 20)
	s.eq("next year", s.row(andrea, s.leo), "Aufenthaltsbewilligung=22026/27 Impfausweis=2 Vertrag=42026/27 Zahnarztbestätigung=22026/27")
	x = s.stands("needed again", mirjam, s.leo, s.dentist, missing)
	if len(x.Documents) != 1 || x.Documents[0].DocumentId != id || x.Documents[0].Current {
		t.Errorf("last year's: %+v", x.Documents)
	}
}

// UJ-17.E203: deleted, restored, deleted for good, archived, filed for the wrong child, and after somebody has left.
//
// @UJ-17.E203
func TestDocuments_deletedAndKept(t *testing.T) {
	t.Parallel()
	s := newSite(t)
	ctx := context.Background()
	id := s.mustSend(mirjam, s.leo, s.dentist, "")
	s.ok("her own, before the check", s.remove(mirjam, s.leo, id))
	want(t, "it is gone for good", s.settle(karin, s.leo, id, true), codes.NotFound, "document")

	id = s.mustSend(mirjam, s.leo, s.dentist, "")
	s.forget()
	s.ok("the office deletes", s.remove(andrea, s.leo, id))
	s.eq("she who sent it hears", s.told(papers.KindRemoved), "Mirjam")
	s.stands("it counts no more", andrea, s.leo, s.dentist, missing)
	want(t, "the office finds it", s.opens(andrea, s.leo, id), codes.NotFound, "document")
	if x := s.state(karin, s.leo, s.dentist).Documents[0]; x.InBinUntil.Month != 12 || x.InBinUntil.Day != 18 || x.MayDelete || x.Current {
		t.Errorf("the bin: %+v", x)
	}
	want(t, "deleted already", s.remove(karin, s.leo, id), codes.NotFound, "document")
	want(t, "correcting out of the bin", s.correct(karin, s.leo, id, "", "x"), codes.NotFound, "document")
	want(t, "the office restores", s.settle(andrea, s.leo, id, true), codes.PermissionDenied, "student")
	s.ok("restored", s.settle(karin, s.leo, id, true))
	s.ok("again", s.remove(andrea, s.leo, id))
	s.ok("the night of the day that stands there", papers.Maintain(ctx, s.pool, s.clock.Now().AddDate(0, 0, 30)))
	s.ok("it opens still", s.opens(karin, s.leo, id))
	s.ok("the night after", papers.Maintain(ctx, s.pool, s.clock.Now().AddDate(0, 0, 31)))
	s.eq("nothing is left", s.text(`SELECT count(*)::text FROM student_documents`), "0")
	s.eq("its file waits to be cleaned up", s.text(`SELECT (count(*) >= 1)::text FROM unused_files`), "true")
	id = s.mustSend(andrea, s.leo, s.dentist, "")
	s.ok("deleted", s.remove(andrea, s.leo, id))
	s.ok("for good at once", s.settle(karin, s.leo, id, false))
	s.eq("gone", s.text(`SELECT count(*)::text FROM student_documents`), "0")

	// An archive: nobody deletes, and the kind keeps it so while there are documents.
	kept := s.mustSend(andrea, s.leo, s.contract, "")
	want(t, "an archived one", s.remove(karin, s.leo, kept), codes.FailedPrecondition, "archived")
	k := s.kind(s.contract)
	k.Archive, k.Bin = false, true
	_, err := s.save(k)
	want(t, "no archive any more", err, codes.FailedPrecondition, "archived")

	// Filed for the wrong child: to the right one, or blocked.
	want(t, "without a reason", s.correct(karin, s.leo, kept, s.nora, ""), codes.InvalidArgument, "reason")
	want(t, "to himself", s.correct(karin, s.leo, kept, s.leo, "x"), codes.InvalidArgument, "to")
	want(t, "to nobody", s.correct(karin, s.leo, kept, key(), "x"), codes.PermissionDenied, "student")
	s.ok("moved", s.correct(karin, s.leo, kept, s.nora, "Schwester"))
	s.stands("not his", karin, s.leo, s.contract, missing)
	x := s.stands("hers", mirjam, s.nora, s.contract, filed)
	if name, data, err := s.open(mirjam, s.nora, x.Documents[0].DocumentId); err != nil || name != fileName || !bytes.Equal(data, scan) {
		t.Errorf("it opens as hers: %q, %v", name, err)
	}
	moved := x.Documents[0].DocumentId
	s.ok("blocked", s.correct(karin, s.nora, moved, "", "Gehört niemandem hier"))
	want(t, "nobody but the leadership", s.opens(mirjam, s.nora, moved), codes.NotFound, "document")
	want(t, "nor the office", s.opens(andrea, s.nora, moved), codes.NotFound, "document")
	s.stands("it counts no more", karin, s.nora, s.contract, missing)
	s.ok("she opens it", s.opens(karin, s.nora, moved))
	s.ok("and takes it back", s.settle(karin, s.nora, moved, true))
	s.stands("it counts", mirjam, s.nora, s.contract, filed)
	s.eq("the reasons are in the log", s.text(`SELECT string_agg(DISTINCT reason, ',' ORDER BY reason) FROM audit.entries WHERE purpose = 'DOCUMENT_CORRECTED'`), "Gehört niemandem hier,Schwester")

	// She leaves: the family reads nothing more, the secretariat no archive, and after the years of the kind it is gone.
	dentist := s.mustSend(andrea, s.nora, s.dentist, "")
	forever := s.add(func() *corev1.DocumentKind { k := newKind("Zeugnis"); k.KeptYears = nil; return k }())
	s.mustSend(andrea, s.nora, forever, "")
	s.exec(`UPDATE student_enrollments SET active_period = daterange(lower(active_period), '2026-12-01') WHERE student_id = $1::uuid AND active_period @> DATE '2026-11-18'`, s.nora)
	s.at(2026, 12, 2)
	_, err = s.get(mirjam, s.nora)
	want(t, "the family", err, codes.PermissionDenied, "student")
	all, err := s.get(andrea, s.nora)
	if err != nil || !all.Left || len(all.States) != 2 {
		t.Errorf("the office reads %+v, %v", all, err)
	}
	want(t, "the archive", s.opens(andrea, s.nora, moved), codes.NotFound, "document")
	s.ok("the leadership", s.opens(karin, s.nora, moved))
	s.eq("the list has her no more", s.row(karin, s.nora), "nobody")
	s.ok("a day too early", papers.Maintain(ctx, s.pool, time.Date(2027, 11, 30, 4, 0, 0, 0, clock.Zurich)))
	s.ok("still there", s.opens(karin, s.nora, dentist))
	s.ok("after a year", papers.Maintain(ctx, s.pool, time.Date(2027, 12, 1, 4, 0, 0, 0, clock.Zurich)))
	s.eq("the contract stays longer", s.text(`SELECT string_agg(k.name, ',' ORDER BY k.name) FROM student_documents JOIN document_kinds k USING (kind_id)`), "Vertrag,Zeugnis")
	s.ok("the day before ten years", papers.Maintain(ctx, s.pool, time.Date(2036, 11, 30, 4, 0, 0, 0, clock.Zurich)))
	s.eq("still both", s.text(`SELECT string_agg(k.name, ',' ORDER BY k.name) FROM student_documents JOIN document_kinds k USING (kind_id)`), "Vertrag,Zeugnis")
	s.ok("after ten years", papers.Maintain(ctx, s.pool, time.Date(2036, 12, 1, 4, 0, 0, 0, clock.Zurich)))
	s.eq("what stays for ever", s.text(`SELECT string_agg(k.name, ',' ORDER BY k.name) FROM student_documents JOIN document_kinds k USING (kind_id)`), "Zeugnis")
	if !strings.Contains(s.logged(), "DELETE - Norah RETENTION") {
		t.Errorf("the log:\n%s", s.logged())
	}
}

// UJ-17.S202: the letter of a kind: the hint on its day, one click for everybody, reminders only for whoever is missing, and what is missing after the deadline.
func TestDocuments_letter(t *testing.T) {
	t.Parallel()
	s := newSite(t)
	s.change(s.dentist, func(k *corev1.DocumentKind) {
		k.Scope = &corev1.DocumentScope{OnlyPeople: true, StudentIds: []string{s.leo, s.nora, s.mael}}
		k.Letter = &corev1.DocumentLetter{Text: "Bitte bis Weihnachten.", SendOn: date(2026, 11, 20), DueOn: date(2026, 12, 11), RemindDays: 7}
	})
	letterFile := func(who, kind string, data []byte) string {
		return s.post(httptest.NewRequestWithContext(s.as(who), http.MethodPost, papers.LetterPath+"?kind="+kind, bytes.NewReader(data)))
	}
	s.eq("the office changes the file", letterFile(andrea, s.dentist, scan), `403 {"error":"student"}`)
	s.eq("a Word file", letterFile(karin, s.dentist, []byte("PK\x03\x04 Word")), `415 {"error":"type"}`)
	s.eq("no kind", letterFile(karin, "x", scan), `400 {"error":"request"}`)
	s.eq("another kind", letterFile(karin, key(), scan), `400 {"error":"request"}`)
	s.eq("the file", letterFile(karin, s.dentist, scan), "204")
	send := func(who string) (int32, error) {
		out, err := s.svc.SendDocumentLetter(s.as(who), &corev1.SendDocumentLetterRequest{IdempotencyKey: key(), KindId: s.dentist})
		return out.GetPeople(), err
	}
	_, _, err := s.openLetter(mirjam, s.dentist)
	want(t, "before it is sent", err, codes.NotFound, "kind")
	s.ok("not needed from Mael", s.mark(andrea, s.mael, s.dentist, corev1.DocumentMark_DOCUMENT_MARK_NOT_NEEDED, "zieht weg", nil, nil))

	s.morning(2026, 11, 19)
	s.eq("a day before", s.told(papers.KindDue), "")
	s.morning(2026, 11, 20)
	s.morning(2026, 11, 21)
	s.eq("once", s.told(papers.KindDue), "Andrea")
	n, err := send(andrea)
	s.ok("sent", err)
	s.eq("to whom it is missing from", n, 2)
	s.eq("one notice for each child", s.told(papers.KindLetter), "Mirjam,Mirjam")
	_, err = send(karin)
	want(t, "twice", err, codes.FailedPrecondition, "sent")
	x := s.state(mirjam, s.leo, s.dentist)
	s.eq("she reads it", x.LetterText+x.LetterFile, "Bitte bis Weihnachten."+fileName)
	name, data, err := s.openLetter(mirjam, s.dentist)
	if err != nil || name != fileName || !bytes.Equal(data, scan) {
		t.Errorf("the file of the letter: %q, %v", name, err)
	}
	_, _, err = s.openLetter(petra, s.dentist)
	want(t, "a teacher", err, codes.NotFound, "kind")

	s.mustSend(andrea, s.nora, s.dentist, "")
	s.morning(2026, 11, 27)
	s.eq("too early", s.told(papers.KindReminder), "")
	s.morning(2026, 11, 28)
	s.morning(2026, 11, 29)
	s.eq("only Leo's mother", s.told(papers.KindReminder), "Mirjam")
	s.morning(2026, 12, 11)
	s.eq("the deadline holds that day", s.told(papers.KindOverdue), "")
	s.morning(2026, 12, 12)
	s.morning(2026, 12, 13)
	s.eq("after it", s.told(papers.KindOverdue), "Andrea")

	// The next school year has its letter again, a year later.
	s.exec(`WITH y AS (INSERT INTO academic_years (name, period, released_at) VALUES ('2027/28', '[2027-08-16,2028-07-31)', '2026-08-17') RETURNING academic_year_id),
		c AS (INSERT INTO classes (academic_year_id, name) SELECT academic_year_id, 'Neue Klasse' FROM y RETURNING class_id)
		INSERT INTO student_enrollments (student_id, active_period, grade, class_id) SELECT $1::uuid, '[2027-08-16,2028-07-31)', 6, class_id FROM c`, s.leo)
	s.forget()
	s.morning(2027, 8, 20)
	l := s.kind(s.dentist).Letter
	if l.SentAt != nil || l.SendOn.Year != 2027 || l.DueOn.Year != 2027 || s.told(papers.KindDue) != "" {
		t.Errorf("the letter of the next year: %+v", l)
	}
	s.morning(2027, 11, 20)
	s.eq("the hint again", s.told(papers.KindDue), "Andrea")
	s.change(s.dentist, func(k *corev1.DocumentKind) { k.Letter.SendOn, k.Letter.DueOn, k.Letter.RemindDays = nil, nil, 0 })
	_, err = send(andrea)
	want(t, "without a day", err, codes.FailedPrecondition, "no_letter")
	k := s.kind(s.dentist)
	out, err := s.svc.SaveDocumentKind(s.as(karin), &corev1.SaveDocumentKindRequest{IdempotencyKey: key(), Kind: k, RemoveLetterFile: true})
	if err != nil || out.Kind.Letter.FileName != "" {
		t.Errorf("without the file: %v, %v", out, err)
	}
}

// UJ-17.E202: what runs out: the family and the office hear of it once.
//
// @UJ-17.E202
func TestDocuments_runningOut(t *testing.T) {
	t.Parallel()
	s := newSite(t)
	id := s.add(func() *corev1.DocumentKind {
		k := newKind("Aufenthaltsbewilligung")
		k.Frequency, k.WarnDays = corev1.DocumentFrequency_DOCUMENT_FREQUENCY_UNTIL, 30
		return k
	}())
	s.mustSend(andrea, s.leo, id, "&until=2027-01-20")
	s.morning(2026, 12, 20)
	s.eq("31 days before", s.told(papers.KindExpires), "")
	s.morning(2026, 12, 21)
	s.morning(2026, 12, 22)
	s.eq("the family", s.told(papers.KindExpires), "Mirjam")
	s.eq("the office", s.told(papers.KindEnding), "Andrea")
}

// UJ-17.S203: the settings, and what they refuse.
func TestDocuments_settings(t *testing.T) {
	t.Parallel()
	s := newSite(t)
	all, err := s.svc.GetDocumentSettings(s.as(karin), &corev1.GetDocumentSettingsRequest{})
	if err != nil || len(all.Kinds) != 6 || !slices.Contains(all.ClassNames, "OS 7/8") || len(all.Levels) == 0 {
		t.Fatalf("the start template: %v, %v", all, err)
	}
	if k := all.Kinds[0]; k.Name != "Vertrag" || !k.Archive || k.Bin || k.Frequency != corev1.DocumentFrequency_DOCUMENT_FREQUENCY_ONCE {
		t.Errorf("the contract: %+v", k)
	}
	// Contracts ten years, as long as a claim out of them lives as a rule, everything else one year; the school changes both.
	years := map[string]int32{}
	for _, k := range all.Kinds {
		years[k.Name] = k.GetKeptYears()
	}
	if want := map[string]int32{"Vertrag": 10, "Zahnarztbestätigung": 1, "Arbeitsvertrag": 10, "Diplome": 1, "Strafregisterauszug": 1, "Erste-Hilfe-Diplom": 1}; !maps.Equal(years, want) {
		t.Errorf("the years after leaving: %v, want %v", years, want)
	}
	tooMany, negative := int32(51), int32(-1)
	for field, how := range map[string]func(k *corev1.DocumentKind){
		"name":        func(k *corev1.DocumentKind) { k.Name = "  " },
		"kind_id":     func(k *corev1.DocumentKind) { k.KindId = "x" },
		"frequency":   func(k *corev1.DocumentKind) { k.Frequency = 0 },
		"office":      func(k *corev1.DocumentKind) { k.Office = 9 },
		"every_years": func(k *corev1.DocumentKind) { k.Frequency = corev1.DocumentFrequency_DOCUMENT_FREQUENCY_YEARS },
		"warn_days":   func(k *corev1.DocumentKind) { k.WarnDays = 0 },
		"bin":         func(k *corev1.DocumentKind) { k.Archive = true },
		"kept_years":  func(k *corev1.DocumentKind) { k.KeptYears = &tooMany },
		"scope":       func(k *corev1.DocumentKind) { k.Scope = &corev1.DocumentScope{OnlyPeople: true} },
		"notice_text": func(k *corev1.DocumentKind) { k.Letter = &corev1.DocumentLetter{Text: strings.Repeat("x", 2001)} },
		"send_on":     func(k *corev1.DocumentKind) { k.Letter = &corev1.DocumentLetter{SendOn: date(2026, 2, 30)} },
		"due_on":      func(k *corev1.DocumentKind) { k.Letter = &corev1.DocumentLetter{DueOn: date(2026, 2, 3)} },
		"remind_days": func(k *corev1.DocumentKind) { k.Letter = &corev1.DocumentLetter{RemindDays: 3} },
	} {
		k := newKind("Neu")
		how(k)
		_, err := s.save(k)
		if status.Code(err) != codes.InvalidArgument || !strings.Contains(status.Convert(err).Message(), field) {
			t.Errorf("%s: %v", field, err)
		}
	}
	for what, sc := range map[string]*corev1.DocumentScope{"no ID": {SiteIds: []string{"x"}}, "no site": {SiteIds: []string{key()}}, "no grade": {Grades: []int32{13}}, "no class": {ClassNames: []string{""}}} {
		k := newKind("Neu")
		k.Scope = sc
		_, err := s.save(k)
		want(t, what, err, codes.InvalidArgument, "scope")
	}
	k := newKind("Neu")
	k.KeptYears = &negative
	_, err = s.save(k)
	want(t, "years", err, codes.InvalidArgument, "kept_years")
	_, err = s.save(newKind("VERTRAG"))
	want(t, "the name of another", err, codes.AlreadyExists, "name")
	k = s.kind(s.dentist)
	s.change(s.dentist, func(k *corev1.DocumentKind) { k.Name = "Zahnarzt" })
	_, err = s.save(k)
	want(t, "over a newer one", err, codes.Aborted, "stale")
	k = newKind("Neu")
	k.KindId = key()
	_, err = s.save(k)
	want(t, "one that is gone", err, codes.NotFound, "kind")

	remove := func(id string) error {
		_, err := s.svc.RemoveDocumentKind(s.as(karin), &corev1.RemoveDocumentKindRequest{IdempotencyKey: key(), KindId: id})
		return err
	}
	s.ok("a note", s.mark(andrea, s.leo, s.dentist, corev1.DocumentMark_DOCUMENT_MARK_NOT_NEEDED, "x", nil, nil))
	want(t, "with a note", remove(s.dentist), codes.FailedPrecondition, "in_use")
	want(t, "none", remove(key()), codes.NotFound, "kind")
	want(t, "no ID", remove("x"), codes.InvalidArgument, "kind_id")
	level := all.Levels[0].Id
	s.change(s.contract, func(k *corev1.DocumentKind) { k.Scope = &corev1.DocumentScope{LevelIds: []string{level}} })
	uses, err := papers.Uses{}.ListUses(context.Background(), s.pool, s.clock.Now())
	if err != nil || uses.Levels[level] != 1 || len(uses.Sites) != 0 {
		t.Errorf("the level is in use: %v, %v", uses, err)
	}
	s.eq("with a file", s.post(httptest.NewRequestWithContext(s.as(karin), http.MethodPost, papers.LetterPath+"?kind="+s.contract, bytes.NewReader(scan))), "204")
	s.ok("removed", remove(s.contract))
	s.eq("the trail", s.text(`SELECT count(*)::text FROM admin_audit_log WHERE action = 'DOCUMENT_KIND_CHANGED'`), "3")
}

// UJ-17.S202: the list on paper is the one on the page, never with somebody's own child.
func TestDocuments_print(t *testing.T) {
	t.Parallel()
	s := newSite(t)
	s.mustSend(andrea, s.leo, s.dentist, "")
	print := func(req *corev1.ExportDocumentStatesRequest) (string, error) {
		out, err := s.svc.ExportDocumentStates(s.as(andrea), req)
		if err != nil {
			return "", err
		}
		return string(pdftest.Plain(out.Pdf)), nil
	}
	ids := []string{s.leo, s.nora, s.mael}
	paper, err := print(&corev1.ExportDocumentStatesRequest{Ids: ids, Status: missing})
	s.ok("printing", err)
	for _, x := range []string{"Keller Leo", "Vertrag: fehlt noch", "Wyss Mael"} {
		if !strings.Contains(paper, x) {
			t.Errorf("the paper misses %q:\n%s", x, paper)
		}
	}
	if strings.Contains(paper, "abgegeben") {
		t.Errorf("only what is missing:\n%s", paper)
	}
	s.guardian(andrea, s.mael, true, false)
	paper, err = print(&corev1.ExportDocumentStatesRequest{Ids: ids, KindId: s.dentist})
	s.ok("printing", err)
	if strings.Contains(paper, "Mael") || strings.Contains(paper, "Vertrag") || !strings.Contains(paper, "abgegeben") {
		t.Errorf("one kind:\n%s", paper)
	}
	_, err = print(&corev1.ExportDocumentStatesRequest{Ids: ids, Status: 9})
	want(t, "a status", err, codes.InvalidArgument, "status")
	_, err = print(&corev1.ExportDocumentStatesRequest{Ids: ids, KindId: "x"})
	want(t, "a kind", err, codes.InvalidArgument, "kind")
	_, err = print(&corev1.ExportDocumentStatesRequest{Search: &commonv1.ListSearch{Text: strings.Repeat("x", 500)}})
	if status.Code(err) != codes.InvalidArgument {
		t.Errorf("a search: %v", err)
	}
}

// UJ-17.E201: files that are none, too large or broken, and keys that do not open: nothing half stands there and nothing is lost.
//
// @UJ-17.E201
func TestDocuments_uploadsAndKeys(t *testing.T) {
	t.Parallel()
	s := newSite(t)
	s.eq("a Word file", s.send(mirjam, s.leo, s.dentist, "", []byte("PK\x03\x04 Word")), `415 {"error":"type"}`)
	s.eq("no child", s.send(mirjam, "x", s.dentist, "", scan), `400 {"error":"request"}`)
	s.eq("no kind", s.send(mirjam, s.leo, "x", "", scan), `400 {"error":"request"}`)
	s.eq("another kind", s.send(mirjam, s.leo, key(), "", scan), `403 {"error":"student"}`)
	big := httptest.NewRequestWithContext(s.as(mirjam), http.MethodPost, papers.Path+"?student="+s.leo+"&kind="+s.dentist, bytes.NewReader(scan))
	big.ContentLength = 1 << 30
	s.eq("too large", s.post(big), `413 {"error":"size"}`)
	endless := httptest.NewRequestWithContext(s.as(mirjam), http.MethodPost, papers.Path+"?student="+s.leo+"&kind="+s.dentist, io.MultiReader(bytes.NewReader(scan), io.LimitReader(rand.Reader, 21<<20)))
	endless.ContentLength = -1
	s.eq("too large, and it does not say so", s.post(endless), `413 {"error":"size"}`)
	s.eq("nobody", s.post(httptest.NewRequest(http.MethodPost, papers.Path, nil)), `401 {"error":"no_session"}`)
	odd := httptest.NewRequestWithContext(s.as(mirjam), http.MethodPost, papers.Path, nil)
	odd.Header.Set(papers.NameHeader, "%zz")
	w := httptest.NewRecorder()
	s.mux.ServeHTTP(w, odd)
	s.eq("a broken name", w.Code, 400)
	foreign := httptest.NewRequestWithContext(s.as(mirjam), http.MethodPost, papers.Path+"?student="+s.leo+"&kind="+s.dentist, bytes.NewReader(scan))
	foreign.Header.Set("Sec-Fetch-Site", "cross-site")
	if got := s.post(foreign); !strings.HasPrefix(got, "403") {
		t.Errorf("another site: %s", got)
	}
	s.eq("nothing stands there", s.text(`SELECT count(*)::text FROM student_documents`), "0")

	id := s.mustSend(mirjam, s.leo, s.dentist, "")
	s.ok("a note", s.mark(andrea, s.leo, s.contract, corev1.DocumentMark_DOCUMENT_MARK_NOT_NEEDED, "zieht weg", nil, nil))
	right := s.keys
	other, err := crypto.ParseKeys(strings.Replace(crypto.NewKeySpec(), "v1:", "v9:", 1))
	s.ok("another key", err)
	s.on(s.pool, other)
	if x := s.state(andrea, s.leo, s.dentist).Documents[0]; !x.Unreadable || x.MayOpen || x.FileName != "" {
		t.Errorf("with another key: %+v", x)
	}
	want(t, "opening it", s.opens(andrea, s.leo, id), codes.FailedPrecondition, "unreadable")
	want(t, "moving it", s.correct(karin, s.leo, id, s.nora, "x"), codes.FailedPrecondition, "unreadable")
	s.on(s.pool, right)
	s.ok("with the key again", s.opens(andrea, s.leo, id))
	s.eq("the reason too", s.state(andrea, s.leo, s.contract).Reason, "zieht weg")

	// The mother takes it back while the office checks it: one of the two happens.
	var races [2]error
	var all sync.WaitGroup
	a, m := s.as(andrea), s.as(mirjam)
	all.Go(func() {
		_, races[0] = s.svc.CheckDocument(a, &corev1.CheckDocumentRequest{IdempotencyKey: key(), StudentId: s.leo, DocumentId: id})
	})
	all.Go(func() {
		_, races[1] = s.svc.DeleteDocument(m, &corev1.DeleteDocumentRequest{IdempotencyKey: key(), StudentId: s.leo, DocumentId: id})
	})
	all.Wait()
	if (races[0] == nil) == (races[1] == nil) {
		t.Errorf("checked and taken back: %v, %v", races[0], races[1])
	}
}

// Whatever statement of a call fails, the answer is INTERNAL and nothing half done stays.
func TestDocuments_everyStatementFails(t *testing.T) {
	t.Parallel()
	s := newSite(t)
	pool, cut := testfx.Faulty(t, s.pool)
	s.change(s.dentist, func(k *corev1.DocumentKind) {
		k.Letter = &corev1.DocumentLetter{SendOn: date(2026, 11, 18)}
		k.Scope = &corev1.DocumentScope{OnlyPeople: true, StudentIds: []string{s.leo}}
	})
	id := s.mustSend(mirjam, s.leo, s.dentist, "")
	second := s.mustSend(mirjam, s.leo, s.dentist, "")
	third := s.mustSend(mirjam, s.leo, s.dentist, "")
	s.add(newKind("Ausweis"))
	s.on(pool, s.keys)
	a, k, m := s.as(andrea), s.as(karin), s.as(mirjam)
	kind := s.kind(s.dentist)
	years := newKind("Neu")
	unused := s.kindID("Ausweis")
	for _, x := range []struct {
		what string
		do   func() error
	}{
		{"GetDocumentSettings", func() error { _, err := s.svc.GetDocumentSettings(k, &corev1.GetDocumentSettingsRequest{}); return err }},
		{"SaveDocumentKind", func() error {
			_, err := s.svc.SaveDocumentKind(k, &corev1.SaveDocumentKindRequest{IdempotencyKey: key(), Kind: kind})
			return err
		}},
		{"SaveDocumentKind, new", func() error {
			_, err := s.svc.SaveDocumentKind(k, &corev1.SaveDocumentKindRequest{IdempotencyKey: key(), Kind: years})
			return err
		}},
		{"GetDocuments", func() error {
			_, err := s.svc.GetDocuments(a, &corev1.GetDocumentsRequest{StudentId: s.leo})
			return err
		}},
		{"ListMyDocuments", func() error { _, err := s.svc.ListMyDocuments(m, &corev1.ListMyDocumentsRequest{}); return err }},
		{"ListDocumentStates", func() error {
			return s.svc.ListDocumentStates(&corev1.ListDocumentStatesRequest{}, &pieces[corev1.ListDocumentStatesResponse]{ctx: a})
		}},
		{"OpenDocument", func() error {
			return s.svc.OpenDocument(&corev1.OpenDocumentRequest{StudentId: s.leo, DocumentId: id}, &pieces[corev1.OpenDocumentResponse]{ctx: a})
		}},
		{"SendDocumentLetter", func() error {
			_, err := s.svc.SendDocumentLetter(a, &corev1.SendDocumentLetterRequest{IdempotencyKey: key(), KindId: s.dentist})
			return err
		}},
		{"SetDocumentMark", func() error {
			_, err := s.svc.SetDocumentMark(a, &corev1.SetDocumentMarkRequest{IdempotencyKey: key(), StudentId: s.leo, KindId: s.contract, Mark: corev1.DocumentMark_DOCUMENT_MARK_NOT_NEEDED, Reason: "x"})
			return err
		}},
		{"CheckDocument", func() error {
			_, err := s.svc.CheckDocument(a, &corev1.CheckDocumentRequest{IdempotencyKey: key(), StudentId: s.leo, DocumentId: id})
			return err
		}},
		{"ReturnDocument", func() error {
			_, err := s.svc.ReturnDocument(a, &corev1.ReturnDocumentRequest{IdempotencyKey: key(), StudentId: s.leo, DocumentId: second, Remark: "x"})
			return err
		}},
		{"DeleteDocument", func() error {
			_, err := s.svc.DeleteDocument(a, &corev1.DeleteDocumentRequest{IdempotencyKey: key(), StudentId: s.leo, DocumentId: third})
			return err
		}},
		{"SettleDeletedDocument", func() error {
			_, err := s.svc.SettleDeletedDocument(k, &corev1.SettleDeletedDocumentRequest{IdempotencyKey: key(), StudentId: s.leo, DocumentId: third, Restore: true})
			return err
		}},
		{"CorrectDocument, blocked", func() error { return s.correct(karin, s.leo, id, "", "falsch abgelegt") }},
		{"CorrectDocument, moved", func() error { return s.correct(karin, s.leo, id, s.nora, "falsch abgelegt") }},
		{"RemoveDocumentKind", func() error {
			_, err := s.svc.RemoveDocumentKind(k, &corev1.RemoveDocumentKindRequest{IdempotencyKey: key(), KindId: unused})
			return err
		}},
		{"POST " + papers.Path, func() error { return refused(s.send(mirjam, s.leo, s.contract, "", scan)) }},
		{"POST " + papers.LetterPath, func() error { return refused(s.letterFile(karin, s.dentist)) }},
	} {
		cut.EveryStatement(t, s.pool, x.what, state, x.do)
	}
}

// refused is an upload that the server could not keep, as an error.
func refused(answer string) error {
	if answer != "204" {
		return inside(fmt.Errorf("%s", answer))
	}
	return nil
}

// inside is a failure of what no client asked for, as a call would answer with it.
func inside(err error) error {
	if err == nil {
		return nil
	}
	return status.Error(codes.Internal, err.Error())
}

// The job of the morning and the deletion of the night leave nothing half done.
func TestDocuments_everyStatementOfTheNightFails(t *testing.T) {
	t.Parallel()
	s := newSite(t)
	pool, cut := testfx.Faulty(t, s.pool)
	s.change(s.dentist, func(k *corev1.DocumentKind) {
		k.Letter = &corev1.DocumentLetter{SendOn: date(2026, 11, 18)}
		k.Scope = &corev1.DocumentScope{OnlyPeople: true, StudentIds: []string{s.leo}}
	})
	five := s.add(func() *corev1.DocumentKind {
		k := newKind("Impfausweis")
		k.Frequency, k.EveryYears, k.PaperOk = corev1.DocumentFrequency_DOCUMENT_FREQUENCY_YEARS, 5, true
		return k
	}())
	s.ok("runs out soon", s.mark(andrea, s.leo, five, corev1.DocumentMark_DOCUMENT_MARK_PAPER, "", date(2021, 12, 1), nil))
	const queued = `SELECT concat_ws(' ', (SELECT count(*) FROM notifications), (SELECT count(*) FROM document_warnings), (SELECT count(*) FROM document_kinds WHERE hinted_on IS NOT NULL),
		(SELECT count(*) FROM document_kinds WHERE overdue_on IS NOT NULL), (SELECT count(*) FROM document_kinds WHERE reminded_on IS NOT NULL), (SELECT count(*) FROM background_jobs))`
	daily := func() error { return inside(papers.Daily(s.svc, context.Background())) }
	s.on(pool, s.keys)
	cut.EveryStatement(t, s.pool, "the hint", queued, daily)
	s.change(s.dentist, func(k *corev1.DocumentKind) { k.Letter.DueOn, k.Letter.RemindDays = date(2026, 12, 1), 3 })
	_, err := s.svc.SendDocumentLetter(s.as(andrea), &corev1.SendDocumentLetterRequest{IdempotencyKey: key(), KindId: s.dentist})
	s.ok("the letter", err)
	s.at(2026, 11, 23)
	cut.EveryStatement(t, s.pool, "the reminder", queued, daily)
	s.at(2026, 12, 2)
	cut.EveryStatement(t, s.pool, "overdue", queued, daily)

	id := s.mustSend(andrea, s.leo, s.dentist, "")
	s.ok("deleted", s.remove(andrea, s.leo, id))
	s.exec(`UPDATE student_enrollments SET active_period = daterange(lower(active_period), '2026-12-03') WHERE student_id = $1::uuid AND active_period @> '2026-12-03'::date`, s.leo)
	s.at(2028, 1, 10)
	cut.EveryStatement(t, s.pool, "the night", state, func() error { return inside(papers.Maintain(context.Background(), pool, s.clock.Now())) })
	s.eq("nothing is left", s.text(`SELECT (SELECT count(*) FROM student_documents WHERE student_id = $1::uuid) || ' ' || (SELECT count(*) FROM student_document_marks WHERE student_id = $1::uuid)`, s.leo), "0 0")
}

// Every notice has a text in every language, and none names the kind of a document.
func TestDocuments_notices(t *testing.T) {
	t.Parallel()
	notices, topics := notify.NewRegistry(), &notify.Topics{}
	papers.Register(notices, topics)
	about := []string{papers.KindSent, papers.KindReturned, papers.KindRemoved, papers.KindLetter, papers.KindReminder, papers.KindExpires, papers.KindDue, papers.KindOverdue, papers.KindEnding}
	for _, kind := range about {
		about = append(about, papers.OfTeam(kind))
	}
	for _, kind := range about {
		for _, l := range i18n.Locales {
			v := notify.View{Kind: kind, SubjectID: "7", Student: &notify.Student{FirstName: "Leo", LastName: "Keller"}}
			x, ok := notices.Render(l, v)
			if !ok || x.What == "" || x.Topic == "" || !strings.HasPrefix(x.Link, "/papers") || strings.Contains(x.What, "{") {
				t.Errorf("%s in %s: %+v", kind, l, x)
			}
		}
	}
}

// UJ-17.E200: whoever is refused stands in the log, on every way, once within a minute; an ID that names nobody is no access to anybody.
func TestDocuments_refusalsAreLogged(t *testing.T) {
	t.Parallel()
	s := newSite(t)
	id := s.mustSend(mirjam, s.leo, s.dentist, "")
	denied := func() string {
		return s.text(`SELECT coalesce(string_agg(DISTINCT e.purpose, ' ' ORDER BY e.purpose), '') || ' ' || count(*) FROM audit.entries e WHERE e.action = 'DENIED' AND e.actor_id = $1::uuid`, s.user(petra))
	}
	ways := func() {
		_, err := s.get(petra, s.leo)
		want(t, "reading", err, codes.PermissionDenied, "student")
		for _, err := range []error{s.opens(petra, s.leo, id), s.check(petra, s.leo, id), s.giveBack(petra, s.leo, id, "x"), s.remove(petra, s.leo, id), s.settle(petra, s.leo, id, true),
			s.correct(petra, s.leo, id, "", "x"), s.mark(petra, s.leo, s.dentist, corev1.DocumentMark_DOCUMENT_MARK_NOT_NEEDED, "x", nil, nil)} {
			want(t, "every way", err, codes.PermissionDenied, "student")
		}
	}
	ways()
	all := "DOCUMENT_CHECKED DOCUMENT_CORRECTED DOCUMENT_NOTED DOCUMENT_OPENED DOCUMENT_REMOVED DOCUMENT_RESTORED DOCUMENT_RETURNED SCHOOL_DOCUMENTS "
	s.eq("every refusal", denied(), all+"8")
	ways()
	s.eq("within the minute it is the same", denied(), all+"8")
	s.clock.Advance(time.Minute)
	_, err := s.get(petra, s.leo)
	want(t, "later", err, codes.PermissionDenied, "student")
	s.eq("a minute later it is another one", denied(), all+"9")
	_, err = s.get(petra, key())
	want(t, "nobody", err, codes.PermissionDenied, "student")
	s.eq("nobody is not logged", denied(), all+"9")

	// The page of a child asks for its card: whoever may not read gets none, and asked for nothing.
	s.clock.Advance(time.Minute)
	card, err := s.svc.GetDocuments(s.as(petra), &corev1.GetDocumentsRequest{StudentId: s.leo, Card: true})
	if err != nil || card.Documents != nil {
		t.Errorf("the card: %v, %v", card, err)
	}
	s.eq("no refusal", denied(), all+"9")

	// What was refused before the service saw it: by the roles or by a pickup restriction.
	p, _ := session.PrincipalFrom(s.as(sandra))
	const rpc = "/schulkern.core.v1.DocumentService/"
	s.svc.Denied(s.as(sandra), p, rpc+"CheckDocument", &corev1.CheckDocumentRequest{StudentId: s.leo, DocumentId: id})
	s.svc.Denied(s.as(sandra), p, rpc+"ListDocumentStates", &corev1.ListDocumentStatesRequest{})
	s.svc.Denied(s.as(sandra), p, "/schulkern.core.v1.PeopleService/GetPerson", &corev1.CheckDocumentRequest{StudentId: s.leo})
	s.svc.Denied(s.as(sandra), p, rpc+"GetDocuments", &corev1.GetDocumentsRequest{StudentId: s.leo, Card: true})
	if got := s.logged(); strings.Count(got, "DENIED Sandra") != 1 || !strings.Contains(got, "DENIED Sandra Leo DOCUMENT_CHECKED") {
		t.Errorf("the log:\n%s", got)
	}
}

// UJ-17.S201: the remark on what came back stays until another one is sent, whatever else is there, and reading it stands in the log.
func TestDocuments_theRemarkStays(t *testing.T) {
	t.Parallel()
	s := newSite(t)
	first := s.mustSend(andrea, s.leo, s.dentist, "")
	id := s.mustSend(mirjam, s.leo, s.dentist, "")
	second := s.mustSend(mirjam, s.leo, s.dentist, "")
	s.ok("sent back", s.giveBack(andrea, s.leo, id, "Seite 2 fehlt"))
	s.eq("beside the one that counts and the one that waits", s.state(mirjam, s.leo, s.dentist).Remark, "Seite 2 fehlt")
	s.ok("her own back", s.remove(mirjam, s.leo, second))
	s.eq("beside the one that counts", s.state(mirjam, s.leo, s.dentist).Remark, "Seite 2 fehlt")
	s.change(s.dentist, func(k *corev1.DocumentKind) { k.CoachReads = true })
	s.eq("the office reads it", s.state(andrea, s.leo, s.dentist).Remark, "Seite 2 fehlt")
	s.eq("the coach does not, as with a reason", s.state(lukas, s.leo, s.dentist).Remark, "")
	s.ok("the one that counts goes", s.remove(andrea, s.leo, first))
	s.change(s.dentist, func(k *corev1.DocumentKind) { k.Stopped = true })
	s.eq("the kind is switched off", s.state(mirjam, s.leo, s.dentist).GetRemark(), "Seite 2 fehlt")
	s.change(s.dentist, func(k *corev1.DocumentKind) {
		k.Stopped, k.Scope = false, &corev1.DocumentScope{OnlyPeople: true, StudentIds: []string{s.nora, s.mael}}
	})
	s.eq("it is not for him any more", s.state(mirjam, s.leo, s.dentist).GetRemark(), "Seite 2 fehlt")
	s.change(s.dentist, func(k *corev1.DocumentKind) { k.Scope = &corev1.DocumentScope{} })
	s.mustSend(mirjam, s.leo, s.dentist, "")
	s.eq("she sent another one", s.state(mirjam, s.leo, s.dentist).Remark, "")

	// Without any document the reason alone is an access.
	s.ok("not needed", s.mark(andrea, s.mael, s.dentist, corev1.DocumentMark_DOCUMENT_MARK_NOT_NEEDED, "zieht weg", nil, nil))
	s.eq("read", s.state(karin, s.mael, s.dentist).Reason, "zieht weg")
	if !strings.Contains(s.logged(), "READ Karin Mael SCHOOL_DOCUMENTS") {
		t.Errorf("the log:\n%s", s.logged())
	}

	// What is filed or checked is there: nobody is excused from it any more. What only waits changes nothing.
	waits := s.mustSend(sandra, s.mael, s.dentist, "")
	s.eq("it waits", s.state(karin, s.mael, s.dentist).Reason, "zieht weg")
	s.ok("checked", s.check(andrea, s.mael, waits))
	s.eq("checked", s.state(karin, s.mael, s.dentist).Reason, "")
	s.ok("not needed", s.mark(andrea, s.mael, s.dentist, corev1.DocumentMark_DOCUMENT_MARK_NOT_NEEDED, "zieht weg", nil, nil))
	s.mustSend(andrea, s.mael, s.dentist, "")
	s.eq("filed", s.state(karin, s.mael, s.dentist).Reason, "")
}

// UJ-17.E203: a kind that archives by now loses nothing of the bin, neither at night nor by hand.
func TestDocuments_anArchiveKeepsTheBin(t *testing.T) {
	t.Parallel()
	s := newSite(t)
	id := s.mustSend(andrea, s.leo, s.dentist, "")
	s.ok("deleted", s.remove(andrea, s.leo, id))
	s.change(s.dentist, func(k *corev1.DocumentKind) { k.Archive, k.Bin = true, false })
	s.ok("long after", papers.Maintain(context.Background(), s.pool, s.clock.Now().AddDate(0, 0, 90)))
	s.ok("still there", s.opens(karin, s.leo, id))
	want(t, "for good", s.settle(karin, s.leo, id, false), codes.FailedPrecondition, "archived")
	s.ok("restored", s.settle(karin, s.leo, id, true))

	// One that still waits is not given back out of the bin, nor while it is blocked: that would delete it for good.
	report := s.add(newKind("Zeugnis"))
	id = s.mustSend(mirjam, s.nora, report, "")
	s.ok("deleted while it waits", s.remove(andrea, s.nora, id))
	s.change(report, func(k *corev1.DocumentKind) { k.Archive, k.Bin = true, false })
	want(t, "given back out of the bin", s.giveBack(karin, s.nora, id, "x"), codes.NotFound, "document")
	s.ok("still there", s.opens(karin, s.nora, id))
	s.ok("restored", s.settle(karin, s.nora, id, true))
	s.ok("blocked", s.correct(karin, s.nora, id, "", "x"))
	want(t, "given back while it is blocked", s.giveBack(karin, s.nora, id, "x"), codes.NotFound, "document")
	s.ok("still there", s.opens(karin, s.nora, id))
	s.ok("taken back", s.settle(karin, s.nora, id, true))
	s.ok("now it is given back", s.giveBack(karin, s.nora, id, "x"))
}

// UJ-17.S203: whoever keeps a kind shorter hears first how many documents the next night deletes for good, and nothing is saved before she confirms that number.
func TestDocuments_keptShorter(t *testing.T) {
	t.Parallel()
	s := newSite(t)
	forever := s.add(func() *corev1.DocumentKind { k := newKind("Zeugnis"); k.KeptYears = nil; return k }())
	s.mustSend(andrea, s.nora, forever, "")
	s.mustSend(andrea, s.nora, forever, "")
	s.mustSend(andrea, s.leo, forever, "")
	s.exec(`UPDATE student_enrollments SET active_period = daterange(lower(active_period), '2026-12-01') WHERE student_id = $1::uuid AND active_period @> DATE '2026-11-18'`, s.nora)
	s.at(2027, 11, 30)
	save := func(years, confirmed int32) *corev1.SaveDocumentKindResponse {
		t.Helper()
		k := s.kind(forever)
		k.KeptYears = &years
		out, err := s.svc.SaveDocumentKind(s.as(karin), &corev1.SaveDocumentKindRequest{IdempotencyKey: key(), Kind: k, ConfirmedDeletions: confirmed})
		s.ok("saving", err)
		return out
	}
	if out := save(1, 0); out.Deletes != 2 || out.Kind != nil || s.kind(forever).KeptYears != nil {
		t.Fatalf("the question: %+v", out)
	}
	if out := save(1, 1); out.Deletes != 2 || out.Kind != nil {
		t.Fatalf("fewer than there are: %+v", out)
	}
	if out := save(2, 0); out.Deletes != 0 || out.Kind.GetKeptYears() != 2 {
		t.Fatalf("nothing is over yet: %+v", out)
	}
	if out := save(1, 2); out.Deletes != 0 || out.Kind.GetKeptYears() != 1 {
		t.Fatalf("confirmed: %+v", out)
	}
	s.ok("the night", papers.Maintain(context.Background(), s.pool, time.Date(2027, 12, 1, 3, 30, 0, 0, clock.Zurich)))
	s.eq("as she was told", s.text(`SELECT count(*)::text FROM student_documents`), "1")
	if out := save(3, 0); out.Kind.GetKeptYears() != 3 {
		t.Fatalf("longer asks nothing: %+v", out)
	}
}

// UJ-17.E203: what waits to be checked goes on waiting with the right child, with who sent it and when; and no file is ever without its entry for the clean-up.
func TestDocuments_movedAsItWas(t *testing.T) {
	t.Parallel()
	s := newSite(t)
	id := s.mustSend(mirjam, s.leo, s.dentist, "")
	const row = `SELECT concat_ws(' ', by_family, uploaded_by, uploaded_at, coalesce(checked_at::text, 'waits')) FROM student_documents WHERE student_id = $1::uuid`
	was := s.text(row, s.leo)
	s.clock.Advance(time.Minute)
	s.ok("moved", s.correct(karin, s.leo, id, s.nora, "Schwester"))
	s.eq("as it was", s.text(row, s.nora), was)
	x := s.stands("it waits", mirjam, s.nora, s.dentist, waiting)
	id = x.Documents[0].DocumentId
	s.ok("and opens", s.opens(mirjam, s.nora, id))

	// Whatever statement fails, every file on the disk is of a document or waits for the clean-up.
	pool, cut := testfx.Faulty(t, s.pool)
	s.on(pool, s.keys)
	who := s.as(karin)
	tidy := func(what string) {
		t.Helper()
		s.eq(what, s.orphans(), "")
	}
	cut.EveryStatement(t, s.pool, "moving", state, func() error {
		_, err := s.svc.CorrectDocument(who, &corev1.CorrectDocumentRequest{IdempotencyKey: key(), StudentId: s.nora, DocumentId: id, To: s.leo, Reason: "x"})
		if err != nil {
			tidy("after a failed move")
		}
		return err
	})
	cut.EveryStatement(t, s.pool, "the file of the letter", state, func() error {
		err := refused(s.letterFile(karin, s.dentist))
		if err != nil {
			tidy("after a failed letter")
		}
		return err
	})
	tidy("at the end")
}
