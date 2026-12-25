// Package care is the feature of the care before and after school and in the holidays (*Hort*; ADR-24, PLAN Phase 6, milestone 6C): its
// groups with times, places and price (slice 6C.0). It imports only core and the shared libraries; disabled, its service answers
// UNIMPLEMENTED and its data stays.
package care

import (
	"context"
	"encoding/json"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"google.golang.org/grpc"

	"github.com/helios57/schulkern/backend/internal/core/audit"
	"github.com/helios57/schulkern/backend/internal/core/command"
	"github.com/helios57/schulkern/backend/internal/core/events"
	"github.com/helios57/schulkern/backend/internal/core/feature"
	"github.com/helios57/schulkern/backend/internal/core/session"
	"github.com/helios57/schulkern/backend/internal/core/settings"
	carev1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/care/v1"
)

// Name is the feature's name in SCHULKERN_FEATURES.
const Name = "care"

// Feature is the care feature for the catalog of the composition root (internal/app).
func Feature() feature.Feature {
	return feature.Feature{
		Name:       Name,
		Services:   []*grpc.ServiceDesc{&carev1.CareOfferService_ServiceDesc},
		SchoolYear: feature.SchoolYear{Nothing: "the offers of the school go on until somebody changes them"},
		Register: func(r *feature.Registrar) error {
			if r.Usages != nil {
				r.Usages.Add(Usage())
			}
			r.Service(&carev1.CareOfferService_ServiceDesc, NewService(command.Runner{Feature: Name, Pool: r.Pool, Clock: r.Clock, Log: r.Log}))
			return nil
		},
	}
}

// EventOffers is the type of the live event of a change of the groups.
var EventOffers = string((&carev1.CareOffersChanged{}).ProtoReflect().Descriptor().FullName())

const (
	maxName   = 60
	maxPlaces = 500
	maxPrice  = 100000 // CHF 1000
	term      = "TERM"
	holiday   = "HOLIDAY"
)

// Service implements CareOfferService.
type Service struct {
	carev1.UnimplementedCareOfferServiceServer
	run command.Runner
}

// NewService returns the service.
func NewService(run command.Runner) *Service { return &Service{run: run} }

// readOffers reads the groups in use, those of the school weeks first; an ID narrows it to one.
func readOffers(ctx context.Context, db command.Querier, id string) ([]*carev1.CareOffer, error) {
	rows, err := db.Query(ctx, `
		SELECT offer_id::text, name, kind, coalesce(site_id::text, ''), weekdays, to_char(starts_at, 'HH24:MI'), to_char(ends_at, 'HH24:MI'),
		       places, price_rappen, first_day, last_day, row_version
		FROM care_offers WHERE archived_at IS NULL AND ($1 = '' OR offer_id = NULLIF($1, '')::uuid)
		ORDER BY kind DESC, first_day NULLS FIRST, lower(name), offer_id`, id)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(row pgx.CollectableRow) (*carev1.CareOffer, error) {
		o := &carev1.CareOffer{}
		var kind string
		var days command.Weekdays
		var first, last *time.Time
		err := row.Scan(&o.Id, &o.Name, &kind, &o.SiteId, &days, &o.StartsAt, &o.EndsAt, &o.Places, &o.PriceRappen, &first, &last, &o.Version)
		o.Kind, o.Weekdays = carev1.CareOfferKind_CARE_OFFER_KIND_TERM, days.List()
		if kind == holiday {
			o.Kind = carev1.CareOfferKind_CARE_OFFER_KIND_HOLIDAY
		}
		if first != nil {
			o.FirstDay = command.WireDay(*first)
		}
		if last != nil {
			o.LastDay = command.WireDay(*last)
		}
		return o, err
	})
}

