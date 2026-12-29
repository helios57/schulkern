package safety_test

import (
	"testing"
	"uuid"

	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"github.com/helios57/schulkern/backend/internal/core/feature"
	"github.com/helios57/schulkern/backend/internal/core/jobs"
	"github.com/helios57/schulkern/backend/internal/domain/safety"
	safetyv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/safety/v1"
)

const karin = "karin.tobler@example.ch"

func key() string { return uuid.New().String() }

func want(t *testing.T, what string, err error, code codes.Code, message string) {
	t.Helper()
	if status.Code(err) != code || status.Convert(err).Message() != message {
		t.Errorf("%s: %v, want %s %q", what, err, code, message)
	}
}

func second[T any](_ T, err error) error { return err }

type registrar map[string]any

func (r registrar) RegisterService(sd *grpc.ServiceDesc, impl any) { r[sd.ServiceName] = impl }

func TestFeature_enabledAndDisabled(t *testing.T) {
	t.Parallel()
	name := safetyv1.AttendanceService_ServiceDesc.ServiceName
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
		if _, ok := got[name].(safetyv1.AttendanceServiceServer); ok != on || reg.Unimplemented("/"+name+"/GetAttendance") == on {
			t.Errorf("enabled %v: %v", on, got)
		}
	}
}
