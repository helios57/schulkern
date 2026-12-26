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

	"github.com/jackc/pgx/v5"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"github.com/helios57/schulkern/backend/internal/core/audit"
	"github.com/helios57/schulkern/backend/internal/core/authz"
	"github.com/helios57/schulkern/backend/internal/core/halfdays"
	"github.com/helios57/schulkern/backend/internal/core/people"
	"github.com/helios57/schulkern/backend/internal/core/session"
	"github.com/helios57/schulkern/backend/internal/testfx"

	commonv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/common/v1"
	corev1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/core/v1"
)

// The pickup restriction, who may collect a child, and the rights of a guardian from a day on (slice 9B.2; REQ-CUST-SAFE-012,
// REQ-CUST-GOV-010; UJ-10.S2, S3, S50–S52, E50, E51).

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

func (s *site) restricts(n int, student, guardian string, change func(*corev1.SavePickupRestrictionRequest)) (string, error) {
	req := &corev1.SavePickupRestrictionRequest{IdempotencyKey: key(n), StudentId: student, GuardianId: guardian, Reference: "KESB 2027-014"}
	if change != nil {
		change(req)
	}
	got, err := s.svc.Pickup().SavePickupRestriction(s.as("UP-09"), req)
	return got.GetRestrictionId(), err
}

