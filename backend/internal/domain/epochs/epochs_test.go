package epochs_test

import (
	"context"
	"testing"

	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"github.com/helios57/schulkern/backend/internal/core/feature"
	"github.com/helios57/schulkern/backend/internal/core/jobs"
	"github.com/helios57/schulkern/backend/internal/core/notify"
	"github.com/helios57/schulkern/backend/internal/core/settings"
	"github.com/helios57/schulkern/backend/internal/domain/epochs"
	epochsv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/epochs/v1"
	"github.com/helios57/schulkern/backend/internal/testfx"
)

// registrar keeps what a feature registers, as a gRPC server would.
type registrar map[string]any

func (r registrar) RegisterService(sd *grpc.ServiceDesc, impl any) { r[sd.ServiceName] = impl }

// Enabled, the feature registers its CatalogService; disabled, the service answers UNIMPLEMENTED
// (ADR-24).
func TestFeature_enabledAndDisabled(t *testing.T) {
	name := epochsv1.CatalogService_ServiceDesc.ServiceName
	on, err := feature.New([]feature.Feature{epochs.Feature()}, []string{epochs.Name})
	if err != nil {
		t.Fatal(err)
	}
	got := registrar{}
	usages := &settings.Usages{}
	if err := on.Start(feature.Deps{Notices: notify.NewRegistry(), Usages: usages}, got, jobs.NewRunner(nil, nil, nil)); err != nil {
		t.Fatal(err)
	}
	if _, ok := got[name]; !ok || on.Unimplemented("/"+name+"/ListEpochs") {
		t.Fatalf("enabled: %v", got)
	}
	// Enabled, it counts what its modules use in the settings (slice 2A.8): the fixture's modules.
	uses, err := usages.Count(context.Background(), testfx.NewPool(t), testfx.FixtureStart())
	if err != nil || len(uses.Subjects) == 0 {
		t.Fatalf("the uses of the settings: %v %v", uses, err)
	}

	off, err := feature.New([]feature.Feature{epochs.Feature()}, nil)
	if err != nil {
		t.Fatal(err)
	}
	var stub *grpc.ServiceDesc
	capture := capturing(func(sd *grpc.ServiceDesc) { stub = sd })
	if err := off.Start(feature.Deps{}, capture, jobs.NewRunner(nil, nil, nil)); err != nil {
		t.Fatal(err)
	}
	if !off.Unimplemented("/" + name + "/SaveEpoch") {
		t.Error("disabled: SaveEpoch is not UNIMPLEMENTED")
	}
	for _, m := range stub.Methods {
		_, err := m.Handler(nil, context.Background(), func(any) error { return nil }, nil)
		if status.Code(err) != codes.Unimplemented {
			t.Errorf("disabled %s: %v", m.MethodName, err)
		}
	}
}

type capturing func(*grpc.ServiceDesc)

func (c capturing) RegisterService(sd *grpc.ServiceDesc, _ any) { c(sd) }

// Enabled, the feature also registers its ModuleService (slice 2A.2); disabled, it is UNIMPLEMENTED.
func TestFeature_moduleService(t *testing.T) {
	name := epochsv1.ModuleService_ServiceDesc.ServiceName
	on, err := feature.New([]feature.Feature{epochs.Feature()}, []string{epochs.Name})
	if err != nil {
		t.Fatal(err)
	}
	got := registrar{}
	if err := on.Start(feature.Deps{}, got, jobs.NewRunner(nil, nil, nil)); err != nil {
		t.Fatal(err)
	}
	if _, ok := got[name]; !ok || on.Unimplemented("/"+name+"/CreateModule") {
		t.Fatalf("enabled: %v", got)
	}
	off, err := feature.New([]feature.Feature{epochs.Feature()}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if !off.Unimplemented("/" + name + "/CreateModule") {
		t.Error("disabled: CreateModule is not UNIMPLEMENTED")
	}
}
