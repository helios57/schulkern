// Package placement holds the shared cases of the placement rule; it imports nothing of the app, so internal tests can read it.
package placement

import (
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

// Case is one case of the placement rule of a week (DATA-MODEL §4); the format stands in the file.
type Case struct {
	Name    string           `json:"name"`
	Windows []string         `json:"windows"`
	Items   []string         `json:"items"`
	Extra   []string         `json:"extra"`
	Rows    map[string][]int `json:"rows"`
}

// Cases reads the cases that the server, the PDF and the screens share (frontend, plan/placement.cases.json), so the three
// cannot place a module differently.
func Cases(t testing.TB) []Case {
	t.Helper()
	_, here, _, _ := runtime.Caller(0)
	raw, err := os.ReadFile(filepath.Join(filepath.Dir(here), "../../../../frontend/src/app/features/epochs/plan/placement.cases.json"))
	if err != nil {
		t.Fatal(err)
	}
	var file struct {
		Cases []Case `json:"cases"`
	}
	if err := json.Unmarshal(raw, &file); err != nil {
		t.Fatal(err)
	}
	if len(file.Cases) == 0 {
		t.Fatal("no placement case")
	}
	return file.Cases
}
