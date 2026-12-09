package settingsrpc_test

import (
	"context"
	"testing"

	"google.golang.org/grpc/codes"

	corev1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/core/v1"
	"github.com/helios57/schulkern/backend/internal/seed"
)

// The tests of slice 2A.11 (UJ-17.S63, E31): a subject's colour from the palette of 12, audited one
// row per change, live, and nobody notified.

func (s *site) setColour(ctx context.Context, id string, colour int32) (*corev1.SetSubjectColourResponse, error) {
	s.t.Helper()
	return s.svc.SetSubjectColour(ctx, &corev1.SetSubjectColourRequest{
		IdempotencyKey: keys(), ExpectedVersion: int64(s.count(`SELECT version FROM school_settings`)), SubjectId: id, Colour: colour,
	})
}

func (s *site) subjectID(name string) string {
	s.t.Helper()
	for _, x := range s.get().GetSubjects() {
		if x.GetName() == name {
			return x.GetId()
		}
	}
	s.t.Fatalf("no subject %s", name)
	return ""
}

func colourOf(st *corev1.SchoolSettings, name string) int32 {
	for _, x := range st.GetSubjects() {
		if x.GetName() == name {
			return x.GetColour()
		}
	}
	return -1
}

func TestSetSubjectColour_setChangeRemoveAndRepeat(t *testing.T) {
	s := newSite(t, "")
	ctx := s.as(seed.Karin.Persona)
	quiet := s.quiet()
	werken, mathe, deutsch := s.subjectID("Werken"), s.subjectID("Mathematik"), s.subjectID("Deutsch")
	if got := colourOf(s.get(), "Werken"); got != 0 {
		t.Fatalf("seeded colour %d", got)
	}
	// Colours may repeat; Deutsch keeps none.
	for _, pick := range []struct {
		id     string
		colour int32
	}{{werken, 2}, {mathe, 8}} {
		if _, err := s.setColour(ctx, pick.id, pick.colour); err != nil {
			t.Fatal(err)
		}
	}
	out, err := s.setColour(ctx, s.subjectID("Technik"), 2)
	if err != nil {
		t.Fatal(err)
	}
	st := out.GetSettings()
	if colourOf(st, "Werken") != 2 || colourOf(st, "Mathematik") != 8 || colourOf(st, "Technik") != 2 || colourOf(st, "Deutsch") != 0 {
		t.Fatalf("colours: %v", st.GetSubjects())
	}
	a := s.listAudit()
	if len(a) != 3 || a[0] != [3]string{"subject_colour", `{"name":"Werken","colour":0}`, `{"name":"Werken","colour":2}`} {
		t.Fatalf("audit %v", a)
	}
	s.noNotices(quiet)

	// The same colour again changes nothing: no audit row, no new version.
	version := st.GetVersion()
	again, err := s.setColour(ctx, werken, 2)
	if err != nil || again.GetSettings().GetVersion() != version || len(s.listAudit()) != 3 {
		t.Fatalf("repeat: %v, version %d, audit %d", err, again.GetSettings().GetVersion(), len(s.listAudit()))
	}
	// None takes the colour away.
	none, err := s.setColour(ctx, werken, 0)
	if err != nil || colourOf(none.GetSettings(), "Werken") != 0 || len(s.listAudit()) != 4 {
		t.Fatalf("none: %v", err)
	}
	// A list save keeps the colour of the subjects it renames.
	var list []*corev1.Subject
	for _, x := range s.get().GetSubjects() {
		if x.GetName() == "Mathematik" {
			x = &corev1.Subject{Id: x.GetId(), Name: "Mathe", Prefix: x.GetPrefix()}
		}
		list = append(list, x)
	}
	if out, err := s.save(ctx, subjects(list...)); err != nil || colourOf(out.GetSettings(), "Mathe") != 8 {
		t.Fatalf("rename keeps the colour: %v", err)
	}
	_ = deutsch
}

func TestSetSubjectColour_refused(t *testing.T) {
	s := newSite(t, "")
	ctx := s.as(seed.Karin.Persona)
	werken := s.subjectID("Werken")
	for name, req := range map[string]*corev1.SetSubjectColourRequest{
		"colour 13":   {IdempotencyKey: keys(), SubjectId: werken, Colour: 13},
		"colour -1":   {IdempotencyKey: keys(), SubjectId: werken, Colour: -1},
		"bad subject": {IdempotencyKey: keys(), SubjectId: "x", Colour: 3},
	} {
		if _, err := s.svc.SetSubjectColour(ctx, req); code(err) != codes.InvalidArgument {
			t.Fatalf("%s: %v", name, err)
		}
	}
	if _, err := s.svc.SetSubjectColour(ctx, &corev1.SetSubjectColourRequest{IdempotencyKey: "x", SubjectId: werken, Colour: 3}); code(err) != codes.InvalidArgument {
		t.Fatalf("key: %v", err)
	}
	// A subject removed meanwhile, and a form that opened over an older version.
	if _, err := s.setColour(ctx, "00000000-0000-4000-8000-00000000abcd", 3); code(err) != codes.Aborted {
		t.Fatalf("unknown subject: %v", err)
	}
	if _, err := s.svc.SetSubjectColour(ctx, &corev1.SetSubjectColourRequest{IdempotencyKey: keys(), ExpectedVersion: 1 << 40, SubjectId: werken, Colour: 3}); code(err) != codes.Aborted {
		t.Fatalf("stale: %v", err)
	}
	if _, err := s.svc.SetSubjectColour(context.Background(), &corev1.SetSubjectColourRequest{IdempotencyKey: keys(), SubjectId: werken, Colour: 3}); code(err) != codes.Unauthenticated {
		t.Fatalf("no session: %v", err)
	}
	if n := len(s.listAudit()); n != 0 {
		t.Fatalf("%d audit rows after the refusals", n)
	}
	if got := colourOf(s.get(), "Werken"); got != 0 {
		t.Fatalf("colour %d after the refusals", got)
	}
}
