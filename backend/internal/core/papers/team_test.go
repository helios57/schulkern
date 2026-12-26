package papers_test

import (
	"bytes"
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"

	"google.golang.org/grpc/codes"

	"github.com/helios57/schulkern/backend/internal/clock"
	"github.com/helios57/schulkern/backend/internal/core/authz"
	"github.com/helios57/schulkern/backend/internal/core/papers"
	"github.com/helios57/schulkern/backend/internal/crypto"
	corev1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/core/v1"
	"github.com/helios57/schulkern/backend/internal/pdf/pdftest"
	"github.com/helios57/schulkern/backend/internal/testfx"
)

// The documents of the team (slice 9B.48; REQ-CUST-GOV-089).

const (
	work     = "Arbeitsvertrag"
	diplomas = "Diplome"
	record   = "Strafregisterauszug"
	firstAid = "Erste-Hilfe-Diplom"
)

func (s *site) ofTeam(who, whose string) (*corev1.PersonDocuments, error) {
	out, err := s.svc.GetDocuments(s.as(who), &corev1.GetDocumentsRequest{UserId: s.user(whose)})
	return out.GetDocuments(), err
}

// seen are the kinds of a member of the team with their status, as somebody reads them: "Arbeitsvertrag=1 …"; "-" for nothing at all.
func (s *site) seen(who, whose string) string {
	s.t.Helper()
	all, err := s.ofTeam(who, whose)
	if err != nil {
		return "-"
	}
	var out []string
	for _, x := range all.States {
		out = append(out, x.Name+"="+map[corev1.DocumentStatus]string{missing: "missing", waiting: "waiting", filed: "filed", excused: "excused", nothing: "nothing"}[x.Status])
	}
	return strings.Join(out, " ")
}

func (s *site) sendTeam(who, whose, kind, more string) string {
	s.t.Helper()
	return s.post(httptest.NewRequestWithContext(s.as(who), http.MethodPost, papers.Path+"?user="+s.user(whose)+"&kind="+s.kindID(kind)+more, bytes.NewReader(scan)))
}

func (s *site) mustSendTeam(who, whose, kind, more string) string {
	s.t.Helper()
	s.clock.Advance(time.Millisecond)
	s.eq("sending", s.sendTeam(who, whose, kind, more), "204")
	return s.text(`SELECT document_id::text FROM staff_documents ORDER BY uploaded_at DESC, document_id DESC LIMIT 1`)
}

func (s *site) checkTeam(who, whose, id string) error {
	_, err := s.svc.CheckDocument(s.as(who), &corev1.CheckDocumentRequest{IdempotencyKey: key(), UserId: s.user(whose), DocumentId: id})
	return err
}

func (s *site) removeTeam(who, whose, id string) error {
	_, err := s.svc.DeleteDocument(s.as(who), &corev1.DeleteDocumentRequest{IdempotencyKey: key(), UserId: s.user(whose), DocumentId: id})
	return err
}

func (s *site) openTeam(who, whose, id string) error {
	return s.svc.OpenDocument(&corev1.OpenDocumentRequest{UserId: s.user(whose), DocumentId: id}, &pieces[corev1.OpenDocumentResponse]{ctx: s.as(who)})
}

func (s *site) markTeam(who, whose, kind string, m corev1.DocumentMark, reason string) error {
	_, err := s.svc.SetDocumentMark(s.as(who), &corev1.SetDocumentMarkRequest{IdempotencyKey: key(), UserId: s.user(whose), KindId: s.kindID(kind), Mark: m, Reason: reason})
	return err
}

// trail is what the audit trail holds about the documents of the team, oldest first.
func (s *site) trail() string {
	return s.text(`SELECT coalesce(string_agg(coalesce(u.first_name, '-') || ' ' || w.first_name || ' ' || a.after_value, E'\n' ORDER BY a.entry_id), '')
		FROM admin_audit_log a LEFT JOIN users u ON u.user_id = a.actor_user_id JOIN users w ON w.user_id = a.subject_id::uuid WHERE a.action = 'STAFF_DOCUMENTS'`)
}

// leaves carries out the exit of a member of the team.
func (s *site) leaves(name, last string) {
	s.t.Helper()
	s.exec(`INSERT INTO staff_exits (user_id, last_day, state, planned_at, ended_at, row_version) VALUES ($1::uuid, $2::date, 'DONE', $3, $3, 1)`, s.user(name), last, s.clock.Now())
	s.exec(`UPDATE users SET roles = 0, status = 'LOCKED' WHERE user_id = $1::uuid`, s.user(name))
}

