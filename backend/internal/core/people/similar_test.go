package people_test

import (
	"context"
	"strings"
	"testing"
	"time"

	"google.golang.org/grpc/codes"

	"github.com/helios57/schulkern/backend/internal/core/auth"
	"github.com/helios57/schulkern/backend/internal/core/notify"

	corev1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/core/v1"
)

// A pickup restriction is about a person (REQ-CUST-SAFE-012; UJ-10.S50, E51): an account with her name is never taken for her silently and never
// overlooked, and what lifts the protection of a child asks for the second factor.

func matchNames(list []*corev1.PickupPersonMatch) string {
	var out []string
	for _, m := range list {
		out = append(out, m.GetName()+" "+strings.Join(m.GetChildren(), "+"))
	}
	return strings.Join(out, ", ")
}

func TestPickupRestriction_whoIsShe(t *testing.T) {
	s := newSite(t)
	mael := s.student("Mael", "Wyss")
	lukas := s.id(`SELECT user_id::text FROM users WHERE email = 'lukas.meier@example.ch'`)
	s.exec(`UPDATE users SET first_name = 'Peter Hans', last_name = 'Müster' WHERE user_id = $1::uuid`, lukas)
	_, mirjam := s.guardian("mirjam@example.ch")
	s.exec(`UPDATE users SET first_name = 'Peter', last_name = 'Muester' WHERE user_id = $1::uuid`, mirjam)
	save := func(n int, change func(*corev1.SavePickupRestrictionRequest)) (string, error) {
		return s.restricts(n, mael, "", func(r *corev1.SavePickupRestrictionRequest) {
			r.PersonName = "Müster Peter"
			change(r)
		})
	}
	found, err := s.svc.Pickup().FindPickupPersons(s.as("UP-09"), &corev1.FindPickupPersonsRequest{Name: " Müster Peter "})
	if err != nil || len(found.GetMatches()) != 2 {
		t.Fatalf("the accounts: %v, %v", found, err)
	}
	for _, name := range []string{"", strings.Repeat("a", 121)} {
		_, err := s.svc.Pickup().FindPickupPersons(s.as("UP-09"), &corev1.FindPickupPersonsRequest{Name: name})
		s.want("a search for nobody", err, codes.InvalidArgument, "name")
	}
	for i, c := range []struct {
		what    string
		change  func(*corev1.SavePickupRestrictionRequest)
		code    codes.Code
		message string
	}{
		{"nobody decided", func(*corev1.SavePickupRestrictionRequest) {}, codes.FailedPrecondition, "similar_person"},
		{"one of two is somebody else", func(r *corev1.SavePickupRestrictionRequest) { r.OtherUserIds = []string{lukas} }, codes.FailedPrecondition, "similar_person"},
		{"no ID", func(r *corev1.SavePickupRestrictionRequest) { r.UserId = "x" }, codes.InvalidArgument, "person"},
		{"an unknown account", func(r *corev1.SavePickupRestrictionRequest) { r.UserId = key(99) }, codes.InvalidArgument, "person"},
		{"others without an ID", func(r *corev1.SavePickupRestrictionRequest) { r.OtherUserIds = []string{"x"} }, codes.InvalidArgument, "other_user_ids"},
		{"an account for a guardian", func(r *corev1.SavePickupRestrictionRequest) {
			r.GuardianId, r.PersonName, r.UserId = s.id(`SELECT guardian_id::text FROM guardians g JOIN users u USING (user_id) WHERE u.email = 'reto@example.ch'`), "", lukas
		}, codes.InvalidArgument, "person"},
	} {
		_, err := save(10+i, c.change)
		s.want(c.what, err, c.code, c.message)
	}
	if n := s.count(`SELECT count(*) FROM pickup_restrictions`); n != 0 {
		t.Fatalf("%d restrictions", n)
	}
	id, err := save(20, func(r *corev1.SavePickupRestrictionRequest) { r.UserId = lukas })
	if err != nil {
		t.Fatal(err)
	}
	r := s.restrictions(s.as("UP-09"), mael)[0]
	if r.GetUserId() != lukas || r.GetPersonName() != "Müster Peter" || len(r.GetMatches()) != 0 {
		t.Errorf("recorded: %v", r)
	}
	if n := s.count(`SELECT count(*) FROM pickup_restrictions WHERE pickup_restricted(student_id, $1::uuid, daterange('2027-01-11', NULL))`, lukas); n != 1 {
		t.Error("the restriction does not hold for the teacher")
	}
	// He reads nothing of it.
	if got := s.restrictions(s.asAdmin(lukas), ""); len(got) != 0 {
		t.Errorf("he reads %v", got)
	}
	// Another account, or none: the child is less guarded against the first one, so it needs the second factor of the last ten minutes.
	s.exec(`INSERT INTO auth_totp (user_id, secret, created_at, confirmed_at) VALUES ($1::uuid, '\x00', $2, $2)`, s.user("Karin", "Tobler"), s.clock.Now())
	old := s.as("UP-09")
	s.exec(`UPDATE auth_sessions SET second_factor_at = $1::timestamptz - interval '11 minutes'`, s.clock.Now())
	for i, change := range []func(*corev1.SavePickupRestrictionRequest){func(r *corev1.SavePickupRestrictionRequest) { r.UserId = mirjam }, func(r *corev1.SavePickupRestrictionRequest) { r.OtherUserIds = []string{lukas, mirjam} }} {
		req := &corev1.SavePickupRestrictionRequest{IdempotencyKey: key(30 + i), RestrictionId: id, RowVersion: 1, Reference: "KESB 2027-014"}
		change(req)
		_, err := s.svc.Pickup().SavePickupRestriction(old, req)
		s.want("another account without the second factor", err, codes.FailedPrecondition, "STEP_UP_REQUIRED")
	}
	// The other one it is: the first account reads everything again.
	if _, err := s.restricts(21, "", "", func(r *corev1.SavePickupRestrictionRequest) {
		r.RestrictionId, r.RowVersion, r.UserId = id, 1, mirjam
	}); err != nil {
		t.Fatal(err)
	}
	if n := s.count(`SELECT count(*) FROM pickup_restrictions WHERE pickup_restricted(student_id, $1::uuid, daterange('2027-01-11', NULL))`, lukas); n != 0 {
		t.Error("the restriction still holds for the teacher")
	}
}

