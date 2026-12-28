package logins_test

import (
	"bytes"
	"context"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"google.golang.org/grpc/codes"

	"github.com/helios57/schulkern/backend/internal/core/audit"
	"github.com/helios57/schulkern/backend/internal/core/auth"
	"github.com/helios57/schulkern/backend/internal/domain/logins"
	loginsv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/logins/v1"
	"github.com/helios57/schulkern/backend/internal/pdf"
	"github.com/helios57/schulkern/backend/internal/pdf/pdftest"
	"github.com/helios57/schulkern/backend/internal/testfx/namedfx"
)

// drawn is a line of text on a page of pdftest.Plain.
var drawn = regexp.MustCompile(`\(([^()]*)\) Tj`)

func pages(doc []byte) int { return bytes.Count(doc, []byte("/Type /Page /Parent")) }

func (s *site) classOf(student string) string {
	s.t.Helper()
	return s.text(`SELECT class_id::text FROM student_enrollments WHERE student_id = $1::uuid`, student)
}

// UJ-17.S134: a slip holds the name of the child and her logins and nothing else; a class has a page for each child, and whoever has none is named.
func TestPrint_nothingButTheLogins(t *testing.T) {
	s := newSite(t)
	x := logins.Example
	out, err := s.svc.PrintLogins(s.as("Lukas Meier"), &loginsv1.PrintLoginsRequest{StudentId: s.nora})
	s.ok(err)
	doc := pdftest.Plain(out.Data)
	for _, line := range []string{"Norah Keller", "Zugangsdaten", x.Account, x.AccountAddress, x.Typing, x.UserField, x.CoveredField, x.PlainField, x.Nora.User, x.Nora.Covered,
		x.NoraTyping.User, x.NoraTyping.Covered, x.NoraTyping.Plain} {
		if !bytes.Contains(doc, pdf.Literal(line)) {
			t.Errorf("the slip lacks %q", line)
		}
	}
	// Her name, the title, two services with one address, five labels and five values: nothing about her class, birthday, number or address.
	if n := bytes.Count(doc, []byte(" Tj ET")); n != 15 || pages(doc) != 1 || out.FileName != "zugangsdaten.pdf" || out.ContentType != "application/pdf" {
		t.Errorf("%d lines on %d pages, %s", n, pages(doc), out.FileName)
	}
	class := s.classOf(s.nora)
	s.exec(`UPDATE students SET preferred_locale = 'fr-CH' WHERE student_id = $1::uuid`, s.nora)
	karin := s.as("Karin Tobler")
	s.clock.Advance(time.Minute)
	s.ok(s.save(karin, s.student("Tim Aebi"), s.account, set(s.covered2, "Neu-1")))
	s.clock.Advance(time.Minute)
	out, err = s.svc.PrintLogins(karin, &loginsv1.PrintLoginsRequest{ClassId: class})
	s.ok(err)
	doc = pdftest.Plain(out.Data)
	children := s.text(`SELECT count(*)::text FROM student_enrollments WHERE class_id = $1::uuid`, class)
	if pages(doc) != 2 || !bytes.Contains(doc, pdf.Literal("Données d'accès")) || children != "14" || len(out.Without) != 12 {
		t.Errorf("%d pages of %s children, without: %v", pages(doc), children, out.Without)
	}
	same(t, "the log", s.entries(), "PRINTED Lukas Meier/TEACHER Norah Lernplattform, Tipptrainer\nCHANGED Karin Tobler/SCHOOL_ADMIN Tim Lernplattform\n"+
		"PRINTED Karin Tobler/SCHOOL_ADMIN Tim Lernplattform\nPRINTED Karin Tobler/SCHOOL_ADMIN Norah Lernplattform, Tipptrainer")

	// A child somebody is kept from has no page in her pile, and nothing says that she is in the class (REQ-CUST-SAFE-012).
	_, guard := namedfx.Named(t, karin, s.pool, s.clock, s.nora)
	req := &loginsv1.PrintLoginsRequest{ClassId: class}
	out, err = s.svc.PrintLogins(guard(karin, "/schulkern.logins.v1.LoginsService/PrintLogins", req), req)
	if s.ok(err); pages(pdftest.Plain(out.Data)) != 1 || len(out.Barred) != 0 || slices.Contains(out.Without, "Norah Keller") || bytes.Contains(pdftest.Plain(out.Data), pdf.Literal("Norah Keller")) {
		t.Errorf("the pile of somebody who is kept from Nora: barred %v", out.Barred)
	}
	s.exec(`DELETE FROM pickup_restrictions`)
	s.exec(`DELETE FROM guardians WHERE user_id = $1::uuid`, s.person("Karin Tobler"))

	// Nor has her own child, whose logins she reads as its mother: the school prints them, not the family.
	s.link("Karin Tobler", s.nora, true)
	out, err = s.svc.PrintLogins(s.as("Karin Tobler"), &loginsv1.PrintLoginsRequest{ClassId: class})
	if s.ok(err); pages(pdftest.Plain(out.Data)) != 1 || strings.Join(out.Barred, ", ") != "Norah Keller" || bytes.Contains(pdftest.Plain(out.Data), pdf.Literal("Norah Keller")) {
		t.Errorf("the pile with her own child: barred %v", out.Barred)
	}
	s.exec(`DELETE FROM student_guardians WHERE guardian_id = (SELECT guardian_id FROM guardians WHERE user_id = $1::uuid)`, s.person("Karin Tobler"))

	// Whoever left has no page in the pile of the class any more.
	s.leaves(s.nora, "2026-11-18")
	if out, err = s.svc.PrintLogins(karin, &loginsv1.PrintLoginsRequest{ClassId: class}); err != nil || pages(pdftest.Plain(out.Data)) != 1 {
		t.Errorf("after she left: %v", err)
	}
}