func (s *site) restrictions(ctx context.Context, student string) []*corev1.PickupRestriction {
	s.t.Helper()
	got, err := s.svc.Pickup().ListPickupRestrictions(ctx, &corev1.ListPickupRestrictionsRequest{StudentId: student})
	if err != nil {
		s.t.Fatal(err)
	}
	return got.GetRestrictions()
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

// UJ-10.S3, S50, E50: recorded, changed and ended in one form, each with one audit row; it holds at once, and nobody is told.
func TestPickupRestriction(t *testing.T) {
	s := newSite(t)
	mael := s.student("Mael", "Wyss")
	reto, retoUser := s.guardian("reto@example.ch")
	id, err := s.restricts(1, mael, reto, func(r *corev1.SavePickupRestrictionRequest) {
		r.ValidFrom, r.ValidUntil = ymd(2026, 9, 18), ymd(2027, 7, 31)
	})
	if err != nil || id == "" {
		t.Fatal(id, err)
	}
	// The same key again gives the first answer and records nothing.
	if again, err := s.restricts(1, mael, reto, nil); err != nil || again != id {
		t.Errorf("the same key: %s, %v", again, err)
	}
	for _, who := range []string{"UP-09", "UP-12"} {
		list := s.restrictions(s.as(who), mael)
		if len(list) != 1 || list[0].GetPersonName() != "Reto Wyss" || list[0].GetStudentName() != "Mael Wyss" || list[0].GetReference() != "KESB 2027-014" ||
			list[0].GetState() != corev1.PickupRestrictionState_PICKUP_RESTRICTION_STATE_ACTIVE || lastDay(list[0].GetValidFrom()) != "2026-09-18" ||
			lastDay(list[0].GetValidUntil()) != "2027-07-31" || list[0].GetRecordedByName() != "Karin Tobler" || list[0].GetRowVersion() != 1 {
			t.Fatalf("%s reads %v", who, list)
		}
	}
	if c := s.child(retoUser, mael); !c.GetAskSchool() || c.GetSeesTimetable() {
		t.Errorf("Reto's child: %v", c)
	}
	if n := s.count(`SELECT count(*) FROM notifications`); n != 0 {
		t.Errorf("%d notices", n)
	}
	// Whoever is named gets the empty events any change of a child sends; none holds a name, a day or a document.
	if n := s.count(`SELECT count(*) FROM domain_events WHERE 'user:' || $1 = ANY(scopes) AND length(payload) > 0`, retoUser); n != 0 {
		t.Errorf("%d events to Reto say something", n)
	}
	if n := s.count(`SELECT count(*) FROM domain_events WHERE type = $1 AND scopes @> ARRAY['office', 'care']`, people.EventPickup); n != 1 {
		t.Errorf("%d events to the office and the care", n)
	}
	// Two pages have it open: the first save wins, the second is refused and changes nothing (UJ-10.E51).
	change := func(n int, version int64, reference string) error {
		_, err := s.restricts(n, "", "", func(r *corev1.SavePickupRestrictionRequest) {
			r.RestrictionId, r.RowVersion, r.Reference, r.ValidUntil = id, version, reference, ymd(2027, 12, 31)
		})
		return err
	}
	if err := change(2, 1, "KESB 2027-020"); err != nil {
		t.Fatal(err)
	}
	s.want("the older page", change(3, 1, "KESB 2027-999"), codes.Aborted, "stale")
	now := s.restrictions(s.as("UP-09"), "")
	// The first day was left out, so it stays.
	if len(now) != 1 || now[0].GetReference() != "KESB 2027-020" || lastDay(now[0].GetValidFrom()) != "2026-09-18" || lastDay(now[0].GetValidUntil()) != "2027-12-31" {
		t.Errorf("after the change: %v", now)
	}
	// Saved as it is: no second audit row.
	if err := change(4, 2, "KESB 2027-020"); err != nil {
		t.Fatal(err)
	}
	end := func(n int, version int64) error {
		_, err := s.svc.Pickup().EndPickupRestriction(s.as("UP-09"), &corev1.EndPickupRestrictionRequest{IdempotencyKey: key(n), RestrictionId: id, RowVersion: version})
		return err
	}
	s.want("ended on an old page", end(5, 1), codes.Aborted, "stale")
	if err := end(6, 2); err != nil {
		t.Fatal(err)
	}
	s.want("ended twice", end(7, 3), codes.Aborted, "stale")
	s.want("changed after its end", change(8, 3, "x"), codes.Aborted, "stale")
	if c := s.child(retoUser, mael); c.GetAskSchool() || !c.GetSeesTimetable() {
		t.Errorf("Reto's child after the end: %v", c)
	}
	if over := s.restrictions(s.as("UP-09"), mael); len(over) != 1 || over[0].GetState() != corev1.PickupRestrictionState_PICKUP_RESTRICTION_STATE_OVER {
		t.Errorf("after the end: %v", over)
	}
	rows, err := audit.Recent(context.Background(), s.pool, 10)
	if err != nil {
		t.Fatal(err)
	}
	var trail []string
	for _, r := range rows {
		trail = append(trail, string(r.Action)+": "+r.SubjectName+", "+r.RelatedName+": "+r.Before+" → "+r.After)
	}
	if want := []string{
		"PICKUP_RESTRICTION_ENDED: Mael Wyss, Reto Wyss: KESB 2027-020 · 2026-09-18|2027-12-31 → ",
		"PICKUP_RESTRICTION_CHANGED: Mael Wyss, Reto Wyss: KESB 2027-014 · 2026-09-18|2027-07-31 → KESB 2027-020 · 2026-09-18|2027-12-31",
		"PICKUP_RESTRICTION_RECORDED: Mael Wyss, Reto Wyss:  → KESB 2027-014 · 2026-09-18|2027-07-31",
	}; !slices.Equal(trail, want) {
		t.Errorf("the audit trail:\n%s", strings.Join(trail, "\n"))
	}
}

// UJ-10.E50: the child's own calendar link ends with a restriction that is recorded, also one that begins later, or that names another account; the page
// says so until the office has given her a new one, and no other link ends.
func TestPickupRestriction_endsTheCalendarLink(t *testing.T) {
	s := newSite(t)
	mael := s.student("Mael", "Wyss")
	reto, retoUser := s.guardian("reto@example.ch")
	_, sandraUser := s.guardian("sandra@example.ch")
	other := s.id(`SELECT student_id::text FROM students WHERE student_id <> $1::uuid AND user_id IS NULL ORDER BY 1 LIMIT 1`, mael)
	link := func(student string, n int) {
		s.exec(`INSERT INTO ical_feeds (student_id, kind, token_hash, created_at) VALUES ($1::uuid, 'STUDENT', decode(repeat($2, 32), 'hex'), $3)`, student, fmt.Sprintf("%02x", n), s.clock.Now())
	}
	links := func() int { return s.count(`SELECT count(*) FROM ical_feeds WHERE student_id = $1::uuid`, mael) }
	link(mael, 1)
	link(other, 2)
	s.exec(`INSERT INTO ical_feeds (user_id, kind, token_hash, created_at) VALUES ($1::uuid, 'FAMILY', decode(repeat('03', 32), 'hex'), $2)`, sandraUser, s.clock.Now())
	id, err := s.restricts(1, mael, "", func(r *corev1.SavePickupRestrictionRequest) {
		r.PersonName, r.ValidFrom = "Peter Beispiel", ymd(2027, 3, 1)
	})
	if err != nil {
		t.Fatal(err)
	}
	if links() != 0 || !s.restrictions(s.as("UP-09"), mael)[0].GetCalendarEnded() || s.count(`SELECT count(*) FROM ical_feeds`) != 2 {
		t.Errorf("after it was recorded: %d links, %v", links(), s.restrictions(s.as("UP-09"), mael))
	}
	link(mael, 4)
	if s.restrictions(s.as("UP-09"), mael)[0].GetCalendarEnded() {
		t.Error("a new link is there")
	}
	change := func(n int, version int64, account string) {
		t.Helper()
		if _, err := s.restricts(n, "", "", func(r *corev1.SavePickupRestrictionRequest) {
			r.RestrictionId, r.RowVersion, r.UserId, r.Reference = id, version, account, fmt.Sprint("KESB ", n)
		}); err != nil {
			t.Fatal(err)
		}
	}
	change(2, 1, "")
	if links() != 1 {
		t.Error("another reference ended the new link")
	}
	change(3, 2, retoUser)
	if links() != 0 || !s.restrictions(s.as("UP-09"), mael)[0].GetCalendarEnded() {
		t.Error("the account that is named now keeps the link")
	}
	if _, err := s.restricts(4, other, "", func(r *corev1.SavePickupRestrictionRequest) { r.PersonName = "Peter Beispiel" }); err != nil || s.count(`SELECT count(*) FROM ical_feeds`) != 1 {
		t.Errorf("the other child: %v", err)
	}
	_ = reto
}

// REQ-CUST-SAFE-012: when a restriction holds, by its first and last day.
func TestPickupRestriction_states(t *testing.T) {
	s := newSite(t)
	mael := s.student("Mael", "Wyss")
	reto, retoUser := s.guardian("reto@example.ch")
	if _, err := s.restricts(1, mael, reto, func(r *corev1.SavePickupRestrictionRequest) {
		r.ValidFrom, r.ValidUntil = ymd(2027, 1, 13), ymd(2027, 1, 14)
	}); err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		day    int
		state  corev1.PickupRestrictionState
		hidden bool
		banner int
	}{
		{11, corev1.PickupRestrictionState_PICKUP_RESTRICTION_STATE_COMING, true, 0},
		{12, corev1.PickupRestrictionState_PICKUP_RESTRICTION_STATE_COMING, true, 0},
		{13, corev1.PickupRestrictionState_PICKUP_RESTRICTION_STATE_ACTIVE, true, 1},
		{14, corev1.PickupRestrictionState_PICKUP_RESTRICTION_STATE_ACTIVE, true, 1},
		{15, corev1.PickupRestrictionState_PICKUP_RESTRICTION_STATE_OVER, false, 0},
	} {
		s.clock.Set(time.Date(2027, 1, c.day, 9, 0, 0, 0, testfx.FixtureStart().Location()))
		if got := s.restrictions(s.as("UP-09"), mael)[0].GetState(); got != c.state {
			t.Errorf("on the %d: %v", c.day, got)
		}
		if got := s.child(retoUser, mael).GetAskSchool(); got != c.hidden {
			t.Errorf("on the %d: ask the school %v", c.day, got)
		}
		list, err := s.svc.Pickup().GetPickupList(s.as("UP-07"), &corev1.GetPickupListRequest{Query: "Mael Wy"})
		if err != nil || len(list.GetChildren()) != 1 || len(list.GetChildren()[0].GetRestrictions()) != c.banner {
			t.Errorf("on the %d: the list %v, %v", c.day, list, err)
		}
	}
}

