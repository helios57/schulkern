// Package app is the composition root of the fixture: it may import every feature.
package app

import (
	"github.com/helios57/schulkern/backend/internal/domain/epochs"
	"github.com/helios57/schulkern/backend/internal/domain/meals"
)

var (
	_ = epochs.Name
	_ = meals.Name
)
