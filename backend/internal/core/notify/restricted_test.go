package notify_test

import (
	"context"
	"slices"
	"testing"
	"time"

	"github.com/helios57/schulkern/backend/internal/core/authz"
	"github.com/helios57/schulkern/backend/internal/core/notify"
	"github.com/helios57/schulkern/backend/internal/i18n"
	"github.com/helios57/schulkern/backend/internal/testfx"
)

// REQ-CUST-SAFE-012: whoever a pickup restriction names finds no notice about the child, also none that was written before it, in no role; what
// concerns her own rights stays. A kind nobody thought of is closed.
func TestList_restricted(t *testing.T) {
	pool := testfx.NewPool(t)
	ctx := context.Background()
	reto, sandra := userID(t, pool, `email = 'reto@example.ch'`), userID(t, pool, `email = 'sandra@example.ch'`)
	mael := studentID(t, pool, "Mael", "Wyss")
	registry := notify.NewRegistry()
	about := func(text string, more notify.Renderer) notify.Renderer {
		more.Render = func(i18n.Locale, notify.View) notify.Text { return notify.Text{What: text} }
		return more
	}
	registry.Register("x.about", about("about", notify.Renderer{AboutStudent: true}))
	registry.Register("x.where", about("where", notify.Renderer{Whereabouts: true}))
	registry.Register("x.school", about("school", notify.Renderer{}))
	registry.Register("x.several", about("several", notify.Renderer{Children: true}))
	registry.Register("x.own", about("own", notify.Renderer{AboutStudent: true, Own: true}))
	mark := func(at int, kind, subject, id, related string) {
		for _, user := range []string{reto, sandra} {
			if subject == notify.SubjectAccount {
				id = user
			}
			write(t, pool, "", instant.Add(time.Duration(at)*time.Minute), notify.Notice{Kind: kind, SubjectKind: subject, SubjectID: id, RelatedID: related}, user)
		}
	}
	mark(1, "x.about", notify.SubjectStudent, mael, "")
	mark(2, "x.where", notify.SubjectAccount, "", "")
	mark(3, "x.school", notify.SubjectAccount, "", "")
	mark(4, "x.own", notify.SubjectAccount, "", mael)
	mark(5, "x.own", notify.SubjectStudent, mael, "")
	mark(6, "x.several", notify.SubjectAccount, "", "")
	rd := notify.NewReader(registry)
	list := func(user string, roles authz.Role) []string {
		t.Helper()
		got, unread, err := rd.List(ctx, pool, authz.Subject{UserID: user, Roles: roles}, today, i18n.DeCH, 0)
		if err != nil || unread != len(got) {
			t.Fatal(got, unread, err)
		}
		return whats(got)
	}
	all := []string{"several", "own", "own", "school", "where", "about"}
	if got := list(reto, authz.RoleGuardian); !slices.Equal(got, all) {
		t.Fatalf("before: %q", got)
	}
	// It begins later, and it counts already.
	if _, err := pool.Exec(ctx, `INSERT INTO pickup_restrictions (student_id, guardian_id, reference, valid_period, recorded_at)
		SELECT $1::uuid, guardian_id, 'x', daterange($3::date + 30, NULL), $4 FROM guardians WHERE user_id = $2::uuid`, mael, reto, today.Format(time.DateOnly), instant); err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		who   string
		user  string
		roles authz.Role
		want  []string
	}{
		{"as a guardian", reto, authz.RoleGuardian, []string{"own", "school"}},
		{"as a guardian and a teacher", reto, authz.RoleGuardian | authz.RoleTeacher, []string{"own", "school"}},
		// A teacher hears of the offerings she teaches; that is about her work.
		{"as a teacher", reto, authz.RoleTeacher, []string{"own", "school", "where"}},
		{"the other guardian", sandra, authz.RoleGuardian, all},
	} {
		if got := list(c.user, c.roles); !slices.Equal(got, c.want) {
			t.Errorf("%s: %q, want %q", c.who, got, c.want)
		}
	}
}
