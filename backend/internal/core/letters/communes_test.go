package letters_test

import (
	"context"
	"fmt"
	"io"
	"log/slog"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/protobuf/proto"

	"github.com/helios57/schulkern/backend/internal/clock"
	"github.com/helios57/schulkern/backend/internal/core/authz"
	"github.com/helios57/schulkern/backend/internal/core/childdata"
	"github.com/helios57/schulkern/backend/internal/core/jobs"
	"github.com/helios57/schulkern/backend/internal/core/letters"
	"github.com/helios57/schulkern/backend/internal/core/notify"
	"github.com/helios57/schulkern/backend/internal/core/session"
	corev1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/core/v1"
	"github.com/helios57/schulkern/backend/internal/testfx"
	"github.com/helios57/schulkern/backend/internal/testfx/namedfx"
)

const (
	talwil  = "Gemeinde Talwil"
	bergwil = "Gemeinde Bergwil"
)

// office is a site with two communes: Leo and Norah belong to Talwil, Mael to Bergwil, and everybody else to none.
type office struct {
	*site
	jobs            *jobs.Runner
	com             *letters.Communes
	box             *testfx.Mailbox
	talwil, bergwil string
}

func newOffice(t *testing.T, mailer notify.Mailer) *office {
	o := &office{site: newSite(t)}
	o.start(mailer)
	o.talwil = o.commune(talwil, "schule@talwil.example.ch")
	o.bergwil = o.commune(bergwil, "schule@bergwil.example.ch")
	for child, commune := range map[string]string{o.leo: o.talwil, o.nora: o.talwil, o.mael: o.bergwil} {
		o.belongs(child, "", commune)
	}
	return o
}

// start is a start of the server: with a mailer its operator switched the emails to the communes on.
func (o *office) start(mailer notify.Mailer) {
	o.t.Helper()
	o.on(o.keys(o.spec))
	if mailer != nil {
		o.svc.WithMail(mailer)
	}
	o.com = o.svc.Communes()
	o.jobs = jobs.NewRunner(o.pool, o.clock, slog.New(slog.NewTextHandler(io.Discard, nil)))
	o.ok("starting", o.svc.Start(context.Background(), o.jobs))
}

func (o *office) run() {
	o.t.Helper()
	_, err := o.jobs.RunDue(context.Background())
	o.ok("the jobs", err)
}

func (o *office) commune(name, email string) string {
	o.t.Helper()
	out, err := o.com.SaveCommune(o.as(andrea), &corev1.SaveCommuneRequest{IdempotencyKey: key(), Commune: &corev1.Commune{Name: name, Email: email,
		Address: &corev1.Address{Street: "Dorfplatz", BuildingNumber: "1", PostalCode: "9998", Town: strings.TrimPrefix(name, "Gemeinde "), CountryCode: "CH"}}})
	o.ok(name, err)
	return out.Id
}

func (o *office) belongs(child, seen, commune string) {
	o.t.Helper()
	_, err := o.com.SetStudentCommune(o.as(andrea), &corev1.SetStudentCommuneRequest{IdempotencyKey: key(), StudentId: child, CommuneId: commune, SeenCommuneId: seen})
	o.ok("the commune of a child", err)
}

func (o *office) communes() *corev1.ListCommunesResponse {
	o.t.Helper()
	out, err := o.com.ListCommunes(o.as(andrea), &corev1.ListCommunesRequest{})
	o.ok("the communes", err)
	return out
}

// rules saves the rules with a change.
func (o *office) rules(more func(*corev1.CommuneRules)) error {
	o.t.Helper()
	was := o.communes()
	more(was.Rules)
	_, err := o.com.SaveCommuneRules(o.as(karin), &corev1.SaveCommuneRulesRequest{IdempotencyKey: key(), Rules: was.Rules, Version: was.Version})
	return err
}

// day sets the day of the preparation.
func (o *office) day(month, day int32) {
	o.t.Helper()
	o.ok("the day", o.rules(func(r *corev1.CommuneRules) { r.Month, r.Day = month, day }))
}

func (o *office) list() *corev1.ListConfirmationsResponse {
	o.t.Helper()
	out, err := o.com.ListConfirmations(o.as(andrea), &corev1.ListConfirmationsRequest{})
	o.ok("the confirmations", err)
	return out
}

// of is what stands under a commune; nil for nothing.
func (o *office) of(name string) *corev1.CommuneConfirmations {
	o.t.Helper()
	list := o.list().Communes
	if at := slices.IndexFunc(list, func(g *corev1.CommuneConfirmations) bool { return g.Name == name }); at >= 0 {
		return list[at]
	}
	return &corev1.CommuneConfirmations{}
}

// due are the children of what is due under a commune, with the kind.
func (o *office) due(name string) string {
	o.t.Helper()
	return names(o.of(name).Due)
}

func names(list []*corev1.Confirmation) string {
	var out []string
	for _, c := range list {
		text := c.ChildName
		if c.Entry {
			text += " (entry)"
		}
		if c.LastDay != nil {
			text += fmt.Sprintf(" until %d.%d.", c.LastDay.Day, c.LastDay.Month)
		}
		out = append(out, text)
	}
	return strings.Join(out, ", ")
}

func (o *office) finish(commune string, items ...*corev1.Confirmation) (string, error) {
	o.t.Helper()
	out, err := o.com.FinishConfirmations(o.as(andrea), &corev1.FinishConfirmationsRequest{IdempotencyKey: key(), CommuneId: commune, Items: items})
	return out.GetSendingId(), err
}

