package auditrpc_test

import (
	"context"
	"fmt"
	"io"
	"log/slog"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"github.com/helios57/schulkern/backend/internal/clock"
	"github.com/helios57/schulkern/backend/internal/core/audit"
	"github.com/helios57/schulkern/backend/internal/core/audit/auditrpc"
	"github.com/helios57/schulkern/backend/internal/core/authz"
	"github.com/helios57/schulkern/backend/internal/core/session"
	commonv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/common/v1"
	corev1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/core/v1"
	"github.com/helios57/schulkern/backend/internal/seed"
	"github.com/helios57/schulkern/backend/internal/testfx"
)

type site struct {
	t    *testing.T
	pool *pgxpool.Pool
	svc  *auditrpc.Service
	ids  map[string]string // persona → user ID
}

func newSite(t *testing.T) *site {
	t.Helper()
	pool := testfx.NewPool(t)
	s := &site{t: t, pool: pool, svc: auditrpc.NewService(pool, slog.New(slog.NewTextHandler(io.Discard, nil))), ids: map[string]string{}}
	for _, p := range seed.People() {
		var id string
		if err := pool.QueryRow(context.Background(), `SELECT user_id::text FROM users WHERE email = $1`, p.Email).Scan(&id); err != nil {
			t.Fatal(err)
		}
		s.ids[p.Persona] = id
	}
	return s
}

func (s *site) as(persona string) context.Context {
	p, _ := seed.ByPersona(persona)
	return session.WithPrincipal(context.Background(), session.Principal{UserID: s.ids[persona], SessionID: "s-" + persona, Roles: p.Roles})
}

func zurich(y int, m time.Month, d, h, min int) time.Time {
	return time.Date(y, m, d, h, min, 0, 0, clock.Zurich)
}

// appendAt writes an entry as a persona, about a staff member, at an instant.
func (s *site) appendAt(at time.Time, persona string, action audit.Action, override bool, reason string) {
	s.t.Helper()
	p, _ := seed.ByPersona(persona)
	if err := audit.Append(context.Background(), s.pool, at, audit.Entry{ActorUserID: s.ids[persona], ActorRoles: p.Roles, Action: action,
		SubjectKind: audit.KindStaff, SubjectID: s.ids[seed.Lukas.Persona], Field: "first_name", Before: "Lukas", After: "Luk", Reason: reason, Override: override}); err != nil {
		s.t.Fatal(err)
	}
}

func date(y, m, d int32) *commonv1.LocalDate { return &commonv1.LocalDate{Year: y, Month: m, Day: d} }

func reasons(entries []*corev1.AuditEntry) []string {
	var out []string
	for _, e := range entries {
		out = append(out, e.GetReason())
	}
	return out
}

