package settings_test

import (
	"context"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5"

	"github.com/helios57/schulkern/backend/internal/core/settings"
	"github.com/helios57/schulkern/backend/internal/testfx"
)

// UJ-11.S60, REQ-CUST-GOV-066: what a name of a role may be.
func TestCleanRoleNames(t *testing.T) {
	list := func(pairs ...string) []settings.RoleName {
		var out []settings.RoleName
		for i := 0; i < len(pairs); i += 2 {
			out = append(out, settings.RoleName{Role: pairs[i], Name: pairs[i+1]})
		}
		return out
	}
	got, err := settings.CleanRoleNames(list("CARE_STAFF", "  Hort-  Team ", "TEACHER", " ", "KITCHEN_STAFF", "Cucina"))
	if err != nil || len(got) != 2 || got[0].Name != "Cucina" || got[1] != (settings.RoleName{Role: "CARE_STAFF", Name: "Hort- Team"}) {
		t.Fatalf("%v, %v", got, err)
	}
	for want, names := range map[string][]settings.RoleName{
		"role_name:GUARDIAN":                   list("GUARDIAN", "Familie"),
		"role_name:NOBODY":                     list("NOBODY", "x"),
		"role_name:TEACHER":                    list("TEACHER", "a", "TEACHER", "b"),
		"role_name:CARE_STAFF":                 list("CARE_STAFF", "Hort\x00"),
		"role_name_long:CARE_STAFF":            list("CARE_STAFF", strings.Repeat("ä", 41)),
		"role_name_taken:CARE_STAFF:TEACHER":   list("CARE_STAFF", "lehrperson"),
		"role_name_taken:CARE_STAFF:GUARDIAN":  list("CARE_STAFF", "Parent"),
		"role_name_taken:SECRETARY:CARE_STAFF": list("CARE_STAFF", "Team", "SECRETARY", "TEAM"),
		"role_name_taken:TEACHER:SCHOOL_ADMIN": list("TEACHER", "Direzione", "SCHOOL_ADMIN", "Leitung"),
	} {
		if _, err := settings.CleanRoleNames(names); !invalidAs(err, want) {
			t.Errorf("%s: %v", want, err)
		}
	}
}

// The names are saved whole and read back; the same list again reports nothing, and a failing database is an error at each step.
func TestSaveRoleNames(t *testing.T) {
	ctx := context.Background()
	pool := testfx.NewPool(t)
	save := func(names ...settings.RoleName) []settings.Change {
		t.Helper()
		var changes []settings.Change
		if err := in(t, pool, func(tx pgx.Tx) (err error) { changes, err = settings.SaveRoleNames(ctx, tx, names); return }); err != nil {
			t.Fatal(err)
		}
		return changes
	}
	hort, team := settings.RoleName{Role: "CARE_STAFF", Name: "Hort-Team"}, settings.RoleName{Role: "KITCHEN_STAFF", Name: "Küchenteam"}
	if c := save(hort, team); len(c) != 1 || c[0].Field != "role_names" || c[0].Before != "{}" || c[0].After != `{"CARE_STAFF":"Hort-Team","KITCHEN_STAFF":"Küchenteam"}` {
		t.Fatalf("saved: %v", c)
	}
	if a := read(t, pool); a.RoleNames["CARE_STAFF"] != "Hort-Team" || len(a.RoleNames) != 2 {
		t.Fatalf("read: %v", a.RoleNames)
	}
	if c := save(hort, team); c != nil {
		t.Fatalf("the same list: %v", c)
	}
	// Two roles swap their names in one save, and an empty list brings the built-in names back.
	save(settings.RoleName{Role: hort.Role, Name: team.Name}, settings.RoleName{Role: team.Role, Name: hort.Name})
	if c := save(); len(c) != 1 || c[0].After != "{}" {
		t.Fatalf("emptied: %v", c)
	}
	for _, broken := range []string{`DROP TABLE role_names`, `CREATE RULE keep AS ON DELETE TO role_names DO INSTEAD SELECT 1/0`, `ALTER TABLE role_names ADD CHECK (name = '')`} {
		tx, err := pool.Begin(ctx)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := tx.Exec(ctx, broken); err != nil {
			t.Fatal(err)
		}
		if _, err := settings.SaveRoleNames(ctx, tx, []settings.RoleName{hort}); err == nil {
			t.Errorf("%s: saved", broken)
		}
		_ = tx.Rollback(ctx)
	}
}
