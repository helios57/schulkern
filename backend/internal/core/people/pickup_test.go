package people_test

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"github.com/helios57/schulkern/backend/internal/core/audit"
	"github.com/helios57/schulkern/backend/internal/core/authz"
	"github.com/helios57/schulkern/backend/internal/core/halfdays"
	"github.com/helios57/schulkern/backend/internal/core/notify"
	"github.com/helios57/schulkern/backend/internal/core/people"
	"github.com/helios57/schulkern/backend/internal/core/session"
	"github.com/helios57/schulkern/backend/internal/testfx"

	commonv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/common/v1"
	corev1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/core/v1"
)

// Whom a child is not handed over to, who may collect her, and the rights of a guardian from a day on (REQ-CUST-SAFE-012, REQ-CUST-GOV-010;
// UJ-10.S2, S3, S52).

func ymd(y, m, d int) *commonv1.LocalDate {
	return &commonv1.LocalDate{Year: int32(y), Month: int32(m), Day: int32(d)}
}

// asRoles is the context of a call by an account with the roles.
func (s *site) asRoles(userID string, roles authz.Role) context.Context {
	return session.WithPrincipal(context.Background(), session.Principal{UserID: userID, SessionID: "s-" + userID, Roles: roles})
}

func (s *site) want(what string, err error, want codes.Code, message string) {
	s.t.Helper()
	if status.Code(err) != want || status.Convert(err).Message() != message {
		s.t.Errorf("%s: %v, want %s %q", what, err, want, message)
	}
}

func (s *site) child(user, student string) *corev1.MyChild {
	s.t.Helper()
	got, err := s.svc.Family().ListMyChildren(s.asUser(user), &corev1.ListMyChildrenRequest{})
	if err != nil {
		s.t.Fatal(err)
	}
	for _, c := range got.GetChildren() {
		if c.GetStudentId() == student {
			return c
		}
	}
	return nil
}

func lastDay(d *commonv1.LocalDate) string {
	if d == nil {
		return "-"
	}
	return fmt.Sprintf("%04d-%02d-%02d", d.GetYear(), d.GetMonth(), d.GetDay())
}

// REQ-CUST-SAFE-012: the office notes at a child whom she is not handed over to, a guardian of hers or a name, and removes it again. The care staff and the office
// read it, the person herself does not; nobody is told, and as a guardian she reads the child as before.
func TestNoHandover(t *testing.T) {
	s := newSite(t)
	mael, leo := s.student("Mael", "Wyss"), s.student("Leo", "Keller")
	reto, retoUser := s.guardian("reto@example.ch")
	add := func(who string, n int, student, guardian, name string) error {
		_, err := s.svc.Pickup().AddNoHandover(s.as(who), &corev1.AddNoHandoverRequest{IdempotencyKey: key(n), StudentId: student, GuardianId: guardian, PersonName: name})
		return err
	}
	notes := func(ctx context.Context, student string) (out []*corev1.NotTo) {
		t.Helper()
		got, err := s.svc.GetPerson(ctx, &corev1.GetPersonRequest{Id: student})
		if err != nil {
			t.Fatal(err)
		}
		return got.GetPerson().GetNotTo()
	}
	names := func(list []*corev1.NotTo) string {
		var out []string
		for _, n := range list {
			out = append(out, n.GetName())
		}
		return strings.Join(out, ", ")
	}
	for i, x := range []struct{ student, guardian, name, message string }{
		{"x", "", "Peter Muster", "student_id"}, {key(1), "", "Peter Muster", "student_id"}, {mael, "", " ", "person"}, {mael, reto, "Peter Muster", "person"},
		{mael, "x", "", "person"}, {leo, reto, "", "person"}, {mael, "", strings.Repeat("a", 121), "person"},
	} {
		s.want(fmt.Sprint(x), add("UP-09", 10+i, x.student, x.guardian, x.name), codes.InvalidArgument, x.message)
	}
	for i, x := range []struct{ who, guardian, name string }{
		{"UP-12", reto, ""}, {"UP-09", "", " Peter Muster "}, {"UP-09", reto, ""}, {"UP-09", "", "Peter Muster"}, // the last two stand already
	} {
		if err := add(x.who, 30+i, mael, x.guardian, x.name); err != nil {
			t.Fatal(err)
		}
	}
	list := notes(s.as("UP-12"), mael)
	if names(list) != "Peter Muster, Reto Wyss" || len(notes(s.as("UP-12"), leo)) != 0 {
		t.Fatalf("the notes: %v", list)
	}
	if got := names(notes(s.asRoles(retoUser, authz.RoleGuardian|authz.RoleTeacher), mael)); got != "" {
		t.Errorf("Reto reads %q", got)
	}
	seen := func(ctx context.Context) string {
		t.Helper()
		out, err := s.svc.Pickup().GetPickupList(ctx, &corev1.GetPickupListRequest{Query: "Mael Wyss"})
		if err != nil {
			t.Fatal(err)
		}
		c := out.GetChildren()[0]
		var may []string
		for _, p := range c.GetAllowed() {
			may = append(may, p.GetName())
		}
		return strings.Join(may, ", ") + " | " + strings.Join(c.GetNotTo(), ", ")
	}
	if got := seen(s.as("UP-07")); got != "Sandra Wyss | Peter Muster, Reto Wyss" {
		t.Errorf("the care staff reads %s", got)
	}
	if got := seen(s.asRoles(retoUser, authz.RoleCareStaff)); got != "Sandra Wyss | Peter Muster" {
		t.Errorf("Reto reads %s", got)
	}
	if c := s.child(retoUser, mael); c == nil || !c.GetRights().GetCustody() {
		t.Errorf("Reto's child: %v", c)
	}
	if n := s.count(`SELECT count(*) FROM notifications`); n != 0 {
		t.Errorf("%d notices", n)
	}
	for i := range 2 { // the second time it is gone already
		if _, err := s.svc.Pickup().RemoveNoHandover(s.as("UP-12"), &corev1.RemoveNoHandoverRequest{IdempotencyKey: key(50 + i), Id: list[1].GetId()}); err != nil {
			t.Fatal(err)
		}
	}
	_, err := s.svc.Pickup().RemoveNoHandover(s.as("UP-12"), &corev1.RemoveNoHandoverRequest{IdempotencyKey: key(52), Id: "x"})
	s.want("no ID", err, codes.InvalidArgument, "id")
	if got := seen(s.as("UP-07")); got != "Reto Wyss, Sandra Wyss | Peter Muster" {
		t.Errorf("after the removal: %s", got)
	}
	if n := s.count(`SELECT count(*) FROM domain_events WHERE type = $1 AND scopes @> ARRAY['office', 'care'] AND length(payload) = 0`, people.EventPickup); n != 3 {
		t.Errorf("%d events to the office and the care", n)
	}
	rows, err := audit.Recent(context.Background(), s.pool, 10)
	if err != nil {
		t.Fatal(err)
	}
	var trail []string
	for _, r := range rows {
		trail = append(trail, string(r.Action)+" "+r.Field+" "+r.SubjectName+": "+r.Before+" → "+r.After)
	}
	if want := []string{"PERSON_UPDATED no_handover Mael Wyss: Reto Wyss → ", "PERSON_UPDATED no_handover Mael Wyss:  → Peter Muster",
		"PERSON_UPDATED no_handover Mael Wyss:  → Reto Wyss"}; !slices.Equal(trail, want) {
		t.Errorf("the audit trail:\n%s", strings.Join(trail, "\n"))
	}
}