func (o *office) send(id string, byHand bool) error {
	o.t.Helper()
	_, err := o.com.SendConfirmations(o.as(andrea), &corev1.SendConfirmationsRequest{IdempotencyKey: key(), SendingId: id, ByHand: byHand})
	return err
}

func (o *office) settle(c *corev1.Confirmation, restore bool) error {
	o.t.Helper()
	_, err := o.com.SettleConfirmation(o.as(andrea), &corev1.SettleConfirmationRequest{IdempotencyKey: key(), Item: c, Restore: restore})
	return err
}

type confirmed struct {
	grpc.ServerStream
	pieces
}

func (p *confirmed) Context() context.Context { return p.ctx }
func (p *confirmed) Send(r *corev1.OpenConfirmationsResponse) error {
	return p.pieces.Send(&corev1.OpenLetterResponse{File: r.File})
}

func (o *office) file(who string, req *corev1.OpenConfirmationsRequest) (*pieces, error) {
	o.t.Helper()
	p := &confirmed{pieces: pieces{ctx: o.as(who)}}
	err := o.com.OpenConfirmations(req, p)
	return &p.pieces, err
}

func sendingFile(id string) *corev1.OpenConfirmationsRequest {
	return &corev1.OpenConfirmationsRequest{What: &corev1.OpenConfirmationsRequest_SendingId{SendingId: id}}
}

func dueFile(c *corev1.Confirmation) *corev1.OpenConfirmationsRequest {
	return &corev1.OpenConfirmationsRequest{What: &corev1.OpenConfirmationsRequest_Due{Due: c}}
}

// notices is how many notices of a kind there are.
func (o *office) notices(kind string) string {
	return o.text(`SELECT count(*)::text FROM notifications WHERE kind = $1`, kind)
}

// UJ-19.S54: the communes, the commune of a child, and removing one that has children.
func TestCommunes(t *testing.T) {
	o := newOffice(t, nil)
	list := o.communes()
	s := o.site
	s.eq("communes", fmt.Sprint(list.Communes[0].Name, list.Communes[0].Children, list.Communes[1].Name, list.Communes[1].Children), bergwil+"1"+talwil+"2")
	s.eq("nothing is on", fmt.Sprint(list.Rules.Month, list.MailOn, o.list().On, len(o.list().Communes)), "0 false false 0")
	fit := ""
	for _, x := range list.Templates {
		fit += fmt.Sprintln(x.Name, x.FitsSchool, x.FitsExit)
	}
	s.eq("templates that fit", fit, "Anmeldebestätigung false false\nAustrittsbestätigung false true\nSchnupperbestätigung false false\nSchulbestätigung true true\n")

	save := func(c *corev1.Commune) error {
		_, err := o.com.SaveCommune(o.as(andrea), &corev1.SaveCommuneRequest{IdempotencyKey: key(), Commune: c})
		return err
	}
	s.refused("no name", save(&corev1.Commune{Name: " "}), codes.InvalidArgument, "name")
	s.refused("email", save(&corev1.Commune{Name: "x", Email: "talwil"}), codes.InvalidArgument, "email")
	s.refused("address", save(&corev1.Commune{Name: "x", Address: &corev1.Address{Town: "Talwil"}}), codes.InvalidArgument, "address")
	s.refused("twice", save(&corev1.Commune{Name: "gemeinde talwil"}), codes.AlreadyExists, "name")
	s.refused("gone", save(&corev1.Commune{Id: key(), Name: "x"}), codes.NotFound, "commune")
	s.refused("stale", save(&corev1.Commune{Id: o.talwil, Name: "x", Version: 9}), codes.Aborted, "stale")
	s.ok("changing", save(&corev1.Commune{Id: o.talwil, Name: talwil, Email: "post@talwil.example.ch", Version: 1}))

	set := func(who, child, seen, commune string) error {
		_, err := o.com.SetStudentCommune(o.as(who), &corev1.SetStudentCommuneRequest{IdempotencyKey: key(), StudentId: child, CommuneId: commune, SeenCommuneId: seen})
		return err
	}
	s.refused("seen another", set(andrea, o.leo, o.bergwil, ""), codes.Aborted, "stale")
	s.refused("no such commune", set(andrea, o.leo, o.talwil, key()), codes.NotFound, "commune")
	s.refused("no commune at all", set(andrea, o.leo, o.talwil, "x"), codes.NotFound, "commune")
	s.refused("no such child", set(andrea, key(), "", o.talwil), codes.NotFound, "student")
	s.refused("no child", set(andrea, "", "", o.talwil), codes.NotFound, "student")
	o.guardian(andrea, o.leo)
	s.refused("her own child", set(andrea, o.leo, o.talwil, o.bergwil), codes.PermissionDenied, "student")
	_, err := o.com.GetStudentCommune(o.as(andrea), &corev1.GetStudentCommuneRequest{StudentId: o.leo})
	s.refused("reading that of her own child", err, codes.PermissionDenied, "student")
	_, err = o.com.GetStudentCommune(o.as(andrea), &corev1.GetStudentCommuneRequest{StudentId: key()})
	s.refused("reading that of nobody", err, codes.NotFound, "student")
	_, err = o.com.GetStudentCommune(o.as(andrea), &corev1.GetStudentCommuneRequest{})
	s.refused("reading without a child", err, codes.NotFound, "student")
	got, err := o.com.GetStudentCommune(o.as(karin), &corev1.GetStudentCommuneRequest{StudentId: o.leo})
	s.ok("reading", err)
	s.eq("of Leo", fmt.Sprint(got.Name, len(got.Communes)), talwil+"2")

	remove := func(id string, version int64, children int32) (int32, error) {
		out, err := o.com.RemoveCommune(o.as(andrea), &corev1.RemoveCommuneRequest{IdempotencyKey: key(), Id: id, Version: version, ConfirmedChildren: children})
		return out.GetChildren(), err
	}
	n, err := remove(o.talwil, 2, 0)
	s.ok("asking", err)
	s.eq("children named", n, 2)
	n, err = remove(o.talwil, 2, 1)
	s.ok("another number", err)
	s.eq("still there", fmt.Sprint(n, len(o.communes().Communes)), "2 2")
	_, err = remove(o.talwil, 1, 2)
	s.refused("stale", err, codes.Aborted, "stale")
	n, err = remove(o.talwil, 2, 2)
	s.ok("removing", err)
	s.eq("gone", fmt.Sprint(n, len(o.communes().Communes), s.text(`SELECT count(*)::text FROM student_communes`)), "0 11")
	_, err = remove(o.talwil, 2, 2)
	s.refused("twice", err, codes.NotFound, "commune")
	s.eq("audit", s.text(`SELECT string_agg(field || ':' || before_value || '>' || coalesce(after_value, ''), ' ' ORDER BY entry_id) FROM admin_audit_log WHERE action = 'COMMUNES_CHANGED' AND field = 'commune' AND before_value = $1`, talwil),
		"commune:"+talwil+">"+talwil+" commune:"+talwil+">")
}

