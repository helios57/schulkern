package catalog_test

import (
	"context"
	"slices"
	"sync"
	"testing"
	"time"

	"google.golang.org/grpc/codes"

	"github.com/helios57/schulkern/backend/internal/core/authz"
	"github.com/helios57/schulkern/backend/internal/core/session"
	"github.com/helios57/schulkern/backend/internal/domain/epochs/catalog"
	epochsv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/epochs/v1"
)

// REQ-CUST-ACAD-049: the helpers read what the fixture holds (levels Primarschule 3-8 and Orientierungsschule 9-12, the classes of
// Meier, Ryser, Hofer, Lang and Hunziker, no site) and write the sites and grids a test needs.

func (s *site) uuid(sql string, args ...any) string {
	s.t.Helper()
	var id string
	if err := s.pool.QueryRow(context.Background(), sql, args...).Scan(&id); err != nil {
		s.t.Fatal(err)
	}
	return id
}

func (s *site) teacher(last string) session.Principal {
	return session.Principal{UserID: s.uuid(`SELECT user_id::text FROM users WHERE last_name = $1 AND roles & $2 <> 0`, last, int32(authz.RoleTeacher)),
		SessionID: "s", Roles: authz.RoleTeacher}
}

func (s *site) exec(sql string, args ...any) {
	s.t.Helper()
	if _, err := s.pool.Exec(context.Background(), sql, args...); err != nil {
		s.t.Fatal(err)
	}
}

// sites writes two sites and the classes of Meier and Ryser on them; the other classes have none.
func (s *site) sites() (first, second string) {
	first = s.uuid(`INSERT INTO sites (name) VALUES ('Hauptgebäude') RETURNING site_id::text`)
	second = s.uuid(`INSERT INTO sites (name) VALUES ('Pavillon') RETURNING site_id::text`)
	s.exec(`UPDATE classes SET site_id = $1::uuid WHERE name = '3./4. Klasse'`, second)
	s.exec(`UPDATE classes SET site_id = $1::uuid WHERE name = '5./6. Klasse'`, first)
	return first, second
}

func (s *site) grid(name, siteID, levelID string) string {
	return s.uuid(`INSERT INTO time_grids (name, site_id, level_id) VALUES ($1, nullif($2, '')::uuid, nullif($3, '')::uuid) RETURNING time_grid_id::text`,
		name, siteID, levelID)
}

func (s *site) scopeOf(p session.Principal) (catalog.Scope, bool) {
	s.t.Helper()
	sc, has, err := catalog.ScopeOf(context.Background(), s.pool, p, time.Date(2026, 10, 6, 0, 0, 0, 0, time.UTC))
	if err != nil {
		s.t.Fatal(err)
	}
	return sc, has
}

