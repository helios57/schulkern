package people_test

import (
	"context"
	"testing"

	"google.golang.org/protobuf/proto"

	"github.com/helios57/schulkern/backend/internal/core/authz"
	corev1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/core/v1"
	"github.com/helios57/schulkern/backend/internal/testfx"
)

// UJ-17.E116 (Go), issue 364: two admins change one class. The second is refused before anything else is asked of her, until
// she has loaded the new state; what the form cannot change (the students) is no collision.
func TestSaveClass_twoAdmins(t *testing.T) {
	s := newSite(t)
	admin := s.as("UP-09")
	second := s.id(`UPDATE users SET roles = roles | $1 WHERE first_name = 'Petra' AND last_name = 'Lang' RETURNING user_id::text`, int32(authz.RoleSchoolAdmin))
	class := func(name string) *corev1.SchoolClass {
		t.Helper()
		list, err := s.svc.ListClasses(admin, &corev1.ListClassesRequest{})
		if err != nil {
			t.Fatal(err)
		}
		for _, c := range list.GetClasses() {
			if c.GetName() == name {
				return c
			}
		}
		t.Fatalf("no class %q in %v", name, list.GetClasses())
		return nil
	}
	opened := class("OS 7/8")
	names := [2]string{"Oberstufe 1", "Oberstufe Lernwil"}
	attempt := func(i, n int, opened *corev1.SchoolClass, change func(*corev1.SaveClassRequest)) error {
		req := &corev1.SaveClassRequest{ClassId: opened.GetId(), Name: names[i], SiteId: opened.GetSiteId(), ClassTeacherId: opened.GetClassTeacherId(), Opened: opened}
		if change != nil {
			change(req)
		}
		_, err := s.saveClass([2]context.Context{admin, s.asAdmin(second)}[i], n, req)
		return err
	}
	won := testfx.OneSaves(t, [2]func() error{
		func() error { return attempt(0, 1, opened, nil) }, func() error { return attempt(1, 2, opened, nil) },
	})
	if err := attempt(1-won, 3, opened, nil); !testfx.Stale(err) {
		t.Fatalf("saved again without the new state: %v", err)
	}
	// Clearing the class teacher on the old state asks nothing about coaches first.
	if err := attempt(1-won, 4, opened, func(r *corev1.SaveClassRequest) { r.ClassTeacherId = "" }); !testfx.Stale(err) {
		t.Fatalf("the class teacher on the old state: %v", err)
	}
	now := class(names[won])
	moved := proto.Clone(now).(*corev1.SchoolClass)
	moved.Students, moved.Levels = now.GetStudents()+3, nil
	if err := attempt(1-won, 5, moved, nil); err != nil {
		t.Fatalf("other students are no collision: %v", err)
	}

	// One collision per field: the first admin changes only that one, the second renames the class on the old state.
	site := s.id(`INSERT INTO sites (name) VALUES ('Lernwil') RETURNING site_id::text`)
	other := s.id(`INSERT INTO sites (name) VALUES ('Spielhausen') RETURNING site_id::text`)
	teacher, name := s.user("Ruth", "Ammann"), names[1-won]
	for i, c := range []struct {
		field  string
		change func(*corev1.SaveClassRequest)
	}{
		{"class teacher", func(r *corev1.SaveClassRequest) { r.ClassTeacherId = teacher }},
		{"site", func(r *corev1.SaveClassRequest) { r.SiteId = other }},
	} {
		opened := class(name)
		if opened.GetSiteId() != site || opened.GetClassTeacherId() == teacher && c.field == "class teacher" {
			t.Fatalf("%s: the class starts at %v", c.field, opened)
		}
		if err := attempt(0, 10+2*i, opened, func(r *corev1.SaveClassRequest) { r.Name = name; c.change(r) }); err != nil {
			t.Fatalf("%s: %v", c.field, err)
		}
		if err := attempt(1, 11+2*i, opened, func(r *corev1.SaveClassRequest) { r.Name = "Oberstufe 2" }); !testfx.Stale(err) {
			t.Fatalf("the %s changed meanwhile: %v", c.field, err)
		}
		if now := class(name); now.GetSiteId() == opened.GetSiteId() && now.GetClassTeacherId() == opened.GetClassTeacherId() {
			t.Fatalf("the %s of the first admin is lost: %v", c.field, now)
		}
	}
}