// UJ-10.S2: who stands under *Darf abholen*, by the rights, and since when.
func TestPickupList(t *testing.T) {
	s := newSite(t)
	mael := s.student("Mael", "Wyss")
	reto, _ := s.guardian("reto@example.ch")
	s.exec(`INSERT INTO guardian_phones (guardian_id, kind, number) VALUES ($1::uuid, 'MOBILE', '+41790005566')`, reto)
	version := int64(1)
	for i, c := range []struct {
		flags *corev1.GuardianFlags
		may   bool
	}{
		{&corev1.GuardianFlags{Custody: true}, true},
		{&corev1.GuardianFlags{AcademicView: true, Billing: true, ConsentAuthority: true}, false},
		{&corev1.GuardianFlags{Pickup: true}, true},
		{&corev1.GuardianFlags{InfoOnly: true}, false},
		{&corev1.GuardianFlags{InfoOnly: true, Custody: true}, false},
		{&corev1.GuardianFlags{InfoOnly: true, Pickup: true}, true},
		{&corev1.GuardianFlags{}, false},
	} {
		if _, err := s.svc.SetGuardianFlags(s.as("UP-09"), &corev1.SetGuardianFlagsRequest{Reason: "Entscheid", IdempotencyKey: key(10 + i), StudentId: mael, GuardianId: reto, Flags: c.flags, RowVersion: version}); err != nil {
			t.Fatal(c.flags, err)
		}
		version++
		// The window of the check-in asks the same rule about one child.
		if who, err := people.Collectors(context.Background(), s.pool, testfx.FixtureStart(), mael); err != nil || who[reto] != c.may {
			t.Errorf("%v: collectors %v, %v", c.flags, who, err)
		}
		list, err := s.svc.Pickup().GetPickupList(s.as("UP-07"), &corev1.GetPickupListRequest{Query: "mael"})
		if err != nil || len(list.GetChildren()) != 1 {
			t.Fatal(list, err)
		}
		i := slices.IndexFunc(list.GetChildren()[0].GetAllowed(), func(p *corev1.PickupPerson) bool { return p.GetName() == "Reto Wyss" })
		if (i >= 0) != c.may {
			t.Errorf("%v: he may collect: %v", c.flags, i >= 0)
		}
		if i >= 0 && (len(list.GetChildren()[0].GetAllowed()[i].GetPhones()) != 1 || list.GetChildren()[0].GetClassName() == "") {
			t.Errorf("%v: %v", c.flags, list.GetChildren()[0])
		}
	}
	// Marco is new since today, for 30 days; Sandra, whom the roster brought, never was.
	if _, err := s.svc.LinkGuardian(s.as("UP-09"), &corev1.LinkGuardianRequest{IdempotencyKey: key(30), StudentId: mael, FirstName: "Marco", LastName: "Lehmann",
		Email: "marco.lehmann@example.ch", Flags: &corev1.GuardianFlags{Pickup: true}}); err != nil {
		t.Fatal(err)
	}
	since := func() string {
		t.Helper()
		list, err := s.svc.Pickup().GetPickupList(s.as("UP-07"), &corev1.GetPickupListRequest{Query: "Mael Wyss"})
		if err != nil {
			t.Fatal(err)
		}
		var out []string
		for _, p := range list.GetChildren()[0].GetAllowed() {
			out = append(out, p.GetName()+" "+lastDay(p.GetSince()))
		}
		return strings.Join(out, ", ")
	}
	if got := since(); got != "Marco Lehmann 2027-01-11, Sandra Wyss -" {
		t.Errorf("since: %s", got)
	}
	s.clock.Advance(29 * 24 * time.Hour)
	if got := since(); got != "Marco Lehmann 2027-01-11, Sandra Wyss -" {
		t.Errorf("after 29 days: %s", got)
	}
	s.clock.Advance(24 * time.Hour)
	if got := since(); got != "Marco Lehmann -, Sandra Wyss -" {
		t.Errorf("after 30 days: %s", got)
	}
	// Each word is part of the name or of the class, in any order and without accents, as the field says (REQ-CUST-GOV-078).
	for query, want := range map[string]int{"wyss mael": 1, "MAEL 3./4.": 1, "wyss os": 0, "favre chloe": 1} {
		if list, err := s.svc.Pickup().GetPickupList(s.as("UP-09"), &corev1.GetPickupListRequest{Query: query}); err != nil || len(list.GetChildren()) != want {
			t.Errorf("%q finds %d, want %d (%v)", query, len(list.GetChildren()), want, err)
		}
	}
	// A search that is no name finds nobody, and it is no pattern.
	if list, err := s.svc.Pickup().GetPickupList(s.as("UP-09"), &corev1.GetPickupListRequest{Query: "%"}); err != nil || len(list.GetChildren()) != 0 || list.GetTotal() == 0 {
		t.Errorf("a sign: %v, %v", list, err)
	}
}