// UJ-16.S43: without a saved choice the scope follows from the classes the person is class teacher of: the site of the class and
// the level of its students' grades; classes that differ in the site or the level give all for it, and no class gives all and all.
func TestScopeOf_followsTheClass(t *testing.T) {
	s := newSite(t)
	primary := s.level("Primarschule")
	secondary := s.level("Orientierungsschule")
	// No sites yet: Meier's class holds grades 5 and 6, Primarschule; Hunziker's 10 and 11, Orientierungsschule.
	if sc, has := s.scopeOf(s.teacher("Meier")); !has || sc != (catalog.Scope{LevelID: primary}) {
		t.Fatalf("Meier without sites: %+v %v", sc, has)
	}
	if sc, _ := s.scopeOf(s.teacher("Hunziker")); sc != (catalog.Scope{LevelID: secondary}) {
		t.Fatalf("Hunziker: %+v", sc)
	}
	// Hofer's class holds Kindergarten and Primarschule grades: the level is all. Ammann has no class: all and all.
	if sc, _ := s.scopeOf(s.teacher("Hofer")); sc != (catalog.Scope{}) {
		t.Fatalf("Hofer holds two levels: %+v", sc)
	}
	if sc, has := s.scopeOf(s.teacher("Ammann")); !has || sc != (catalog.Scope{}) {
		t.Fatalf("Ammann has no class: %+v %v", sc, has)
	}
	// The school admin has a scope too, and with no class it is all and all; the secretary has none.
	admin := session.Principal{UserID: s.uuid(`SELECT user_id::text FROM users WHERE roles & $1 <> 0 ORDER BY user_id LIMIT 1`, int32(authz.RoleSchoolAdmin)), Roles: authz.RoleSchoolAdmin}
	if sc, has := s.scopeOf(admin); !has || sc.Narrows() {
		t.Fatalf("the school admin: %+v %v", sc, has)
	}
	if _, has := s.scopeOf(session.Principal{UserID: admin.UserID, Roles: authz.RoleSecretary}); has {
		t.Fatal("the secretary has no scope")
	}

	first, second := s.sites()
	if sc, _ := s.scopeOf(s.teacher("Meier")); sc != (catalog.Scope{LevelID: primary, SiteID: second}) {
		t.Fatalf("Meier at the second site: %+v", sc)
	}
	// Ryser's class sits at the first site, Hofer's has no site and counts as the first one: Hofer keeps the first site, all levels.
	if sc, _ := s.scopeOf(s.teacher("Ryser")); sc != (catalog.Scope{LevelID: primary, SiteID: first}) {
		t.Fatalf("Ryser: %+v", sc)
	}
	if sc, _ := s.scopeOf(s.teacher("Hofer")); sc != (catalog.Scope{SiteID: first}) {
		t.Fatalf("Hofer: %+v", sc)
	}
	// Two classes at two sites: the site is all, the level stays.
	s.exec(`UPDATE classes SET class_teacher_user_id = $1::uuid WHERE name = '5./6. Klasse'`, s.teacher("Meier").UserID)
	if sc, _ := s.scopeOf(s.teacher("Meier")); sc != (catalog.Scope{LevelID: primary}) {
		t.Fatalf("two sites: %+v", sc)
	}
	// An archived class and a class of another school year give nothing.
	s.exec(`UPDATE classes SET archived_at = $1 WHERE name IN ('3./4. Klasse', '5./6. Klasse')`, time.Date(2026, 10, 1, 0, 0, 0, 0, time.UTC))
	if sc, _ := s.scopeOf(s.teacher("Meier")); sc != (catalog.Scope{}) {
		t.Fatalf("archived classes: %+v", sc)
	}
}

// A level set by hand for a student of the class counts: the class then holds that level besides its grades.
func TestScopeOf_aLevelByHandCounts(t *testing.T) {
	s := newSite(t)
	secondary := s.level("Orientierungsschule")
	student := s.uuid(`SELECT e.student_id::text FROM student_enrollments e JOIN classes c USING (class_id) WHERE c.name = '3./4. Klasse' LIMIT 1`)
	year := s.uuid(`SELECT academic_year_id::text FROM academic_years LIMIT 1`)
	s.exec(`INSERT INTO student_levels (student_id, academic_year_id, level_id, set_at) VALUES ($1::uuid, $2::uuid, $3::uuid, now())`, student, year, secondary)
	if sc, _ := s.scopeOf(s.teacher("Meier")); sc.LevelID != "" {
		t.Fatalf("grades of two levels, one of them by hand: %+v", sc)
	}
}

