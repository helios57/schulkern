package learning_test

import (
	"testing"
	"time"

	"google.golang.org/grpc"

	"github.com/helios57/schulkern/backend/internal/clock/clocktest"
	"github.com/helios57/schulkern/backend/internal/core/feature"
	"github.com/helios57/schulkern/backend/internal/core/halfdays"
	"github.com/helios57/schulkern/backend/internal/core/jobs"
	"github.com/helios57/schulkern/backend/internal/core/people"
	"github.com/helios57/schulkern/backend/internal/domain/learning"
	"github.com/helios57/schulkern/backend/internal/testfx"
)

type services map[string]bool

func (s services) RegisterService(sd *grpc.ServiceDesc, _ any) { s[sd.ServiceName] = true }

// Switched off, every RPC of the feature answers UNIMPLEMENTED (ADR-24); switched on, none does.
func TestFeature(t *testing.T) {
	t.Parallel()
	pool := testfx.NewPool(t)
	clk := clocktest.NewFakeClock(time.Date(2027, time.June, 7, 9, 0, 0, 0, time.UTC))
	for _, on := range []bool{true, false} {
		var enabled []string
		if on {
			enabled = []string{learning.Name}
		}
		reg, err := feature.New([]feature.Feature{learning.Feature()}, enabled)
		if err != nil {
			t.Fatal(err)
		}
		registered := services{}
		if err := reg.Start(feature.Deps{Pool: pool, Clock: clk, HalfDays: &halfdays.Hooks{}, People: &people.Hooks{}}, registered, jobs.NewRunner(pool, clk, nil)); err != nil {
			t.Fatal(err)
		}
		for _, sd := range learning.Feature().Services {
			for _, m := range sd.Methods {
				if !registered[sd.ServiceName] || reg.Unimplemented("/"+sd.ServiceName+"/"+m.MethodName) == on {
					t.Errorf("on %t: %s", on, m.MethodName)
				}
			}
		}
	}
}