// UJ-17.S204: a teacher sends her certificate, the school leadership checks it, sends one back and hears of what waits; nobody is told what it is about.
func TestTeam_sendsAndTheLeadershipChecks(t *testing.T) {
	t.Parallel()
	s := newSite(t)
	s.eq("what the school needs", s.seen(petra, petra), work+"=missing "+diplomas+"=nothing "+firstAid+"=missing "+record+"=missing")
	id := s.mustSendTeam(petra, petra, firstAid, "")
	s.eq("it waits", s.seen(petra, petra), work+"=missing "+diplomas+"=nothing "+firstAid+"=waiting "+record+"=missing")
	s.eq("the leadership hears of it, the secretary not", s.told(papers.OfTeam(papers.KindSent)), "Karin")
	s.eq("no child hears", s.told(papers.KindSent), "")
	s.ok("opening her own", s.openTeam(petra, petra, id))
	s.ok("the leadership opens it", s.openTeam(karin, petra, id))
	s.ok("and checks it", s.checkTeam(karin, petra, id))
	s.eq("handed in", s.seen(karin, petra), work+"=missing "+diplomas+"=nothing "+firstAid+"=filed "+record+"=missing")
	want(t, "she takes a checked one back", s.removeTeam(petra, petra, id), codes.FailedPrecondition, "checked")

	id = s.mustSendTeam(petra, petra, record, "")
	_, err := s.svc.ReturnDocument(s.as(karin), &corev1.ReturnDocumentRequest{IdempotencyKey: key(), UserId: s.user(petra), DocumentId: id, Remark: "unlesbar"})
	s.ok("sent back", err)
	s.eq("she is told", s.told(papers.OfTeam(papers.KindReturned)), "Petra")
	id = s.mustSendTeam(petra, petra, record, "")
	s.ok("she takes one back that waits", s.removeTeam(petra, petra, id))

	// The leadership files itself, also for herself.
	s.mustSendTeam(karin, petra, work, "")
	s.mustSendTeam(karin, karin, work, "")
	s.eq("filed at once", s.seen(karin, karin), work+"=filed "+diplomas+"=nothing "+firstAid+"=missing "+record+"=missing")
	s.ok("not needed", s.markTeam(karin, petra, record, corev1.DocumentMark_DOCUMENT_MARK_NOT_NEEDED, "liegt beim Kanton"))
	mine, err := s.svc.ListMyDocuments(s.as(petra), &corev1.ListMyDocumentsRequest{})
	if err != nil || len(mine.People) != 0 || len(mine.Own.GetStates()) != 4 || !slices.ContainsFunc(mine.Own.States, func(x *corev1.DocumentState) bool { return x.Name == record && x.Reason == "liegt beim Kanton" }) {
		t.Errorf("her page: %d children, %d kinds, %q, %v", len(mine.GetPeople()), len(mine.GetOwn().GetStates()), s.seen(petra, petra), err)
	}
	s.eq("every access of somebody else and every change", s.trail(), strings.Join([]string{"Petra Petra DOCUMENT_SENT", "Karin Petra DOCUMENT_OPENED", "Karin Petra DOCUMENT_CHECKED", "Karin Petra SCHOOL_DOCUMENTS",
		"Petra Petra DOCUMENT_SENT", "Karin Petra DOCUMENT_RETURNED", "Petra Petra DOCUMENT_SENT", "Petra Petra DOCUMENT_REMOVED", "Karin Petra DOCUMENT_SENT", "Karin Karin DOCUMENT_SENT",
		"Karin Petra DOCUMENT_NOTED"}, "\n"))
	s.eq("nothing in the log of the children", s.logged(), "")

	// The second factor is for the documents of somebody else.
	id = s.mustSendTeam(petra, petra, diplomas, "")
	s.clock.Advance(11 * time.Minute)
	s.ok("her own without it", s.openTeam(petra, petra, id))
	want(t, "the leadership without it", s.openTeam(karin, petra, id), codes.FailedPrecondition, "STEP_UP_REQUIRED")
}