// An account with the name comes later: the office reads it on the list and on the dashboard until somebody decided.
func TestPickupRestriction_anAccountComesLater(t *testing.T) {
	s := newSite(t)
	mael := s.student("Mael", "Wyss")
	id, err := s.restricts(1, mael, "", func(r *corev1.SavePickupRestrictionRequest) { r.PersonName = "Peter Muster" })
	if err != nil {
		t.Fatal(err)
	}
	dashboard := func() int32 {
		t.Helper()
		d, err := s.svc.GetDashboard(s.as("UP-09"), &corev1.GetDashboardRequest{})
		if err != nil {
			t.Fatal(err)
		}
		return d.GetRestrictionMatches()
	}
	if n := dashboard(); n != 0 {
		t.Errorf("%d before", n)
	}
	// Whoever adds him is asked first.
	add := func(n int, confirmed bool) error {
		_, err := s.svc.CreateStaff(s.as("UP-09"), &corev1.CreateStaffRequest{IdempotencyKey: key(n), FirstName: "Peter", LastName: "Muster", Email: "peter.muster@example.ch",
			Locale: "de-CH", Roles: []corev1.Role{corev1.Role_ROLE_TEACHER}, RestrictedPersonConfirmed: confirmed})
		return err
	}
	s.want("a new staff member with the name", add(2, false), codes.FailedPrecondition, "restricted_person")
	if err := add(2, true); err != nil {
		t.Fatal(err)
	}
	r := s.restrictions(s.as("UP-09"), mael)[0]
	if matchNames(r.GetMatches()) != "Peter Muster " || dashboard() != 1 {
		t.Fatalf("the account: %v, %d on the dashboard", r.GetMatches(), dashboard())
	}
	if _, err := s.restricts(3, "", "", func(q *corev1.SavePickupRestrictionRequest) {
		q.RestrictionId, q.RowVersion, q.OtherUserIds = id, 1, []string{r.GetMatches()[0].GetUserId()}
	}); err != nil {
		t.Fatal(err)
	}
	if r := s.restrictions(s.as("UP-09"), mael)[0]; len(r.GetMatches()) != 0 || len(r.GetOtherUserIds()) != 1 || dashboard() != 0 {
		t.Errorf("somebody else: %v", r)
	}
}

