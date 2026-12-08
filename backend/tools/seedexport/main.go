// Command seedexport writes the seed's values to e2e/fixtures/seed.json and the
// roster files of UJ-17 and the first export of UJ-13.S1 to e2e/fixtures/roster/, where the journey tests read
// them (AGENTS.md §6.8). Run it from backend/ after the seed changed:
//
//	ci/dev.sh sh -c 'cd backend && go run ./tools/seedexport'
//
// A test of internal/seed fails while a committed file differs.
package main

import (
	"fmt"
	"os"

	"github.com/helios57/schulkern/backend/internal/seed"
)

func main() {
	students, staff := seed.RosterFiles()
	first, _ := seed.FirstRosterFiles()
	for path, data := range map[string][]byte{
		"../e2e/fixtures/seed.json":                 seed.Export(),
		"../e2e/fixtures/roster/students.csv":       students,
		"../e2e/fixtures/roster/staff.csv":          staff,
		"../e2e/fixtures/roster/first-students.csv": first,
	} {
		if err := os.WriteFile(path, data, 0o644); err != nil {
			fmt.Fprintln(os.Stderr, "seedexport:", err)
			os.Exit(1)
		}
		fmt.Println("seedexport: wrote", path)
	}
}
