package schedules_test

import (
	"testing"

	"google.golang.org/grpc"

	"github.com/helios57/schulkern/backend/internal/core/feature"
	"github.com/helios57/schulkern/backend/internal/core/halfdays"
	"github.com/helios57/schulkern/backend/internal/core/jobs"
	"github.com/helios57/schulkern/backend/internal/core/notify"
	"github.com/helios57/schulkern/backend/internal/domain/schedules"
)

// services collects the services a feature registers.
type services map[string]bool

func (s services) RegisterService(sd *grpc.ServiceDesc, _ any) { s[sd.ServiceName] = true }

// start wires the feature the way the installation does, switched on or off.
func (s *site) start(on bool) (*halfdays.Hooks, *feature.Registry) {
	s.t.Helper()
	var enabled []string
	if on {
		enabled = []string{schedules.Name}
	}
	reg, err := feature.New([]feature.Feature{schedules.Feature()}, enabled)
	if err != nil {
		s.t.Fatal(err)
	}
	hooks, registered := &halfdays.Hooks{}, services{}
	deps := feature.Deps{Pool: s.pool, Clock: s.clock, HalfDays: hooks, Notices: notify.NewRegistry(), Topics: notify.NewTopics()}
	if err := reg.Start(deps, registered, jobs.NewRunner(s.pool, s.clock, nil)); err != nil {
		s.t.Fatal(err)
	}
	if !registered["schulkern.schedules.v1.ScheduleService"] {
		s.t.Errorf("on %t: the services %v", on, registered)
	}
	return hooks, reg
}

// Switched off, every RPC of the feature answers UNIMPLEMENTED (ADR-24); switched on, none does.
func TestFeature(t *testing.T) {
	s := newSite(t)
	for _, on := range []bool{true, false} {
		_, reg := s.start(on)
		for _, m := range schedules.Feature().Services[0].Methods {
			if reg.Unimplemented("/schulkern.schedules.v1.ScheduleService/"+m.MethodName) == on {
				t.Errorf("on %t: %s", on, m.MethodName)
			}
		}
	}
}
