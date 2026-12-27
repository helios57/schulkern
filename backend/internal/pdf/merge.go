package pdf

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"regexp"
	"strconv"
	"strings"
)

var (
	errMerge  = errors.New("pdf: not a document of this package")
	reference = regexp.MustCompile(`\b(\d+) 0 R\b`)
)

// Merge puts documents that ComposeAbout or Write made one behind the other as one document, whose fonts, logos and pictures stand in it once.
func Merge(files [][]byte, about About) ([]byte, error) {
	var out bytes.Buffer
	w := &counted{w: &out}
	_, _ = io.WriteString(w, "%PDF-1.4\n%\xe2\xe3\xcf\xd3\n")
	// Objects 1 and 2 are the catalog and the list of the pages, which are known at the end.
	offsets := []int{0, 0}
	add := func(n int, body string) {
		offsets[n-1] = w.n
		fmt.Fprintf(w, "%d 0 obj\n%s\nendobj\n", n, body)
	}
	seen := map[string]int{}
	var kids []string
	for _, file := range files {
		objects, err := objectsOf(file)
		if err != nil {
			return nil, err
		}
		now := map[int]int{1: 1, 2: 2}
		// An object that names no other is written first, so whatever names it knows its new number; the pages are last.
		var place func(n int) (int, error)
		place = func(n int) (int, error) {
			if at, ok := now[n]; ok {
				return at, nil
			}
			if n < 1 || n > len(objects) {
				return 0, errMerge
			}
			head, stream, _ := strings.Cut(objects[n-1], "\nstream\n")
			var failed error
			head = reference.ReplaceAllStringFunc(head, func(ref string) string {
				old, _ := strconv.Atoi(ref[:strings.IndexByte(ref, ' ')])
				at, err := place(old)
				if err != nil {
					failed = err
				}
				return strconv.Itoa(at) + " 0 R"
			})
			if failed != nil {
				return 0, failed
			}
			if stream != "" {
				head += "\nstream\n" + stream
			}
			page := strings.HasPrefix(head, "<< /Type /Page ")
			at, twice := seen[head]
			if !twice || page {
				offsets = append(offsets, 0)
				at = len(offsets)
				seen[head] = at
				add(at, head)
			}
			now[n] = at
			return at, nil
		}
		for _, m := range reference.FindAllStringSubmatch(kidsOf(objects), -1) {
			old, _ := strconv.Atoi(m[1])
			at, err := place(old)
			if err != nil {
				return nil, err
			}
			kids = append(kids, strconv.Itoa(at)+" 0 R")
		}
	}
	if len(kids) == 0 {
		return nil, errMerge
	}
	catalog, info := "", ""
	if about.Language != "" {
		catalog = " /Lang (" + escape([]byte(about.Language)) + ") /ViewerPreferences << /DisplayDocTitle true >>"
	}
	add(1, "<< /Type /Catalog /Pages 2 0 R"+catalog+" >>")
	add(2, fmt.Sprintf("<< /Type /Pages /Kids [%s] /Count %d >>", strings.Join(kids, " "), len(kids)))
	if about.Title != "" {
		offsets = append(offsets, 0)
		add(len(offsets), "<< /Title "+utf16(compose(about.Title))+" >>")
		info = fmt.Sprintf(" /Info %d 0 R", len(offsets))
	}
	xref(w, offsets, info)
	return out.Bytes(), nil
}

// kidsOf is the list of the pages of a document.
func kidsOf(objects []string) string {
	if len(objects) < 2 {
		return ""
	}
	_, kids, _ := strings.Cut(objects[1], "/Kids [")
	kids, _, _ = strings.Cut(kids, "]")
	return kids
}

// objectsOf reads the bodies of the objects of a document by its table of offsets, the first one first.
func objectsOf(file []byte) ([]string, error) {
	at := bytes.LastIndex(file, []byte("startxref\n"))
	if at < 0 {
		return nil, errMerge
	}
	line, _, _ := bytes.Cut(file[at+len("startxref\n"):], []byte("\n"))
	table, err := strconv.Atoi(string(line))
	if err != nil || table < 0 || table > at {
		return nil, errMerge
	}
	lines := strings.Split(string(file[table:at]), "\n")
	var starts []int
	for _, l := range lines {
		if strings.HasSuffix(l, " 00000 n ") {
			n, err := strconv.Atoi(l[:len(l)-len(" 00000 n ")])
			if err != nil {
				return nil, errMerge
			}
			starts = append(starts, n)
		}
	}
	out := make([]string, len(starts))
	for i, from := range starts {
		to := table
		if i+1 < len(starts) {
			to = starts[i+1]
		}
		if from < 0 || from > to || to > len(file) {
			return nil, errMerge
		}
		body, ok := strings.CutPrefix(string(file[from:to]), strconv.Itoa(i+1)+" 0 obj\n")
		body, end := strings.CutSuffix(body, "\nendobj\n")
		if !ok || !end {
			return nil, errMerge
		}
		out[i] = body
	}
	return out, nil
}