// UJ-10.S52: rights from a later day on, replaced, with an end, and refused; the history and the trail keep the days and the reason.
func TestSetGuardianFlags_days(t *testing.T) {
	s := newSite(t)
	mael := s.student("Mael", "Wyss")
	reto, retoUser := s.guardian("reto@example.ch")
	set := func(n int, version int64, change func(*corev1.SetGuardianFlagsRequest)) error {
		req := &corev1.SetGuardianFlagsRequest{IdempotencyKey: key(n), StudentId: mael, GuardianId: reto, RowVersion: version, Flags: &corev1.GuardianFlags{InfoOnly: true}, Reason: "Entscheid"}
		change(req)
		_, err := s.svc.SetGuardianFlags(s.as("UP-09"), req)
		return err
	}
	type req = corev1.SetGuardianFlagsRequest
	link := func(who string) *corev1.GuardianLink {
		t.Helper()
		got, err := s.svc.GetPerson(s.as(who), &corev1.GetPersonRequest{Id: mael})
		if err != nil {
			t.Fatal(err)
		}
		for _, g := range got.GetPerson().GetGuardians() {
			if g.GetGuardianId() == reto {
				return g
			}
		}
		return nil
	}
	s.want("a day in the past", set(1, 1, func(r *req) { r.ValidFrom = ymd(2027, 1, 10) }), codes.InvalidArgument, "period")
	s.want("the end before the beginning", set(2, 1, func(r *req) { r.ValidFrom, r.ValidUntil = ymd(2027, 3, 1), ymd(2027, 2, 28) }), codes.InvalidArgument, "period")
	s.want("no day", set(3, 1, func(r *req) { r.ValidFrom = ymd(2027, 2, 30) }), codes.InvalidArgument, "period")
	s.want("a long reason", set(4, 1, func(r *req) { r.Reason = strings.Repeat("ä", 301) }), codes.InvalidArgument, "reason")
	if err := set(5, 1, func(r *req) { r.ValidFrom, r.ValidUntil = ymd(2027, 3, 1), ymd(2027, 7, 31) }); err != nil {
		t.Fatal(err)
	}
	g := link("UP-09")
	if !g.GetFlags().GetCustody() || g.GetPlannedFlags() == nil || !g.GetPlannedFlags().GetInfoOnly() || lastDay(g.GetPlannedFrom()) != "2027-03-01" ||
		lastDay(g.GetValidUntil()) != "2027-07-31" || g.GetRowVersion() != 2 || g.GetChangedReason() != "Entscheid" || g.GetChangedByName() != "Karin Tobler" {
		t.Errorf("planned: %v", g)
	}
	// The form shows what is planned: opened again and saved, the notices of the planned stretch stay.
	if err := set(41, 2, func(r *req) { r.ValidFrom, r.ValidUntil, r.Informed = ymd(2027, 3, 1), ymd(2027, 7, 31), true }); err != nil {
		t.Fatal(err)
	}
	again := link("UP-09")
	if !again.GetPlannedInformed() || again.GetInformed() || again.GetPlannedFlags() == nil {
		t.Errorf("the planned notices: %v", again)
	}
	if err := set(42, 3, func(r *req) {
		r.ValidFrom, r.ValidUntil, r.Informed = ymd(2027, 3, 1), ymd(2027, 7, 31), again.GetPlannedInformed()
	}); err != nil || !link("UP-09").GetPlannedInformed() {
		t.Errorf("saved again as shown: %v, %v", err, link("UP-09"))
	}
	if err := set(43, link("UP-09").GetRowVersion(), func(r *req) { r.ValidFrom, r.ValidUntil = ymd(2027, 3, 1), ymd(2027, 7, 31) }); err != nil {
		t.Fatal(err)
	}
	version := link("UP-09").GetRowVersion()
	if got := link("UP-12").GetChangedReason(); got != "" {
		t.Errorf("the secretary reads the reason %q", got)
	}
	// Reto is told from when it holds, not why; his rights of today stay.
	if c := s.child(retoUser, mael); c.GetInfoOnly() || c.GetRightsBefore() != nil {
		t.Errorf("today: %v", c)
	}
	if n := s.count(`SELECT count(*) FROM notifications WHERE user_id = $1::uuid AND position('01.03.2027'::bytea IN payload) > 0 AND position('Entscheid'::bytea IN payload) = 0`, retoUser); n != 1 {
		t.Errorf("%d notices with the day", n)
	}
	// A page opened before is refused; what was planned is replaced by a change of today.
	s.want("an old page", set(6, 1, func(r *req) { r.Flags = &corev1.GuardianFlags{Pickup: true} }), codes.Aborted, "stale")
	if err := set(7, version, func(r *req) { r.ValidFrom = ymd(2027, 2, 1) }); err != nil {
		t.Fatal(err)
	}
	if n := s.count(`SELECT count(*) FROM student_guardians WHERE student_id = $1::uuid AND guardian_id = $2::uuid`, mael, reto); n != 2 {
		t.Errorf("%d stretches", n)
	}
	s.clock.Set(time.Date(2027, 2, 1, 9, 0, 0, 0, testfx.FixtureStart().Location()))
	c := s.child(retoUser, mael)
	if !c.GetInfoOnly() || !c.GetRightsBefore().GetCustody() || lastDay(c.GetRightsSince()) != "2027-02-01" || !c.GetRights().GetInfoOnly() {
		t.Errorf("on the day: %v", c)
	}
	s.clock.Set(time.Date(2027, 3, 4, 9, 0, 0, 0, testfx.FixtureStart().Location()))
	if c := s.child(retoUser, mael); c.GetRightsBefore() != nil {
		t.Errorf("after 30 days: %v", c)
	}
	// Already as wanted: nothing is written, whatever the version.
	was := s.count(`SELECT count(*) FROM guardian_link_history`)
	if err := set(8, 1, func(r *req) {}); err != nil {
		t.Error(err)
	}
	// The automatic notices alone are a change too, without a notice about rights.
	told := s.count(`SELECT count(*) FROM notifications`)
	if err := set(9, version+1, func(r *req) { r.Informed = true }); err != nil {
		t.Fatal(err)
	}
	if !link("UP-09").GetInformed() || s.count(`SELECT count(*) FROM notifications`) != told || s.count(`SELECT count(*) FROM guardian_link_history`) != was+1 {
		t.Errorf("informed: %v", link("UP-09"))
	}
	// With custody the switch means nothing and is not kept.
	if err := set(10, version+2, func(r *req) { r.Flags, r.Informed = &corev1.GuardianFlags{Custody: true}, true }); err != nil || link("UP-09").GetInformed() {
		t.Errorf("with custody: %v", err)
	}
	trail, _, err := audit.List(context.Background(), s.pool, audit.Filter{Actions: []audit.Action{audit.GuardianFlagsChanged}}, 10)
	if err != nil {
		t.Fatal(err)
	}
	var lines []string
	for _, r := range trail {
		lines = append(lines, r.Before+" → "+r.After+" ("+r.Reason+")")
	}
	if want := []string{
		"info_only,informed → custody (Entscheid)",
		"info_only → info_only,informed (Entscheid)",
		"custody,academic_view,billing → info_only,from=2027-02-01 (Entscheid)",
		"info_only,informed,from=2027-03-01,until=2027-07-31 → info_only,from=2027-03-01,until=2027-07-31 (Entscheid)",
		"info_only,from=2027-03-01,until=2027-07-31 → info_only,informed,from=2027-03-01,until=2027-07-31 (Entscheid)",
		"custody,academic_view,billing → info_only,from=2027-03-01,until=2027-07-31 (Entscheid)",
	}; !slices.Equal(lines, want) {
		t.Errorf("the trail:\n%s", strings.Join(lines, "\n"))
	}
}

