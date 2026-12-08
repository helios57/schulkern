//go:build e2e

package main

import (
	"bufio"
	"bytes"
	"context"
	"runtime/pprof"
	"strconv"
	"strings"
)

// The control listener must not influence what it measures: GET /stats counts
// the goroutines of the server under test, not the ones that serve the control
// calls (two calls at once would otherwise read as a leak of one goroutine).
// Its goroutines carry a pprof label, which a goroutine hands on to the ones
// it starts: the accept loop, every connection, every handler.
const (
	goroutineLabel   = "schulkern-e2e"
	controlGoroutine = "control"
	appGoroutine     = "app"
)

// controlContext is the base context of the control listener: its label marks
// the goroutine that calls pprof.SetGoroutineLabels with it, and their children.
func controlContext() context.Context {
	return pprof.WithLabels(context.Background(), pprof.Labels(goroutineLabel, controlGoroutine))
}

// asApp runs f, a call of a control handler into the server under test, as
// the server's own work: a goroutine that f starts (and leaks) is counted.
// ctx is the request's context, which carries the label of the listener.
func asApp(ctx context.Context, f func(context.Context)) {
	pprof.Do(ctx, pprof.Labels(goroutineLabel, appGoroutine), f)
}

// countGoroutines returns how many goroutines run that do not belong to the
// control listener, and how many of the listener's own. It reads the goroutine
// profile in its text form, the one place that names a goroutine's labels:
//
//	3 @ 0x47c0ee 0x40a8a5 …
//	# labels: {"schulkern-e2e":"control"}
//	#	0x47c0ed	…
func countGoroutines() (app, control int) {
	var profile bytes.Buffer
	_ = pprof.Lookup("goroutine").WriteTo(&profile, 1)
	marker := strconv.Quote(goroutineLabel) + ":" + strconv.Quote(controlGoroutine)

	count := 0 // of the record whose head line was read last
	lines := bufio.NewScanner(&profile)
	lines.Buffer(nil, 1<<20)
	for lines.Scan() {
		line := lines.Text()
		if head, _, found := strings.Cut(line, " @"); found && !strings.HasPrefix(line, "#") {
			n, err := strconv.Atoi(head)
			if err != nil {
				continue
			}
			count = n
			app += n
		} else if strings.HasPrefix(line, "# labels: ") && strings.Contains(line, marker) {
			app -= count
			control += count
			count = 0
		}
	}
	return app, control
}
