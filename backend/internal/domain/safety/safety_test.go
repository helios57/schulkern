package safety_test

import (
	"context"
	"io"
	"log/slog"
	"strings"
	"testing"
	"uuid"

	"github.com/jackc/pgx/v5/pgxpool"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"github.com/helios57/schulkern/backend/internal/clock/clocktest"
	"github.com/helios57/schulkern/backend/internal/core/command"
	"github.com/helios57/schulkern/backend/internal/core/feature"
	"github.com/helios57/schulkern/backend/internal/core/jobs"
	"github.com/helios57/schulkern/backend/internal/domain/safety"
	safetyv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/safety/v1"
	"github.com/helios57/schulkern/backend/internal/testfx"
)

const karin = "karin.tobler@example.ch"

func service(pool *pgxpool.Pool) *safety.Templates {
	return safety.NewTemplates(command.Runner{Feature: safety.Name, Pool: pool, Clock: clocktest.NewFakeClock(testfx.FixtureStart()), Log: slog.New(slog.NewTextHandler(io.Discard, nil))})
}

func key() string { return uuid.New().String() }

func want(t *testing.T, what string, err error, code codes.Code, message string) {
	t.Helper()
	if status.Code(err) != code || status.Convert(err).Message() != message {
		t.Errorf("%s: %v, want %s %q", what, err, code, message)
	}
}

func second[T any](_ T, err error) error { return err }

func storm() *safetyv1.BroadcastTemplate {
	return &safetyv1.BroadcastTemplate{Name: "Sturmwarnung", Texts: []*safetyv1.BroadcastText{
		{Locale: "de-CH", Title: "Sturm", Body: "Alle bleiben zu Hause."}, {Locale: "en", Title: "Storm", Body: "Everybody stays at home."}, {Locale: "it-CH"}}}
}

// UJ-09.S70, E70: a new school has one template; the school admin writes her own, changes and removes them.
func TestTemplates(t *testing.T) {
	t.Parallel()
	pool := testfx.NewPool(t)
	s, admin := service(pool), testfx.As(t, pool, karin)
	list, err := s.ListBroadcastTemplates(admin, nil)
	if err != nil || len(list.Templates) != 1 || len(list.Templates[0].Texts) != 4 || len(list.Locales) != 4 || list.DefaultLocale != "de-CH" {
		t.Fatalf("a new school: %v, %v", list, err)
	}
	save := func(x *safetyv1.BroadcastTemplate) (*safetyv1.BroadcastTemplate, error) {
		res, err := s.SaveBroadcastTemplate(admin, &safetyv1.SaveBroadcastTemplateRequest{IdempotencyKey: key(), Template: x})
		return res.GetTemplate(), err
	}
	x, err := save(storm())
	if err != nil || x.Version != 1 || len(x.Texts) != 2 {
		t.Fatalf("saved: %v, %v", x, err)
	}
	x.Texts = x.Texts[:1]
	if x, err = save(x); err != nil || len(x.Texts) != 1 || x.Version != 2 {
		t.Fatalf("changed: %v, %v", x, err)
	}
	if x, err = save(x); err != nil {
		t.Fatal(err)
	}
	var rows int
	if err := pool.QueryRow(context.Background(), `SELECT count(*) FROM admin_audit_log WHERE field = 'broadcast_template'`).Scan(&rows); err != nil || rows != 2 {
		t.Errorf("%d audit rows, %v", rows, err)
	}
	x.Version = 1
	_, err = save(x)
	want(t, "an old form", err, codes.Aborted, "stale")
	if _, err := s.RemoveBroadcastTemplate(admin, &safetyv1.RemoveBroadcastTemplateRequest{IdempotencyKey: key(), TemplateId: x.Id, Version: 3}); err != nil {
		t.Fatal(err)
	}
	_, err = save(x)
	want(t, "a removed one", err, codes.NotFound, "template")
	_, err = s.RemoveBroadcastTemplate(admin, &safetyv1.RemoveBroadcastTemplateRequest{IdempotencyKey: key(), TemplateId: "x"})
	want(t, "no ID", err, codes.InvalidArgument, "template_id")
	for _, c := range []struct {
		field  string
		change func(x *safetyv1.BroadcastTemplate)
	}{
		{"template_id", func(x *safetyv1.BroadcastTemplate) { x.Id = "x" }},
		{"name", func(x *safetyv1.BroadcastTemplate) { x.Name = "" }},
		{"name_taken", func(x *safetyv1.BroadcastTemplate) { x.Name = "schule geschlossen" }},
		{"locale", func(x *safetyv1.BroadcastTemplate) { x.Texts[1].Locale = "de-CH" }},
		{"locale", func(x *safetyv1.BroadcastTemplate) { x.Texts[1].Locale = "es" }},
		{"text:en", func(x *safetyv1.BroadcastTemplate) { x.Texts[1].Body = " " }},
		{"text:en", func(x *safetyv1.BroadcastTemplate) { x.Texts[1].Title = strings.Repeat("x", 121) }},
		{"text:de-CH", func(x *safetyv1.BroadcastTemplate) { x.Texts = x.Texts[1:] }},
	} {
		x := storm()
		c.change(x)
		_, err := save(x)
		want(t, c.field, err, codes.InvalidArgument, c.field)
	}
	if status.Code(second(s.SaveBroadcastTemplate(context.Background(), nil))) != codes.Unauthenticated ||
		status.Code(second(s.RemoveBroadcastTemplate(context.Background(), nil))) != codes.Unauthenticated {
		t.Error("without a session")
	}
}