// UJ-19.S55: on the day everything of the school year is ready with one notice, however often the job runs; nothing goes out while the mail is off.
func TestConfirmations_theYear(t *testing.T) {
	o := newOffice(t, nil)
	s := o.site
	o.run()
	s.eq("without a day there is no job", s.text(`SELECT count(*)::text FROM background_jobs WHERE kind = $1`, letters.JobCommuneDay), 0)
	s.refused("a day no year has", o.rules(func(r *corev1.CommuneRules) { r.Month, r.Day = 2, 30 }), codes.InvalidArgument, "day")
	s.refused("a template that says more", o.rules(func(r *corev1.CommuneRules) { r.Month, r.Day, r.SchoolTemplateId = 2, 10, o.schnuppern }), codes.FailedPrecondition, "placeholder:Schnupperdaten")
	s.refused("no template", o.rules(func(r *corev1.CommuneRules) { r.Month, r.Day, r.ExitTemplateId = 2, 10, "" }), codes.InvalidArgument, "exit_template_id")
	_, err := o.com.SaveCommuneRules(o.as(karin), &corev1.SaveCommuneRulesRequest{IdempotencyKey: key(), Rules: o.communes().Rules, Version: 9})
	s.refused("stale rules", err, codes.Aborted, "stale")
	o.day(2, 10)
	list := o.list()
	s.eq("tomorrow", fmt.Sprint(list.On, list.NextDay.Day, list.NextDay.Month, len(list.Communes), o.notices(letters.KindPrepared)), "true 10 2 00")

	o.clock.Set(time.Date(2027, 2, 10, 6, 1, 0, 0, clock.Zurich))
	o.run()
	o.clock.Set(time.Date(2027, 2, 11, 6, 1, 0, 0, clock.Zurich))
	o.run()
	all := s.text(`SELECT count(DISTINCT student_id)::text FROM student_enrollments WHERE active_period @> '2027-02-11'::date`)
	n := 0
	for _, g := range o.list().Communes {
		n += len(g.Due)
	}
	s.eq("every child once", n, all)
	s.eq("one notice each", s.text(`SELECT max(n)::text || ' ' || bool_or(u.first_name = 'Andrea')::text FROM (SELECT user_id, count(*) AS n FROM notifications WHERE kind = $1 GROUP BY user_id) x JOIN users u USING (user_id)`, letters.KindPrepared), "1 true")
	s.eq("prepared once", s.text(`SELECT count(*)::text FROM admin_audit_log WHERE field = 'confirmations_prepared' AND after_value = '2026/27'`), 1)
	s.eq("those of Talwil", o.due(talwil), "Leo Keller, Norah Keller")
	s.eq("no other day in this year", o.list().NextDay == nil, true)
	if g := o.list().Communes[0]; g.CommuneId != "" || len(g.Due) == 0 {
		t.Errorf("the children without a commune are not the first: %v", g)
	}

	// A child without a commune is given one, and stands under it.
	other := o.of("").Due[0]
	_, err = o.finish(o.talwil, other)
	s.refused("without a commune", err, codes.FailedPrecondition, "missing")
	_, err = o.file(andrea, dueFile(other))
	s.refused("the preview without a commune", err, codes.FailedPrecondition, "missing")
	o.belongs(other.StudentId, "", o.talwil)
	s.eq("under Talwil now", strings.Contains(o.due(talwil), other.ChildName), true)
	_, err = o.finish(o.talwil, other)
	s.refused("she had seen it without", err, codes.Aborted, "stale")
	o.belongs(other.StudentId, o.talwil, "")

	// The preview stores nothing; finished, it is one file with a letter for each child and nothing of another commune.
	due := o.of(talwil).Due
	s.home(sandra, "Seeweg")
	s.home(reto, "Bergweg")
	p, err := o.file(andrea, dueFile(due[0]))
	s.ok("the preview", err)
	s.shows(p, talwil, "Dorfplatz 1", "9998 Talwil", "Schulbestätigung für Leo Keller", karin)
	s.eq("nothing is stored", s.text(`SELECT count(*)::text FROM letters`), 0)
	_, err = o.finish(o.bergwil, due...)
	s.refused("for another commune", err, codes.FailedPrecondition, "missing")
	_, err = o.finish(key(), due...)
	s.refused("for no commune", err, codes.NotFound, "commune")
	_, err = o.finish(o.talwil)
	s.refused("nothing", err, codes.InvalidArgument, "items")
	_, err = o.finish(o.talwil, due[0], due[0])
	s.refused("twice the same", err, codes.Aborted, "stale")
	id, err := o.finish(o.talwil, due...)
	s.ok("finishing", err)
	x := o.of(talwil)
	s.eq("finished", fmt.Sprint(len(x.Due), x.Mails, x.Sendings[0].State, x.Sendings[0].MayMail, names(x.Sendings[0].Confirmations), x.Sendings[0].FinishedBy),
		"0 false SENDING_STATE_FINISHED falseLeo Keller, Norah Keller"+andrea)
	p, err = o.file(karin, sendingFile(id))
	s.ok("the file", err)
	s.eq("its name", p.name, "Bestätigungen-Gemeinde-Talwil-2027-02-11.pdf")
	s.shows(p, "Schulbestätigung für Leo Keller", "Schulbestätigung für Norah Keller")
	if shows(p, "Schulbestätigung für Mael Wyss") || shows(p, bergwil) || shows(p, "Mirjam Keller") {
		t.Error("the file names somebody else")
	}
	_, err = o.finish(o.talwil, due[0])
	s.refused("again", err, codes.Aborted, "stale")

	// While the mail is off no call sends one.
	s.refused("by email", o.send(id, false), codes.FailedPrecondition, "mail_off")
	o.run()
	s.eq("no job either", s.text(`SELECT count(*)::text FROM background_jobs WHERE kind = $1`, letters.JobCommuneMail), 0)
	letter := s.text(`SELECT letter_id::text FROM letters WHERE student_id = $1::uuid AND for_commune`, s.leo)
	_, err = s.svc.RemoveLetter(s.as(andrea), &corev1.RemoveLetterRequest{IdempotencyKey: key(), Id: letter})
	s.refused("deleting it as a letter", err, codes.FailedPrecondition, "commune")
	s.eq("the parents have nothing yet", o.notices(letters.KindSent), 0)
	s.ok("sent it herself", o.send(id, true))
	s.refused("twice", o.send(id, true), codes.FailedPrecondition, "out")
	s.refused("no such sending", o.send(key(), true), codes.NotFound, "sending")
	s.eq("the state", o.of(talwil).Sendings[0].State, corev1.SendingState_SENDING_STATE_BY_HAND)
	s.eq("audit", s.text(`SELECT string_agg(DISTINCT field, ' ' ORDER BY field) FROM admin_audit_log WHERE action = 'COMMUNES_CHANGED' AND (field LIKE 'confirmation%')`),
		"confirmation_finished confirmation_opened confirmations_by_hand confirmations_opened confirmations_prepared")
}

