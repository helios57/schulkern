package migrations_test

import (
	"context"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5"

	"github.com/helios57/schulkern/backend/internal/testfx"
)

// REQ-TECH-DB-006: the clean-up of the file store (blob.RemoveUnused) deletes a file that no text column named "…sha256" of the schema
// public names. A column of that name in another type or schema, or a package that stores a file without such a column, would lose files.
func TestFiles_everyReferenceIsSeenByTheCleanUp(t *testing.T) {
	pool := testfx.NewPool(t)
	rows, err := pool.Query(context.Background(), `
		SELECT table_schema || '.' || table_name || '.' || column_name || ' ' || data_type FROM information_schema.columns
		WHERE column_name LIKE '%sha256' AND table_schema NOT IN ('pg_catalog', 'information_schema') ORDER BY 1`)
	if err != nil {
		t.Fatal(err)
	}
	columns, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		t.Fatal(err)
	}
	seen := map[string]bool{}
	for _, c := range columns {
		name, ok := strings.CutSuffix(c, " text")
		if name, public := strings.CutPrefix(name, "public."); ok && public {
			seen[name] = true
		} else {
			t.Errorf("%s: the clean-up does not see it; a column that names a file is text in public, any other gets another name", c)
		}
	}
	if !seen["feedback_items.image_sha256"] {
		t.Fatalf("the query does not see the schema: %v", columns)
	}
	found := 0
	err = filepath.WalkDir(filepath.Join("..", "internal"), func(dir string, d fs.DirEntry, err error) error {
		if err != nil || !d.IsDir() || filepath.Base(dir) == "blob" {
			return err
		}
		files, err := filepath.Glob(filepath.Join(dir, "*.go"))
		if err != nil {
			return err
		}
		sources := map[string]string{}
		for _, f := range files {
			if strings.HasSuffix(f, "_test.go") {
				continue
			}
			b, err := os.ReadFile(f)
			if err != nil {
				return err
			}
			sources[f] = string(b)
		}
		n, problems := storedFiles(sources, seen)
		found += n
		for _, p := range problems {
			t.Error(p)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if found < 2 {
		t.Errorf("%d places store files; the search does not see them", found)
	}
}

var (
	importsBlob = regexp.MustCompile(`"[^"]*/internal/core/blob"`)
	stores      = regexp.MustCompile(`\.(Put|Receive)\(`)
	writes      = regexp.MustCompile(`(?s)(INSERT INTO|UPDATE) (\w+)\s*\(?([^` + "`" + `]*)`)
	column      = regexp.MustCompile(`\w*sha256\b`)
)

// storedFiles finds every place of a package that stores a file, whatever the store is called there, and names those whose next statement
// writes no column the clean-up sees.
func storedFiles(sources map[string]string, seen map[string]bool) (n int, problems []string) {
	uses := false
	for _, s := range sources {
		uses = uses || importsBlob.MatchString(s)
	}
	if !uses {
		return 0, nil
	}
	for file, s := range sources {
		for _, at := range stores.FindAllStringIndex(s, -1) {
			n++
			m := writes.FindStringSubmatch(s[at[1]:])
			if m == nil {
				problems = append(problems, file+" stores a file, but no statement after it writes its name: write it in the same function")
				continue
			}
			// The column list of an INSERT, the assignments of an UPDATE.
			head, _, _ := strings.Cut(m[3], ")")
			if c := column.FindString(head); c == "" || !seen[m[2]+"."+c] {
				problems = append(problems, file+" stores a file, but "+m[2]+" gets no text column named …sha256: the clean-up would delete it")
			}
		}
	}
	return n, problems
}

// The search sees every place, not only the first of a package, and a store by any name.
func TestStoredFiles_aHiddenReferenceIsFound(t *testing.T) {
	seen := map[string]bool{"letters.sha256": true, "logos.image_sha256": true}
	const good = "import \"x/internal/core/blob\"\nkey, _ := s.Blobs.Put(data)\ntx.Exec(`INSERT INTO letters (name, sha256) VALUES ($1, $2)`)\n"
	for what, x := range map[string]struct {
		source string
		places int
		bad    int
	}{
		"as it should be":            {good, 1, 0},
		"an update":                  {good + "k := store.Receive(r)\ntx.Exec(`UPDATE logos SET image_sha256 = $1`)", 2, 0},
		"a second one, another name": {good + "k := s.files.Put(b)\ntx.Exec(`INSERT INTO logos (logo_file) VALUES ($1)`)", 2, 1},
		"a table the schema lacks":   {good + "k := s.files.Put(b)\ntx.Exec(`INSERT INTO other (sha256) VALUES ($1)`)", 2, 1},
		"written nowhere":            {good + "return s.files.Put(b)", 2, 1},
		"no files at all":            {"s.cache.Put(x)", 0, 0},
	} {
		if n, problems := storedFiles(map[string]string{"a.go": x.source}, seen); n != x.places || len(problems) != x.bad {
			t.Errorf("%s: %d places, %v", what, n, problems)
		}
	}
}