// UJ-17.E205: who has no business with the documents of the team: a colleague, a guardian, the secretary until a kind is opened to her, whoever left.
//
// @UJ-17.E205
func TestTeam_rights(t *testing.T) {
	t.Parallel()
	s := newSite(t)
	id := s.mustSendTeam(petra, petra, record, "")
	for _, who := range []string{lukas, andrea, mirjam} {
		_, err := s.ofTeam(who, petra)
		want(t, who+" reads", err, codes.PermissionDenied, "user")
		want(t, who+" opens", s.openTeam(who, petra, id), codes.PermissionDenied, "user")
		want(t, who+" checks", s.checkTeam(who, petra, id), codes.PermissionDenied, "user")
		want(t, who+" deletes", s.removeTeam(who, petra, id), codes.PermissionDenied, "user")
		s.eq(who+" sends", s.sendTeam(who, petra, record, ""), `403 {"error":"user"}`)
	}
	s.eq("every refusal stands in the trail, and what was asked for not", strings.Join(slices.Compact(strings.Split(s.trail(), "\n")), ","),
		"Petra Petra DOCUMENT_SENT,Lukas Petra DENIED,Andrea Petra DENIED,Mirjam Petra DENIED")
	_, err := s.ofTeam(karin, mirjam)
	want(t, "a guardian is nobody of the team", err, codes.PermissionDenied, "user")
	want(t, "herself", s.checkTeam(petra, petra, id), codes.PermissionDenied, "user")
	_, err = s.svc.GetDocuments(s.as(karin), &corev1.GetDocumentsRequest{UserId: s.user(petra), StudentId: s.leo})
	want(t, "both", err, codes.InvalidArgument, "user_id")
	_, err = s.svc.GetDocuments(s.as(karin), &corev1.GetDocumentsRequest{UserId: "x"})
	want(t, "no ID", err, codes.InvalidArgument, "user_id")
	want(t, "with a child it is no document of hers", s.opens(karin, s.leo, id), codes.NotFound, "document")
	want(t, "a kind of the team is none of a child", s.mark(karin, s.leo, s.kindID(record), corev1.DocumentMark_DOCUMENT_MARK_NOT_NEEDED, "x", nil, nil), codes.NotFound, "kind")
	list := func(who string) string {
		out := &pieces[corev1.ListDocumentStatesResponse]{ctx: s.as(who)}
		s.ok("the list", s.svc.ListDocumentStates(&corev1.ListDocumentStatesRequest{Team: true}, out))
		var all []string
		for _, p := range out.got {
			for _, x := range p.People {
				if len(x.Marks) > 0 {
					all = append(all, x.FirstName)
				}
			}
		}
		return strings.Join(all, " ")
	}
	s.eq("the list of the secretary", list(andrea), "")
	if got := list(karin); !strings.Contains(got, "Petra") || !strings.Contains(got, "Andrea") || strings.Contains(got, "Mirjam") {
		t.Errorf("the list of the leadership: %s", got)
	}

	// Opened to the secretary: she checks, but not what is hers.
	s.change(s.kindID(record), func(k *corev1.DocumentKind) { k.Office = corev1.DocumentOffice_DOCUMENT_OFFICE_CHECKS })
	s.eq("only the kind that is open", s.seen(andrea, petra), record+"=waiting")
	s.ok("she checks", s.checkTeam(andrea, petra, id))
	s.forget()
	own := s.mustSendTeam(andrea, andrea, record, "")
	s.eq("hers waits for somebody else", s.told(papers.OfTeam(papers.KindSent)), "Karin")
	want(t, "her own", s.checkTeam(andrea, andrea, own), codes.PermissionDenied, "user")
	if got := list(andrea); !strings.Contains(got, "Petra") || strings.Contains(got, "Andrea") {
		t.Errorf("the list of the secretary: %s", got)
	}

	// An internal kind is not for herself.
	s.change(s.kindID(diplomas), func(k *corev1.DocumentKind) { k.Internal = true })
	s.eq("without the internal one", s.seen(petra, petra), work+"=missing "+firstAid+"=missing "+record+"=filed")

	// Who left reads nothing more; of the archive nothing is left to the secretary.
	s.leaves(petra, "2026-11-17")
	_, err = s.ofTeam(andrea, petra)
	want(t, "the archive after she left", err, codes.PermissionDenied, "user")
	s.eq("the leadership still", s.seen(karin, petra), record+"=filed")
}