// UJ-19.S57: the parents get the copy in their household, once the commune has it.
func TestConfirmations_copies(t *testing.T) {
	o := newOffice(t, nil)
	s := o.site
	s.home(sandra, "Seeweg")
	s.home(reto, "Bergweg")
	o.day(2, 9)
	id, err := o.finish(o.bergwil, o.of(bergwil).Due...)
	s.ok("finishing", err)
	s.eq("a copy for each household", s.text(`SELECT string_agg(addressed_to, ', ' ORDER BY addressed_to) FROM letters WHERE student_id = $1::uuid AND NOT for_commune`, s.mael), reto+", "+sandra)
	mine := func(who string) *corev1.ListMyLettersResponse {
		out, err := s.svc.ListMyLetters(s.as(who), &corev1.ListMyLettersRequest{})
		s.ok("her letters", err)
		return out
	}
	s.eq("not before", len(mine(sandra).Letters), 0)
	s.ok("sent", o.send(id, true))
	got := mine(sandra).Letters
	s.eq("Sandra has hers", len(got), 1)
	p, err := s.open(sandra, got[0].Id)
	s.ok("opening it", err)
	s.shows(p, sandra, "Seeweg 1")
	if shows(p, reto) || shows(p, "Bergweg 1") {
		t.Error("the copy of Sandra names Reto's household")
	}
	forCommune := s.text(`SELECT letter_id::text FROM letters WHERE student_id = $1::uuid AND for_commune`, s.mael)
	if _, err := s.open(sandra, forCommune); err == nil {
		t.Error("a mother opened the letter to the commune")
	}
	s.eq("a neutral notice for each of them", s.text(`SELECT string_agg(u.first_name, ' ' ORDER BY u.first_name) FROM notifications n JOIN users u USING (user_id) WHERE n.kind = $1`, letters.KindSent), "Reto Sandra")
	list, err := s.svc.ListLetters(s.as(andrea), &corev1.ListLettersRequest{StudentId: s.mael})
	s.ok("the office's list", err)
	n := 0
	for _, l := range list.Letters {
		if l.ForCommune {
			n++
			s.eq("addressed to", l.AddressedTo, bergwil)
		}
	}
	s.eq("one of three is for the commune", fmt.Sprint(n, len(list.Letters)), "1 3")
}