func TestPrint_refusals(t *testing.T) {
	s := newSite(t)
	class, empty := s.classOf(s.jonas), s.classOf(s.student("Mara Egli"))
	karin := s.as("Karin Tobler")
	before := s.counts()
	for name, c := range map[string]struct {
		ctx     context.Context
		req     *loginsv1.PrintLoginsRequest
		code    codes.Code
		message string
	}{
		"an old second factor":       {s.since("Karin Tobler", time.Hour), &loginsv1.PrintLoginsRequest{ClassId: class}, codes.FailedPrecondition, auth.StepUpRequired},
		"a class for a coach":        {s.as("Lukas Meier"), &loginsv1.PrintLoginsRequest{ClassId: class}, codes.PermissionDenied, "class"},
		"a child she does not teach": {s.as("Petra Lang"), &loginsv1.PrintLoginsRequest{StudentId: s.nora}, codes.PermissionDenied, "student"},
		"a class for a mother":       {s.as("Mirjam Keller"), &loginsv1.PrintLoginsRequest{ClassId: class}, codes.PermissionDenied, "class"},
		"a mother of another child":  {s.as("Mirjam Keller"), &loginsv1.PrintLoginsRequest{StudentId: s.jonas}, codes.PermissionDenied, "student"},
		"a class without a login":    {karin, &loginsv1.PrintLoginsRequest{ClassId: empty}, codes.NotFound, "login"},
		"a child without a login":    {karin, &loginsv1.PrintLoginsRequest{StudentId: s.mael}, codes.NotFound, "login"},
		"neither":                    {karin, &loginsv1.PrintLoginsRequest{}, codes.InvalidArgument, "student_id"},
		"both":                       {karin, &loginsv1.PrintLoginsRequest{StudentId: s.nora, ClassId: class}, codes.InvalidArgument, "class_id"},
		"nobody":                     {context.Background(), nil, codes.Unauthenticated, ""},
	} {
		_, err := s.svc.PrintLogins(c.ctx, c.req)
		want(t, name, err, c.code, c.message)
	}
	same(t, "nothing was printed or logged", s.counts(), before)
	if _, err := s.svc.PrintLogins(s.as("Petra Lang"), &loginsv1.PrintLoginsRequest{StudentId: s.jonas}); err != nil {
		t.Errorf("a child she teaches: %v", err)
	}
}

