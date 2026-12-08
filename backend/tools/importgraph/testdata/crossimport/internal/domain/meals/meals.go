// Package meals is a fixture feature that imports another feature (UJ-13.E3): the gate fails.
package meals

import (
	"github.com/helios57/schulkern/backend/internal/core/people"
	"github.com/helios57/schulkern/backend/internal/domain/epochs"
)

// Name is the feature name.
const Name = "meals"

var (
	_ people.Student
	_ = epochs.Name
)