// Whoever links a guardian who may be a person a restriction names is asked first: by the account, a similar name, the address or a number.
func TestLinkGuardian_mayBeRestricted(t *testing.T) {
	s := newSite(t)
	mael, elin := s.student("Mael", "Wyss"), s.student("Elin", "Bucher")
	reto, _ := s.guardian("reto@example.ch")
	link := func(n int, student, first, last, email string, confirmed bool) error {
		_, err := s.svc.LinkGuardian(s.as("UP-09"), &corev1.LinkGuardianRequest{IdempotencyKey: key(n), StudentId: student, FirstName: first, LastName: last, Email: email,
			Flags: &corev1.GuardianFlags{Pickup: true}, RestrictedPersonConfirmed: confirmed})
		return err
	}
	if _, err := s.restricts(1, mael, reto, nil); err != nil {
		t.Fatal(err)
	}
	s.exec(`INSERT INTO guardian_phones (guardian_id, kind, number) VALUES ($1::uuid, 'MOBILE', '+41790005566')`, reto)
	s.want("the same account", link(2, elin, "R.", "W.", "reto@example.ch", false), codes.FailedPrecondition, "restricted_person")
	s.want("the same name", link(3, mael, "Reto Anton", "Wyss", "andere@example.ch", false), codes.FailedPrecondition, "restricted_person")
	if err := link(4, elin, "Nora", "Neu", "nora.neu@example.ch", false); err != nil {
		t.Errorf("somebody else: %v", err)
	}
	nora := s.id(`SELECT guardian_id::text FROM guardians JOIN users USING (user_id) WHERE email = 'nora.neu@example.ch'`)
	s.exec(`INSERT INTO guardian_phones (guardian_id, kind, number) VALUES ($1::uuid, 'WORK', '+41790005566')`, nora)
	s.want("the same number", link(5, mael, "Nora", "Neu", "nora.neu@example.ch", false), codes.FailedPrecondition, "restricted_person")
	s.exec(`DELETE FROM guardian_phones WHERE guardian_id = $1::uuid`, nora)
	household := s.id(`INSERT INTO households (street, building_number, postal_code, town, country_code) VALUES ('Seeweg', '1', '3700', 'Spiez', 'CH') RETURNING household_id::text`)
	other := s.id(`INSERT INTO households (street, building_number, postal_code, town, country_code) VALUES ('Seeweg', '1', '3700', 'Spiez', 'CH') RETURNING household_id::text`)
	s.exec(`UPDATE guardians SET household_id = $2::uuid WHERE guardian_id = $1::uuid`, reto, household)
	s.exec(`UPDATE guardians SET household_id = $2::uuid WHERE guardian_id = $1::uuid`, nora, other)
	s.want("the same address", link(6, mael, "Nora", "Neu", "nora.neu@example.ch", false), codes.FailedPrecondition, "restricted_person")
	if err := link(6, mael, "Nora", "Neu", "nora.neu@example.ch", true); err != nil {
		t.Errorf("confirmed: %v", err)
	}
	// The list never shows somebody as allowed below a banner with her name.
	if err := link(7, mael, "Reto", "Wyss", "reto.zwei@example.ch", true); err != nil {
		t.Fatal(err)
	}
	list, err := s.svc.Pickup().GetPickupList(s.as("UP-07"), &corev1.GetPickupListRequest{Query: "Mael Wyss"})
	if err != nil {
		t.Fatal(err)
	}
	for _, p := range list.GetChildren()[0].GetAllowed() {
		if p.GetName() == "Reto Wyss" {
			t.Errorf("allowed: %v", list.GetChildren()[0].GetAllowed())
		}
	}
	// A restriction that is over warns of nobody.
	s.exec(`UPDATE pickup_restrictions SET ended_at = recorded_at`)
	if err := link(8, elin, "Reto", "Wyss", "reto.drei@example.ch", false); err != nil {
		t.Errorf("after the end: %v", err)
	}
}