// UJ-17.S206: for whom a kind of the team is: functions, sites, single persons; a kind never changes sides.
func TestTeam_forWhom(t *testing.T) {
	t.Parallel()
	s := newSite(t)
	fits := func(name string) bool { return strings.Contains(s.seen(karin, name), record) }
	set := func(sc *corev1.DocumentScope) {
		s.change(s.kindID(record), func(k *corev1.DocumentKind) { k.Scope = sc })
	}
	check := func(what string, teacher, secretary bool) {
		t.Helper()
		if fits(petra) != teacher || fits(andrea) != secretary {
			t.Errorf("%s: Petra %v, Andrea %v", what, fits(petra), fits(andrea))
		}
	}
	check("everybody", true, true)
	set(&corev1.DocumentScope{Roles: []corev1.Role{corev1.Role_ROLE_TEACHER}})
	check("the teachers", true, false)
	set(&corev1.DocumentScope{OnlyPeople: true, UserIds: []string{s.user(andrea)}})
	check("one person", false, true)
	here := s.text(`INSERT INTO sites (name) VALUES ('Nebenhaus') RETURNING site_id::text`)
	there := s.text(`INSERT INTO sites (name) VALUES ('Waldhaus') RETURNING site_id::text`)
	s.exec(`DELETE FROM staff_places`)
	set(&corev1.DocumentScope{SiteIds: []string{here}})
	check("who has no site works at every one", true, true)
	s.exec(`INSERT INTO staff_places (user_id, site_id) VALUES ($1::uuid, $2::uuid), ($3::uuid, $4::uuid)`, s.user(petra), there, s.user(andrea), here)
	check("one site", false, true)
	uses, err := papers.Uses{}.ListUses(context.Background(), s.pool, s.clock.Now())
	if err != nil || uses.Sites[here] != 1 {
		t.Errorf("the site is in use: %v, %v", uses, err)
	}

	k := s.kind(s.kindID(record))
	k.Team = false
	_, err = s.save(k)
	want(t, "from the team to the children", err, codes.InvalidArgument, "team")
	k = newKind("Neu")
	k.Team, k.Scope = true, &corev1.DocumentScope{Roles: []corev1.Role{corev1.Role_ROLE_GUARDIAN}}
	_, err = s.save(k)
	want(t, "guardians are no function", err, codes.InvalidArgument, "scope")
	k.Scope = &corev1.DocumentScope{Grades: []int32{3}, ClassNames: []string{"OS 7/8"}}
	k.CoachReads, k.TeamReads = true, true
	got, err := s.save(k)
	if err != nil || got.CoachReads || got.TeamReads || len(got.Scope.Grades)+len(got.Scope.ClassNames) != 0 {
		t.Errorf("what is of the children: %+v, %v", got, err)
	}
	if _, err := s.save(newKind(record)); err != nil {
		t.Errorf("the same name for the children: %v", err)
	}
}

// UJ-17.S205: the letter to the team, on paper too, and the reminder before a certificate runs out, to her and to the leadership, once.
func TestTeam_letterAndRunningOut(t *testing.T) {
	t.Parallel()
	s := newSite(t)
	s.change(s.kindID(record), func(k *corev1.DocumentKind) {
		k.Scope = &corev1.DocumentScope{OnlyPeople: true, UserIds: []string{s.user(petra), s.user(lukas)}}
		k.Letter = &corev1.DocumentLetter{Text: "Bitte bis Ende Monat.", SendOn: date(2026, 11, 20), DueOn: date(2026, 11, 30), RemindDays: 5}
	})
	s.mustSendTeam(karin, lukas, record, "")
	want(t, "before it is sent the letter is nobody's", func() error { _, _, err := s.openLetter(petra, s.kindID(record)); return err }(), codes.NotFound, "kind")
	s.eq("its file", s.letterFile(karin, s.kindID(record)), "204")
	s.morning(2026, 11, 20)
	s.eq("the hint goes to the leadership", s.told(papers.OfTeam(papers.KindDue)), "Karin")
	out, err := s.svc.SendDocumentLetter(s.as(karin), &corev1.SendDocumentLetterRequest{IdempotencyKey: key(), KindId: s.kindID(record)})
	if err != nil || out.People != 1 {
		t.Fatalf("the letter: %v, %v", out, err)
	}
	s.eq("only who misses it", s.told(papers.OfTeam(papers.KindLetter)), "Petra")
	if _, data, err := s.openLetter(petra, s.kindID(record)); err != nil || !bytes.Equal(data, scan) {
		t.Errorf("she opens the file: %v", err)
	}
	s.morning(2026, 11, 25)
	s.eq("the reminder", s.told(papers.OfTeam(papers.KindReminder)), "Petra")
	s.morning(2026, 12, 1)
	s.eq("after the deadline", s.told(papers.OfTeam(papers.KindOverdue)), "Karin")

	// Five years after 2022-01-20 it runs out; sixty days before she is told.
	s.mustSendTeam(karin, petra, firstAid, "&day=2022-01-20")
	s.morning(2026, 12, 2)
	s.morning(2026, 12, 3)
	s.eq("she", s.told(papers.OfTeam(papers.KindExpires)), "Petra")
	s.eq("the leadership", s.told(papers.OfTeam(papers.KindEnding)), "Karin")

	paper, err := s.svc.ExportDocumentStates(s.as(karin), &corev1.ExportDocumentStatesRequest{Team: true, Ids: []string{s.user(petra)}, Status: missing})
	s.ok("printing", err)
	text := string(pdftest.Plain(paper.Pdf))
	for _, x := range []string{"Lang Petra", "Funktion", "Lehrperson", record + ": fehlt noch", "r die Schulleitung und das Sekretariat.)"} {
		if !strings.Contains(text, x) {
			t.Errorf("the paper misses %q:\n%s", x, text)
		}
	}
}