// A guardian linked from a later day on stands on the office's page, not on a teacher's, and has nothing until then; her rights can be changed
// before that, and the link removed.
func TestLinkGuardian_later(t *testing.T) {
	s := newSite(t)
	mael := s.student("Mael", "Wyss")
	req := &corev1.LinkGuardianRequest{IdempotencyKey: key(1), StudentId: mael, FirstName: "Marco", LastName: "Lehmann", Email: "marco.lehmann@example.ch",
		Flags: &corev1.GuardianFlags{Pickup: true}, ValidFrom: ymd(2027, 2, 1), ValidUntil: ymd(2027, 6, 30), Invite: true}
	got, err := s.svc.LinkGuardian(s.as("UP-09"), req)
	if err != nil || !got.GetInvited() {
		t.Fatal(got, err)
	}
	marco := got.GetGuardianId()
	if n := s.count(`SELECT count(*) FROM users WHERE email = 'marco.lehmann@example.ch' AND status = 'INVITED'`); n != 1 {
		t.Error("he is not invited")
	}
	find := func(who string) *corev1.GuardianLink {
		t.Helper()
		p, err := s.svc.GetPerson(s.as(who), &corev1.GetPersonRequest{Id: mael})
		if err != nil {
			t.Fatal(err)
		}
		for _, g := range p.GetPerson().GetGuardians() {
			if g.GetName() == "Marco Lehmann" {
				return g
			}
		}
		return nil
	}
	if g := find("UP-09"); lastDay(g.GetValidFrom()) != "2027-02-01" || lastDay(g.GetValidUntil()) != "2027-06-30" {
		t.Errorf("the office reads %v", g)
	}
	if g := find("UP-04"); g != nil {
		t.Errorf("a teacher reads %v", g)
	}
	// Known already: an active account is linked and left as it is.
	if again, err := s.svc.LinkGuardian(s.as("UP-09"), &corev1.LinkGuardianRequest{IdempotencyKey: key(2), StudentId: s.student("Elin", "Bucher"), Email: "mirjam@example.ch",
		Flags: &corev1.GuardianFlags{Pickup: true}, Invite: true}); err != nil || again.GetInvited() {
		t.Errorf("an active account: %v, %v", again, err)
	}
	if _, err := s.svc.SetGuardianFlags(s.as("UP-09"), &corev1.SetGuardianFlagsRequest{Reason: "Entscheid", IdempotencyKey: key(3), StudentId: mael, GuardianId: marco, RowVersion: 1,
		Flags: &corev1.GuardianFlags{Billing: true}}); err != nil {
		t.Fatal(err)
	}
	// It still begins on its own first day.
	if g := find("UP-09"); !g.GetFlags().GetBilling() || lastDay(g.GetValidFrom()) != "2027-02-01" || g.GetValidUntil() != nil {
		t.Errorf("changed before it begins: %v", g)
	}
	_, err = s.svc.SetGuardianFlags(s.as("UP-09"), &corev1.SetGuardianFlagsRequest{Reason: "Entscheid", IdempotencyKey: key(4), StudentId: mael, GuardianId: marco, RowVersion: 2,
		Flags: &corev1.GuardianFlags{Billing: true}, ValidUntil: ymd(2027, 1, 20)})
	s.want("an end before it begins", err, codes.InvalidArgument, "period")
	if _, err := s.svc.UnlinkGuardian(s.as("UP-09"), &corev1.UnlinkGuardianRequest{IdempotencyKey: key(5), StudentId: mael, GuardianId: marco}); err != nil || find("UP-09") != nil {
		t.Errorf("removed before it begins: %v", err)
	}
	_, err = s.svc.LinkGuardian(s.as("UP-09"), &corev1.LinkGuardianRequest{IdempotencyKey: key(6), StudentId: mael, Email: "marco.lehmann@example.ch", ValidFrom: ymd(2027, 1, 1)})
	s.want("linked from a past day", err, codes.InvalidArgument, "period")
}