// ListCareOffers lists the groups in use.
func (s *Service) ListCareOffers(ctx context.Context, _ *carev1.ListCareOffersRequest) (*carev1.ListCareOffersResponse, error) {
	out := &carev1.ListCareOffersResponse{}
	err := s.run.Read(ctx, "reading the groups", func(tx pgx.Tx, _ time.Time) error {
		var err error
		if out.Offers, err = readOffers(ctx, tx, ""); err != nil {
			return err
		}
		rows, err := tx.Query(ctx, `SELECT site_id::text, name FROM sites ORDER BY name, site_id`)
		if err != nil {
			return err
		}
		sites, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (*carev1.CareSite, error) {
			x := &carev1.CareSite{}
			return x, row.Scan(&x.Id, &x.Name)
		})
		if len(sites) > 1 {
			out.Sites = sites
		}
		return err
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}

// offer is a checked group of a request.
type offer struct {
	id, name, kind, site, starts, ends string
	days                               command.Weekdays
	places                             int32
	price                              int64
	first, last                        *time.Time
}

func clean(w *carev1.CareOffer) (o offer, err error) {
	o = offer{id: w.GetId(), site: w.GetSiteId(), places: w.GetPlaces(), price: w.GetPriceRappen()}
	if o.id != "" && !command.IsUUID(o.id) {
		return o, command.Invalid("offer_id")
	}
	if o.name, err = command.Name("name", w.GetName(), maxName); err != nil {
		return o, err
	}
	switch w.GetKind() {
	case carev1.CareOfferKind_CARE_OFFER_KIND_TERM:
		o.kind = term
	case carev1.CareOfferKind_CARE_OFFER_KIND_HOLIDAY:
		o.kind = holiday
	default:
		return o, command.Invalid("kind")
	}
	if o.site != "" && !command.IsUUID(o.site) {
		return o, command.Invalid("site")
	}
	var ok bool
	if o.days, ok = command.ParseWeekdays(w.GetWeekdays()); !ok || o.days == 0 {
		return o, command.Invalid("weekdays")
	}
	if o.starts, err = command.Clock("starts_at", w.GetStartsAt()); err != nil || o.starts == "" {
		return o, command.Invalid("starts_at")
	}
	if o.ends, err = command.Clock("ends_at", w.GetEndsAt()); err != nil || o.ends <= o.starts {
		return o, command.Invalid("ends_at")
	}
	if o.places < 1 || o.places > maxPlaces {
		return o, command.Invalid("places")
	}
	if o.price < 0 || o.price > maxPrice || o.price%5 != 0 {
		return o, command.Invalid("price")
	}
	if w.GetFirstDay() != nil || o.kind == holiday {
		d, ok := command.Day(w.GetFirstDay())
		if !ok {
			return o, command.Invalid("first_day")
		}
		o.first = &d
	}
	if w.GetLastDay() != nil || o.kind == holiday {
		d, ok := command.Day(w.GetLastDay())
		if !ok || (o.first != nil && d.Before(*o.first)) {
			return o, command.Invalid("last_day")
		}
		o.last = &d
	}
	return o, nil
}

// audited is a group as the audit row holds it.
func audited(o *carev1.CareOffer, site string) string {
	day := func(set bool, t time.Time) string {
		if !set {
			return ""
		}
		return command.ISO(t)
	}
	first, hasFirst := command.Day(o.GetFirstDay())
	last, hasLast := command.Day(o.GetLastDay())
	b, _ := json.Marshal(map[string]any{"name": o.GetName(), "holiday": o.GetKind() == carev1.CareOfferKind_CARE_OFFER_KIND_HOLIDAY, "site": site, "weekdays": o.GetWeekdays(),
		"from": o.GetStartsAt(), "to": o.GetEndsAt(), "places": o.GetPlaces(), "price_rappen": o.GetPriceRappen(), "first_day": day(hasFirst, first), "last_day": day(hasLast, last)})
	return string(b)
}

// lock locks a group in use and compares its version; it returns the group as it is, for the audit row.
func lock(ctx context.Context, tx pgx.Tx, id string, version int64) (string, error) {
	if !command.IsUUID(id) {
		return "", command.Invalid("offer_id")
	}
	var now int64
	err := tx.QueryRow(ctx, `SELECT row_version FROM care_offers WHERE offer_id = $1::uuid AND archived_at IS NULL FOR UPDATE`, id).Scan(&now)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", command.Missing("offer")
	}
	if err != nil {
		return "", err
	}
	if now != version {
		return "", command.Stale()
	}
	_, text, err := one(ctx, tx, id)
	return text, err
}

// one reads a group in use with its text for the audit row.
func one(ctx context.Context, tx pgx.Tx, id string) (*carev1.CareOffer, string, error) {
	list, err := readOffers(ctx, tx, id)
	if err != nil {
		return nil, "", err
	}
	var site string
	if err := tx.QueryRow(ctx, `SELECT coalesce((SELECT name FROM sites WHERE site_id = NULLIF($1, '')::uuid), '')`, list[0].SiteId).Scan(&site); err != nil {
		return nil, "", err
	}
	return list[0], audited(list[0], site), nil
}