// UJ-16.S44: a level at a site stands for the grids those students use (the most specific match); all stands for every grid any
// value reaches; all and all narrow nothing.
func TestScopeGrids(t *testing.T) {
	s := newSite(t)
	first, second := s.sites()
	primary, secondary := s.level("Primarschule"), s.level("Orientierungsschule")
	def := s.uuid(`SELECT time_grid_id::text FROM time_grids WHERE is_default`)
	g1 := s.grid("Primar Hauptgebäude", first, primary)
	g2 := s.grid("Ober alle", "", secondary)
	g3 := s.grid("Ober Pavillon", second, secondary)
	grids := func(sc catalog.Scope) []string {
		s.t.Helper()
		got, err := catalog.ScopeGrids(context.Background(), s.pool, sc)
		if err != nil {
			s.t.Fatal(err)
		}
		slices.Sort(got)
		return got
	}
	want := func(ids ...string) []string { slices.Sort(ids); return ids }
	for name, tc := range map[string]struct {
		scope catalog.Scope
		want  []string
	}{
		"all and all":                    {catalog.Scope{}, nil},
		"level and site":                 {catalog.Scope{LevelID: primary, SiteID: first}, want(g1)},
		"level at a site without a grid": {catalog.Scope{LevelID: primary, SiteID: second}, want(def)},
		"level without a grid":           {catalog.Scope{LevelID: secondary, SiteID: first}, want(g2)},
		"a level, all sites":             {catalog.Scope{LevelID: primary}, want(g1, def)},
		"a site, all levels":             {catalog.Scope{SiteID: first}, want(g1, g2, def)},
		"another site":                   {catalog.Scope{SiteID: second}, want(def, g3)},
		"level at its own site":          {catalog.Scope{LevelID: secondary, SiteID: second}, want(g3)},
	} {
		if got := grids(tc.scope); !slices.Equal(got, tc.want) {
			t.Errorf("%s: %v, want %v", name, got, tc.want)
		}
	}
}

// A choice that reaches every grid of the school narrows nothing: a school with the default grid alone, or a scope whose grids
// are all of them.
func TestScopeGrids_reachingEveryGridNarrowsNothing(t *testing.T) {
	s := newSite(t)
	primary := s.level("Primarschule")
	site := s.uuid(`INSERT INTO sites (name) VALUES ('Allein') RETURNING site_id::text`)
	if got, err := catalog.ScopeGrids(context.Background(), s.pool, catalog.Scope{LevelID: primary, SiteID: site}); err != nil || got != nil {
		t.Fatalf("the default grid alone: %v %v", got, err)
	}
	s.grid("Primar", "", primary)
	got, err := catalog.ScopeGrids(context.Background(), s.pool, catalog.Scope{LevelID: primary, SiteID: site})
	if err != nil || len(got) != 1 {
		t.Fatalf("one of two grids narrows: %v %v", got, err)
	}
	// A school with two grids and a choice for a level of the other one reaches both when the level is all.
	if got, err := catalog.ScopeGrids(context.Background(), s.pool, catalog.Scope{SiteID: site}); err != nil || got != nil {
		t.Fatalf("all levels at the one site reach both grids: %v %v", got, err)
	}
}

func (s *site) setScope(p session.Principal, level, site string) (*epochsv1.SetCatalogScopeResponse, error) {
	return s.svc.SetCatalogScope(session.WithPrincipal(context.Background(), p),
		&epochsv1.SetCatalogScopeRequest{IdempotencyKey: key(), LevelId: level, SiteId: site})
}