// UJ-10.E5: two school admins save the rights of the same guardian at once: one wins, the other is told; both in either order.
func TestSetGuardianFlags_twoAtOnce(t *testing.T) {
	s := newSite(t)
	mael := s.student("Mael", "Wyss")
	reto, _ := s.guardian("reto@example.ch")
	ctx := s.as("UP-09")
	var wg sync.WaitGroup
	errs := make([]error, 2)
	for i, flags := range []*corev1.GuardianFlags{{InfoOnly: true}, {Pickup: true, Billing: true}} {
		wg.Go(func() {
			_, errs[i] = s.svc.SetGuardianFlags(ctx, &corev1.SetGuardianFlagsRequest{Reason: "Entscheid", IdempotencyKey: key(1 + i), StudentId: mael, GuardianId: reto, Flags: flags, RowVersion: 1})
		})
	}
	wg.Wait()
	if (errs[0] == nil) == (errs[1] == nil) {
		t.Fatalf("%v, %v", errs[0], errs[1])
	}
	for _, err := range errs {
		if err != nil {
			s.want("the second save", err, codes.Aborted, "stale")
		}
	}
	if n := s.count(`SELECT count(*) FROM guardian_link_history WHERE change = 'FLAGS'`); n != 1 {
		t.Errorf("%d changes", n)
	}
}

