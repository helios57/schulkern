// Package epochs is a fixture feature: it imports core, a shared library and its own messages.
package epochs

import (
	"context"

	"github.com/helios57/schulkern/backend/internal/clock"
	"github.com/helios57/schulkern/backend/internal/core/people"
	epochsv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/epochs/v1"
)

var (
	_ context.Context
	_ clock.Clock
	_ people.Student
	_ epochsv1.Plan
)

// Name is the feature name.
const Name = "epochs"
