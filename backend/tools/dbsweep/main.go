// Command dbsweep looks after the test databases of the gates (internal/testfx).
//
//	go run ./tools/dbsweep             drops what a killed run left behind: clones and
//	                                   outdated fixture templates that have no session
//	                                   and are older than a few minutes, so it is safe
//	                                   next to another run (testfx.Sweep). The gates and
//	                                   the journey run's global set-up call it first.
//	go run ./tools/dbsweep -leftover   fails when a clone of this run still exists
//	                                   (SCHULKERN_TEST_RUN_ID, testfx.Leftover). The
//	                                   gates call it after the Go tests and the journeys.
//	go run ./tools/dbsweep -drop NAME  drops the session template NAME of a journey run
//	                                   (testfx.DropSessionTemplate); the run's global
//	                                   teardown calls it.
package main

import (
	"context"
	"flag"
	"fmt"
	"os"

	"github.com/helios57/schulkern/backend/internal/testfx"
)

func main() {
	leftover := flag.Bool("leftover", false, "fail when a clone of this run still exists")
	drop := flag.String("drop", "", "drop this session template of a journey run")
	flag.Parse()
	ctx := context.Background()
	admin, err := testfx.AdminConfig()
	if err != nil {
		fmt.Fprintln(os.Stderr, "dbsweep:", err)
		os.Exit(1)
	}
	if *drop != "" {
		if err := testfx.DropSessionTemplate(ctx, admin, *drop); err != nil {
			fmt.Fprintln(os.Stderr, "dbsweep:", err)
			os.Exit(1)
		}
		return
	}
	if *leftover {
		names, err := testfx.Leftover(ctx, admin)
		if err != nil {
			fmt.Fprintln(os.Stderr, "dbsweep:", err)
			os.Exit(2)
		}
		if len(names) > 0 {
			fmt.Fprintf(os.Stderr, "dbsweep: %d test databases of this run still exist; a test or a test server did not drop its clone:\n", len(names))
			for _, name := range names {
				fmt.Fprintln(os.Stderr, "dbsweep:   "+name)
			}
			os.Exit(1)
		}
		fmt.Println("dbsweep: no test database of this run is left")
		return
	}
	dropped, err := testfx.Sweep(ctx, admin)
	if err != nil {
		fmt.Fprintln(os.Stderr, "dbsweep:", err)
		os.Exit(1)
	}
	fmt.Printf("dbsweep: dropped %d leftover test databases (without a session, older than %s)\n", len(dropped), testfx.SweepAge)
	for _, name := range dropped {
		fmt.Println("dbsweep:   " + name)
	}
}
