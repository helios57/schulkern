package settingsrpc_test

import (
	"bytes"
	"context"
	"image"
	"image/png"
	"strings"
	"sync"
	"testing"

	"google.golang.org/grpc/codes"
	"google.golang.org/protobuf/proto"

	"github.com/helios57/schulkern/backend/internal/core/settings"
	"github.com/helios57/schulkern/backend/internal/core/settings/settingsrpc"
	corev1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/core/v1"
	"github.com/helios57/schulkern/backend/internal/seed"
)

func logoPNG(t *testing.T) []byte {
	t.Helper()
	var b bytes.Buffer
	if err := png.Encode(&b, image.NewNRGBA(image.Rect(0, 0, 48, 48))); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

func wald() *corev1.SchoolTheme {
	x := settings.DefaultTheme()
	x.Hue, x.Chroma, x.AccentHue, x.Corners = 155, 10, 60, corev1.ThemeCorners_THEME_CORNERS_ROUND
	return x
}

// UJ-11.S7: saving the theme and the logo is one audit row and one live event for the school; everyone reads the theme.
func TestSetTheme_auditedOnceAndLive(t *testing.T) {
	s := newSite(t, "")
	karin := s.as(seed.Karin.Persona)
	req := &corev1.SetThemeRequest{IdempotencyKey: keys(), Theme: wald(), LogoPng: logoPNG(t)}
	out, err := s.svc.SetTheme(karin, req)
	if err != nil {
		t.Fatal(err)
	}
	if st := out.GetState(); st.GetVersion() != 1 || !st.GetHasLogo() || !proto.Equal(st.GetTheme(), wald()) || out.GetSavedAt() == nil {
		t.Fatalf("answer: %v", out)
	}
	if n := s.audits(); n != 1 {
		t.Fatalf("%d audit rows", n)
	}
	var field, before, after string
	if err := s.pool.QueryRow(context.Background(), `SELECT field, before_value, after_value FROM admin_audit_log WHERE action = 'SETTINGS_CHANGED'`).
		Scan(&field, &before, &after); err != nil {
		t.Fatal(err)
	}
	if field != "theme" || !strings.Contains(before, `"hue":220`) || !strings.Contains(before, `"logo_bytes":0`) ||
		!strings.Contains(after, `"hue":155`) || !strings.Contains(after, `"new_logo":true`) {
		t.Errorf("audit: %s %s %s", field, before, after)
	}
	var payload []byte
	var version int64
	if err := s.pool.QueryRow(context.Background(), `SELECT payload, row_version FROM domain_events WHERE type = $1`, settingsrpc.ThemeEventType).Scan(&payload, &version); err != nil {
		t.Fatal(err)
	}
	ev := &corev1.SchoolThemeChanged{}
	if err := proto.Unmarshal(payload, ev); err != nil || !ev.GetHasLogo() || version != 1 {
		t.Errorf("event: %v %d %v", ev, version, err)
	}
	// The same click again answers the same; the key belongs to this person and command.
	if again, err := s.svc.SetTheme(karin, req); err != nil || !proto.Equal(again, out) {
		t.Errorf("the same key: %v, %v", again, err)
	}
	if _, err := s.svc.SetTheme(s.as(seed.Lukas.Persona), req); code(err) != codes.InvalidArgument {
		t.Errorf("the key of another person: %v", err)
	}
	// Saving the same theme once more writes nothing.
	if _, err := s.svc.SetTheme(karin, &corev1.SetThemeRequest{IdempotencyKey: keys(), ExpectedVersion: 1, Theme: wald()}); err != nil || s.audits() != 1 ||
		s.count(`SELECT count(*) FROM domain_events WHERE type = $1`, settingsrpc.ThemeEventType) != 1 {
		t.Errorf("an unchanged theme: %v, %d audit rows", err, s.audits())
	}
	got, err := s.svc.GetTheme(s.as(seed.Mirjam.Persona), &corev1.GetThemeRequest{})
	if err != nil || !proto.Equal(got.GetState(), out.GetState()) {
		t.Errorf("a guardian reads the theme: %v, %v", got, err)
	}
	// Removing the logo is a change of its own.
	if out, err = s.svc.SetTheme(karin, &corev1.SetThemeRequest{IdempotencyKey: keys(), ExpectedVersion: 1, Theme: wald(), RemoveLogo: true}); err != nil ||
		out.GetState().GetHasLogo() || s.audits() != 2 {
		t.Errorf("removing the logo: %v, %v", out, err)
	}
}

func TestSetTheme_refusals(t *testing.T) {
	s := newSite(t, "")
	karin := s.as(seed.Karin.Persona)
	bad := wald()
	bad.Hue = 400
	for name, c := range map[string]struct {
		req  *corev1.SetThemeRequest
		code codes.Code
		what string
	}{
		"no key":             {&corev1.SetThemeRequest{Theme: wald()}, codes.InvalidArgument, "idempotency_key"},
		"no theme":           {&corev1.SetThemeRequest{IdempotencyKey: keys()}, codes.InvalidArgument, "chroma"},
		"a hue over 360":     {&corev1.SetThemeRequest{IdempotencyKey: keys(), Theme: bad}, codes.InvalidArgument, "hue"},
		"an SVG as the logo": {&corev1.SetThemeRequest{IdempotencyKey: keys(), Theme: wald(), LogoPng: []byte("<svg/>")}, codes.InvalidArgument, "logo_type"},
		"a new and no logo":  {&corev1.SetThemeRequest{IdempotencyKey: keys(), Theme: wald(), LogoPng: logoPNG(t), RemoveLogo: true}, codes.InvalidArgument, "logo_png"},
		"an old version":     {&corev1.SetThemeRequest{IdempotencyKey: keys(), Theme: wald(), ExpectedVersion: 7}, codes.Aborted, "stale"},
	} {
		if _, err := s.svc.SetTheme(karin, c.req); code(err) != c.code || !strings.Contains(err.Error(), c.what) {
			t.Errorf("%s: %v", name, err)
		}
	}
	if s.audits() != 0 {
		t.Errorf("%d audit rows after refusals", s.audits())
	}
	if _, err := s.svc.SetTheme(context.Background(), &corev1.SetThemeRequest{}); code(err) != codes.Unauthenticated {
		t.Errorf("without a session: %v", err)
	}
	if _, err := s.svc.GetTheme(context.Background(), &corev1.GetThemeRequest{}); code(err) != codes.Unauthenticated {
		t.Errorf("without a session: %v", err)
	}
	// On the public demo nobody puts a picture on the login page; everything else can be tried.
	demo := newSite(t, "schulkern.example.org")
	if _, err := demo.svc.SetTheme(demo.as(seed.Karin.Persona), &corev1.SetThemeRequest{IdempotencyKey: keys(), Theme: wald(), LogoPng: logoPNG(t)}); code(err) != codes.FailedPrecondition || !strings.Contains(err.Error(), "demo_logo") {
		t.Errorf("a logo on the demo: %v", err)
	}
	if _, err := demo.svc.SetTheme(demo.as(seed.Karin.Persona), &corev1.SetThemeRequest{IdempotencyKey: keys(), Theme: wald()}); err != nil {
		t.Errorf("the colours on the demo: %v", err)
	}
	// Before `schulkern init`, and without the table.
	if _, err := s.pool.Exec(context.Background(), `DELETE FROM school_settings`); err != nil {
		t.Fatal(err)
	}
	if _, err := s.svc.SetTheme(karin, &corev1.SetThemeRequest{IdempotencyKey: keys(), Theme: wald()}); code(err) != codes.FailedPrecondition {
		t.Errorf("without a school: %v", err)
	}
	if _, err := s.pool.Exec(context.Background(), `ALTER TABLE school_settings RENAME TO gone`); err != nil {
		t.Fatal(err)
	}
	if _, err := s.svc.SetTheme(karin, &corev1.SetThemeRequest{IdempotencyKey: keys(), Theme: wald()}); code(err) != codes.Internal {
		t.Errorf("without the table: %v", err)
	}
	if _, err := s.svc.GetTheme(karin, &corev1.GetThemeRequest{}); code(err) != codes.Internal {
		t.Errorf("reading without the table: %v", err)
	}
}

// Two admins save at once over the same version: one wins, the other is told; never both.
func TestSetTheme_twoSavesAtOnce(t *testing.T) {
	s := newSite(t, "")
	karin := s.as(seed.Karin.Persona)
	errs := make([]error, 2)
	var wg sync.WaitGroup
	for i := range errs {
		x := wald()
		x.Hue = int32(10 + i)
		req := &corev1.SetThemeRequest{IdempotencyKey: keys(), Theme: x}
		wg.Go(func() { _, errs[i] = s.svc.SetTheme(karin, req) })
	}
	wg.Wait()
	if (code(errs[0]) == codes.OK) == (code(errs[1]) == codes.OK) || code(errs[0]) != codes.Aborted && code(errs[1]) != codes.Aborted {
		t.Fatalf("answers: %v, %v", errs[0], errs[1])
	}
	if n := s.audits(); n != 1 {
		t.Errorf("%d audit rows", n)
	}
}