// Every refusal, and nothing is written by any.
func TestPickupRestriction_refused(t *testing.T) {
	s := newSite(t)
	mael := s.student("Mael", "Wyss")
	reto, _ := s.guardian("reto@example.ch")
	mirjam, _ := s.guardian("mirjam@example.ch")
	type req = corev1.SavePickupRestrictionRequest
	for i, c := range []struct {
		what    string
		change  func(*req)
		code    codes.Code
		message string
	}{
		{"no child", func(r *req) { r.StudentId = "x" }, codes.InvalidArgument, "student_id"},
		{"an unknown child", func(r *req) { r.StudentId = key(77) }, codes.InvalidArgument, "student_id"},
		{"nobody", func(r *req) { r.GuardianId = "" }, codes.InvalidArgument, "person"},
		{"a guardian and a name", func(r *req) { r.PersonName = "Peter" }, codes.InvalidArgument, "person"},
		{"a guardian of another child", func(r *req) { r.GuardianId = mirjam }, codes.InvalidArgument, "person"},
		{"no ID", func(r *req) { r.GuardianId = "x" }, codes.InvalidArgument, "person"},
		{"a long name", func(r *req) { r.GuardianId, r.PersonName = "", strings.Repeat("ä", 121) }, codes.InvalidArgument, "person"},
		{"no document", func(r *req) { r.Reference = "  " }, codes.InvalidArgument, "reference"},
		{"a long document", func(r *req) { r.Reference = strings.Repeat("ä", 201) }, codes.InvalidArgument, "reference"},
		{"no day", func(r *req) { r.ValidFrom = ymd(2027, 2, 30) }, codes.InvalidArgument, "period"},
		{"no last day", func(r *req) { r.ValidUntil = ymd(2027, 13, 1) }, codes.InvalidArgument, "period"},
		{"the wrong way round", func(r *req) { r.ValidFrom, r.ValidUntil = ymd(2027, 3, 2), ymd(2027, 3, 1) }, codes.InvalidArgument, "period"},
		{"over already", func(r *req) { r.ValidFrom, r.ValidUntil = ymd(2026, 9, 1), ymd(2027, 1, 10) }, codes.InvalidArgument, "period"},
		{"an unknown restriction", func(r *req) { r.RestrictionId = key(78) }, codes.NotFound, "not found"},
		{"a restriction without an ID", func(r *req) { r.RestrictionId = "x" }, codes.NotFound, "not found"},
		{"a bad key", func(r *req) { r.IdempotencyKey = "x" }, codes.InvalidArgument, "idempotency_key"},
	} {
		_, err := s.restricts(100+i, mael, reto, c.change)
		s.want(c.what, err, c.code, c.message)
	}
	for _, who := range []string{"UP-12", "UP-07", "UP-04"} {
		if _, err := s.svc.Pickup().SavePickupRestriction(s.as(who), &req{IdempotencyKey: key(200), StudentId: mael, GuardianId: reto, Reference: "x"}); code(err) != codes.PermissionDenied {
			t.Errorf("%s records: %v", who, err)
		}
		if _, err := s.svc.Pickup().EndPickupRestriction(s.as(who), &corev1.EndPickupRestrictionRequest{IdempotencyKey: key(201)}); code(err) != codes.PermissionDenied {
			t.Errorf("%s ends: %v", who, err)
		}
	}
	if _, err := s.svc.Pickup().EndPickupRestriction(s.as("UP-09"), &corev1.EndPickupRestrictionRequest{IdempotencyKey: key(202), RestrictionId: "x"}); code(err) != codes.NotFound {
		t.Errorf("ending nothing: %v", err)
	}
	if _, err := s.svc.Pickup().ListPickupRestrictions(s.as("UP-09"), &corev1.ListPickupRestrictionsRequest{StudentId: "x"}); code(err) != codes.InvalidArgument {
		t.Errorf("a list of no child: %v", err)
	}
	if _, err := s.svc.Pickup().GetPickupList(s.as("UP-07"), &corev1.GetPickupListRequest{Query: strings.Repeat("a", 101)}); code(err) != codes.InvalidArgument {
		t.Errorf("a long search: %v", err)
	}
	if n := s.count(`SELECT count(*) FROM pickup_restrictions`) + s.count(`SELECT count(*) FROM admin_audit_log`); n != 0 {
		t.Errorf("%d rows were written", n)
	}
	// Somebody without an account is named by hand; nobody is linked, so nothing changes for a guardian.
	if _, err := s.restricts(300, mael, "", func(r *req) { r.PersonName = " Peter Muster " }); err != nil {
		t.Fatal(err)
	}
	if got := s.restrictions(s.as("UP-12"), mael); len(got) != 1 || got[0].GetPersonName() != "Peter Muster" || got[0].GetGuardianId() != "" || got[0].GetValidUntil() != nil {
		t.Errorf("somebody else: %v", got)
	}
}