func TestEveryFailedStatementStopsTheCall(t *testing.T) {
	t.Parallel()
	pool := testfx.NewPool(t)
	broken, cut := testfx.Faulty(t, pool)
	s, admin := service(broken), testfx.As(t, pool, karin)
	state := `SELECT concat_ws('|', (SELECT string_agg(name || row_version || coalesce(removed_at::text, ''), ',' ORDER BY name) FROM broadcast_templates),
		(SELECT string_agg(title, ',' ORDER BY title) FROM broadcast_template_texts), (SELECT count(*) FROM admin_audit_log))`
	x := storm()
	save := func() error {
		res, err := s.SaveBroadcastTemplate(admin, &safetyv1.SaveBroadcastTemplateRequest{IdempotencyKey: key(), Template: x})
		if err == nil {
			x = res.Template
		}
		return err
	}
	cut.EveryStatement(t, pool, "a new template", state, save)
	x.Name = "Sturm"
	cut.EveryStatement(t, pool, "a changed one", state, save)
	cut.EveryStatement(t, pool, "the list", state, func() error { return second(s.ListBroadcastTemplates(admin, nil)) })
	cut.EveryStatement(t, pool, "the removal", state, func() error {
		return second(s.RemoveBroadcastTemplate(admin, &safetyv1.RemoveBroadcastTemplateRequest{IdempotencyKey: key(), TemplateId: x.Id, Version: x.Version}))
	})
}

type registrar map[string]any

func (r registrar) RegisterService(sd *grpc.ServiceDesc, impl any) { r[sd.ServiceName] = impl }

func TestFeature_enabledAndDisabled(t *testing.T) {
	t.Parallel()
	name := safetyv1.BroadcastTemplateService_ServiceDesc.ServiceName
	for _, enabled := range [][]string{{safety.Name}, nil} {
		reg, err := feature.New([]feature.Feature{safety.Feature()}, enabled)
		if err != nil {
			t.Fatal(err)
		}
		got := registrar{}
		if err := reg.Start(feature.Deps{}, got, jobs.NewRunner(nil, nil, nil)); err != nil {
			t.Fatal(err)
		}
		on := len(enabled) > 0
		if _, ok := got[name].(safetyv1.BroadcastTemplateServiceServer); ok != on || reg.Unimplemented("/"+name+"/ListBroadcastTemplates") == on {
			t.Errorf("enabled %v: %v", on, got)
		}
	}
}