// UJ-16.S44, UJ-16.E36: the choice is kept per person and replaced as a whole, also all and all; a repeat with the same key
// answers the same; another person's choice is not touched; a level removed from the settings turns to all.
func TestSetCatalogScope(t *testing.T) {
	s := newSite(t)
	first, _ := s.sites()
	meier, ryser := s.teacher("Meier"), s.teacher("Ryser")
	primary, secondary := s.level("Primarschule"), s.level("Orientierungsschule")
	spiel := s.level("Spielgruppe")

	got, err := s.setScope(meier, secondary, first)
	if err != nil || got.Scope.LevelId != secondary || got.Scope.SiteId != first || !got.Scope.Chosen {
		t.Fatalf("save: %v %v", got, err)
	}
	if sc, _ := s.scopeOf(meier); sc != (catalog.Scope{LevelID: secondary, SiteID: first, Chosen: true}) {
		t.Fatalf("read back: %+v", sc)
	}
	if sc, _ := s.scopeOf(ryser); sc.Chosen || sc.LevelID != primary {
		t.Fatalf("Ryser's choice follows her class and is not touched: %+v", sc)
	}
	// All and all is a choice, and it beats the class.
	if _, err := s.setScope(meier, "", ""); err != nil {
		t.Fatal(err)
	}
	if sc, _ := s.scopeOf(meier); sc != (catalog.Scope{Chosen: true}) {
		t.Fatalf("all and all: %+v", sc)
	}
	if n := s.count(`SELECT count(*) FROM catalog_scopes WHERE user_id = $1::uuid`, meier.UserID); n != 1 {
		t.Fatalf("one row per person: %d", n)
	}
	// The same key answers the same and writes nothing twice; another person with that key is refused.
	k := key()
	req := &epochsv1.SetCatalogScopeRequest{IdempotencyKey: k, LevelId: primary}
	ctx := session.WithPrincipal(context.Background(), meier)
	a, err := s.svc.SetCatalogScope(ctx, req)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.setScope(meier, secondary, ""); err != nil {
		t.Fatal(err)
	}
	b, err := s.svc.SetCatalogScope(ctx, req)
	if err != nil || b.Scope.LevelId != a.Scope.LevelId {
		t.Fatalf("a repeat answers the first: %v %v", b, err)
	}
	if sc, _ := s.scopeOf(meier); sc.LevelID != secondary {
		t.Fatalf("a repeat writes nothing: %+v", sc)
	}
	if _, err := s.svc.SetCatalogScope(session.WithPrincipal(context.Background(), ryser), req); code(err) != codes.InvalidArgument || msg(err) != "idempotency_key" {
		t.Fatalf("another person's key: %v", err)
	}
	// A level removed from the settings turns to all in the saved choice.
	if _, err := s.setScope(ryser, spiel, first); err != nil {
		t.Fatal(err)
	}
	s.exec(`DELETE FROM school_levels WHERE level_id = $1::uuid`, spiel)
	if sc, _ := s.scopeOf(ryser); sc != (catalog.Scope{SiteID: first, Chosen: true}) {
		t.Fatalf("the level is gone: %+v", sc)
	}
}

// UJ-16.E35, UJ-16.E36: the refusals name the field; the secretary, students and guardians are refused, and nothing is saved.
func TestSetCatalogScope_refusals(t *testing.T) {
	s := newSite(t)
	meier := s.teacher("Meier")
	unknown := "00000000-0000-4000-8000-000000000999"
	for name, tc := range map[string]struct {
		req  *epochsv1.SetCatalogScopeRequest
		code codes.Code
		msg  string
	}{
		"no key":        {&epochsv1.SetCatalogScopeRequest{}, codes.InvalidArgument, "idempotency_key"},
		"bad level":     {&epochsv1.SetCatalogScopeRequest{IdempotencyKey: key(), LevelId: "x"}, codes.InvalidArgument, "level_id"},
		"bad site":      {&epochsv1.SetCatalogScopeRequest{IdempotencyKey: key(), SiteId: "x"}, codes.InvalidArgument, "site_id"},
		"unknown level": {&epochsv1.SetCatalogScopeRequest{IdempotencyKey: key(), LevelId: unknown}, codes.NotFound, "level"},
		"unknown site":  {&epochsv1.SetCatalogScopeRequest{IdempotencyKey: key(), SiteId: unknown}, codes.NotFound, "site"},
	} {
		_, err := s.svc.SetCatalogScope(session.WithPrincipal(context.Background(), meier), tc.req)
		if code(err) != tc.code || msg(err) != tc.msg {
			t.Errorf("%s: %v", name, err)
		}
	}
	for _, roles := range []authz.Role{authz.RoleSecretary, authz.RoleStudentOS, authz.RoleGuardian} {
		_, err := s.svc.SetCatalogScope(session.WithPrincipal(context.Background(), session.Principal{UserID: meier.UserID, SessionID: "s", Roles: roles}),
			&epochsv1.SetCatalogScopeRequest{IdempotencyKey: key()})
		if code(err) != codes.PermissionDenied {
			t.Errorf("%v: %v", roles, err)
		}
	}
	if _, err := s.svc.SetCatalogScope(context.Background(), &epochsv1.SetCatalogScopeRequest{IdempotencyKey: key()}); code(err) != codes.Unauthenticated {
		t.Errorf("no session: %v", err)
	}
	if n := s.count(`SELECT count(*) FROM catalog_scopes`); n != 0 {
		t.Fatalf("nothing is saved: %d", n)
	}
}

