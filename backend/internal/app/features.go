package app

import "github.com/helios57/schulkern/backend/internal/core/feature"

// Catalog lists the features this build knows (ADR-24), in the order they register. The
// composition root is the only place that imports internal/domain/<feature> (ci/gates-inner.sh,
// import-graph); the first feature, epochs, joins it in phase 2.
func Catalog() []feature.Feature {
	return nil
}