// SaveCareOffer creates or saves a group.
func (s *Service) SaveCareOffer(ctx context.Context, req *carev1.SaveCareOfferRequest) (*carev1.SaveCareOfferResponse, error) {
	p, err := command.Principal(ctx)
	if err != nil {
		return nil, err
	}
	o, err := clean(req.GetOffer())
	if err != nil {
		return nil, err
	}
	out := &carev1.SaveCareOfferResponse{}
	err = s.run.Change(ctx, p, req.GetIdempotencyKey(), "SaveCareOffer", out, func(tx pgx.Tx, now time.Time) error {
		var before string
		if o.id != "" {
			if before, err = lock(ctx, tx, o.id, req.GetOffer().GetVersion()); err != nil {
				return err
			}
		}
		sql := `
			UPDATE care_offers SET name = $2, kind = $3, site_id = NULLIF($4, '')::uuid, weekdays = $5, starts_at = $6::text::time, ends_at = $7::text::time, places = $8,
			    price_rappen = $9, first_day = $10::date, last_day = $11::date, row_version = row_version + 1
			WHERE offer_id = NULLIF($1, '')::uuid RETURNING offer_id::text`
		if o.id == "" {
			sql = `
			INSERT INTO care_offers (name, kind, site_id, weekdays, starts_at, ends_at, places, price_rappen, first_day, last_day)
			SELECT $2, $3, NULLIF($4, '')::uuid, $5, $6::text::time, $7::text::time, $8, $9, $10::date, $11::date WHERE $1 = '' RETURNING offer_id::text`
		}
		var id string
		err := tx.QueryRow(ctx, sql, o.id, o.name, o.kind, o.site, int16(o.days), o.starts, o.ends, o.places, o.price, o.first, o.last).Scan(&id)
		var pg *pgconn.PgError
		if errors.As(err, &pg) && pg.Code == "23505" {
			return command.Invalid("name_taken")
		}
		if errors.As(err, &pg) && pg.Code == "23503" {
			return command.Invalid("site")
		}
		if err != nil {
			return err
		}
		saved, after, err := one(ctx, tx, id)
		if err != nil {
			return err
		}
		out.Offer = saved
		return changed(ctx, tx, now, p, before, after)
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}

// RemoveCareOffer takes a group out of use.
func (s *Service) RemoveCareOffer(ctx context.Context, req *carev1.RemoveCareOfferRequest) (*carev1.RemoveCareOfferResponse, error) {
	p, err := command.Principal(ctx)
	if err != nil {
		return nil, err
	}
	out := &carev1.RemoveCareOfferResponse{}
	err = s.run.Change(ctx, p, req.GetIdempotencyKey(), "RemoveCareOffer", out, func(tx pgx.Tx, now time.Time) error {
		before, err := lock(ctx, tx, req.GetOfferId(), req.GetVersion())
		if err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `UPDATE care_offers SET archived_at = $2, row_version = row_version + 1 WHERE offer_id = $1::uuid`, req.GetOfferId(), now); err != nil {
			return err
		}
		return changed(ctx, tx, now, p, before, "")
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}

// offersID is the entity of the live events: there is one list of groups.
const offersID = "00000000-0000-0000-0000-000000000000"

// changed writes the audit row and the live event of a change; the same values again write nothing.
func changed(ctx context.Context, tx pgx.Tx, now time.Time, p session.Principal, before, after string) error {
	if before == after {
		return nil
	}
	if err := audit.Append(ctx, tx, now, audit.Entry{ActorUserID: p.UserID, ActorRoles: p.Roles, Action: audit.SettingsChanged,
		SubjectKind: audit.KindSchool, SubjectID: audit.SchoolID, Field: "care_offer", Before: before, After: after}); err != nil {
		return err
	}
	return events.Append(ctx, tx, now, events.New{Scopes: []string{events.ScopeOffice, events.ScopeCare}, Type: EventOffers, EntityID: offersID, RowVersion: now.UnixMicro()})
}

// usage tells the settings what uses a site: the groups in use.
type usage struct{}

// Usage is the feature's settings.Usage.
func Usage() settings.Usage { return usage{} }

// ListUses counts the groups of each site.
func (usage) ListUses(ctx context.Context, db settings.Querier, _ time.Time) (settings.Uses, error) {
	rows, err := db.Query(ctx, `SELECT site_id::text, count(*)::int FROM care_offers WHERE site_id IS NOT NULL AND archived_at IS NULL GROUP BY 1`)
	if err != nil {
		return settings.Uses{}, err
	}
	out := settings.Uses{Sites: map[string]int{}}
	var id string
	var n int
	_, err = pgx.ForEachRow(rows, []any{&id, &n}, func() error { out.Sites[id] = n; return nil })
	return out, err
}
