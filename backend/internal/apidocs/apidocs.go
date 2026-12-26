// Package apidocs holds the generated documentation of the JSON API (slice 1D.21; REQ-TECH-RPC-015, API-AND-MCP §6):
// openapi.json, methods.json and llms.txt, and the guides of the MCP server. backend/tools/apidocs writes them from the proto comments and from authz
// (ci/gen.sh); the generated code gate fails when they differ from the sources. Never edit them by hand.
//
// They are text in the repository, where every tool and test reads them. They grow with every RPC, so the release build packs them
// (deploy/Dockerfile: gzip puts openapi.json.gz in the place of openapi.json), and this package reads the form it finds.
package apidocs

import (
	"compress/gzip"
	"embed"
	"io"
	"io/fs"
)

// Each pattern matches the text or its packed form.
//
//go:embed openapi.json* methods.json* llms.txt* guide-*.md* personas.md*
var documents embed.FS

var (
	// OpenAPI is the OpenAPI 3.1 document of every unary RPC.
	OpenAPI = Document{documents, "openapi.json"}
	// Methods is the data of the page /api/docs: one entry per method.
	Methods = Document{documents, "methods.json"}
	// LLMS is /llms.txt, the short guide for an AI tool.
	LLMS = Document{documents, "llms.txt"}
)

// The guides of the MCP server (slice 1D.22; API-AND-MCP §7): copies of docs/api/README.md, of its section on errors
// and warnings, of docs/GLOSSARY.md and of the personas of PROFILES §1.
var (
	GuideStart    = Document{documents, "guide-start.md"}
	GuideWarnings = Document{documents, "guide-warnings.md"}
	GuideImport   = Document{documents, "guide-import.md"}
	GuideGlossary = Document{documents, "guide-glossary.md"}
	Personas      = Document{documents, "personas.md"}
)

// Document is a file that the binary holds as text or packed (<name>.gz), and that is read only when somebody asks for it.
type Document struct {
	files fs.FS
	name  string
}

// Embedded reads the document in the form the binary holds, packed or not.
func (d Document) Embedded() (r io.Reader, packed bool) {
	if f, err := d.files.Open(d.name + ".gz"); err == nil {
		return f, true
	}
	f, err := d.files.Open(d.name)
	if err != nil {
		panic("apidocs: " + err.Error()) // the build embeds one of the two forms or fails
	}
	return f, false
}

// Open reads the text of the document.
func (d Document) Open() io.Reader {
	r, packed := d.Embedded()
	if !packed {
		return r
	}
	zr, err := gzip.NewReader(r)
	if err != nil {
		panic("apidocs: " + err.Error())
	}
	return zr
}

// Bytes is the whole text of the document, read anew for every call.
func (d Document) Bytes() []byte {
	raw, err := io.ReadAll(d.Open())
	if err != nil {
		panic("apidocs: " + err.Error())
	}
	return raw
}
