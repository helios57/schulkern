// Package pdftest reads the documents of the in-house PDF writer in tests.
package pdftest

import (
	"bytes"
	"compress/zlib"
	"fmt"
	"io"
	"regexp"
	"strconv"
)

var (
	page  = regexp.MustCompile(`<< /Length (\d+) /Filter /FlateDecode >>\nstream\n`)
	entry = regexp.MustCompile(`(?m)^\d{10} 00000 n `)
	// A letter outside Windows-1252 stands in a string of its own, in another face; no other string follows one without a new position.
	faces    = regexp.MustCompile(`\) Tj /F[1-4] [\d.]+ Tf \(`)
	startRef = regexp.MustCompile(`startxref\n(\d+)\n`)
)

// Plain is the document with its pages not compressed and every offset set right, as a golden file holds it: the bytes of a
// compressed page depend on the Go version, and its text cannot be read in a difference. A line is one string whatever its letters are, as pdf.Literal gives it. It panics
// for a document with a wrong length or offset.
func Plain(doc []byte) []byte {
	at := startRef.FindSubmatch(doc)
	if at == nil {
		panic("pdftest: not a document of the in-house writer")
	}
	xref, _ := strconv.Atoi(string(at[1]))
	type moved struct{ from, by int }
	var moves []moved
	var out bytes.Buffer
	read := 0
	for _, m := range page.FindAllSubmatchIndex(doc[:xref], -1) {
		n, _ := strconv.Atoi(string(doc[m[2]:m[3]]))
		r, err := zlib.NewReader(bytes.NewReader(doc[m[1] : m[1]+n]))
		if err != nil {
			panic(err)
		}
		content, err := io.ReadAll(r)
		if err != nil {
			panic(err)
		}
		content = faces.ReplaceAll(content, nil)
		end := m[1] + n + len("\n")
		if !bytes.HasPrefix(doc[end:], []byte("endstream")) {
			panic(fmt.Sprintf("pdftest: no page ends after /Length %d", n))
		}
		out.Write(doc[read:m[0]])
		fmt.Fprintf(&out, "<< /Length %d >>\nstream\n%s", len(content), content)
		read = end
		moves = append(moves, moved{from: end, by: out.Len() - end})
	}
	out.Write(doc[read:xref])
	place := func(old int) (now int) {
		now = old
		for _, m := range moves {
			if m.from <= old {
				now = old + m.by
			}
		}
		return now
	}
	table := entry.ReplaceAllFunc(doc[xref:], func(line []byte) []byte {
		old, _ := strconv.Atoi(string(line[:10]))
		return fmt.Appendf(nil, "%010d 00000 n ", place(old))
	})
	out.Write(startRef.ReplaceAll(table, fmt.Appendf(nil, "startxref\n%d\n", place(xref))))
	return out.Bytes()
}
