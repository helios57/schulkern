package app

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

// writeBackup makes a complete backup directory that lists the given blobs.
func writeBackup(t *testing.T, dir, name string, blobs ...string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Join(dir, name), 0o700); err != nil {
		t.Fatal(err)
	}
	raw, _ := json.Marshal(Manifest{Name: name, Blobs: blobs})
	if err := os.WriteFile(filepath.Join(dir, name, manifestFile), raw, 0o600); err != nil {
		t.Fatal(err)
	}
}

// The retention: the newest 48 backups, the newest of each of the newest 35 days, every tagged
// one; a blob that no kept backup lists is removed.
func TestPrune_keeps48HourlyAnd35DailyAndTaggedBackups(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	start := time.Date(2026, 9, 1, 0, 0, 0, 0, time.UTC)
	var all []string
	// 60 days with 14 backups each (07:00–18:00 hourly, 01:30 nightly and one more).
	for day := range 60 {
		for _, hour := range []int{1, 7, 8, 9, 10, 11, 12, 13, 14, 15, 16, 17, 18, 23} {
			name := start.AddDate(0, 0, day).Add(time.Duration(hour) * time.Hour).Format(nameLayout)
			writeBackup(t, dir, name)
			all = append(all, name)
		}
	}
	writeBackup(t, dir, "20260901T050000-pre-upgrade", "aa"+strings.Repeat("0", 62))
	if err := os.MkdirAll(filepath.Join(dir, blobsDir, "aa"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(dir, blobsDir, "bb"), 0o700); err != nil {
		t.Fatal(err)
	}
	listed, orphan := "aa"+strings.Repeat("0", 62), "bb"+strings.Repeat("1", 62)
	for _, key := range []string{listed, orphan} {
		if err := os.WriteFile(blobPath(filepath.Join(dir, blobsDir), key), nil, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	// An unfinished backup (no manifest) is no backup and is left alone.
	if err := os.MkdirAll(filepath.Join(dir, ".tmp-x"), 0o700); err != nil {
		t.Fatal(err)
	}

	// The oldest one holds the original of a broken entry of the access log while the break is open.
	kept, err := prune(dir, all[0])
	if err != nil {
		t.Fatal(err)
	}
	names, _ := backups(dir)
	// 48 newest (3.4 days) + the newest of the other 31 of the newest 35 days + the tagged one.
	newestDays := map[string]bool{}
	for i := len(all) - 1; i >= 0 && len(newestDays) < KeepDaily; i-- {
		newestDays[all[i][:8]] = true
	}
	want := map[string]bool{"20260901T050000-pre-upgrade": true, all[0]: true}
	for _, n := range all[len(all)-KeepHourly:] {
		want[n] = true
	}
	seen := map[string]bool{}
	for i := len(all) - 1; i >= 0; i-- {
		if d := all[i][:8]; newestDays[d] && !seen[d] {
			seen[d] = true
			want[all[i]] = true
		}
	}
	if kept != len(want) || len(names) != len(want) {
		t.Fatalf("kept %d (%d on disk), want %d", kept, len(names), len(want))
	}
	for _, n := range names {
		if !want[n] {
			t.Errorf("kept %s", n)
		}
	}
	if !slices.Contains(names, all[len(all)-1]) {
		t.Error("the newest backup is gone")
	}
	if _, err := os.Stat(blobPath(filepath.Join(dir, blobsDir), listed)); err != nil {
		t.Error("a blob of a kept backup is gone")
	}
	if _, err := os.Stat(blobPath(filepath.Join(dir, blobsDir), orphan)); err == nil {
		t.Error("a blob that no backup lists is kept")
	}
	if _, err := os.Stat(filepath.Join(dir, ".tmp-x")); err != nil {
		t.Error("an unfinished backup was touched")
	}
}

// The password of a DSN travels in PGPASSWORD, never on pg_dump's command line.
func TestPgEnv_keepsThePasswordOffTheCommandLine(t *testing.T) {
	t.Parallel()
	env, conninfo, err := pgEnv("postgres://schulkern_app:geheim@postgres:5432/schulkern?sslmode=disable")
	if err != nil || strings.Contains(conninfo, "geheim") || !slices.Contains(env, "PGPASSWORD=geheim") ||
		conninfo != "postgres://schulkern_app@postgres:5432/schulkern?sslmode=disable" {
		t.Fatalf("%v %q %v", env, conninfo, err)
	}
	if env, conninfo, err := pgEnv("host=/run/postgresql dbname=schulkern"); err != nil || len(env) != 0 || conninfo != "host=/run/postgresql dbname=schulkern" {
		t.Fatalf("key=value: %v %q %v", env, conninfo, err)
	}
	if _, _, err := pgEnv("postgres://[::1"); err == nil {
		t.Fatal("an invalid DSN was accepted")
	}
}