// week is a feature that keeps the half-days: Monday the whole day, Tuesday in the afternoon.
type week struct{ err error }

func (w week) Attended(_ context.Context, _ halfdays.Querier, students []string, from, to time.Time) (map[string][]halfdays.Period, error) {
	return map[string][]halfdays.Period{students[0]: {{From: from, To: to, Attends: halfdays.HalfDay{Weekday: 1}.Mask() | halfdays.HalfDay{Weekday: 1, Afternoon: true}.Mask() |
		halfdays.HalfDay{Weekday: 2, Afternoon: true}.Mask()}}}, w.err
}

// noticeOf is what the only notice of an account says.
func (s *site) noticeOf(user string) notify.Params {
	s.t.Helper()
	var payload []byte
	if err := s.pool.QueryRow(context.Background(), `SELECT payload FROM notifications WHERE user_id = $1::uuid`, user).Scan(&payload); err != nil {
		s.t.Fatal(err)
	}
	p, err := notify.ParseParams(payload)
	if err != nil {
		s.t.Fatal(err)
	}
	return p
}

// PROFILES §3: she is told of every change of what she was told before: also of a last day alone, and that something planned does not come.
func TestSetGuardianFlags_toldAgain(t *testing.T) {
	s := newSite(t)
	mael := s.student("Mael", "Wyss")
	reto, retoUser := s.guardian("reto@example.ch")
	now := &corev1.GuardianFlags{Custody: true, AcademicView: true, Billing: true}
	version := int64(1)
	for i, c := range []struct {
		what        string
		change      func(*corev1.SetGuardianFlagsRequest)
		before      string
		after       string
		from, until string
	}{
		{"a last day", func(r *corev1.SetGuardianFlagsRequest) { r.ValidUntil = ymd(2027, 7, 31) }, "custody,academic_view,billing", "custody,academic_view,billing", "", "31.07.2027"},
		{"the last day goes", func(*corev1.SetGuardianFlagsRequest) {}, "custody,academic_view,billing", "custody,academic_view,billing", "", ""},
		{"rights from a later day on", func(r *corev1.SetGuardianFlagsRequest) {
			r.Flags, r.ValidFrom = &corev1.GuardianFlags{InfoOnly: true}, ymd(2027, 3, 1)
		}, "custody,academic_view,billing", "info_only", "01.03.2027", ""},
		{"they do not come", func(*corev1.SetGuardianFlagsRequest) {}, "info_only", "custody,academic_view,billing", "", ""},
	} {
		s.exec(`DELETE FROM notifications`)
		req := &corev1.SetGuardianFlagsRequest{IdempotencyKey: key(i + 1), StudentId: mael, GuardianId: reto, RowVersion: version, Flags: now, Reason: "KESB"}
		c.change(req)
		if _, err := s.svc.SetGuardianFlags(s.as("UP-09"), req); err != nil {
			t.Fatalf("%s: %v", c.what, err)
		}
		version++
		payload := s.noticeOf(retoUser)
		if payload.Before != c.before || payload.After != c.after || payload.From != c.from || payload.Until != c.until {
			t.Errorf("%s: he reads %+v", c.what, payload)
		}
	}
}