// UJ-10.S3: ending or shortening a restriction asks for a fresh second factor, making it longer does not; one recorded by mistake says why, and
// nobody is told.
func TestPickupRestriction_secondFactor(t *testing.T) {
	s := newSite(t)
	mael := s.student("Mael", "Wyss")
	reto, _ := s.guardian("reto@example.ch")
	id, err := s.restricts(1, mael, reto, func(r *corev1.SavePickupRestrictionRequest) { r.ValidUntil = ymd(2027, 6, 30) })
	if err != nil {
		t.Fatal(err)
	}
	karin := s.as("UP-09")
	s.exec(`INSERT INTO auth_totp (user_id, secret, confirmed_at, created_at) SELECT user_id, decode('00', 'hex'), $1, $1 FROM users WHERE email = 'karin.tobler@example.ch'`, s.clock.Now())
	s.clock.Advance(auth.StepUpWindow + time.Minute)
	version := int64(1)
	save := func(n int, change func(*corev1.SavePickupRestrictionRequest)) error {
		req := &corev1.SavePickupRestrictionRequest{IdempotencyKey: key(n), RestrictionId: id, RowVersion: version, Reference: "KESB 2027-014", ValidUntil: ymd(2027, 6, 30)}
		change(req)
		_, err := s.svc.Pickup().SavePickupRestriction(karin, req)
		if err == nil {
			version++
		}
		return err
	}
	end := func(ctx context.Context, n int, mistaken bool, reason string) error {
		_, err := s.svc.Pickup().EndPickupRestriction(ctx, &corev1.EndPickupRestrictionRequest{IdempotencyKey: key(n), RestrictionId: id, RowVersion: version, Mistaken: mistaken, Reason: reason})
		return err
	}
	for i, c := range []struct {
		what   string
		change func(*corev1.SavePickupRestrictionRequest)
		asks   bool
	}{
		{"an earlier last day", func(r *corev1.SavePickupRestrictionRequest) { r.ValidUntil = ymd(2027, 6, 29) }, true},
		{"a later first day", func(r *corev1.SavePickupRestrictionRequest) { r.ValidFrom = ymd(2027, 1, 12) }, true},
		{"another document", func(r *corev1.SavePickupRestrictionRequest) { r.Reference = "KESB 2027-015" }, false},
		{"a later last day", func(r *corev1.SavePickupRestrictionRequest) { r.ValidUntil = ymd(2027, 7, 31) }, false},
		{"no last day", func(r *corev1.SavePickupRestrictionRequest) { r.ValidUntil = nil }, false},
		{"a last day again", func(r *corev1.SavePickupRestrictionRequest) {}, true},
	} {
		err := save(10+i, c.change)
		if c.asks {
			s.want(c.what, err, codes.FailedPrecondition, auth.StepUpRequired)
		} else if err != nil {
			t.Errorf("%s: %v", c.what, err)
		}
	}
	s.want("a mistake without a reason", end(karin, 20, true, " "), codes.InvalidArgument, "reason")
	s.want("a long reason", end(karin, 21, false, strings.Repeat("ä", 301)), codes.InvalidArgument, "reason")
	s.want("the end with an old second factor", end(karin, 22, true, "Falsches Kind"), codes.FailedPrecondition, auth.StepUpRequired)
	if n := s.count(`SELECT count(*) FROM pickup_restrictions WHERE ended_at IS NOT NULL`); n != 0 {
		t.Fatal("it was ended")
	}
	// After the code the same command runs.
	if err := end(s.as("UP-09"), 22, true, "Falsches Kind"); err != nil {
		t.Fatal(err)
	}
	r := s.restrictions(s.as("UP-12"), mael)[0]
	if !r.GetMistaken() || r.GetEndReason() != "Falsches Kind" || r.GetState() != corev1.PickupRestrictionState_PICKUP_RESTRICTION_STATE_OVER {
		t.Errorf("after it: %v", r)
	}
	if n := s.count(`SELECT count(*) FROM notifications`); n != 0 {
		t.Errorf("%d notices", n)
	}
	if n := s.count(`SELECT count(*) FROM admin_audit_log WHERE action = 'PICKUP_RESTRICTION_ENDED' AND reason = 'Falsches Kind'`); n != 1 {
		t.Errorf("%d audit rows with the reason", n)
	}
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
	s.svc.WithInvoices(func() bool { return true })
	now := &corev1.GuardianFlags{Custody: true, AcademicView: true, Billing: true}
	version := int64(1)
	for i, c := range []struct {
		what        string
		change      func(*corev1.SetGuardianFlagsRequest)
		before      string
		after       string
		from, until string
		check       string
	}{
		{"a last day", func(r *corev1.SetGuardianFlagsRequest) { r.ValidUntil = ymd(2027, 7, 31) }, "custody,academic_view,billing", "custody,academic_view,billing", "", "31.07.2027", "2027-08-01"},
		{"the last day goes", func(*corev1.SetGuardianFlagsRequest) {}, "custody,academic_view,billing", "custody,academic_view,billing", "", "", "2027-01-11"},
		{"rights from a later day on", func(r *corev1.SetGuardianFlagsRequest) {
			r.Flags, r.ValidFrom = &corev1.GuardianFlags{InfoOnly: true}, ymd(2027, 3, 1)
		}, "custody,academic_view,billing", "info_only", "01.03.2027", "", "2027-03-01"},
		{"they do not come", func(*corev1.SetGuardianFlagsRequest) {}, "info_only", "custody,academic_view,billing", "", "", "2027-01-11"},
	} {
		s.exec(`DELETE FROM notifications`)
		s.exec(`DELETE FROM family_checks`)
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
		if got := s.id(`SELECT changed_on::text FROM family_checks`); got != c.check {
			t.Errorf("%s: finance reads %s, want %s", c.what, got, c.check)
		}
	}
}
