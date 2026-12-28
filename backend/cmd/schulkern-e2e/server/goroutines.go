//go:build e2e

package server

import (
	"bufio"
	"bytes"
	"context"
	"io"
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
// control listener, and how many of the listener's own (goroutineProfile).
func countGoroutines() (app, control int) {
	app, control, _ = goroutineProfile()
	return app, control
}

// serverGoroutines is the count of GET /stats: the goroutines of the server
// under test without the control listener's, and without the background
// readers of pgx that wait on an idle database connection, at most one for each
// such connection (idleConns: the pool's idle connections and the relay's own).
//
// pgx starts a background reader when a write to the database takes longer
// than 15 ms (pgconn's slowWriteTimer, against a write/read deadlock). Stopped
// after the write, the reader still finishes the read it is in; when the answer
// came before the stop, that read waits for the next message on the connection,
// which for an idle connection of the pool comes with its next query. So after a
// slow write (a loaded machine, the race detector) a goroutine stays with an
// idle connection, as long as the connection idles: it is part of the pool's
// state between requests, like the connection itself, not work a test left
// behind. More of them than idle connections are counted.
func serverGoroutines(idleConns int) int {
	var profile bytes.Buffer
	_ = pprof.Lookup("goroutine").WriteTo(&profile, 1)
	return countServer(&profile, idleConns)
}

// countServer is serverGoroutines on a goroutine profile in its text form.
func countServer(profile io.Reader, idleConns int) int {
	app, _, parked := countProfile(profile)
	return app - min(parked, idleConns)
}

// goroutineProfile counts the goroutines of the server under test (app), of
// the control listener (control), and among the server's the parked background
// readers of pgx (parked, included in app). It reads the goroutine profile in
// its text form, the one place that names a goroutine's labels; a record is a
// head line with its count, the labels and the frames, the outermost last:
//
//	3 @ 0x47c0ee 0x40a8a5 …
//	# labels: {"schulkern-e2e":"control"}
//	#	0x47c0ed	…
func goroutineProfile() (app, control, parked int) {
	var profile bytes.Buffer
	_ = pprof.Lookup("goroutine").WriteTo(&profile, 1)
	return countProfile(&profile)
}

// countProfile counts the records of a goroutine profile in its text form (goroutineProfile).
func countProfile(profile io.Reader) (app, control, parked int) {
	marker := strconv.Quote(goroutineLabel) + ":" + strconv.Quote(controlGoroutine)

	count, ofControl, reader := 0, false, false // of the record whose head line was read last
	end := func() {
		switch {
		case ofControl:
			control += count
		case reader:
			app += count
			parked += count
		default:
			app += count
		}
		count, ofControl, reader = 0, false, false
	}
	lines := bufio.NewScanner(profile)
	lines.Buffer(nil, 1<<20)
	for lines.Scan() {
		line := lines.Text()
		if head, _, found := strings.Cut(line, " @"); found && !strings.HasPrefix(line, "#") {
			n, err := strconv.Atoi(head)
			if err != nil {
				continue
			}
			end()
			count = n
		} else if strings.HasPrefix(line, "# labels: ") && strings.Contains(line, marker) {
			ofControl = true
		} else if strings.HasPrefix(line, "#\t") && strings.Contains(line, parkedReader) {
			reader = true
		}
	}
	end()
	return app, control, parked
}

// parkedReader is the function a background reader of pgx runs in
// (pgconn/internal/bgreader): a goroutine whose frames hold it is one.
const parkedReader = "/pgconn/internal/bgreader.(*BGReader).bgRead+"
