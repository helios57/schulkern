// Package bus is the feature of the school bus (ADR-24, PLAN Phase 6, milestone 6C): the lines with their stops and times and which child
// rides when (slice 6C.0). It imports only core and the shared libraries; disabled, its service answers UNIMPLEMENTED and its data stays.
package bus

import (
	"context"
	"time"

	"github.com/jackc/pgx/v5"
	"google.golang.org/grpc"

	"github.com/helios57/schulkern/backend/internal/core/command"
	"github.com/helios57/schulkern/backend/internal/core/feature"
	"github.com/helios57/schulkern/backend/internal/core/settings"
	busv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/bus/v1"
	"github.com/helios57/schulkern/backend/internal/i18n"
)

// Name is the feature's name in SCHULKERN_FEATURES.
const Name = "bus"

// Feature is the bus feature for the catalog of the composition root (internal/app).
func Feature() feature.Feature {
	return feature.Feature{
		Name:       Name,
		Services:   []*grpc.ServiceDesc{&busv1.BusRouteService_ServiceDesc},
		SchoolYear: feature.SchoolYear{Nothing: "the rides end with the school year in which they begin, and the page of the riders offers those of the year before for the office to settle"},
		Register: func(r *feature.Registrar) error {
			r.Service(&busv1.BusRouteService_ServiceDesc, NewService(command.Runner{Feature: Name, Pool: r.Pool, Clock: r.Clock, Log: r.Log, Wake: r.Wake}))
			if r.Usages != nil {
				r.Usages.Add(Usage())
			}
			if r.Presence != nil {
				r.Presence.AddEffects(Effects())
			}
			if r.HalfDays != nil {
				r.HalfDays.AddEffects(HalfDays{})
				r.HalfDays.AddFollower(HalfDays{})
			}
			RegisterTopics()
			if r.Topics != nil {
				r.Topics.Register(Name, i18n.NoticeTopicBus)
			}
			if r.Notices != nil {
				for kind, renderer := range Renderers() {
					r.Notices.Register(kind, renderer)
				}
			}
			return nil
		},
	}
}

// usage tells the settings what uses a site: the lines that run or are still to come.
type usage struct{}

// Usage is the feature's settings.Usage.
func Usage() settings.Usage { return usage{} }

// ListUses counts the lines of each site.
func (usage) ListUses(ctx context.Context, db settings.Querier, now time.Time) (settings.Uses, error) {
	rows, err := db.Query(ctx, `
		SELECT r.site_id::text, count(*)::int FROM bus_routes r
		WHERE r.site_id IS NOT NULL AND EXISTS (SELECT 1 FROM bus_timetables t WHERE t.route_id = r.route_id AND (upper_inf(t.valid_period) OR upper(t.valid_period) > $1::date))
		GROUP BY 1`, command.ISO(command.Today(now)))
	if err != nil {
		return settings.Uses{}, err
	}
	out := settings.Uses{Sites: map[string]int{}}
	var id string
	var n int
	_, err = pgx.ForEachRow(rows, []any{&id, &n}, func() error { out.Sites[id] = n; return nil })
	return out, err
}
