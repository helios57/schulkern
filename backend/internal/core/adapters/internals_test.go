package adapters

// The steps of a run inside a transaction of the caller, for the test that lets each statement fail.
var (
	DryRunIn   = dryRun
	ApplyRunIn = applyRun
	LoadRun    = (&Service{}).load
)