// UJ-19.S54: the commune in the directory of a child's data: the form and the lists have it from there, and what a family wrote takes effect when the office takes it over.
func TestCommunes_inTheDataOfAChild(t *testing.T) {
	o := &office{site: newSite(t)}
	s, ctx := o.site, context.Background()
	o.start(nil)
	field := func() (f childdata.Field, ok bool) {
		s.ok("the fields", pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
			fields, err := s.dir.Fields(ctx, tx)
			if at := slices.IndexFunc(fields, func(f childdata.Field) bool { return f.Key == letters.KeyCommune }); at >= 0 {
				f, ok = fields[at], true
			}
			return err
		}))
		return f, ok
	}
	if _, ok := field(); ok {
		t.Error("a school without communes has the field")
	}
	one, other := o.commune(talwil, ""), o.commune(bergwil, "")
	f, _ := field()
	s.eq("without a day the form says nothing", fmt.Sprint(f.Note, len(f.Options)), "2")
	o.day(9, 1)
	f, _ = field()
	s.eq("the sentence for the parents", f.Proto().Note, "COMMUNE_YEARLY")
	karin := session.Principal{UserID: s.user(karin), Roles: authz.RoleSchoolAdmin}
	take := func(commune string) error {
		return pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
			return f.Take(ctx, tx, childdata.Taking{Now: s.clock.Now(), Actor: karin, Student: s.leo, After: childdata.Text(commune)})
		})
	}
	s.ok("taking it over", take(one))
	s.ok("the same again", take(one))
	s.ok("another one", take(other))
	s.ok("reading", pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		v, err := f.Read(ctx, tx, s.clock.Now(), "", s.leo)
		s.eq("of Leo", v.GetText(), other)
		if err != nil {
			return err
		}
		each, err := f.ReadEach(ctx, tx, s.clock.Now(), []string{s.leo, s.nora})
		s.eq("of both", fmt.Sprint(len(each), each[s.leo].Value.GetText()), "1"+other)
		return err
	}))
	s.eq("audit", s.text(`SELECT string_agg(coalesce(before_value, '') || '>' || after_value, ' ' ORDER BY entry_id) FROM admin_audit_log WHERE field = 'child_commune'`), ">"+talwil+" "+talwil+">"+bergwil)
}

// REQ-CUST-SAFE-012: a secretary whom a pickup restriction keeps from Leo learns of no number and no file that he is there.
func TestCommunes_forSomebodyNamed(t *testing.T) {
	o := newOffice(t, nil)
	s := o.site
	o.day(2, 9)
	id, err := o.finish(o.talwil, o.of(talwil).Due...)
	s.ok("finishing", err)
	ctx := o.as(andrea)
	pool, guard := namedfx.Named(t, ctx, s.pool, s.clock, s.leo)
	o.with(pool, o.keys(o.spec))
	com := o.svc.Communes()
	const rpc = "/schulkern.core.v1.CommuneService/"
	read := &corev1.ListCommunesRequest{}
	list, err := com.ListCommunes(guard(ctx, rpc+"ListCommunes", read), read)
	s.ok("the communes", err)
	at := slices.IndexFunc(list.Communes, func(c *corev1.Commune) bool { return c.Id == o.talwil })
	s.eq("only Norah", list.Communes[at].Children, 1)
	remove := &corev1.RemoveCommuneRequest{IdempotencyKey: key(), Id: o.talwil, Version: 1}
	out, err := com.RemoveCommune(guard(ctx, rpc+"RemoveCommune", remove), remove)
	s.ok("asking", err)
	s.eq("the same number", out.Children, 1)
	due := &corev1.ListConfirmationsRequest{}
	all, err := com.ListConfirmations(guard(ctx, rpc+"ListConfirmations", due), due)
	s.ok("the confirmations", err)
	if strings.Contains(fmt.Sprint(all), "Leo Keller") {
		t.Errorf("the list names Leo: %v", all)
	}
	err = com.OpenConfirmations(sendingFile(id), &confirmed{pieces: pieces{ctx: guard(ctx, rpc+"OpenConfirmations", sendingFile(id))}})
	s.refused("a file from which Leo would be missing", err, codes.FailedPrecondition, "incomplete")
}

type counting struct {
	notify.Mailer
	sent []notify.Message
}

func (c *counting) Send(ctx context.Context, m notify.Message) error {
	c.sent = append(c.sent, m)
	return c.Mailer.Send(ctx, m)
}