// The filters of UJ-17.S25 combine: the period (whole days in Zurich), the person and overrides; the
// count is the number of matches, the actors are the people with entries, by first name.
func TestListAuditEntries_filtersCombine(t *testing.T) {
	s := newSite(t)
	karin, andrea := seed.Karin.Persona, seed.Andrea.Persona
	s.appendAt(zurich(2026, 9, 30, 23, 59), karin, audit.StudentLevelSet, true, "before the period")
	s.appendAt(zurich(2026, 10, 1, 0, 0), karin, audit.StudentLevelSet, true, "first day")
	s.appendAt(zurich(2026, 10, 12, 9, 0), andrea, audit.StudentLevelSet, true, "andrea")
	s.appendAt(zurich(2026, 10, 19, 9, 0), karin, audit.RolesChanged, false, "")
	s.appendAt(zurich(2026, 10, 27, 23, 59), karin, audit.StudentLevelSet, true, "last day")
	s.appendAt(zurich(2026, 10, 28, 0, 0), karin, audit.StudentLevelSet, true, "after the period")

	got, err := s.svc.ListAuditEntries(s.as(karin), &corev1.ListAuditEntriesRequest{
		From: date(2026, 10, 1), To: date(2026, 10, 27), ActorUserId: s.ids[karin], OverridesOnly: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	if want := []string{"last day", "first day"}; !slices.Equal(reasons(got.GetEntries()), want) || got.GetTotal() != 2 || got.GetNextPageToken() != "" {
		t.Fatalf("filtered: %v, total %d, next %q", reasons(got.GetEntries()), got.GetTotal(), got.GetNextPageToken())
	}
	first := got.GetEntries()[0]
	if first.GetActorName() != "Karin Tobler" || !slices.Contains(first.GetActorRoles(), corev1.Role_ROLE_SCHOOL_ADMIN) ||
		first.GetSubjectName() != "Lukas Meier" || first.GetSubjectKind() != corev1.PersonKind_PERSON_KIND_STAFF ||
		first.GetBefore() != "Lukas" || first.GetAfter() != "Luk" || !first.GetOverride() || first.GetAction() != string(audit.StudentLevelSet) {
		t.Fatalf("an entry: %+v", first)
	}
	var names []string
	for _, a := range got.GetActors() {
		names = append(names, a.GetName())
	}
	if !slices.Equal(names, []string{"Andrea Brunner", "Karin Tobler"}) {
		t.Fatalf("actors: %v", names)
	}

	// By action; and the DPO reads the same.
	roles, err := s.svc.ListAuditEntries(s.as(seed.Marc.Persona), &corev1.ListAuditEntriesRequest{Actions: []string{string(audit.RolesChanged)}})
	if err != nil || roles.GetTotal() != 1 || roles.GetEntries()[0].GetReason() != "" || roles.GetEntries()[0].GetOverride() {
		t.Fatalf("roles: %+v, %v", roles, err)
	}
	// No match: nothing, and a count of 0.
	none, err := s.svc.ListAuditEntries(s.as(karin), &corev1.ListAuditEntriesRequest{From: date(2026, 11, 1), ActorUserId: s.ids[andrea]})
	if err != nil || none.GetTotal() != 0 || len(none.GetEntries()) != 0 {
		t.Fatalf("no match: %+v, %v", none, err)
	}
}

// A page continues behind the last entry of the one before: entries appended between two pages do
// not move an entry onto a second page or off it (stable paging), and the page token is opaque.
func TestListAuditEntries_pagesAreStableWhileEntriesAreAppended(t *testing.T) {
	s := newSite(t)
	karin := seed.Karin.Persona
	start := zurich(2026, 10, 1, 8, 0)
	// 7 entries, two of them at the same instant (the ID orders them).
	for i := range 7 {
		at := start.Add(time.Duration(min(i, 5)) * time.Hour)
		s.appendAt(at, karin, audit.PersonUpdated, false, fmt.Sprintf("e%d", i))
	}
	var seen []string
	req := &corev1.ListAuditEntriesRequest{Limit: 3}
	for page := 0; ; page++ {
		got, err := s.svc.ListAuditEntries(s.as(karin), req)
		if err != nil {
			t.Fatal(err)
		}
		if page == 0 && (got.GetTotal() != 7 || len(got.GetActors()) != 1) {
			t.Fatalf("first page: total %d, actors %v", got.GetTotal(), got.GetActors())
		}
		if page > 0 && len(got.GetActors()) != 0 {
			t.Fatal("a later page repeats the actors")
		}
		seen = append(seen, reasons(got.GetEntries())...)
		// Someone acts while the reader pages: a newer entry and one at the same instant as the
		// newest.
		s.appendAt(start.Add(time.Duration(10+page)*time.Hour), karin, audit.PersonUpdated, false, fmt.Sprintf("new%d", page))
		if got.GetNextPageToken() == "" {
			break
		}
		req.PageToken = got.GetNextPageToken()
	}
	if want := []string{"e6", "e5", "e4", "e3", "e2", "e1", "e0"}; !slices.Equal(seen, want) {
		t.Fatalf("pages: %v, want %v", seen, want)
	}
}

// A page stays below one frame: entries with large values end it early, and the next page goes on.
func TestListAuditEntries_largeEntriesEndAPageEarly(t *testing.T) {
	s := newSite(t)
	big := strings.Repeat("x", 30<<10)
	for i := range 12 {
		if err := audit.Append(context.Background(), s.pool, zurich(2026, 10, 1, 8, i), audit.Entry{Action: audit.SettingsChanged,
			SubjectKind: audit.KindSchool, SubjectID: audit.SchoolID, Field: "time_windows", Before: big, After: big}); err != nil {
			t.Fatal(err)
		}
	}
	got, err := s.svc.ListAuditEntries(s.as(seed.Karin.Persona), &corev1.ListAuditEntriesRequest{})
	if err != nil {
		t.Fatal(err)
	}
	if n := len(got.GetEntries()); n == 0 || n >= 12 || got.GetNextPageToken() == "" || got.GetTotal() != 12 {
		t.Fatalf("%d entries, next %q, total %d", n, got.GetNextPageToken(), got.GetTotal())
	}
	if got.GetEntries()[0].GetSubjectKind() != corev1.PersonKind_PERSON_KIND_UNSPECIFIED || got.GetEntries()[0].GetActorName() != "" ||
		len(got.GetEntries()[0].GetActorRoles()) != 0 {
		t.Fatalf("a settings entry of the operator: %+v", got.GetEntries()[0])
	}
}

// Wrong arguments are named; a call without a session is refused.
func TestListAuditEntries_refusesWrongArguments(t *testing.T) {
	s := newSite(t)
	ctx := s.as(seed.Karin.Persona)
	for field, req := range map[string]*corev1.ListAuditEntriesRequest{
		"from":          {From: date(2026, 2, 30)},
		"to":            {To: date(0, 1, 1)},
		"actor_user_id": {ActorUserId: "karin"},
		"actions":       {Actions: []string{""}},
		"page_token":    {PageToken: "not a token"},
	} {
		if _, err := s.svc.ListAuditEntries(ctx, req); status.Code(err) != codes.InvalidArgument || status.Convert(err).Message() != field {
			t.Errorf("%s: %v", field, err)
		}
	}
	for _, bad := range []string{"MTIz", "YWJjLmRlZg", "MTIzLnh5eg"} { // "123", "abc.def", "123.xyz"
		if _, err := s.svc.ListAuditEntries(ctx, &corev1.ListAuditEntriesRequest{PageToken: bad}); status.Code(err) != codes.InvalidArgument {
			t.Errorf("token %q: %v", bad, err)
		}
	}
	if _, err := s.svc.ListAuditEntries(ctx, &corev1.ListAuditEntriesRequest{Actions: make([]string, 33)}); status.Code(err) != codes.InvalidArgument {
		t.Errorf("33 actions: %v", err)
	}
	if _, err := s.svc.ListAuditEntries(context.Background(), &corev1.ListAuditEntriesRequest{}); status.Code(err) != codes.Unauthenticated {
		t.Errorf("no session: %v", err)
	}
	// The authorization row (the interceptor decides before the service): the secretary is denied.
	if authz.AllowRPC(authz.Subject{UserID: s.ids[seed.Andrea.Persona], Roles: authz.RoleSecretary}, "/schulkern.core.v1.GovernanceService/ListAuditEntries") {
		t.Error("the secretary may read the trail")
	}
}

// Without its database the trail reports INTERNAL and names nothing.
func TestListAuditEntries_databaseDown(t *testing.T) {
	s := newSite(t)
	ctx := s.as(seed.Karin.Persona)
	s.pool.Close()
	if _, err := s.svc.ListAuditEntries(ctx, &corev1.ListAuditEntriesRequest{}); status.Code(err) != codes.Internal {
		t.Fatalf("%v", err)
	}
}
