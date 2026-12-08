// Package epochs is the feature of the epoch modules (ADR-24, ADR-27; PLAN Phase 2): the epochs of the
// school year, the module catalog with its offerings, the plans and enrolments. It imports only core
// and the shared libraries; disabled, its services answer UNIMPLEMENTED and its data stays.
package epochs

import (
	"google.golang.org/grpc"

	"github.com/helios57/schulkern/backend/internal/core/feature"
	"github.com/helios57/schulkern/backend/internal/domain/epochs/catalog"
	"github.com/helios57/schulkern/backend/internal/domain/epochs/modules"
	epochsv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/epochs/v1"
)

// Name is the feature's name in SCHULKERN_FEATURES.
const Name = "epochs"

// Feature is the epochs feature for the catalog of the composition root (internal/app).
func Feature() feature.Feature {
	return feature.Feature{
		Name:     Name,
		Services: []*grpc.ServiceDesc{&epochsv1.CatalogService_ServiceDesc, &epochsv1.ModuleService_ServiceDesc},
		Register: func(r *feature.Registrar) error {
			r.Service(&epochsv1.CatalogService_ServiceDesc, catalog.NewService(r.Pool, r.Clock, r.Log))
			r.Service(&epochsv1.ModuleService_ServiceDesc, modules.NewService(r.Pool, r.Clock, r.Log))
			return nil
		},
	}
}