// UJ-19.S57: with the mail on one click sends one email per commune; a failure stands at the commune and is sent again alone.
func TestConfirmations_mail(t *testing.T) {
	box := testfx.NewMailbox(t, clock.SystemClock{})
	mails := &counting{Mailer: box}
	o := newOffice(t, mails)
	s := o.site
	o.day(2, 9)
	req := &corev1.FinishConfirmationsRequest{IdempotencyKey: key(), CommuneId: o.talwil, Items: o.of(talwil).Due}
	first, err := o.com.FinishConfirmations(o.as(andrea), req)
	s.ok("finishing", err)
	again, err := o.com.FinishConfirmations(o.as(andrea), proto.CloneOf(req))
	s.ok("the second click", err)
	s.eq("the same", fmt.Sprint(again.SendingId, again.Mails), first.SendingId+"true")
	req.IdempotencyKey = key()
	_, err = o.com.FinishConfirmations(o.as(andrea), req)
	s.refused("a click of somebody else", err, codes.Aborted, "stale")
	s.refused("while it waits", o.send(first.SendingId, false), codes.FailedPrecondition, "out")
	s.refused("by hand while it waits", o.send(first.SendingId, true), codes.FailedPrecondition, "out")
	leo := &corev1.Confirmation{StudentId: o.leo, Kind: corev1.ConfirmationKind_CONFIRMATION_KIND_SCHOOL, YearId: req.Items[0].YearId}
	s.refused("taking it back while it waits", o.settle(leo, true), codes.FailedPrecondition, "out")
	_, err = o.com.SetStudentCommune(o.as(andrea), &corev1.SetStudentCommuneRequest{IdempotencyKey: key(), StudentId: o.leo, SeenCommuneId: o.talwil})
	s.refused("moving Leo while it waits", err, codes.FailedPrecondition, "sending")

	// Bergwil's server refuses.
	box.Refuse("schule@bergwil.example.ch")
	other, err := o.finish(o.bergwil, o.of(bergwil).Due...)
	s.ok("Bergwil", err)
	o.run()
	o.run()
	s.eq("mails handed over", len(mails.sent), 2)
	got := box.To(t, "schule@talwil.example.ch")
	s.eq("one email for Talwil", len(got), 1)
	s.eq("with a file for each child", strings.Join(got[0].Files, " "), "Schulbestätigung-Leo-Keller.pdf Schulbestätigung-Norah-Keller.pdf")
	s.eq("the subject", got[0].Subject, "Bestätigungen der Spiel-Schule")
	if strings.Contains(got[0].Text, "Keller") {
		t.Errorf("the text names a child: %q", got[0].Text)
	}
	s.eq("Talwil", o.of(talwil).Sendings[0].State, corev1.SendingState_SENDING_STATE_SENT)
	x := o.of(bergwil).Sendings[0]
	s.eq("Bergwil", fmt.Sprint(x.State, x.Failure, x.MayMail), "SENDING_STATE_FAILEDrejectedtrue")
	s.eq("no copy before the commune has it", s.text(`SELECT count(*)::text FROM letter_recipients r JOIN letters l USING (letter_id) WHERE l.student_id = $1::uuid AND r.sent_at IS NOT NULL`, s.mael), 0)
	box.Refuse("")
	s.ok("again", o.send(other, false))
	o.run()
	s.eq("Bergwil has it", fmt.Sprint(o.of(bergwil).Sendings[0].State, len(box.To(t, "schule@bergwil.example.ch")), len(box.To(t, "schule@talwil.example.ch"))), "SENDING_STATE_SENT 1 1")
	s.refused("taking back what is out", o.settle(leo, true), codes.FailedPrecondition, "out")
	s.ok("no second job sends it", pgx.BeginFunc(context.Background(), s.pool, func(tx pgx.Tx) error {
		_, err := tx.Exec(context.Background(), `UPDATE background_jobs SET status = 'QUEUED', run_at = $2 WHERE kind = $1`, letters.JobCommuneMail, s.clock.Now())
		return err
	}))
	o.run()
	s.eq("still", len(mails.sent), 3)
}

// UJ-19.E54: what else can stop an email.
//
// @UJ-19.E54
func TestConfirmations_mailFailures(t *testing.T) {
	box := testfx.NewMailbox(t, clock.SystemClock{})
	mails := &counting{Mailer: box}
	o := newOffice(t, mails)
	s := o.site
	o.day(2, 9)
	id, err := o.finish(o.talwil, o.of(talwil).Due...)
	s.ok("finishing", err)
	state := func() string {
		x := o.of(talwil).Sendings[0]
		return fmt.Sprint(x.State, " ", x.Failure)
	}
	email := func(v string) { s.exec(`UPDATE communes SET email = $2 WHERE commune_id = $1::uuid`, o.talwil, v) }

	// The operator switched it off meanwhile.
	o.start(nil)
	o.run()
	s.eq("switched off", state(), "SENDING_STATE_FAILED mail_off")
	o.start(mails)
	s.ok("again", o.send(id, false))
	email("")
	o.run()
	s.eq("no address any more", state(), "SENDING_STATE_FAILED no_email")
	s.refused("without an address", o.send(id, false), codes.FailedPrecondition, "no_email")
	email("schule@talwil.example.ch")
	s.ok("again", o.send(id, false))
	s.exec(`UPDATE commune_sendings SET state = 'SENDING'`)
	o.run()
	s.eq("the server stopped in between", state(), "SENDING_STATE_FAILED interrupted")
	s.ok("again", o.send(id, false))
	stored := s.text(`SELECT encode(pdf_sealed, 'hex') FROM letters WHERE student_id = $1::uuid AND for_commune`, s.leo)
	s.exec(`UPDATE letters SET pdf_sealed = '\x01020304050607080910111213141516171819202122232425262728293031323334' WHERE student_id = $1::uuid AND for_commune`, s.leo)
	o.run()
	s.eq("a letter does not open", state(), "SENDING_STATE_FAILED unreadable")
	_, err = o.file(andrea, sendingFile(id))
	s.refused("nor for the office", err, codes.FailedPrecondition, "unreadable")
	s.exec(`UPDATE letters SET pdf_sealed = decode($2, 'hex') WHERE student_id = $1::uuid AND for_commune`, s.leo, stored)
	s.eq("nothing went out", len(mails.sent), 0)

	o.start(&notify.SMTP{Addr: "127.0.0.1:1", From: testfx.Sender, Clock: clock.SystemClock{}, DeliverReserved: true, Log: slog.New(slog.NewTextHandler(io.Discard, nil))})
	s.ok("again", o.send(id, false))
	o.run()
	s.eq("no mail server", state(), "SENDING_STATE_FAILED unavailable")
	s.ok("again", o.send(id, false))
	s.clock.Advance(4 * time.Hour)
	s.eq("one that waits too long may be sent again", o.of(talwil).Sendings[0].MayMail, true)

	// The office takes one back, and finishes it anew.
	o.start(mails)
	o.run()
	s.eq("it went out after all", state(), "SENDING_STATE_SENT ")
	s.eq("once", len(box.To(t, "schule@talwil.example.ch")), 1)
}

