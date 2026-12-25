package app

import (
	"github.com/helios57/schulkern/backend/internal/core/feature"
	"github.com/helios57/schulkern/backend/internal/domain/absences"
	"github.com/helios57/schulkern/backend/internal/domain/bus"
	"github.com/helios57/schulkern/backend/internal/domain/care"
	"github.com/helios57/schulkern/backend/internal/domain/comm"
	"github.com/helios57/schulkern/backend/internal/domain/epochs"
	"github.com/helios57/schulkern/backend/internal/domain/health"
	"github.com/helios57/schulkern/backend/internal/domain/learning"
	"github.com/helios57/schulkern/backend/internal/domain/logins"
	"github.com/helios57/schulkern/backend/internal/domain/meals"
	"github.com/helios57/schulkern/backend/internal/domain/safety"
	"github.com/helios57/schulkern/backend/internal/domain/schedules"
	"github.com/helios57/schulkern/backend/internal/domain/weekplans"
)

// Catalog lists the features this build knows (ADR-24), in the order they register. The
// composition roots are the only places that import internal/domain/<feature> (ci/gates-inner.sh,
// import-graph).
func Catalog() []feature.Feature {
	return []feature.Feature{epochs.Feature(), schedules.Feature(), comm.Feature(), meals.Feature(), learning.Feature(), health.Feature(), logins.Feature(), absences.Feature(), bus.Feature(), care.Feature(), safety.Feature(), weekplans.Feature()}
}

// accessLogFeature is the feature that writes the access log (core/accesslog): while it is on, a missing schema audit is an alarm.
const accessLogFeature = health.Name