// UJ-10.S2: what somebody reads who only collects a child: today, tomorrow and the holidays, nothing else.
func TestListMyChildren_whoOnlyCollects(t *testing.T) {
	s := newSite(t)
	hooks := &halfdays.Hooks{}
	s.svc.WithHalfDays(hooks)
	mael := s.student("Mael", "Wyss")
	if _, err := s.svc.LinkGuardian(s.as("UP-09"), &corev1.LinkGuardianRequest{IdempotencyKey: key(1), StudentId: mael, FirstName: "Marco", LastName: "Lehmann",
		Email: "marco.lehmann@example.ch", Flags: &corev1.GuardianFlags{Pickup: true}}); err != nil {
		t.Fatal(err)
	}
	_, marco := s.guardian("marco.lehmann@example.ch")
	days := func() string {
		t.Helper()
		var out []string
		for _, d := range s.child(marco, mael).GetDays() {
			out = append(out, fmt.Sprintf("%s %t %t", lastDay(d.GetDay()), d.GetMorning(), d.GetAfternoon()))
		}
		return strings.Join(out, ", ")
	}
	at := func(y, m, d int) {
		s.clock.Set(time.Date(y, time.Month(m), d, 9, 0, 0, 0, testfx.FixtureStart().Location()))
	}
	for _, c := range []struct {
		y, m, d int
		want    string
	}{
		{2027, 1, 11, "2027-01-11 true true, 2027-01-12 true true"},
		{2027, 1, 15, "2027-01-15 true true, 2027-01-16 false false"},
		{2027, 2, 19, "2027-02-19 true true, 2027-02-20 false false"},
		{2027, 2, 23, "2027-02-23 false false, 2027-02-24 false false"}, // Sportferien
		{2027, 7, 2, "2027-07-02 true true, 2027-07-03 false false"},
	} {
		at(c.y, c.m, c.d)
		if got := days(); got != c.want {
			t.Errorf("on %d.%d.: %s", c.d, c.m, got)
		}
	}
	at(2027, 1, 11)
	hooks.SetPresence(week{})
	if got := days(); got != "2027-01-11 true true, 2027-01-12 false true" {
		t.Errorf("with a timetable: %s", got)
	}
	all, err := s.svc.Family().ListMyChildren(s.asUser(marco), &corev1.ListMyChildrenRequest{})
	if err != nil || all.GetHolidays().GetName() != "Sportferien" || lastDay(all.GetHolidays().GetFirst()) != "2027-02-22" || lastDay(all.GetHolidays().GetLast()) != "2027-02-26" {
		t.Errorf("the holidays: %v, %v", all.GetHolidays(), err)
	}
	if c := s.child(marco, mael); c.GetSeesTimetable() || !c.GetRights().GetPickup() {
		t.Errorf("his child: %v", c)
	}
	// Sandra, who sees the timetable, gets no days of this kind.
	_, sandra := s.guardian("sandra@example.ch")
	if c := s.child(sandra, mael); len(c.GetDays()) != 0 {
		t.Errorf("Sandra's child: %v", c)
	}
	hooks.SetPresence(week{err: errors.New("no")})
	if _, err := s.svc.Family().ListMyChildren(s.asUser(marco), &corev1.ListMyChildrenRequest{}); code(err) != codes.Internal {
		t.Errorf("without the half-days: %v", err)
	}
	hooks.SetPresence(week{})
	s.exec(`DELETE FROM school_holidays`)
	if all, err := s.svc.Family().ListMyChildren(s.asUser(marco), &corev1.ListMyChildrenRequest{}); err != nil || all.GetHolidays() != nil {
		t.Errorf("without holidays: %v, %v", all.GetHolidays(), err)
	}
}

// REQ-CUST-GOV-010: the rights the form proposes are a setting, none at first; a stale save is refused.
func TestGuardianDefaults(t *testing.T) {
	s := newSite(t)
	admin := s.as("UP-09")
	read := func() *corev1.GuardianFlags {
		t.Helper()
		got, err := s.svc.GetGuardianDefaults(admin, &corev1.GetGuardianDefaultsRequest{})
		if err != nil {
			t.Fatal(err)
		}
		return got.GetFlags()
	}
	if f := read(); f.GetCustody() || f.GetAcademicView() || f.GetBilling() || f.GetPickup() || f.GetConsentAuthority() || f.GetInfoOnly() {
		t.Errorf("at first: %v", f)
	}
	save := func(n int, flags, opened *corev1.GuardianFlags) error {
		_, err := s.svc.SaveGuardianDefaults(admin, &corev1.SaveGuardianDefaultsRequest{IdempotencyKey: key(n), Flags: flags, Opened: opened})
		return err
	}
	pickup := &corev1.GuardianFlags{Pickup: true}
	if err := save(1, pickup, nil); err != nil || !read().GetPickup() {
		t.Fatal(err)
	}
	s.want("an old form", save(2, &corev1.GuardianFlags{Custody: true}, nil), codes.Aborted, "stale")
	if err := save(3, pickup, nil); err != nil {
		t.Errorf("already as wanted: %v", err)
	}
	if n := s.count(`SELECT count(*) FROM admin_audit_log WHERE action = 'SETTINGS_CHANGED' AND field = 'new_guardian_flags' AND after_value = 'pickup'`); n != 1 {
		t.Errorf("%d audit rows", n)
	}
	for _, who := range []string{"UP-12", "UP-04"} {
		if _, err := s.svc.GetGuardianDefaults(s.as(who), &corev1.GetGuardianDefaultsRequest{}); code(err) != codes.PermissionDenied {
			t.Errorf("%s reads: %v", who, err)
		}
		if _, err := s.svc.SaveGuardianDefaults(s.as(who), &corev1.SaveGuardianDefaultsRequest{IdempotencyKey: key(4)}); code(err) != codes.PermissionDenied {
			t.Errorf("%s saves: %v", who, err)
		}
	}
}

