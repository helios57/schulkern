package care_test

import (
	"context"
	"io"
	"log/slog"
	"testing"
	"time"
	"uuid"

	"github.com/jackc/pgx/v5/pgxpool"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"github.com/helios57/schulkern/backend/internal/clock/clocktest"
	"github.com/helios57/schulkern/backend/internal/core/command"
	"github.com/helios57/schulkern/backend/internal/core/feature"
	"github.com/helios57/schulkern/backend/internal/core/jobs"
	"github.com/helios57/schulkern/backend/internal/domain/care"
	carev1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/care/v1"
	commonv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/common/v1"
	"github.com/helios57/schulkern/backend/internal/testfx"
)

const karin = "karin.tobler@example.ch"

func service(pool *pgxpool.Pool) *care.Service {
	return care.NewService(command.Runner{Feature: care.Name, Pool: pool, Clock: clocktest.NewFakeClock(testfx.FixtureStart()), Log: slog.New(slog.NewTextHandler(io.Discard, nil))})
}

func key() string { return uuid.New().String() }

func want(t *testing.T, what string, err error, code codes.Code, message string) {
	t.Helper()
	if status.Code(err) != code || status.Convert(err).Message() != message {
		t.Errorf("%s: %v, want %s %q", what, err, code, message)
	}
}

func one(t *testing.T, pool *pgxpool.Pool, sql string, args ...any) (v string) {
	t.Helper()
	if err := pool.QueryRow(context.Background(), sql, args...).Scan(&v); err != nil {
		t.Fatalf("%s: %v", sql, err)
	}
	return v
}

func afternoon() *carev1.CareOffer {
	return &carev1.CareOffer{Name: "Hort Nachmittag", Kind: carev1.CareOfferKind_CARE_OFFER_KIND_TERM, Weekdays: []int32{1, 2, 4}, StartsAt: "15:30", EndsAt: "17:30", Places: 12, PriceRappen: 2800}
}

func autumn() *carev1.CareOffer {
	return &carev1.CareOffer{Name: "Herbstferien", Kind: carev1.CareOfferKind_CARE_OFFER_KIND_HOLIDAY, Weekdays: []int32{1, 2, 3, 4, 5}, StartsAt: "07:30", EndsAt: "18:00", Places: 20, PriceRappen: 9000,
		FirstDay: &commonv1.LocalDate{Year: 2027, Month: 10, Day: 11}, LastDay: &commonv1.LocalDate{Year: 2027, Month: 10, Day: 15}}
}

// UJ-03.S72, E72: groups of the school weeks and of the holidays, saved, changed and taken out of use.
func TestOffers(t *testing.T) {
	pool := testfx.NewPool(t)
	s, admin := service(pool), testfx.As(t, pool, karin)
	save := func(o *carev1.CareOffer) (*carev1.CareOffer, error) {
		res, err := s.SaveCareOffer(admin, &carev1.SaveCareOfferRequest{IdempotencyKey: key(), Offer: o})
		return res.GetOffer(), err
	}
	if _, err := save(autumn()); err != nil {
		t.Fatal(err)
	}
	o, err := save(afternoon())
	if err != nil || o.Version != 1 || o.PriceRappen != 2800 || o.FirstDay != nil {
		t.Fatalf("saved: %v, %v", o, err)
	}
	list, err := s.ListCareOffers(testfx.As(t, pool, "claudia.schmid@example.ch"), &carev1.ListCareOffersRequest{})
	if err != nil || len(list.Offers) != 2 || list.Offers[0].Name != "Hort Nachmittag" || list.Offers[1].LastDay.Day != 15 {
		t.Fatalf("the list: %v, %v", list, err)
	}
	if n := one(t, pool, `SELECT count(*)::text FROM sites`); (n == "0" || n == "1") != (len(list.Sites) == 0) {
		t.Errorf("%s sites, listed %v", n, list.Sites)
	}
	o.Places = 16
	if o, err = save(o); err != nil || o.Places != 16 || o.Version != 2 {
		t.Fatalf("changed: %v, %v", o, err)
	}
	// The same values again write no audit row.
	if o, err = save(o); err != nil || one(t, pool, `SELECT count(*)::text FROM admin_audit_log WHERE field = 'care_offer'`) != "3" {
		t.Errorf("the same again: %v, %v", o, err)
	}
	o.Version = 1
	_, err = save(o)
	want(t, "an old form", err, codes.Aborted, "stale")
	o.Version = 3
	if _, err := s.RemoveCareOffer(admin, &carev1.RemoveCareOfferRequest{IdempotencyKey: key(), OfferId: o.Id, Version: 3}); err != nil {
		t.Fatal(err)
	}
	_, err = save(o)
	want(t, "a group that is gone", err, codes.NotFound, "offer")
	if _, err = save(afternoon()); err != nil {
		t.Errorf("its name is free again: %v", err)
	}
	_, err = s.RemoveCareOffer(admin, &carev1.RemoveCareOfferRequest{IdempotencyKey: key(), OfferId: "x"})
	want(t, "no ID", err, codes.InvalidArgument, "offer_id")
}