// A long value goes on in the next line and many services on the next page: nothing of a login is ever cut on paper.
func TestPrint_nothingIsCut(t *testing.T) {
	s := newSite(t)
	s.exec(`UPDATE students SET first_name = 'Željko-Maximilian Alexander', last_name = 'Dvořák-Jovanović von Hohenlohe' WHERE student_id = $1::uuid`, s.mael)
	karin := s.as("Karin Tobler")
	address := "https://lernen.example.ch/" + strings.Repeat("sehr/lang/", 25)
	long := "Neu-" + strings.Repeat("abcdefghij", 19)
	for _, name := range []string{"A", "B", "C", "D"} {
		added, err := s.saveService(&loginsv1.LoginServiceSettings{Name: "Dienst " + name + strings.Repeat(" Wörterbuch", 4), Address: address, AllLevels: true, Fields: []*loginsv1.LoginField{{Name: "Eins"}, {Name: "Zwei", Secret: true}, {Name: "Drei"}}}, 0)
		s.ok(err)
		var list []*loginsv1.NewLoginValue
		for _, f := range []string{"Eins", "Zwei", "Drei"} {
			list = append(list, set(s.field(added.ServiceId, f), long))
		}
		s.ok(s.save(karin, s.mael, added.ServiceId, list...))
	}
	out, err := s.svc.PrintLogins(karin, &loginsv1.PrintLoginsRequest{StudentId: s.mael})
	s.ok(err)
	doc := pdftest.Plain(out.Data)
	var joined strings.Builder
	for _, part := range strings.Split(string(doc), "BT /F5 ")[1:] {
		joined.WriteString(part[strings.Index(part, "(")+1 : strings.Index(part, ")")])
	}
	if got := strings.Count(joined.String(), long); got != 12 || pages(doc) < 2 {
		t.Errorf("%d of 12 values are whole, on %d pages", got, pages(doc))
	}
	// Her name in its own letters, the name of a service and an address are broken too, never shortened.
	var whole []byte
	for _, m := range drawn.FindAllSubmatch(doc, -1) {
		whole = append(whole, m[1]...)
	}
	for text, n := range map[string]int{"Dvořák-Jovanović": pages(doc), "Željko-Maximilian": pages(doc), address: 4} {
		if got := bytes.Count(whole, bytes.Trim(pdf.Literal(text), "()")); got != n {
			t.Errorf("%q stands %d times on %d pages, want %d", text, got, pages(doc), n)
		}
	}
	if bytes.Contains(whole, bytes.Trim(pdf.Literal("…"), "()")) || bytes.Contains(whole, []byte("?")) {
		t.Error("something is cut or replaced")
	}
}