// Nobody signed in, and a database that is gone.
func TestPickup_failures(t *testing.T) {
	s := newSite(t)
	lost, end := context.WithCancel(context.Background())
	end()
	if _, err := people.Collectors(lost, s.pool, testfx.FixtureStart(), key(1)); err == nil {
		t.Error("who may collect without a database")
	}
	calls := map[string]func(context.Context) error{
		"AddNoHandover": func(ctx context.Context) error {
			_, err := s.svc.Pickup().AddNoHandover(ctx, &corev1.AddNoHandoverRequest{IdempotencyKey: key(1), StudentId: key(2), PersonName: "x"})
			return err
		},
		"RemoveNoHandover": func(ctx context.Context) error {
			_, err := s.svc.Pickup().RemoveNoHandover(ctx, &corev1.RemoveNoHandoverRequest{IdempotencyKey: key(1), Id: key(2)})
			return err
		},
		"GetPickupList": func(ctx context.Context) error {
			_, err := s.svc.Pickup().GetPickupList(ctx, &corev1.GetPickupListRequest{})
			return err
		},
		"GetGuardianDefaults": func(ctx context.Context) error {
			_, err := s.svc.GetGuardianDefaults(ctx, &corev1.GetGuardianDefaultsRequest{})
			return err
		},
		"SaveGuardianDefaults": func(ctx context.Context) error {
			_, err := s.svc.SaveGuardianDefaults(ctx, &corev1.SaveGuardianDefaultsRequest{IdempotencyKey: key(1)})
			return err
		},
	}
	admin := s.as("UP-09")
	gone, cancel := context.WithCancel(admin)
	cancel()
	for name, call := range calls {
		if err := call(context.Background()); code(err) != codes.Unauthenticated {
			t.Errorf("%s without a session: %v", name, err)
		}
		if err := call(gone); code(err) != codes.Internal {
			t.Errorf("%s without a database: %v", name, err)
		}
	}
}

// REQ-CUST-GOV-062: a child of the office who waits for her enrolment has no guardian yet, neither by the page nor by the import; who will be one is only checked.
func TestLinkGuardian_aChildWhoWaits(t *testing.T) {
	s := newSite(t)
	bg := context.Background()
	var noa string
	if err := s.pool.QueryRow(bg, `WITH n AS (INSERT INTO students (first_name, last_name, preferred_locale, created_at, updated_at) VALUES ('Noa', 'Zimmerli', 'de-CH', $1, $1) RETURNING student_id)
		INSERT INTO student_entries (student_id, first_day, grade, source, entered_at) SELECT student_id, '2027-08-16', 1, 'OFFICE', $1 FROM n RETURNING student_id::text`,
		time.Date(2027, 1, 11, 8, 0, 0, 0, time.UTC)).Scan(&noa); err != nil {
		t.Fatal(err)
	}
	_, err := s.svc.LinkGuardian(s.as("UP-09"), &corev1.LinkGuardianRequest{IdempotencyKey: key(1), StudentId: noa, FirstName: "Vera", LastName: "Zimmerli", Email: "vera@example.ch",
		Flags: &corev1.GuardianFlags{Custody: true}})
	if status.Code(err) != codes.FailedPrecondition || status.Convert(err).Message() != "student_waits" {
		t.Errorf("the link of a child who waits: %v", err)
	}
	if n := s.count(`SELECT count(*) FROM users WHERE email = 'vera@example.ch'`); n != 0 {
		t.Error("she has an account")
	}
	if email, err := people.GuardianToBe(bg, s.pool, "Vera", "Zimmerli", " Vera@Example.ch "); err != nil || email != "vera@example.ch" {
		t.Errorf("GuardianToBe: %q %v", email, err)
	}
	var student string
	if err := s.pool.QueryRow(bg, `SELECT email::text FROM users WHERE roles & 2 <> 0 ORDER BY email LIMIT 1`).Scan(&student); err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		first, last, email string
		want               error
	}{{"Vera", "Zimmerli", "vera", people.ErrInvalid}, {" ", "Zimmerli", "vera@example.ch", people.ErrInvalid}, {"Vera", "", "vera@example.ch", people.ErrInvalid}, {"Vera", "Zimmerli", student, people.ErrEmailTaken}} {
		if _, err := people.GuardianToBe(bg, s.pool, c.first, c.last, c.email); !errors.Is(err, c.want) {
			t.Errorf("GuardianToBe(%q, %q, %q): %v, want %v", c.first, c.last, c.email, err, c.want)
		}
	}
	gone, cancel := context.WithCancel(bg)
	cancel()
	if _, err := people.GuardianToBe(gone, s.pool, "Vera", "Zimmerli", "vera@example.ch"); !errors.Is(err, context.Canceled) {
		t.Errorf("a database that does not answer: %v", err)
	}
}