// UJ-10.E50: the named person never learns that a restriction exists, in no role she has: not in the list, not by a missing number, not by a
// command, not in the audit trail and its count.
func TestPickupRestriction_theNamedPersonLearnsNothing(t *testing.T) {
	s := newSite(t)
	mael := s.student("Mael", "Wyss")
	reto, retoUser := s.guardian("reto@example.ch")
	sandra, _ := s.guardian("sandra@example.ch")
	before, err := s.svc.Pickup().GetPickupList(s.as("UP-07"), &corev1.GetPickupListRequest{})
	if err != nil {
		t.Fatal(err)
	}
	id, err := s.restricts(1, mael, reto, nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, role := range []authz.Role{authz.RoleSchoolAdmin, authz.RoleSecretary, authz.RoleCareStaff} {
		ctx := s.asRoles(retoUser, authz.RoleGuardian|role)
		if role != authz.RoleCareStaff {
			if got := s.restrictions(ctx, ""); len(got) != 0 {
				t.Errorf("%s reads %v", role, got)
			}
			if got := s.restrictions(ctx, mael); len(got) != 0 {
				t.Errorf("%s reads of his child %v", role, got)
			}
		}
		list, err := s.svc.Pickup().GetPickupList(ctx, &corev1.GetPickupListRequest{})
		if err != nil {
			t.Fatal(err)
		}
		if slices.ContainsFunc(list.GetChildren(), func(c *corev1.PickupChild) bool { return c.GetStudentId() == mael }) || list.GetTotal() != before.GetTotal()-1 ||
			int(list.GetTotal()) != len(list.GetChildren()) {
			t.Errorf("%s: the list of %d of %d children holds Mael", role, len(list.GetChildren()), list.GetTotal())
		}
	}
	admin := s.asRoles(retoUser, authz.RoleGuardian|authz.RoleSchoolAdmin)
	_, err = s.svc.Pickup().EndPickupRestriction(admin, &corev1.EndPickupRestrictionRequest{IdempotencyKey: key(2), RestrictionId: id, RowVersion: 1})
	s.want("he ends it", err, codes.NotFound, "not found")
	_, err = s.svc.Pickup().SavePickupRestriction(admin, &corev1.SavePickupRestrictionRequest{IdempotencyKey: key(3), RestrictionId: id, RowVersion: 1, Reference: "x"})
	s.want("he changes it", err, codes.NotFound, "not found")
	_, err = s.svc.Pickup().SavePickupRestriction(admin, &corev1.SavePickupRestrictionRequest{IdempotencyKey: key(4), StudentId: mael, GuardianId: reto, Reference: "x"})
	s.want("he records one about himself", err, codes.InvalidArgument, "person")
	// The trail and its count: he finds neither the entry nor a gap; another admin does.
	for _, c := range []struct {
		reader string
		want   int
	}{{retoUser, 0}, {s.id(`SELECT user_id::text FROM users WHERE email = 'karin.tobler@example.ch'`), 1}} {
		rows, total, err := audit.List(context.Background(), s.pool, audit.Filter{Reader: c.reader}, 10)
		if err != nil || len(rows) != c.want || total != c.want {
			t.Errorf("the trail for %s: %d of %d, %v", c.reader, len(rows), total, err)
		}
		if rows, err := audit.RecentFor(context.Background(), s.pool, c.reader, 10); err != nil || len(rows) != c.want {
			t.Errorf("the newest entries: %v, %v", rows, err)
		}
	}
	if d, err := s.svc.GetDashboard(admin, &corev1.GetDashboardRequest{}); err != nil || len(d.GetRecentAudit()) != 0 {
		t.Errorf("his dashboard: %v, %v", d.GetRecentAudit(), err)
	}
	// Sandra's restriction he reads like anybody else of the office: only his own are kept from him.
	if _, err := s.restricts(5, mael, sandra, nil); err != nil {
		t.Fatal(err)
	}
	if got := s.restrictions(admin, ""); len(got) != 1 || got[0].GetPersonName() != "Sandra Wyss" {
		t.Errorf("he reads %v", got)
	}
}

// The relations: where a child is, is withheld in every role, also once the link has ended.
func TestRelations_withheld(t *testing.T) {
	s := newSite(t)
	mael := s.student("Mael", "Wyss")
	reto, retoUser := s.guardian("reto@example.ch")
	ctx := context.Background()
	read := func() authz.Relations {
		t.Helper()
		r, err := people.Relations(ctx, s.pool, today, retoUser)
		if err != nil {
			t.Fatal(err)
		}
		return r
	}
	s.exec(`UPDATE student_enrollments SET coach_user_id = $1::uuid WHERE student_id = $2::uuid`, retoUser, mael)
	if r := read(); r.WhereaboutsWithheld(mael) || !r.SeesCalendarOf(mael) || !r.CoachOf(mael) {
		t.Fatalf("before: %+v", r)
	}
	if _, err := s.restricts(1, mael, reto, nil); err != nil {
		t.Fatal(err)
	}
	if r := read(); !r.WhereaboutsWithheld(mael) || r.SeesCalendarOf(mael) || r.CoachOf(mael) || !r.ActsFor(mael) {
		t.Errorf("with it: %+v", r)
	}
	if _, err := s.svc.UnlinkGuardian(s.as("UP-09"), &corev1.UnlinkGuardianRequest{IdempotencyKey: key(2), StudentId: mael, GuardianId: reto}); err != nil {
		t.Fatal(err)
	}
	if r := read(); !r.WhereaboutsWithheld(mael) || r.GuardianOf(mael) {
		t.Errorf("without the link: %+v", r)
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

// familyFollower is a feature that keeps something for a guardian.
type familyFollower struct {
	rights []people.RightsChange
	held   []people.Days
	err    error
}

func (f *familyFollower) RightsChanged(_ context.Context, _ pgx.Tx, _ time.Time, c people.RightsChange) error {
	f.rights = append(f.rights, c)
	return f.err
}

func (f *familyFollower) PickupRestricted(_ context.Context, _ pgx.Tx, _ time.Time, _ people.Actor, _, _ string, d people.Days) error {
	f.held = append(f.held, d)
	return f.err
}

// UJ-10.S3 (Go): finance gets the contract to check when the rights of somebody who pays change, only while invoices are sent; the features hear
// of it and of a restriction, and an error of theirs takes the change back.
func TestFollowRights(t *testing.T) {
	s := newSite(t)
	mael := s.student("Mael", "Wyss")
	reto, retoUser := s.guardian("reto@example.ch")
	f := &familyFollower{}
	hooks := &people.Hooks{}
	hooks.AddFamilies(f)
	invoiced := false
	s.svc.WithHooks(hooks).WithInvoices(func() bool { return invoiced })
	set := func(n int, version int64, flags *corev1.GuardianFlags) {
		t.Helper()
		if _, err := s.svc.SetGuardianFlags(s.as("UP-09"), &corev1.SetGuardianFlagsRequest{IdempotencyKey: key(n), StudentId: mael, GuardianId: reto, Flags: flags, RowVersion: version, Reason: "KESB"}); err != nil {
			t.Fatal(err)
		}
	}
	checks := func() []*corev1.ContractCheck {
		t.Helper()
		got, err := s.svc.FamilyChanges().ListFamilyChanges(s.as("UP-08"), &corev1.ListFamilyChangesRequest{})
		if err != nil {
			t.Fatal(err)
		}
		return got.GetContracts()
	}
	set(1, 1, &corev1.GuardianFlags{Custody: true, Billing: true})
	if got := checks(); len(got) != 0 {
		t.Errorf("without invoices: %v", got)
	}
	invoiced = true
	set(2, 2, &corev1.GuardianFlags{InfoOnly: true, Billing: true})
	set(3, 3, &corev1.GuardianFlags{InfoOnly: true})
	got := checks()
	if len(got) != 1 || got[0].GetStudentName() != "Mael Wyss" || got[0].GetGuardianName() != "Reto Wyss" || lastDay(got[0].GetChangedOn()) != "2027-01-11" || got[0].GetDoneAt() != nil {
		t.Fatalf("to check: %v", got)
	}
	// Somebody who does not pay is no matter of finance.
	set(4, 4, &corev1.GuardianFlags{Custody: true})
	for i := range 2 {
		if _, err := s.svc.FamilyChanges().CompleteContractCheck(s.as("UP-08"), &corev1.CompleteContractCheckRequest{IdempotencyKey: key(10 + i), CheckId: got[0].GetId()}); err != nil {
			t.Fatal(err)
		}
	}
	if done := checks(); len(done) != 1 || done[0].GetDoneAt() == nil || done[0].GetDoneByName() != "Thomas Frei" {
		t.Errorf("checked: %v", done)
	}
	if n := s.count(`SELECT count(*) FROM admin_audit_log WHERE action = 'FAMILY_CHECK_DONE'`); n != 1 {
		t.Errorf("%d audit rows", n)
	}
	for _, id := range []string{"x", key(99)} {
		_, err := s.svc.FamilyChanges().CompleteContractCheck(s.as("UP-08"), &corev1.CompleteContractCheckRequest{IdempotencyKey: key(20), CheckId: id})
		s.want("an unknown entry", err, codes.NotFound, "not found")
	}
	s.clock.Advance(31 * 24 * time.Hour)
	if got := checks(); len(got) != 0 {
		t.Errorf("after a month: %v", got)
	}
	if len(f.rights) != 4 || f.rights[1].UserID != retoUser || !f.rights[1].Before.Billing || !f.rights[1].After.InfoOnly {
		t.Errorf("the features heard %+v", f.rights)
	}
	// Nothing about why reaches finance.
	if n := s.count(`SELECT count(*) FROM domain_events WHERE 'finance' = ANY(scopes) AND length(payload) > 0`); n != 0 {
		t.Errorf("%d events to finance say something", n)
	}
	id, err := s.restricts(30, mael, reto, func(r *corev1.SavePickupRestrictionRequest) {
		r.ValidFrom, r.ValidUntil = ymd(2026, 9, 1), ymd(2027, 3, 1)
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(f.held) != 1 || f.held[0].From.Format(time.DateOnly) != "2027-02-11" || f.held[0].To.Format(time.DateOnly) != "2027-03-02" {
		t.Errorf("the features heard of %v", f.held)
	}
	f.err = errors.New("no")
	if _, err := s.restricts(31, "", "", func(r *corev1.SavePickupRestrictionRequest) {
		r.RestrictionId, r.RowVersion, r.Reference = id, 1, "other"
	}); code(err) != codes.Internal {
		t.Errorf("a feature that fails: %v", err)
	}
	if _, err := s.svc.SetGuardianFlags(s.as("UP-09"), &corev1.SetGuardianFlagsRequest{Reason: "Entscheid", IdempotencyKey: key(32), StudentId: mael, GuardianId: reto, RowVersion: 5}); code(err) != codes.Internal {
		t.Errorf("a feature that fails: %v", err)
	}
	if got := s.restrictions(s.as("UP-09"), mael)[0]; got.GetReference() == "other" {
		t.Error("the change stayed")
	}
	// The end of a restriction asks nothing of the features.
	f.err = nil
	n := len(f.held)
	if _, err := s.svc.Pickup().EndPickupRestriction(s.as("UP-09"), &corev1.EndPickupRestrictionRequest{IdempotencyKey: key(33), RestrictionId: id, RowVersion: 1}); err != nil || len(f.held) != n {
		t.Errorf("the end: %v", err)
	}
}

// week is a feature that keeps the half-days: Monday the whole day, Tuesday in the afternoon.
type week struct{ err error }

func (w week) Attended(_ context.Context, _ halfdays.Querier, students []string, from, to time.Time) (map[string][]halfdays.Period, error) {
	return map[string][]halfdays.Period{students[0]: {{From: from, To: to, Attends: halfdays.HalfDay{Weekday: 1}.Mask() | halfdays.HalfDay{Weekday: 1, Afternoon: true}.Mask() |
		halfdays.HalfDay{Weekday: 2, Afternoon: true}.Mask()}}}, w.err
}

// UJ-10.S2: what somebody reads who only collects a child: today, tomorrow and the holidays, nothing else; and a pickup restriction takes even that.
func TestListMyChildren_whoOnlyCollects(t *testing.T) {
	s := newSite(t)
	hooks := &halfdays.Hooks{}
	s.svc.WithHalfDays(hooks)
	mael := s.student("Mael", "Wyss")
	got, err := s.svc.LinkGuardian(s.as("UP-09"), &corev1.LinkGuardianRequest{IdempotencyKey: key(1), StudentId: mael, FirstName: "Marco", LastName: "Lehmann",
		Email: "marco.lehmann@example.ch", Flags: &corev1.GuardianFlags{Pickup: true}})
	if err != nil {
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
	if c := s.child(marco, mael); c.GetSeesTimetable() || c.GetAskSchool() || !c.GetRights().GetPickup() {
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
	if _, err := s.restricts(2, mael, got.GetGuardianId(), nil); err != nil {
		t.Fatal(err)
	}
	if c := s.child(marco, mael); len(c.GetDays()) != 0 || !c.GetAskSchool() {
		t.Errorf("with a restriction: %v", c)
	}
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
		"ListPickupRestrictions": func(ctx context.Context) error {
			_, err := s.svc.Pickup().ListPickupRestrictions(ctx, &corev1.ListPickupRestrictionsRequest{})
			return err
		},
		"SavePickupRestriction": func(ctx context.Context) error {
			_, err := s.svc.Pickup().SavePickupRestriction(ctx, &corev1.SavePickupRestrictionRequest{IdempotencyKey: key(1), StudentId: key(2), GuardianId: key(3), Reference: "x"})
			return err
		},
		"EndPickupRestriction": func(ctx context.Context) error {
			_, err := s.svc.Pickup().EndPickupRestriction(ctx, &corev1.EndPickupRestrictionRequest{IdempotencyKey: key(1), RestrictionId: key(2)})
			return err
		},
		"GetPickupList": func(ctx context.Context) error {
			_, err := s.svc.Pickup().GetPickupList(ctx, &corev1.GetPickupListRequest{})
			return err
		},
		"ListFamilyChanges": func(ctx context.Context) error {
			_, err := s.svc.FamilyChanges().ListFamilyChanges(ctx, &corev1.ListFamilyChangesRequest{})
			return err
		},
		"CompleteContractCheck": func(ctx context.Context) error {
			_, err := s.svc.FamilyChanges().CompleteContractCheck(ctx, &corev1.CompleteContractCheckRequest{IdempotencyKey: key(1), CheckId: key(2)})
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