// Two saves of one person at the same moment, and a level removed while it is chosen, leave exactly one valid row.
func TestSetCatalogScope_concurrent(t *testing.T) {
	s := newSite(t)
	first, _ := s.sites()
	meier := s.teacher("Meier")
	primary, secondary := s.level("Primarschule"), s.level("Orientierungsschule")
	var wg sync.WaitGroup
	for _, level := range []string{primary, secondary, primary, secondary} {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if _, err := s.setScope(meier, level, first); err != nil {
				t.Error(err)
			}
		}()
	}
	wg.Wait()
	if n := s.count(`SELECT count(*) FROM catalog_scopes WHERE user_id = $1::uuid`, meier.UserID); n != 1 {
		t.Fatalf("one row: %d", n)
	}
	// A level that is removed at the same moment is NOT_FOUND or removed from the row, never an INTERNAL error.
	spiel := s.level("Spielgruppe")
	wg.Add(2)
	go func() {
		defer wg.Done()
		if _, err := s.setScope(meier, spiel, ""); err != nil && code(err) != codes.NotFound {
			t.Error(err)
		}
	}()
	go func() {
		defer wg.Done()
		s.exec(`DELETE FROM school_levels WHERE level_id = $1::uuid`, spiel)
	}()
	wg.Wait()
	if sc, _ := s.scopeOf(meier); sc.LevelID == spiel {
		t.Fatalf("a removed level stays chosen: %+v", sc)
	}
}

// A failing database is an INTERNAL answer or an error, never a wrong scope.
func TestScope_databaseFailures(t *testing.T) {
	s := newSite(t)
	meier := s.teacher("Meier")
	day := time.Date(2026, 10, 6, 0, 0, 0, 0, time.UTC)
	level := s.level("Primarschule")
	// A missing table breaks one read at a time: the saved choice, the classes, the grids.
	for _, table := range []string{"catalog_scopes", "time_grids"} {
		s.exec(`ALTER TABLE ` + table + ` RENAME TO ` + table + `_x`)
		if _, _, err := catalog.ScopeOf(context.Background(), s.pool, meier, day); table == "catalog_scopes" && err == nil {
			t.Errorf("%s: ScopeOf", table)
		}
		if _, err := catalog.ScopeGrids(context.Background(), s.pool, catalog.Scope{LevelID: level}); table == "time_grids" && err == nil {
			t.Errorf("%s: ScopeGrids", table)
		}
		s.exec(`ALTER TABLE ` + table + `_x RENAME TO ` + table)
	}
	for name, table := range map[string]string{"the classes": "classes", "the levels": "school_levels"} {
		s.exec(`ALTER TABLE ` + table + ` RENAME TO ` + table + `_x`)
		if _, _, err := catalog.ScopeOf(context.Background(), s.pool, meier, day); err == nil {
			t.Errorf("%s: ScopeOf", name)
		}
		s.exec(`ALTER TABLE ` + table + `_x RENAME TO ` + table)
	}
	s.exec(`ALTER TABLE sites RENAME TO sites_x`)
	if _, err := catalog.ScopeGrids(context.Background(), s.pool, catalog.Scope{LevelID: level}); err == nil {
		t.Error("the sites")
	}
	s.exec(`ALTER TABLE sites_x RENAME TO sites`)
	s.pool.Close()
	if _, err := s.setScope(meier, "", ""); code(err) != codes.Internal {
		t.Errorf("SetCatalogScope: %v", err)
	}
}