// UJ-17.E206: the bin, the wrong person, and what stays after she left: only as long as the kind says; without an exit nothing is deleted.
//
// @UJ-17.E206
func TestTeam_deletedAndKept(t *testing.T) {
	t.Parallel()
	s := newSite(t)
	ctx := context.Background()
	left := func(kind string) string {
		return s.text(`SELECT count(*)::text FROM staff_documents WHERE kind_id = $1::uuid`, s.kindID(kind))
	}
	diploma := s.mustSendTeam(karin, petra, diplomas, "")
	contract := s.mustSendTeam(karin, petra, work, "")
	want(t, "an archived one", s.removeTeam(karin, petra, contract), codes.FailedPrecondition, "archived")
	s.ok("into the bin", s.removeTeam(karin, petra, diploma))
	s.eq("she sees it no more", s.seen(petra, petra), work+"=filed "+diplomas+"=nothing "+firstAid+"=missing "+record+"=missing")
	_, err := s.svc.SettleDeletedDocument(s.as(karin), &corev1.SettleDeletedDocumentRequest{IdempotencyKey: key(), UserId: s.user(petra), DocumentId: diploma, Restore: true})
	s.ok("restored", err)
	s.ok("into the bin again", s.removeTeam(karin, petra, diploma))
	s.ok("the last day that stands there", papers.Maintain(ctx, s.pool, s.clock.Now().AddDate(0, 0, 30)))
	s.eq("still there", left(diplomas), "1")
	s.ok("after 31 days", papers.Maintain(ctx, s.pool, s.clock.Now().AddDate(0, 0, 31)))
	s.eq("gone", left(diplomas), "0")

	_, err = s.svc.CorrectDocument(s.as(karin), &corev1.CorrectDocumentRequest{IdempotencyKey: key(), UserId: s.user(petra), DocumentId: contract, To: s.user(lukas), Reason: "falsche Person"})
	s.ok("to the right person", err)
	contract = s.text(`SELECT document_id::text FROM staff_documents WHERE user_id = $1::uuid`, s.user(lukas))
	s.ok("it opens there", s.openTeam(karin, lukas, contract))
	_, err = s.svc.CorrectDocument(s.as(karin), &corev1.CorrectDocumentRequest{IdempotencyKey: key(), UserId: s.user(lukas), DocumentId: contract, To: s.leo, Reason: "x"})
	want(t, "a child is nobody of the team", err, codes.PermissionDenied, "user")

	s.ok("a note", s.markTeam(karin, lukas, record, corev1.DocumentMark_DOCUMENT_MARK_NOT_NEEDED, "x"))
	s.ok("twenty years later, still here", papers.Maintain(ctx, s.pool, time.Date(2046, 11, 18, 4, 0, 0, 0, clock.Zurich)))
	s.eq("hers stays", left(work), "1")
	s.leaves(lukas, "2026-12-31")
	both := func() string {
		return s.text(`SELECT (SELECT count(*) FROM staff_documents) || ' ' || (SELECT count(*) FROM staff_document_marks)`)
	}
	s.ok("the day before", papers.Maintain(ctx, s.pool, time.Date(2027, 12, 31, 4, 0, 0, 0, clock.Zurich)))
	s.eq("a year is not over", both(), "1 1")
	s.ok("a year later", papers.Maintain(ctx, s.pool, time.Date(2028, 1, 1, 4, 0, 0, 0, clock.Zurich)))
	s.eq("the contract stays longer than the record", both(), "1 0")
	s.ok("the day before ten years", papers.Maintain(ctx, s.pool, time.Date(2036, 12, 31, 4, 0, 0, 0, clock.Zurich)))
	s.eq("ten years are not over", both(), "1 0")
	s.ok("ten years later", papers.Maintain(ctx, s.pool, time.Date(2037, 1, 1, 4, 0, 0, 0, clock.Zurich)))
	if got := s.trail(); !strings.HasSuffix(got, "- Lukas RETENTION") {
		t.Errorf("the trail of the night: %s", got)
	}
	s.eq("nothing is left", both(), "0 0")
}

