package bus_test

import (
	"testing"

	"google.golang.org/grpc"

	"github.com/helios57/schulkern/backend/internal/core/feature"
	"github.com/helios57/schulkern/backend/internal/core/jobs"
	"github.com/helios57/schulkern/backend/internal/core/notify"
	"github.com/helios57/schulkern/backend/internal/domain/bus"
	busv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/bus/v1"
)

type registrar map[string]any

func (r registrar) RegisterService(sd *grpc.ServiceDesc, impl any) { r[sd.ServiceName] = impl }

// Enabled, the feature registers its service; disabled, every RPC answers UNIMPLEMENTED (ADR-24).
func TestFeature_enabledAndDisabled(t *testing.T) {
	name := busv1.BusRouteService_ServiceDesc.ServiceName
	for _, on := range []bool{true, false} {
		var enabled []string
		if on {
			enabled = []string{bus.Name}
		}
		reg, err := feature.New([]feature.Feature{bus.Feature()}, enabled)
		if err != nil {
			t.Fatal(err)
		}
		got := registrar{}
		if err := reg.Start(feature.Deps{Notices: notify.NewRegistry(), Topics: &notify.Topics{}}, got, jobs.NewRunner(nil, nil, nil)); err != nil {
			t.Fatal(err)
		}
		if _, ok := got[name].(busv1.BusRouteServiceServer); ok != on || reg.Unimplemented("/"+name+"/ListBusRoutes") == on {
			t.Errorf("enabled %v: %v", on, got)
		}
	}
}
