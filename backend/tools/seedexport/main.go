// Command seedexport writes the seed's values to e2e/fixtures/seed.json, where
// the journey tests read them (AGENTS.md §6.8). Run it from backend/ after the
// seed changed:
//
//	ci/dev.sh sh -c 'cd backend && go run ./tools/seedexport'
//
// A test of internal/seed fails while the committed file differs.
package main

import (
	"fmt"
	"os"

	"github.com/helios57/schulkern/backend/internal/seed"
)

func main() {
	const path = "../e2e/fixtures/seed.json"
	if err := os.WriteFile(path, seed.Export(), 0o644); err != nil {
		fmt.Fprintln(os.Stderr, "seedexport:", err)
		os.Exit(1)
	}
	fmt.Println("seedexport: wrote", path)
}