// Whatever statement fails, nothing half done stays, and with another key a document is unreadable.
func TestTeam_everyStatementFails(t *testing.T) {
	t.Parallel()
	s := newSite(t)
	pool, cut := testfx.Faulty(t, s.pool)
	id := s.mustSendTeam(petra, petra, firstAid, "")
	s.ok("a note", s.markTeam(karin, lukas, firstAid, corev1.DocumentMark_DOCUMENT_MARK_NOT_NEEDED, "x"))
	other, err := crypto.ParseKeys(strings.Replace(crypto.NewKeySpec(), "v1:", "v9:", 1))
	s.ok("another key", err)
	right := s.keys
	s.on(s.pool, other)
	want(t, "opening it", s.openTeam(karin, petra, id), codes.FailedPrecondition, "unreadable")
	s.on(pool, right)
	k, p := s.as(karin), s.as(petra)
	for what, do := range map[string]func() error{
		"GetDocuments": func() error {
			_, err := s.svc.GetDocuments(k, &corev1.GetDocumentsRequest{UserId: s.user(petra)})
			return err
		},
		"ListMyDocuments": func() error { _, err := s.svc.ListMyDocuments(p, &corev1.ListMyDocumentsRequest{}); return err },
		"ListDocumentStates": func() error {
			return s.svc.ListDocumentStates(&corev1.ListDocumentStatesRequest{Team: true}, &pieces[corev1.ListDocumentStatesResponse]{ctx: k})
		},
		"CheckDocument": func() error { return s.checkTeam(karin, petra, id) },
		"POST":          func() error { return refused(s.sendTeam(petra, petra, record, "")) },
	} {
		cut.EveryStatement(t, s.pool, what, state, do)
	}
	s.leaves(petra, "2026-11-17")
	s.at(2028, 1, 10)
	cut.EveryStatement(t, s.pool, "the night", state, func() error { return inside(papers.Maintain(context.Background(), pool, s.clock.Now())) })
}

// UJ-17.S204: the school leadership opens and files her own without the second factor, but what is in the bin or filed wrongly needs it, also when it is hers.
func TestTeam_theLeadershipsOwn(t *testing.T) {
	t.Parallel()
	s := newSite(t)
	id := s.mustSendTeam(karin, karin, diplomas, "")
	s.clock.Advance(11 * time.Minute)
	s.eq("she reads", s.seen(karin, karin), work+"=missing "+diplomas+"=filed "+firstAid+"=missing "+record+"=missing")
	s.ok("opens", s.openTeam(karin, karin, id))
	s.mustSendTeam(karin, karin, firstAid, "")
	s.ok("deletes", s.removeTeam(karin, karin, id))
	_, err := s.svc.SettleDeletedDocument(s.as(karin), &corev1.SettleDeletedDocumentRequest{IdempotencyKey: key(), UserId: s.user(karin), DocumentId: id})
	want(t, "for good", err, codes.FailedPrecondition, "STEP_UP_REQUIRED")
	_, err = s.ofTeam(karin, petra)
	s.ok("the states of a colleague", err)
	s.eq("filing for a colleague", s.sendTeam(karin, petra, firstAid, ""), `403 {"error":"step_up_required"}`)
}