// UJ-19.S56: hints for a child who enters or leaves during the year, and none at the end of the last grade.
func TestConfirmations_enterAndLeave(t *testing.T) {
	o := newOffice(t, nil)
	s := o.site
	// The day of this year is over when the school sets it: whoever is there already is no concern of it.
	o.day(9, 1)
	s.eq("nobody", len(o.list().Communes), 0)
	s.eq("the next year", o.list().NextDay == nil, true)

	enrol := func(first, day string) string {
		id := s.text(`INSERT INTO students (preferred_locale, first_name, last_name, birth_date, entered_on, created_at, updated_at) VALUES ('de-CH', $1, 'Brunner', '2017-04-02', $2::date, $3, $3) RETURNING student_id::text`, first, day, s.clock.Now())
		s.exec(`INSERT INTO student_enrollments (student_id, active_period, grade, class_id, coach_user_id) SELECT $1::uuid, daterange($2::date, upper(e.active_period)), 4, e.class_id, e.coach_user_id
			FROM student_enrollments e WHERE e.student_id = $3::uuid`, id, day, s.leo)
		return id
	}
	timo := enrol("Timo", "2027-03-01")
	o.belongs(timo, "", o.talwil)
	s.eq("she has not come yet", o.due(talwil), "")
	s.clock.Set(time.Date(2027, 3, 1, 9, 0, 0, 0, clock.Zurich))
	s.eq("she enters", o.due(talwil), "Timo Brunner (entry)")
	hint := o.of(talwil).Due[0]
	s.ok("discarding", o.settle(hint, false))
	s.refused("twice", o.settle(hint, false), codes.Aborted, "stale")
	s.eq("discarded", fmt.Sprint(o.due(talwil), names(o.list().Discarded)), "Timo Brunner")
	s.ok("after all", o.settle(hint, true))
	s.refused("nothing to take back", o.settle(hint, true), codes.Aborted, "stale")
	s.refused("no kind", o.settle(&corev1.Confirmation{StudentId: timo, YearId: hint.YearId}, true), codes.InvalidArgument, "items")
	id, err := o.finish(o.talwil, o.of(talwil).Due...)
	s.ok("finishing", err)

	// Leo leaves on 31 March; the entered day is enough.
	leave := func(child, day string) {
		s.exec(`UPDATE student_enrollments SET active_period = daterange(lower(active_period), $2::date + 1) WHERE student_id = $1::uuid`, child, day)
	}
	leave(s.leo, "2027-03-31")
	s.eq("Leo", o.due(talwil), "Leo Keller until 31.3.")
	exit := o.of(talwil).Due[0]
	p, err := o.file(andrea, dueFile(exit))
	s.ok("the preview", err)
	s.shows(p, "Austrittsbestätigung für Leo Keller")
	if !strings.Contains(p.name, "Austrittsbestätigung") {
		t.Errorf("the file: %q", p.name)
	}
	gone, err := o.finish(o.talwil, exit)
	s.ok("finishing the exit", err)
	leave(s.leo, "2027-04-02")
	s.eq("a corrected day", o.due(talwil), "Leo Keller until 2.4.")
	s.ok("takes the first one back", o.settle(exit, true))
	s.eq("its letters are gone", s.text(`SELECT count(*)::text FROM commune_sendings WHERE sending_id = $1::uuid`, gone), 0)

	// A change of class is no leaving.
	s.exec(`UPDATE student_enrollments SET active_period = daterange(lower(active_period), '2027-04-05') WHERE student_id = $1::uuid`, s.nora)
	s.exec(`INSERT INTO student_enrollments (student_id, active_period, grade, class_id, coach_user_id) SELECT student_id, daterange('2027-04-05', '2027-07-03'), grade, class_id, coach_user_id FROM student_enrollments WHERE student_id = $1::uuid`, s.nora)
	s.eq("Norah only changes the class", o.due(talwil), "Leo Keller until 2.4.")

	// The child moves: what is not out waits again, under the new commune.
	o.belongs(timo, o.talwil, o.bergwil)
	s.eq("under Bergwil", fmt.Sprint(o.due(bergwil), s.text(`SELECT count(*)::text FROM letters WHERE student_id = $1::uuid`, timo)), "Timo Brunner (entry)0")
	_, err = o.file(andrea, sendingFile(id))
	s.refused("the old file is gone", err, codes.NotFound, "sending")

	// Off: nothing is due, and nobody hears of it.
	s.ok("off", o.rules(func(r *corev1.CommuneRules) { r.Month, r.Day = 0, 0 }))
	s.eq("nothing is due", fmt.Sprint(o.list().On, len(o.list().Communes)), "false 0")
	s.eq("no notice at all", o.notices(letters.KindPrepared), 0)
}