// UJ-17.S133: a guardian with custody gets the slip of her own child, the same as the school's; the child herself, a guardian who is only informed and one a
// pickup restriction names get none.
func TestPrint_family(t *testing.T) {
	s := newSite(t)
	of := func(who string) (*loginsv1.PrintLoginsResponse, error) {
		return s.svc.PrintLogins(s.as(who), &loginsv1.PrintLoginsRequest{StudentId: s.nora})
	}
	mother, err := of("Mirjam Keller")
	s.ok(err)
	school, err := of("Karin Tobler")
	s.ok(err)
	if !bytes.Equal(pdftest.Plain(mother.Data), pdftest.Plain(school.Data)) {
		t.Error("the slip of the mother is another one than the slip of the school")
	}
	if got, err := s.svc.GetStudentLogins(s.as("Mirjam Keller"), &loginsv1.GetStudentLoginsRequest{StudentId: s.nora}); err != nil || !got.CanPrint || got.ForSchool || got.BirthDate != nil {
		t.Errorf("her page: %v %v", got, err)
	}
	if _, err := s.svc.PrintLogins(s.since("Mirjam Keller", time.Hour), &loginsv1.PrintLoginsRequest{StudentId: s.nora}); err == nil {
		t.Error("an old sign-in prints")
	}
	_, err = of("Nora Keller")
	want(t, "the child herself", err, codes.PermissionDenied, "student")
	const custody = `UPDATE student_guardians SET custody = $3 WHERE student_id = $1::uuid AND guardian_id = (SELECT guardian_id FROM guardians WHERE user_id = $2::uuid)`
	s.exec(custody, s.nora, s.person("Mirjam Keller"), false)
	_, err = of("Mirjam Keller")
	want(t, "a guardian without custody", err, codes.PermissionDenied, "student")
	s.exec(custody, s.nora, s.person("Mirjam Keller"), true)
	s.bar("Mirjam Keller", s.nora, "[2027-06-01,)")
	_, err = of("Mirjam Keller")
	want(t, "a restriction that begins later", err, codes.PermissionDenied, "student")
}

// UJ-17.S180: the school switches uncovering and printing off in the log; a change is an entry all the same, and the switch is one row of the audit trail.
func TestLog_changesOnly(t *testing.T) {
	s := newSite(t)
	karin := s.as("Karin Tobler")
	services := s.svc.Services()
	save := func(on bool) {
		t.Helper()
		_, err := services.SaveLoginSettings(karin, &loginsv1.SaveLoginSettingsRequest{IdempotencyKey: key(), LogReads: on})
		s.ok(err)
	}
	read := func() {
		t.Helper()
		_, err := s.svc.RevealLogin(karin, &loginsv1.RevealLoginRequest{StudentId: s.nora, ServiceId: s.account})
		s.ok(err)
		_, err = s.svc.PrintLogins(s.as("Mirjam Keller"), &loginsv1.PrintLoginsRequest{StudentId: s.nora})
		s.ok(err)
	}
	logged := func() string {
		t.Helper()
		out, err := services.ListLoginLog(karin, &loginsv1.ListLoginLogRequest{})
		s.ok(err)
		set, err := services.ListLoginServices(karin, &loginsv1.ListLoginServicesRequest{})
		s.ok(err)
		if set.LogReads != out.LogReads {
			t.Errorf("the settings say %v, the log %v", set.LogReads, out.LogReads)
		}
		return strconv.FormatBool(out.LogReads) + " " + strconv.Itoa(len(out.Entries))
	}
	read()
	same(t, "by default", logged(), "true 2")
	save(false)
	save(false)
	read()
	same(t, "switched off", logged(), "false 2")
	s.ok(s.save(karin, s.nora, s.account, set(s.covered2, "Neu-1")))
	same(t, "a change", logged(), "false 3")
	save(true)
	read()
	same(t, "switched on again", logged(), "true 5")
	same(t, "the live events of the two switches", s.text(`SELECT count(*)::text FROM domain_events WHERE type = $1 AND entity_id = $2 AND payload = ''`, logins.EventChanged, audit.SchoolID), "2")
	same(t, "the audit trail", s.text(`SELECT string_agg(before_value || '>' || after_value, ' ' ORDER BY at, before_value DESC) FROM admin_audit_log WHERE field = 'login_log_reads'`), "true>false false>true")
	_, err := services.SaveLoginSettings(karin, &loginsv1.SaveLoginSettingsRequest{})
	want(t, "no key", err, codes.InvalidArgument, "idempotency_key")
	_, err = services.SaveLoginSettings(context.Background(), &loginsv1.SaveLoginSettingsRequest{})
	want(t, "nobody", err, codes.Unauthenticated, "")
}