// UJ-17.E206: who comes back after her exit, or comes for the first time, is nobody who left: her contract is filed ahead, the night deletes nothing, and no letter goes to her.
func TestTeam_whoComes(t *testing.T) {
	t.Parallel()
	s := newSite(t)
	ctx := context.Background()
	year := int32(1)
	s.change(s.kindID(work), func(k *corev1.DocumentKind) { k.KeptYears = &year })
	s.mustSendTeam(karin, lukas, work, "")
	s.leaves(lukas, "2024-07-31")
	s.exec(`UPDATE staff_exits SET ended_at = '2024-08-01 03:30+02' WHERE user_id = $1::uuid`, s.user(lukas))
	s.exec(`INSERT INTO role_terms (user_id, role, valid_from, given_at) VALUES ($1::uuid, $2, '2027-02-01', '2026-11-18')`, s.user(lukas), int32(authz.RoleTeacher))
	s.ok("the night", papers.Maintain(ctx, s.pool, s.clock.Now()))
	s.eq("he comes back", s.text(`SELECT count(*)::text FROM staff_documents`), "1")

	// Mirjam has an account, and works here from February on.
	_, err := s.ofTeam(karin, mirjam)
	want(t, "nobody of the team yet", err, codes.PermissionDenied, "user")
	s.exec(`INSERT INTO role_terms (user_id, role, valid_from, given_at) VALUES ($1::uuid, $2, '2027-02-01', '2026-11-18')`, s.user(mirjam), int32(authz.RoleTeacher))
	s.mustSendTeam(karin, mirjam, work, "")
	s.eq("filed ahead", s.seen(karin, mirjam), work+"=filed "+diplomas+"=nothing "+firstAid+"=missing "+record+"=missing")
	_, err = s.ofTeam(mirjam, mirjam)
	want(t, "she reads it when she is here", err, codes.PermissionDenied, "user")
	out := &pieces[corev1.ListDocumentStatesResponse]{ctx: s.as(karin)}
	s.ok("the list", s.svc.ListDocumentStates(&corev1.ListDocumentStatesRequest{Team: true}, out))
	starts := ""
	for _, piece := range out.got {
		for _, x := range piece.People {
			if x.StartsOn != nil {
				starts += x.FirstName + " " + x.StartsOn.String() + ";"
			}
		}
	}
	if strings.Count(starts, ";") != 2 || !strings.Contains(starts, "Mirjam") || !strings.Contains(starts, "Lukas") {
		t.Errorf("who comes: %s", starts)
	}
	s.change(s.kindID(record), func(k *corev1.DocumentKind) {
		k.Scope = &corev1.DocumentScope{OnlyPeople: true, UserIds: []string{s.user(petra), s.user(mirjam)}}
		k.Letter = &corev1.DocumentLetter{SendOn: date(2026, 11, 18)}
	})
	sent, err := s.svc.SendDocumentLetter(s.as(karin), &corev1.SendDocumentLetterRequest{IdempotencyKey: key(), KindId: s.kindID(record)})
	if err != nil || sent.People != 1 || s.told(papers.OfTeam(papers.KindLetter)) != "Petra" {
		t.Errorf("the letter: %v, %v, %s", sent, err, s.told(papers.OfTeam(papers.KindLetter)))
	}

	// The exit was entered long after the last day: the years count from the day it was carried out.
	s.exec(`DELETE FROM role_terms WHERE user_id = $1::uuid`, s.user(lukas))
	s.exec(`UPDATE staff_exits SET ended_at = '2026-06-01 03:30+02' WHERE user_id = $1::uuid`, s.user(lukas))
	s.ok("the night", papers.Maintain(ctx, s.pool, s.clock.Now()))
	s.eq("not yet a year", s.text(`SELECT count(*)::text FROM staff_documents WHERE user_id = $1::uuid`, s.user(lukas)), "1")
	s.exec(`UPDATE staff_exits SET ended_at = '2024-08-01 03:30+02' WHERE user_id = $1::uuid`, s.user(lukas))
	s.ok("the night", papers.Maintain(ctx, s.pool, s.clock.Now()))
	s.eq("over", s.text(`SELECT count(*)::text FROM staff_documents WHERE user_id = $1::uuid`, s.user(lukas)), "0")
}