// UJ-19.E55: at the end of the school year nobody of the last grade is a hint, and whoever else does not come back is one.
//
// @UJ-19.E55
func TestConfirmations_theEndOfTheYear(t *testing.T) {
	o := newOffice(t, nil)
	s := o.site
	s.ok("the rules", o.rules(func(r *corev1.CommuneRules) { r.Month, r.Day = 9, 1 }))
	s.exec(`UPDATE student_enrollments SET grade = 11 WHERE student_id = $1::uuid`, s.nora)
	s.exec(`WITH y AS (INSERT INTO academic_years (name, period, released_at) VALUES ('2027/28', '[2027-08-16,2028-07-01)', '2027-06-01') RETURNING academic_year_id),
		c AS (INSERT INTO classes (academic_year_id, name) SELECT academic_year_id, 'Alle' FROM y RETURNING class_id)
		INSERT INTO student_enrollments (student_id, active_period, grade, class_id) SELECT e.student_id, '[2027-08-16,2028-07-01)', 5, c.class_id
		FROM student_enrollments e, c WHERE e.student_id NOT IN ($1::uuid, $2::uuid)`, s.nora, s.leo)
	s.clock.Set(time.Date(2027, 8, 20, 9, 0, 0, 0, clock.Zurich))
	s.eq("nobody can tell yet", o.due(talwil), "")
	s.clock.Set(time.Date(2027, 9, 20, 9, 0, 0, 0, clock.Zurich))
	s.eq("Leo did not come back, Norah finished school", o.due(talwil), "Leo Keller until 2.7.")
	o.run()
	s.eq("the new year is prepared", fmt.Sprint(o.notices(letters.KindPrepared) != "0", o.due(bergwil)), "trueMael Wyss")
}

// A template in use, somebody's own child, and what goes after two years.
func TestConfirmations_limits(t *testing.T) {
	o := newOffice(t, nil)
	s := o.site
	o.day(2, 9)
	templates, err := s.svc.GetLetterSettings(s.as(karin), &corev1.GetLetterSettingsRequest{})
	s.ok("the templates", err)
	for _, x := range templates.Templates {
		if x.Id != s.bill {
			continue
		}
		_, err := s.svc.RemoveLetterTemplate(s.as(karin), &corev1.RemoveLetterTemplateRequest{IdempotencyKey: key(), Id: x.Id, Version: x.Version})
		s.refused("removing the template", err, codes.FailedPrecondition, "in_use")
		x.Texts[0].Body += " {Eintrittsdatum}"
		_, err = s.svc.SaveLetterTemplate(s.as(karin), &corev1.SaveLetterTemplateRequest{IdempotencyKey: key(), Template: x})
		s.refused("a word a commune does not get", err, codes.FailedPrecondition, "placeholder:Eintrittsdatum")
	}

	id, err := o.finish(o.talwil, o.of(talwil).Due...)
	s.ok("finishing", err)
	o.guardian(andrea, s.leo)
	own := o.of(talwil).Sendings[0].Confirmations[0]
	s.eq("her own child", fmt.Sprint(own.ChildName, own.Own), "Leo Kellertrue")
	_, err = o.file(andrea, sendingFile(id))
	s.refused("the file with her own child", err, codes.PermissionDenied, "student")
	s.refused("taking back that of her own child", o.settle(own, true), codes.PermissionDenied, "student")
	_, err = o.file(karin, sendingFile(id))
	s.ok("the other one may", err)
	o.guardian(andrea, s.mael)
	due := o.of(bergwil).Due
	_, err = o.finish(o.bergwil, due...)
	s.refused("finishing that of her own child", err, codes.PermissionDenied, "student")
	_, err = o.file(andrea, dueFile(due[0]))
	s.refused("the preview of her own child", err, codes.PermissionDenied, "student")

	// A letter that is gone makes no file that looks complete.
	s.exec(`DELETE FROM letters WHERE student_id = $1::uuid`, s.nora)
	_, err = o.file(karin, sendingFile(id))
	s.refused("incomplete", err, codes.FailedPrecondition, "incomplete")
	_, err = o.file(karin, sendingFile(key()))
	s.refused("no such file", err, codes.NotFound, "sending")

	// The night deletes nothing that is not out, and after two years what was decided.
	s.exec(`UPDATE letter_settings SET letter_years = 0`)
	s.exec(`UPDATE student_enrollments SET active_period = daterange(lower(active_period), '2027-02-10') WHERE student_id = $1::uuid`, s.leo)
	s.clock.Set(time.Date(2028, 6, 1, 3, 30, 0, 0, clock.Zurich))
	s.ok("the night", letters.Maintain(context.Background(), s.pool, s.clock.Now()))
	s.eq("the letter for the commune stays", s.text(`SELECT count(*)::text FROM letters WHERE student_id = $1::uuid AND for_commune`, s.leo), 1)
	s.ok("sent", func() error {
		_, err := o.com.SendConfirmations(o.as(karin), &corev1.SendConfirmationsRequest{IdempotencyKey: key(), SendingId: id, ByHand: true})
		return err
	}())
	s.ok("the night", letters.Maintain(context.Background(), s.pool, s.clock.Now()))
	s.eq("then it goes", s.text(`SELECT count(*)::text FROM letters WHERE student_id = $1::uuid AND for_commune`, s.leo), 0)
	s.clock.Set(time.Date(2029, 3, 1, 3, 30, 0, 0, clock.Zurich))
	s.ok("the night", letters.Maintain(context.Background(), s.pool, s.clock.Now()))
	s.eq("after two years", s.text(`SELECT count(*)::text FROM commune_confirmations`), 0)
}