func TestOffers_wrongEntries(t *testing.T) {
	pool := testfx.NewPool(t)
	s, admin := service(pool), testfx.As(t, pool, karin)
	if _, err := s.SaveCareOffer(admin, &carev1.SaveCareOfferRequest{IdempotencyKey: key(), Offer: afternoon()}); err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		field  string
		change func(o *carev1.CareOffer)
	}{
		{"offer_id", func(o *carev1.CareOffer) { o.Id = "x" }},
		{"name", func(o *carev1.CareOffer) { o.Name = "" }},
		{"name_taken", func(o *carev1.CareOffer) { o.Name = "HORT NACHMITTAG" }},
		{"kind", func(o *carev1.CareOffer) { o.Kind = 0 }},
		{"site", func(o *carev1.CareOffer) { o.SiteId = "x" }},
		{"site", func(o *carev1.CareOffer) { o.SiteId = key() }},
		{"weekdays", func(o *carev1.CareOffer) { o.Weekdays = nil }},
		{"weekdays", func(o *carev1.CareOffer) { o.Weekdays = []int32{6} }},
		{"starts_at", func(o *carev1.CareOffer) { o.StartsAt = "" }},
		{"ends_at", func(o *carev1.CareOffer) { o.EndsAt = o.StartsAt }},
		{"places", func(o *carev1.CareOffer) { o.Places = 0 }},
		{"price", func(o *carev1.CareOffer) { o.PriceRappen = 2801 }},
		{"first_day", func(o *carev1.CareOffer) { o.Kind = carev1.CareOfferKind_CARE_OFFER_KIND_HOLIDAY }},
		{"last_day", func(o *carev1.CareOffer) {
			o.FirstDay, o.LastDay = autumn().LastDay, autumn().FirstDay
		}},
	} {
		o := afternoon()
		o.Name = "Morgenhort"
		c.change(o)
		_, err := s.SaveCareOffer(admin, &carev1.SaveCareOfferRequest{IdempotencyKey: key(), Offer: o})
		want(t, c.field, err, codes.InvalidArgument, c.field)
	}
	if status.Code(second(s.SaveCareOffer(context.Background(), nil))) != codes.Unauthenticated || status.Code(second(s.RemoveCareOffer(context.Background(), nil))) != codes.Unauthenticated {
		t.Error("without a session")
	}
}

func second[T any](_ T, err error) error { return err }

func TestEveryFailedStatementStopsTheCall(t *testing.T) {
	pool := testfx.NewPool(t)
	broken, cut := testfx.Faulty(t, pool)
	s, admin := service(broken), testfx.As(t, pool, karin)
	state := `SELECT concat_ws('|', (SELECT string_agg(name || row_version || coalesce(archived_at::text, ''), ',') FROM care_offers), (SELECT count(*) FROM admin_audit_log))`
	o := afternoon()
	cut.EveryStatement(t, pool, "SaveCareOffer", state, func() error {
		return second(s.SaveCareOffer(admin, &carev1.SaveCareOfferRequest{IdempotencyKey: key(), Offer: o}))
	})
	o.Id, o.Version, o.Places = one(t, pool, `SELECT offer_id::text FROM care_offers`), 1, 3
	cut.EveryStatement(t, pool, "SaveCareOffer again", state, func() error {
		return second(s.SaveCareOffer(admin, &carev1.SaveCareOfferRequest{IdempotencyKey: key(), Offer: o}))
	})
	cut.EveryStatement(t, pool, "ListCareOffers", state, func() error { return second(s.ListCareOffers(admin, nil)) })
	cut.EveryStatement(t, pool, "RemoveCareOffer", state, func() error {
		return second(s.RemoveCareOffer(admin, &carev1.RemoveCareOfferRequest{IdempotencyKey: key(), OfferId: o.Id, Version: 2}))
	})
}

type registrar map[string]any

func (r registrar) RegisterService(sd *grpc.ServiceDesc, impl any) { r[sd.ServiceName] = impl }

func TestFeature_enabledAndDisabled(t *testing.T) {
	name := carev1.CareOfferService_ServiceDesc.ServiceName
	for _, enabled := range [][]string{{care.Name}, nil} {
		reg, err := feature.New([]feature.Feature{care.Feature()}, enabled)
		if err != nil {
			t.Fatal(err)
		}
		got := registrar{}
		if err := reg.Start(feature.Deps{}, got, jobs.NewRunner(nil, nil, nil)); err != nil {
			t.Fatal(err)
		}
		on := len(enabled) > 0
		if _, ok := got[name].(carev1.CareOfferServiceServer); ok != on || reg.Unimplemented("/"+name+"/ListCareOffers") == on {
			t.Errorf("enabled %v: %v", on, got)
		}
	}
}

// A group of a site keeps the site in the settings until the group goes.
func TestUsage_ofASite(t *testing.T) {
	pool := testfx.NewPool(t)
	s, admin := service(pool), testfx.As(t, pool, karin)
	site := one(t, pool, `INSERT INTO sites (name) VALUES ('Ost') RETURNING site_id::text`)
	o := afternoon()
	o.SiteId = site
	res, err := s.SaveCareOffer(admin, &carev1.SaveCareOfferRequest{IdempotencyKey: key(), Offer: o})
	if err != nil {
		t.Fatal(err)
	}
	uses := func() int {
		t.Helper()
		got, err := care.Usage().ListUses(context.Background(), pool, time.Time{})
		if err != nil {
			t.Fatal(err)
		}
		return got.Sites[site]
	}
	if n := uses(); n != 1 {
		t.Errorf("%d uses", n)
	}
	if _, err := s.RemoveCareOffer(admin, &carev1.RemoveCareOfferRequest{IdempotencyKey: key(), OfferId: res.Offer.Id, Version: res.Offer.Version}); err != nil || uses() != 0 {
		t.Errorf("after the group went: %v", err)
	}
	gone, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := care.Usage().ListUses(gone, pool, time.Time{}); err == nil {
		t.Error("no error without a database")
	}
}