// UJ-17.E206: he left, came back, and his last function ended yesterday, but the end could not be carried out for him: the exit of before counts for nothing, and the night deletes nothing.
func TestTeam_whoCameBackAndEnds(t *testing.T) {
	t.Parallel()
	s := newSite(t)
	year := int32(1)
	s.change(s.kindID(work), func(k *corev1.DocumentKind) { k.KeptYears = &year }) // so that the exit of 2024 would delete it
	s.mustSendTeam(karin, lukas, work, "")
	s.exec(`INSERT INTO staff_exits (user_id, last_day, state, planned_at, ended_at, row_version) VALUES ($1::uuid, '2024-07-31', 'DONE', '2024-06-01', '2024-08-01 03:30+02', 1)`, s.user(lukas))
	s.exec(`INSERT INTO role_terms (user_id, role, valid_until, given_at) SELECT user_id, $2, '2026-11-17', '2026-08-01' FROM users WHERE user_id = $1::uuid`, s.user(lukas), int32(authz.RoleTeacher))
	s.eq("his function is over", s.text(`SELECT (roles_at(user_id, roles, $2) = 0 AND roles <> 0)::text FROM users WHERE user_id = $1::uuid`, s.user(lukas), s.clock.Now()), "true")
	s.ok("the night", papers.Maintain(context.Background(), s.pool, s.clock.Now()))
	s.eq("nothing is deleted", s.text(`SELECT count(*)::text FROM staff_documents`), "1")
	_, err := s.ofTeam(karin, lukas)
	s.ok("the leadership reads on", err)
	_, err = s.ofTeam(lukas, lukas)
	want(t, "he does not", err, codes.PermissionDenied, "user")
	// Once the end is carried out it counts from its own day.
	s.leaves(lukas, "2026-11-17")
	s.ok("the night", papers.Maintain(context.Background(), s.pool, s.clock.Now()))
	s.eq("his year begins", s.text(`SELECT count(*)::text FROM staff_documents`), "1")
}

// The live events reach only whoever reads the kind, and the list offers the letter only where it can be sent.
func TestTeam_whoIsToldAndWhatIsOffered(t *testing.T) {
	t.Parallel()
	s := newSite(t)
	scopes := func() string {
		return s.text(`SELECT scopes::text FROM domain_events WHERE type = $1 ORDER BY event_id DESC LIMIT 1`, papers.EventType)
	}
	told := func(what string, want ...string) {
		t.Helper()
		got := scopes()
		for _, name := range []string{karin, andrea, petra, lukas, mirjam} {
			if strings.Contains(got, s.user(name)) != slices.Contains(want, name) {
				t.Errorf("%s: %s told %v", what, name, !slices.Contains(want, name))
			}
		}
		if strings.Contains(got, "office") || strings.Contains(got, "school") {
			t.Errorf("%s: %s", what, got)
		}
	}
	s.mustSendTeam(karin, petra, work, "")
	told("a kind of the leadership", karin, petra)
	s.change(s.kindID(diplomas), func(k *corev1.DocumentKind) { k.Internal = true })
	s.mustSendTeam(karin, petra, diplomas, "")
	told("an internal one", karin)
	s.mustSend(mirjam, s.leo, s.dentist, "")
	told("of a child", karin, andrea, mirjam)
	s.change(s.dentist, func(k *corev1.DocumentKind) {
		k.CoachReads, k.Office = true, corev1.DocumentOffice_DOCUMENT_OFFICE_NONE
	})
	s.mustSend(mirjam, s.leo, s.dentist, "")
	told("with the coach, without the secretariat", karin, mirjam, lukas)

	offered := func(who string) bool {
		all, err := s.list(who)
		s.ok("the list", err)
		return slices.ContainsFunc(all.Kinds, func(k *corev1.DocumentStateKind) bool { return k.SendOn != nil })
	}
	set := func(office corev1.DocumentOffice, internal, stopped bool) {
		s.change(s.dentist, func(k *corev1.DocumentKind) {
			k.Office, k.Internal, k.Stopped = office, internal, stopped
			k.Letter = &corev1.DocumentLetter{SendOn: date(2026, 11, 18)}
		})
	}
	set(corev1.DocumentOffice_DOCUMENT_OFFICE_READS, false, false)
	s.eq("who only reads sends nothing", fmt.Sprint(offered(andrea), offered(karin)), "false true")
	set(corev1.DocumentOffice_DOCUMENT_OFFICE_CHECKS, false, false)
	s.eq("who checks does", offered(andrea), true)
	set(corev1.DocumentOffice_DOCUMENT_OFFICE_CHECKS, true, false)
	s.eq("an internal kind has none", offered(karin), false)
	set(corev1.DocumentOffice_DOCUMENT_OFFICE_CHECKS, false, true)
	s.eq("nor one that is switched off", offered(karin), false)

	// A yearly letter that did not go out waits for its day of the next school year.
	set(corev1.DocumentOffice_DOCUMENT_OFFICE_CHECKS, false, false)
	s.exec(`INSERT INTO academic_years (name, period, released_at) VALUES ('2027/28', '[2027-08-16,2028-07-31)', '2026-08-17')`)
	s.morning(2027, 8, 20)
	if l := s.kind(s.dentist).Letter; l.SentAt != nil || l.SendOn.Year != 2027 || l.SendOn.Month != 11 {
		t.Errorf("the letter of the next year: %+v", l)
	}
}
