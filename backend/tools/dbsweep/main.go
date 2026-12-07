// Command dbsweep drops the test databases a killed run left behind: every
// per-test clone and every fixture template except the current one
// (internal/testfx.Sweep). ci/gates-inner.sh and the journey run's global
// set-up call it before any test starts; never run it while tests run.
//
//	go run ./tools/dbsweep
package main

import (
	"context"
	"fmt"
	"os"

	"github.com/helios57/schulkern/backend/internal/testfx"
)

func main() {
	ctx := context.Background()
	admin, err := testfx.AdminConfig()
	if err != nil {
		fmt.Fprintln(os.Stderr, "dbsweep:", err)
		os.Exit(1)
	}
	dropped, err := testfx.Sweep(ctx, admin)
	if err != nil {
		fmt.Fprintln(os.Stderr, "dbsweep:", err)
		os.Exit(1)
	}
	fmt.Printf("dbsweep: dropped %d leftover test databases\n", len(dropped))
	for _, name := range dropped {
		fmt.Println("dbsweep:   " + name)
	}
}
